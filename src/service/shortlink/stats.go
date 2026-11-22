package shortlink

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
)

// Statistics windows offered by the list column and the detail panel.
const (
	Range24h = "24h"
	Range7d  = "7d"
	Range31d = "31d"

	defaultRange = Range7d
	maxStatRows  = 100000

	// statsChunkSize bounds the number of ids in one IN (...) list: SQLite
	// rejects statements with more than 999 bound parameters, and an export can
	// carry thousands of links.
	statsChunkSize = 400
)

// ParseRange normalises a requested window. Unknown or empty values fall back
// to the last seven days.
func ParseRange(raw string) (string, time.Duration) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case Range24h:
		return Range24h, 24 * time.Hour
	case Range31d:
		return Range31d, 31 * 24 * time.Hour
	default:
		return defaultRange, 7 * 24 * time.Hour
	}
}

// Bucket is one slice of a pie chart.
type Bucket struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

// LinkStats is the payload behind the statistics panel.
type LinkStats struct {
	Range            string    `json:"range"`
	Since            time.Time `json:"since"`
	Visits           int64     `json:"visits"`
	Hits             int64     `json:"hits"`
	CollectVisits    bool      `json:"collect_visits"`
	RetentionDays    int       `json:"retention_days"`
	FileSize         int64     `json:"file_size"`
	EstimatedTraffic int64     `json:"estimated_traffic"`
	EstimateFromHits bool      `json:"estimate_from_hits"`
	Devices          []Bucket  `json:"devices"`
	Browsers         []Bucket  `json:"browsers"`
	Truncated        bool      `json:"truncated"`
}

// LinkStatsFor aggregates one window of visits for a single short link.
func LinkStatsFor(ctx context.Context, dep dependency.Dep, linkID int, rawRange string) (*LinkStats, error) {
	link, err := Get(ctx, dep, linkID, "")
	if err != nil {
		return nil, err
	}
	if link == nil {
		return nil, fmt.Errorf("short link not found")
	}

	settings := LoadSettings(ctx, dep)
	rng, window := ParseRange(rawRange)
	stats := &LinkStats{
		Range:         rng,
		Since:         time.Now().Add(-window),
		Hits:          link.Hits,
		RetentionDays: settings.RetentionDays,
		Devices:       []Bucket{},
		Browsers:      []Bucket{},
	}
	if link.FileID > 0 {
		if sizes, err := fileSizesFor(ctx, dep, []int{link.FileID}); err == nil {
			stats.FileSize = sizes[link.FileID]
		}
	}

	// Only collect the trail when the module owns a ready schema: with the
	// bootstrap failed the table may not exist and the panel should degrade to
	// the lifetime estimate instead of returning a 500.
	collected := settings.CollectVisits && Ready()
	if collected {
		agents, truncated, err := visitAgents(ctx, dep, linkID, stats.Since)
		if err != nil {
			// A partially bootstrapped schema may miss the visit table; the panel
			// then degrades to the lifetime estimate instead of a 500.
			dep.Logger().Debug("Failed to read short link visits: %s", err)
			collected = false
		} else {
			stats.Truncated = truncated

			devices := map[string]int64{}
			browsers := map[string]int64{}
			var total int64
			for _, agent := range agents {
				devices[ClassifyDevice(agent.UA)] += agent.Count
				browsers[ClassifyBrowser(agent.UA)] += agent.Count
				total += agent.Count
			}
			stats.Visits = total
			stats.Devices = sortedBuckets(devices)
			stats.Browsers = sortedBuckets(browsers)
		}
	}
	stats.CollectVisits = collected

	if stats.Visits > 0 {
		stats.EstimatedTraffic = saturatingProduct(stats.FileSize, stats.Visits)
	} else if !collected {
		// Without the visit trail the window count is unknown; the lifetime
		// counter is the only available basis and is flagged as such.
		stats.EstimateFromHits = true
		stats.EstimatedTraffic = saturatingProduct(stats.FileSize, link.Hits)
	}
	return stats, nil
}

