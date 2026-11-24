package shortlink

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
)

// Settings keys. They live in the generic key-value settings table so the admin
// page can persist them with the same client as every other option.
const (
	SettingEnabled            = "shortlink_enabled"
	SettingPrefix             = "shortlink_prefix"
	// Folder-level optional features: both default to on and only gate the
	// ability to USE them - nothing is enforced on links that opt out.
	SettingFolderLinkPassword = "shortlink_folder_password"
	SettingFolderLinkReadme   = "shortlink_folder_readme"
	SettingAllowCustom        = "shortlink_allow_custom"
	SettingLength             = "shortlink_length"
	SettingDomain             = "shortlink_domain"
	SettingForceDownload      = "shortlink_force_download_default"
	SettingCollectVisits      = "shortlink_collect_visits"
	SettingVisitRetentionDays = "shortlink_visit_retention_days"
	SettingRateLimit          = "shortlink_rate_limit"
	SettingIPRateLimit        = "shortlink_ip_rate_limit"
	SettingReservedWords      = "shortlink_reserved_words"
	// SettingSymbols lists the punctuation characters that may appear inside a
	// custom slug (for example "ceshi.akk"). Letters and digits are always
	// allowed; this only controls the extra characters.
	SettingSymbols = "shortlink_symbols"
	// SettingDomainHint is the admin-editable HTML note shown wherever users
	// pick a short link domain (the default pitch for a bespoke domain).
	SettingDomainHint = "shortlink_domain_hint"
	// SettingMaskIP masks the host part of the recorded visitor IP in the
	// user-facing visit trail. The admin endpoints always see the full value.
	SettingMaskIP = "shortlink_mask_ip"
	// SettingVisitSearch enables the keyword search box of the visit trail.
	SettingVisitSearch = "shortlink_visit_search"
	// SettingBlockAdmin enables the admin block rules and the global log.
	SettingBlockAdmin = "shortlink_block_admin"
	// SettingBlockUser enables per-user block rules over the user's own links.
	SettingBlockUser = "shortlink_block_user"
	// SettingHotlinkUser lets users configure hotlink protection on their own
	// links. SettingHotlinkAdmin lets the admin manage it on any link.
	SettingHotlinkUser  = "shortlink_hotlink_user"
	SettingHotlinkAdmin = "shortlink_hotlink_admin"
	// The default (scope 0) domain has its own slug-length rules and picker
	// weight, independent of the global random length and of managed domains.
	SettingDefaultMinLength = "shortlink_default_min_length"
	SettingDefaultMaxLength = "shortlink_default_max_length"
	SettingDefaultWeight    = "shortlink_default_weight"
)

// defaultDomainHint is returned when the admin has never saved a hint or saved
// an empty one: the selector then always carries a sensible pitch instead of a
// blank spot.
const defaultDomainHint = "如需定制专属短链域名，请加入 QQ 群联系群主添加。<br/>For a custom domain, join our QQ group and contact the owner."

const (
	defaultPrefix        = "l"
	defaultLength        = 8
	minLength            = 4
	maxLength            = 16
	maxSlugLen           = 32
	maxRemarkLen         = 15
	defaultSymbols       = "-_."
	symbolAlphabet       = "-_.~"
	settingsCacheTTL     = 30 * time.Second
	defaultRetentionDays = 31
	defaultUserRateLimit = 20
	defaultIPRateLimit   = 120
)

// Exported limits so the API can describe the rules without duplicating them.
const (
	SlugMinLen   = minLength
	SlugMaxLen   = maxSlugLen
	RemarkMaxLen = maxRemarkLen
)

