package inventory

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/ent/setting"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
)

// ExecuteStatements runs every statement in order and returns the first error.
// Callers use it for additive schema work where partial creation is harmless
// because every statement is idempotent.
func ExecuteStatements(ctx context.Context, client *ent.Client, l logging.Logger, statements []string) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	for _, stmt := range statements {
		if err := drv.Exec(ctx, stmt, []any{}, new(sql.Result)); err != nil {
			if l != nil {
				l.Warning("Failed to execute additive schema statement: %s", err)
			}
			return fmt.Errorf("failed to execute additive schema statement: %w", err)
		}
	}

	return nil
}

// EnsureVASSchema creates tables backing credits, gift codes, storage packs,
// payments and share purchases. Statement order matters because of foreign keys.
func EnsureVASSchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var statements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`gift_codes`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`code`" + ` char(36) NOT NULL,
  ` + "`used`" + ` bool NOT NULL DEFAULT false,
  ` + "`qyt`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`product_props`" + ` json NOT NULL,
  ` + "`used_by`" + ` bigint NULL,
  PRIMARY KEY (` + "`id`" + `),
  UNIQUE KEY ` + "`gift_codes_code`" + ` (` + "`code`" + `),
  CONSTRAINT ` + "`gift_codes_users_used_by`" + ` FOREIGN KEY (` + "`used_by`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`payments`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`trade_no`" + ` text NOT NULL,
  ` + "`product_type`" + ` int NOT NULL DEFAULT 0,
  ` + "`product_props`" + ` json NOT NULL,
  ` + "`provider_id`" + ` char(36) NULL,
  ` + "`name`" + ` text NOT NULL,
  ` + "`price_unit`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`price_mark`" + ` text NULL,
  ` + "`price_id`" + ` text NOT NULL,
  ` + "`provider_reference_id`" + ` text NULL,
  ` + "`price_one_unit`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`qyt`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'created',
  ` + "`anonymous_email`" + ` text NULL,
  ` + "`language`" + ` text NULL,
  ` + "`creator`" + ` bigint NULL,
  PRIMARY KEY (` + "`id`" + `),
  CONSTRAINT ` + "`payments_users_payments`" + ` FOREIGN KEY (` + "`creator`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`storage_packs`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`name`" + ` text NOT NULL,
  ` + "`active_since`" + ` datetime NULL,
  ` + "`expire_at`" + ` datetime NULL,
  ` + "`size`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`user_storage_packs`" + ` bigint NULL,
  PRIMARY KEY (` + "`id`" + `),
  CONSTRAINT ` + "`storage_packs_users_storage_packs`" + ` FOREIGN KEY (` + "`user_storage_packs`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_purchases`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`ticket_id`" + ` char(36) NULL,
  ` + "`payment_id`" + ` bigint NULL,
  ` + "`share_id`" + ` bigint NULL,
  ` + "`user_id`" + ` bigint NULL,
  PRIMARY KEY (` + "`id`" + `),
  UNIQUE KEY ` + "`share_purchases_ticket_id`" + ` (` + "`ticket_id`" + `),
  CONSTRAINT ` + "`share_purchases_payments_share_purchases`" + ` FOREIGN KEY (` + "`payment_id`" + `) REFERENCES ` + "`payments`" + ` (` + "`id`" + `) ON DELETE SET NULL,
  CONSTRAINT ` + "`share_purchases_shares_share_purchases`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE SET NULL,
  CONSTRAINT ` + "`share_purchases_users_share_purchases`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`credit_changes`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`change`" + ` bigint NOT NULL,
  ` + "`balance`" + ` bigint NOT NULL,
  ` + "`reason`" + ` varchar(64) NOT NULL,
  ` + "`detail`" + ` text NULL,
  ` + "`payment_id`" + ` bigint NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`credit_changes_user_id`" + ` (` + "`user_id`" + `, ` + "`id`" + `),
  CONSTRAINT ` + "`credit_changes_users_credit_changes`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`refund_requests`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`payment_id`" + ` bigint NOT NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'pending',
  ` + "`amount`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`channel_id`" + ` varchar(64) NULL,
  ` + "`channel_name`" + ` varchar(128) NULL,
  ` + "`account_info`" + ` text NULL,
  ` + "`qrcode_id`" + ` bigint NULL,
  ` + "`user_note`" + ` text NULL,
  ` + "`admin_note`" + ` text NULL,
  ` + "`calc_snapshot`" + ` text NULL,
  ` + "`handled_by`" + ` bigint NULL,
  ` + "`handled_at`" + ` datetime NULL,
  PRIMARY KEY (` + "`id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`refund_qrcodes`" + ` (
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
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_qrcodes`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`file_id`" + ` bigint NOT NULL,
  ` + "`path`" + ` text NOT NULL,
  ` + "`size`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`mime`" + ` varchar(64) NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`promotion_qrcodes_user_id`" + ` (` + "`user_id`" + `, ` + "`id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		}
	case dialect.Postgres:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS "gift_codes" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "code" uuid NOT NULL,
  "used" bool NOT NULL DEFAULT false,
  "qyt" bigint NOT NULL DEFAULT 0,
  "product_props" jsonb NOT NULL,
  "used_by" bigint NULL REFERENCES "users" ("id") ON DELETE SET NULL,
  PRIMARY KEY ("id"),
  UNIQUE ("code")
)`,
			`CREATE TABLE IF NOT EXISTS "payments" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "trade_no" text NOT NULL,
  "product_type" int NOT NULL DEFAULT 0,
  "product_props" jsonb NOT NULL,
  "provider_id" uuid NULL,
  "name" text NOT NULL,
  "price_unit" bigint NOT NULL DEFAULT 0,
  "price_mark" text NULL,
  "price_id" text NOT NULL,
  "provider_reference_id" text NULL,
  "price_one_unit" bigint NOT NULL DEFAULT 0,
  "qyt" bigint NOT NULL DEFAULT 0,
  "status" varchar(32) NOT NULL DEFAULT 'created',
  "anonymous_email" text NULL,
  "language" text NULL,
  "creator" bigint NULL REFERENCES "users" ("id") ON DELETE SET NULL,
  PRIMARY KEY ("id")
)`,
			`CREATE TABLE IF NOT EXISTS "storage_packs" (
  "id" bigserial NOT NULL,
  "name" text NOT NULL,
  "active_since" timestamptz NULL,
  "expire_at" timestamptz NULL,
  "size" bigint NOT NULL DEFAULT 0,
  "user_storage_packs" bigint NULL REFERENCES "users" ("id") ON DELETE SET NULL,
  PRIMARY KEY ("id")
)`,
			`CREATE TABLE IF NOT EXISTS "share_purchases" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "ticket_id" uuid NULL,
  "payment_id" bigint NULL REFERENCES "payments" ("id") ON DELETE SET NULL,
  "share_id" bigint NULL REFERENCES "shares" ("id") ON DELETE SET NULL,
  "user_id" bigint NULL REFERENCES "users" ("id") ON DELETE SET NULL,
  PRIMARY KEY ("id"),
  UNIQUE ("ticket_id")
)`,
			`CREATE TABLE IF NOT EXISTS "credit_changes" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "user_id" bigint NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
  "change" bigint NOT NULL,
  "balance" bigint NOT NULL,
  "reason" varchar(64) NOT NULL,
  "detail" text NULL,
  "payment_id" bigint NULL,
  PRIMARY KEY ("id")
)`,
			`CREATE INDEX IF NOT EXISTS "credit_changes_user_id" ON "credit_changes" ("user_id", "id")`,
			`CREATE TABLE IF NOT EXISTS "refund_requests" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "payment_id" bigint NOT NULL,
  "user_id" bigint NOT NULL,
  "status" varchar(32) NOT NULL DEFAULT 'pending',
  "amount" bigint NOT NULL DEFAULT 0,
  "channel_id" varchar(64) NULL,
  "channel_name" varchar(128) NULL,
  "account_info" text NULL,
  "qrcode_id" bigint NULL,
  "user_note" text NULL,
  "admin_note" text NULL,
  "calc_snapshot" text NULL,
  "handled_by" bigint NULL,
  "handled_at" timestamptz NULL,
  PRIMARY KEY ("id")
)`,
			`CREATE INDEX IF NOT EXISTS "refund_requests_user_id" ON "refund_requests" ("user_id", "id")`,
			`CREATE TABLE IF NOT EXISTS "refund_qrcodes" (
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
			`CREATE INDEX IF NOT EXISTS "refund_qrcodes_user_id" ON "refund_qrcodes" ("user_id", "id")`,
			`CREATE TABLE IF NOT EXISTS "promotion_qrcodes" (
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
			`CREATE INDEX IF NOT EXISTS "promotion_qrcodes_user_id" ON "promotion_qrcodes" ("user_id", "id")`,
		}
	default:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`gift_codes`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`code`" + ` uuid NOT NULL,
  ` + "`used`" + ` bool NOT NULL DEFAULT (false),
  ` + "`qyt`" + ` integer NOT NULL DEFAULT 0,
  ` + "`product_props`" + ` json NOT NULL,
  ` + "`used_by`" + ` integer NULL,
  CONSTRAINT ` + "`gift_codes_users_used_by`" + ` FOREIGN KEY (` + "`used_by`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS ` + "`gift_codes_code`" + ` ON ` + "`gift_codes`" + ` (` + "`code`" + `)`,
			`CREATE TABLE IF NOT EXISTS ` + "`payments`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`trade_no`" + ` text NOT NULL,
  ` + "`product_type`" + ` integer NOT NULL DEFAULT 0,
  ` + "`product_props`" + ` json NOT NULL,
  ` + "`provider_id`" + ` uuid NULL,
  ` + "`name`" + ` text NOT NULL,
  ` + "`price_unit`" + ` integer NOT NULL DEFAULT 0,
  ` + "`price_mark`" + ` text NULL,
  ` + "`price_id`" + ` text NOT NULL,
  ` + "`provider_reference_id`" + ` text NULL,
  ` + "`price_one_unit`" + ` integer NOT NULL DEFAULT 0,
  ` + "`qyt`" + ` integer NOT NULL DEFAULT 0,
  ` + "`status`" + ` text NOT NULL DEFAULT ('created'),
  ` + "`anonymous_email`" + ` text NULL,
  ` + "`language`" + ` text NULL,
  ` + "`creator`" + ` integer NULL,
  CONSTRAINT ` + "`payments_users_payments`" + ` FOREIGN KEY (` + "`creator`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
)`,
			`CREATE TABLE IF NOT EXISTS ` + "`storage_packs`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`name`" + ` text NOT NULL,
  ` + "`active_since`" + ` datetime NULL,
  ` + "`expire_at`" + ` datetime NULL,
  ` + "`size`" + ` integer NOT NULL DEFAULT 0,
  ` + "`user_storage_packs`" + ` integer NULL,
  CONSTRAINT ` + "`storage_packs_users_storage_packs`" + ` FOREIGN KEY (` + "`user_storage_packs`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
)`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_purchases`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`ticket_id`" + ` uuid NULL,
  ` + "`payment_id`" + ` integer NULL,
  ` + "`share_id`" + ` integer NULL,
  ` + "`user_id`" + ` integer NULL,
  CONSTRAINT ` + "`share_purchases_payments_share_purchases`" + ` FOREIGN KEY (` + "`payment_id`" + `) REFERENCES ` + "`payments`" + ` (` + "`id`" + `) ON DELETE SET NULL,
  CONSTRAINT ` + "`share_purchases_shares_share_purchases`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE SET NULL,
  CONSTRAINT ` + "`share_purchases_users_share_purchases`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS ` + "`share_purchases_ticket_id`" + ` ON ` + "`share_purchases`" + ` (` + "`ticket_id`" + `)`,
			`CREATE TABLE IF NOT EXISTS ` + "`credit_changes`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`user_id`" + ` integer NOT NULL,
  ` + "`change`" + ` integer NOT NULL,
  ` + "`balance`" + ` integer NOT NULL,
  ` + "`reason`" + ` varchar(64) NOT NULL,
  ` + "`detail`" + ` text NULL,
  ` + "`payment_id`" + ` integer NULL,
  CONSTRAINT ` + "`credit_changes_users_credit_changes`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE CASCADE
)`,
			`CREATE INDEX IF NOT EXISTS ` + "`credit_changes_user_id`" + ` ON ` + "`credit_changes`" + ` (` + "`user_id`" + `, ` + "`id`" + `)`,
			`CREATE TABLE IF NOT EXISTS ` + "`refund_requests`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`payment_id`" + ` integer NOT NULL,
  ` + "`user_id`" + ` integer NOT NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'pending',
  ` + "`amount`" + ` integer NOT NULL DEFAULT 0,
  ` + "`channel_id`" + ` varchar(64) NULL,
  ` + "`channel_name`" + ` varchar(128) NULL,
  ` + "`account_info`" + ` text NULL,
  ` + "`qrcode_id`" + ` integer NULL,
  ` + "`user_note`" + ` text NULL,
  ` + "`admin_note`" + ` text NULL,
  ` + "`calc_snapshot`" + ` text NULL,
  ` + "`handled_by`" + ` integer NULL,
  ` + "`handled_at`" + ` datetime NULL
)`,
			`CREATE INDEX IF NOT EXISTS ` + "`refund_requests_user_id`" + ` ON ` + "`refund_requests`" + ` (` + "`user_id`" + `, ` + "`id`" + `)`,
			`CREATE TABLE IF NOT EXISTS ` + "`refund_qrcodes`" + ` (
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
			`CREATE INDEX IF NOT EXISTS ` + "`refund_qrcodes_user_id`" + ` ON ` + "`refund_qrcodes`" + ` (` + "`user_id`" + `, ` + "`id`" + `)`,
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_qrcodes`" + ` (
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
			`CREATE INDEX IF NOT EXISTS ` + "`promotion_qrcodes_user_id`" + ` ON ` + "`promotion_qrcodes`" + ` (` + "`user_id`" + `, ` + "`id`" + `)`,
		}
	}

	if err := ExecuteStatements(ctx, client, l, statements); err != nil {
		return err
	}

	// Older community builds stored Go's zero time for permanent packs. SQLite
	// keeps that sentinel as an ordinary text value, so normalize it to NULL.
	if drv.Dialect() != dialect.Postgres && drv.Dialect() != dialect.MySQL {
		cleanup := `UPDATE storage_packs SET expire_at = NULL WHERE expire_at IS NOT NULL AND expire_at < '1900-01-01 00:00:00'`
		if err := drv.Exec(ctx, cleanup, []any{}, new(sql.Result)); err != nil {
			if l != nil {
				l.Warning("Failed to normalize permanent storage pack expiry: %s", err)
			}
		}
	}

	return nil
}

