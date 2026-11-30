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

// RedirectRule maps a path that keeps returning 404 to another URL. A matching
// rule turns the previous 404 into a 302, which is the practical way to repair
// links that outside sites (players, launchers, bookmarks) still point at.
type RedirectRule struct {
	ID         int       `json:"id"`
	SourcePath string    `json:"source_path"`
	TargetURL  string    `json:"target_url"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// NotFoundItem is one aggregated 404 path.
type NotFoundItem struct {
	Path      string    `json:"path"`
	Count     int64     `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	RuleID    int       `json:"rule_id,omitempty"`
	TargetURL string    `json:"target_url,omitempty"`
	/** 规则存在但被禁用时仍显示目标，由前端标明状态 */
	RuleEnabled bool `json:"rule_enabled,omitempty"`
}

// NotFoundFilter narrows the 404 statistics.
type NotFoundFilter struct {
	Since    *time.Time
	Until    *time.Time
	Keyword  string
	Page     int
	PageSize int
}

// NotFoundResult is the paginated 404 statistics payload.
type NotFoundResult struct {
	Items    []*NotFoundItem `json:"items"`
	Total    int             `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
}

const maxRedirectPathLen = 512

// EnsureRedirectSchema creates the redirect rule table. It mirrors EnsureSchema:
// the first statement is required, so its failure disables the feature instead
// of letting every lookup fail silently.
func EnsureRedirectSchema(ctx context.Context, dep dependency.Dep, l logging.Logger) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	var stmts []string
	switch drv.Dialect() {
	case dialect.MySQL:
		stmts = []string{
			"CREATE TABLE IF NOT EXISTS `redirect_rules` (" +
				"`id` int NOT NULL AUTO_INCREMENT," +
				"`created_at` datetime NOT NULL," +
				"`updated_at` datetime NOT NULL," +
				"`source_path` varchar(512) NOT NULL," +
				"`target_url` varchar(1024) NOT NULL," +
				"`enabled` tinyint NOT NULL DEFAULT 1," +
				"PRIMARY KEY (`id`)," +
				"UNIQUE KEY `uk_redirect_source` (`source_path`)" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin ROW_FORMAT=DYNAMIC",
			// Best-effort patch for tables created before the switch existed.
			"ALTER TABLE `redirect_rules` ADD COLUMN `enabled` tinyint NOT NULL DEFAULT 1",
		}
	case dialect.Postgres:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS "redirect_rules" (
  "id" bigserial PRIMARY KEY,
  "created_at" timestamp NOT NULL,
  "updated_at" timestamp NOT NULL,
  "source_path" varchar(512) NOT NULL,
  "target_url" varchar(1024) NOT NULL,
  "enabled" boolean NOT NULL DEFAULT true
)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS "uk_redirect_source" ON "redirect_rules" ("source_path")`,
			`ALTER TABLE "redirect_rules" ADD COLUMN IF NOT EXISTS "enabled" boolean NOT NULL DEFAULT true`,
		}
	default:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS redirect_rules (
  id integer PRIMARY KEY AUTOINCREMENT,
  created_at datetime NOT NULL,
  updated_at datetime NOT NULL,
  source_path varchar(512) NOT NULL,
  target_url varchar(1024) NOT NULL,
  enabled integer NOT NULL DEFAULT 1
)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uk_redirect_source ON redirect_rules (source_path)`,
			`ALTER TABLE redirect_rules ADD COLUMN enabled integer NOT NULL DEFAULT 1`,
		}
	}

	for i, stmt := range stmts {
		var res sql.Result
		if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil {
			if i == 0 {
				return fmt.Errorf("failed to create redirect rule table: %w", err)
			}
			if l != nil {
				l.Debug("Redirect schema statement skipped: %s", err)
			}
		}
	}
	return nil
}

// ListRedirects returns every rule, oldest first.
func ListRedirects(ctx context.Context, dep dependency.Dep) ([]*RedirectRule, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	query := rebind(drv.Dialect(), `SELECT id, created_at, updated_at, source_path, target_url, enabled
FROM redirect_rules ORDER BY id ASC`)

	rows := new(entsql.Rows)
	if err := drv.Query(ctx, query, []any{}, rows); err != nil {
		return nil, fmt.Errorf("failed to list redirect rules: %w", err)
	}
	defer rows.Close()

	rules := make([]*RedirectRule, 0, 16)
	for rows.Next() {
		r := &RedirectRule{}
		if err := rows.Scan(&r.ID, &r.CreatedAt, &r.UpdatedAt, &r.SourcePath, &r.TargetURL, &r.Enabled); err != nil {
			return nil, fmt.Errorf("failed to scan redirect rule: %w", err)
		}
		rules = append(rules, r)
	}
	return rules, nil
}

// UpsertRedirects creates or updates one rule per item. An update-then-insert
// sequence keeps the statement portable across the supported dialects (MySQL
// and SQLite do not share an upsert syntax with PostgreSQL).
func UpsertRedirects(ctx context.Context, dep dependency.Dep, items []*RedirectRule) (int, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}

	now := time.Now()
	saved := 0
	for _, item := range items {
		path := strings.TrimSpace(item.SourcePath)
		target := strings.TrimSpace(item.TargetURL)
		if path == "" || target == "" {
			continue
		}
		if len(path) > maxRedirectPathLen {
			// Same reason as the 404 counter: a byte slice can split a multi-byte
			// character, and the column counts characters.
			path = truncateNotFoundPath(path)
		}

		updateQuery, updateArgs := rebind(drv.Dialect(),
			`UPDATE redirect_rules SET target_url = ?, updated_at = ? WHERE source_path = ?`),
			[]any{target, now, path}
		var res sql.Result
		if err := drv.Exec(ctx, updateQuery, updateArgs, &res); err != nil {
			return saved, fmt.Errorf("failed to update redirect rule: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected > 0 {
			saved++
			continue
		}

		// MySQL reports 0 affected rows when the target is unchanged, which is not
		// the same as "no row yet": re-saving an identical rule must not fall
		// through to the insert and hit the unique constraint.
		existsQuery, existsArgs := rebind(drv.Dialect(),
			`SELECT COUNT(*) FROM redirect_rules WHERE source_path = ?`), []any{path}
		existsRows := new(entsql.Rows)
		if err := drv.Query(ctx, existsQuery, existsArgs, existsRows); err != nil {
			return saved, fmt.Errorf("failed to check redirect rule: %w", err)
		}
		var exists int
		if existsRows.Next() {
			if err := existsRows.Scan(&exists); err != nil {
				existsRows.Close()
				return saved, fmt.Errorf("failed to scan redirect rule: %w", err)
			}
		}
		existsRows.Close()
		if exists > 0 {
			saved++
			continue
		}

		insertQuery, insertArgs := rebind(drv.Dialect(),
			`INSERT INTO redirect_rules (created_at, updated_at, source_path, target_url, enabled) VALUES (?, ?, ?, ?, ?)`),
			[]any{now, now, path, target, true}
		if err := drv.Exec(ctx, insertQuery, insertArgs, &res); err != nil {
			return saved, fmt.Errorf("failed to create redirect rule: %w", err)
		}
		saved++
	}

	invalidateRedirectCache()
	return saved, nil
}

// DeleteRedirects removes the rules with the given ids.
func DeleteRedirects(ctx context.Context, dep dependency.Dep, ids []int) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}

	query, qargs := rebind(drv.Dialect(),
		`DELETE FROM redirect_rules WHERE id IN (`+strings.Join(placeholders, ",")+`)`), args
	var res sql.Result
	if err := drv.Exec(ctx, query, qargs, &res); err != nil {
		return 0, fmt.Errorf("failed to delete redirect rules: %w", err)
	}
	affected, _ := res.RowsAffected()
	invalidateRedirectCache()
	return affected, nil
}

// ClearRedirects removes every redirect rule in one statement, backing the
// one-click "clear all" action. The result also feeds the confirmation
// dialog, so the operator sees how many live 302s they are about to drop.
func ClearRedirects(ctx context.Context, dep dependency.Dep) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}

	query := rebind(drv.Dialect(), `DELETE FROM redirect_rules`)
	var res sql.Result
	if err := drv.Exec(ctx, query, []any{}, &res); err != nil {
		return 0, fmt.Errorf("failed to clear redirect rules: %w", err)
	}
	affected, _ := res.RowsAffected()
	invalidateRedirectCache()
	return affected, nil
}

// SetRedirectEnabled flips the switch on the given rules, or on every rule when
// ids is empty, which backs the one-click "enable all" action.
func SetRedirectEnabled(ctx context.Context, dep dependency.Dep, ids []int, enabled bool) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}

	now := time.Now()
	var query string
	var args []any
	if len(ids) == 0 {
		query = rebind(drv.Dialect(), `UPDATE redirect_rules SET enabled = ?, updated_at = ?`)
		args = []any{enabled, now}
	} else {
		placeholders := make([]string, len(ids))
		args = make([]any, 0, len(ids)+2)
		args = append(args, enabled, now)
		for i, id := range ids {
			placeholders[i] = "?"
			args = append(args, id)
		}
		query = rebind(drv.Dialect(), `UPDATE redirect_rules SET enabled = ?, updated_at = ? WHERE id IN (`+
			strings.Join(placeholders, ",")+`)`)
	}

	var res sql.Result
	if err := drv.Exec(ctx, query, args, &res); err != nil {
		return 0, fmt.Errorf("failed to update redirect rule status: %w", err)
	}
	affected, _ := res.RowsAffected()
	invalidateRedirectCache()
	return affected, nil
}

var (
	redirectCacheMu  sync.RWMutex
	redirectCache    map[string]string
	redirectCacheAt  time.Time
	redirectCacheTTL = 30 * time.Second
)

// invalidateRedirectCache forces the next lookup to reload the rules, so a
// change made through the admin page applies to the very next request.
func invalidateRedirectCache() {
	redirectCacheMu.Lock()
	redirectCache = nil
	redirectCacheMu.Unlock()
}

// LookupRedirect returns the target URL configured for a request path. The
// whole rule set is cached for a short while: 404 handling sits on the request
// path, and a database round trip per broken link would be wasteful.
func LookupRedirect(ctx context.Context, dep dependency.Dep, path string) (string, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", false
	}

	redirectCacheMu.RLock()
	cache := redirectCache
	fresh := time.Since(redirectCacheAt) < redirectCacheTTL
	redirectCacheMu.RUnlock()

	if cache == nil || !fresh {
		rules, err := ListRedirects(ctx, dep)
		if err != nil {
			// A failing lookup must never break the 404 path itself.
			return "", false
		}
		cache = make(map[string]string, len(rules))
		for _, rule := range rules {
			// Disabled rules stay in the table (so the admin can switch them back
			// on without retyping the target) but must not serve traffic.
			if rule.Enabled {
				cache[rule.SourcePath] = rule.TargetURL
			}
		}

		redirectCacheMu.Lock()
		redirectCache = cache
		redirectCacheAt = time.Now()
		redirectCacheMu.Unlock()
	}

	target, ok := cache[path]
	return target, ok
}

// NotFoundStats aggregates recorded 404 responses by path.
func NotFoundStats(ctx context.Context, dep dependency.Dep, f NotFoundFilter) (*NotFoundResult, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	where := []string{"1 = 1"}
	var args []any
	// The counter stores lifetime totals, so the range narrows by "still being
	// requested in this window" rather than by hits inside it.
	if f.Since != nil {
		where = append(where, "last_seen >= ?")
		args = append(args, *f.Since)
	}
	if f.Until != nil {
		where = append(where, "last_seen <= ?")
		args = append(args, *f.Until)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		where = append(where, "path LIKE ?")
		args = append(args, "%"+truncate(kw, maxKeywordLen)+"%")
	}
	cond := strings.Join(where, " AND ")

	page, size := f.Page, f.PageSize
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 200 {
		size = 50
	}

	countQuery, countArgs := rebind(drv.Dialect(), `SELECT COUNT(*) FROM not_found_hits WHERE `+cond), args
	rows := new(entsql.Rows)
	if err := drv.Query(ctx, countQuery, countArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to count 404 paths: %w", err)
	}
	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan 404 path count: %w", err)
		}
	}
	rows.Close()

	listQuery, listArgs := rebind(drv.Dialect(), `SELECT path, hits, first_seen, last_seen
