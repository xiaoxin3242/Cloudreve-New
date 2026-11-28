package inventory

import (
	"context"
	rawsql "database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/ent"
	_ "github.com/cloudreve/Cloudreve/v4/ent/runtime"
	"github.com/cloudreve/Cloudreve/v4/ent/schema"
	"github.com/cloudreve/Cloudreve/v4/inventory/debug"
	"github.com/cloudreve/Cloudreve/v4/pkg/cache"
	"github.com/cloudreve/Cloudreve/v4/pkg/conf"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	"modernc.org/sqlite"
)

const (
	DBVersionPrefix           = "db_version_"
	EnvDefaultOverwritePrefix = "CR_SETTING_DEFAULT_"
	EnvEnableAria2            = "CR_ENABLE_ARIA2"
	// kvSettingPrefix mirrors setting.KvSettingPrefix. It is duplicated here to
	// avoid an import cycle, since pkg/setting depends on this package.
	kvSettingPrefix = "setting_"
)

// InitializeDBClient runs migration and returns a new ent.Client with additional configurations
// for hooks and interceptors.
func InitializeDBClient(l logging.Logger,
	client *ent.Client, kv cache.Driver, requiredDbVersion string) (*ent.Client, error) {
	ctx := context.WithValue(context.Background(), logging.LoggerCtx{}, l)
	if needMigration(client, ctx, requiredDbVersion) {
		// Run the auto migration tool.
		if err := migrate(l, client, ctx, kv, requiredDbVersion); err != nil {
			return nil, fmt.Errorf("failed to migrate database: %w", err)
		}
	} else {
		l.Info("Database schema is up to date.")
	}

	// Additive schema reconciliation for tables we own. This is idempotent and
	// never drops or alters existing tables, so it is safe to run on every boot.
	if err := EnsureAbuseReportSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureAuditLogSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureExternalIdentitySchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureProColumns(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureVASSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureVASColumns(ctx, client, l); err != nil {
		return nil, err
	}

	if err := MigrateVASProductTypes(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureOpenIDsSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureShareACLSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureRealnameSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureFileAuditSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureGroupPolicySchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsurePromotionSchema(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsurePromotionColumns(ctx, client, l); err != nil {
		return nil, err
	}

	if err := EnsureDefaultSettings(ctx, client, kv, l); err != nil {
		return nil, err
	}

	//createMockData(client, ctx)
	return client, nil
}

// EnsureDefaultSettings inserts settings introduced by additive features into
// existing installations. Live values are never overwritten; soft-deleted rows
// are revived with the default value.
func EnsureDefaultSettings(ctx context.Context, client *ent.Client, kv cache.Driver, l logging.Logger) error {
	changed, err := ensureSettingRows(ctx, client, l, DefaultSettings, true)
	if err != nil {
		return err
	}

	// Refund mails shipped with built-in zh-CN/en-US templates. Repair only
	// empty or missing entries; saved administrator content is never replaced.
	repaired, err := ensureRefundMailTemplateLanguages(ctx, client)
	if err != nil {
		return err
	}
	changed += repaired

	// File audit notification mails ship with the same built-in templates.
	repaired, err = ensureFileAuditMailTemplateLanguages(ctx, client)
	if err != nil {
		return err
	}
	changed += repaired

	// Referral program notification mails ship with built-in templates too.
	repaired, err = ensurePromotionMailTemplateLanguages(ctx, client)
	if err != nil {
		return err
	}
	changed += repaired

	if changed > 0 {
		if l != nil {
			l.Info("Inserted or revived %d default setting(s).", changed)
		}
		// Only drop cached setting values; wiping the whole KV store would also
		// discard session and one-time ticket entries.
		if err := kv.Delete(kvSettingPrefix); err != nil && l != nil {
			l.Warning("Failed to clear setting cache: %s", err)
		}
	}

	return nil
}

// ensureSettingRows makes sure every setting in defaults exists. Live rows are
// never overwritten, while soft-deleted rows are revived with the default
// value: the unique index on settings.name also covers soft-deleted rows, so a
// plain INSERT for such a name fails with a constraint error. Failures on a
// single entry never abort the whole batch.
func ensureSettingRows(ctx context.Context, client *ent.Client, l logging.Logger, defaults map[string]string, applyEnvOverride bool) (int, error) {
	// Include soft-deleted rows in the existence check, otherwise they are
	// invisible here and the INSERT below trips the unique index.
	skipCtx := schema.SkipSoftDelete(ctx)
	existing, err := client.Setting.Query().All(skipCtx)
	if err != nil {
		return 0, fmt.Errorf("failed to query existing settings: %w", err)
	}

	present := make(map[string]*ent.Setting, len(existing))
	for _, row := range existing {
		present[row.Name] = row
	}

	changed := 0
	for name, value := range defaults {
		if applyEnvOverride {
			if override, ok := os.LookupEnv(EnvDefaultOverwritePrefix + name); ok {
				value = override
			}
		}

		if row, ok := present[name]; ok {
			if row.DeletedAt == nil {
				continue
			}

			// Reuse the soft-deleted row instead of inserting a duplicate name.
			if _, err := client.Setting.UpdateOneID(row.ID).
				SetValue(value).
				ClearDeletedAt().
				Save(skipCtx); err != nil {
				return changed, fmt.Errorf("failed to revive setting %q: %w", name, err)
			}

			if l != nil {
				l.Info("Revived soft-deleted default setting %q.", name)
			}
			changed++
			continue
		}

		if _, err := client.Setting.Create().SetName(name).SetValue(value).Save(ctx); err != nil {
			// A stale snapshot or a concurrent writer must not abort the
			// remaining defaults; skip this row and keep going.
			if ent.IsConstraintError(err) {
				if l != nil {
					l.Warning("Skip inserting setting %q, it already exists: %s", name, err)
				}
				continue
			}
			return changed, fmt.Errorf("failed to insert default setting %q: %w", name, err)
		}
		changed++
	}

	return changed, nil
}

// NewRawEntClient returns a new ent.Client without additional configurations.
func NewRawEntClient(l logging.Logger, config conf.ConfigProvider) (*ent.Client, error) {
	l.Info("Initializing database connection...")
	dbConfig := config.Database()
	confDBType := dbConfig.Type
	if confDBType == conf.SQLite3DB || confDBType == "" {
		confDBType = conf.SQLiteDB
	}
	if confDBType == conf.MariaDB {
		confDBType = conf.MySqlDB
	}

	var (
		err    error
		client *sql.Driver
	)

	// Check if the database type is supported.
	if confDBType != conf.SQLiteDB && confDBType != conf.MySqlDB && confDBType != conf.PostgresDB {
		return nil, fmt.Errorf("unsupported database type: %s", confDBType)
	}
	// If Database connection string provided, use it directly.
	if dbConfig.DatabaseURL != "" {
		l.Info("Connect to database with connection string")
		client, err = sql.Open(string(confDBType), dbConfig.DatabaseURL)
	} else {

		switch confDBType {
		case conf.SQLiteDB:
			dbFile := util.RelativePath(dbConfig.DBFile)
			l.Info("Connect to SQLite database %q.", dbFile)
			client, err = sql.Open("sqlite3", util.RelativePath(dbConfig.DBFile))
		case conf.PostgresDB:
			l.Info("Connect to Postgres database %q.", dbConfig.Host)
			client, err = sql.Open("postgres", fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%d sslmode=disable",
				dbConfig.Host,
				dbConfig.User,
				dbConfig.Password,
				dbConfig.Name,
				dbConfig.Port))
		case conf.MySqlDB, conf.MsSqlDB:
			l.Info("Connect to MySQL/SQLServer database %q.", dbConfig.Host)
			var host string
			if dbConfig.UnixSocket {
				host = fmt.Sprintf("unix(%s)",
					dbConfig.Host)
			} else {
				host = fmt.Sprintf("(%s:%d)",
					dbConfig.Host,
					dbConfig.Port)
			}

			client, err = sql.Open(string(confDBType), fmt.Sprintf("%s:%s@%s/%s?charset=%s&parseTime=True&loc=Local",
				dbConfig.User,
				dbConfig.Password,
				host,
				dbConfig.Name,
				dbConfig.Charset))
		default:
			return nil, fmt.Errorf("unsupported database type %q", confDBType)
		}

		if err != nil {
			return nil, fmt.Errorf("failed to open database: %w", err)
		}

	}
	// Set connection pool
	db := client.DB()
	db.SetMaxIdleConns(50)
	if confDBType == "sqlite" || confDBType == "UNSET" {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(100)
	}

	// Set timeout
	db.SetConnMaxLifetime(time.Second * 30)

	driverOpt := ent.Driver(client)

	// Enable verbose logging for debug mode.
	if config.System().Debug {
		l.Debug("Debug mode is enabled for DB client.")
		driverOpt = ent.Driver(debug.DebugWithContext(client, func(ctx context.Context, i ...any) {
			logging.FromContext(ctx).Debug(i[0].(string), i[1:]...)
		}))
	}

	return ent.NewClient(driverOpt), nil
}

type sqlite3Driver struct {
	*sqlite.Driver
}

type sqlite3DriverConn interface {
	Exec(string, []driver.Value) (driver.Result, error)
}

func (d sqlite3Driver) Open(name string) (conn driver.Conn, err error) {
	conn, err = d.Driver.Open(name)
	if err != nil {
		return
	}
	_, err = conn.(sqlite3DriverConn).Exec("PRAGMA foreign_keys = ON;", nil)
	if err != nil {
		_ = conn.Close()
	}
	return
}

func init() {
	rawsql.Register("sqlite3", sqlite3Driver{Driver: &sqlite.Driver{}})
}