// EnsureShareACLSchema creates the Pro-only fine grained share permission
// tables together with the ancestor-permission helper table.
func EnsureShareACLSchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var statements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`file_ancestor_permissions`" + ` (
  ` + "`file_id`" + ` bigint NOT NULL,
  ` + "`descendant_permission_id`" + ` bigint NOT NULL,
  PRIMARY KEY (` + "`file_id`" + `, ` + "`descendant_permission_id`" + `),
  CONSTRAINT ` + "`file_ancestor_permissions_file_id`" + ` FOREIGN KEY (` + "`file_id`" + `) REFERENCES ` + "`files`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`file_ancestor_permissions_descendant_permission_id`" + ` FOREIGN KEY (` + "`descendant_permission_id`" + `) REFERENCES ` + "`files`" + ` (` + "`id`" + `) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_builtin_permissions`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`audience`" + ` varchar(32) NOT NULL,
  ` + "`can_list`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_read`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_update`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_create`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_delete`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_share`" + ` bool NOT NULL DEFAULT false,
  ` + "`discoverable`" + ` bool NOT NULL DEFAULT false,
  ` + "`share_id`" + ` bigint NOT NULL,
  PRIMARY KEY (` + "`id`" + `),
  CONSTRAINT ` + "`share_builtin_permissions_shares_builtin_permissions`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_group_permissions`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`can_list`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_read`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_update`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_create`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_delete`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_share`" + ` bool NOT NULL DEFAULT false,
  ` + "`discoverable`" + ` bool NOT NULL DEFAULT false,
  ` + "`group_id`" + ` bigint NOT NULL,
  ` + "`share_id`" + ` bigint NOT NULL,
  PRIMARY KEY (` + "`id`" + `),
  CONSTRAINT ` + "`share_group_permissions_groups_share_permissions`" + ` FOREIGN KEY (` + "`group_id`" + `) REFERENCES ` + "`groups`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`share_group_permissions_shares_group_permissions`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_user_permissions`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`can_list`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_read`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_update`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_create`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_delete`" + ` bool NOT NULL DEFAULT false,
  ` + "`can_share`" + ` bool NOT NULL DEFAULT false,
  ` + "`discoverable`" + ` bool NOT NULL DEFAULT false,
  ` + "`share_id`" + ` bigint NOT NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  PRIMARY KEY (` + "`id`" + `),
  CONSTRAINT ` + "`share_user_permissions_shares_user_permissions`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`share_user_permissions_users_share_permissions`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		}
	case dialect.Postgres:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS "file_ancestor_permissions" (
  "file_id" bigint NOT NULL REFERENCES "files" ("id") ON DELETE CASCADE,
  "descendant_permission_id" bigint NOT NULL REFERENCES "files" ("id") ON DELETE CASCADE,
  PRIMARY KEY ("file_id", "descendant_permission_id")
)`,
			`CREATE TABLE IF NOT EXISTS "share_builtin_permissions" (
  "id" bigserial NOT NULL,
  "audience" varchar(32) NOT NULL,
  "can_list" bool NOT NULL DEFAULT false,
  "can_read" bool NOT NULL DEFAULT false,
  "can_update" bool NOT NULL DEFAULT false,
  "can_create" bool NOT NULL DEFAULT false,
  "can_delete" bool NOT NULL DEFAULT false,
  "can_share" bool NOT NULL DEFAULT false,
  "discoverable" bool NOT NULL DEFAULT false,
  "share_id" bigint NOT NULL REFERENCES "shares" ("id") ON DELETE CASCADE,
  PRIMARY KEY ("id")
)`,
			`CREATE TABLE IF NOT EXISTS "share_group_permissions" (
  "id" bigserial NOT NULL,
  "can_list" bool NOT NULL DEFAULT false,
  "can_read" bool NOT NULL DEFAULT false,
  "can_update" bool NOT NULL DEFAULT false,
  "can_create" bool NOT NULL DEFAULT false,
  "can_delete" bool NOT NULL DEFAULT false,
  "can_share" bool NOT NULL DEFAULT false,
  "discoverable" bool NOT NULL DEFAULT false,
  "group_id" bigint NOT NULL REFERENCES "groups" ("id") ON DELETE CASCADE,
  "share_id" bigint NOT NULL REFERENCES "shares" ("id") ON DELETE CASCADE,
  PRIMARY KEY ("id")
)`,
			`CREATE TABLE IF NOT EXISTS "share_user_permissions" (
  "id" bigserial NOT NULL,
  "can_list" bool NOT NULL DEFAULT false,
  "can_read" bool NOT NULL DEFAULT false,
  "can_update" bool NOT NULL DEFAULT false,
  "can_create" bool NOT NULL DEFAULT false,
  "can_delete" bool NOT NULL DEFAULT false,
  "can_share" bool NOT NULL DEFAULT false,
  "discoverable" bool NOT NULL DEFAULT false,
  "share_id" bigint NOT NULL REFERENCES "shares" ("id") ON DELETE CASCADE,
  "user_id" bigint NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
  PRIMARY KEY ("id")
)`,
		}
	default:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`file_ancestor_permissions`" + ` (
  ` + "`file_id`" + ` integer NOT NULL,
  ` + "`descendant_permission_id`" + ` integer NOT NULL,
  PRIMARY KEY (` + "`file_id`" + `, ` + "`descendant_permission_id`" + `),
  CONSTRAINT ` + "`file_ancestor_permissions_file_id`" + ` FOREIGN KEY (` + "`file_id`" + `) REFERENCES ` + "`files`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`file_ancestor_permissions_descendant_permission_id`" + ` FOREIGN KEY (` + "`descendant_permission_id`" + `) REFERENCES ` + "`files`" + ` (` + "`id`" + `) ON DELETE CASCADE
)`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_builtin_permissions`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`audience`" + ` text NOT NULL,
  ` + "`can_list`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_read`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_update`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_create`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_delete`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_share`" + ` bool NOT NULL DEFAULT (false),
  ` + "`discoverable`" + ` bool NOT NULL DEFAULT (false),
  ` + "`share_id`" + ` integer NOT NULL,
  CONSTRAINT ` + "`share_builtin_permissions_shares_builtin_permissions`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE CASCADE
)`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_group_permissions`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`can_list`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_read`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_update`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_create`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_delete`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_share`" + ` bool NOT NULL DEFAULT (false),
  ` + "`discoverable`" + ` bool NOT NULL DEFAULT (false),
  ` + "`group_id`" + ` integer NOT NULL,
  ` + "`share_id`" + ` integer NOT NULL,
  CONSTRAINT ` + "`share_group_permissions_groups_share_permissions`" + ` FOREIGN KEY (` + "`group_id`" + `) REFERENCES ` + "`groups`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`share_group_permissions_shares_group_permissions`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE CASCADE
)`,
			`CREATE TABLE IF NOT EXISTS ` + "`share_user_permissions`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`can_list`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_read`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_update`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_create`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_delete`" + ` bool NOT NULL DEFAULT (false),
  ` + "`can_share`" + ` bool NOT NULL DEFAULT (false),
  ` + "`discoverable`" + ` bool NOT NULL DEFAULT (false),
  ` + "`share_id`" + ` integer NOT NULL,
  ` + "`user_id`" + ` integer NOT NULL,
  CONSTRAINT ` + "`share_user_permissions_shares_user_permissions`" + ` FOREIGN KEY (` + "`share_id`" + `) REFERENCES ` + "`shares`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`share_user_permissions_users_share_permissions`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE CASCADE
)`,
		}
	}

	return ExecuteStatements(ctx, client, l, statements)
}

// EnsureGroupPolicySchema creates the many-to-many storage policy binding used
// by Pro groups, plus load balancing policy weights.
func EnsureGroupPolicySchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var statements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`group_storage_policies`" + ` (
  ` + "`group_id`" + ` bigint NOT NULL,
  ` + "`storage_policy_id`" + ` bigint NOT NULL,
  PRIMARY KEY (` + "`group_id`" + `, ` + "`storage_policy_id`" + `),
  CONSTRAINT ` + "`group_storage_policies_group_id`" + ` FOREIGN KEY (` + "`group_id`" + `) REFERENCES ` + "`groups`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`group_storage_policies_storage_policy_id`" + ` FOREIGN KEY (` + "`storage_policy_id`" + `) REFERENCES ` + "`storage_policies`" + ` (` + "`id`" + `) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`policy_load_balances`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`weight`" + ` int NOT NULL DEFAULT 1,
  ` + "`storage_policy_id`" + ` bigint NOT NULL,
  ` + "`load_balance_id`" + ` bigint NOT NULL,
  PRIMARY KEY (` + "`id`" + `),
  CONSTRAINT ` + "`policy_load_balances_storage_policies_policy`" + ` FOREIGN KEY (` + "`storage_policy_id`" + `) REFERENCES ` + "`storage_policies`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`policy_load_balances_storage_policies_target`" + ` FOREIGN KEY (` + "`load_balance_id`" + `) REFERENCES ` + "`storage_policies`" + ` (` + "`id`" + `) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		}
	case dialect.Postgres:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS "group_storage_policies" (
  "group_id" bigint NOT NULL REFERENCES "groups" ("id") ON DELETE CASCADE,
  "storage_policy_id" bigint NOT NULL REFERENCES "storage_policies" ("id") ON DELETE CASCADE,
  PRIMARY KEY ("group_id", "storage_policy_id")
)`,
			`CREATE TABLE IF NOT EXISTS "policy_load_balances" (
  "id" bigserial NOT NULL,
  "weight" int NOT NULL DEFAULT 1,
  "storage_policy_id" bigint NOT NULL REFERENCES "storage_policies" ("id") ON DELETE CASCADE,
  "load_balance_id" bigint NOT NULL REFERENCES "storage_policies" ("id") ON DELETE CASCADE,
  PRIMARY KEY ("id")
)`,
		}
	default:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`group_storage_policies`" + ` (
  ` + "`group_id`" + ` integer NOT NULL,
  ` + "`storage_policy_id`" + ` integer NOT NULL,
  PRIMARY KEY (` + "`group_id`" + `, ` + "`storage_policy_id`" + `),
  CONSTRAINT ` + "`group_storage_policies_group_id`" + ` FOREIGN KEY (` + "`group_id`" + `) REFERENCES ` + "`groups`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`group_storage_policies_storage_policy_id`" + ` FOREIGN KEY (` + "`storage_policy_id`" + `) REFERENCES ` + "`storage_policies`" + ` (` + "`id`" + `) ON DELETE CASCADE
)`,
			`CREATE TABLE IF NOT EXISTS ` + "`policy_load_balances`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`weight`" + ` integer NOT NULL DEFAULT 1,
  ` + "`storage_policy_id`" + ` integer NOT NULL,
  ` + "`load_balance_id`" + ` integer NOT NULL,
  CONSTRAINT ` + "`policy_load_balances_storage_policies_policy`" + ` FOREIGN KEY (` + "`storage_policy_id`" + `) REFERENCES ` + "`storage_policies`" + ` (` + "`id`" + `) ON DELETE CASCADE,
  CONSTRAINT ` + "`policy_load_balances_storage_policies_target`" + ` FOREIGN KEY (` + "`load_balance_id`" + `) REFERENCES ` + "`storage_policies`" + ` (` + "`id`" + `) ON DELETE CASCADE
)`,
		}
	}

	return ExecuteStatements(ctx, client, l, statements)
}

// MigrateVASProductTypes converts orders written with the community
// edition's original product type order to the target wire values. The migration is
// recorded in settings so repeated boots never reinterpret already migrated
// orders again.
func MigrateVASProductTypes(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	const versionKey = "vas_product_type_version"
	stored, err := client.Setting.Query().Where(setting.Name(versionKey)).Only(ctx)
	if err == nil && stored.Value == "1" {
		return nil
	}
	versionMissing := ent.IsNotFound(err)
	if err != nil && !versionMissing {
		return fmt.Errorf("failed to read VAS product type migration version: %w", err)
	}

	tx, err := client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("failed to start VAS product type migration: %w", err)
	}

	query, args := "UPDATE payments SET product_type = CASE product_type WHEN 0 THEN 4 WHEN 1 THEN 3 WHEN 3 THEN 1 ELSE product_type END WHERE product_type IN (0, 1, 3)", []any{}
	if drv.Dialect() == dialect.Postgres {
		query = "UPDATE payments SET product_type = CASE product_type WHEN 0 THEN 4 WHEN 1 THEN 3 WHEN 3 THEN 1 ELSE product_type END WHERE product_type IN (0, 1, 3)"
	}
	var res sql.Result
	if err := tx.Client().Driver().Exec(ctx, query, args, &res); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("failed to migrate VAS product types: %w", err)
	}

	if versionMissing {
		if _, createErr := tx.Setting.Create().SetName(versionKey).SetValue("1").Save(ctx); createErr != nil {
			_ = tx.Rollback()
			return fmt.Errorf("failed to record VAS product type migration: %w", createErr)
		}
	} else if err := tx.Setting.Update().Where(setting.Name(versionKey)).SetValue("1").Exec(ctx); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("failed to record VAS product type migration: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit VAS product type migration: %w", err)
	}
	if l != nil {
		l.Info("Migrated VAS product types to Pro-compatible values.")
	}
	return nil
}

// EnsureOpenIDsSchema creates the upstream open_ids table. This implementation keeps
// external_identities as the full profile store and mirrors links into open_ids
// so databases remain interchangeable with Pro installations.
func EnsureOpenIDsSchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var statements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		statements = []string{`
CREATE TABLE IF NOT EXISTS ` + "`open_ids`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`provider`" + ` int NOT NULL,
  ` + "`sub`" + ` text NOT NULL,
  ` + "`user_id`" + ` bigint NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`open_ids_user_id`" + ` (` + "`user_id`" + `),
  KEY ` + "`open_ids_provider_sub`" + ` (` + "`provider`" + `, ` + "`sub`" + `(191)),
  CONSTRAINT ` + "`open_ids_users_open_id`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`}
	case dialect.Postgres:
		statements = []string{`
CREATE TABLE IF NOT EXISTS "open_ids" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "provider" integer NOT NULL,
  "sub" text NOT NULL,
  "user_id" bigint NULL REFERENCES "users" ("id") ON DELETE SET NULL,
  PRIMARY KEY ("id")
);
CREATE INDEX IF NOT EXISTS "open_ids_user_id" ON "open_ids" ("user_id");
CREATE INDEX IF NOT EXISTS "open_ids_provider_sub" ON "open_ids" ("provider", "sub")`}
	default:
		statements = []string{`
CREATE TABLE IF NOT EXISTS ` + "`open_ids`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`provider`" + ` integer NOT NULL,
  ` + "`sub`" + ` text NOT NULL,
  ` + "`user_id`" + ` integer NULL,
  CONSTRAINT ` + "`open_ids_users_open_id`" + ` FOREIGN KEY (` + "`user_id`" + `) REFERENCES ` + "`users`" + ` (` + "`id`" + `) ON DELETE SET NULL
)`,
			`CREATE INDEX IF NOT EXISTS ` + "`open_ids_user_id`" + ` ON ` + "`open_ids`" + ` (` + "`user_id`" + `)`,
			`CREATE INDEX IF NOT EXISTS ` + "`open_ids_provider_sub`" + ` ON ` + "`open_ids`" + ` (` + "`provider`" + `, ` + "`sub`" + `)`}
	}

	for _, stmt := range statements {
		if err := drv.Exec(ctx, stmt, []any{}, new(sql.Result)); err != nil {
			if l != nil {
				l.Warning("Failed to ensure open_ids schema: %s", err)
			}
			return fmt.Errorf("failed to ensure open_ids schema: %w", err)
		}
	}

	return nil
}

