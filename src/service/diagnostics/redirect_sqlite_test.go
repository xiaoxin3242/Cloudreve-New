package diagnostics

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	_ "modernc.org/sqlite"
)

// diagTestDep only overrides DBClient: the diagnostics service touches nothing
// else from the dependency, so embedding the interface keeps this tiny.
type diagTestDep struct {
	dependency.Dep
	client *ent.Client
	raw    *sql.DB
}

func (d diagTestDep) DBClient() *ent.Client { return d.client }

func newDiagTestDep(t *testing.T) diagTestDep {
	t.Helper()

	dsn := filepath.Join(t.TempDir(), "diag.db")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// A single connection is the strictest case: any query issued while a cursor
	// is still open will block, which is exactly what we want the code to avoid.
	db.SetMaxOpenConns(1)

	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	t.Cleanup(func() {
		_ = client.Close()
	})
	return diagTestDep{client: client, raw: db}
}

// TestRedirectAndNotFoundSQLite exercises the full admin flow on a real
// database: schema creation, rule upsert, enable/disable, lookup, 404 counting
// and the aggregation query. SQLite runs the same code paths as MySQL except
// for the dialect-specific upsert, which is covered by the switch itself.
func TestRedirectAndNotFoundSQLite(t *testing.T) {
	ctx := context.Background()
	dep := newDiagTestDep(t)
	invalidateRedirectCache()
	resetHitBuffer()
	defer resetHitBuffer()
	defer invalidateRedirectCache()

	if err := EnsureSchema(ctx, dep.client, nil); err != nil {
		t.Fatalf("ensure error log schema: %v", err)
	}
	if err := EnsureRedirectSchema(ctx, dep, nil); err != nil {
		t.Fatalf("ensure redirect schema: %v", err)
	}
	if err := EnsureNotFoundHitsSchema(ctx, dep, nil); err != nil {
		t.Fatalf("ensure hit schema: %v", err)
	}
	// Boot runs these on every start, so they must be idempotent.
	if err := EnsureRedirectSchema(ctx, dep, nil); err != nil {
		t.Fatalf("redirect schema must be idempotent: %v", err)
	}
	if err := EnsureNotFoundHitsSchema(ctx, dep, nil); err != nil {
		t.Fatalf("hit schema must be idempotent: %v", err)
	}

	rules := []*RedirectRule{
		{SourcePath: "/f/a", TargetURL: "https://example.com/a"},
		{SourcePath: "/f/b", TargetURL: "/f/c"},
	}
	if saved, err := UpsertRedirects(ctx, dep, rules); err != nil || saved != 2 {
		t.Fatalf("upsert: saved=%d err=%v", saved, err)
	}
	// MySQL reports 0 affected rows when nothing changes; re-saving an identical
	// rule must not fall through to the insert and hit the unique index.
	if _, err := UpsertRedirects(ctx, dep, []*RedirectRule{
		{SourcePath: "/f/a", TargetURL: "https://example.com/a"},
	}); err != nil {
		t.Fatalf("re-saving an identical rule must not fail: %v", err)
	}
	if _, err := UpsertRedirects(ctx, dep, []*RedirectRule{
		{SourcePath: "/f/b", TargetURL: "https://example.com/b"},
	}); err != nil {
		t.Fatalf("updating a target must not fail: %v", err)
	}

	list, err := ListRedirects(ctx, dep)
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(list))
	}
	for _, rule := range list {
		// New rules must start enabled; a regression here silently disables them.
		if !rule.Enabled {
			t.Fatalf("rule %q must be enabled after creation", rule.SourcePath)
		}
		if rule.SourcePath == "/f/b" && rule.TargetURL != "https://example.com/b" {
			t.Fatalf("target was not updated: %q", rule.TargetURL)
		}
	}

	if target, ok := LookupRedirect(ctx, dep, "/f/a"); !ok || target != "https://example.com/a" {
		t.Fatalf("lookup /f/a = %q, %v", target, ok)
	}

	var targetID int
	for _, rule := range list {
		if rule.SourcePath == "/f/a" {
			targetID = rule.ID
		}
	}
	if _, err := SetRedirectEnabled(ctx, dep, []int{targetID}, false); err != nil {
		t.Fatalf("disable rule: %v", err)
	}
	if target, ok := LookupRedirect(ctx, dep, "/f/a"); ok {
		t.Fatalf("a disabled rule must not serve traffic, got %q", target)
	}

	if _, err := SetRedirectEnabled(ctx, dep, nil, true); err != nil {
		t.Fatalf("enable all: %v", err)
	}
	if target, ok := LookupRedirect(ctx, dep, "/f/a"); !ok || target != "https://example.com/a" {
		t.Fatalf("enable-all did not restore the rule: %q, %v", target, ok)
	}

	// Counters accumulate in memory, then the flusher folds them into the table.
	resetHitBuffer()
	RecordNotFoundHit("/f/a")
	RecordNotFoundHit("/f/a")
	RecordNotFoundHit("/f/b")
	flushNotFoundHits(ctx, dep)

	stats, err := NotFoundStats(ctx, dep, NotFoundFilter{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("not found stats: %v", err)
	}
	if stats.Total != 2 {
		t.Fatalf("expected 2 paths, got %d", stats.Total)
	}
	if stats.Items[0].Path != "/f/a" || stats.Items[0].Count != 2 {
		t.Fatalf("most requested path must be /f/a with 2 hits, got %+v", stats.Items[0])
	}
	if stats.Items[0].RuleID == 0 || stats.Items[0].TargetURL != "https://example.com/a" {
		t.Fatalf("rule must be attached to the row, got %+v", stats.Items[0])
	}
	if stats.Items[1].TargetURL != "https://example.com/b" {
		t.Fatalf("second row rule mismatch: %+v", stats.Items[1])
	}

	future := time.Now().Add(time.Hour)
	filtered, err := NotFoundStats(ctx, dep, NotFoundFilter{Page: 1, PageSize: 50, Since: &future})
	if err != nil {
		t.Fatalf("filtered stats: %v", err)
	}
	if len(filtered.Items) != 0 {
		t.Fatalf("future range must be empty, got %d", len(filtered.Items))
	}

	// The list and export resolve the author email with a second query; on a
	// single connection that only works if the first cursor was closed first.
	if _, err := dep.raw.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS users (
  id integer PRIMARY KEY AUTOINCREMENT,
  deleted_at datetime NULL,
  email varchar(100) NOT NULL,
  nick varchar(100) NOT NULL
)`); err != nil {
		t.Fatalf("create users table: %v", err)
	}
	if _, err := dep.raw.ExecContext(ctx, `INSERT INTO users (deleted_at, email, nick)
VALUES (NULL, 'a@example.com', 'alice')`); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := insertEntries(ctx, dep, []Entry{{
		CreatedAt: time.Now(),
		Code:      404,
		Message:   "direct link not found",
		Path:      "/f/x",
		UserID:    1,
	}}); err != nil {
		t.Fatalf("insert log: %v", err)
	}

	logs, err := List(ctx, dep, Filter{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list logs: %v", err)
	}
	if logs.Total != 1 || logs.Items[0].UserEmail != "a@example.com" {
		t.Fatalf("the author email was not resolved: %+v", logs.Items)
	}
	exported, err := Export(ctx, dep, Filter{})
	if err != nil {
		t.Fatalf("export logs: %v", err)
	}
	if exported.Total != 1 || exported.Items[0].UserEmail != "a@example.com" {
		t.Fatalf("the export did not resolve the author: %+v", exported.Items)
	}

	// Extra rows for the user and time filters.
	old := time.Now().Add(-48 * time.Hour)
	if err := insertEntries(ctx, dep, []Entry{
		{CreatedAt: old, Code: 50000, Message: "old failure", UserID: 1},
		{CreatedAt: time.Now(), Code: 404, Message: "new failure", Path: "/f/y", UserID: 1},
	}); err != nil {
		t.Fatalf("insert extra logs: %v", err)
	}

	for _, filter := range []Filter{
		{Username: "ali"},
		{Email: "a@example.com"},
		{UserID: 1},
	} {
		filter.Page, filter.PageSize = 1, 10
		res, err := List(ctx, dep, filter)
		if err != nil {
			t.Fatalf("filter %+v: %v", filter, err)
		}
		if res.Total != 3 {
			t.Fatalf("filter %+v: expected 3 rows, got %d", filter, res.Total)
		}
	}

	if res, err := List(ctx, dep, Filter{Username: "nobody", Page: 1, PageSize: 10}); err != nil || res.Total != 0 {
		t.Fatalf("unknown user must match nothing: total=%d err=%v", res.Total, err)
	}

	// The time comparison must work against the stored datetime format: a bad
	// format pairing silently returns every row or none.
	since := time.Now().Add(-24 * time.Hour)
	recent, err := List(ctx, dep, Filter{Since: &since, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("time filter: %v", err)
	}
	if recent.Total != 2 {
		t.Fatalf("expected the 2 recent rows, got %d", recent.Total)
	}

	got, err := Get(ctx, dep, recent.Items[0].ID)
	if err != nil || got == nil {
		t.Fatalf("get entry: %v %v", got, err)
	}
	if got.UserEmail != "a@example.com" {
		t.Fatalf("detail did not resolve the author: %+v", got)
	}

	// A partial purge only removes the 48h-old row.
	if n, err := DeleteBefore(ctx, dep, 24*time.Hour); err != nil || n != 1 {
		t.Fatalf("partial purge: n=%d err=%v", n, err)
	}

	// pruneNotFoundHits drops counters that have gone quiet for a long time.
	resetHitBuffer()
	RecordNotFoundHit("/f/stale")
	flushNotFoundHits(ctx, dep)
	if _, err := dep.raw.ExecContext(ctx, `UPDATE not_found_hits SET last_seen = ? WHERE path = ?`,
		time.Now().Add(-365*24*time.Hour), "/f/stale"); err != nil {
		t.Fatalf("age the stale counter: %v", err)
	}
	pruneNotFoundHits(ctx, dep, 180*24*time.Hour)
	var stale int
	if err := dep.raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM not_found_hits WHERE path = ?`, "/f/stale").Scan(&stale); err != nil {
		t.Fatalf("count stale counter: %v", err)
	}
	if stale != 0 {
		t.Fatalf("the stale counter must be pruned, %d left", stale)
	}

	// "Clear everything" in the log page must also reset the 404 report, but the
	// paths that have a redirect rule are configuration and must survive with
	// their counters reset, so the 302 stays visible in the report.
	if _, err := DeleteBefore(ctx, dep, 0); err != nil {
		t.Fatalf("delete all: %v", err)
	}
	stats, err = NotFoundStats(ctx, dep, NotFoundFilter{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("stats after wipe: %v", err)
	}
	if stats.Total != 2 {
		t.Fatalf("paths with redirect rules must survive the wipe, got %d", stats.Total)
	}
	for _, item := range stats.Items {
		if item.Count != 0 {
			t.Fatalf("counters must be reset for %q, got %d", item.Path, item.Count)
		}
		if item.RuleID == 0 || item.TargetURL == "" {
			t.Fatalf("surviving path %q lost its redirect rule", item.Path)
		}
	}
}

