package shortlink

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster/routes"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/service/folderguard"
	"github.com/gin-gonic/gin"
)

// redirectRecord is the database row needed to serve a short link.
type redirectRecord struct {
	ID            int
	DirectLinkID  int
	Enabled       bool
	Invalidated   bool
	ForceDownload bool
	FileName      string
	// OwnerID drives which user block rules apply to this link; the admin
	// rules (owner 0) apply to every link.
	OwnerID int
	// Hotlink guard: "" = off, "white"/"black" with the domain list and the
	// empty-referer switch.
	HotlinkMode       string
	HotlinkDomains    []string
	HotlinkAllowEmpty bool
	// Hits is the counter snapshot the lookup was built from: the real counter
	// is folded in by the background writer every ten seconds, so a visit limit
	// can be exceeded by the traffic of one flush interval. ExpiresAt nil means
	// the link never expires, MaxVisits 0 means unlimited.
	Hits      int64
	ExpiresAt *time.Time
	MaxVisits int64
}

// hit is one recorded visit waiting to be folded into the counters.
type hit struct {
	ID   int
	Slug string
	At   time.Time
	IP   string
	UA   string
	Ref  string
}

var (
	hitCh = make(chan hit, 2048)

	rateMu    sync.Mutex
	rateState = map[string]*rateCounter{}
)

type rateCounter struct {
	count int
	reset time.Time
}

