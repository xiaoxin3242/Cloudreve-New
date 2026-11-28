package shortlink

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
)

// Link is one short link as returned to the admin page and to the direct link
// dialog.
type Link struct {
	ID            int    `json:"id"`
	Slug          string `json:"slug"`
	URL           string `json:"url"`
	DirectLinkID  int    `json:"direct_link_id"`
	DirectLinkURL string `json:"direct_link_url"`
	FileID        int    `json:"file_id"`
	FileName      string `json:"file_name"`
	FileNameLive  string `json:"file_name_live"`
	// FileType mirrors the direct link type: 0 = file, 1 = folder. The UI
	// uses it to render the bound-target card (folder icon + caption).
	FileType int `json:"file_type"`
	OwnerID       int    `json:"owner_id"`
	OwnerNick     string `json:"owner_nick"`
	OwnerEmail    string `json:"owner_email"`
	CreatedBy     int    `json:"created_by"`
	// DomainID binds the link to a managed short link domain; 0 means the
	// legacy default domain (custom domain setting or the site URL).
	DomainID      int    `json:"domain_id"`
	Remark        string `json:"remark"`
	ForceDownload bool   `json:"force_download"`
	Enabled       bool   `json:"enabled"`
	Invalidated   bool   `json:"invalidated"`
	Hits          int64  `json:"hits"`
	// VisitsWindow is the number of visits inside the requested statistics
	// window; FileSize and EstimatedTraffic come from the target file.
	VisitsWindow     int64      `json:"visits_window"`
	FileSize         int64      `json:"file_size"`
	EstimatedTraffic int64      `json:"estimated_traffic"`
	LastAccessAt     *time.Time `json:"last_access_at,omitempty"`
	LastIP           string     `json:"last_ip,omitempty"`
	LastUserAgent    string     `json:"last_user_agent,omitempty"`
	LastReferer      string     `json:"last_referer,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	// ExpiresAt stops the redirect when the time has passed; MaxVisits stops it
	// after that many hits (0 = unlimited). Both are owner/admin adjustable.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	MaxVisits int64      `json:"max_visits"`
	// Per-link hotlink guard: "" = off, "white"/"black" with the domain list.
	HotlinkMode       string   `json:"hotlink_mode"`
	HotlinkDomains    []string `json:"hotlink_domains"`
	HotlinkAllowEmpty bool     `json:"hotlink_allow_empty"`
}

// Filter narrows the short link list.
type Filter struct {
	Keyword      string
	Status       string // enabled | disabled | invalid | ""
	OwnerID      int
	CreatedBy    int
	FileID       int
	DirectLinkID int
	Since        *time.Time
	Until        *time.Time
	// VisitRange (24h/7d/31d) asks List to fill the per-link window counters.
	VisitRange     string
	OrderBy        string
	OrderDirection string
	Page           int
	PageSize       int
	// Limit switches List to a single unpaged read with that many rows. The
	// export uses it: paging with OFFSET while links are created or deleted can
	// repeat and skip rows and costs one round trip per page.
	Limit int
}

// ListResult is the paginated short link payload.
type ListResult struct {
	Items    []*Link `json:"items"`
	Total    int     `json:"total"`
	Page     int     `json:"page"`
	PageSize int     `json:"page_size"`
	// CollectVisits tells the client whether the window counters above can be
	// trusted: with the visit trail off they are always zero.
	CollectVisits bool `json:"collect_visits"`
}

// StatsResult backs the cards at the top of the admin page.
type StatsResult struct {
	Total       int          `json:"total"`
	Enabled     int          `json:"enabled"`
	Disabled    int          `json:"disabled"`
	Invalidated int          `json:"invalidated"`
	TotalHits   int64        `json:"total_hits"`
	TodayHits   int          `json:"today_hits"`
	Top         []*Link      `json:"top"`
	Trend       []TrendPoint `json:"trend"`
	// CollectVisits tells the dashboard whether the trend and the "today" counter
	// can be non-zero at all.
	CollectVisits bool `json:"collect_visits"`
}

// TrendPoint is one day of the seven-day visit chart.
type TrendPoint struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

const (
	defaultPageSize = 20
	maxPageSize     = 100
	maxExportLinks  = 10000
)

const linkColumns = `s.id, s.slug, s.direct_link_id, s.file_id, s.file_name, s.owner_id, s.created_by,
s.force_download, s.enabled, s.invalidated, s.hits, s.last_access_at, s.last_ip,
s.last_user_agent, s.last_referer, s.created_at, s.updated_at,
COALESCE(d.name, ''), COALESCE(u.nick, ''), COALESCE(u.email, ''), s.remark, s.domain_id,
s.expires_at, s.max_visits, s.hotlink_mode, s.hotlink_domains, s.hotlink_allow_empty,
COALESCE(d.type, 0)`

const linkFrom = ` FROM short_links s
LEFT JOIN direct_links d ON d.id = s.direct_link_id
LEFT JOIN users u ON u.id = s.owner_id`

// List returns one page of short links, newest/most visited first by default.
func List(ctx context.Context, dep dependency.Dep, f Filter, siteBase string) (*ListResult, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	page, pageSize := normalizePage(f.Page, f.PageSize)
	if f.Limit > 0 {
		page = 1
		pageSize = f.Limit
		if pageSize > maxExportLinks {
			pageSize = maxExportLinks
		}
	}
	if !Ready() {
		// The tables do not exist yet (a failed bootstrap): an empty page is the
		// honest answer, querying here would surface as a 500 in both UIs.
		return &ListResult{Items: []*Link{}, Page: page, PageSize: pageSize}, nil
	}
	where, args := buildWhere(f)

	var rows entsql.Rows
	countQuery := rebind(drv.Dialect(), `SELECT COUNT(*)`+linkFrom+where)
	if err := drv.Query(ctx, countQuery, args, &rows); err != nil {
		return nil, fmt.Errorf("failed to count short links: %w", err)
	}
	total := 0
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan short link count: %w", err)
		}
	}
	rows.Close()

	order := buildOrder(f)
	listQuery := rebind(drv.Dialect(), `SELECT `+linkColumns+linkFrom+where+order+` LIMIT ? OFFSET ?`)
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	if err := drv.Query(ctx, listQuery, listArgs, &rows); err != nil {
		return nil, fmt.Errorf("failed to list short links: %w", err)
	}

	settings := LoadSettings(ctx, dep)
	items := make([]*Link, 0, pageSize)
	for rows.Next() {
		link, err := scanLink(rows, settings, siteBase, dep)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, link)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("failed to scan short links: %w", err)
	}
	// Release the result set before the statistics queries: with a single
	// database connection (SQLite) they would otherwise wait on this one until
	// the context expires.
	rows.Close()

	// Domain-aware public URLs; safe here because the result set is closed.
	resolveLinkURLs(ctx, dep, items, settings, siteBase)

	// Window counters depend on the module's own tables; when the schema is not
	// ready (bootstrap failed) they are skipped instead of failing the whole list.
	ready := Ready()
	collectVisits := settings.CollectVisits && ready
	// With the trail switched off every counter would be zero: the two extra
	// queries per page would only confirm that.
	if collectVisits && strings.TrimSpace(f.VisitRange) != "" {
		if err := AttachVisitWindows(ctx, dep, items, f.VisitRange); err != nil {
			// A missing statistics table (partial bootstrap) must not break the
			// list: skip the counters and flag them as unavailable.
			dep.Logger().Debug("Failed to attach short link visit windows: %s", err)
			collectVisits = false
		}
	}

	return &ListResult{
		Items:         items,
		Total:         total,
		Page:          page,
		PageSize:      pageSize,
		CollectVisits: collectVisits,
	}, nil
}

// Get loads a single short link with the same enrichments as the list.
func Get(ctx context.Context, dep dependency.Dep, id int, siteBase string) (*Link, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return nil, nil
	}

	query := rebind(drv.Dialect(), `SELECT `+linkColumns+linkFrom+` WHERE s.id = ? LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{id}, &rows); err != nil {
		return nil, fmt.Errorf("failed to get short link: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("failed to read short link: %w", err)
		}
		return nil, nil
	}
	link, err := scanLink(rows, LoadSettings(ctx, dep), siteBase, dep)
	// Release the result set before the size query: with a single connection
	// (SQLite) it would otherwise wait on this cursor until the context expires.
	rows.Close()
	if err != nil {
		return nil, err
	}
	// The detail dialog shows the size of the bound file; the list only fills it
	// when a statistics window was requested, so a plain Get has to do it here.
	if link.FileID > 0 {
		if sizes, sizeErr := fileSizesFor(ctx, dep, []int{link.FileID}); sizeErr == nil {
			link.FileSize = sizes[link.FileID]
		} else {
			dep.Logger().Debug("Failed to read the file size of short link %d: %s", link.ID, sizeErr)
		}
	}
	// The result set is closed at this point, so the domains table may be read.
	resolveLinkURLs(ctx, dep, []*Link{link}, LoadSettings(ctx, dep), siteBase)
	return link, nil
}

