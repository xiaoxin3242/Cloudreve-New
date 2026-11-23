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

// CreateInput describes a new short link. Slug may be empty to auto-generate.
type CreateInput struct {
	Slug          string
	DirectLinkID  int
	FileID        int
	FileName      string
	OwnerID       int
	CreatedBy     int
	Remark        string
	ForceDownload bool
	// DomainID binds the link to a managed short link domain; 0 keeps the
	// legacy default domain.
	DomainID int
	// Optional share guard: ExpiresAt nil = never expires, MaxVisits <= 0 =
	// unlimited visits.
	ExpiresAt *time.Time
	MaxVisits int64
}

// Create inserts a short link, generating a unique slug when the caller did not
// supply one.
func Create(ctx context.Context, dep dependency.Dep, in CreateInput, settings Settings, siteBase string) (*Link, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if in.DirectLinkID <= 0 {
		return nil, fmt.Errorf("direct link is required")
	}

	slug := strings.TrimSpace(in.Slug)
	// Slug length rules follow the domain the link is bound to: a managed
	// domain carries its own min/max/random config, the default domain uses
	// the dedicated settings, and 0 values fall back to the module defaults.
	minLen, maxLen, randomLen := domainSlugLimits(ctx, dep, settings, in.DomainID)
	if slug == "" {
		generated, err := UniqueSlug(ctx, dep, settings, in.DomainID, randomLen)
		if err != nil {
			return nil, err
		}
		slug = generated
	} else {
		if !settings.AllowCustom {
			return nil, fmt.Errorf("custom short link keywords are disabled")
		}
		if err := ValidateSlugLimits(ctx, dep, slug, settings, minLen, maxLen); err != nil {
			return nil, err
		}
		taken, err := SlugTaken(ctx, dep, slug, in.DomainID)
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, fmt.Errorf("slug %q is already in use", slug)
		}
	}

	now := time.Now()
	// The hotlink columns are always written explicitly: hotlink_domains is a
	// TEXT column without a DEFAULT (MySQL strict mode rejects one), so an
	// INSERT that skips it would fail.
	insert := rebind(drv.Dialect(), `INSERT INTO short_links
(created_at, updated_at, slug, direct_link_id, file_id, file_name, owner_id, created_by, remark,
force_download, enabled, invalidated, hits, domain_id, expires_at, max_visits, hotlink_mode, hotlink_domains, hotlink_allow_empty)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0, 0, ?, ?, ?, '', '', 1)`)

	force := 0
	if in.ForceDownload {
		force = 1
	}
	maxVisits := in.MaxVisits
	if maxVisits < 0 {
		maxVisits = 0
	}
	var res sql.Result
	if err := drv.Exec(ctx, insert, []any{now, now, slug, in.DirectLinkID, in.FileID, in.FileName,
		in.OwnerID, in.CreatedBy, in.Remark, force, in.DomainID, in.ExpiresAt, maxVisits}, &res); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") ||
			strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			// Two submissions racing through the SlugTaken pre-check hit the
			// per-domain unique index here: report it like the pre-check does,
			// which the dialogs already map to a localised "already in use".
			return nil, fmt.Errorf("slug %q is already in use", slug)
		}
		return nil, fmt.Errorf("failed to create short link: %w", err)
	}
	InvalidateSlugCache()

	id, err := findID(ctx, dep, slug, in.DomainID)
	if err != nil {
		return nil, err
	}
	link, err := Get(ctx, dep, id, siteBase)
	if err != nil {
		return nil, err
	}
	if link == nil {
		return nil, fmt.Errorf("short link disappeared after creation")
	}
	return link, nil
}

