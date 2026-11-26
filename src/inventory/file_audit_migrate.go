package inventory

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
)

// EnsureFileAuditSchema creates the file audit tables when they are missing.
//
// ent's Schema.Create performs a diff against the current database, which can drop
// tables that are not part of the current schema. To stay additive and safe for
// databases created by other editions, the tables are created with explicit
// CREATE TABLE IF NOT EXISTS statements instead.
func EnsureFileAuditSchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var statements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		statements = fileAuditStatementsMySQL()
	case dialect.Postgres:
		statements = fileAuditStatementsPostgres()
	default:
		statements = fileAuditStatementsSQLite()
	}

	for _, stmt := range statements {
		if err := drv.Exec(ctx, stmt, []any{}, new(sql.Result)); err != nil {
			if l != nil {
				l.Warning("Failed to ensure file audit schema: %s", err)
			}
			return fmt.Errorf("failed to ensure file audit schema: %w", err)
		}
	}

	return nil
}

func fileAuditStatementsMySQL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS ` + "`file_audit_records`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`file_id`" + ` bigint NOT NULL,
  ` + "`owner_id`" + ` bigint NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'normal',
  ` + "`reason`" + ` text NULL,
  ` + "`permissions`" + ` text NULL,
  ` + "`marked_by`" + ` bigint NULL,
  ` + "`marked_at`" + ` datetime NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`file_audit_records_file_id`" + ` (` + "`file_id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS ` + "`file_audit_appeals`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`record_id`" + ` bigint NULL,
  ` + "`file_id`" + ` bigint NOT NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`reason`" + ` text NULL,
  ` + "`attachments`" + ` text NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'pending',
  ` + "`admin_note`" + ` text NULL,
  ` + "`handled_by`" + ` bigint NULL,
  ` + "`handled_at`" + ` datetime NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`file_audit_appeals_file_id`" + ` (` + "`file_id`" + `),
  KEY ` + "`file_audit_appeals_user_id`" + ` (` + "`user_id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS ` + "`file_audit_appeal_images`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`file_id`" + ` bigint NOT NULL,
  ` + "`path`" + ` text NOT NULL,
  ` + "`size`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`mime`" + ` varchar(64) NULL,
  PRIMARY KEY (` + "`id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	}
}

func fileAuditStatementsPostgres() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS "file_audit_records" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "file_id" bigint NOT NULL,
  "owner_id" bigint NULL,
  "status" varchar(32) NOT NULL DEFAULT 'normal',
  "reason" text NULL,
  "permissions" text NULL,
  "marked_by" bigint NULL,
  "marked_at" timestamptz NULL,
  PRIMARY KEY ("id")
)`,
		`CREATE INDEX IF NOT EXISTS "file_audit_records_file_id" ON "file_audit_records" ("file_id")`,
		`CREATE TABLE IF NOT EXISTS "file_audit_appeals" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "record_id" bigint NULL,
  "file_id" bigint NOT NULL,
  "user_id" bigint NOT NULL,
  "reason" text NULL,
  "attachments" text NULL,
  "status" varchar(32) NOT NULL DEFAULT 'pending',
  "admin_note" text NULL,
  "handled_by" bigint NULL,
  "handled_at" timestamptz NULL,
  PRIMARY KEY ("id")
)`,
		`CREATE INDEX IF NOT EXISTS "file_audit_appeals_file_id" ON "file_audit_appeals" ("file_id")`,
		`CREATE INDEX IF NOT EXISTS "file_audit_appeals_user_id" ON "file_audit_appeals" ("user_id")`,
		`CREATE TABLE IF NOT EXISTS "file_audit_appeal_images" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "user_id" bigint NOT NULL,
  "file_id" bigint NOT NULL,
  "path" text NOT NULL,
  "size" bigint NOT NULL DEFAULT 0,
  "mime" varchar(64) NULL,
  PRIMARY KEY ("id")
)`,
	}
}

func fileAuditStatementsSQLite() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS ` + "`file_audit_records`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`file_id`" + ` integer NOT NULL,
  ` + "`owner_id`" + ` integer NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'normal',
  ` + "`reason`" + ` text NULL,
  ` + "`permissions`" + ` text NULL,
  ` + "`marked_by`" + ` integer NULL,
  ` + "`marked_at`" + ` datetime NULL
)`,
		`CREATE INDEX IF NOT EXISTS "file_audit_records_file_id" ON "file_audit_records" ("file_id")`,
		`CREATE TABLE IF NOT EXISTS ` + "`file_audit_appeals`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`record_id`" + ` integer NULL,
  ` + "`file_id`" + ` integer NOT NULL,
  ` + "`user_id`" + ` integer NOT NULL,
  ` + "`reason`" + ` text NULL,
  ` + "`attachments`" + ` text NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'pending',
  ` + "`admin_note`" + ` text NULL,
  ` + "`handled_by`" + ` integer NULL,
  ` + "`handled_at`" + ` datetime NULL
)`,
		`CREATE INDEX IF NOT EXISTS "file_audit_appeals_file_id" ON "file_audit_appeals" ("file_id")`,
		`CREATE INDEX IF NOT EXISTS "file_audit_appeals_user_id" ON "file_audit_appeals" ("user_id")`,
		`CREATE TABLE IF NOT EXISTS ` + "`file_audit_appeal_images`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`user_id`" + ` integer NOT NULL,
  ` + "`file_id`" + ` integer NOT NULL,
  ` + "`path`" + ` text NOT NULL,
  ` + "`size`" + ` integer NOT NULL DEFAULT 0,
  ` + "`mime`" + ` varchar(64) NULL
)`,
	}
}
