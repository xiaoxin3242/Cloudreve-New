package shortlink

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
)

// Visit is one short link access shown in the admin detail dialog.
type Visit struct {
	ID        int       `json:"id"`
	LinkID    int       `json:"link_id"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Referer   string    `json:"referer"`
}

// VisitFilter narrows the visit list. Since/Until are inclusive. Limit turns
// the call into a single unpaged read (used by the export): walking pages with
// OFFSET while new rows arrive can repeat and skip rows.
type VisitFilter struct {
	LinkID int
	Slug   string
	Since  *time.Time
	Until  *time.Time
	Page   int
	// PageSize caps one page; the export uses Limit instead.
	PageSize int
	Limit    int
	// Keyword searches ip/user_agent/referer (LIKE contains). Only honoured
	// when the visit search switch is on; the caller enforces that.
	Keyword string
}

// VisitResult is the paginated visit payload.
type VisitResult struct {
	Items    []*Visit `json:"items"`
	Total    int      `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"page_size"`
}

// maxVisitBatch bounds one multi-value INSERT: 200 rows x 6 columns stays below
// the bind-parameter limit of every supported driver.
const (
	maxVisitBatch   = 200
	maxVisitPage    = 200
	defaultVisitCap = 50
	maxVisitExport  = 10000
	// maxDeleteChunk bounds one IN (...) list for the bulk deletes: "delete all
	// invalid" can select thousands of links at once.
	maxDeleteChunk = 400
)

// insertVisits appends the detailed rows. The hit counters are already updated,
// so a failure here only loses the forensic trail and never the statistics.
// Rows are written in multi-value batches: one statement per row would cost a
// round trip per visit, and the old code also silently dropped everything past
// the 800th hit of a flush.
func insertVisits(dep dependency.Dep, batch []hit) {
	drv := dep.DBClient().Driver()
	if drv == nil || len(batch) == 0 {
		return
	}

	for start := 0; start < len(batch); start += maxVisitBatch {
		end := start + maxVisitBatch
		if end > len(batch) {
			end = len(batch)
		}
		chunk := batch[start:end]

		var query strings.Builder
		query.WriteString(`INSERT INTO short_link_visits
(short_link_id, slug, created_at, ip, user_agent, referer) VALUES `)
		args := make([]any, 0, len(chunk)*6)
		for i, h := range chunk {
			if i > 0 {
				query.WriteString(",")
			}
			query.WriteString("(?, ?, ?, ?, ?, ?)")
			args = append(args, h.ID, h.Slug, h.At, h.IP, h.UA, h.Ref)
		}

		var res sql.Result
		if err := drv.Exec(context.Background(), rebind(drv.Dialect(), query.String()), args, &res); err != nil {
			// One rejected batch (for example a single oversized row) must not
			// discard every later batch of the same flush.
			dep.Logger().Debug("Failed to insert short link visits: %s", err)
			continue
		}
	}
}

// purgeBatch bounds one purge round. Lowering the retention window on a busy
// site used to run one DELETE over every expired row, which can hold the table
// (and the writers feeding it) for a long time.
const purgeBatch = 2000

// PurgeVisits deletes rows older than the retention window in batches.
func PurgeVisits(ctx context.Context, dep dependency.Dep) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return 0, nil
	}
	settings := LoadSettings(ctx, dep)
	cutoff := time.Now().Add(-time.Duration(settings.RetentionDays) * 24 * time.Hour)

	var total int64
	// Each round removes at most purgeBatch rows; a huge backlog is finished by
	// the next hourly run instead of one very long statement.
	for round := 0; round < 500; round++ {
		var rows entsql.Rows
		query := rebind(drv.Dialect(), `SELECT id FROM short_link_visits WHERE created_at < ? ORDER BY id ASC LIMIT ?`)
		if err := drv.Query(ctx, query, []any{cutoff, purgeBatch}, &rows); err != nil {
			return total, fmt.Errorf("failed to list expired visits: %w", err)
		}
		ids := make([]int, 0, 256)
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to scan expired visit: %w", err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, fmt.Errorf("failed to read expired visits: %w", err)
		}
		rows.Close()
		if len(ids) == 0 {
			return total, nil
		}

		for start := 0; start < len(ids); start += maxDeleteChunk {
			end := start + maxDeleteChunk
			if end > len(ids) {
				end = len(ids)
			}
			chunk := ids[start:end]
			args := make([]any, 0, len(chunk))
			for _, id := range chunk {
				args = append(args, id)
			}
			var res sql.Result
			del := rebind(drv.Dialect(), `DELETE FROM short_link_visits WHERE id IN (`+placeholders(len(chunk))+`)`)
			if err := drv.Exec(ctx, del, args, &res); err != nil {
				return total, fmt.Errorf("failed to purge short link visits: %w", err)
			}
			if n, err := res.RowsAffected(); err == nil {
				total += n
			}
		}
	}
	return total, nil
}

// ListVisits returns the visits of one short link.
func ListVisits(ctx context.Context, dep dependency.Dep, f VisitFilter) (*VisitResult, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	page := f.Page
	if page < 1 {
		page = 1
	}
	pageSize := f.PageSize
	if pageSize < 1 {
		pageSize = defaultVisitCap
	}
	if pageSize > maxVisitPage {
		pageSize = maxVisitPage
	}
	if f.Limit > 0 {
		limit := f.Limit
		if limit > maxVisitExport {
			limit = maxVisitExport
		}
		page, pageSize = 1, limit
	}
	if !Ready() {
		// The visit table may be missing after a failed bootstrap: an empty page
		// is the honest answer, querying would surface as a 500 in both UIs.
		return &VisitResult{Items: []*Visit{}, Page: page, PageSize: pageSize}, nil
	}

	cond := []string{"short_link_id = ?"}
	args := []any{f.LinkID}
	if f.Since != nil {
		cond = append(cond, "created_at >= ?")
		args = append(args, *f.Since)
	}
	if f.Until != nil {
		cond = append(cond, "created_at <= ?")
		args = append(args, *f.Until)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		kw = truncateRunes(kw, 200)
		// The escape character is the pipe: unlike a backslash it survives the
		// string literal rules of every supported dialect.
		esc := strings.NewReplacer("|", "||", "%", "|%", "_", "|_").Replace(kw)
		like := "%" + esc + "%"
		cond = append(cond,
			"(ip LIKE ? ESCAPE '|' OR user_agent LIKE ? ESCAPE '|' OR referer LIKE ? ESCAPE '|')")
		args = append(args, like, like, like)
	}
	where := strings.Join(cond, " AND ")

	countQuery := rebind(drv.Dialect(), `SELECT COUNT(*) FROM short_link_visits WHERE `+where)
	var rows entsql.Rows
	if err := drv.Query(ctx, countQuery, args, &rows); err != nil {
		return nil, fmt.Errorf("failed to count visits: %w", err)
	}
	total := 0
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan visit count: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("failed to count visits: %w", err)
	}
	rows.Close()

	listQuery := rebind(drv.Dialect(), `SELECT id, short_link_id, slug, created_at, ip, user_agent, referer
FROM short_link_visits WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`)
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := drv.Query(ctx, listQuery, listArgs, &rows); err != nil {
		return nil, fmt.Errorf("failed to list visits: %w", err)
	}
	defer rows.Close()

	items := make([]*Visit, 0, pageSize)
	for rows.Next() {
		visit := &Visit{}
		if err := rows.Scan(&visit.ID, &visit.LinkID, &visit.Slug, &visit.CreatedAt, &visit.IP, &visit.UserAgent, &visit.Referer); err != nil {
			return nil, fmt.Errorf("failed to scan visit: %w", err)
		}
		items = append(items, visit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read visits: %w", err)
	}

	return &VisitResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// ClearVisits deletes every visit of one link (or all links when linkID <= 0).
func ClearVisits(ctx context.Context, dep dependency.Dep, linkID int) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return 0, nil
	}

	query := "DELETE FROM short_link_visits"
	args := []any{}
	if linkID > 0 {
		query += " WHERE short_link_id = ?"
		args = append(args, linkID)
	}

	var res sql.Result
	if err := drv.Exec(ctx, rebind(drv.Dialect(), query), args, &res); err != nil {
		return 0, fmt.Errorf("failed to clear visits: %w", err)
	}
	affected, _ := res.RowsAffected()
	if linkID > 0 {
		// "Last access" is a snapshot of the most recent visit; leaving it behind
		// after the trail is gone made the overview show a last visit that no
		// longer exists. The lifetime hit counter is intentionally kept.
		reset := rebind(drv.Dialect(), `UPDATE short_links
SET last_access_at = NULL, last_ip = '', last_user_agent = '', last_referer = ?
WHERE id = ?`)
		if err := drv.Exec(ctx, reset, []any{"", linkID}, &res); err != nil {
			dep.Logger().Debug("Failed to reset the last visit of short link %d: %s", linkID, err)
		}
	}
	return affected, nil
}

// ExportVisits returns up to limit visits for a JSON download in one query.
func ExportVisits(ctx context.Context, dep dependency.Dep, f VisitFilter, limit int) ([]*Visit, error) {
	if limit <= 0 || limit > maxVisitExport {
		limit = maxVisitExport
	}
	f.Page, f.PageSize, f.Limit = 1, limit, limit
	res, err := ListVisits(ctx, dep, f)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

// startVisitWriter is part of Init: it purges old visits once an hour.
func startVisitWriter(dep dependency.Dep) {
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			settings := LoadSettings(context.Background(), dep)
			// Old rows must still expire after the operator turns collection off,
			// otherwise the table keeps whatever was recorded before.
			if n, err := PurgeVisits(context.Background(), dep); err == nil && n > 0 {
				dep.Logger().Info("Purged %d short link visit(s) older than %d days.", n, settings.RetentionDays)
			}
			// The blocked-access log shares the retention window so it cannot
			// grow without bound either.
			if n, err := PurgeBlockHits(context.Background(), dep); err == nil && n > 0 {
				dep.Logger().Info("Purged %d short link block log entr(ies) older than %d days.", n, settings.RetentionDays)
			}
		}
	}()
}
