package shortlink

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	_ "modernc.org/sqlite"
)

// shortLinkTestDep only overrides what the module touches: the database, the
// hashid encoder (for URLs) and the logger. The settings client is nil, which
// exercises the built-in defaults.
type shortLinkTestDep struct {
	dependency.Dep
	client *ent.Client
	hasher hashid.Encoder
}

func (d shortLinkTestDep) DBClient() *ent.Client { return d.client }
func (d shortLinkTestDep) Logger() logging.Logger {
	return logging.NewConsoleLogger(logging.LevelError)
}
func (d shortLinkTestDep) HashIDEncoder() hashid.Encoder          { return d.hasher }
func (d shortLinkTestDep) SettingClient() inventory.SettingClient { return nil }

func newShortLinkTestDep(t *testing.T) shortLinkTestDep {
	t.Helper()

	dsn := filepath.Join(t.TempDir(), "shortlink.db")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)

	// Only the tables the list query joins need to exist; the module creates its
	// own three tables through EnsureSchema.
	for _, stmt := range []string{
		`CREATE TABLE "direct_links" ("id" integer PRIMARY KEY, "name" varchar(255), "file_id" bigint)`,
		`CREATE TABLE "users" ("id" integer PRIMARY KEY, "nick" varchar(255), "email" varchar(255))`,
		`CREATE TABLE "files" ("id" integer PRIMARY KEY, "size" bigint)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("create join table: %v", err)
		}
	}

	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	t.Cleanup(func() {
		_ = client.Close()
	})

	encoder, err := hashid.New("shortlink-test")
	if err != nil {
		t.Fatalf("create hashid encoder: %v", err)
	}
	return shortLinkTestDep{client: client, hasher: encoder}
}

func TestSlugSyntaxAndKeywords(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateKeywords()
	defer InvalidateKeywords()
	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	slug, err := GenerateSlug(8)
	if err != nil {
		t.Fatalf("generate slug: %v", err)
	}
	if len(slug) != 8 {
		t.Fatalf("unexpected slug length: %q", slug)
	}
	for _, r := range slug {
		if !strings.ContainsRune(slugAlphabet, r) {
			t.Fatalf("slug %q contains a character outside the alphabet", slug)
		}
	}

	settings := Settings{Length: 8}
	symbolSettings := Settings{Length: 8, Symbols: []string{"-", "_", "."}}
	if err := ValidateSlug(ctx, dep, "ceshi.akk", symbolSettings); err != nil {
		t.Fatalf("slug with an allowed symbol rejected: %v", err)
	}
	for _, invalid := range []string{"-ceshi", "ceshi.", "a..b", "ceshi/akk"} {
		if err := ValidateSlug(ctx, dep, invalid, symbolSettings); err == nil {
			t.Fatalf("slug %q should be rejected", invalid)
		}
	}
	if err := ValidateRemark(strings.Repeat("中", maxRemarkLen)); err != nil {
		t.Fatalf("remark at the limit rejected: %v", err)
	}
	if err := ValidateRemark(strings.Repeat("中", maxRemarkLen+1)); err == nil {
		t.Fatal("an over-long remark must be rejected")
	}
	cases := []string{"ab", "ab-cd", "中文abcd", strings.Repeat("a", maxSlugLen+1), "admin", "api"}
	for _, invalid := range cases {
		if err := ValidateSlug(ctx, dep, invalid, settings); err == nil {
			t.Fatalf("slug %q should be rejected", invalid)
		}
	}
	if err := ValidateSlug(ctx, dep, "promo2026", settings); err != nil {
		t.Fatalf("valid slug rejected: %v", err)
	}

	if err := UpsertKeyword(ctx, dep, "spam", "black", ""); err != nil {
		t.Fatalf("save black keyword: %v", err)
	}
	if err := ValidateSlug(ctx, dep, "spamlink", settings); err == nil {
		t.Fatal("slug containing a blacklisted word should be rejected")
	}
	if _, err := DeleteKeywords(ctx, dep, []string{"spam"}); err != nil {
		t.Fatalf("delete keyword: %v", err)
	}

	if err := UpsertKeyword(ctx, dep, "promo", "white", ""); err != nil {
		t.Fatalf("save white keyword: %v", err)
	}
	if err := ValidateSlug(ctx, dep, "random123", settings); err == nil {
		t.Fatal("slug must match the whitelist when it is not empty")
	}
	if err := ValidateSlug(ctx, dep, "promo123", settings); err != nil {
		t.Fatalf("slug matching the whitelist rejected: %v", err)
	}

	// Generated slugs must honour the whitelist as well, otherwise enabling it
	// would only restrict custom keywords.
	generated, err := UniqueSlug(ctx, dep, Settings{Length: 8}, 0, 0)
	if err != nil {
		t.Fatalf("generate whitelisted slug: %v", err)
	}
	if !strings.Contains(generated, "promo") {
		t.Fatalf("generated slug %q does not contain a whitelisted word", generated)
	}
}

func TestShortLinkLifecycleSQLite(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateKeywords()
	defer InvalidateSettings()
	defer InvalidateKeywords()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	// Boot runs this on every start.
	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("schema must be idempotent: %v", err)
	}

	const siteBase = "https://pan.example.com"
	settings := Settings{Enabled: true, AllowCustom: true, Length: 8, CollectVisits: true, RetentionDays: 30}

	link, err := Create(ctx, dep, CreateInput{
		Slug:          "promo123",
		DirectLinkID:  7,
		FileID:        3,
		FileName:      "archive.zip",
		OwnerID:       1,
		CreatedBy:     1,
		Remark:        "季度归档",
		ForceDownload: true,
	}, settings, siteBase)
	if err != nil {
		t.Fatalf("create short link: %v", err)
	}
	if link.URL != siteBase+"/l/promo123" {
		t.Fatalf("unexpected short url: %q", link.URL)
	}
	if !strings.HasSuffix(link.DirectLinkURL, "/f/d/") && !strings.Contains(link.DirectLinkURL, "/f/d/") {
		t.Fatalf("force download link should point at /f/d/: %q", link.DirectLinkURL)
	}

	if _, err := Create(ctx, dep, CreateInput{Slug: "promo123", DirectLinkID: 8, FileID: 4}, settings, siteBase); err == nil {
		t.Fatal("duplicate slug must be rejected")
	}
	taken, err := SlugTaken(ctx, dep, "PROMO123", 0)
	if err != nil || !taken {
		t.Fatalf("slug lookup must be case-insensitive, taken=%v err=%v", taken, err)
	}

	// Hits are folded asynchronously in production; the flush is called directly.
	now := time.Now()
	flushHits(dep, []hit{
		{ID: link.ID, Slug: link.Slug, At: now, IP: "203.0.113.*", UA: "test", Ref: "example.com"},
		{ID: link.ID, Slug: link.Slug, At: now, IP: "203.0.113.*", UA: "test", Ref: "example.com"},
	})
	insertVisits(dep, []hit{{ID: link.ID, Slug: link.Slug, At: now, IP: "203.0.113.*", UA: "test", Ref: "example.com"}})

	list, err := List(ctx, dep, Filter{}, siteBase)
	if err != nil {
		t.Fatalf("list short links: %v", err)
	}
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("expected one short link, got total=%d items=%d", list.Total, len(list.Items))
	}
	if list.Items[0].Hits != 2 {
		t.Fatalf("expected 2 hits, got %d", list.Items[0].Hits)
	}
	if list.Items[0].Remark != "季度归档" {
		t.Fatalf("remark was not stored: %q", list.Items[0].Remark)
	}

	// A different note must not reuse the existing link, otherwise the note of
	// the first link would silently apply to the new one. The same rule applies
	// to the domain: picking another managed domain creates a separate link.
	if existing, err := FindExisting(ctx, dep, 7, 1, 0, true, "季度归档", siteBase); err != nil || existing == nil {
		t.Fatalf("existing link with the same note not found: %v", err)
	}
	if other, err := FindExisting(ctx, dep, 7, 1, 0, true, "另一个用途", siteBase); err != nil || other != nil {
		t.Fatalf("a different note must not reuse the link: other=%+v err=%v", other, err)
	}

	// The keyword filter also searches the remark, so an operator can find a
	// link by what it is used for.
	byRemark, err := List(ctx, dep, Filter{Keyword: "季度"}, siteBase)
	if err != nil || byRemark.Total != 1 {
		t.Fatalf("keyword search must match the remark: total=%d err=%v", byRemark.Total, err)
	}

	// "My short links" must filter by the creator, not by the owner of the
	// target file: those are different users whenever a file is shared.
	mine, err := List(ctx, dep, Filter{CreatedBy: 1}, siteBase)
	if err != nil || mine.Total != 1 {
		t.Fatalf("created_by filter should match the link: total=%d err=%v", mine.Total, err)
	}
	another, err := List(ctx, dep, Filter{CreatedBy: 2}, siteBase)
	if err != nil || another.Total != 0 {
		t.Fatalf("created_by filter must not match another user: total=%d err=%v", another.Total, err)
	}
	own, err := FindByDirectLink(ctx, dep, 7, 1, siteBase)
	if err != nil || len(own) != 1 {
		t.Fatalf("expected one link created by user 1: items=%d err=%v", len(own), err)
	}
	foreign, err := FindByDirectLink(ctx, dep, 7, 2, siteBase)
	if err != nil || len(foreign) != 0 {
		t.Fatalf("a link created by another user must stay hidden: items=%d err=%v", len(foreign), err)
	}

	stats, err := Stats(ctx, dep, siteBase)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Total != 1 || stats.TotalHits != 2 || stats.TodayHits != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if len(stats.Trend) != 7 {
		t.Fatalf("trend should cover 7 days, got %d", len(stats.Trend))
	}

	visits, err := ListVisits(ctx, dep, VisitFilter{LinkID: link.ID})
	if err != nil {
		t.Fatalf("list visits: %v", err)
	}
	if visits.Total != 1 || len(visits.Items) != 1 {
		t.Fatalf("expected one visit, got %+v", visits)
	}

	if err := UpdateSlug(ctx, dep, link.ID, "promo456", settings, 0); err != nil {
		t.Fatalf("update slug: %v", err)
	}
	updated, err := Get(ctx, dep, link.ID, siteBase)
	if err != nil || updated == nil {
		t.Fatalf("reload short link: %v", err)
	}
	if updated.Slug != "promo456" {
		t.Fatalf("slug was not updated: %q", updated.Slug)
	}

	if _, err := SetEnabled(ctx, dep, []int{link.ID}, false); err != nil {
		t.Fatalf("disable short link: %v", err)
	}
	disabled, _ := Get(ctx, dep, link.ID, siteBase)
	if disabled == nil || disabled.Enabled {
		t.Fatal("short link should be disabled")
	}

	if _, err := Delete(ctx, dep, []int{link.ID}); err != nil {
		t.Fatalf("delete short link: %v", err)
	}
	after, err := List(ctx, dep, Filter{}, siteBase)
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if after.Total != 0 {
		t.Fatalf("short link was not deleted, total=%d", after.Total)
	}
	remaining, _ := ListVisits(ctx, dep, VisitFilter{LinkID: link.ID})
	if remaining == nil || remaining.Total != 0 {
		t.Fatal("visits should be removed together with the short link")
	}

	// A long multi-byte keyword has to be cut by character: splitting a rune in
	// half would make the database reject the row.
	if err := UpsertKeyword(ctx, dep, strings.Repeat("黑名单", 30), "black", strings.Repeat("备注", 200)); err != nil {
		t.Fatalf("long multi-byte keyword must be accepted: %v", err)
	}
	keywords, err := ListKeywords(ctx, dep)
	if err != nil {
		t.Fatalf("list keywords: %v", err)
	}
	truncated := false
	for _, kw := range keywords {
		if kw.Type == "black" && utf8.RuneCountInString(kw.Keyword) == 64 {
			truncated = true
		}
	}
	if !truncated {
		t.Fatal("long keyword should be truncated to 64 characters")
	}
}

func TestDomainsLifecycleSQLite(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateKeywords()
	InvalidateDomains()
	defer InvalidateSettings()
	defer InvalidateKeywords()
	defer InvalidateDomains()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	const siteBase = "https://pan.example.com"
	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}

	// The scheme is optional and the origin is normalized to lower case.
	main, err := SaveDomain(ctx, dep, DomainInput{URL: "WWW.123.COM", Enabled: true, Weight: 10, Note: "主站"})
	if err != nil {
		t.Fatalf("save domain: %v", err)
	}
	if main.URL != "https://www.123.com" {
		t.Fatalf("domain url not normalized: %q", main.URL)
	}

	// Only a bare origin is a managed domain: a path would change where the
	// slug starts, and the global prefix must stay in charge.
	if _, err := SaveDomain(ctx, dep, DomainInput{URL: "https://www.bad.com/v/", Enabled: true}); err == nil {
		t.Fatal("a domain url with a path must be rejected")
	}

	// Duplicate origins are rejected regardless of spelling.
	if _, err := SaveDomain(ctx, dep, DomainInput{URL: "https://WWW.123.com", Enabled: true}); err == nil {
		t.Fatal("duplicate domain must be rejected")
	}

	// Saving a domain without touching anything must succeed and echo the row:
	// MySQL reports zero *changed* rows for a no-op update, which must not be
	// mistaken for a missing domain.
	unchanged, err := SaveDomain(ctx, dep, DomainInput{ID: main.ID, URL: "https://www.123.com", Enabled: true, Weight: 10, Note: "主站"})
	if err != nil {
		t.Fatalf("saving an unchanged domain failed: %v", err)
	}
	if unchanged == nil || unchanged.ID != main.ID {
		t.Fatalf("unchanged save should return the existing domain, got %+v", unchanged)
	}

	// A fallback that points back at the managed domain itself produces an
	// infinite 302 loop on every non-short-link request.
	if _, err := SaveDomain(ctx, dep, DomainInput{
		URL: "https://www.loop.com", Enabled: true, FallbackURL: "https://www.loop.com/landing",
	}); err == nil {
		t.Fatal("a self-referencing fallback must be rejected")
	}

	jump, err := SaveDomain(ctx, dep, DomainInput{
		URL: "https://dwz.com", Enabled: true, Weight: 5, Note: "跳转站",
		FallbackURL: "https://fallback.example.com/home",
	})
	if err != nil {
		t.Fatalf("save second domain: %v", err)
	}

	// The fallback only fires for the domain that configured it, and a domain
	// without one must not redirect either.
	if _, ok := FallbackForHost(ctx, dep, "www.123.com"); ok {
		t.Fatal("a domain without a fallback must not redirect")
	}
	if fb, ok := FallbackForHost(ctx, dep, "dwz.com"); !ok || fb != "https://fallback.example.com/home" {
		t.Fatalf("unexpected fallback for dwz.com: ok=%v fb=%q", ok, fb)
	}
	if _, ok := FallbackForHost(ctx, dep, "other.example.com"); ok {
		t.Fatal("an unknown host must not redirect")
	}

	// A disabled domain never redirects and never shows up in user selectors.
	if _, err := SaveDomain(ctx, dep, DomainInput{ID: jump.ID, URL: "https://dwz.com", Enabled: false, Weight: 5, FallbackURL: "https://fallback.example.com/home"}); err != nil {
		t.Fatalf("disable domain: %v", err)
	}
	if _, ok := FallbackForHost(ctx, dep, "dwz.com"); ok {
		t.Fatal("a disabled domain must not redirect")
	}
	enabled, err := EnabledDomains(ctx, dep)
	if err != nil {
		t.Fatalf("list enabled domains: %v", err)
	}
	if len(enabled) != 1 || enabled[0].ID != main.ID {
		t.Fatalf("expected only the enabled domain, got %d entries", len(enabled))
	}

	// Weight orders the user-facing selectors: the higher number wins.
	all, err := ListDomains(ctx, dep)
	if err != nil {
		t.Fatalf("list domains: %v", err)
	}
	if len(all) != 2 || all[0].ID != main.ID || all[1].ID != jump.ID {
		t.Fatalf("domains are not weight-ordered: %d entries", len(all))
	}

	// A link bound to a domain builds its public URL from that domain.
	link, err := Create(ctx, dep, CreateInput{Slug: "domlink1", DirectLinkID: 7, FileID: 3, DomainID: main.ID}, settings, siteBase)
	if err != nil {
		t.Fatalf("create bound link: %v", err)
	}
	if link.URL != "https://www.123.com/l/domlink1" {
		t.Fatalf("unexpected bound short url: %q", link.URL)
	}

	// Rebinding rewrites the public URL; an unknown domain id is rejected so a
	// stale client cannot point links at a deleted domain.
	if _, err := SetDomain(ctx, dep, []int{link.ID}, jump.ID); err != nil {
		t.Fatalf("set domain: %v", err)
	}
	reloaded, err := Get(ctx, dep, link.ID, siteBase)
	if err != nil || reloaded == nil {
		t.Fatalf("reload link: %v", err)
	}
	if reloaded.DomainID != jump.ID || reloaded.URL != "https://dwz.com/l/domlink1" {
		t.Fatalf("domain not rebound: id=%d url=%q", reloaded.DomainID, reloaded.URL)
	}
	if _, err := SetDomain(ctx, dep, []int{link.ID}, 999); err == nil {
		t.Fatal("an unknown domain id must be rejected")
	}

	// Deleting a domain unbinds its links, which fall back to the default base.
	if _, err := DeleteDomains(ctx, dep, []int{jump.ID}); err != nil {
		t.Fatalf("delete domain: %v", err)
	}
	final, err := Get(ctx, dep, link.ID, siteBase)
	if err != nil || final == nil {
		t.Fatalf("reload unbound link: %v", err)
	}
	if final.DomainID != 0 || final.URL != siteBase+"/l/domlink1" {
		t.Fatalf("link did not fall back to the default domain: id=%d url=%q", final.DomainID, final.URL)
	}
}

func TestPerDomainSlugUniqueness(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateKeywords()
	InvalidateDomains()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateKeywords()
	defer InvalidateDomains()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	const siteBase = "https://pan.example.com"
	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}

	a, err := SaveDomain(ctx, dep, DomainInput{URL: "https://www.aaa.com", Enabled: true})
	if err != nil {
		t.Fatalf("save domain a: %v", err)
	}
	b, err := SaveDomain(ctx, dep, DomainInput{URL: "https://www.bbb.com", Enabled: true})
	if err != nil {
		t.Fatalf("save domain b: %v", err)
	}

	// The same custom slug may live on different domains: every managed domain
	// is an independent namespace.
	onA, err := Create(ctx, dep, CreateInput{Slug: "shared", DirectLinkID: 7, DomainID: a.ID}, settings, siteBase)
	if err != nil {
		t.Fatalf("create on domain a: %v", err)
	}
	if onA.URL != "https://www.aaa.com/l/shared" {
		t.Fatalf("unexpected url on a: %q", onA.URL)
	}
	onB, err := Create(ctx, dep, CreateInput{Slug: "shared", DirectLinkID: 8, DomainID: b.ID}, settings, siteBase)
	if err != nil {
		t.Fatalf("the same slug must be allowed on another domain: %v", err)
	}
	if onB.URL != "https://www.bbb.com/l/shared" {
		t.Fatalf("unexpected url on b: %q", onB.URL)
	}

	// Inside one domain the slug stays unique, case-insensitively.
	if _, err := Create(ctx, dep, CreateInput{Slug: "SHARED", DirectLinkID: 9, DomainID: a.ID}, settings, siteBase); err == nil {
		t.Fatal("a case variant must be rejected within the same domain")
	}

	// The redirect resolves by the host the request arrived on.
	recA, err := lookupRecord(ctx, dep, a.ID, "shared")
	if err != nil || recA == nil || recA.DirectLinkID != 7 {
		t.Fatalf("lookup on scope a: rec=%+v err=%v", recA, err)
	}
	recB, err := lookupRecord(ctx, dep, b.ID, "shared")
	if err != nil || recB == nil || recB.DirectLinkID != 8 {
		t.Fatalf("lookup on scope b: rec=%+v err=%v", recB, err)
	}
	recDefault, err := lookupRecord(ctx, dep, 0, "shared")
	if err != nil || recDefault != nil {
		t.Fatalf("the default scope must not see a domain-scoped slug: rec=%+v err=%v", recDefault, err)
	}

	// Deleting domain b unbinds its link; the default scope has no "shared" yet,
	// so the link keeps its slug.
	if _, err := DeleteDomains(ctx, dep, []int{b.ID}); err != nil {
		t.Fatalf("delete domain b: %v", err)
	}
	moved, err := Get(ctx, dep, onB.ID, siteBase)
	if err != nil || moved == nil {
		t.Fatalf("reload unbound link: %v", err)
	}
	if moved.DomainID != 0 {
		t.Fatalf("link was not unbound: %+v", moved)
	}
	if moved.Slug != "shared" {
		t.Fatalf("a non-colliding slug must keep its name: %q", moved.Slug)
	}

	// Now the default scope also has "shared": deleting domain a must rename
	// the colliding link instead of breaking the unique index.
	if _, err := DeleteDomains(ctx, dep, []int{a.ID}); err != nil {
		t.Fatalf("delete domain a: %v", err)
	}
	renamed, err := Get(ctx, dep, onA.ID, siteBase)
	if err != nil || renamed == nil {
		t.Fatalf("reload renamed link: %v", err)
	}
	if renamed.DomainID != 0 || renamed.Slug == "shared" || !strings.HasPrefix(renamed.Slug, "shared-") {
		t.Fatalf("colliding link was not renamed: id=%d slug=%q", renamed.DomainID, renamed.Slug)
	}
}

func TestDomainAllowedUsersFilter(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateKeywords()
	InvalidateDomains()
	defer InvalidateSettings()
	defer InvalidateKeywords()
	defer InvalidateDomains()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	// The id list is normalized: duplicates and malformed fragments are dropped.
	bespoke, err := SaveDomain(ctx, dep, DomainInput{URL: "https://vip.example.com", Enabled: true, AllowedUsers: []int64{7, 5, 7, 0, 9}})
	if err != nil {
		t.Fatalf("save restricted domain: %v", err)
	}
	if len(bespoke.AllowedUsers) != 3 {
		t.Fatalf("allowed users not normalized: %v", bespoke.AllowedUsers)
	}
	for _, id := range []int64{5, 7, 9} {
		found := false
		for _, got := range bespoke.AllowedUsers {
			if got == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("allowed users missing %d: %v", id, bespoke.AllowedUsers)
		}
	}

	open, err := SaveDomain(ctx, dep, DomainInput{URL: "https://open.example.com", Enabled: true})
	if err != nil {
		t.Fatalf("save open domain: %v", err)
	}

	// A listed user sees both domains; anybody else only the unrestricted one.
	forUser5, err := EnabledDomainsForUser(ctx, dep, 5)
	if err != nil || len(forUser5) != 2 {
		t.Fatalf("user 5 must see both domains: %d entries err=%v", len(forUser5), err)
	}
	forUser8, err := EnabledDomainsForUser(ctx, dep, 8)
	if err != nil || len(forUser8) != 1 || forUser8[0].ID != open.ID {
		t.Fatalf("user 8 must only see the open domain: entries=%d err=%v", len(forUser8), err)
	}
	forUser0, err := EnabledDomainsForUser(ctx, dep, 0)
	if err != nil || len(forUser0) != 1 || forUser0[0].ID != open.ID {
		t.Fatalf("anonymous must only see the open domain: entries=%d err=%v", len(forUser0), err)
	}

	// Clearing the list reopens the domain to everybody.
	if _, err := SaveDomain(ctx, dep, DomainInput{ID: bespoke.ID, URL: "https://vip.example.com", Enabled: true}); err != nil {
		t.Fatalf("reopen domain: %v", err)
	}
	forUser8, err = EnabledDomainsForUser(ctx, dep, 8)
	if err != nil || len(forUser8) != 2 {
		t.Fatalf("cleared list must reopen the domain: %d entries err=%v", len(forUser8), err)
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("你好世界", 2); got != "你好" {
		t.Fatalf("expected the first two characters, got %q", got)
	}
	if got := truncateRunes("abc", 10); got != "abc" {
		t.Fatalf("a short string must be returned untouched, got %q", got)
	}
	if got := truncateRunes("abc", 0); got != "abc" {
		t.Fatalf("a non-positive limit must keep the value, got %q", got)
	}
}

func TestNormalizeDomain(t *testing.T) {
	cases := map[string]string{
		"":                       "",
		"https://s.example.com/": "https://s.example.com",
		"http://s.example.com":   "http://s.example.com",
		"s.example.com":          "https://s.example.com",
		"//s.example.com":        "https://s.example.com",
		"  https://a.example/  ": "https://a.example",
	}
	for in, want := range cases {
		if got := normalizeDomain(in); got != want {
			t.Fatalf("normalizeDomain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSetEnabledSkipsInvalidated(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	const siteBase = "https://pan.example.com"
	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	link, err := Create(ctx, dep, CreateInput{
		Slug: "deadlink1", DirectLinkID: 31, FileID: 9, FileName: "gone.zip", OwnerID: 4, CreatedBy: 4,
	}, settings, siteBase)
	if err != nil {
		t.Fatalf("create short link: %v", err)
	}
	if _, err := SetEnabled(ctx, dep, []int{link.ID}, false); err != nil {
		t.Fatalf("disable short link: %v", err)
	}
	markInvalid(dep, link.ID)

	affected, err := SetEnabled(ctx, dep, []int{link.ID}, true)
	if err != nil {
		t.Fatalf("enable short link: %v", err)
	}
	if affected != 0 {
		t.Fatalf("an invalidated link must not be re-enabled, affected=%d", affected)
	}
	after, err := Get(ctx, dep, link.ID, siteBase)
	if err != nil || after == nil {
		t.Fatalf("reload short link: %v", err)
	}
	if after.Enabled {
		t.Fatal("an invalidated link must stay disabled")
	}
}

func TestStatsWindowsAndBreakdown(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	drv := dep.DBClient().Driver()
	var sqlRes sql.Result
	if err := drv.Exec(ctx, `INSERT INTO files (id, size) VALUES (5, 1000)`, []any{}, &sqlRes); err != nil {
		t.Fatalf("insert file: %v", err)
	}

	const siteBase = "https://pan.example.com"
	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	link, err := Create(ctx, dep, CreateInput{
		Slug: "statslink1", DirectLinkID: 41, FileID: 5, FileName: "movie.mp4", OwnerID: 6, CreatedBy: 6,
	}, settings, siteBase)
	if err != nil {
		t.Fatalf("create short link: %v", err)
	}

	now := time.Now()
	insertVisits(dep, []hit{
		{ID: link.ID, Slug: link.Slug, At: now.Add(-2 * time.Hour), IP: "1.1.1.*",
			UA: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1"},
		{ID: link.ID, Slug: link.Slug, At: now.Add(-3 * time.Hour), IP: "1.1.1.*",
			UA: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36 Edg/120.0"},
		{ID: link.ID, Slug: link.Slug, At: now.AddDate(0, 0, -10), IP: "1.1.1.*",
			UA: "Mozilla/5.0 (Linux; Android 13; Pixel 7) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36"},
	})

	day, err := LinkStatsFor(ctx, dep, link.ID, "24h")
	if err != nil {
		t.Fatalf("stats for 24h: %v", err)
	}
	if day.Visits != 2 || day.FileSize != 1000 || day.EstimatedTraffic != 2000 {
		t.Fatalf("unexpected 24h stats: %+v", day)
	}
	if len(day.Devices) != 2 || day.Devices[0].Key != "ios" || day.Devices[1].Key != "windows" {
		t.Fatalf("unexpected 24h devices: %+v", day.Devices)
	}
	if len(day.Browsers) != 2 || day.Browsers[0].Key != "edge" || day.Browsers[1].Key != "safari" {
		t.Fatalf("unexpected 24h browsers: %+v", day.Browsers)
	}

	week, err := LinkStatsFor(ctx, dep, link.ID, "7d")
	if err != nil || week.Visits != 2 {
		t.Fatalf("7d should include the two recent visits: %+v err=%v", week, err)
	}

	month, err := LinkStatsFor(ctx, dep, link.ID, "31d")
	if err != nil {
		t.Fatalf("stats for 31d: %v", err)
	}
	if month.Visits != 3 || month.EstimatedTraffic != 3000 {
		t.Fatalf("unexpected 31d stats: %+v", month)
	}
	hasAndroid := false
	for _, bucket := range month.Devices {
		if bucket.Key == "android" && bucket.Count == 1 {
			hasAndroid = true
		}
	}
	if !hasAndroid {
		t.Fatalf("android visit missing from 31d devices: %+v", month.Devices)
	}

	page, err := List(ctx, dep, Filter{CreatedBy: 6, VisitRange: "24h"}, siteBase)
	if err != nil {
		t.Fatalf("list with visit window: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("expected one link, got %d", len(page.Items))
	}
	item := page.Items[0]
	if item.VisitsWindow != 2 || item.FileSize != 1000 || item.EstimatedTraffic != 2000 {
		t.Fatalf("list window counters were not filled: %+v", item)
	}

	// The detail dialog shows the size of the bound file, so a plain Get (no
	// statistics window) must resolve it as well.
	detail, err := Get(ctx, dep, item.ID, siteBase)
	if err != nil || detail == nil || detail.FileSize != 1000 {
		t.Fatalf("detail must carry the file size: link=%+v err=%v", detail, err)
	}

	// The export must carry the same window counters even though it pages through
	// the list without attaching them per page.
	exported, err := ExportList(ctx, dep, Filter{CreatedBy: 6, VisitRange: "24h"}, siteBase, 10)
	if err != nil {
		t.Fatalf("export with visit window: %v", err)
	}
	if len(exported) != 1 || exported[0].VisitsWindow != 2 || exported[0].EstimatedTraffic != 2000 {
		t.Fatalf("export window counters were not filled: %+v", exported)
	}

	if ClassifyDevice("Mozilla/5.0 (iPad; CPU OS 16_0 like Mac OS X) Mobile/15E148 Safari/604.1") != "tablet" {
		t.Fatal("iPad must be classified as tablet")
	}
	if ClassifyDevice("Mozilla/5.0 (Linux; Android 13; SM-X700) AppleWebKit/537.36 Chrome/120.0 Safari/537.36") != "tablet" {
		t.Fatal("an Android tablet has no Mobile token and must be a tablet")
	}
	if ClassifyBrowser("Mozilla/5.0 (Macintosh) AppleWebKit/605.1.15 Version/16.0 Safari/605.1.15") != "safari" {
		t.Fatal("Safari without Chrome must be classified as safari")
	}
	if ClassifyBrowser("Mozilla/5.0 OPR/104.0") != "opera" {
		t.Fatal("Opera must be classified as opera")
	}
	if ClassifyBrowser("Mozilla/5.0 MicroMessenger/8.0") != "wechat" {
		t.Fatal("WeChat must be classified as wechat")
	}
	if ClassifyDevice("") != "other" || ClassifyBrowser("") != "other" {
		t.Fatal("an empty user agent must be classified as other")
	}
	// iPadOS 13+ sends a desktop Safari user agent; only the Mobile token tells
	// it apart from a real Mac, which must stay macos.
	if ClassifyDevice("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1") != "tablet" {
		t.Fatal("iPadOS desktop user agent must be classified as tablet")
	}
	if ClassifyDevice("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/17.0 Safari/605.1.15") != "macos" {
		t.Fatal("a Mac user agent must stay macos")
	}
	// iOS browsers keep the Gecko/Chromium engines under their own tokens.
	if ClassifyBrowser("Mozilla/5.0 (iPhone) FxiOS/120.0 Mobile/15E148 Safari/605.1") != "firefox" {
		t.Fatal("Firefox on iOS must be classified as firefox")
	}
	if ClassifyBrowser("Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Edge/18.19041") != "edge" {
		t.Fatal("legacy Edge must be classified as edge")
	}
}

func TestAttachVisitWindowsToleratesMissingFileTable(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	// Simulate an upstream schema that cannot be read: the list must still load,
	// only the traffic estimate degrades to zero.
	drv := dep.DBClient().Driver()
	var res sql.Result
	if err := drv.Exec(ctx, `DROP TABLE files`, []any{}, &res); err != nil {
		t.Fatalf("drop files table: %v", err)
	}

	items := []*Link{{ID: 1, FileID: 5}, {ID: 2}}
	if err := AttachVisitWindows(ctx, dep, items, "7d"); err != nil {
		t.Fatalf("an unreadable file table must not fail the list: %v", err)
	}
	for _, item := range items {
		if item.FileSize != 0 || item.EstimatedTraffic != 0 {
			t.Fatalf("file sizes should degrade to zero: %+v", item)
		}
	}
}

func TestAttachVisitWindowsChunksLargeIDList(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	// SQLite refuses statements with more than 999 bound parameters, so a page
	// or an export carrying thousands of ids has to be queried in chunks.
	items := make([]*Link, 0, 1200)
	for i := 0; i < 1200; i++ {
		items = append(items, &Link{ID: 10000 + i, FileID: 20000 + i})
	}
	if err := AttachVisitWindows(ctx, dep, items, "7d"); err != nil {
		t.Fatalf("a large id list must be chunked: %v", err)
	}
	for _, item := range items {
		if item.VisitsWindow != 0 || item.FileSize != 0 {
			t.Fatalf("unknown ids must keep zero counters: %+v", item)
		}
	}
}

func TestParseRange(t *testing.T) {
	cases := map[string]time.Duration{
		"24h": 24 * time.Hour,
		"7d":  7 * 24 * time.Hour,
		"31d": 31 * 24 * time.Hour,
		// Anything the UI does not send must fall back to the default window.
		"30d": 7 * 24 * time.Hour,
		"":    7 * 24 * time.Hour,
		"ALL": 7 * 24 * time.Hour,
	}
	for in, want := range cases {
		name, got := ParseRange(in)
		if got != want {
			t.Fatalf("ParseRange(%q) duration = %v, want %v", in, got, want)
		}
		if name == "" {
			t.Fatalf("ParseRange(%q) returned an empty name", in)
		}
	}
}

func TestVisitBatchInsert(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	const siteBase = "https://pan.example.com"
	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	link, err := Create(ctx, dep, CreateInput{
		Slug: "batchlink1", DirectLinkID: 51, FileName: "batch.zip", OwnerID: 7, CreatedBy: 7,
	}, settings, siteBase)
	if err != nil {
		t.Fatalf("create short link: %v", err)
	}

	now := time.Now()
	batch := make([]hit, 0, 450)
	for i := 0; i < 450; i++ {
		batch = append(batch, hit{ID: link.ID, Slug: link.Slug, At: now, IP: "1.1.1.*", UA: "Mozilla/5.0"})
	}
	insertVisits(dep, batch)

	visits, err := ListVisits(ctx, dep, VisitFilter{LinkID: link.ID, Page: 1, PageSize: 200})
	if err != nil {
		t.Fatalf("list visits: %v", err)
	}
	if visits.Total != len(batch) {
		t.Fatalf("expected all %d visits to be stored, got %d", len(batch), visits.Total)
	}
}

func TestCacheAndMaintenanceSQLite(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	const siteBase = "https://pan.example.com"
	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}

	link, err := Create(ctx, dep, CreateInput{
		Slug: "cachelink1", DirectLinkID: 11, FileID: 6, FileName: "a.zip", OwnerID: 2, CreatedBy: 2,
	}, settings, siteBase)
	if err != nil {
		t.Fatalf("create short link: %v", err)
	}

	// The first lookup fills the cache.
	rec, err := lookupRecord(ctx, dep, 0, link.Slug)
	if err != nil || rec == nil || rec.DirectLinkID != 11 {
		t.Fatalf("lookup record: rec=%+v err=%v", rec, err)
	}

	// A write must invalidate the cached copy, otherwise a disabled link would
	// keep redirecting for up to the cache TTL.
	if _, err := SetEnabled(ctx, dep, []int{link.ID}, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	rec, _ = lookupRecord(ctx, dep, 0, link.Slug)
	if rec == nil || rec.Enabled {
		t.Fatalf("cache was not invalidated after disabling: %+v", rec)
	}

	// Point the link at another file while it is disabled: the stale flag is
	// cleared, but a link the user switched off stays off.
	if err := ReplaceTarget(ctx, dep, link.ID, 12, 7, 2, "b.zip", false); err != nil {
		t.Fatalf("replace target: %v", err)
	}
	replaced, _ := Get(ctx, dep, link.ID, siteBase)
	if replaced == nil || replaced.DirectLinkID != 12 || replaced.FileNameLive != "" || replaced.Enabled {
		t.Fatalf("unexpected link after replace: %+v", replaced)
	}
	if replaced.FileName != "b.zip" {
		t.Fatalf("file name snapshot was not updated: %q", replaced.FileName)
	}

	// Restoring a dead link is the case that switches it back on.
	markInvalid(dep, link.ID)
	if err := ReplaceTarget(ctx, dep, link.ID, 12, 7, 2, "b.zip", true); err != nil {
		t.Fatalf("restore invalidated link: %v", err)
	}
	restored, _ := Get(ctx, dep, link.ID, siteBase)
	if restored == nil || restored.Invalidated || !restored.Enabled {
		t.Fatalf("an invalidated link should be restored and enabled: %+v", restored)
	}

	// Changing only the case of a slug must not be reported as a conflict with
	// the link itself.
	if err := UpdateSlug(ctx, dep, link.ID, "CACHELINK1", settings, 0); err != nil {
		t.Fatalf("case-only rename should be allowed: %v", err)
	}
	renamed, _ := Get(ctx, dep, link.ID, siteBase)
	if renamed == nil || renamed.Slug != "CACHELINK1" {
		t.Fatalf("slug was not renamed: %+v", renamed)
	}
	if err := UpdateSlug(ctx, dep, link.ID, "CACHELINK1", settings, 0); err != nil {
		t.Fatalf("renaming to the current slug must not conflict: %v", err)
	}

	// Second link, then mark both invalid directly in the database (the
	// redirect path does this when the direct link disappears).
	second, err := Create(ctx, dep, CreateInput{
		Slug: "cachelink2", DirectLinkID: 13, FileID: 8, FileName: "c.zip", OwnerID: 2, CreatedBy: 2,
	}, settings, siteBase)
	if err != nil {
		t.Fatalf("create second short link: %v", err)
	}
	for _, stmt := range []string{
		`UPDATE short_links SET invalidated = 1, enabled = 0 WHERE id = ` + itoa(link.ID),
		`UPDATE short_links SET invalidated = 1, enabled = 0 WHERE id = ` + itoa(second.ID),
	} {
		var res sql.Result
		if err := dep.client.Driver().Exec(ctx, stmt, []any{}, &res); err != nil {
			t.Fatalf("mark invalid: %v", err)
		}
	}

	exported, err := ExportList(ctx, dep, Filter{}, siteBase, 100)
	if err != nil || len(exported) != 2 {
		t.Fatalf("export list: len=%d err=%v", len(exported), err)
	}

	removed, err := DeleteInvalid(ctx, dep)
	if err != nil || removed != 2 {
		t.Fatalf("delete invalid: removed=%d err=%v", removed, err)
	}
	after, _ := List(ctx, dep, Filter{}, siteBase)
	if after.Total != 0 {
		t.Fatalf("invalid links were not deleted, total=%d", after.Total)
	}
}

func TestMatchPathAndMaskIP(t *testing.T) {
	if _, ok := MatchPath("/l/abc123", "l"); !ok {
		t.Fatal("expected a match for /l/abc123")
	}
	if _, ok := MatchPath("/l/abc/def", "l"); ok {
		t.Fatal("multi-segment paths must not match")
	}
	if _, ok := MatchPath("/f/abc123", "l"); ok {
		t.Fatal("other prefixes must not match")
	}
	if got := maskIP("203.0.113.9"); got != "203.0.113.*" {
		t.Fatalf("unexpected masked ip: %q", got)
	}
}

func TestBuildWhereTruncatesKeywordByRune(t *testing.T) {
	// A byte slice at 200 would split the third byte of a Chinese character and
	// hand MySQL an invalid UTF-8 string, which rejects the whole query.
	where, args := buildWhere(Filter{Keyword: strings.Repeat("测", 300)})
	if len(args) != 4 {
		t.Fatalf("expected four LIKE parameters, got %d", len(args))
	}
	if !strings.Contains(where, "s.file_name LIKE") || !strings.Contains(where, "COALESCE(d.name, '')") {
		t.Fatalf("keyword search must cover the stored and the live file name: %s", where)
	}
	like, ok := args[0].(string)
	if !ok {
		t.Fatalf("unexpected parameter type %T", args[0])
	}
	if !utf8.ValidString(like) {
		t.Fatal("LIKE parameter must stay valid UTF-8")
	}
	if got := utf8.RuneCountInString(strings.Trim(like, "%")); got != 200 {
		t.Fatalf("expected 200 characters, got %d", got)
	}
}

func TestExportVisitsSingleQuery(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	now := time.Now()
	insertVisits(dep, []hit{
		{ID: 1, Slug: "aaaaaaaa", At: now.Add(-3 * time.Minute), IP: "10.0.0.*"},
		{ID: 1, Slug: "aaaaaaaa", At: now.Add(-2 * time.Minute), IP: "10.0.1.*"},
		{ID: 1, Slug: "aaaaaaaa", At: now.Add(-1 * time.Minute), IP: "10.0.2.*"},
	})

	items, err := ExportVisits(ctx, dep, VisitFilter{LinkID: 1}, 2)
	if err != nil {
		t.Fatalf("export visits: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected the limit to be honoured, got %d rows", len(items))
	}
	if items[0].ID <= items[1].ID {
		t.Fatalf("rows must stay newest first: %+v", items)
	}
}

func TestExportListHonoursLimit(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	settings := Settings{Enabled: true, AllowCustom: true, Length: 8, CollectVisits: true, RetentionDays: 31}
	for i := 0; i < 3; i++ {
		if _, err := Create(ctx, dep, CreateInput{
			DirectLinkID: i + 1,
			FileID:       i + 1,
			FileName:     "file",
			OwnerID:      1,
			CreatedBy:    1,
		}, settings, "https://example.com"); err != nil {
			t.Fatalf("create: %v", err)
		}
	}

	items, err := ExportList(ctx, dep, Filter{}, "https://example.com", 2)
	if err != nil {
		t.Fatalf("export list: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected the limit to be honoured, got %d rows", len(items))
	}

	all, err := ExportList(ctx, dep, Filter{}, "https://example.com", 10)
	if err != nil {
		t.Fatalf("export list: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected every link in one read, got %d rows", len(all))
	}
}

func TestListWithWindowSQLite(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	settings := Settings{Enabled: true, AllowCustom: true, Length: 8, CollectVisits: true, RetentionDays: 31}
	if _, err := Create(ctx, dep, CreateInput{
		DirectLinkID: 1,
		FileID:       1,
		FileName:     "file",
		OwnerID:      1,
		CreatedBy:    1,
	}, settings, "https://example.com"); err != nil {
		t.Fatalf("create: %v", err)
	}

	res, err := List(ctx, dep, Filter{VisitRange: "7d"}, "https://example.com")
	if err != nil {
		t.Fatalf("list with a window must not wait on the previous result set: %v", err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("expected one link, got %d", len(res.Items))
	}
	if !res.CollectVisits || res.Items[0].VisitsWindow != 0 {
		t.Fatalf("unexpected window counters: %+v", res.Items[0])
	}
}

func TestDeleteChunksLargeIDList(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	// "Delete all invalid" can hand thousands of ids to Delete, which must not
	// build one oversized IN list.
	ids := make([]int, 0, 1200)
	for i := 0; i < 1200; i++ {
		ids = append(ids, 10000+i)
	}
	affected, err := Delete(ctx, dep, ids)
	if err != nil {
		t.Fatalf("bulk delete must be chunked: %v", err)
	}
	if affected != 0 {
		t.Fatalf("unknown ids must delete nothing, got %d", affected)
	}
}

func TestReadsDegradeWhenSchemaIsNotReady(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	// Simulate a bootstrap that never ran (or failed before the core table
	// existed): reads must answer with empty results, not a missing-table error.
	inited.Store(false)
	defer inited.Store(true)

	res, err := List(ctx, dep, Filter{VisitRange: "7d"}, "https://example.com")
	if err != nil {
		t.Fatalf("list must not fail when the schema is missing: %v", err)
	}
	if res == nil || len(res.Items) != 0 || res.CollectVisits {
		t.Fatalf("unexpected list result: %+v", res)
	}

	stats, err := Stats(ctx, dep, "https://example.com")
	if err != nil {
		t.Fatalf("summary must not fail when the schema is missing: %v", err)
	}
	if stats == nil || len(stats.Top) != 0 || len(stats.Trend) != 0 || stats.CollectVisits {
		t.Fatalf("unexpected summary: %+v", stats)
	}

	link, err := Get(ctx, dep, 1, "")
	if err != nil || link != nil {
		t.Fatalf("a link read must report not found: link=%+v err=%v", link, err)
	}
}

func TestVisitTrendAggregatesByDay(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	now := time.Now()
	yesterday := now.AddDate(0, 0, -1)
	insertVisits(dep, []hit{
		{ID: 1, Slug: "aaaaaaaa", At: yesterday, IP: "10.0.0.*"},
		{ID: 1, Slug: "aaaaaaaa", At: yesterday, IP: "10.0.0.*"},
		{ID: 1, Slug: "aaaaaaaa", At: now, IP: "10.0.0.*"},
	})

	points, today, err := visitTrend(ctx, dep)
	if err != nil {
		t.Fatalf("visit trend: %v", err)
	}
	if len(points) != 7 {
		t.Fatalf("expected seven day buckets, got %d", len(points))
	}
	if today != 1 {
		t.Fatalf("expected one visit today, got %d", today)
	}
	yesterdayKey := yesterday.Format("2006-01-02")
	for _, point := range points {
		if point.Date == yesterdayKey && point.Count != 2 {
			t.Fatalf("expected two visits on %s, got %d", yesterdayKey, point.Count)
		}
	}
}

func TestAddBlackKeywordKeepsExistingNote(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	InvalidateKeywords()
	defer InvalidateSettings()
	defer InvalidateSlugCache()
	defer InvalidateKeywords()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	// An entry created by the operator must keep its note when the management
	// page blacklists the same word.
	if err := UpsertKeyword(ctx, dep, "keepme", "white", "operator note"); err != nil {
		t.Fatalf("seed keyword: %v", err)
	}
	if err := AddBlackKeyword(ctx, dep, "KEEPME "); err != nil {
		t.Fatalf("blacklist keyword: %v", err)
	}
	// A brand new entry gets the automatic note.
	if err := AddBlackKeyword(ctx, dep, "brandnew"); err != nil {
		t.Fatalf("blacklist new keyword: %v", err)
	}

	items, err := ListKeywords(ctx, dep)
	if err != nil {
		t.Fatalf("list keywords: %v", err)
	}
	seen := map[string]*Keyword{}
	for _, item := range items {
		seen[item.Keyword] = item
	}
	kept, ok := seen["keepme"]
	if !ok || kept.Type != "black" || kept.Note != "operator note" {
		t.Fatalf("existing keyword must become black and keep its note: %+v", kept)
	}
	fresh, ok := seen["brandnew"]
	if !ok || fresh.Type != "black" || fresh.Note == "" {
		t.Fatalf("new keyword must be blacklisted with the automatic note: %+v", fresh)
	}
}

func TestBuildOrderHasStableTiebreaker(t *testing.T) {
	// Two pages of the same list must not swap rows that share the sort value:
	// every order needs the id as its last key.
	for _, orderBy := range []string{"", "created_at", "last_access_at", "slug", "file_name", "hits"} {
		for _, direction := range []string{"asc", "desc"} {
			order := buildOrder(Filter{OrderBy: orderBy, OrderDirection: direction})
			if !strings.Contains(order, "s.id ASC") && !strings.Contains(order, "s.id DESC") {
				t.Fatalf("order %q/%q has no id tiebreaker: %s", orderBy, direction, order)
			}
		}
	}
}

func TestEnsureSchemaIsIdempotent(t *testing.T) {
	// The bootstrap runs on every boot; the added indexes must not make the
	// second run fail.
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	for round := 1; round <= 2; round++ {
		if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
			t.Fatalf("ensure schema (round %d): %v", round, err)
		}
	}
	if !Ready() {
		t.Fatal("schema must be marked ready")
	}
}

func TestPurgeVisitsRemovesBacklogInRounds(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	// More expired rows than one purge round holds: the loop must continue until
	// the backlog is gone instead of stopping after the first batch.
	old := time.Now().AddDate(0, 0, -40)
	expired := make([]hit, 0, purgeBatch+300)
	for i := 0; i < purgeBatch+300; i++ {
		expired = append(expired, hit{ID: 1, Slug: "aaaaaaaa", At: old})
	}
	insertVisits(dep, expired)
	insertVisits(dep, []hit{{ID: 1, Slug: "aaaaaaaa", At: time.Now()}})

	removed, err := PurgeVisits(ctx, dep)
	if err != nil {
		t.Fatalf("purge visits: %v", err)
	}
	if removed < int64(purgeBatch+300) {
		t.Fatalf("expected every expired row to be removed, got %d", removed)
	}

	res, err := ListVisits(ctx, dep, VisitFilter{LinkID: 1, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list visits: %v", err)
	}
	if res.Total != 1 {
		t.Fatalf("only the fresh visit must survive, got %d", res.Total)
	}
}

func TestListKeywordMatchesStoredAndLiveFileName(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	drv := dep.DBClient().Driver()
	var res sql.Result
	for _, stmt := range []string{
		`INSERT INTO files (id, size) VALUES (9, 42)`,
		`INSERT INTO direct_links (id, name, file_id) VALUES (90, 'renamed-live.mp4', 9)`,
	} {
		if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil {
			t.Fatalf("seed join table: %v", err)
		}
	}

	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	if _, err := Create(ctx, dep, CreateInput{
		Slug: "renamedlink", DirectLinkID: 90, FileID: 9, FileName: "old-name.mp4", OwnerID: 1, CreatedBy: 1,
	}, settings, "https://example.com"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Both the name stored at creation time and the current name of the direct
	// link must be searchable.
	for _, keyword := range []string{"renamed-live", "old-name"} {
		found, err := List(ctx, dep, Filter{Keyword: keyword}, "https://example.com")
		if err != nil {
			t.Fatalf("list by %q: %v", keyword, err)
		}
		if found.Total != 1 {
			t.Fatalf("keyword %q must find the link, got %d", keyword, found.Total)
		}
	}

	missing, err := List(ctx, dep, Filter{Keyword: "nothing-here"}, "https://example.com")
	if err != nil {
		t.Fatalf("list by a missing keyword: %v", err)
	}
	if missing.Total != 0 {
		t.Fatalf("an unrelated keyword must match nothing, got %d", missing.Total)
	}
}

func TestDeleteInvalidRemovesEveryRound(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	drv := dep.DBClient().Driver()
	insert := `INSERT INTO short_links
(created_at, updated_at, slug, direct_link_id, file_id, file_name, owner_id, created_by, remark,
 force_download, enabled, invalidated, hits)
VALUES (?, ?, ?, 1, 0, 'dead', 0, 0, '', 0, 0, 1, 0)`
	now := time.Now()
	// More rows than one SELECT round holds, so the cleanup must keep looping.
	const total = 1200
	for i := 0; i < total; i++ {
		var res sql.Result
		if err := drv.Exec(ctx, insert, []any{now, now, fmt.Sprintf("dead%05d", i)}, &res); err != nil {
			t.Fatalf("insert invalid link: %v", err)
		}
	}

	removed, err := DeleteInvalid(ctx, dep)
	if err != nil {
		t.Fatalf("delete invalid: %v", err)
	}
	if removed != total {
		t.Fatalf("expected %d rows removed, got %d", total, removed)
	}

	var rows entsql.Rows
	if err := drv.Query(ctx, `SELECT COUNT(*) FROM short_links WHERE invalidated = 1`, []any{}, &rows); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	defer rows.Close()
	remaining := -1
	if rows.Next() {
		if err := rows.Scan(&remaining); err != nil {
			t.Fatalf("scan remaining: %v", err)
		}
	}
	if remaining != 0 {
		t.Fatalf("every invalid link must be gone, got %d", remaining)
	}
}

func TestLookupRecordIsCaseInsensitive(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	link, err := Create(ctx, dep, CreateInput{
		Slug: "MiXeDcAsE", DirectLinkID: 3, FileID: 3, FileName: "f", OwnerID: 1, CreatedBy: 1,
	}, settings, "https://example.com")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	rec, err := lookupRecord(ctx, dep, 0, strings.ToLower(link.Slug))
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if rec == nil || rec.ID != link.ID {
		t.Fatalf("a lower case request must resolve the stored slug: %+v", rec)
	}
}

func TestClearVisitsResetsLastAccess(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	link, err := Create(ctx, dep, CreateInput{
		Slug: "clearlast1", DirectLinkID: 9, FileID: 9, FileName: "f", OwnerID: 1, CreatedBy: 1,
	}, settings, "https://example.com")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Mimic a flushed visit: the counters and the last-visit snapshot are set.
	now := time.Now()
	drv := dep.DBClient().Driver()
	var res sql.Result
	if err := drv.Exec(ctx, `UPDATE short_links
SET hits = 3, last_access_at = ?, last_ip = '1.2.3.*', last_user_agent = 'ua', last_referer = 'ref'
WHERE id = ?`, []any{now, link.ID}, &res); err != nil {
		t.Fatalf("seed last access: %v", err)
	}
	insertVisits(dep, []hit{{ID: link.ID, Slug: link.Slug, At: now}})

	removed, err := ClearVisits(ctx, dep, link.ID)
	if err != nil || removed != 1 {
		t.Fatalf("clear visits: removed=%d err=%v", removed, err)
	}

	got, err := Get(ctx, dep, link.ID, "")
	if err != nil || got == nil {
		t.Fatalf("reload: link=%+v err=%v", got, err)
	}
	if got.LastAccessAt != nil || got.LastIP != "" || got.LastUserAgent != "" || got.LastReferer != "" {
		t.Fatalf("the last visit snapshot must be cleared with the trail: %+v", got)
	}
	if got.Hits != 3 {
		t.Fatalf("the lifetime counter must survive clearing visits, got %d", got.Hits)
	}
}

func TestSetEnabledChunksLargeIDList(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	drv := dep.DBClient().Driver()
	insert := `INSERT INTO short_links
(created_at, updated_at, slug, direct_link_id, file_id, file_name, owner_id, created_by, remark,
 force_download, enabled, invalidated, hits)
VALUES (?, ?, ?, 1, 0, 'f', 0, 0, '', 0, 1, 0, 0)`
	now := time.Now()
	// "Enable/disable all" can hand over thousands of ids in one call; the
	// statement must be chunked instead of building one huge IN list.
	const total = 1200
	ids := make([]int, 0, total)
	for i := 0; i < total; i++ {
		var res sql.Result
		if err := drv.Exec(ctx, insert, []any{now, now, fmt.Sprintf("bulk%05d", i)}, &res); err != nil {
			t.Fatalf("insert link: %v", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("last insert id: %v", err)
		}
		ids = append(ids, int(id))
	}

	affected, err := SetEnabled(ctx, dep, ids, false)
	if err != nil {
		t.Fatalf("disable all: %v", err)
	}
	if affected != total {
		t.Fatalf("expected %d rows updated, got %d", total, affected)
	}

	var rows entsql.Rows
	if err := drv.Query(ctx, `SELECT COUNT(*) FROM short_links WHERE enabled = 1`, []any{}, &rows); err != nil {
		t.Fatalf("count enabled: %v", err)
	}
	defer rows.Close()
	remaining := -1
	if rows.Next() {
		if err := rows.Scan(&remaining); err != nil {
			t.Fatalf("scan enabled: %v", err)
		}
	}
	if remaining != 0 {
		t.Fatalf("every link must be disabled, %d still enabled", remaining)
	}
}

func TestMarkInvalidIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	link, err := Create(ctx, dep, CreateInput{
		Slug: "invalidtwice", DirectLinkID: 7, FileID: 7, FileName: "f", OwnerID: 1, CreatedBy: 1,
	}, settings, "https://example.com")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	markInvalid(dep, link.ID)
	first, err := Get(ctx, dep, link.ID, "")
	if err != nil || first == nil || !first.Invalidated || first.Enabled {
		t.Fatalf("link must be invalidated once: link=%+v err=%v", first, err)
	}

	// Scanners keep hitting dead links; a repeated visit must not rewrite the row
	// (which would also drop the whole slug cache every time).
	time.Sleep(20 * time.Millisecond)
	markInvalid(dep, link.ID)
	second, err := Get(ctx, dep, link.ID, "")
	if err != nil || second == nil {
		t.Fatalf("reload: link=%+v err=%v", second, err)
	}
	if !second.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("a repeated invalidation must not touch the row: %s -> %s", first.UpdatedAt, second.UpdatedAt)
	}
}

func TestRestoreInvalidReEnablesOnlyInvalidLinks(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateSlugCache()
	defer InvalidateSettings()
	defer InvalidateSlugCache()

	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	settings := Settings{Enabled: true, AllowCustom: true, Length: 8}
	link, err := Create(ctx, dep, CreateInput{
		Slug: "restorelink", DirectLinkID: 5, FileID: 5, FileName: "f", OwnerID: 1, CreatedBy: 1,
	}, settings, "https://example.com")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// An earlier visit found the target missing.
	markInvalid(dep, link.ID)
	got, err := Get(ctx, dep, link.ID, "")
	if err != nil || got == nil {
		t.Fatalf("get after invalidation: link=%+v err=%v", got, err)
	}
	if !got.Invalidated || got.Enabled {
		t.Fatalf("an invalid link must be disabled: %+v", got)
	}

	// The file is back: the next visit restores the link.
	restoreInvalid(dep, link.ID)
	got, err = Get(ctx, dep, link.ID, "")
	if err != nil || got == nil {
		t.Fatalf("get after restore: link=%+v err=%v", got, err)
	}
	if got.Invalidated || !got.Enabled {
		t.Fatalf("a restored link must serve again: %+v", got)
	}

	// A link switched off on purpose must never be switched back on.
	if _, err := SetEnabled(ctx, dep, []int{link.ID}, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	restoreInvalid(dep, link.ID)
	got, err = Get(ctx, dep, link.ID, "")
	if err != nil || got == nil {
		t.Fatalf("get after disabled restore: link=%+v err=%v", got, err)
	}
	if got.Enabled {
		t.Fatal("a link switched off on purpose must stay off")
	}
}

func TestHintPageEscapesSiteName(t *testing.T) {
	page := hintPage(`<script>alert(1)</script>`, "title", "message")
	if strings.Contains(page, "<script>") {
		t.Fatal("the site name must be escaped before it is embedded in the page")
	}
	if !strings.Contains(page, "&lt;script&gt;") {
		t.Fatal("the escaped site name must still be rendered")
	}
	if !strings.Contains(page, `href="/"`) {
		t.Fatal("the error page must link back to the site")
	}
}

func TestMaskIPIPv6(t *testing.T) {
	cases := map[string]string{
		"2001:db8:1234:5678::1": "2001:db8:1234::*",
		"::ffff:1.2.3.4":        "1.2.3.*",
		"203.0.113.9":           "203.0.113.*",
		"not-an-ip":             "not-an-ip",
	}
	for input, want := range cases {
		if got := maskIP(input); got != want {
			t.Fatalf("maskIP(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestHotlinkHostMatches(t *testing.T) {
	domains := []string{"example.com", ".mysite.cn", "shop.example.org"}
	if !hotlinkHostMatches(domains, "example.com") {
		t.Fatal("exact domain must match")
	}
	if hotlinkHostMatches(domains, "sub.example.com") {
		t.Fatal("exact entry must not match subdomains")
	}
	if !hotlinkHostMatches(domains, "a.mysite.cn") {
		t.Fatal("dot entry must match subdomains")
	}
	if hotlinkHostMatches(domains, "mysite.cn") {
		t.Fatal("dot entry must not match the bare domain")
	}
	if !hotlinkHostMatches(domains, "shop.example.org") {
		t.Fatal("second exact entry must match")
	}
	if hotlinkHostMatches(domains, "evil.com") {
		t.Fatal("unlisted host must not match")
	}
	if hotlinkHostMatches(domains, "") {
		t.Fatal("empty host must never match")
	}
}

func TestEvaluateBlocksOrder(t *testing.T) {
	white := &BlockRule{Kind: BlockKindWhite, Conditions: []BlockCondition{{Field: BlockFieldReferer, Match: BlockMatchContain, Value: "mysite.cn"}}}
	black := &BlockRule{Kind: BlockKindBlack, Conditions: []BlockCondition{{Field: BlockFieldReferer, Match: BlockMatchContain, Value: ".cn"}}}
	rules := []*BlockRule{black, white}

	// A visitor matching both rules is exempt: white wins over black.
	if summary, blocked := evaluateBlocks(rules, "1.2.3.4", "ua", "https://www.mysite.cn/page", false); blocked {
		t.Fatalf("white match must exempt the visitor, got %q", summary)
	}
	// A visitor matching only the black rule is blocked with its summary.
	summary, blocked := evaluateBlocks(rules, "1.2.3.4", "ua", "https://other.cn/", false)
	if !blocked || summary != "black:"+ruleSummary(black) {
		t.Fatalf("black match must block, got blocked=%v summary=%q", blocked, summary)
	}
	// Default deny blocks everyone without a white match.
	if _, blocked := evaluateBlocks(rules, "1.2.3.4", "ua", "https://allowed.example.com/", true); !blocked {
		t.Fatal("default deny must block visitors without a white match")
	}
	// Default deny still respects a white match.
	if _, blocked := evaluateBlocks(rules, "1.2.3.4", "ua", "https://www.mysite.cn/", true); blocked {
		t.Fatal("white match must exempt under default deny")
	}
	// Without any matching rule and without default deny the visitor passes.
	if _, blocked := evaluateBlocks(rules, "1.2.3.4", "ua", "https://allowed.example.com/", false); blocked {
		t.Fatal("unmatched visitor must pass in black-list mode")
	}
}

func TestSetHotlinkNormalizesDomains(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	InvalidateDomains()
	defer InvalidateSettings()
	defer InvalidateDomains()
	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	link, err := Create(ctx, dep, CreateInput{DirectLinkID: 1, FileID: 1, FileName: "f", OwnerID: 7, CreatedBy: 7}, Settings{Enabled: true, Length: 8}, "https://pan.example.com")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := SetHotlink(ctx, dep, link.ID, "white", "https://www.MySite.cn/page\n.MYSITE.CN\n\n", true); err != nil {
		t.Fatalf("set hotlink: %v", err)
	}
	got, err := Get(ctx, dep, link.ID, "")
	if err != nil || got == nil {
		t.Fatalf("get: %v", err)
	}
	if got.HotlinkMode != "white" {
		t.Fatalf("mode not stored: %q", got.HotlinkMode)
	}
	want := []string{"www.mysite.cn", ".mysite.cn"}
	if len(got.HotlinkDomains) != len(want) {
		t.Fatalf("domains mismatch: %v", got.HotlinkDomains)
	}
	for i, d := range want {
		if got.HotlinkDomains[i] != d {
			t.Fatalf("domain %d mismatch: got %q want %q", i, got.HotlinkDomains[i], d)
		}
	}
	if !got.HotlinkAllowEmpty {
		t.Fatal("allow empty not stored")
	}

	// An active mode without domains is rejected instead of blocking everyone.
	if err := SetHotlink(ctx, dep, link.ID, "white", "  ", true); err == nil {
		t.Fatal("white mode without domains must be rejected")
	}
	// Clearing the mode disables the guard entirely.
	if err := SetHotlink(ctx, dep, link.ID, "", ".cn", false); err != nil {
		t.Fatalf("clear hotlink: %v", err)
	}
	got, _ = Get(ctx, dep, link.ID, "")
	if got.HotlinkMode != "" {
		t.Fatalf("mode not cleared: %q", got.HotlinkMode)
	}
}

func TestDenyAllScopeSwitch(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateSettings()
	defer InvalidateSettings()
	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	if cachedDenyAll(ctx, dep, 42) {
		t.Fatal("deny_all must default to false")
	}
	if err := SetDenyAll(ctx, dep, 42, true); err != nil {
		t.Fatalf("set deny all: %v", err)
	}
	if !cachedDenyAll(ctx, dep, 42) {
		t.Fatal("deny_all must be on after the save")
	}
	if cachedDenyAll(ctx, dep, 43) {
		t.Fatal("other scopes must stay untouched")
	}
	if err := SetDenyAll(ctx, dep, 42, false); err != nil {
		t.Fatalf("clear deny all: %v", err)
	}
	if cachedDenyAll(ctx, dep, 42) {
		t.Fatal("deny_all must be off after the save")
	}
}

// TestPerDomainSlugRules exercises the per-domain slug configuration end to
// end: dedicated-domain length bounds (down to 1 character), the random
// generation length, the case-insensitive rebind guard and the picker
// ordering for explicitly granted users.
func TestPerDomainSlugRules(t *testing.T) {
	ctx := context.Background()
	dep := newShortLinkTestDep(t)
	InvalidateKeywords()
	InvalidateDomains()
	InvalidateSlugCache()
	defer func() {
		InvalidateKeywords()
		InvalidateDomains()
		InvalidateSlugCache()
	}()
	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}

	settings := Settings{Length: 8, AllowCustom: true}

	// A dedicated domain allowing 1-4 character slugs, 2-character randoms,
	// granted to user 7 only.
	domain, err := SaveDomain(ctx, dep, DomainInput{
		URL:          "http://dedicated.test",
		Enabled:      true,
		Weight:       50,
		FallbackURL:  "",
		AllowedUsers: []int64{7},
		MinLength:    1,
		MaxLength:    4,
		RandomLength: 2,
	})
	if err != nil {
		t.Fatalf("save dedicated domain: %v", err)
	}
	if domain.MinLength != 1 || domain.MaxLength != 4 || domain.RandomLength != 2 {
		t.Fatalf("domain length config not persisted: %d/%d/%d", domain.MinLength, domain.MaxLength, domain.RandomLength)
	}

	// A reversed range must be rejected instead of silently swapped.
	if _, err := SaveDomain(ctx, dep, DomainInput{
		URL: "http://reversed.test", Enabled: true, MinLength: 5, MaxLength: 2,
	}); err == nil {
		t.Fatal("min > max must be rejected")
	}

	// A 1-character custom slug is accepted on the dedicated domain.
	link, err := Create(ctx, dep, CreateInput{
		Slug: "a", DirectLinkID: 501, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: domain.ID,
	}, settings, "")
	if err != nil {
		t.Fatalf("create 1-char slug: %v", err)
	}
	// The same slug would be REJECTED on the default domain: it keeps its own
	// 4-32 rule, which is exactly the independence being tested.
	if _, err := Create(ctx, dep, CreateInput{
		Slug: "a", DirectLinkID: 502, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: 0,
	}, settings, ""); err == nil {
		t.Fatal("1-char slug must be rejected on the default domain")
	}
	// Cross-namespace coexistence still works with a slug valid for both.
	_, err = Create(ctx, dep, CreateInput{
		Slug: "aaaa", DirectLinkID: 502, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: 0,
	}, settings, "")
	if err != nil {
		t.Fatalf("4-char slug on the default domain must be allowed: %v", err)
	}
	dedicatedAAAA, err := Create(ctx, dep, CreateInput{
		Slug: "aaaa", DirectLinkID: 503, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: domain.ID,
	}, settings, "")
	if err != nil {
		t.Fatalf("same slug on the dedicated domain must be allowed: %v", err)
	}

	// Over the dedicated maximum: rejected.
	if _, err := Create(ctx, dep, CreateInput{
		Slug: "abcde", DirectLinkID: 504, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: domain.ID,
	}, settings, ""); err == nil {
		t.Fatal("5-char slug must be rejected by the dedicated max")
	}

	// Generated slugs follow the dedicated random length (2 characters).
	generated, err := Create(ctx, dep, CreateInput{
		DirectLinkID: 505, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: domain.ID,
	}, settings, "")
	if err != nil {
		t.Fatalf("create generated slug: %v", err)
	}
	if len(generated.Slug) != 2 {
		t.Fatalf("generated slug length = %d, want 2", len(generated.Slug))
	}

	// The rename on the dedicated domain accepts 1 character as well.
	if err := UpdateSlug(ctx, dep, link.ID, "z", settings, domain.ID); err != nil {
		t.Fatalf("rename to 1-char slug: %v", err)
	}

	// Explicit case-insensitive collision: a 4-char slug is valid on BOTH
	// domains, so rebinding it must be rejected by the LOWER guard.
	_, err = Create(ctx, dep, CreateInput{
		Slug: "zzzz", DirectLinkID: 506, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: domain.ID,
	}, settings, "")
	if err != nil {
		t.Fatalf("create zzzz on dedicated domain: %v", err)
	}
	zzDefault, err := Create(ctx, dep, CreateInput{
		Slug: "ZZZZ", DirectLinkID: 507, FileName: "f", OwnerID: 7, CreatedBy: 7, DomainID: 0,
	}, settings, "")
	if err != nil {
		t.Fatalf("create ZZZZ on default domain: %v", err)
	}
	if _, err := SetDomain(ctx, dep, []int{zzDefault.ID}, domain.ID); err == nil {
		t.Fatal("case-insensitive rebind collision must be rejected")
	}
	// A non-conflicting rebind: the generated 2-char link has no counterpart
	// on the default domain, so moving it there must succeed.
	if _, err := SetDomain(ctx, dep, []int{generated.ID}, 0); err != nil {
		t.Fatalf("non-conflicting rebind must succeed: %v", err)
	}

	// Explicitly granted users see their dedicated domains first; the picker
	// also contains the default domain implicitly on the frontend, so here the
	// service list is checked for the ordering and the filtering.
	granted, err := EnabledDomainsForUser(ctx, dep, 7)
	if err != nil {
		t.Fatalf("enabled domains for granted user: %v", err)
	}
	if len(granted) == 0 || granted[0].ID != domain.ID {
		t.Fatalf("dedicated domain must sort first for the granted user")
	}
	denied, err := EnabledDomainsForUser(ctx, dep, 999)
	if err != nil {
		t.Fatalf("enabled domains for other user: %v", err)
	}
	for _, d := range denied {
		if d.ID == domain.ID {
			t.Fatalf("dedicated domain must be hidden from users not on the list")
		}
	}

	// Deleting the domain unbinds its links back to the default scope, with a
	// case-insensitive rename for the colliding slug ("aaaa" already lives
	// there as dedicatedAAAA; "z" from link is free and moves unchanged).
	if _, err := DeleteDomains(ctx, dep, []int{domain.ID}); err != nil {
		t.Fatalf("delete domain: %v", err)
	}
	moved, err := Get(ctx, dep, link.ID, "")
	if err != nil {
		t.Fatalf("read moved link: %v", err)
	}
	if moved == nil || moved.DomainID != 0 || moved.Slug != "z" {
		t.Fatalf("non-colliding link must move unchanged, got %+v", moved)
	}
	renamed, err := Get(ctx, dep, dedicatedAAAA.ID, "")
	if err != nil {
		t.Fatalf("read renamed link: %v", err)
	}
	if renamed == nil || renamed.Slug != "aaaa-2" {
		t.Fatalf("colliding slug must be renamed deterministically, got %+v", renamed)
	}
}