// reservedPrefixes are root paths owned by the backend or by the built-in
// frontend routes. A short link prefix must never shadow them.
var reservedPrefixes = map[string]struct{}{
	"api": {}, "f": {}, "s": {}, "dav": {}, "admin": {}, "home": {},
	"login": {}, "logout": {}, "session": {}, "shares": {}, "settings": {},
	"shop": {}, "assets": {}, "locales": {}, "static": {}, "user": {},
	"users": {}, "share": {}, "file": {}, "files": {}, "manifest": {},
	"sw": {}, "version": {}, "pdfviewer": {}, "robots": {}, "favicon": {},
	"workbox": {}, "index": {},
	// Front-end pages that occupy a root path: a prefix cannot shadow them,
	// otherwise two-segment routes such as /profile/{id} or /callback/desktop
	// would be answered as short links.
	"shortlink": {}, "connect": {}, "realname": {}, "downloads": {},
	"tasks": {}, "profile": {}, "callback": {},
}

// Settings is the resolved configuration of the short link module.
type Settings struct {
	Enabled       bool
	Prefix        string
	AllowCustom   bool
	Length        int
	Domain        string
	ForceDownload bool
	CollectVisits bool
	RetentionDays int
	UserRateLimit int
	IPRateLimit   int
	ReservedWords []string
	// Symbols are the punctuation characters accepted in a custom slug.
	Symbols []string
	// DomainHint is the admin-editable HTML shown near the user-facing domain
	// selectors; never empty, so the UI always has a text to render.
	DomainHint string
	// MaskIP reports whether the user-facing visit trail hides the host part
	// of the recorded IP; admin endpoints always show the full value.
	MaskIP bool
	// VisitSearch enables the keyword search of the visit trail.
	VisitSearch bool
	// BlockAdmin / BlockUser switch the two block rule scopes on or off.
	BlockAdmin bool
	BlockUser  bool
	// HotlinkUser lets users configure referer allow/deny lists on their own
	// links; HotlinkAdmin lets the admin manage it on any link.
	HotlinkUser  bool
	HotlinkAdmin bool
	// DefaultMinLength / DefaultMaxLength bound the custom slugs of the
	// default (scope 0) domain; DefaultWeight orders it in the user selector.
	DefaultMinLength int
	DefaultMaxLength int
	DefaultWeight    int64
	// FolderLinkPassword gates the OPTIONAL password protection of folder
	// direct link listings; FolderLinkReadme gates the OPTIONAL README.md
	// announcement. Both only control whether users may use the feature -
	// links without a password keep working exactly as before, and folders
	// without a README.md render the plain listing.
	FolderLinkPassword bool
	FolderLinkReadme   bool
}

// SymbolSet returns the configured punctuation as one string, for messages.
func (s Settings) SymbolSet() string {
	return strings.Join(s.Symbols, "")
}

var (
	settingsMu    sync.RWMutex
	settingsCache *Settings
	settingsAt    time.Time
	inited        atomic.Bool

	// initMu serializes Init: the schema bootstrap runs once, but a failure (for
	// example the database not being ready at boot) must stay retryable.
	initMu sync.Mutex
	// writersStarted guards the background goroutines independently from the
	// schema flag, so a retried Init never starts them twice.
	writersStarted atomic.Bool
)

// Init creates the tables and starts the background writers. It is safe to call
// more than once; failures disable only the affected feature and can be retried.
func Init(ctx context.Context, dep dependency.Dep) {
	initMu.Lock()
	defer initMu.Unlock()

	if inited.Load() && writersStarted.Load() {
		return
	}
	if err := EnsureSchema(ctx, dep, dep.Logger()); err != nil {
		dep.Logger().Warning("Failed to initialize short link schema: %s", err)
		return
	}
	// The writers are what turn recorded hits into counters and visit rows, so
	// they must be started exactly once even if Init is retried after a failure.
	if !writersStarted.Load() {
		startHitWriter(dep)
		startVisitWriter(dep)
		startBlockHitWriter(dep)
		writersStarted.Store(true)
	}
}

// Ready reports whether the schema was created successfully.
func Ready() bool {
	return inited.Load()
}

// LoadSettings resolves the module configuration with a short in-process cache:
// the redirect path runs on every anonymous request, and hitting the settings
// table each time would add a query to a hot loop.
func LoadSettings(ctx context.Context, dep dependency.Dep) Settings {
	settingsMu.RLock()
	if settingsCache != nil && time.Since(settingsAt) < settingsCacheTTL {
		cached := *settingsCache
		settingsMu.RUnlock()
		return cached
	}
	settingsMu.RUnlock()

	s := readSettings(ctx, dep)

	settingsMu.Lock()
	settingsCache = &s
	settingsAt = time.Now()
	settingsMu.Unlock()
	return s
}