// Stats aggregates the numbers shown at the top of the admin page.
func Stats(ctx context.Context, dep dependency.Dep, siteBase string) (*StatsResult, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return &StatsResult{Top: []*Link{}, Trend: []TrendPoint{}}, nil
	}

	res := &StatsResult{Top: []*Link{}, Trend: []TrendPoint{}}
	var rows entsql.Rows
	query := rebind(drv.Dialect(), `SELECT
COUNT(*),
COALESCE(SUM(CASE WHEN enabled = 1 AND invalidated = 0 THEN 1 ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN enabled = 0 AND invalidated = 0 THEN 1 ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN invalidated = 1 THEN 1 ELSE 0 END), 0),
COALESCE(SUM(hits), 0)
FROM short_links`)
	if err := drv.Query(ctx, query, []any{}, &rows); err != nil {
		return nil, fmt.Errorf("failed to aggregate short links: %w", err)
	}
	if rows.Next() {
		var enabled, disabled, invalidated int
		var hits int64
		if err := rows.Scan(&res.Total, &enabled, &disabled, &invalidated, &hits); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan short link stats: %w", err)
		}
		res.Enabled, res.Disabled, res.Invalidated, res.TotalHits = enabled, disabled, invalidated, hits
	}
	rows.Close()

	topQuery := rebind(drv.Dialect(), `SELECT `+linkColumns+linkFrom+
		` WHERE s.enabled = 1 AND s.invalidated = 0 ORDER BY s.hits DESC, s.created_at DESC LIMIT 10`)
	settings := LoadSettings(ctx, dep)
	if err := drv.Query(ctx, topQuery, []any{}, &rows); err != nil {
		return nil, fmt.Errorf("failed to list top short links: %w", err)
	}
	for rows.Next() {
		link, err := scanLink(rows, settings, siteBase, dep)
		if err != nil {
			rows.Close()
			return nil, err
		}
		res.Top = append(res.Top, link)
	}
	rows.Close()
	// The result set is closed, so the domains table may be read.
	resolveLinkURLs(ctx, dep, res.Top, settings, siteBase)

	// Trend and the "today" counter only exist when the module can actually
	// record visits: a disabled switch or a missing schema both mean zero.
	collectVisits := settings.CollectVisits && Ready()
	if collectVisits {
		trend, today, err := visitTrend(ctx, dep)
		if err != nil {
			// The other cards still render; the trend must not take the page down,
			// but the operator should see in the log why it is empty.
			dep.Logger().Debug("Failed to aggregate the short link visit trend: %s", err)
		} else {
			res.Trend, res.TodayHits = trend, today
		}
	}
	res.CollectVisits = collectVisits
	return res, nil
}