// TryServe handles GET/HEAD /{prefix}/{slug} plus the POST unlock submits of
// password-protected folder links. It returns false when the request is not a
// short link so the frontend middleware can fall back to the SPA.
func TryServe(c *gin.Context, dep dependency.Dep) bool {
	if !Ready() {
		return false
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost:
	default:
		return false
	}

	settings := LoadSettings(c.Request.Context(), dep)
	slug, sub, ok := MatchPathWithSub(c.Request.URL.EscapedPath(), settings.Prefix)
	if !ok {
		return false
	}

	if !settings.Enabled {
		notFound(c, dep)
		return true
	}
	if settings.IPRateLimit > 0 && !allowIP(clientIP(c), settings.IPRateLimit) {
		c.Header("Cache-Control", "no-store")
		c.String(429, "too many requests")
		c.Abort()
		return true
	}

	// Every managed domain is its own slug namespace: /v/123 may exist on two
	// domains at once, so the lookup is scoped by the host the request arrived
	// on. Hosts that are not managed resolve to the default domain, and so does
	// the default host itself even if an operator added it as a managed domain
	// (its scope-0 links predate that).
	domainID := DomainIDForHost(c.Request.Context(), dep, c.Request.Host, defaultHost(c, dep, settings))
	rec, err := lookupRecord(c.Request.Context(), dep, domainID, slug)
	if err != nil {
		// A database outage must not look like a missing link: the operator has to
		// see the failure in the logs instead of every short link silently 404ing.
		serverError(c, dep)
		return true
	}
	if rec == nil {
		// Loose fallback: a link bound to the default domain stays reachable on
		// managed domains too. This covers hosts whose name never reaches the
		// backend intact (a CDN rewriting the Host header) and manual domain
		// rebinds, where the strict per-domain scope would otherwise 404 a
		// perfectly healthy link.
		if domainID != 0 {
			rec, err = lookupRecord(c.Request.Context(), dep, 0, slug)
			if err != nil {
				serverError(c, dep)
				return true
			}
		}
		// Final fallback: the slug bound to ANY domain. A reverse proxy that
		// rewrites the Host header (the nginx default without
		// "proxy_set_header Host $host") makes every request arrive with an
		// unresolvable host, which would 404 healthy links forever. Found links
		// are still served with their own domain checks; the diagnostic log
		// below tells the operator which host actually arrived.
		if rec == nil {
			rec, err = lookupRecordAnyDomain(c.Request.Context(), dep, slug)
			if err != nil {
				serverError(c, dep)
				return true
			}
		}
		if rec == nil {
			// Nothing anywhere: log the scope the request was resolved to, so a
			// mis-mapped Host (CDN rewrite) is visible in the backend logs.
			dep.Logger().Debug("Short link %q not found (host=%q, resolved domain=%d)",
				slug, c.Request.Host, domainID)
			notFound(c, dep)
			return true
		}
	}
	if !rec.Enabled && !rec.Invalidated {
		// Disabled on purpose by its owner or an admin: never switch it back on
		// behind their back, even when the target still exists.
		dep.Logger().Debug("Short link %q was disabled on purpose", slug)
		notFound(c, dep)
		return true
	}
	// Expiry and the visit limit are evaluated from the cached record: the hits
	// counter lags the real one by one flush interval, so a limit may be
	// exceeded by a few downloads - acceptable for a share guard, and free on
	// the hot path because both values travel with the cached lookup.
	if rec.ExpiresAt != nil && time.Now().After(*rec.ExpiresAt) {
		dep.Logger().Debug("Short link %q has expired", slug)
		expiredPage(c, dep)
		return true
	}
	if rec.MaxVisits > 0 && rec.Hits >= rec.MaxVisits {
		dep.Logger().Debug("Short link %q reached its visit limit", slug)
		limitReachedPage(c, dep)
		return true
	}
	// Block rules: the admin rules apply to every link, the rules of the link's
	// owner only to their own. Evaluation rides the cached rules; white rules
	// exempt before black rules and before a scope-wide default deny. A match
	// is logged asynchronously and the visitor gets a 403 hint page.
	var visitorIP, visitorUA, visitorRef string
	if settings.BlockAdmin || settings.BlockUser {
		visitorIP, visitorUA, visitorRef = clientIP(c), truncate(c.Request.UserAgent(), 512), refererHost(c)
		var activeRules []*BlockRule
		denyAll := false
		if settings.BlockAdmin {
			adminRules := cachedAdminRules(c.Request.Context(), dep)
			activeRules = append(activeRules, adminRules...)
			if cachedDenyAll(c.Request.Context(), dep, 0) {
				denyAll = true
			}
		}
		if settings.BlockUser && rec.OwnerID > 0 {
			activeRules = append(activeRules, cachedUserRules(c.Request.Context(), dep, rec.OwnerID)...)
			if cachedDenyAll(c.Request.Context(), dep, rec.OwnerID) {
				denyAll = true
			}
		}
		if summary, blocked := evaluateBlocks(activeRules, visitorIP, visitorUA, visitorRef, denyAll); blocked {
			dep.Logger().Debug("Short link %q blocked: %s", slug, summary)
			recordBlockHit(dep, &BlockHit{
				OwnerID:     rec.OwnerID,
				RuleID:      0,
				RuleSummary: summary,
				Slug:        slug,
				ShortLinkID: rec.ID,
				IP:          visitorIP,
				UserAgent:   visitorUA,
				Referer:     visitorRef,
				CreatedAt:   time.Now(),
			})
			blockedPage(c, dep)
			return true
		}
	}
	// Hotlink protection: per-link referer allow/deny list. The check rides the
	// cached redirect record; a hit lands in the blocked-access log with a
	// hotlink marker instead of a rule id.
	if rec.HotlinkMode != "" {
		ref := refererHost(c)
		blocked := false
		if ref == "" {
			blocked = !rec.HotlinkAllowEmpty
		} else {
			matched := hotlinkHostMatches(rec.HotlinkDomains, ref)
			blocked = (rec.HotlinkMode == "white" && !matched) || (rec.HotlinkMode == "black" && matched)
		}
		if blocked {
			dep.Logger().Debug("Short link %q blocked by hotlink protection (mode %s)", slug, rec.HotlinkMode)
			recordBlockHit(dep, &BlockHit{
				OwnerID:     rec.OwnerID,
				RuleID:      0,
				RuleSummary: "hotlink:" + rec.HotlinkMode,
				Slug:        slug,
				ShortLinkID: rec.ID,
				IP:          clientIP(c),
				UserAgent:   truncate(c.Request.UserAgent(), 512),
				Referer:     ref,
				CreatedAt:   time.Now(),
			})
			hotlinkPage(c, dep)
			return true
		}
	}

	loadCtx := context.WithValue(c.Request.Context(), inventory.LoadDirectLinkFile{}, true)
	loadCtx = context.WithValue(loadCtx, inventory.LoadFileEntity{}, true)
	loadCtx = context.WithValue(loadCtx, inventory.LoadFileUser{}, true)
	loadCtx = context.WithValue(loadCtx, inventory.LoadUserGroup{}, true)

	// Look the direct link up by id only. The name stored in the short link table
	// is a snapshot from creation time: renaming the file would make the lookup fail
	// and permanently invalidate a perfectly healthy short link. Looking it up by id
	// also avoids the download counter increment that GetByNameID performs.
	dl, err := dep.DirectLinkClient().GetByID(loadCtx, rec.DirectLinkID)
	if err != nil {
		// Only a genuinely missing direct link may disable the short link. A
		// timeout or a transient database error would otherwise permanently
		// switch off a perfectly valid link.
		if ent.IsNotFound(err) {
			if !rec.Invalidated {
				dep.Logger().Debug("Short link %q target %d disappeared, marking it invalid", slug, rec.DirectLinkID)
				markInvalid(dep, rec.ID)
			}
			notFound(c, dep)
		} else {
			serverError(c, dep)
		}
		return true
	}
	if dl.Edges.File == nil {
		// The direct link survived but its file is gone (moved to the trash or
		// deleted on the storage side). Answering 500 forever would hide the
		// failure: mark the link invalid so the management page offers a repair.
		if !rec.Invalidated {
			dep.Logger().Debug("Short link %q target %d lost its file, marking it invalid", slug, rec.DirectLinkID)
			markInvalid(dep, rec.ID)
		}
		notFound(c, dep)
		return true
	}
	if dl.Edges.File.Edges.Owner == nil {
		// The eager loading above should always fill this in; treat a missing
		// owner as a server-side inconsistency rather than disabling the link.
		serverError(c, dep)
		return true
	}
	// File audit guard: a violating file cannot be served through its short
	// link unless the audit record explicitly allows shortlink access. The
	// notice page renders the operator's custom HTML when configured.
	if err := inventory.FileAuditEnsureAllowed(c.Request.Context(), dl.Edges.File.ID, inventory.FileAuditActionShortLink); err != nil {
		dep.Logger().Debug("Short link %q blocked by file audit: %s", slug, err)
		ViolatedPage(c, dep, dl.Edges.File.ID)
		return true
	}
	// An earlier visit marked the link invalid because the target was missing.
	// The file came back (for example restored from the trash), so the link can
	// serve again instead of staying dead forever.
	if rec.Invalidated {
		restoreInvalid(dep, rec.ID)
	}

	// The visit is only recorded once the redirect target is known: a link whose
	// file has gone away answers 404 and must not inflate the counters (and keep
	// the "most visited" list pointing at a dead link).
	record := func() {
		// A HEAD request (a monitor probe, a CDN health check) resolves the same
		// target but is not a visit: counting it inflated the statistics without
		// any file ever being downloaded.
		if c.Request.Method != "GET" {
			return
		}
		// The full IP is stored on purpose: the admin views must show it
		// unmasked, and the user-facing endpoints mask it on output when the
		// privacy switch asks for it. Masking on the way in would lose the
		// information forever.
		recordHit(dep, hit{
			ID:   rec.ID,
			Slug: slug,
			At:   time.Now(),
			IP:   clientIP(c),
			UA:   truncate(c.Request.UserAgent(), 512),
			Ref:  truncate(refererHost(c), 512),
		})
	}

	// Folder direct links have to go through the /f/ route, which renders the
	// browsable listing. A trailing sub path under the short link resolves to
	// that child directly, mirroring the /f/{id}/{name}/{sub/path} route.
	if linkType, typeErr := dep.DirectLinkClient().GetType(c.Request.Context(), dl.ID); typeErr == nil &&
		linkType == inventory.DirectLinkTypeFolder {
		hasher := dep.HashIDEncoder()
		name := dl.Name
		if dl.Edges.File != nil && dl.Edges.File.Name != "" {
			name = dl.Edges.File.Name
		}
		listingTarget := routes.MasterFolderDirectLink(dep.SettingProvider().SiteURL(c),
			hashid.EncodeSourceLinkID(hasher, dl.ID), name).String()
		if sub != "" {
			// The optional per-link password gate applies here too: without
			// it the short link would leak children of a protected folder.
			// The "listing only" scope deliberately skips the child gate.
			if hash, hashErr := dep.DirectLinkClient().GetPasswordHash(c.Request.Context(), dl.ID); hashErr == nil {
				scope, scopeErr := dep.DirectLinkClient().GetPasswordScope(c.Request.Context(), dl.ID)
				if scopeErr != nil || scope != inventory.PasswordScopeListingOnly {
					if !folderguard.Ensure(c, dep, dl.ID, hash) {
						return true
					}
				}
			}
			m := manager.NewFileManager(dep, dl.Edges.File.Edges.Owner)
			defer m.Recycle()
			child, childErr := m.GetFolderDirectLinkChild(loadCtx, dl, sub)
			if childErr != nil || child == nil {
				notFound(c, dep)
				return true
			}
			childUri := child.Uri(false)
			if childUri == nil {
				notFound(c, dep)
				return true
			}
			if child.Type() != types.FileTypeFolder {
				// Files bounce straight to their own direct link; the short
				// link stats still count this visit.
				reuseCtx := context.WithValue(loadCtx, manager.DirectLinkReuseCtx{}, true)
				links, linkErr := m.GetDirectLink(reuseCtx, childUri)
				if linkErr != nil || len(links) == 0 {
					notFound(c, dep)
					return true
				}
				record()
				redirectTo(c, links[0].Url)
				return true
			}
			// A child folder lands on the listing of the linked folder, which
			// also serves its children - same behavior as the /f/ route.
			record()
			redirectTo(c, listingTarget)
			return true
		}
		record()
		redirectTo(c, listingTarget)
		return true
	}

	// File direct links are resolved to the provider URL directly: bouncing
	// through /f/ would query the direct link a second time and increment its
	// download counter twice per short link visit.
	m := manager.NewFileManager(dep, dl.Edges.File.Edges.Owner)
	defer m.Recycle()

	expire := time.Now().Add(dep.SettingProvider().EntityUrlValidDuration(c))
	res, _, err := m.GetUrlForRedirectedDirectLink(c, dl,
		fs.WithUrlExpire(&expire),
		fs.WithIsDownload(rec.ForceDownload),
	)
	if err != nil {
		notFound(c, dep)
		return true
	}

	// A short link can be disabled at any moment, so the redirect itself must not
	// be cached by the browser or a CDN.
	record()
	redirectTo(c, res)
	return true
}

