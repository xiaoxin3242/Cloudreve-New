package diagnostics

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
)

// not_found_hits keeps the true request count per missing path. The error log
// itself is throttled (one entry per path every five minutes) to protect the
// table, so it cannot serve as an accurate hit counter.
const maxHitBufferEntries = 50000

// maxHitsPerFlush bounds one flush batch: under a scan storm the buffer can
// hold tens of thousands of paths, and issuing one statement per path in a
// single tick would block the flusher for a long time.
const maxHitsPerFlush = 1000

type hitDelta struct {
	count int64
	first time.Time
	last  time.Time
}

var (
	hitMu     sync.Mutex
	hitBuffer = make(map[string]*hitDelta)
)

// truncateNotFoundPath keeps the path inside the varchar(512) column. Counting
// bytes would cut a multi-byte character in half, and MySQL rejects the invalid
// UTF-8 that results, silently dropping the counter.
func truncateNotFoundPath(path string) string {
	if len(path) <= maxRedirectPathLen {
		return path
	}
	runes := []rune(path)
	if len(runes) <= maxRedirectPathLen {
		return path
	}
	return string(runes[:maxRedirectPathLen])
}

// RecordNotFoundHit accumulates one 404 request. It only touches memory: a
// background flusher folds the counters into the database every few seconds so
// the request path never waits for a write.
func RecordNotFoundHit(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	path = truncateNotFoundPath(path)

	now := time.Now()
	hitMu.Lock()
	defer hitMu.Unlock()
	if hitBuffer == nil {
		hitBuffer = make(map[string]*hitDelta)
	}
	if delta, ok := hitBuffer[path]; ok {
		delta.count++
		delta.last = now
		return
	}
	// A scanner hitting thousands of random URLs must not grow this map without
	// bound; dropping the overflow only under-counts a flood, never corrupts.
	if len(hitBuffer) >= maxHitBufferEntries {
		return
	}
	hitBuffer[path] = &hitDelta{count: 1, first: now, last: now}
}

// drainNotFoundHits hands the next batch to the flusher. A zero limit drains
// everything; a positive limit keeps the remaining entries buffered so a scan
// storm cannot turn one flush into tens of thousands of statements.
func drainNotFoundHits(limit int) map[string]*hitDelta {
	hitMu.Lock()
	defer hitMu.Unlock()
	if len(hitBuffer) == 0 {
		return nil
	}
	if limit <= 0 || len(hitBuffer) <= limit {
		batch := hitBuffer
		hitBuffer = make(map[string]*hitDelta, len(batch))
		return batch
	}

	batch := make(map[string]*hitDelta, limit)
	for path, delta := range hitBuffer {
		batch[path] = delta
		delete(hitBuffer, path)
		if len(batch) >= limit {
			break
		}
	}
	return batch
}

func notFoundHitsUpsertSQL(d string) string {
	switch d {
	case dialect.MySQL:
		return "INSERT INTO `not_found_hits` (`path`, `hits`, `first_seen`, `last_seen`) VALUES (?, ?, ?, ?) " +
			"ON DUPLICATE KEY UPDATE `hits` = `hits` + VALUES(`hits`), " +
			"`first_seen` = LEAST(`first_seen`, VALUES(`first_seen`)), " +
			"`last_seen` = GREATEST(`last_seen`, VALUES(`last_seen`))"
	case dialect.Postgres:
		return `INSERT INTO "not_found_hits" ("path", "hits", "first_seen", "last_seen") VALUES ($1, $2, $3, $4)
ON CONFLICT ("path") DO UPDATE SET
  "hits" = "not_found_hits"."hits" + EXCLUDED."hits",
  "first_seen" = LEAST("not_found_hits"."first_seen", EXCLUDED."first_seen"),
  "last_seen" = GREATEST("not_found_hits"."last_seen", EXCLUDED."last_seen")`
	default:
		return `INSERT INTO not_found_hits (path, hits, first_seen, last_seen) VALUES (?, ?, ?, ?)
ON CONFLICT(path) DO UPDATE SET
  hits = hits + excluded.hits,
  first_seen = MIN(first_seen, excluded.first_seen),
  last_seen = MAX(last_seen, excluded.last_seen)`
	}
}

// flushNotFoundHits persists the buffered counters. Failures are dropped on
// purpose: the table is operational data, and retrying a failing database in a
// tight loop would hurt the site more than a few lost counts.
func flushNotFoundHits(ctx context.Context, dep dependency.Dep) {
	batch := drainNotFoundHits(maxHitsPerFlush)
	if len(batch) == 0 {
		return
	}
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}

	query := notFoundHitsUpsertSQL(drv.Dialect())
	for path, delta := range batch {
		var res sql.Result
		if err := drv.Exec(ctx, query, []any{path, delta.count, delta.first, delta.last}, &res); err != nil {
			continue
		}
	}
}

func runNotFoundHitFlusher(dep dependency.Dep, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		flushNotFoundHits(context.Background(), dep)
	}
}