// FindExisting returns an enabled short link already created by the same user
// for the same direct link, domain and note, so repeated clicks do not pile up
// duplicates while a different note or domain still creates a separate link.
func FindExisting(ctx context.Context, dep dependency.Dep, directLinkID, createdBy, domainID int, forceDownload bool, remark, siteBase string) (*Link, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	force := 0
	if forceDownload {
		force = 1
	}
	query := rebind(drv.Dialect(), `SELECT id FROM short_links
WHERE direct_link_id = ? AND created_by = ? AND domain_id = ? AND force_download = ? AND remark = ? AND enabled = 1 AND invalidated = 0
ORDER BY id DESC LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{directLinkID, createdBy, domainID, force, remark}, &rows); err != nil {
		return nil, fmt.Errorf("failed to query existing short link: %w", err)
	}
	if !rows.Next() {
		rows.Close()
		return nil, nil
	}
	var id int
	if err := rows.Scan(&id); err != nil {
		rows.Close()
		return nil, fmt.Errorf("failed to scan short link id: %w", err)
	}
	// Close before the next query: with a single database connection the open
	// cursor would make Get below block forever.
	rows.Close()
	return Get(ctx, dep, id, siteBase)
}

// FindByDirectLink returns the short links pointing at one direct link. A
// positive createdBy limits the result to the links that user created, which is
// what the file dialog shows: a link created by somebody else is not theirs.
func FindByDirectLink(ctx context.Context, dep dependency.Dep, directLinkID, createdBy int, siteBase string) ([]*Link, error) {
	const size = 100
	res, err := List(ctx, dep, Filter{DirectLinkID: directLinkID, CreatedBy: createdBy, Page: 1, PageSize: size, OrderBy: "created_at", OrderDirection: "desc"}, siteBase)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

// UpdateSlug renames a short link.
func UpdateSlug(ctx context.Context, dep dependency.Dep, id int, slug string, settings Settings, domainID int) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	slug = strings.TrimSpace(slug)

	current, err := Get(ctx, dep, id, "")
	if err != nil {
		return err
	}
	if current == nil {
		return fmt.Errorf("short link not found")
	}
	// domainID is the binding the caller is about to apply (the current one
	// when no rebind accompanies the rename): the length rules follow it, so a
	// dedicated domain may accept 1-character slugs.
	minLen, maxLen, _ := domainSlugLimits(ctx, dep, settings, domainID)
	if err := ValidateSlugLimits(ctx, dep, slug, settings, minLen, maxLen); err != nil {
		return err
	}

	if current.Slug != slug || domainID != current.DomainID {
		// Uniqueness is scoped to the link's domain: the same slug may exist on
		// another managed domain.
		taken, err := SlugTakenExcept(ctx, dep, slug, current.DomainID, id)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("slug %q is already in use", slug)
		}
	}

	var res sql.Result
	query := rebind(drv.Dialect(), `UPDATE short_links SET slug = ?, updated_at = ? WHERE id = ?`)
	if err := drv.Exec(ctx, query, []any{slug, time.Now(), id}, &res); err != nil {
		return fmt.Errorf("failed to update short link: %w", err)
	}
	InvalidateSlugCache()
	return nil
}

// SetRemark stores the note shown next to a link. An empty value clears it.
func SetRemark(ctx context.Context, dep dependency.Dep, id int, remark string) error {
	if err := ValidateRemark(remark); err != nil {
		return err
	}
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}
	var res sql.Result
	query := rebind(drv.Dialect(), `UPDATE short_links SET remark = ?, updated_at = ? WHERE id = ?`)
	if err := drv.Exec(ctx, query, []any{remark, time.Now(), id}, &res); err != nil {
		return fmt.Errorf("failed to update short link remark: %w", err)
	}
	return nil
}

// SetForceDownload toggles the download behaviour of one link.
func SetForceDownload(ctx context.Context, dep dependency.Dep, id int, forceDownload bool) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}
	force := 0
	if forceDownload {
		force = 1
	}
	var res sql.Result
	query := rebind(drv.Dialect(), `UPDATE short_links SET force_download = ?, updated_at = ? WHERE id = ?`)
	if err := drv.Exec(ctx, query, []any{force, time.Now(), id}, &res); err != nil {
		return fmt.Errorf("failed to update short link: %w", err)
	}
	InvalidateSlugCache()
	return nil
}

// SetLinkLimits stores the optional share guard of one link: expiresAt nil
// clears the expiry (the link becomes permanent again) and maxVisits <= 0
// removes the visit cap. Both writes share one statement and drop the slug
// cache, so the redirect path re-reads the new values right away.
func SetLinkLimits(ctx context.Context, dep dependency.Dep, id int, expiresAt *time.Time, maxVisits int64) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}
	if maxVisits < 0 {
		maxVisits = 0
	}
	var res sql.Result
	query := rebind(drv.Dialect(), `UPDATE short_links SET expires_at = ?, max_visits = ?, updated_at = ? WHERE id = ?`)
	if err := drv.Exec(ctx, query, []any{expiresAt, maxVisits, time.Now(), id}, &res); err != nil {
		return fmt.Errorf("failed to update the short link limits: %w", err)
	}
	InvalidateSlugCache()
	return nil
}

// Hotlink protection modes of a single link.
const (
	hotlinkModeOff    = ""
	hotlinkModeWhite  = "white"
	hotlinkModeBlack  = "black"
	maxHotlinkDomains = 50
)

// SetHotlink stores the per-link referer allow/deny configuration. An empty
// mode disables the protection; the domain list is normalized to one
// lower-cased host per line (scheme/path stripped, 50 lines max). The empty
// list with an active mode is rejected: a white list without entries would
// block every referrer by accident.
func SetHotlink(ctx context.Context, dep dependency.Dep, id int, mode, domains string, allowEmpty bool) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != hotlinkModeWhite && mode != hotlinkModeBlack {
		mode = hotlinkModeOff
	}
	var lines []string
	for _, line := range strings.Split(domains, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Tolerate pasted URLs: "https://www.example.com/page" keeps the host.
		if !strings.HasPrefix(line, ".") {
			if i := strings.Index(line, "://"); i >= 0 {
				line = line[i+3:]
			}
			if i := strings.IndexAny(line, "/?#"); i >= 0 {
				line = line[:i]
			}
		}
		line = strings.ToLower(strings.TrimSuffix(line, "."))
		if len(line) > 255 {
			line = line[:255]
		}
		if line == "" {
			continue
		}
		lines = append(lines, line)
		if len(lines) >= maxHotlinkDomains {
			break
		}
	}
	if mode != hotlinkModeOff && len(lines) == 0 {
		return fmt.Errorf("a hotlink rule needs at least one domain")
	}

	var res sql.Result
	query := rebind(drv.Dialect(), `UPDATE short_links SET hotlink_mode = ?, hotlink_domains = ?, hotlink_allow_empty = ?, updated_at = ? WHERE id = ?`)
	if err := drv.Exec(ctx, query, []any{mode, strings.Join(lines, "\n"), allowEmpty, time.Now(), id}, &res); err != nil {
		return fmt.Errorf("failed to update the hotlink settings: %w", err)
	}
	InvalidateSlugCache()
	return nil
}

// SetEnabled enables or disables a batch of links.
func SetEnabled(ctx context.Context, dep dependency.Dep, ids []int, enabled bool) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}

	value := 0
	if enabled {
		value = 1
	}

	var total int64
	for start := 0; start < len(ids); start += maxDeleteChunk {
		end := start + maxDeleteChunk
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]

		args := make([]any, 0, len(chunk)+2)
		args = append(args, value, time.Now())
		for _, id := range chunk {
			args = append(args, id)
		}
		query := rebind(drv.Dialect(), `UPDATE short_links SET enabled = ?, updated_at = ? WHERE id IN (`+placeholders(len(chunk))+`)`)
		if enabled {
			// An invalidated link points at a target that no longer exists: switching
			// it on would only produce a permanent 404, so it is skipped and reported
			// through the affected count.
			query = rebind(drv.Dialect(), `UPDATE short_links SET enabled = ?, updated_at = ? WHERE invalidated = 0 AND id IN (`+placeholders(len(chunk))+`)`)
		}

		var res sql.Result
		if err := drv.Exec(ctx, query, args, &res); err != nil {
			return total, fmt.Errorf("failed to update short links: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			total += n
		}
	}
	// "Enable all" can hand over thousands of ids; the statement was chunked so
	// every driver stays below its bind-parameter limit.
	if total > 0 {
		InvalidateSlugCache()
	}
	return total, nil
}

// SetDomain rebinds one or more links to a managed short link domain. A
// domainID of 0 moves the links back to the default domain; a positive id must
// exist, which keeps a stale client from pointing links at a deleted domain.
func SetDomain(ctx context.Context, dep dependency.Dep, ids []int, domainID int) (int64, error) {
	if domainID > 0 {
		d, err := DomainByID(ctx, dep, domainID)
		if err != nil {
			return 0, err
		}
		if d == nil {
			return 0, fmt.Errorf("short link domain not found")
		}
	}
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}

	var total int64
	for start := 0; start < len(ids); start += maxDeleteChunk {
		end := start + maxDeleteChunk
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]

		// Case-insensitive guard: the MySQL unique index compares bytes, so
		// moving "ABC" into a scope that already holds "abc" would sail through
		// and leave two links whose redirect lookup is ambiguous. Every other
		// write path checks LOWER(slug), so the rebind must not be the loophole.
		conflictQuery := rebind(drv.Dialect(), `SELECT COUNT(*) FROM short_links s
JOIN short_links t ON t.domain_id = ? AND LOWER(t.slug) = LOWER(s.slug) AND t.id <> s.id
WHERE s.id IN (`+placeholders(len(chunk))+`)`)
		var conflictRows entsql.Rows
		conflictArgs := make([]any, 0, len(chunk)+1)
		conflictArgs = append(conflictArgs, domainID)
		for _, cid := range chunk {
			conflictArgs = append(conflictArgs, cid)
		}
		if err := drv.Query(ctx, conflictQuery, conflictArgs, &conflictRows); err != nil {
			return total, fmt.Errorf("failed to check the target domain: %w", err)
		}
		var conflicts int
		if conflictRows.Next() {
			if err := conflictRows.Scan(&conflicts); err != nil {
				conflictRows.Close()
				return total, fmt.Errorf("failed to check the target domain: %w", err)
			}
		}
		conflictRows.Close()
		if conflicts > 0 {
			return total, fmt.Errorf("some links use a slug that already exists in the target domain")
		}

		args := make([]any, 0, len(chunk)+2)
		args = append(args, domainID, time.Now())
		for _, id := range chunk {
			args = append(args, id)
		}
		query := rebind(drv.Dialect(), `UPDATE short_links SET domain_id = ?, updated_at = ? WHERE id IN (`+placeholders(len(chunk))+`)`)
		var res sql.Result
		if err := drv.Exec(ctx, query, args, &res); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") ||
				strings.Contains(strings.ToLower(err.Error()), "duplicate") {
				// Moving a link into a scope where its slug is already taken
				// violates the per-domain unique index: explain that instead of
				// surfacing a raw database error.
				return total, fmt.Errorf("some links use a slug that already exists in the target domain")
			}
			return total, fmt.Errorf("failed to update short links: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			total += n
		}
	}
	if total > 0 {
		InvalidateSlugCache()
	}
	return total, nil
}

// Delete removes links and their visit history in chunks so a bulk cleanup
// ("delete invalid") never builds one oversized IN list.
func Delete(ctx context.Context, dep dependency.Dep, ids []int) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}

	var affected int64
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
		visitQuery := rebind(drv.Dialect(), `DELETE FROM short_link_visits WHERE short_link_id IN (`+placeholders(len(chunk))+`)`)
		if err := drv.Exec(ctx, visitQuery, args, &res); err != nil {
			dep.Logger().Debug("Failed to delete short link visits: %s", err)
		}

		deleteQuery := rebind(drv.Dialect(), `DELETE FROM short_links WHERE id IN (`+placeholders(len(chunk))+`)`)
		if err := drv.Exec(ctx, deleteQuery, args, &res); err != nil {
			// Earlier chunks may already be gone: drop the cached lookups so a
			// partially applied delete is not served from memory for one TTL.
			InvalidateSlugCache()
			return affected, fmt.Errorf("failed to delete short links: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			affected += n
		}
	}
	InvalidateSlugCache()
	return affected, nil
}

// Keyword is one black/white list entry.
type Keyword struct {
	Keyword   string    `json:"keyword"`
	Type      string    `json:"type"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// ListKeywords returns every keyword entry.
func ListKeywords(ctx context.Context, dep dependency.Dep) ([]*Keyword, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	query := rebind(drv.Dialect(), `SELECT keyword, type, note, created_at FROM short_link_keywords ORDER BY type ASC, keyword ASC`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{}, &rows); err != nil {
		return nil, fmt.Errorf("failed to list keywords: %w", err)
	}
	defer rows.Close()

	out := make([]*Keyword, 0, 32)
	for rows.Next() {
		item := &Keyword{}
		if err := rows.Scan(&item.Keyword, &item.Type, &item.Note, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan keyword: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read keywords: %w", err)
	}
	return out, nil
}

// UpsertKeyword adds or replaces one keyword entry.
func UpsertKeyword(ctx context.Context, dep dependency.Dep, keyword, kind, note string) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return fmt.Errorf("keyword cannot be empty")
	}
	if len(keyword) > 64 {
		keyword = truncateRunes(keyword, 64)
	}
	if kind != "white" {
		kind = "black"
	}
	if len(note) > 255 {
		note = truncateRunes(note, 255)
	}

	now := time.Now()
	var res sql.Result
	// A portable upsert: update first, insert when nothing matched.
	update := rebind(drv.Dialect(), `UPDATE short_link_keywords SET type = ?, note = ? WHERE keyword = ?`)
	if err := drv.Exec(ctx, update, []any{kind, note, keyword}, &res); err == nil {
		if affected, _ := res.RowsAffected(); affected > 0 {
			InvalidateKeywords()
			return nil
		}
	}

	insert := rebind(drv.Dialect(), `INSERT INTO short_link_keywords (keyword, type, note, created_at) VALUES (?, ?, ?, ?)`)
	if err := drv.Exec(ctx, insert, []any{keyword, kind, note, now}, &res); err != nil {
		return fmt.Errorf("failed to save keyword: %w", err)
	}
	InvalidateKeywords()
	return nil
}

// AddBlackKeyword blacklists one slug after a link was flagged from the
// management page. An entry that already exists keeps its note and is only
// switched to the black list: the automatic note must not overwrite what the
// operator wrote by hand.
func AddBlackKeyword(ctx context.Context, dep dependency.Dep, keyword string) error {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return fmt.Errorf("keyword cannot be empty")
	}
	keyword = truncateRunes(keyword, 64)

	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return fmt.Errorf("short link schema is not ready")
	}

	query := rebind(drv.Dialect(), `SELECT note FROM short_link_keywords WHERE keyword = ? LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{keyword}, &rows); err != nil {
		return fmt.Errorf("failed to read keyword: %w", err)
	}
	exists := rows.Next()
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("failed to read keyword: %w", err)
	}
	rows.Close()
	if !exists {
		return UpsertKeyword(ctx, dep, keyword, "black", "blacklisted from the management page")
	}

	var res sql.Result
	update := rebind(drv.Dialect(), `UPDATE short_link_keywords SET type = 'black' WHERE keyword = ?`)
	if err := drv.Exec(ctx, update, []any{keyword}, &res); err != nil {
		return fmt.Errorf("failed to blacklist keyword: %w", err)
	}
	InvalidateKeywords()
	return nil
}

// DeleteKeywords removes keyword entries.
func DeleteKeywords(ctx context.Context, dep dependency.Dep, keywords []string) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	if len(keywords) == 0 {
		return 0, nil
	}

	args := make([]any, 0, len(keywords))
	for _, word := range keywords {
		args = append(args, strings.ToLower(strings.TrimSpace(word)))
	}
	query := rebind(drv.Dialect(), `DELETE FROM short_link_keywords WHERE keyword IN (`+placeholders(len(args))+`)`)

	var res sql.Result
	if err := drv.Exec(ctx, query, args, &res); err != nil {
		return 0, fmt.Errorf("failed to delete keywords: %w", err)
	}
	InvalidateKeywords()
	affected, _ := res.RowsAffected()
	return affected, nil
}

func findID(ctx context.Context, dep dependency.Dep, slug string, domainID int) (int, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	// Scoped like every other slug lookup: the same short code may exist on
	// several managed domains, so the row just inserted must be found in ITS
	// domain scope.
	query := rebind(drv.Dialect(), `SELECT id FROM short_links WHERE LOWER(slug) = LOWER(?) AND domain_id = ? LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{slug, domainID}, &rows); err != nil {
		return 0, fmt.Errorf("failed to query new short link: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, fmt.Errorf("short link was not created")
	}
	var id int
	if err := rows.Scan(&id); err != nil {
		return 0, fmt.Errorf("failed to scan new short link: %w", err)
	}
	return id, nil
}