// TestEnsureRulePathsHaveHitsSQLite simulates a rule whose counter row was
// deleted by an older build: the boot repair must bring the path back so the
// configured 302 is visible again.
func TestEnsureRulePathsHaveHitsSQLite(t *testing.T) {
	ctx := context.Background()
	dep := newDiagTestDep(t)

	if err := EnsureSchema(ctx, dep.client, nil); err != nil {
		t.Fatalf("ensure log schema: %v", err)
	}
	if err := EnsureRedirectSchema(ctx, dep, nil); err != nil {
		t.Fatalf("ensure redirect schema: %v", err)
	}
	if err := EnsureNotFoundHitsSchema(ctx, dep, nil); err != nil {
		t.Fatalf("ensure hit schema: %v", err)
	}

	now := time.Now()
	var res sql.Result
	if err := dep.client.Driver().Exec(ctx,
		`INSERT INTO redirect_rules (created_at, updated_at, source_path, target_url, enabled) VALUES (?, ?, ?, ?, 1)`,
		[]any{now, now, "/kept", "https://example.com/kept"}, &res); err != nil {
		t.Fatalf("insert rule: %v", err)
	}
	// No counter row exists, exactly like a database wiped by the old cleanup.
	if err := ensureRulePathsHaveHits(ctx, dep); err != nil {
		t.Fatalf("repair rule paths: %v", err)
	}
	if err := ensureRulePathsHaveHits(ctx, dep); err != nil {
		t.Fatalf("repair must be idempotent: %v", err)
	}

	rows := new(entsql.Rows)
	if err := dep.client.Driver().Query(ctx, `SELECT path, hits FROM not_found_hits`, []any{}, rows); err != nil {
		t.Fatalf("query hits: %v", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var path string
		var hits int64
		if err := rows.Scan(&path, &hits); err != nil {
			t.Fatalf("scan hit: %v", err)
		}
		if path != "/kept" {
			t.Fatalf("unexpected restored path %q", path)
		}
		if hits != 0 {
			t.Fatalf("restored row must start at zero hits, got %d", hits)
		}
		count++
	}
	if count != 1 {
		t.Fatalf("expected exactly one restored row, got %d", count)
	}
}