// InvalidateSettings drops the cache after the admin saves the settings.
func InvalidateSettings() {
	settingsMu.Lock()
	settingsCache = nil
	settingsAt = time.Time{}
	settingsMu.Unlock()
	InvalidateKeywords()
}

func readSettings(ctx context.Context, dep dependency.Dep) Settings {
	client := dep.SettingClient()
	get := func(key, fallback string) string {
		if client == nil {
			return fallback
		}
		value, err := client.Get(ctx, key)
		if err != nil || strings.TrimSpace(value) == "" {
			return fallback
		}
		return value
	}
	atoi := func(key string, fallback, min, max int) int {
		raw, err := strconv.Atoi(strings.TrimSpace(get(key, "")))
		if err != nil {
			return fallback
		}
		if raw < min {
			return min
		}
		if raw > max {
			return max
		}
		return raw
	}

	// The symbol whitelist must accept an empty value: "no punctuation allowed"
	// is a valid choice, while get() would turn it back into the default.
	symbols := normalizeSymbols(defaultSymbols)
	if client != nil {
		if raw, err := client.Get(ctx, SettingSymbols); err == nil {
			symbols = normalizeSymbols(raw)
		}
	}

	s := Settings{
		Enabled:       get(SettingEnabled, "1") == "1",
		Prefix:        NormalizePrefix(get(SettingPrefix, defaultPrefix)),
		AllowCustom:   get(SettingAllowCustom, "1") == "1",
		Domain:        normalizeDomain(get(SettingDomain, "")),
		ForceDownload: get(SettingForceDownload, "0") == "1",
		CollectVisits: get(SettingCollectVisits, "1") == "1",
		ReservedWords: splitWords(get(SettingReservedWords, "")),
		Symbols:       symbols,
		// An empty save is read back as the built-in pitch: the selector always
		// carries a text instead of a blank spot.
		DomainHint: get(SettingDomainHint, defaultDomainHint),
		// Both folder link features default to on: they are opt-in per link,
		// so nothing changes for existing folders until the owner acts.
		FolderLinkPassword: get(SettingFolderLinkPassword, "1") == "1",
		FolderLinkReadme:   get(SettingFolderLinkReadme, "1") == "1",
		// Privacy and feature switches; the defaults keep the historical
		// behaviour (masked IPs, no search, admin blocks on, user blocks off).
		MaskIP:       get(SettingMaskIP, "1") == "1",
		VisitSearch:  get(SettingVisitSearch, "0") == "1",
		BlockAdmin:   get(SettingBlockAdmin, "1") == "1",
		BlockUser:    get(SettingBlockUser, "0") == "1",
		HotlinkUser:  get(SettingHotlinkUser, "0") == "1",
		HotlinkAdmin: get(SettingHotlinkAdmin, "1") == "1",
	}
	s.Length = atoi(SettingLength, defaultLength, minLength, maxLength)
	s.RetentionDays = atoi(SettingVisitRetentionDays, defaultRetentionDays, 31, 365)
	s.UserRateLimit = atoi(SettingRateLimit, defaultUserRateLimit, 0, 1000)
	s.IPRateLimit = atoi(SettingIPRateLimit, defaultIPRateLimit, 0, 100000)
	// The default domain's own slug rules: the custom length may go down to
	// 1 character, independent of the historical random-length bounds.
	s.DefaultMinLength = atoi(SettingDefaultMinLength, minLength, 1, maxSlugLen)
	s.DefaultMaxLength = atoi(SettingDefaultMaxLength, maxSlugLen, 1, maxSlugLen)
	if s.DefaultMaxLength < s.DefaultMinLength {
		s.DefaultMaxLength = s.DefaultMinLength
	}
	w := atoi(SettingDefaultWeight, 0, 0, int(maxDomainWeight))
	s.DefaultWeight = int64(w)
	return s
}