func scanLink(rows entsql.Rows, settings Settings, siteBase string, dep dependency.Dep) (*Link, error) {
	link := &Link{}
	var forceDownload, enabled, invalidated int
	var lastAccess, expiresAt sql.NullTime
	var maxVisits int64
	var hotlinkDomains string
	var hotlinkAllowEmpty int

	if err := rows.Scan(&link.ID, &link.Slug, &link.DirectLinkID, &link.FileID, &link.FileName,
		&link.OwnerID, &link.CreatedBy, &forceDownload, &enabled, &invalidated, &link.Hits,
		&lastAccess, &link.LastIP, &link.LastUserAgent, &link.LastReferer, &link.CreatedAt, &link.UpdatedAt,
		&link.FileNameLive, &link.OwnerNick, &link.OwnerEmail, &link.Remark, &link.DomainID,
		&expiresAt, &maxVisits, &link.HotlinkMode, &hotlinkDomains, &hotlinkAllowEmpty, &link.FileType); err != nil {
		return nil, fmt.Errorf("failed to scan short link row: %w", err)
	}

	link.ForceDownload = forceDownload == 1
	link.Enabled = enabled == 1
	link.Invalidated = invalidated == 1
	if lastAccess.Valid {
		t := lastAccess.Time
		link.LastAccessAt = &t
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		link.ExpiresAt = &t
	}
	link.MaxVisits = maxVisits
	if link.HotlinkMode != "" && hotlinkDomains != "" {
		link.HotlinkDomains = strings.Split(hotlinkDomains, "\n")
	} else {
		link.HotlinkDomains = []string{}
	}
	link.HotlinkAllowEmpty = hotlinkAllowEmpty == 1

	// The public URL is resolved by resolveLinkURLs AFTER the result set has
	// been released: it may need the domains table, and a nested query on the
	// same single connection (SQLite) would block forever.
	name := link.FileNameLive
	if name == "" {
		name = link.FileName
	}
	if link.DirectLinkID > 0 && name != "" {
		hashID := hashid.EncodeSourceLinkID(dep.HashIDEncoder(), link.DirectLinkID)
		link.DirectLinkURL = strings.TrimRight(siteBase, "/") + "/f/" + hashID + "/" + url.PathEscape(name)
		if link.ForceDownload {
			link.DirectLinkURL = strings.Replace(link.DirectLinkURL, "/f/", "/f/d/", 1)
		}
	}
	return link, nil
}

