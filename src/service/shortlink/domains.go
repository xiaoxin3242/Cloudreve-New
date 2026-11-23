package shortlink

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
)

// Domain is one custom short link domain managed by the admin. The stored URL
// is a bare origin ("https://www.123.com"); the public prefix is a global
// setting, so a link served on this domain reads {url}/{prefix}/{slug}.
type Domain struct {
	ID          int    `json:"id"`
	URL         string `json:"url"`
	Note        string `json:"note,omitempty"`
	Enabled     bool   `json:"enabled"`
	Weight      int64  `json:"weight"`
	FallbackURL string `json:"fallback_url,omitempty"`
	// AllowedUsers limits who may pick this domain when creating a link. An
	// empty list means every user; a user who lost access keeps the redirects
	// of their existing links working.
	AllowedUsers []int64 `json:"allowed_users,omitempty"`
	// AllowedUserDetails carries nick/email for the ids above so the admin
	// picker can render name chips instead of bare numbers. Filled by the
	// admin list only; a user that no longer exists shows as an id.
	AllowedUserDetails []DomainUserRef `json:"allowed_user_details,omitempty"`
	// Per-domain slug rules: MinLength/MaxLength bound a custom slug (a
	// dedicated domain may allow as little as 1 character) and RandomLength is
	// the length of generated slugs (0 = follow the global setting).
	MinLength   int    `json:"min_length"`
	MaxLength   int    `json:"max_length"`
	RandomLength int   `json:"random_length"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// DomainUserRef is the display form of one allowed user.
type DomainUserRef struct {
	ID    int64  `json:"id"`
	Nick  string `json:"nick"`
	Email string `json:"email"`
}

const (
	maxDomains      = 20
	maxDomainNote   = 64
	maxFallbackURL  = 512
	maxDomainURL    = 255
	maxDomainWeight = 1000000
	domainsCacheTTL = 30 * time.Second
)

var (
	domainsMu    sync.RWMutex
	domainsCache []*Domain
	domainsAt    time.Time
)

// domainColumns is the projection shared by the domain queries.
const domainColumns = `id, url, note, enabled, weight, fallback_url, allowed_users, min_length, max_length, random_length, created_at, updated_at`

// ListDomains returns every managed domain, highest weight first. This is the
// admin view: disabled entries are included so they can be toggled back on.
func ListDomains(ctx context.Context, dep dependency.Dep) ([]*Domain, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return []*Domain{}, nil
	}

	query := rebind(drv.Dialect(), `SELECT `+domainColumns+` FROM short_link_domains ORDER BY weight DESC, id ASC`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{}, &rows); err != nil {
		return nil, fmt.Errorf("failed to list short link domains: %w", err)
	}
	defer rows.Close()

	out := make([]*Domain, 0, 8)
	for rows.Next() {
		d, err := scanDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read short link domains: %w", err)
	}
	return out, nil
}

// ListDomainsWithDetails is ListDomains enriched with nick/email for the
// allowed users. The redirect hot path must use the plain ListDomains: the
// extra users query runs once per cache TTL otherwise.
func ListDomainsWithDetails(ctx context.Context, dep dependency.Dep) ([]*Domain, error) {
	out, err := ListDomains(ctx, dep)
	if err != nil {
		return nil, err
	}
	attachAllowedUserDetails(ctx, dep, out)
	return out, nil
}

// attachAllowedUserDetails fills in nick/email for every allowed user id in
// one query, so the admin picker renders real names instead of bare ids. A
// user that no longer exists keeps an id-only entry.
func attachAllowedUserDetails(ctx context.Context, dep dependency.Dep, domains []*Domain) {
	if len(domains) == 0 {
		return
	}
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}

	idSet := map[int64]struct{}{}
	for _, d := range domains {
		for _, id := range d.AllowedUsers {
			idSet[id] = struct{}{}
		}
	}
	if len(idSet) == 0 {
		return
	}

	ids := make([]int64, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	details := make(map[int64]DomainUserRef, len(ids))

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
		query := rebind(drv.Dialect(), `SELECT id, COALESCE(nick, ''), COALESCE(email, '') FROM users WHERE id IN (`+placeholders(len(chunk))+`)`)
		var rows entsql.Rows
		if err := drv.Query(ctx, query, args, &rows); err != nil {
			// Display-only enrichment: a failed read degrades to id chips.
			return
		}
		for rows.Next() {
			var ref DomainUserRef
			if err := rows.Scan(&ref.ID, &ref.Nick, &ref.Email); err != nil {
				rows.Close()
				return
			}
			details[ref.ID] = ref
		}
		rows.Close()
	}

	for _, d := range domains {
		d.AllowedUserDetails = make([]DomainUserRef, 0, len(d.AllowedUsers))
		for _, id := range d.AllowedUsers {
			if ref, ok := details[id]; ok {
				d.AllowedUserDetails = append(d.AllowedUserDetails, ref)
			} else {
				d.AllowedUserDetails = append(d.AllowedUserDetails, DomainUserRef{ID: id})
			}
		}
	}
}

// EnabledDomains returns only the entries users may pick from, highest weight
// first. It feeds the domain selectors in the user-facing dialogs.
func EnabledDomains(ctx context.Context, dep dependency.Dep) ([]*Domain, error) {
	all, err := ListDomains(ctx, dep)
	if err != nil {
		return nil, err
	}
	out := make([]*Domain, 0, len(all))
	for _, d := range all {
		if d.Enabled {
			out = append(out, d)
		}
	}
	return out, nil
}

// EnabledDomainsForUser is EnabledDomains restricted to the caller: a domain
// with an allowed-user list only shows up for those users. Restricted domains
// already bound to other users keep serving their redirects regardless.
// Domains the user is explicitly allowed on sort first (their dedicated
// domains), the rest follows the configured weight.
func EnabledDomainsForUser(ctx context.Context, dep dependency.Dep, userID int64) ([]*Domain, error) {
	all, err := ListDomains(ctx, dep)
	if err != nil {
		return nil, err
	}
	dedicated := make([]*Domain, 0, len(all))
	general := make([]*Domain, 0, len(all))
	for _, d := range all {
		if !d.Enabled {
			continue
		}
		if len(d.AllowedUsers) > 0 {
			if !containsUserID(d.AllowedUsers, userID) {
				continue
			}
			// Explicitly granted: always on top of the picker.
			dedicated = append(dedicated, d)
			continue
		}
		general = append(general, d)
	}
	return append(dedicated, general...), nil
}

func containsUserID(ids []int64, userID int64) bool {
	for _, id := range ids {
		if id == userID {
			return true
		}
	}
	return false
}

// DomainInput carries one managed domain from the admin page.
type DomainInput struct {
	ID           int
	URL          string
	Note         string
	Enabled      bool
	Weight       int64
	FallbackURL  string
	AllowedUsers []int64
	// Per-domain slug rules; 0 values fall back to the module defaults.
	MinLength    int
	MaxLength    int
	RandomLength int
}

// resolveDomainSlugLimits normalizes the per-domain length configuration: a
// zero value keeps the module default, min can go down to 1, max must not be
// smaller than min, and the random length either follows the global setting
// (0) or lands inside [min, max].
func resolveDomainSlugLimits(in DomainInput) (int, int, int) {
	const fallbackMin, fallbackMax = minLength, maxSlugLen
	minLen := in.MinLength
	if minLen <= 0 {
		minLen = fallbackMin
	}
	if minLen < 1 {
		minLen = 1
	}
	if minLen > maxSlugLen {
		minLen = maxSlugLen
	}
	maxLen := in.MaxLength
	if maxLen <= 0 {
		maxLen = fallbackMax
	}
	if maxLen < minLen {
		maxLen = minLen
	}
	if maxLen > maxSlugLen {
		maxLen = maxSlugLen
	}
	randomLen := in.RandomLength
	if randomLen < 0 {
		randomLen = 0
	}
	if randomLen > 0 {
		if randomLen < minLen {
			randomLen = minLen
		}
		if randomLen > maxLen {
			randomLen = maxLen
		}
	}
	return minLen, maxLen, randomLen
}

// SlugLimitsForDomain exposes the resolved slug length rules of one domain
// scope to the API layer.
func SlugLimitsForDomain(ctx context.Context, dep dependency.Dep, settings Settings, domainID int) (int, int, int) {
	return domainSlugLimits(ctx, dep, settings, domainID)
}

// domainSlugLimits resolves the slug length rules of one domain scope:
// managed domains carry their own config, the default domain uses the
// dedicated settings, and every zero value falls back to the module defaults.
func domainSlugLimits(ctx context.Context, dep dependency.Dep, settings Settings, domainID int) (int, int, int) {
	if domainID <= 0 {
		minLen := settings.DefaultMinLength
		if minLen <= 0 {
			minLen = minLength
		}
		if minLen < 1 {
			minLen = 1
		}
		maxLen := settings.DefaultMaxLength
		if maxLen <= 0 {
			maxLen = maxSlugLen
		}
		if maxLen < minLen {
			maxLen = minLen
		}
		if maxLen > maxSlugLen {
			maxLen = maxSlugLen
		}
		return minLen, maxLen, settings.Length
	}
	d, err := DomainByID(ctx, dep, domainID)
	if err != nil || d == nil {
		// An unreadable domain must not break link creation: keep the defaults.
		return minLength, maxSlugLen, settings.Length
	}
	minLen, maxLen, randomLen := resolveDomainSlugLimits(DomainInput{
		MinLength:    d.MinLength,
		MaxLength:    d.MaxLength,
		RandomLength: d.RandomLength,
	})
	if randomLen <= 0 {
		randomLen = settings.Length
	}
	return minLen, maxLen, randomLen
}

// SaveDomain creates or updates one domain (ID 0 = create). The URL is stored
// as a normalized origin and must stay unique; a deleted domain's links fall
// back to the default domain through the domain_id = 0 reset.
func SaveDomain(ctx context.Context, dep dependency.Dep, in DomainInput) (*Domain, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return nil, fmt.Errorf("short link schema is not ready")
	}

	normalized, err := normalizeDomainURL(in.URL)
	if err != nil {
		return nil, err
	}
	note := strings.TrimSpace(in.Note)
	if len(note) > maxDomainNote {
		note = truncateRunes(note, maxDomainNote)
	}
	fallback, err := normalizeFallbackURL(in.FallbackURL)
	if err != nil {
		return nil, err
	}
	// A fallback that points back at the managed domain itself produces an
	// infinite 302 loop: every non-short-link request redirects to it, and it
	// is one again when the browser follows it.
	if fallback != "" {
		if self, selfErr := url.Parse(normalized); selfErr == nil {
			if target, targetErr := url.Parse(fallback); targetErr == nil &&
				strings.EqualFold(target.Host, self.Host) {
				return nil, fmt.Errorf("the fallback url must not point back to the domain itself")
			}
		}
	}
	weight := in.Weight
	if weight < 0 {
		weight = 0
	}
	if weight > maxDomainWeight {
		weight = maxDomainWeight
	}

	allowedUsers, err := serializeAllowedUsers(in.AllowedUsers)
	if err != nil {
		return nil, err
	}

	enabled := 0
	if in.Enabled {
		enabled = 1
	}

	now := time.Now()
	// A reversed range is almost certainly a typo: reject it with a clear
	// message instead of silently swapping the values.
	if in.MinLength > 0 && in.MaxLength > 0 && in.MinLength > in.MaxLength {
		return nil, fmt.Errorf("the minimum slug length cannot exceed the maximum")
	}
	minLen, maxLen, randomLen := resolveDomainSlugLimits(in)
	if in.ID <= 0 {
		if count, countErr := countDomains(ctx, dep); countErr != nil {
			return nil, countErr
		} else if count >= maxDomains {
			return nil, fmt.Errorf("at most %d short link domains can be managed", maxDomains)
		}

		var res sql.Result
		insert := rebind(drv.Dialect(), `INSERT INTO short_link_domains
(url, note, enabled, weight, fallback_url, allowed_users, min_length, max_length, random_length, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err := drv.Exec(ctx, insert, []any{normalized, note, enabled, weight, fallback, allowedUsers, minLen, maxLen, randomLen, now, now}, &res); err != nil {
			if isDuplicateKeyError(err) {
				return nil, fmt.Errorf("this domain is already managed")
			}
			return nil, fmt.Errorf("failed to save short link domain: %w", err)
		}
	} else {
		var res sql.Result
		// The unique key doubles as the duplicate guard on update: rewriting a
		// row to an origin another row already uses is rejected by the index.
		update := rebind(drv.Dialect(), `UPDATE short_link_domains
SET url = ?, note = ?, enabled = ?, weight = ?, fallback_url = ?, allowed_users = ?, min_length = ?, max_length = ?, random_length = ?, updated_at = ?
WHERE id = ?`)
		if err := drv.Exec(ctx, update, []any{normalized, note, enabled, weight, fallback, allowedUsers, minLen, maxLen, randomLen, now, in.ID}, &res); err != nil {
			if isDuplicateKeyError(err) {
				return nil, fmt.Errorf("this domain is already managed")
			}
			return nil, fmt.Errorf("failed to save short link domain: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			// MySQL reports rows *changed* rather than matched, so saving a
			// domain without touching any value lands here even though the row
			// exists. Only fail when the row is really gone.
			existing, existErr := DomainByID(ctx, dep, in.ID)
			if existErr != nil {
				return nil, existErr
			}
			if existing == nil {
				return nil, fmt.Errorf("short link domain not found")
			}
			return existing, nil
		}
	}

	InvalidateDomains()
	if in.ID > 0 {
		return DomainByID(ctx, dep, in.ID)
	}
	return domainByURL(ctx, dep, normalized)
}

// DeleteDomains removes domains and unbinds every short link that pointed at
// them, so those links fall back to the default domain instead of dying. A
// link whose slug is already taken inside the default scope would violate the
// per-domain unique index, so it gets a numbered suffix appended before the
// move: its public address changes anyway because the domain is gone.
func DeleteDomains(ctx context.Context, dep dependency.Dep, ids []int) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	ids = uniqueIDs(ids)
	if len(ids) == 0 || !Ready() {
		return 0, nil
	}

	readArgs := make([]any, 0, len(ids))
	for _, id := range ids {
		readArgs = append(readArgs, id)
	}

	type linkRef struct {
		id   int
		slug string
	}
	readQuery := rebind(drv.Dialect(), `SELECT id, slug FROM short_links WHERE domain_id IN (`+placeholders(len(ids))+`) ORDER BY id ASC`)
	var rows entsql.Rows
	if err := drv.Query(ctx, readQuery, readArgs, &rows); err != nil {
		return 0, fmt.Errorf("failed to read the short links of the domain: %w", err)
	}
	var links []linkRef
	for rows.Next() {
		var l linkRef
		if err := rows.Scan(&l.id, &l.slug); err != nil {
			rows.Close()
			return 0, fmt.Errorf("failed to scan a short link of the domain: %w", err)
		}
		links = append(links, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("failed to read the short links of the domain: %w", err)
	}

	// The slugs that already live in the default scope, lower-cased for the
	// same case-insensitive comparison the uniqueness check uses.
	occupied := map[string]struct{}{}
	occupiedQuery := rebind(drv.Dialect(), `SELECT LOWER(slug) FROM short_links WHERE domain_id = 0`)
	if err := drv.Query(ctx, occupiedQuery, []any{}, &rows); err != nil {
		return 0, fmt.Errorf("failed to read the default domain slugs: %w", err)
	}
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			rows.Close()
			return 0, fmt.Errorf("failed to scan a default domain slug: %w", err)
		}
		occupied[strings.ToLower(slug)] = struct{}{}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("failed to read the default domain slugs: %w", err)
	}

	var freeIDs []int
	var colliding []linkRef
	for _, l := range links {
		if _, taken := occupied[strings.ToLower(l.slug)]; taken {
			colliding = append(colliding, l)
		} else {
			freeIDs = append(freeIDs, l.id)
		}
	}

	now := time.Now()
	var res sql.Result
	// Non-colliding links move in chunks, keeping every IN list under the
	// per-driver bind-parameter limits.
	var totalMoved int64
	for start := 0; start < len(freeIDs); start += maxDeleteChunk {
		end := start + maxDeleteChunk
		if end > len(freeIDs) {
			end = len(freeIDs)
		}
		chunk := freeIDs[start:end]

		args := make([]any, 0, len(chunk)+1)
		args = append(args, now)
		for _, id := range chunk {
			args = append(args, id)
		}
		moveQuery := rebind(drv.Dialect(), `UPDATE short_links SET domain_id = 0, updated_at = ? WHERE id IN (`+placeholders(len(chunk))+`)`)
		if err := drv.Exec(ctx, moveQuery, args, &res); err != nil {
			return 0, fmt.Errorf("failed to unbind short links: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			totalMoved += n
		}
	}

	// Colliding links are renamed with a deterministic suffix and then moved.
	for _, l := range colliding {
		var newSlug string
		for n := 2; ; n++ {
			suffix := "-" + strconv.Itoa(n)
			candidate := truncateRunes(l.slug, maxSlugLen-len(suffix)) + suffix
			key := strings.ToLower(candidate)
			if _, taken := occupied[key]; !taken {
				newSlug = candidate
				occupied[key] = struct{}{}
				break
			}
		}
		renameQuery := rebind(drv.Dialect(), `UPDATE short_links SET domain_id = 0, slug = ?, updated_at = ? WHERE id = ?`)
		if err := drv.Exec(ctx, renameQuery, []any{newSlug, now, l.id}, &res); err != nil {
			return 0, fmt.Errorf("failed to move and rename short link %d: %w", l.id, err)
		}
		if n, err := res.RowsAffected(); err == nil {
			totalMoved += n
		}
	}
	if totalMoved > 0 {
		dep.Logger().Debug("Unbound %d short links from deleted domains", totalMoved)
	}
	InvalidateSlugCache()

	deleteQuery := rebind(drv.Dialect(), `DELETE FROM short_link_domains WHERE id IN (`+placeholders(len(ids))+`)`)
	if err := drv.Exec(ctx, deleteQuery, readArgs, &res); err != nil {
		return 0, fmt.Errorf("failed to delete short link domains: %w", err)
	}
	InvalidateDomains()
	affected, _ := res.RowsAffected()
	return affected, nil
}