func uniqueIDs(ids []int) []int {
	seen := make(map[int]struct{}, len(ids))
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// AllIDs returns the ids of every link that still points at a valid direct
// link. It backs the enable-all / disable-all actions. Keyset pagination keeps
// one oversized IN list from being built on a site with tens of thousands of
// links, and no link is silently ignored past a fixed row cap.
func AllIDs(ctx context.Context, dep dependency.Dep) ([]int, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return nil, nil
	}

	const (
		batchSize = 2000
		maxIDs    = 20000
	)
	ids := make([]int, 0, 256)
	lastID := 0
	for len(ids) < maxIDs {
		query := rebind(drv.Dialect(), `SELECT id FROM short_links WHERE invalidated = 0 AND id > ? ORDER BY id ASC LIMIT ?`)
		var rows entsql.Rows
		if err := drv.Query(ctx, query, []any{lastID, batchSize}, &rows); err != nil {
			return nil, fmt.Errorf("failed to list short link ids: %w", err)
		}
		read := 0
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, fmt.Errorf("failed to scan short link id: %w", err)
			}
			ids = append(ids, id)
			lastID = id
			read++
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to read short link ids: %w", err)
		}
		rows.Close()
		if read < batchSize {
			break
		}
	}
	return ids, nil
}

// ReplaceTarget points an existing short link at another direct link. The stale
// "target removed" flag is always cleared; the link is only switched on when the
// caller asks for it (restoring a dead link), so replacing the target of a link
// the user disabled on purpose does not silently re-enable it.
func ReplaceTarget(ctx context.Context, dep dependency.Dep, id, directLinkID, fileID, ownerID int, fileName string, enable bool) error {
	if directLinkID <= 0 {
		return fmt.Errorf("direct link is required")
	}
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	enableValue := 0
	if enable {
		enableValue = 1
	}

	var res sql.Result
	// owner_id is only overwritten when the new owner is known; replacing the
	// target of a link whose file edge could not be read keeps the old value.
	query := rebind(drv.Dialect(), `UPDATE short_links
SET direct_link_id = ?, file_id = ?, file_name = ?,
owner_id = CASE WHEN ? > 0 THEN ? ELSE owner_id END,
invalidated = 0,
enabled = CASE WHEN ? = 1 THEN 1 ELSE enabled END,
updated_at = ?
WHERE id = ?`)
	if err := drv.Exec(ctx, query, []any{directLinkID, fileID, fileName, ownerID, ownerID, enableValue, time.Now(), id}, &res); err != nil {
		return fmt.Errorf("failed to replace the short link target: %w", err)
	}
	InvalidateSlugCache()
	return nil
}