// TryDomainFallback serves the operator's 302 target for requests that arrive
// on a managed short link domain without being a short link. It runs after
// TryServe returned false, so short-link-shaped paths (including dead links,
// which keep their hint page) never reach it, and the infrastructure prefixes
// (/api, /dav, /f/, /s/) are excluded by the caller.
func TryDomainFallback(c *gin.Context, dep dependency.Dep) bool {
	if !Ready() {
		return false
	}
	// The backend-owned routes stay reachable even when the operator points a
	// main site domain at the fallback: redirecting /api would take the whole
	// instance down with no way back except raw SQL.
	path := c.Request.URL.Path
	for _, p := range []string{"/api", "/dav", "/f/", "/s/"} {
		if path == p || strings.HasPrefix(path, p) {
			return false
		}
	}
	if path == "/manifest.json" || path == "/sw.js" || path == "/version.json" {
		return false
	}
	fallback, ok := FallbackForHost(c.Request.Context(), dep, c.Request.Host)
	if !ok {
		return false
	}
	redirectTo(c, fallback)
	return true
}

// defaultHost resolves the host of the legacy default base: the custom domain
// setting when configured, otherwise the site URL. Cached settings make this
// cheap on the redirect path.
func defaultHost(c *gin.Context, dep dependency.Dep, settings Settings) string {
	base := settings.Domain
	if base == "" {
		base = dep.SettingProvider().SiteURL(c).String()
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Host)
}