// EnsureNotFoundHitsSchema creates the hit counter table.
func EnsureNotFoundHitsSchema(ctx context.Context, dep dependency.Dep, l logging.Logger) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	var stmts []string
	switch drv.Dialect() {
	case dialect.MySQL:
		stmts = []string{
			"CREATE TABLE IF NOT EXISTS `not_found_hits` (" +
				"`path` varchar(512) NOT NULL," +
				"`hits` bigint NOT NULL DEFAULT 0," +
				"`first_seen` datetime NOT NULL," +
				"`last_seen` datetime NOT NULL," +
				"PRIMARY KEY (`path`)," +
				"KEY `not_found_hits_last_seen` (`last_seen`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin ROW_FORMAT=DYNAMIC",
		}
	case dialect.Postgres:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS "not_found_hits" (
  "path" varchar(512) PRIMARY KEY,
  "hits" bigint NOT NULL DEFAULT 0,
  "first_seen" timestamp NOT NULL,
  "last_seen" timestamp NOT NULL
)`,
			`CREATE INDEX IF NOT EXISTS "not_found_hits_last_seen" ON "not_found_hits" ("last_seen")`,
		}
	default:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS not_found_hits (
  path varchar(512) PRIMARY KEY,
  hits integer NOT NULL DEFAULT 0,
  first_seen datetime NOT NULL,
  last_seen datetime NOT NULL
)`,
			`CREATE INDEX IF NOT EXISTS not_found_hits_last_seen ON not_found_hits (last_seen)`,
		}
	}

	for i, stmt := range stmts {
		var res sql.Result
		if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil {
			if i == 0 {
				return fmt.Errorf("failed to create 404 hit table: %w", err)
			}
			if l != nil {
				l.Debug("404 hit schema statement skipped: %s", err)
			}
		}
	}
	return nil
}

// pruneNotFoundHits drops paths that have not been requested for a while. The
// counter table has no TTL otherwise, and a scanner probing random URLs would
// grow it without bound.
func pruneNotFoundHits(ctx context.Context, dep dependency.Dep, olderThan time.Duration) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}
	cutoff := time.Now().Add(-olderThan)
	// Keep paths that have a redirect rule: dropping the row would hide the rule
	// from the 404 report even though the rule itself still exists.
	query, args := rebind(drv.Dialect(),
		`DELETE FROM not_found_hits WHERE last_seen < ? AND path NOT IN (SELECT source_path FROM redirect_rules)`),
		[]any{cutoff}
	var res sql.Result
	_ = drv.Exec(ctx, query, args, &res)
}

// ensureRulePathsHaveHits makes sure every redirect rule has a counter row, so a
// rule stays visible after the statistics were cleared (including rows an older
// build already deleted). Existing counters are never touched.
func ensureRulePathsHaveHits(ctx context.Context, dep dependency.Dep) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	var stmt string
	switch drv.Dialect() {
	case dialect.MySQL:
		stmt = "INSERT IGNORE INTO `not_found_hits` (`path`, `hits`, `first_seen`, `last_seen`) " +
			"SELECT `source_path`, 0, `created_at`, `created_at` FROM `redirect_rules`"
	case dialect.Postgres:
		stmt = `INSERT INTO "not_found_hits" ("path", "hits", "first_seen", "last_seen")
SELECT "source_path", 0, "created_at", "created_at" FROM "redirect_rules"
ON CONFLICT ("path") DO NOTHING`
	default:
		stmt = `INSERT OR IGNORE INTO not_found_hits (path, hits, first_seen, last_seen)
SELECT source_path, 0, created_at, created_at FROM redirect_rules`
	}

	var res sql.Result
	if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil {
		return fmt.Errorf("failed to seed hit rows for redirect rules: %w", err)
	}
	return nil
}

// backfillNotFoundHits seeds the counter from the existing error log the first
// time the table is created, so paths recorded before this feature existed are
// still listed. The log is throttled, so the seeded value is a lower bound.
func backfillNotFoundHits(ctx context.Context, dep dependency.Dep) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}

	rows := new(entsql.Rows)
	if err := drv.Query(ctx, rebind(drv.Dialect(), `SELECT COUNT(*) FROM not_found_hits`), []any{}, rows); err != nil {
		return
	}
	var existing int
	if rows.Next() {
		if err := rows.Scan(&existing); err != nil {
			rows.Close()
			return
		}
	}
	rows.Close()
	if existing > 0 {
		return
	}

	var query string
	switch drv.Dialect() {
	case dialect.MySQL:
		query = "INSERT INTO `not_found_hits` (`path`, `hits`, `first_seen`, `last_seen`) " +
			"SELECT `path`, COUNT(*), MIN(`created_at`), MAX(`created_at`) FROM `error_logs` " +
			"WHERE `code` = 404 AND `path` <> '' GROUP BY `path`"
	case dialect.Postgres:
		query = `INSERT INTO "not_found_hits" ("path", "hits", "first_seen", "last_seen")
SELECT "path", COUNT(*), MIN("created_at"), MAX("created_at") FROM "error_logs"
WHERE "code" = 404 AND "path" <> '' GROUP BY "path"`
	default:
		query = `INSERT INTO not_found_hits (path, hits, first_seen, last_seen)
SELECT path, COUNT(*), MIN(created_at), MAX(created_at) FROM error_logs
WHERE code = 404 AND path <> '' GROUP BY path`
	}

	var res sql.Result
	_ = drv.Exec(ctx, query, []any{}, &res)
}