// resolveLinkURLs builds every link's public URL from its bound domain. It
// must only run after the result set carrying the links has been closed: it
// reads the domains table, which would deadlock on a single-connection SQLite
// if called inside the scan loop.
func resolveLinkURLs(ctx context.Context, dep dependency.Dep, items []*Link, settings Settings, siteBase string) {
	for _, link := range items {
		link.URL = DomainBase(ctx, dep, settings, siteBase, link.DomainID) + "/" + settings.Prefix + "/" + link.Slug
	}
}

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	return page, pageSize
}

func buildWhere(f Filter) (string, []any) {
	cond := []string{"1 = 1"}
	args := []any{}

	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		// Cut by characters: a byte slice may end in the middle of a multi-byte
		// rune, which makes MySQL reject the whole LIKE parameter.
		kw = truncateRunes(kw, 200)
		// LIKE wildcards must match literally: a "100%" query would otherwise
		// match every row. The pipe character is the escape char because, unlike
		// a backslash, it survives every dialect's string literal rules.
		esc := strings.NewReplacer("|", "||", "%", "|%", "_", "|_").Replace(kw)
		like := "%" + esc + "%"
		// Both names are searched: the snapshot taken at creation time and the
		// name the direct link carries now. A file renamed after the link was
		// created is found by either spelling.
		cond = append(cond, "(s.slug LIKE ? ESCAPE '|' OR s.file_name LIKE ? ESCAPE '|' OR COALESCE(d.name, '') LIKE ? ESCAPE '|' OR s.remark LIKE ? ESCAPE '|')")
		args = append(args, like, like, like, like)
	}
	switch f.Status {
	case "invalid":
		cond = append(cond, "s.invalidated = 1")
	case "disabled":
		cond = append(cond, "s.enabled = 0 AND s.invalidated = 0")
	case "enabled":
		cond = append(cond, "s.enabled = 1 AND s.invalidated = 0")
	}
	if f.OwnerID > 0 {
		cond = append(cond, "s.owner_id = ?")
		args = append(args, f.OwnerID)
	}
	if f.CreatedBy > 0 {
		cond = append(cond, "s.created_by = ?")
		args = append(args, f.CreatedBy)
	}
	if f.FileID > 0 {
		cond = append(cond, "s.file_id = ?")
		args = append(args, f.FileID)
	}
	if f.DirectLinkID > 0 {
		cond = append(cond, "s.direct_link_id = ?")
		args = append(args, f.DirectLinkID)
	}
	if f.Since != nil {
		cond = append(cond, "s.created_at >= ?")
		args = append(args, *f.Since)
	}
	if f.Until != nil {
		cond = append(cond, "s.created_at <= ?")
		args = append(args, *f.Until)
	}
	return " WHERE " + strings.Join(cond, " AND "), args
}