FROM not_found_hits WHERE `+cond+` ORDER BY hits DESC, path ASC LIMIT ? OFFSET ?`),
		append(append([]any{}, args...), size, (page-1)*size)

	rows = new(entsql.Rows)
	if err := drv.Query(ctx, listQuery, listArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to list 404 paths: %w", err)
	}
	defer rows.Close()

	items := make([]*NotFoundItem, 0, size)
	for rows.Next() {
		item := &NotFoundItem{}
		if err := rows.Scan(&item.Path, &item.Count, &item.FirstSeen, &item.LastSeen); err != nil {
			return nil, fmt.Errorf("failed to scan 404 path: %w", err)
		}
		items = append(items, item)
	}
	// Release the cursor before the rule lookup below: with a single-connection
	// pool (SQLite, or a saturated pool) the second query would wait forever.
	rows.Close()

	// Attach the configured rule, if any, so the admin list can show which paths
	// are already redirected without a second request.
	if rules, err := ListRedirects(ctx, dep); err == nil {
		byPath := make(map[string]*RedirectRule, len(rules))
		for _, rule := range rules {
			byPath[rule.SourcePath] = rule
		}
		for _, item := range items {
			if rule, ok := byPath[item.Path]; ok {
				item.RuleID = rule.ID
				item.TargetURL = rule.TargetURL
				item.RuleEnabled = rule.Enabled
			}
		}
	}

	return &NotFoundResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}