// redirectTo answers with a 302. HEAD requests get the same headers without a
// body, which the default gin redirect renderer would otherwise send.
func redirectTo(c *gin.Context, target string) {
	c.Header("Cache-Control", "no-store")
	c.Header("Location", target)
	if c.Request.Method == "HEAD" {
		c.Status(302)
	} else {
		c.Redirect(302, target)
	}
	c.Abort()
}

func lookupRecord(ctx context.Context, dep dependency.Dep, domainID int, slug string) (*redirectRecord, error) {
	if rec, ok := cachedRecord(domainID, slug); ok {
		return rec, nil
	}

	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	// The lookup is case-insensitive like the duplicate check: Postgres compares
	// strings by bytes, so a link created as "ABC" would otherwise be unreachable
	// as "abc" while SlugTaken already refused the second spelling. The scope is
	// the domain the request arrived on; the default domain is scope 0.
	// ORDER BY keeps the winner deterministic even for legacy rows that predate
	// the case-insensitive rebind guard (two LOWER-equal slugs in one scope).
	query := rebind(drv.Dialect(), `SELECT id, direct_link_id, enabled, invalidated, force_download, file_name, owner_id, hits, expires_at, max_visits, hotlink_mode, hotlink_domains, hotlink_allow_empty
FROM short_links WHERE LOWER(slug) = LOWER(?) AND domain_id = ? ORDER BY id DESC LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{slug, domainID}, &rows); err != nil {
		return nil, fmt.Errorf("failed to query short link: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			// A failed read must not be cached as "no such link": that would 404
			// a healthy link for a whole TTL after a transient database hiccup.
			return nil, fmt.Errorf("failed to read short link: %w", err)
		}
		storeRecord(domainID, slug, nil)
		return nil, nil
	}
	var rec redirectRecord
	var enabled, invalidated, forceDownload int
	var expiresAt sql.NullTime
	var hotlinkDomains string
	var hotlinkAllowEmpty int
	if err := rows.Scan(&rec.ID, &rec.DirectLinkID, &enabled, &invalidated, &forceDownload, &rec.FileName,
		&rec.OwnerID, &rec.Hits, &expiresAt, &rec.MaxVisits, &rec.HotlinkMode, &hotlinkDomains, &hotlinkAllowEmpty); err != nil {
		return nil, fmt.Errorf("failed to scan short link: %w", err)
	}
	rec.Enabled = enabled == 1
	rec.Invalidated = invalidated == 1
	rec.ForceDownload = forceDownload == 1
	rec.HotlinkAllowEmpty = hotlinkAllowEmpty == 1
	if rec.HotlinkMode != "" && hotlinkDomains != "" {
		rec.HotlinkDomains = strings.Split(hotlinkDomains, "\n")
	}
	rec.Enabled = enabled == 1
	rec.Invalidated = invalidated == 1
	rec.ForceDownload = forceDownload == 1
	if expiresAt.Valid {
		t := expiresAt.Time
		rec.ExpiresAt = &t
	}
	storeRecord(domainID, slug, &rec)
	return &rec, nil
}

// anyDomainScope is the reserved cache scope of the cross-domain fallback:
// results that ignore the domain binding cache under -1, and every write
// invalidates them together with the per-domain scopes.
const anyDomainScope = -1

// lookupRecordAnyDomain finds a slug regardless of its bound domain, used as
// the last-resort fallback when the request host cannot be resolved (reverse
// proxies rewriting the Host header). Results cache under the reserved scope
// -1 so a 404 crawler does not hit the database on every request.
func lookupRecordAnyDomain(ctx context.Context, dep dependency.Dep, slug string) (*redirectRecord, error) {
	if rec, ok := cachedRecord(anyDomainScope, slug); ok {
		return rec, nil
	}

	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	query := rebind(drv.Dialect(), `SELECT id, direct_link_id, enabled, invalidated, force_download, file_name, owner_id, hits, expires_at, max_visits, hotlink_mode, hotlink_domains, hotlink_allow_empty
FROM short_links WHERE LOWER(slug) = LOWER(?) ORDER BY domain_id ASC LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{slug}, &rows); err != nil {
		return nil, fmt.Errorf("failed to query short link: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("failed to read short link: %w", err)
		}
		storeRecord(anyDomainScope, slug, nil)
		return nil, nil
	}
	var rec redirectRecord
	var enabled, invalidated, forceDownload int
	var expiresAt sql.NullTime
	var hotlinkDomains string
	var hotlinkAllowEmpty int
	if err := rows.Scan(&rec.ID, &rec.DirectLinkID, &enabled, &invalidated, &forceDownload, &rec.FileName,
		&rec.OwnerID, &rec.Hits, &expiresAt, &rec.MaxVisits, &rec.HotlinkMode, &hotlinkDomains, &hotlinkAllowEmpty); err != nil {
		return nil, fmt.Errorf("failed to scan short link: %w", err)
	}
	rec.Enabled = enabled == 1
	rec.Invalidated = invalidated == 1
	rec.ForceDownload = forceDownload == 1
	rec.HotlinkAllowEmpty = hotlinkAllowEmpty == 1
	if rec.HotlinkMode != "" && hotlinkDomains != "" {
		rec.HotlinkDomains = strings.Split(hotlinkDomains, "\n")
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		rec.ExpiresAt = &t
	}
	storeRecord(anyDomainScope, slug, &rec)
	return &rec, nil
}

