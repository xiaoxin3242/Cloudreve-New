package shortlink

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
)

// slugAlphabet omits characters that are easy to confuse when a link is read
// aloud or copied by hand (0/O, 1/l/I).
const slugAlphabet = "23456789abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ"

// builtinReservedWords can never be used as a slug, even when the admin clears
// the custom list: they are either real routes or reserved for future use.
var builtinReservedWords = []string{
	"admin", "api", "f", "s", "d", "dav", "home", "login", "logout", "session",
	"settings", "shop", "shares", "share", "user", "users", "file", "files",
	"static", "assets", "locales", "manifest", "sw", "version", "pdfviewer",
	"index", "robots", "favicon", "workbox", "l",
}

// GenerateSlug returns a random slug of the requested length. The lower bound
// is 1: a dedicated domain may configure 1-character slugs.
func GenerateSlug(length int) (string, error) {
	if length < 1 {
		length = 1
	}
	if length > maxSlugLen {
		length = maxSlugLen
	}
	out := make([]byte, length)
	max := big.NewInt(int64(len(slugAlphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", fmt.Errorf("failed to read random source: %w", err)
		}
		out[i] = slugAlphabet[n.Int64()]
	}
	return string(out), nil
}

// ValidateSlug checks the syntax, the reserved words and the keyword lists
// under the historical module-wide length bounds. Existence is checked
// separately because it needs the database.
func ValidateSlug(ctx context.Context, dep dependency.Dep, slug string, settings Settings) error {
	return validateSlugLimits(ctx, dep, slug, settings, minLength, maxSlugLen)
}

// ValidateSlugLimits is ValidateSlug with caller-chosen length bounds: a
// managed (or the default) domain carries its own min/max, and a dedicated
// domain may allow slugs as short as 1 character.
func ValidateSlugLimits(ctx context.Context, dep dependency.Dep, slug string, settings Settings, minLen, maxLen int) error {
	return validateSlugLimits(ctx, dep, slug, settings, minLen, maxLen)
}

func validateSlugLimits(ctx context.Context, dep dependency.Dep, slug string, settings Settings, minLen, maxLen int) error {
	if len(slug) < minLen || len(slug) > maxLen {
		return fmt.Errorf("slug must be %d-%d characters long", minLen, maxLen)
	}
	symbols := settings.SymbolSet()
	for _, r := range slug {
		if isAlnumRune(r) {
			continue
		}
		if symbols == "" || !strings.ContainsRune(symbols, r) {
			if symbols == "" {
				return fmt.Errorf("slug may only contain letters and digits")
			}
			return fmt.Errorf("slug may only contain letters, digits and %s", symbols)
		}
	}
	// A slug that starts or ends with punctuation (or repeats a dot) is easy to
	// mistype in a chat and can look like a separate path segment.
	if !isAlnumRune(rune(slug[0])) || !isAlnumRune(rune(slug[len(slug)-1])) {
		return fmt.Errorf("slug must start and end with a letter or digit")
	}
	if strings.Contains(slug, "..") {
		return fmt.Errorf("slug cannot contain two dots in a row")
	}

	lower := strings.ToLower(slug)
	for _, word := range builtinReservedWords {
		if lower == word {
			return fmt.Errorf("slug %q is reserved", slug)
		}
	}
	for _, word := range settings.ReservedWords {
		if lower == word {
			return fmt.Errorf("slug %q is reserved", slug)
		}
	}

	keywords := LoadKeywords(ctx, dep)
	for _, word := range keywords.Black {
		if strings.Contains(lower, word) {
			return fmt.Errorf("slug contains a forbidden word")
		}
	}
	if len(keywords.White) > 0 {
		matched := false
		for _, word := range keywords.White {
			if strings.Contains(lower, word) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("slug does not match any allowed keyword")
		}
	}
	return nil
}

// SlugTaken reports whether the slug already exists inside one domain scope,
// case-insensitively: two links that only differ in case look identical in a
// chat message. Different managed domains are independent namespaces, so the
// same custom slug may exist on www.123.com and www.444.com at the same time.
// The default domain is scope 0.
func SlugTaken(ctx context.Context, dep dependency.Dep, slug string, domainID int) (bool, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return false, fmt.Errorf("database driver is unavailable")
	}

	query := rebind(drv.Dialect(), `SELECT COUNT(*) FROM short_links WHERE LOWER(slug) = LOWER(?) AND domain_id = ?`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{slug, domainID}, &rows); err != nil {
		return false, fmt.Errorf("failed to check slug: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return false, nil
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return false, fmt.Errorf("failed to scan slug count: %w", err)
	}
	return count > 0, nil
}

// SlugTakenExcept is SlugTaken for updates: the link being renamed must not
// count as a conflict with itself, otherwise changing only the case of a slug
// would be reported as "already in use".
func SlugTakenExcept(ctx context.Context, dep dependency.Dep, slug string, domainID, excludeID int) (bool, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return false, fmt.Errorf("database driver is unavailable")
	}

	query := rebind(drv.Dialect(), `SELECT COUNT(*) FROM short_links WHERE LOWER(slug) = LOWER(?) AND domain_id = ? AND id <> ?`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{slug, domainID, excludeID}, &rows); err != nil {
		return false, fmt.Errorf("failed to check slug: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return false, nil
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return false, fmt.Errorf("failed to scan slug count: %w", err)
	}
	return count > 0, nil
}

func isASCIISlugWord(word string) bool {
	if word == "" {
		return false
	}
	for _, r := range word {
		if !isAlnumRune(r) {
			return false
		}
	}
	return true
}

func isAlnumRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// truncateRunes cuts a string to at most limit characters. Database column
// widths are counted in characters, so cutting by bytes could split a
// multi-byte rune and make the database reject the whole insert.
func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// ValidateRemark checks the note attached to a link. An empty remark is valid
// and means "no note"; the limit is counted in characters, not bytes.
func ValidateRemark(remark string) error {
	if utf8.RuneCountInString(remark) > maxRemarkLen {
		return fmt.Errorf("remark must be at most %d characters", maxRemarkLen)
	}
	return nil
}

// UniqueSlug returns a random slug that is not used yet inside the given
// domain scope, with the requested random length (<= 0 falls back to the
// global setting). A non-empty whitelist applies to generated slugs as well,
// so one of its words is used as prefix.
func UniqueSlug(ctx context.Context, dep dependency.Dep, settings Settings, domainID int, randomLen int) (string, error) {
	// The generated slug must satisfy the rules of its OWN domain: a dedicated
	// domain with a 1-3 character random length would be rejected forever by
	// the historical module-wide bounds, so both the length and the validation
	// follow domainSlugLimits here.
	minLen, maxLen, domainRandom := domainSlugLimits(ctx, dep, settings, domainID)
	if randomLen <= 0 {
		randomLen = domainRandom
	}
	keywords := LoadKeywords(ctx, dep)
	// Only ASCII words can be used as a prefix: a Chinese keyword would generate
	// a slug that ValidateSlug rejects.
	usableWhitelist := make([]string, 0, len(keywords.White))
	for _, word := range keywords.White {
		if len(word) <= maxSlugLen-1 && isASCIISlugWord(word) {
			usableWhitelist = append(usableWhitelist, word)
		}
	}
	if len(keywords.White) > 0 && len(usableWhitelist) == 0 {
		return "", fmt.Errorf("the whitelist needs at least one word made of letters or digits")
	}

	for attempt := 0; attempt < 8; attempt++ {
		slug, err := GenerateSlug(randomLen)
		if err != nil {
			return "", err
		}
		if len(usableWhitelist) > 0 {
			word := usableWhitelist[attempt%len(usableWhitelist)]
			suffixLen := randomLen - len(word)
			if suffixLen < 1 {
				suffixLen = 1
			}
			if len(word)+suffixLen > maxSlugLen {
				suffixLen = maxSlugLen - len(word)
			}
			if suffixLen < 1 {
				continue
			}
			suffix, err := GenerateSlug(suffixLen)
			if err != nil {
				return "", err
			}
			slug = word + suffix
		}
		if err := validateSlugLimits(ctx, dep, slug, settings, minLen, maxLen); err != nil {
			continue
		}
		taken, err := SlugTaken(ctx, dep, slug, domainID)
		if err != nil {
			return "", err
		}
		if !taken {
			return slug, nil
		}
	}
	return "", fmt.Errorf("failed to allocate a unique slug, please try again")
}

// Keywords is the resolved black/white word lists.
type Keywords struct {
	Black []string
	White []string
}

var (
	keywordsMu    sync.RWMutex
	keywordsCache *Keywords
	keywordsAt    time.Time
)

// LoadKeywords returns the keyword lists with a 30s cache. A nil dependency is
// allowed and yields the cached value (used by validation without a request).
func LoadKeywords(ctx context.Context, dep dependency.Dep) Keywords {
	keywordsMu.RLock()
	if keywordsCache != nil && time.Since(keywordsAt) < settingsCacheTTL {
		cached := *keywordsCache
		keywordsMu.RUnlock()
		return cached
	}
	keywordsMu.RUnlock()

	var res Keywords
	if dep != nil {
		loaded, err := queryKeywords(ctx, dep)
		if err != nil {
			// Never cache a failed read: an empty list would silently switch the
			// blacklist off for a whole TTL. Keep the previous copy instead and
			// retry on the next call.
			keywordsMu.RLock()
			if keywordsCache != nil {
				res = *keywordsCache
			}
			keywordsMu.RUnlock()
			return res
		}
		res = loaded
	}

	keywordsMu.Lock()
	keywordsCache = &res
	keywordsAt = time.Now()
	keywordsMu.Unlock()
	return res
}

// InvalidateKeywords drops the keyword cache after an admin edit.
func InvalidateKeywords() {
	keywordsMu.Lock()
	keywordsCache = nil
	keywordsAt = time.Time{}
	keywordsMu.Unlock()
}

func queryKeywords(ctx context.Context, dep dependency.Dep) (Keywords, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return Keywords{}, fmt.Errorf("database driver is unavailable")
	}
	query := rebind(drv.Dialect(), `SELECT keyword, type FROM short_link_keywords`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{}, &rows); err != nil {
		return Keywords{}, fmt.Errorf("failed to query keywords: %w", err)
	}
	defer rows.Close()

	var res Keywords
	for rows.Next() {
		var word, kind string
		if err := rows.Scan(&word, &kind); err != nil {
			return Keywords{}, fmt.Errorf("failed to scan keyword: %w", err)
		}
		if kind == "white" {
			res.White = append(res.White, word)
		} else {
			res.Black = append(res.Black, word)
		}
	}
	return res, nil
}
