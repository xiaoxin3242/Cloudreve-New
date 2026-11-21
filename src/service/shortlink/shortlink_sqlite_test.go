package shortlink

import (
	"context"
	"database/sql"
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
	generated, err := UniqueSlug(ctx, dep, Settings{Length: 8})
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
	taken, err := SlugTaken(ctx, dep, "PROMO123")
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
	// the first link would silently apply to the new one.
	if existing, err := FindExisting(ctx, dep, 7, 1, true, "季度归档", siteBase); err != nil || existing == nil {
		t.Fatalf("existing link with the same note not found: %v", err)
	}
	if other, err := FindExisting(ctx, dep, 7, 1, true, "另一个用途", siteBase); err != nil || other != nil {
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

	if err := UpdateSlug(ctx, dep, link.ID, "promo456", settings); err != nil {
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
	rec, err := lookupRecord(ctx, dep, link.Slug)
	if err != nil || rec == nil || rec.DirectLinkID != 11 {
		t.Fatalf("lookup record: rec=%+v err=%v", rec, err)
	}

	// A write must invalidate the cached copy, otherwise a disabled link would
	// keep redirecting for up to the cache TTL.
	if _, err := SetEnabled(ctx, dep, []int{link.ID}, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	rec, _ = lookupRecord(ctx, dep, link.Slug)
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
	if err := UpdateSlug(ctx, dep, link.ID, "CACHELINK1", settings); err != nil {
		t.Fatalf("case-only rename should be allowed: %v", err)
	}
	renamed, _ := Get(ctx, dep, link.ID, siteBase)
	if renamed == nil || renamed.Slug != "CACHELINK1" {
		t.Fatalf("slug was not renamed: %+v", renamed)
	}
	if err := UpdateSlug(ctx, dep, link.ID, "CACHELINK1", settings); err != nil {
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