// normalizeDomain keeps the configured short link domain usable: an operator
// that types "s.example.com" gets https, and a bare "//host" does not become a
// protocol-relative URL.
func normalizeDomain(raw string) string {
	d := strings.TrimRight(strings.TrimSpace(raw), "/")
	if d == "" {
		return ""
	}
	if !strings.HasPrefix(d, "http://") && !strings.HasPrefix(d, "https://") {
		d = "https://" + strings.TrimPrefix(d, "//")
	}
	return d
}

// NormalizePrefix lowers and trims the configured path segment.
func NormalizePrefix(raw string) string {
	p := strings.Trim(strings.TrimSpace(raw), "/")
	p = strings.ToLower(p)
	if p == "" {
		return defaultPrefix
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' && r != '_' {
			return defaultPrefix
		}
	}
	if len(p) > 24 {
		p = p[:24]
	}
	return p
}

// ValidatePrefix rejects a prefix that would shadow an existing route.
func ValidatePrefix(raw string) error {
	p := NormalizePrefix(raw)
	if p == "" {
		return fmt.Errorf("prefix cannot be empty")
	}
	if _, reserved := reservedPrefixes[p]; reserved {
		return fmt.Errorf("prefix %q is reserved by the system", p)
	}
	return nil
}

func splitWords(raw string) []string {
	replaced := strings.NewReplacer(",", "\n", "，", "\n", ";", "\n", " ", "\n").Replace(raw)
	var out []string
	for _, line := range strings.Split(replaced, "\n") {
		word := strings.TrimSpace(strings.ToLower(line))
		if word != "" {
			out = append(out, word)
		}
	}
	return out
}

// normalizeSymbols keeps only the punctuation characters the URL path can carry
// safely. Slashes, percent signs, question marks and spaces are never allowed.
func normalizeSymbols(raw string) []string {
	seen := map[rune]struct{}{}
	out := make([]string, 0, len(symbolAlphabet))
	for _, r := range raw {
		if !strings.ContainsRune(symbolAlphabet, r) {
			continue
		}
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		out = append(out, string(r))
	}
	return out
}

// NormalizeSymbolsString filters an arbitrary string down to the punctuation
// characters a slug may contain; used when the admin saves the whitelist.
func NormalizeSymbolsString(raw string) string {
	return strings.Join(normalizeSymbols(raw), "")
}

// MatchPath splits /{prefix}/{slug} for the frontend middleware. It returns
// false for every path that is not an exact two-segment short link.
func MatchPath(path string, prefix string) (slug string, ok bool) {
	slug, sub, ok := MatchPathWithSub(path, prefix)
	if sub != "" {
		return "", false
	}
	return slug, ok
}

// MatchPathWithSub splits /{prefix}/{slug} plus an optional trailing
// /{sub/path} for the frontend middleware. The sub path keeps its escaped
// form: the folder child resolver unescapes each segment itself, mirroring
// the /f/ route. The plain two-segment form still matches with an empty sub
// path, so existing links behave exactly as before.
func MatchPathWithSub(path string, prefix string) (slug, sub string, ok bool) {
	if !strings.HasPrefix(path, "/") {
		return "", "", false
	}
	if prefix == "" {
		prefix = defaultPrefix
	}
	rest := strings.TrimPrefix(path, "/")
	// The first segment must be the configured prefix, with no escaped
	// characters: the prefix is a plain ASCII path segment.
	head := rest
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		head = rest[:i]
	}
	if head != prefix {
		return "", "", false
	}
	after := strings.TrimPrefix(rest, prefix)
	if !strings.HasPrefix(after, "/") {
		return "", "", false
	}
	after = after[1:]
	if after == "" {
		return "", "", false
	}
	slug = after
	if i := strings.IndexByte(after, '/'); i >= 0 {
		slug = after[:i]
		sub = after[i+1:]
	}
	if slug == "" {
		return "", "", false
	}
	return slug, sub, true
}