// DeleteInvalid removes every link whose target direct link no longer exists.
// The cleanup runs in rounds: a site that accumulated more dead links than a
// single SELECT cap must still be cleaned in one click.
func DeleteInvalid(ctx context.Context, dep dependency.Dep) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return 0, nil
	}

	var total int64
	for round := 0; round < 50; round++ {
		query := rebind(drv.Dialect(), `SELECT id FROM short_links WHERE invalidated = 1 ORDER BY id ASC LIMIT 1000`)
		var rows entsql.Rows
		if err := drv.Query(ctx, query, []any{}, &rows); err != nil {
			return total, fmt.Errorf("failed to list invalid short links: %w", err)
		}
		ids := make([]int, 0, 64)
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to scan invalid short link: %w", err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, fmt.Errorf("failed to read invalid short links: %w", err)
		}
		rows.Close()
		if len(ids) == 0 {
			return total, nil
		}

		affected, err := Delete(ctx, dep, ids)
		if err != nil {
			return total + affected, err
		}
		total += affected
		if affected == 0 {
			// Something keeps the rows flagged but undeletable; stop instead of
			// looping forever.
			return total, nil
		}
	}
	return total, nil
}

// ExportList collects up to limit links with the same filter as the list page.
func ExportList(ctx context.Context, dep dependency.Dep, f Filter, siteBase string, limit int) ([]*Link, error) {
	if limit <= 0 || limit > maxExportLinks {
		limit = maxExportLinks
	}

	visitRange := f.VisitRange
	// One unpaged read: walking pages with OFFSET while links are created or
	// deleted can repeat and skip rows, and it costs a round trip per page.
	f.Page, f.PageSize, f.Limit = 1, limit, limit
	// The window counters are attached once below instead of inside the query.
	f.VisitRange = ""

	res, err := List(ctx, dep, f, siteBase)
	if err != nil {
		return nil, err
	}
	if visitRange != "" && len(res.Items) > 0 && LoadSettings(ctx, dep).CollectVisits {
		if err := AttachVisitWindows(ctx, dep, res.Items, visitRange); err != nil {
			// Same degradation as the list: a missing statistics table must not
			// turn the whole export into an error.
			dep.Logger().Debug("Failed to attach short link visit windows to export: %s", err)
		}
	}
	return res.Items, nil
}