func markInvalid(dep dependency.Dep, id int) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}
	var res sql.Result
	// Only the first visit changes the row. A dead link can be hit by scanners
	// hundreds of times, and rewriting it (and dropping the whole slug cache)
	// on every hit would degrade the healthy links.
	query := rebind(drv.Dialect(), `UPDATE short_links SET invalidated = 1, enabled = 0, updated_at = ? WHERE id = ? AND invalidated = 0`)
	if err := drv.Exec(context.Background(), query, []any{time.Now(), id}, &res); err != nil {
		dep.Logger().Debug("Failed to mark short link %d as invalid: %s", id, err)
		return
	}
	if n, err := res.RowsAffected(); err == nil && n > 0 {
		InvalidateSlugCache()
	}
}

// restoreInvalid clears the "target removed" flag after the target file came
// back. The WHERE clause limits this to links an earlier visit flagged: a link
// switched off on purpose must stay off.
func restoreInvalid(dep dependency.Dep, id int) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}
	var res sql.Result
	query := rebind(drv.Dialect(), `UPDATE short_links SET invalidated = 0, enabled = 1, updated_at = ? WHERE id = ? AND invalidated = 1`)
	if err := drv.Exec(context.Background(), query, []any{time.Now(), id}, &res); err != nil {
		dep.Logger().Debug("Failed to restore short link %d: %s", id, err)
		return
	}
	if n, err := res.RowsAffected(); err == nil && n > 0 {
		InvalidateSlugCache()
	}
}