// DomainByID loads one managed domain, nil when it does not exist.
func DomainByID(ctx context.Context, dep dependency.Dep, id int) (*Domain, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if id <= 0 || !Ready() {
		return nil, nil
	}

	query := rebind(drv.Dialect(), `SELECT `+domainColumns+` FROM short_link_domains WHERE id = ? LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{id}, &rows); err != nil {
		return nil, fmt.Errorf("failed to read short link domain: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("failed to read short link domain: %w", err)
		}
		return nil, nil
	}
	return scanDomain(rows)
}

// cachedDomains reads the domain list through the short TTL cache: the
// fallback check runs on every anonymous request, so the table must not be
// queried in the hot loop.
func cachedDomains(ctx context.Context, dep dependency.Dep) []*Domain {
	domainsMu.RLock()
	if domainsCache != nil && time.Since(domainsAt) < domainsCacheTTL {
		cached := domainsCache
		domainsMu.RUnlock()
		return cached
	}
	domainsMu.RUnlock()

	out, err := ListDomains(ctx, dep)
	if err != nil || out == nil {
		// An unreadable table must not look like "no domains": keep serving the
		// previous list (or none) without caching the failure for a full TTL.
		domainsMu.RLock()
		stale := domainsCache
		domainsMu.RUnlock()
		return stale
	}

	domainsMu.Lock()
	domainsCache = out
	domainsAt = time.Now()
	domainsMu.Unlock()
	return out
}

// InvalidateDomains drops the domain cache after an admin change.
func InvalidateDomains() {
	domainsMu.Lock()
	domainsCache = nil
	domainsAt = time.Time{}
	domainsMu.Unlock()
}

// DomainIDForHost resolves the managed domain a request arrived on. Every
// managed domain is an independent slug namespace, so this decides which
// scope the redirect lookup uses; hosts that are not managed resolve to the
// default domain (0). Disabled domains still serve their bound links.
//
// defaultHost is the host of the legacy default base (custom domain setting
// or the site URL). A managed domain equal to it is skipped: that host was
// already serving scope-0 links before it became "managed", and splitting it
// into a second namespace would 404 every one of those old links.
func DomainIDForHost(ctx context.Context, dep dependency.Dep, host, defaultHost string) int {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || !Ready() {
		return 0
	}

	for _, d := range cachedDomains(ctx, dep) {
		parsed, err := url.Parse(d.URL)
		if err != nil || parsed.Host == "" {
			continue
		}
		if defaultHost != "" && strings.EqualFold(parsed.Host, defaultHost) {
			continue
		}
		if strings.EqualFold(parsed.Host, host) {
			return d.ID
		}
	}
	return 0
}

// FallbackForHost resolves the 302 target configured for the domain the
// request arrived on. Disabled domains never redirect; a matching domain
// without a fallback lets the request continue untouched.
func FallbackForHost(ctx context.Context, dep dependency.Dep, host string) (string, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || !Ready() {
		return "", false
	}

	for _, d := range cachedDomains(ctx, dep) {
		if !d.Enabled {
			continue
		}
		parsed, err := url.Parse(d.URL)
		if err != nil || parsed.Host == "" {
			continue
		}
		if strings.EqualFold(parsed.Host, host) {
			if strings.TrimSpace(d.FallbackURL) == "" {
				return "", false
			}
			return d.FallbackURL, true
		}
	}
	return "", false
}

// DomainBase resolves the public base URL of a link: a managed domain when the
// link is bound to one, otherwise the legacy custom domain or the site URL.
func DomainBase(ctx context.Context, dep dependency.Dep, settings Settings, siteBase string, domainID int) string {
	if domainID > 0 {
		for _, d := range cachedDomains(ctx, dep) {
			if d.ID == domainID {
				return strings.TrimRight(d.URL, "/")
			}
		}
	}
	base := settings.Domain
	if base == "" {
		base = siteBase
	}
	return strings.TrimRight(base, "/")
}

func scanDomain(rows entsql.Rows) (*Domain, error) {
	d := &Domain{}
	var enabled int
	var allowedUsers string
	if err := rows.Scan(&d.ID, &d.URL, &d.Note, &enabled, &d.Weight, &d.FallbackURL, &allowedUsers,
		&d.MinLength, &d.MaxLength, &d.RandomLength, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return nil, fmt.Errorf("failed to scan short link domain: %w", err)
	}
	d.Enabled = enabled == 1
	d.AllowedUsers = parseAllowedUsers(allowedUsers)
	return d, nil
}

// parseAllowedUsers reads the stored "1,5,23" list into a sorted, de-duplicated
// id slice. Malformed fragments are dropped instead of failing the whole read.
func parseAllowedUsers(raw string) []int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	seen := map[int64]struct{}{}
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// serializeAllowedUsers writes the id list back into the stored form, keeping
// the column width in check.
func serializeAllowedUsers(ids []int64) (string, error) {
	if len(ids) == 0 {
		return "", nil
	}
	seen := map[int64]struct{}{}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		parts = append(parts, strconv.FormatInt(id, 10))
		if len(parts) >= 100 {
			break
		}
	}
	out := strings.Join(parts, ",")
	if len(out) > 512 {
		return "", fmt.Errorf("too many users in the allowed list")
	}
	return out, nil
}

func countDomains(ctx context.Context, dep dependency.Dep) (int, error) {
	drv := dep.DBClient().Driver()
	var rows entsql.Rows
	query := rebind(drv.Dialect(), `SELECT COUNT(*) FROM short_link_domains`)
	if err := drv.Query(ctx, query, []any{}, &rows); err != nil {
		return 0, fmt.Errorf("failed to count short link domains: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, nil
	}
	var n int
	if err := rows.Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to scan short link domain count: %w", err)
	}
	return n, nil
}

func domainByURL(ctx context.Context, dep dependency.Dep, normalized string) (*Domain, error) {
	drv := dep.DBClient().Driver()
	query := rebind(drv.Dialect(), `SELECT `+domainColumns+` FROM short_link_domains WHERE url = ? LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{normalized}, &rows); err != nil {
		return nil, fmt.Errorf("failed to read short link domain: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, fmt.Errorf("short link domain disappeared after creation")
	}
	return scanDomain(rows)
}

// normalizeDomainURL reduces an admin-supplied address to a bare origin:
// scheme http/https, no path, query, fragment, user info or trailing slash.
// The host is lower-cased so the uniqueness index is case-insensitive.
func normalizeDomainURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("domain url is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid domain url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("domain url must use http or https")
	}
	if strings.TrimSpace(parsed.EscapedPath()) != "" && parsed.EscapedPath() != "/" {
		return "", fmt.Errorf("domain url must not contain a path")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", fmt.Errorf("domain url must be a bare origin")
	}
	return parsed.Scheme + "://" + strings.ToLower(parsed.Host), nil
}

// normalizeFallbackURL validates the optional 302 target: it must be an
// absolute http(s) address when set at all.
func normalizeFallbackURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("fallback url must be an absolute http(s) address")
	}
	if len(raw) > maxFallbackURL {
		return "", fmt.Errorf("fallback url is too long")
	}
	return raw, nil
}

// isDuplicateKeyError recognises a unique-index violation across the three
// supported dialects: SQLite says "UNIQUE constraint failed", Postgres
// "duplicate key value violates unique constraint" and MySQL "Error 1062:
// Duplicate entry ...", so both keywords have to be matched.
func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}