// EnsureProColumns adds the Pro-only columns on users and shares. Each dialect
// gets an explicit statement because column types differ; the idempotency is
// provided by existsColumn, so repeated boots stay silent.
func EnsureProColumns(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	type column struct {
		table string
		name  string
		mysql string
		pg    string
		other string
	}

	columns := []column{
		{"users", "credit", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"users", "group_expires", "DATETIME NULL", "timestamptz NULL", "datetime NULL"},
		{"users", "notify_date", "DATETIME NULL", "timestamptz NULL", "datetime NULL"},
		{"users", "unmanaged_email", "TINYINT(1) NULL", "bool NULL", "bool NULL"},
		{"users", "previous_group", "BIGINT NULL", "bigint NULL", "integer NULL"},
		{"shares", "price", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"shares", "permissions", "JSON NULL", "jsonb NULL", "json NULL"},
		{"direct_links", "type", "INT NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"direct_links", "password_hash", "VARCHAR(255) NULL", "varchar NULL", "text NULL"},
		{"direct_links", "password_scope", "INT NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"files", "permissions", "JSON NULL", "jsonb NULL", "json NULL"},
	}

	for _, col := range columns {
		exists, err := existsColumn(ctx, client, col.table, col.name)
		if err != nil {
			if l != nil {
				l.Warning("Failed to inspect %s.%s: %s", col.table, col.name, err)
			}
			continue
		}
		if exists {
			continue
		}

		var stmt string
		switch drv.Dialect() {
		case dialect.MySQL:
			stmt = "ALTER TABLE `" + col.table + "` ADD COLUMN `" + col.name + "` " + col.mysql
		case dialect.Postgres:
			stmt = `ALTER TABLE "` + col.table + `" ADD COLUMN "` + col.name + `" ` + col.pg
		default:
			stmt = `ALTER TABLE "` + col.table + `" ADD COLUMN "` + col.name + `" ` + col.other
		}

		if err := ExecuteStatements(ctx, client, l, []string{stmt}); err != nil {
			if l != nil {
				l.Warning("Failed to add column %s.%s: %s", col.table, col.name, err)
			}
		}
	}

	// Early builds declared payments.status as ENUM. Later states such as
	// "fulfilling" are rejected by strict mode, so a paid order can never be
	// fulfilled. Widen the column to VARCHAR when it is still an ENUM; ENUM
	// values are converted to the equivalent strings automatically.
	if err := widenPaymentStatusEnum(ctx, client, l); err != nil && l != nil {
		l.Warning("Failed to widen payments.status: %s", err)
	}

	// Databases migrated from Pro carry the price in price_points while the
	// This schema reads price. Backfill once so migrated paid shares keep their
	// price instead of silently becoming free.
	if err := backfillSharePrice(ctx, client, l); err != nil && l != nil {
		l.Warning("Failed to backfill share price: %s", err)
	}

	// The custom guest home page can easily exceed 64 KB; MySQL TEXT columns
	// would reject or silently truncate it.
	if err := ensureSettingsValueCapacity(ctx, client, l); err != nil && l != nil {
		l.Warning("Failed to widen settings.value: %s", err)
	}

	return nil
}

// ensureSettingsValueCapacity upgrades the settings value column from TEXT
// (64 KB in MySQL) to MEDIUMTEXT so large custom guest home pages fit.
// SQLite and Postgres TEXT columns are unlimited already.
func ensureSettingsValueCapacity(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv.Dialect() != dialect.MySQL {
		return nil
	}

	rows := new(entsql.Rows)
	query := "SELECT data_type FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'settings' AND column_name = 'value'"
	if err := drv.Query(ctx, query, []any{}, rows); err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return rows.Err()
	}
	var dataType string
	if err := rows.Scan(&dataType); err != nil {
		return err
	}
	if dataType != "text" {
		return nil
	}

	if err := drv.Exec(ctx, "ALTER TABLE `settings` MODIFY `value` MEDIUMTEXT NOT NULL", nil, new(sql.Result)); err != nil {
		return err
	}
	if l != nil {
		l.Info("settings.value widened to MEDIUMTEXT")
	}
	return nil
}

// EnsureVASColumns adds VAS columns that earlier builds created without. The
// VAS tables are created with CREATE TABLE IF NOT EXISTS, which never alters an
// existing table, so installations upgraded from an earlier build keep the old
// column set and every query referencing a new column fails.
func EnsureVASColumns(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	type column struct {
		table string
		name  string
		mysql string
		pg    string
		other string
	}

	columns := []column{
		{"payments", "product_type", "INT NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"payments", "product_props", "JSON NULL", "jsonb NULL", "text NULL"},
		{"payments", "provider_id", "CHAR(36) NULL", "varchar(36) NULL", "text NULL"},
		{"payments", "price_mark", "TEXT NULL", "text NULL", "text NULL"},
		{"payments", "price_id", "TEXT NULL", "text NULL", "text NULL"},
		{"payments", "provider_reference_id", "TEXT NULL", "text NULL", "text NULL"},
		{"payments", "price_one_unit", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"payments", "qyt", "BIGINT NOT NULL DEFAULT 1", "bigint NOT NULL DEFAULT 1", "integer NOT NULL DEFAULT 1"},
		{"payments", "status", "VARCHAR(32) NOT NULL DEFAULT 'created'", "varchar(32) NOT NULL DEFAULT 'created'", "text NOT NULL DEFAULT 'created'"},
		{"payments", "anonymous_email", "TEXT NULL", "text NULL", "text NULL"},
		{"payments", "language", "TEXT NULL", "text NULL", "text NULL"},
		{"payments", "creator", "BIGINT NULL", "bigint NULL", "integer NULL"},
		{"payments", "deleted_at", "DATETIME NULL", "timestamptz NULL", "datetime NULL"},
		{"credit_changes", "balance", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"credit_changes", "reason", "TEXT NULL", "text NULL", "text NULL"},
		{"credit_changes", "detail", "TEXT NULL", "text NULL", "text NULL"},
		{"credit_changes", "payment_id", "BIGINT NULL", "bigint NULL", "integer NULL"},
		{"storage_packs", "active_since", "DATETIME NULL", "timestamptz NULL", "datetime NULL"},
		{"storage_packs", "expire_at", "DATETIME NULL", "timestamptz NULL", "datetime NULL"},
		{"storage_packs", "size", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"storage_packs", "user_storage_packs", "BIGINT NULL", "bigint NULL", "integer NULL"},
		{"storage_packs", "payment_id", "BIGINT NULL", "bigint NULL", "integer NULL"},
		// Renewal support: sku_id records which SKU the pack was bought from so
		// a renewal can only target a pack of the same spec; renew_log keeps the
		// list of renewal segments (JSON) so a refund can subtract exactly the
		// days it granted and delete the segments it appended.
		{"storage_packs", "sku_id", "TEXT NULL", "text NULL", "text NULL"},
		{"storage_packs", "renew_log", "TEXT NULL", "text NULL", "text NULL"},
		// group_sku records the SKU the current group subscription was bought
		// from, so buying the same group with a different spec can be detected.
		{"users", "group_sku", "TEXT NULL", "text NULL", "text NULL"},
		{"gift_codes", "used", "TINYINT(1) NOT NULL DEFAULT 0", "bool NOT NULL DEFAULT false", "bool NOT NULL DEFAULT 0"},
		{"gift_codes", "qyt", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "integer NOT NULL DEFAULT 0"},
		{"gift_codes", "product_props", "JSON NULL", "jsonb NULL", "text NULL"},
		{"gift_codes", "used_by", "BIGINT NULL", "bigint NULL", "integer NULL"},
		{"gift_codes", "deleted_at", "DATETIME NULL", "timestamptz NULL", "datetime NULL"},
		{"share_purchases", "deleted_at", "DATETIME NULL", "timestamptz NULL", "datetime NULL"},
		{"share_purchases", "ticket_id", "CHAR(36) NULL", "varchar(36) NULL", "text NULL"},
		{"share_purchases", "payment_id", "BIGINT NULL", "bigint NULL", "integer NULL"},
		{"share_purchases", "share_id", "BIGINT NULL", "bigint NULL", "integer NULL"},
		{"share_purchases", "user_id", "BIGINT NULL", "bigint NULL", "integer NULL"},
	}

	for _, col := range columns {
		exists, err := existsColumn(ctx, client, col.table, col.name)
		if err != nil {
			if l != nil {
				l.Warning("Failed to inspect %s.%s: %s", col.table, col.name, err)
			}
			continue
		}
		if exists {
			continue
		}

		var stmt string
		switch drv.Dialect() {
		case dialect.MySQL:
			stmt = "ALTER TABLE `" + col.table + "` ADD COLUMN `" + col.name + "` " + col.mysql
		case dialect.Postgres:
			stmt = `ALTER TABLE "` + col.table + `" ADD COLUMN "` + col.name + `" ` + col.pg
		default:
			stmt = `ALTER TABLE "` + col.table + `" ADD COLUMN "` + col.name + `" ` + col.other
		}

		if err := ExecuteStatements(ctx, client, l, []string{stmt}); err != nil {
			if l != nil {
				l.Warning("Failed to add column %s.%s: %s", col.table, col.name, err)
			}
		}
	}
	return nil
}

// backfillSharePrice copies price_points into the price column for
// rows that have not been touched yet. It is a no-op when price_points is
// absent or already mirrored.
func backfillSharePrice(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	hasPrice, err := existsColumn(ctx, client, "shares", "price")
	if err != nil || !hasPrice {
		return err
	}
	hasPoints, err := existsColumn(ctx, client, "shares", "price_points")
	if err != nil || !hasPoints {
		return err
	}

	return ExecuteStatements(ctx, client, l, []string{
		`UPDATE shares SET price = price_points WHERE COALESCE(price, 0) = 0 AND COALESCE(price_points, 0) > 0`,
	})
}

func widenPaymentStatusEnum(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil || drv.Dialect() != dialect.MySQL {
		return nil
	}

	rows := new(entsql.Rows)
	query := "SELECT data_type FROM information_schema.columns WHERE table_schema = DATABASE() " +
		"AND table_name = 'payments' AND column_name = 'status'"
	if err := drv.Query(ctx, query, []any{}, rows); err != nil {
		return fmt.Errorf("failed to inspect payments.status: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil
	}
	var dataType string
	if err := rows.Scan(&dataType); err != nil {
		return fmt.Errorf("failed to scan payments.status type: %w", err)
	}
	if dataType != "enum" {
		return nil
	}

	return ExecuteStatements(ctx, client, l, []string{
		"ALTER TABLE `payments` MODIFY COLUMN `status` VARCHAR(32) NOT NULL DEFAULT 'created'",
	})
}

// existsColumn reports whether table already has the given column. Unknown
// dialects fall back to "assume present" so the ALTER is simply skipped.
func existsColumn(ctx context.Context, client *ent.Client, table, column string) (bool, error) {
	drv := client.Driver()
	if drv == nil {
		return true, nil
	}

	var (
		query string
		args  = []any{column}
	)
	switch drv.Dialect() {
	case dialect.MySQL:
		query = "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?"
		args = []any{table, column}
	case dialect.Postgres:
		query = "SELECT COUNT(*) FROM information_schema.columns WHERE table_name = $1 AND column_name = $2"
		args = []any{table, column}
	default:
		query = "SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?"
		args = []any{table, column}
	}

	rows := new(entsql.Rows)
	if err := drv.Query(ctx, query, args, rows); err != nil {
		return false, err
	}
	defer rows.Close()

	if !rows.Next() {
		return false, rows.Err()
	}

	var count int
	if err := rows.Scan(&count); err != nil {
		return false, err
	}

	return count > 0, rows.Err()
}