// saturatingProduct multiplies two non-negative counters and clamps the result
// to MaxInt64: a huge file with a huge visit count must not wrap around into a
// negative traffic estimate.
func saturatingProduct(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt64/b {
		return math.MaxInt64
	}
	return a * b
}

// AttachVisitWindows fills VisitsWindow, FileSize and EstimatedTraffic for one
// page of links. Only called when the caller asked for a window, so the regular
// list stays as cheap as before.
func AttachVisitWindows(ctx context.Context, dep dependency.Dep, items []*Link, rawRange string) error {
	if len(items) == 0 {
		return nil
	}

	_, window := ParseRange(rawRange)
	since := time.Now().Add(-window)

	ids := make([]int, 0, len(items))
	fileIDs := make([]int, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
		if item.FileID > 0 {
			fileIDs = append(fileIDs, item.FileID)
		}
	}

	counts, err := visitBucketRows(ctx, dep, ids, since)
	if err != nil {
		return err
	}
	sizes, err := fileSizesFor(ctx, dep, fileIDs)
	if err != nil {
		// Sizes are only needed for the traffic estimate. Failing the whole list
		// because the upstream files table could not be read (or differs between
		// versions) would take the page down for a nice-to-have column.
		dep.Logger().Debug("Failed to read file sizes for short link statistics: %s", err)
		sizes = map[int]int64{}
	}

	for _, item := range items {
		item.VisitsWindow = counts[item.ID]
		item.FileSize = sizes[item.FileID]
		item.EstimatedTraffic = saturatingProduct(item.FileSize, item.VisitsWindow)
	}
	return nil
}

// agentCount is one distinct user agent with the number of visits it carried.
type agentCount struct {
	UA    string
	Count int64
}

// visitAgents returns the distinct user agents of one link inside the window
// together with their visit count. Aggregating in SQL keeps a busy link from
// shipping one row per visit: a 31 day window can hold hundreds of thousands of
// rows while the number of distinct browsers rarely exceeds a few thousand.
// The most frequent agents are kept when the distinct count is capped.
func visitAgents(ctx context.Context, dep dependency.Dep, linkID int, since time.Time) ([]agentCount, bool, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, false, fmt.Errorf("database driver is unavailable")
	}

	query := rebind(drv.Dialect(), `SELECT user_agent, COUNT(*) AS n FROM short_link_visits
WHERE short_link_id = ? AND created_at >= ? GROUP BY user_agent ORDER BY n DESC LIMIT ?`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{linkID, since, maxStatRows + 1}, &rows); err != nil {
		return nil, false, fmt.Errorf("failed to query visits: %w", err)
	}
	defer rows.Close()

	agents := make([]agentCount, 0, 256)
	for rows.Next() {
		var agent agentCount
		if err := rows.Scan(&agent.UA, &agent.Count); err != nil {
			return nil, false, fmt.Errorf("failed to scan visit: %w", err)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("failed to read visits: %w", err)
	}

	truncated := len(agents) > maxStatRows
	if truncated {
		agents = agents[:maxStatRows]
	}
	return agents, truncated, nil
}

// visitBucketRows counts the visits of several links in one query per chunk.
func visitBucketRows(ctx context.Context, dep dependency.Dep, ids []int, since time.Time) (map[int]int64, error) {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return map[int]int64{}, nil
	}

	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	counts := make(map[int]int64, len(ids))
	for start := 0; start < len(ids); start += statsChunkSize {
		end := start + statsChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]

		args := make([]any, 0, len(chunk)+1)
		args = append(args, since)
		for _, id := range chunk {
			args = append(args, id)
		}
		query := rebind(drv.Dialect(), `SELECT short_link_id, COUNT(*) FROM short_link_visits
WHERE created_at >= ? AND short_link_id IN (`+placeholders(len(chunk))+`) GROUP BY short_link_id`)

		var rows entsql.Rows
		if err := drv.Query(ctx, query, args, &rows); err != nil {
			return nil, fmt.Errorf("failed to count visits: %w", err)
		}
		for rows.Next() {
			var id int
			var count int64
			if err := rows.Scan(&id, &count); err != nil {
				rows.Close()
				return nil, fmt.Errorf("failed to scan visit count: %w", err)
			}
			counts[id] = count
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to read visit count: %w", err)
		}
		rows.Close()
	}
	return counts, nil
}