// notFound answers with a small self-contained page. A bare "short link not
// found" line gave the visitor of a disabled link no way back to the site.
func notFound(c *gin.Context, dep dependency.Dep) {
	writeHintPage(c, 404, dep,
		"链接不可用 / Link unavailable",
		"这个短链接不存在或已被停用。 / This short link does not exist or has been disabled.")
}

func serverError(c *gin.Context, dep dependency.Dep) {
	writeHintPage(c, 500, dep,
		"短链接暂时不可用 / Short link unavailable",
		"服务器暂时无法解析这个链接，请稍后重试。 / The server cannot resolve this link right now, please retry later.")
}

// expiredPage and limitReachedPage distinguish a time/usage-bound link from a
// deleted one: the visitor learns the link worked before instead of assuming
// it was mistyped, and the owner is not blamed for a broken address.
func expiredPage(c *gin.Context, dep dependency.Dep) {
	writeHintPage(c, 410, dep,
		"链接已过期 / Link expired",
		"这个短链接的有效期已过。 / This short link has expired.")
}

func limitReachedPage(c *gin.Context, dep dependency.Dep) {
	writeHintPage(c, 410, dep,
		"访问次数已达上限 / Visit limit reached",
		"这个短链接的访问次数已达上限。 / This short link has reached its visit limit.")
}

// blockedPage tells a blocked visitor that the rules of this link refused the
// request, without revealing whether a rule matched IP, UA or referer.
func blockedPage(c *gin.Context, dep dependency.Dep) {
	writeHintPage(c, 403, dep,
		"访问被拒绝 / Access denied",
		"您的访问被该短链接的访问规则拦截。 / Your access was blocked by the rules of this short link.")
}

// hotlinkPage tells the visitor that the referring page is not on the allowed
// list of this link.
func hotlinkPage(c *gin.Context, dep dependency.Dep) {
	writeHintPage(c, 403, dep,
		"来源受限 / Hot link protected",
		"该短链接仅允许在指定来源的页面中访问。 / This short link can only be accessed from the allowed referring pages.")
}

// ViolatedPage tells the visitor that the target file has been flagged as
// violating by the file audit system. The operator's custom HTML replaces the
// default hint when configured; "{{ .Reason }}" placeholders are filled with
// the reason stored on the audit record. It is shared with the direct link
// endpoints (/f/...) so both surfaces render the same blocked page.
func ViolatedPage(c *gin.Context, dep dependency.Dep, fileID int) {
	notice := ""
	reason := ""
	if dep != nil && dep.SettingProvider() != nil {
		if cfg := dep.SettingProvider().FileAudit(c.Request.Context()); cfg != nil {
			notice = strings.TrimSpace(cfg.ViolationNoticeHTML)
		}
		if rec, err := dep.VASClient().GetLatestAuditRecord(c.Request.Context(), fileID); err == nil && rec != nil {
			reason = rec.Reason
		}
	}
	if notice != "" {
		// The reason is admin-authored free text; escape it so a reason
		// containing markup cannot break out of the operator's template.
		safeReason := html.EscapeString(reason)
		notice = strings.ReplaceAll(notice, "{{ .Reason }}", safeReason)
		notice = strings.ReplaceAll(notice, "{{.Reason}}", safeReason)
		c.Header("Cache-Control", "no-store")
		c.Data(403, "text/html; charset=utf-8", []byte(notice))
		c.Abort()
		return
	}
	message := "该文件因违规已被禁止访问。 / This file has been flagged as violating and is no longer accessible."
	if reason != "" {
		message = fmt.Sprintf("该文件因违规已被禁止访问：%s / This file has been flagged as violating: %s", reason, reason)
	}
	writeHintPage(c, 403, dep,
		"文件已被标记违规 / File flagged as violating",
		message)
}

