package inventory

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
)

// EnsureRealnameSchema creates the tables backing the real-name verification
// feature. It is additive and idempotent, so it is safe to run on every boot
// and never alters existing tables.
func EnsureRealnameSchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var statements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`realname_templates`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`name`" + ` varchar(128) NOT NULL,
  ` + "`description`" + ` text NULL,
  ` + "`provider`" + ` varchar(64) NOT NULL DEFAULT 'ojwyun',
  ` + "`methods`" + ` text NOT NULL,
  ` + "`price`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`price_unit`" + ` varchar(32) NOT NULL DEFAULT 'credit',
  ` + "`price_mark`" + ` text NULL,
  ` + "`free_count`" + ` int NOT NULL DEFAULT 0,
  ` + "`valid_months`" + ` int NOT NULL DEFAULT 0,
  ` + "`h5_type`" + ` int NOT NULL DEFAULT 1,
  ` + "`notice`" + ` text NULL,
  ` + "`sort`" + ` int NOT NULL DEFAULT 0,
  ` + "`preview_required`" + ` bool NOT NULL DEFAULT false,
  ` + "`enabled`" + ` bool NOT NULL DEFAULT true,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`realname_templates_enabled`" + ` (` + "`enabled`" + `, ` + "`sort`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`realname_verifications`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`template_id`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`provider`" + ` varchar(64) NOT NULL DEFAULT '',
  ` + "`method`" + ` varchar(32) NOT NULL DEFAULT '',
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'pending',
  ` + "`real_name_enc`" + ` text NULL,
  ` + "`real_name_mask`" + ` varchar(128) NULL,
  ` + "`id_card_enc`" + ` text NULL,
  ` + "`id_card_mask`" + ` varchar(64) NULL,
  ` + "`id_card_valid_from`" + ` datetime NULL,
  ` + "`id_card_valid_to`" + ` datetime NULL,
  ` + "`token`" + ` varchar(128) NULL,
  ` + "`provider_ref`" + ` varchar(128) NULL,
  ` + "`order_id`" + ` bigint NULL,
  ` + "`fee`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`verified_at`" + ` datetime NULL,
  ` + "`expires_at`" + ` datetime NULL,
  ` + "`fail_reason`" + ` text NULL,
  ` + "`extra`" + ` json NULL,
  PRIMARY KEY (` + "`id`" + `),
  UNIQUE KEY ` + "`realname_verifications_token`" + ` (` + "`token`" + `),
  KEY ` + "`realname_verifications_user`" + ` (` + "`user_id`" + `, ` + "`status`" + `),
  KEY ` + "`realname_verifications_status`" + ` (` + "`status`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`realname_operation_logs`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`verification_id`" + ` bigint NULL,
  ` + "`user_id`" + ` bigint NULL,
  ` + "`operator_id`" + ` bigint NULL,
  ` + "`action`" + ` varchar(32) NOT NULL,
  ` + "`detail`" + ` text NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`realname_logs_verification`" + ` (` + "`verification_id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		}
	case dialect.Postgres:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS "realname_templates" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "name" varchar(128) NOT NULL,
  "description" text NULL,
  "provider" varchar(64) NOT NULL DEFAULT 'ojwyun',
  "methods" text NOT NULL,
  "price" bigint NOT NULL DEFAULT 0,
  "price_unit" varchar(32) NOT NULL DEFAULT 'credit',
  "price_mark" text NULL,
  "free_count" int NOT NULL DEFAULT 0,
  "valid_months" int NOT NULL DEFAULT 0,
  "h5_type" int NOT NULL DEFAULT 1,
  "notice" text NULL,
  "sort" int NOT NULL DEFAULT 0,
  "preview_required" boolean NOT NULL DEFAULT false,
  "enabled" bool NOT NULL DEFAULT true,
  PRIMARY KEY ("id")
)`,
			`CREATE INDEX IF NOT EXISTS "realname_templates_enabled" ON "realname_templates" ("enabled", "sort")`,
			`CREATE TABLE IF NOT EXISTS "realname_verifications" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "user_id" bigint NOT NULL,
  "template_id" bigint NOT NULL DEFAULT 0,
  "provider" varchar(64) NOT NULL DEFAULT '',
  "method" varchar(32) NOT NULL DEFAULT '',
  "status" varchar(32) NOT NULL DEFAULT 'pending',
  "real_name_enc" text NULL,
  "real_name_mask" varchar(128) NULL,
  "id_card_enc" text NULL,
  "id_card_mask" varchar(64) NULL,
  "id_card_valid_from" timestamptz NULL,
  "id_card_valid_to" timestamptz NULL,
  "token" varchar(128) NULL,
  "provider_ref" varchar(128) NULL,
  "order_id" bigint NULL,
  "fee" bigint NOT NULL DEFAULT 0,
  "verified_at" timestamptz NULL,
  "expires_at" timestamptz NULL,
  "fail_reason" text NULL,
  "extra" jsonb NULL,
  PRIMARY KEY ("id"),
  UNIQUE ("token")
)`,
			`CREATE INDEX IF NOT EXISTS "realname_verifications_user" ON "realname_verifications" ("user_id", "status")`,
			`CREATE INDEX IF NOT EXISTS "realname_verifications_status" ON "realname_verifications" ("status")`,
			`CREATE TABLE IF NOT EXISTS "realname_operation_logs" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "verification_id" bigint NULL,
  "user_id" bigint NULL,
  "operator_id" bigint NULL,
  "action" varchar(32) NOT NULL,
  "detail" text NULL,
  PRIMARY KEY ("id")
)`,
			`CREATE INDEX IF NOT EXISTS "realname_logs_verification" ON "realname_operation_logs" ("verification_id")`,
		}
	default:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`realname_templates`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`name`" + ` text NOT NULL,
  ` + "`description`" + ` text NULL,
  ` + "`provider`" + ` text NOT NULL DEFAULT ('ojwyun'),
  ` + "`methods`" + ` text NOT NULL,
  ` + "`price`" + ` integer NOT NULL DEFAULT 0,
  ` + "`price_unit`" + ` text NOT NULL DEFAULT ('credit'),
  ` + "`price_mark`" + ` text NULL,
  ` + "`free_count`" + ` integer NOT NULL DEFAULT 0,
  ` + "`valid_months`" + ` integer NOT NULL DEFAULT 0,
  ` + "`h5_type`" + ` integer NOT NULL DEFAULT 1,
  ` + "`notice`" + ` text NULL,
  ` + "`sort`" + ` integer NOT NULL DEFAULT 0,
  ` + "`preview_required`" + ` bool NOT NULL DEFAULT (false),
  ` + "`enabled`" + ` bool NOT NULL DEFAULT (true)
)`,
			`CREATE INDEX IF NOT EXISTS ` + "`realname_templates_enabled`" + ` ON ` + "`realname_templates`" + ` (` + "`enabled`" + `, ` + "`sort`" + `)`,
			`CREATE TABLE IF NOT EXISTS ` + "`realname_verifications`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`user_id`" + ` integer NOT NULL,
  ` + "`template_id`" + ` integer NOT NULL DEFAULT 0,
  ` + "`provider`" + ` text NOT NULL DEFAULT (''),
  ` + "`method`" + ` text NOT NULL DEFAULT (''),
  ` + "`status`" + ` text NOT NULL DEFAULT ('pending'),
  ` + "`real_name_enc`" + ` text NULL,
  ` + "`real_name_mask`" + ` text NULL,
  ` + "`id_card_enc`" + ` text NULL,
  ` + "`id_card_mask`" + ` text NULL,
  ` + "`id_card_valid_from`" + ` datetime NULL,
  ` + "`id_card_valid_to`" + ` datetime NULL,
  ` + "`token`" + ` text NULL,
  ` + "`provider_ref`" + ` text NULL,
  ` + "`order_id`" + ` integer NULL,
  ` + "`fee`" + ` integer NOT NULL DEFAULT 0,
  ` + "`verified_at`" + ` datetime NULL,
  ` + "`expires_at`" + ` datetime NULL,
  ` + "`fail_reason`" + ` text NULL,
  ` + "`extra`" + ` text NULL
)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS ` + "`realname_verifications_token`" + ` ON ` + "`realname_verifications`" + ` (` + "`token`" + `)`,
			`CREATE INDEX IF NOT EXISTS ` + "`realname_verifications_user`" + ` ON ` + "`realname_verifications`" + ` (` + "`user_id`" + `, ` + "`status`" + `)`,
			`CREATE INDEX IF NOT EXISTS ` + "`realname_verifications_status`" + ` ON ` + "`realname_verifications`" + ` (` + "`status`" + `)`,
			`CREATE TABLE IF NOT EXISTS ` + "`realname_operation_logs`" + ` (
  ` + "`id`" + ` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`verification_id`" + ` integer NULL,
  ` + "`user_id`" + ` integer NULL,
  ` + "`operator_id`" + ` integer NULL,
  ` + "`action`" + ` text NOT NULL,
  ` + "`detail`" + ` text NULL
)`,
			`CREATE INDEX IF NOT EXISTS ` + "`realname_logs_verification`" + ` ON ` + "`realname_operation_logs`" + ` (` + "`verification_id`" + `)`,
		}
	}

	for _, stmt := range statements {
		var res sql.Result
		if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil {
			return fmt.Errorf("failed to ensure realname schema: %w", err)
		}
	}

	// Best-effort column additions for installations where the real-name
	// tables were created by an earlier build without these columns. Failures
	// (for example "duplicate column") are expected and ignored.
	var patchStatements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		patchStatements = []string{
			"ALTER TABLE `realname_templates` ADD COLUMN `h5_type` int NOT NULL DEFAULT 1",
			"ALTER TABLE `realname_templates` ADD COLUMN `preview_required` bool NOT NULL DEFAULT false",
			// The retention job deletes by created_at, so it needs its own index.
			"CREATE INDEX `realname_logs_created` ON `realname_operation_logs` (`created_at`)",
			// The per-user detail view reads logs by user_id; without this index
			// every open scans the whole log table.
			"CREATE INDEX `realname_logs_user` ON `realname_operation_logs` (`user_id`, `id`)",
		}
	case dialect.Postgres:
		patchStatements = []string{
			`ALTER TABLE "realname_templates" ADD COLUMN IF NOT EXISTS "h5_type" integer NOT NULL DEFAULT 1`,
			`ALTER TABLE "realname_templates" ADD COLUMN IF NOT EXISTS "preview_required" boolean NOT NULL DEFAULT false`,
			`CREATE INDEX IF NOT EXISTS "realname_logs_created" ON "realname_operation_logs" ("created_at")`,
			`CREATE INDEX IF NOT EXISTS "realname_logs_user" ON "realname_operation_logs" ("user_id", "id")`,
		}
	default:
		patchStatements = []string{
			"ALTER TABLE `realname_templates` ADD COLUMN `h5_type` integer NOT NULL DEFAULT 1",
			"ALTER TABLE `realname_templates` ADD COLUMN `preview_required` integer NOT NULL DEFAULT 0",
			"CREATE INDEX IF NOT EXISTS `realname_logs_created` ON `realname_operation_logs` (`created_at`)",
			"CREATE INDEX IF NOT EXISTS `realname_logs_user` ON `realname_operation_logs` (`user_id`, `id`)",
		}
	}

	for _, stmt := range patchStatements {
		var res sql.Result
		if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil && l != nil {
			l.Debug("Real-name schema patch skipped: %s", err)
		}
	}

	if l != nil {
		l.Debug("Real-name verification schema is up to date.")
	}
	return nil
}