// fileSizesFor returns the current size of every requested file, chunked for
// the same reason as visitBucketRows.
func fileSizesFor(ctx context.Context, dep dependency.Dep, ids []int) (map[int]int64, error) {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return map[int]int64{}, nil
	}

	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	sizes := make(map[int]int64, len(ids))
	for start := 0; start < len(ids); start += statsChunkSize {
		end := start + statsChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]

		args := make([]any, 0, len(chunk))
		for _, id := range chunk {
			args = append(args, id)
		}
		query := rebind(drv.Dialect(), `SELECT id, size FROM files WHERE id IN (`+placeholders(len(chunk))+`)`)

		var rows entsql.Rows
		if err := drv.Query(ctx, query, args, &rows); err != nil {
			return nil, fmt.Errorf("failed to query file sizes: %w", err)
		}
		for rows.Next() {
			var id int
			var size int64
			if err := rows.Scan(&id, &size); err != nil {
				rows.Close()
				return nil, fmt.Errorf("failed to scan file size: %w", err)
			}
			sizes[id] = size
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to read file size: %w", err)
		}
		rows.Close()
	}
	return sizes, nil
}

// ClassifyDevice maps a user agent to a device family key. The keys are
// translated on the client, so they must stay stable.
func ClassifyDevice(ua string) string {
	if ua == "" {
		return "other"
	}
	s := strings.ToLower(ua)
	switch {
	case strings.Contains(s, "ipad"), strings.Contains(s, "tablet"),
		strings.Contains(s, "kindle"), strings.Contains(s, "playbook"):
		return "tablet"
	case strings.Contains(s, "iphone"), strings.Contains(s, "ipod"), strings.Contains(s, "ios"):
		return "ios"
	case strings.Contains(s, "android"):
		if strings.Contains(s, "mobile") {
			return "android"
		}
		// Most Android tablets omit "Mobile" from their user agent.
		return "tablet"
	case strings.Contains(s, "macintosh") && strings.Contains(s, "mobile"):
		// iPadOS 13+ reports a desktop Safari user agent: only the Mobile token
		// distinguishes it from a Mac.
		return "tablet"
	case strings.Contains(s, "windows"):
		return "windows"
	case strings.Contains(s, "mac os"), strings.Contains(s, "macintosh"):
		return "macos"
	case strings.Contains(s, "linux"), strings.Contains(s, "x11"):
		return "linux"
	default:
		return "other"
	}
}

// ClassifyBrowser maps a user agent to a browser family key.
func ClassifyBrowser(ua string) string {
	if ua == "" {
		return "other"
	}
	s := strings.ToLower(ua)
	switch {
	case strings.Contains(s, "micromessenger"):
		return "wechat"
	case strings.Contains(s, "edg/"), strings.Contains(s, "edga/"), strings.Contains(s, "edgios"),
		// Legacy EdgeHTML reported itself as "Edge/18.19041".
		strings.Contains(s, "edge/"):
		return "edge"
	case strings.Contains(s, "opr/"), strings.Contains(s, "opera"):
		return "opera"
	case strings.Contains(s, "firefox"),
		// iOS Firefox keeps Gecko but renames the token.
		strings.Contains(s, "fxios"):
		return "firefox"
	// Chrome must be checked before Safari: its user agent contains both.
	case strings.Contains(s, "chrome"), strings.Contains(s, "crios"):
		return "chrome"
	case strings.Contains(s, "safari"):
		return "safari"
	default:
		return "other"
	}
}

func sortedBuckets(counts map[string]int64) []Bucket {
	out := make([]Bucket, 0, len(counts))
	for key, count := range counts {
		if count <= 0 {
			continue
		}
		out = append(out, Bucket{Key: key, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	return out
}