func writeHintPage(c *gin.Context, status int, dep dependency.Dep, title, message string) {
	c.Header("Cache-Control", "no-store")
	c.Data(status, "text/html; charset=utf-8", []byte(hintPage(siteName(c, dep), title, message)))
	c.Abort()
}

// hintPage is deliberately inline: it has to render even when the embedded
// frontend assets are missing or were built for another version.
func hintPage(site, title, message string) string {
	title = html.EscapeString(title)
	site = html.EscapeString(site)
	message = html.EscapeString(message)
	return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width, initial-scale=1">` +
		`<meta name="robots" content="noindex">` +
		`<title>` + title + ` - ` + site + `</title>` +
		`<style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;` +
		`font-family:system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;background:#f5f6f8;color:#1f2328}` +
		`main{max-width:420px;margin:24px;padding:32px 28px;background:#fff;border:1px solid #d0d7de;` +
		`border-radius:12px;text-align:center}h1{font-size:20px;margin:0 0 12px}p{font-size:14px;` +
		`line-height:1.7;color:#57606a;margin:0 0 24px}a{display:inline-block;padding:10px 20px;` +
		`border-radius:8px;background:#1f6feb;color:#fff;text-decoration:none;font-size:14px}` +
		`a:hover{background:#1a5fd0}@media (prefers-color-scheme:dark){body{background:#16181d;` +
		`color:#e6edf3}main{background:#21262d;border-color:#30363d}p{color:#8b949e}}</style></head>` +
		`<body><main><h1>` + title + `</h1><p>` + message + `</p><a href="/">` + site +
		`</a></main></body></html>`
}

func siteName(c *gin.Context, dep dependency.Dep) string {
	if dep == nil {
		return "Cloudreve"
	}
	provider := dep.SettingProvider()
	if provider == nil {
		return "Cloudreve"
	}
	basic := provider.SiteBasic(c)
	if basic == nil {
		return "Cloudreve"
	}
	if name := strings.TrimSpace(basic.Name); name != "" {
		return name
	}
	return "Cloudreve"
}

func recordHit(dep dependency.Dep, h hit) {
	select {
	case hitCh <- h:
	default:
		// A full queue means the database is slower than traffic. Dropping a
		// counter update is better than blocking the redirect.
	}
}

// startHitWriter folds buffered visits into the counters every 10 seconds.
func startHitWriter(dep dependency.Dep) {
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			batch := drainHits(4096)
			if len(batch) > 0 {
				flushHits(dep, batch)
				if LoadSettings(context.Background(), dep).CollectVisits {
					insertVisits(dep, batch)
				}
			}
			pruneRateState()
		}
	}()
}

func drainHits(limit int) []hit {
	out := make([]hit, 0, 64)
	for len(out) < limit {
		select {
		case h := <-hitCh:
			out = append(out, h)
		default:
			return out
		}
	}
	return out
}

type hitAgg struct {
	ID    int
	Slug  string
	Count int64
	At    time.Time
	IP    string
	UA    string
	Ref   string
}