func buildOrder(f Filter) string {
	direction := "DESC"
	if strings.EqualFold(f.OrderDirection, "asc") {
		direction = "ASC"
	}
	// The id tiebreaker keeps the order total: without it rows that share the
	// sort value can swap places between two requests, which makes a page hold
	// the same row twice while another one never shows up.
	switch f.OrderBy {
	case "created_at":
		return " ORDER BY s.created_at " + direction + ", s.id " + direction
	case "last_access_at":
		return " ORDER BY s.last_access_at " + direction + ", s.id " + direction
	case "slug":
		return " ORDER BY s.slug " + direction + ", s.id " + direction
	case "file_name":
		return " ORDER BY COALESCE(NULLIF(d.name, ''), s.file_name) " + direction + ", s.id " + direction
	default:
		return " ORDER BY s.hits " + direction + ", s.created_at " + direction + ", s.id " + direction
	}
}

// visitTrend aggregates the visits of the last seven days. MySQL and Postgres
// render the day in SQL; SQLite reads the raw timestamps because its strftime()
// cannot parse the format the driver stores.
func visitTrend(ctx context.Context, dep dependency.Dep) ([]TrendPoint, int, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, 0, fmt.Errorf("database driver is unavailable")
	}

	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -6)

	buckets := map[string]int{}
	countTrendRows := func(rows entsql.Rows) error {
		defer rows.Close()
		for rows.Next() {
			var day string
			var count int
			if err := rows.Scan(&day, &count); err != nil {
				return fmt.Errorf("failed to scan visit trend: %w", err)
			}
			buckets[day] = count
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("failed to read visit trend: %w", err)
		}
		return nil
	}

	// MySQL and Postgres know how to render a day from their own timestamp
	// column, so the trend can be aggregated without moving every row over the
	// wire. SQLite stores timestamps in a format its strftime() does not always
	// understand, so it keeps reading the raw values instead.
	dialectName := drv.Dialect()
	var dayExpr string
	switch dialectName {
	case dialect.MySQL:
		dayExpr = "DATE_FORMAT(created_at, '%Y-%m-%d')"
	case dialect.Postgres:
		dayExpr = "to_char(created_at, 'YYYY-MM-DD')"
	}

	if dayExpr != "" {
		query := rebind(dialectName, `SELECT `+dayExpr+` AS d, COUNT(*) FROM short_link_visits
WHERE created_at >= ? GROUP BY d`)
		var rows entsql.Rows
		if err := drv.Query(ctx, query, []any{start}, &rows); err != nil {
			return nil, 0, fmt.Errorf("failed to query visit trend: %w", err)
		}
		if err := countTrendRows(rows); err != nil {
			return nil, 0, err
		}
	} else {
		query := rebind(dialectName, `SELECT created_at FROM short_link_visits WHERE created_at >= ?`)
		var rows entsql.Rows
		if err := drv.Query(ctx, query, []any{start}, &rows); err != nil {
			return nil, 0, fmt.Errorf("failed to query visit trend: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var at time.Time
			if err := rows.Scan(&at); err != nil {
				return nil, 0, fmt.Errorf("failed to scan visit trend: %w", err)
			}
			buckets[at.In(now.Location()).Format("2006-01-02")]++
		}
		if err := rows.Err(); err != nil {
			return nil, 0, fmt.Errorf("failed to read visit trend: %w", err)
		}
	}

	points := make([]TrendPoint, 0, 7)
	today := 0
	todayKey := now.Format("2006-01-02")
	for i := 0; i < 7; i++ {
		day := start.AddDate(0, 0, i)
		key := day.Format("2006-01-02")
		count := buckets[key]
		points = append(points, TrendPoint{Date: key, Count: count})
		if key == todayKey {
			today = count
		}
	}
	return points, today, nil
}
