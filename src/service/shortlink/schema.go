package shortlink

import (
	"context"
	"database/sql"
	"fmt"

	"entgo.io/ent/dialect"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
)

// EnsureSchema creates the three tables backing the module. It follows the same
// pattern as the diagnostics schema: idempotent DDL executed on boot so an
// existing installation upgrades without an external migration tool. Only the
// first statement of every table is required; the rest are best-effort patches.
func EnsureSchema(ctx context.Context, dep dependency.Dep, l logging.Logger) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	var stmts []string
	switch drv.Dialect() {
	case dialect.MySQL:
		stmts = []string{
			"CREATE TABLE IF NOT EXISTS `short_links` (" +
				"`id` bigint NOT NULL AUTO_INCREMENT," +
				"`created_at` datetime NOT NULL," +
				"`updated_at` datetime NOT NULL," +
				"`slug` varchar(32) COLLATE utf8mb4_bin NOT NULL," +
				"`direct_link_id` bigint NOT NULL," +
				"`file_id` bigint NOT NULL DEFAULT 0," +
				"`file_name` varchar(255) NOT NULL DEFAULT ''," +
				"`owner_id` bigint NOT NULL DEFAULT 0," +
				"`created_by` bigint NOT NULL DEFAULT 0," +
				"`remark` varchar(64) NOT NULL DEFAULT ''," +
				"`force_download` tinyint NOT NULL DEFAULT 0," +
				"`enabled` tinyint NOT NULL DEFAULT 1," +
				"`invalidated` tinyint NOT NULL DEFAULT 0," +
				"`hits` bigint NOT NULL DEFAULT 0," +
				"`last_access_at` datetime NULL," +
				"`last_ip` varchar(64) NOT NULL DEFAULT ''," +
				"`last_user_agent` varchar(512) NOT NULL DEFAULT ''," +
				"`last_referer` varchar(512) NOT NULL DEFAULT ''," +
				"`domain_id` bigint NOT NULL DEFAULT 0," +
				"`expires_at` datetime NULL," +
				"`max_visits` bigint NOT NULL DEFAULT 0," +
				"`hotlink_mode` varchar(8) COLLATE utf8mb4_bin NOT NULL DEFAULT ''," +
				// TEXT columns cannot carry a DEFAULT in MySQL's strict mode:
				// Create always writes the column explicitly instead.
				"`hotlink_domains` text NOT NULL," +
				"`hotlink_allow_empty` tinyint NOT NULL DEFAULT 1," +
				"PRIMARY KEY (`id`)," +
				"UNIQUE KEY `short_links_slug` (`slug`)," +
				"KEY `short_links_direct_link` (`direct_link_id`)," +
				"KEY `short_links_file` (`file_id`)," +
				"KEY `short_links_owner` (`owner_id`)," +
				"KEY `short_links_enabled` (`enabled`)," +
				"KEY `short_links_hits` (`hits`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			"CREATE TABLE IF NOT EXISTS `short_link_domains` (" +
				"`id` bigint NOT NULL AUTO_INCREMENT," +
				"`url` varchar(255) COLLATE utf8mb4_bin NOT NULL," +
				"`note` varchar(64) NOT NULL DEFAULT ''," +
				"`enabled` tinyint NOT NULL DEFAULT 1," +
				"`weight` bigint NOT NULL DEFAULT 0," +
				"`fallback_url` varchar(512) NOT NULL DEFAULT ''," +
				"`allowed_users` varchar(512) NOT NULL DEFAULT ''," +
				"`min_length` int NOT NULL DEFAULT 4," +
				"`max_length` int NOT NULL DEFAULT 32," +
				"`random_length` int NOT NULL DEFAULT 0," +
				"`created_at` datetime NOT NULL," +
				"`updated_at` datetime NOT NULL," +
				"PRIMARY KEY (`id`)," +
				"UNIQUE KEY `short_link_domains_url` (`url`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			"CREATE TABLE IF NOT EXISTS `short_link_visits` (" +
				"`id` bigint NOT NULL AUTO_INCREMENT," +
				"`short_link_id` bigint NOT NULL," +
				"`slug` varchar(32) COLLATE utf8mb4_bin NOT NULL," +
				"`created_at` datetime NOT NULL," +
				"`ip` varchar(64) NOT NULL DEFAULT ''," +
				"`user_agent` varchar(512) NOT NULL DEFAULT ''," +
				"`referer` varchar(512) NOT NULL DEFAULT ''," +
				"PRIMARY KEY (`id`)," +
				"KEY `short_link_visits_link` (`short_link_id`, `created_at`)," +
				"KEY `short_link_visits_created` (`created_at`)," +
				"KEY `short_link_visits_slug` (`slug`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4",
			"CREATE TABLE IF NOT EXISTS `short_link_keywords` (" +
				"`keyword` varchar(64) COLLATE utf8mb4_bin NOT NULL," +
				"`type` varchar(8) NOT NULL DEFAULT 'black'," +
				"`note` varchar(255) NOT NULL DEFAULT ''," +
				"`created_at` datetime NOT NULL," +
				"PRIMARY KEY (`keyword`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			"CREATE TABLE IF NOT EXISTS `short_link_blocks` (" +
				"`id` bigint NOT NULL AUTO_INCREMENT," +
				"`owner_id` bigint NOT NULL DEFAULT 0," +
				"`kind` varchar(8) COLLATE utf8mb4_bin NOT NULL DEFAULT 'black'," +
				"`name` varchar(128) NOT NULL DEFAULT ''," +
				"`logic` varchar(8) NOT NULL DEFAULT 'any'," +
				"`conditions` text NOT NULL," +
				"`created_at` datetime NOT NULL," +
				"`updated_at` datetime NOT NULL," +
				"PRIMARY KEY (`id`)," +
				"KEY `short_link_blocks_owner` (`owner_id`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			"CREATE TABLE IF NOT EXISTS `short_link_block_modes` (" +
				"`owner_id` bigint NOT NULL," +
				"`deny_all` tinyint NOT NULL DEFAULT 0," +
				"PRIMARY KEY (`owner_id`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			"CREATE TABLE IF NOT EXISTS `short_link_block_hits` (" +
				"`id` bigint NOT NULL AUTO_INCREMENT," +
				"`owner_id` bigint NOT NULL DEFAULT 0," +
				"`rule_id` bigint NOT NULL DEFAULT 0," +
				"`rule_summary` varchar(255) NOT NULL DEFAULT ''," +
				"`slug` varchar(32) COLLATE utf8mb4_bin NOT NULL DEFAULT ''," +
				"`short_link_id` bigint NOT NULL DEFAULT 0," +
				"`ip` varchar(64) NOT NULL DEFAULT ''," +
				"`user_agent` varchar(512) NOT NULL DEFAULT ''," +
				"`referer` varchar(512) NOT NULL DEFAULT ''," +
				"`created_at` datetime NOT NULL," +
				"PRIMARY KEY (`id`)," +
				"KEY `short_link_block_hits_owner` (`owner_id`, `created_at`)," +
				"KEY `short_link_block_hits_created` (`created_at`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",

			// Column patches must run BEFORE the per-domain unique index below:
			// on an installation that predates domain_id, ADD UNIQUE (slug,
			// domain_id) would fail on the missing column and the index would
			// only be created on the next boot. A duplicate-column error on a
			// fresh install is ignored by the best-effort loop.
			"ALTER TABLE `short_links` ADD COLUMN `remark` varchar(64) NOT NULL DEFAULT ''",
			"ALTER TABLE `short_links` ADD COLUMN `domain_id` bigint NOT NULL DEFAULT 0",
			"ALTER TABLE `short_link_domains` ADD COLUMN `allowed_users` varchar(512) NOT NULL DEFAULT ''",
			"ALTER TABLE `short_link_domains` ADD COLUMN `min_length` int NOT NULL DEFAULT 4",
			"ALTER TABLE `short_link_domains` ADD COLUMN `max_length` int NOT NULL DEFAULT 32",
			"ALTER TABLE `short_link_domains` ADD COLUMN `random_length` int NOT NULL DEFAULT 0",
			"ALTER TABLE `short_links` ADD COLUMN `expires_at` datetime NULL",
			"ALTER TABLE `short_links` ADD COLUMN `max_visits` bigint NOT NULL DEFAULT 0",
			"ALTER TABLE `short_links` ADD COLUMN `hotlink_mode` varchar(8) NOT NULL DEFAULT ''",
			"ALTER TABLE `short_links` ADD COLUMN `hotlink_domains` text NOT NULL",
			"ALTER TABLE `short_links` ADD COLUMN `hotlink_allow_empty` tinyint NOT NULL DEFAULT 1",
			"ALTER TABLE `short_link_blocks` ADD COLUMN `kind` varchar(8) NOT NULL DEFAULT 'black'",

			// MySQL has no CREATE INDEX IF NOT EXISTS: an installation created
			// before an index was added keeps skipping the CREATE TABLE above, so
			// every index is also issued on its own. A duplicate name error is
			// ignored by the best-effort loop below, which keeps this idempotent.
			// Slug uniqueness is per domain: the old unique key is replaced by a
			// plain lookup index plus a composite unique (slug, domain_id).
			"ALTER TABLE `short_links` DROP INDEX `short_links_slug`",
			"ALTER TABLE `short_links` ADD INDEX `short_links_slug` (`slug`)",
			"ALTER TABLE `short_links` ADD UNIQUE INDEX `short_links_slug_domain` (`slug`, `domain_id`)",
			"CREATE INDEX `short_links_direct_link` ON `short_links` (`direct_link_id`)",
			"CREATE INDEX `short_links_file` ON `short_links` (`file_id`)",
			"CREATE INDEX `short_links_owner` ON `short_links` (`owner_id`)",
			"CREATE INDEX `short_links_enabled` ON `short_links` (`enabled`)",
			"CREATE INDEX `short_links_hits` ON `short_links` (`hits`)",
			"CREATE INDEX `short_links_invalidated` ON `short_links` (`invalidated`)",
			"CREATE INDEX `short_link_visits_link` ON `short_link_visits` (`short_link_id`, `created_at`)",
			"CREATE INDEX `short_link_visits_created` ON `short_link_visits` (`created_at`)",
			"CREATE INDEX `short_link_visits_slug` ON `short_link_visits` (`slug`)",
		}
	case dialect.Postgres:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS "short_links" (
  "id" bigserial PRIMARY KEY,
  "created_at" timestamp NOT NULL,
  "updated_at" timestamp NOT NULL,
  "slug" varchar(32) NOT NULL,
  "direct_link_id" bigint NOT NULL,
  "file_id" bigint NOT NULL DEFAULT 0,
  "file_name" varchar(255) NOT NULL DEFAULT '',
  "owner_id" bigint NOT NULL DEFAULT 0,
  "created_by" bigint NOT NULL DEFAULT 0,
  "remark" varchar(64) NOT NULL DEFAULT '',
  "force_download" smallint NOT NULL DEFAULT 0,
  "enabled" smallint NOT NULL DEFAULT 1,
  "invalidated" smallint NOT NULL DEFAULT 0,
  "hits" bigint NOT NULL DEFAULT 0,
  "last_access_at" timestamp NULL,
  "last_ip" varchar(64) NOT NULL DEFAULT '',
  "last_user_agent" varchar(512) NOT NULL DEFAULT '',
  "last_referer" varchar(512) NOT NULL DEFAULT '',
  "domain_id" bigint NOT NULL DEFAULT 0,
  "expires_at" timestamp NULL,
  "max_visits" bigint NOT NULL DEFAULT 0,
  "hotlink_mode" varchar(8) NOT NULL DEFAULT '',
  "hotlink_domains" text NOT NULL DEFAULT '',
  "hotlink_allow_empty" smallint NOT NULL DEFAULT 1
)`,
			// Column patches before the index patches, same reason as MySQL
			// above (Postgres tolerates any order thanks to IF NOT EXISTS).
			`ALTER TABLE "short_links" ADD COLUMN IF NOT EXISTS "remark" varchar(64) NOT NULL DEFAULT ''`,
			`ALTER TABLE "short_links" ADD COLUMN IF NOT EXISTS "domain_id" bigint NOT NULL DEFAULT 0`,
			`ALTER TABLE "short_link_domains" ADD COLUMN IF NOT EXISTS "allowed_users" varchar(512) NOT NULL DEFAULT ''`,
			`ALTER TABLE "short_link_domains" ADD COLUMN IF NOT EXISTS "min_length" integer NOT NULL DEFAULT 4`,
			`ALTER TABLE "short_link_domains" ADD COLUMN IF NOT EXISTS "max_length" integer NOT NULL DEFAULT 32`,
			`ALTER TABLE "short_link_domains" ADD COLUMN IF NOT EXISTS "random_length" integer NOT NULL DEFAULT 0`,
			`ALTER TABLE "short_links" ADD COLUMN IF NOT EXISTS "expires_at" timestamp NULL`,
			`ALTER TABLE "short_links" ADD COLUMN IF NOT EXISTS "max_visits" bigint NOT NULL DEFAULT 0`,
			`ALTER TABLE "short_links" ADD COLUMN IF NOT EXISTS "hotlink_mode" varchar(8) NOT NULL DEFAULT ''`,
			`ALTER TABLE "short_links" ADD COLUMN IF NOT EXISTS "hotlink_domains" text NOT NULL DEFAULT ''`,
			`ALTER TABLE "short_links" ADD COLUMN IF NOT EXISTS "hotlink_allow_empty" smallint NOT NULL DEFAULT 1`,
			// Slug uniqueness is per domain: the old unique slug index is dropped
			// first (existing installations still carry it), a plain index serves
			// the lookup and the case-insensitive composite unique keeps one slug
			// per scope, letting the same short code exist on other domains.
			`DROP INDEX IF EXISTS "short_links_slug"`,
			`CREATE INDEX IF NOT EXISTS "short_links_slug" ON "short_links" ("slug")`,
			`CREATE UNIQUE INDEX IF NOT EXISTS "short_links_slug_domain" ON "short_links" (lower("slug"), "domain_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_direct_link" ON "short_links" ("direct_link_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_file" ON "short_links" ("file_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_owner" ON "short_links" ("owner_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_enabled" ON "short_links" ("enabled")`,
			`CREATE INDEX IF NOT EXISTS "short_links_hits" ON "short_links" ("hits")`,
			`CREATE INDEX IF NOT EXISTS "short_links_invalidated" ON "short_links" ("invalidated")`,
			// The redirect looks a slug up case-insensitively, so the plain
			// unique index cannot serve it; without this expression index every
			// lookup would scan the whole table.
			`CREATE INDEX IF NOT EXISTS "short_links_slug_lower" ON "short_links" (lower("slug"))`,
			`CREATE TABLE IF NOT EXISTS "short_link_domains" (
  "id" bigserial PRIMARY KEY,
  "url" varchar(255) NOT NULL,
  "note" varchar(64) NOT NULL DEFAULT '',
  "enabled" smallint NOT NULL DEFAULT 1,
  "weight" bigint NOT NULL DEFAULT 0,
  "fallback_url" varchar(512) NOT NULL DEFAULT '',
  "allowed_users" varchar(512) NOT NULL DEFAULT '',
  "min_length" integer NOT NULL DEFAULT 4,
  "max_length" integer NOT NULL DEFAULT 32,
  "random_length" integer NOT NULL DEFAULT 0,
  "created_at" timestamp NOT NULL,
  "updated_at" timestamp NOT NULL
)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS "short_link_domains_url" ON "short_link_domains" ("url")`,
			`CREATE TABLE IF NOT EXISTS "short_link_visits" (
  "id" bigserial PRIMARY KEY,
  "short_link_id" bigint NOT NULL,
  "slug" varchar(32) NOT NULL,
  "created_at" timestamp NOT NULL,
  "ip" varchar(64) NOT NULL DEFAULT '',
  "user_agent" varchar(512) NOT NULL DEFAULT '',
  "referer" varchar(512) NOT NULL DEFAULT ''
)`,
			`CREATE INDEX IF NOT EXISTS "short_link_visits_link" ON "short_link_visits" ("short_link_id", "created_at")`,
			`CREATE INDEX IF NOT EXISTS "short_link_visits_created" ON "short_link_visits" ("created_at")`,
			`CREATE INDEX IF NOT EXISTS "short_link_visits_slug" ON "short_link_visits" ("slug")`,
			`CREATE TABLE IF NOT EXISTS "short_link_keywords" (
  "keyword" varchar(64) PRIMARY KEY,
  "type" varchar(8) NOT NULL DEFAULT 'black',
  "note" varchar(255) NOT NULL DEFAULT '',
  "created_at" timestamp NOT NULL
)`,
			`CREATE TABLE IF NOT EXISTS "short_link_blocks" (
  "id" bigserial PRIMARY KEY,
  "owner_id" bigint NOT NULL DEFAULT 0,
  "kind" varchar(8) NOT NULL DEFAULT 'black',
  "name" varchar(128) NOT NULL DEFAULT '',
  "logic" varchar(8) NOT NULL DEFAULT 'any',
  "conditions" text NOT NULL,
  "created_at" timestamp NOT NULL,
  "updated_at" timestamp NOT NULL
)`,
			`CREATE INDEX IF NOT EXISTS "short_link_blocks_owner" ON "short_link_blocks" ("owner_id")`,
			`ALTER TABLE "short_link_blocks" ADD COLUMN IF NOT EXISTS "kind" varchar(8) NOT NULL DEFAULT 'black'`,
			`CREATE TABLE IF NOT EXISTS "short_link_block_modes" (
  "owner_id" bigint NOT NULL PRIMARY KEY,
  "deny_all" smallint NOT NULL DEFAULT 0
)`,
			`CREATE TABLE IF NOT EXISTS "short_link_block_hits" (
  "id" bigserial PRIMARY KEY,
  "owner_id" bigint NOT NULL DEFAULT 0,
  "rule_id" bigint NOT NULL DEFAULT 0,
  "rule_summary" varchar(255) NOT NULL DEFAULT '',
  "slug" varchar(32) NOT NULL DEFAULT '',
  "short_link_id" bigint NOT NULL DEFAULT 0,
  "ip" varchar(64) NOT NULL DEFAULT '',
  "user_agent" varchar(512) NOT NULL DEFAULT '',
  "referer" varchar(512) NOT NULL DEFAULT '',
  "created_at" timestamp NOT NULL
)`,
			`CREATE INDEX IF NOT EXISTS "short_link_block_hits_owner" ON "short_link_block_hits" ("owner_id", "created_at")`,
			`CREATE INDEX IF NOT EXISTS "short_link_block_hits_created" ON "short_link_block_hits" ("created_at")`,
		}
	default: // SQLite and anything else that follows the SQLite syntax.
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS "short_links" (
  "id" integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "slug" varchar(32) NOT NULL,
  "direct_link_id" bigint NOT NULL,
  "file_id" bigint NOT NULL DEFAULT 0,
  "file_name" varchar(255) NOT NULL DEFAULT '',
  "owner_id" bigint NOT NULL DEFAULT 0,
  "created_by" bigint NOT NULL DEFAULT 0,
  "remark" varchar(64) NOT NULL DEFAULT '',
  "force_download" integer NOT NULL DEFAULT 0,
  "enabled" integer NOT NULL DEFAULT 1,
  "invalidated" integer NOT NULL DEFAULT 0,
  "hits" bigint NOT NULL DEFAULT 0,
  "last_access_at" datetime NULL,
  "last_ip" varchar(64) NOT NULL DEFAULT '',
  "last_user_agent" varchar(512) NOT NULL DEFAULT '',
  "last_referer" varchar(512) NOT NULL DEFAULT '',
  "domain_id" bigint NOT NULL DEFAULT 0,
  "expires_at" datetime NULL,
  "max_visits" bigint NOT NULL DEFAULT 0,
  "hotlink_mode" varchar(8) NOT NULL DEFAULT '',
  "hotlink_domains" text NOT NULL DEFAULT '',
  "hotlink_allow_empty" smallint NOT NULL DEFAULT 1
)`,
			// Column patches before the index patches, same reason as MySQL:
			// lower(slug), domain_id) needs the domain_id column to exist.
			`ALTER TABLE short_links ADD COLUMN remark varchar(64) NOT NULL DEFAULT ''`,
			`ALTER TABLE short_links ADD COLUMN domain_id bigint NOT NULL DEFAULT 0`,
			`ALTER TABLE short_link_domains ADD COLUMN allowed_users varchar(512) NOT NULL DEFAULT ''`,
			`ALTER TABLE short_link_domains ADD COLUMN min_length integer NOT NULL DEFAULT 4`,
			`ALTER TABLE short_link_domains ADD COLUMN max_length integer NOT NULL DEFAULT 32`,
			`ALTER TABLE short_link_domains ADD COLUMN random_length integer NOT NULL DEFAULT 0`,
			`ALTER TABLE short_links ADD COLUMN expires_at datetime NULL`,
			`ALTER TABLE short_links ADD COLUMN max_visits bigint NOT NULL DEFAULT 0`,
			`ALTER TABLE short_links ADD COLUMN hotlink_mode varchar(8) NOT NULL DEFAULT ''`,
			`ALTER TABLE short_links ADD COLUMN hotlink_domains text NOT NULL DEFAULT ''`,
			`ALTER TABLE short_links ADD COLUMN hotlink_allow_empty smallint NOT NULL DEFAULT 1`,
			// Slug uniqueness is per domain, same as PostgreSQL above: drop the
			// old unique slug index, add a plain lookup index and the composite
			// case-insensitive unique.
			`DROP INDEX IF EXISTS "short_links_slug"`,
			`CREATE INDEX IF NOT EXISTS "short_links_slug" ON "short_links" ("slug")`,
			`CREATE UNIQUE INDEX IF NOT EXISTS "short_links_slug_domain" ON "short_links" (lower("slug"), "domain_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_direct_link" ON "short_links" ("direct_link_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_file" ON "short_links" ("file_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_owner" ON "short_links" ("owner_id")`,
			`CREATE INDEX IF NOT EXISTS "short_links_enabled" ON "short_links" ("enabled")`,
			`CREATE INDEX IF NOT EXISTS "short_links_hits" ON "short_links" ("hits")`,
			`CREATE INDEX IF NOT EXISTS "short_links_invalidated" ON "short_links" ("invalidated")`,
			// The redirect looks a slug up case-insensitively, so the plain
			// unique index cannot serve it; without this expression index every
			// lookup would scan the whole table.
			`CREATE INDEX IF NOT EXISTS "short_links_slug_lower" ON "short_links" (lower("slug"))`,
			`CREATE TABLE IF NOT EXISTS "short_link_visits" (
  "id" integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  "short_link_id" bigint NOT NULL,
  "slug" varchar(32) NOT NULL,
  "created_at" datetime NOT NULL,
  "ip" varchar(64) NOT NULL DEFAULT '',
  "user_agent" varchar(512) NOT NULL DEFAULT '',
  "referer" varchar(512) NOT NULL DEFAULT ''
)`,
			`CREATE INDEX IF NOT EXISTS "short_link_visits_link" ON "short_link_visits" ("short_link_id", "created_at")`,
			`CREATE INDEX IF NOT EXISTS "short_link_visits_created" ON "short_link_visits" ("created_at")`,
			`CREATE INDEX IF NOT EXISTS "short_link_visits_slug" ON "short_link_visits" ("slug")`,
			`CREATE TABLE IF NOT EXISTS "short_link_domains" (
  "id" integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  "url" varchar(255) NOT NULL,
  "note" varchar(64) NOT NULL DEFAULT '',
  "enabled" integer NOT NULL DEFAULT 1,
  "weight" bigint NOT NULL DEFAULT 0,
  "fallback_url" varchar(512) NOT NULL DEFAULT '',
  "allowed_users" varchar(512) NOT NULL DEFAULT '',
  "min_length" integer NOT NULL DEFAULT 4,
  "max_length" integer NOT NULL DEFAULT 32,
  "random_length" integer NOT NULL DEFAULT 0,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL
)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS "short_link_domains_url" ON "short_link_domains" ("url")`,
			`CREATE TABLE IF NOT EXISTS "short_link_keywords" (
  "keyword" varchar(64) NOT NULL PRIMARY KEY,
  "type" varchar(8) NOT NULL DEFAULT 'black',
  "note" varchar(255) NOT NULL DEFAULT '',
  "created_at" datetime NOT NULL
)`,
			`CREATE TABLE IF NOT EXISTS "short_link_blocks" (
  "id" integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  "owner_id" bigint NOT NULL DEFAULT 0,
  "kind" varchar(8) NOT NULL DEFAULT 'black',
  "name" varchar(128) NOT NULL DEFAULT '',
  "logic" varchar(8) NOT NULL DEFAULT 'any',
  "conditions" text NOT NULL,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL
)`,
			`CREATE INDEX IF NOT EXISTS "short_link_blocks_owner" ON "short_link_blocks" ("owner_id")`,
			`ALTER TABLE short_link_blocks ADD COLUMN kind varchar(8) NOT NULL DEFAULT 'black'`,
			`CREATE TABLE IF NOT EXISTS "short_link_block_modes" (
  "owner_id" bigint NOT NULL PRIMARY KEY,
  "deny_all" smallint NOT NULL DEFAULT 0
)`,
			`CREATE TABLE IF NOT EXISTS "short_link_block_hits" (
  "id" integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  "owner_id" bigint NOT NULL DEFAULT 0,
  "rule_id" bigint NOT NULL DEFAULT 0,
  "rule_summary" varchar(255) NOT NULL DEFAULT '',
  "slug" varchar(32) NOT NULL DEFAULT '',
  "short_link_id" bigint NOT NULL DEFAULT 0,
  "ip" varchar(64) NOT NULL DEFAULT '',
  "user_agent" varchar(512) NOT NULL DEFAULT '',
  "referer" varchar(512) NOT NULL DEFAULT '',
  "created_at" datetime NOT NULL
)`,
			`CREATE INDEX IF NOT EXISTS "short_link_block_hits_owner" ON "short_link_block_hits" ("owner_id", "created_at")`,
			`CREATE INDEX IF NOT EXISTS "short_link_block_hits_created" ON "short_link_block_hits" ("created_at")`,
		}
	}

	for i, stmt := range stmts {
		var res sql.Result
		if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil {
			if i == 0 {
				return fmt.Errorf("failed to create short link table: %w", err)
			}
			if l != nil {
				l.Debug("Short link schema statement skipped: %s", err)
			}
			continue
		}
		if i == 0 {
			// The core table is all the redirect path needs. Statistics tables are
			// best-effort: when one of them cannot be created the module still
			// serves links and the statistics degrade to the lifetime estimate.
			inited.Store(true)
		}
	}
	return nil
}