func flushHits(dep dependency.Dep, batch []hit) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}

	aggs := map[int]*hitAgg{}
	order := make([]int, 0, len(batch))
	for _, h := range batch {
		if agg, ok := aggs[h.ID]; ok {
			agg.Count++
			if h.At.After(agg.At) {
				agg.At, agg.IP, agg.UA, agg.Ref = h.At, h.IP, h.UA, h.Ref
			}
			continue
		}
		aggs[h.ID] = &hitAgg{ID: h.ID, Slug: h.Slug, Count: 1, At: h.At, IP: h.IP, UA: h.UA, Ref: h.Ref}
		order = append(order, h.ID)
	}

	update := rebind(drv.Dialect(), `UPDATE short_links SET hits = hits + ?, last_access_at = ?, last_ip = ?, last_user_agent = ?, last_referer = ? WHERE id = ?`)
	for _, id := range order {
		agg := aggs[id]
		var res sql.Result
		if err := drv.Exec(context.Background(), update,
			[]any{agg.Count, agg.At, agg.IP, agg.UA, agg.Ref, agg.ID}, &res); err != nil {
			dep.Logger().Debug("Failed to flush short link hits for %d: %s", agg.ID, err)
		}
	}
}

func allowIP(ip string, limit int) bool {
	return allowRate("ip:"+ip, limit)
}

// AllowUserRequest rate limits short link creation per user.
func AllowUserRequest(userID int, limit int) bool {
	if limit <= 0 || userID <= 0 {
		return true
	}
	return allowRate(fmt.Sprintf("user:%d", userID), limit)
}

func allowRate(key string, limit int) bool {
	if key == "" || limit <= 0 {
		return true
	}
	now := time.Now()
	rateMu.Lock()
	defer rateMu.Unlock()

	counter, ok := rateState[key]
	if !ok || now.After(counter.reset) {
		rateState[key] = &rateCounter{count: 1, reset: now.Add(time.Minute)}
		return true
	}
	if counter.count >= limit {
		return false
	}
	counter.count++
	return true
}

func pruneRateState() {
	now := time.Now()
	rateMu.Lock()
	defer rateMu.Unlock()
	for ip, counter := range rateState {
		if now.After(counter.reset) {
			delete(rateState, ip)
		}
	}
}

func clientIP(c *gin.Context) string {
	ip := strings.TrimSpace(c.ClientIP())
	if ip != "" && !isPrivateIP(ip) {
		return ip
	}
	// Behind a reverse proxy without System.ProxyHeader, gin falls back to the
	// proxy address for every visitor: the per-IP rate limit would then be shared
	// by the whole site and every recorded IP would be the proxy. Only when the
	// direct peer is a private/loopback address, trust the standard forwarding
	// headers so a plain deployment still sees the real client.
	if forwarded := strings.TrimSpace(c.GetHeader("X-Forwarded-For")); forwarded != "" {
		first := strings.TrimSpace(strings.Split(forwarded, ",")[0])
		if parsed := net.ParseIP(first); parsed != nil {
			return first
		}
	}
	if real := strings.TrimSpace(c.GetHeader("X-Real-IP")); real != "" {
		if parsed := net.ParseIP(real); parsed != nil {
			return real
		}
	}
	return ip
}

func isPrivateIP(ip string) bool {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	return parsed.IsLoopback() || parsed.IsPrivate() || parsed.IsUnspecified()
}

// maskIP keeps the network part and hides the host part.
func maskIP(ip string) string {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return ip
	}
	if v4 := parsed.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.*", v4[0], v4[1], v4[2])
	}
	// Keep the first 48 bits of an IPv6 address, which is the usual anonymising
	// prefix, and always print it in the same shape.
	v6 := parsed.To16()
	return fmt.Sprintf("%x:%x:%x::*",
		uint16(v6[0])<<8|uint16(v6[1]),
		uint16(v6[2])<<8|uint16(v6[3]),
		uint16(v6[4])<<8|uint16(v6[5]))
}

// MaskIPString is the exported form of maskIP: the user-facing visit trail
// masks on output while the stored value stays complete.
func MaskIPString(ip string) string {
	return maskIP(ip)
}

// hotlinkHostMatches checks the referer host against the configured list:
// exact entries match themselves, entries starting with a dot match any
// subdomain of that domain (".example.com" matches "a.example.com" but not the
// bare "example.com", which needs its own line).
func hotlinkHostMatches(domains []string, host string) bool {
	host = strings.ToLower(host)
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if strings.HasPrefix(d, ".") {
			if strings.HasSuffix(host, d) {
				return true
			}
			continue
		}
		if host == d {
			return true
		}
	}
	return false
}

func refererHost(c *gin.Context) string {
	ref := c.Request.Referer()
	if ref == "" {
		return ""
	}
	parsed, err := url.Parse(ref)
	if err != nil {
		return truncate(ref, 512)
	}
	return parsed.Host
}

func truncate(s string, limit int) string {
	return truncateRunes(s, limit)
}
