package folderguard

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

// Package folderguard implements the OPTIONAL password protection of folder
// direct link listings. A link without a stored hash is never guarded: the
// feature is opt-in per link, and the admin switch only gates whether users
// may set new passwords, never whether existing ones stay enforced.

const (
	// cookieTTL keeps an unlocked browser session valid for two weeks.
	cookieTTL = 14 * 24 * time.Hour
	// maxFailures / lockTTL throttle brute-force attempts per visitor IP.
	maxFailures = 5
	lockTTL     = 15 * time.Minute
)

// Ensure returns true when the request may proceed: either the link has no
// password, or a valid unlock cookie is present. Otherwise it writes the
// response (the password page, or the redirect after a successful unlock)
// and returns false. Callers answer the visitor only when this returns true.
//
// linkID is the raw direct link id; hash is its bcrypt password hash, empty
// when no password is set.
func Ensure(c *gin.Context, dep dependency.Dep, linkID int, hash string) bool {
	if hash == "" {
		return true
	}

	name := cookieName(dep, linkID)
	if v, err := c.Cookie(name); err == nil && v == derive(hash) {
		return true
	}

	// The visitor submitted a password: verify it, set the unlock cookie on
	// success and bounce back to the original address, or re-render the form
	// with an error.
	if c.Request.Method == http.MethodPost {
		password := c.PostForm("password")
		if !throttle(c.ClientIP()) {
			renderLocked(c, dep)
			return false
		}
		if password != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil {
			resetFailures(c.ClientIP())
			// Secure keeps the token off plain-http hops whenever the request
			// itself came in over TLS.
			c.SetCookie(name, derive(hash), int(cookieTTL.Seconds()), "/", "",
				c.Request.TLS != nil, true)
			c.Header("Cache-Control", "no-store")
			// EscapedPath keeps non-ASCII folder names properly percent-encoded
			// in the Location header.
			c.Redirect(http.StatusSeeOther, c.Request.URL.EscapedPath())
			return false
		}
		recordFailure(c.ClientIP())
		renderForm(c, dep, "密码错误，请重试。 / Incorrect password, please try again.")
		return false
	}

	renderForm(c, dep, "")
	return false
}

// Unlocked reports whether the request carries a valid unlock cookie for
// the given link, without rendering anything. Callers use it to decide
// between "open" and "guarded" presentations (e.g. the download-only scope
// renders the listing but swaps the download links).
func Unlocked(c *gin.Context, dep dependency.Dep, linkID int, hash string) bool {
	if hash == "" {
		return true
	}
	v, err := c.Cookie(cookieName(dep, linkID))
	return err == nil && v == derive(hash)
}

// derive turns the stored bcrypt hash into the cookie value. The hash itself
// is a random salted string, so hashing it again yields a stable token that
// automatically invalidates whenever the password changes.
func derive(hash string) string {
	sum := sha256.Sum256([]byte("cloudreve-folder-link:" + hash))
	return hex.EncodeToString(sum[:])
}

func cookieName(dep dependency.Dep, linkID int) string {
	// The escaped link id keeps the cookie meaningless outside this instance.
	return "fldr_" + hashid.EncodeSourceLinkID(dep.HashIDEncoder(), linkID)
}

// brute-force throttling: a small in-memory per-IP failure counter.
var (
	throttleMu sync.Mutex
	failures   = map[string]*attempt{}
)

type attempt struct {
	count       int
	lastFailure time.Time
}

func throttle(ip string) bool {
	throttleMu.Lock()
	defer throttleMu.Unlock()
	a, ok := failures[ip]
	if !ok {
		return true
	}
	if a.count >= maxFailures && time.Since(a.lastFailure) < lockTTL {
		return false
	}
	// The lock expired or the counter is stale: start over.
	if time.Since(a.lastFailure) >= lockTTL {
		delete(failures, ip)
	}
	return true
}

func recordFailure(ip string) {
	throttleMu.Lock()
	defer throttleMu.Unlock()
	// Lazy cleanup: keep the map bounded by dropping stale entries once it
	// grows past a generous ceiling.
	if len(failures) > 10000 {
		now := time.Now()
		for k, a := range failures {
			if now.Sub(a.lastFailure) >= lockTTL {
				delete(failures, k)
			}
		}
	}
	a, ok := failures[ip]
	if !ok {
		a = &attempt{}
		failures[ip] = a
	}
	a.count++
	a.lastFailure = time.Now()
}

func resetFailures(ip string) {
	throttleMu.Lock()
	defer throttleMu.Unlock()
	delete(failures, ip)
}

func renderLocked(c *gin.Context, dep dependency.Dep) {
	c.Header("Cache-Control", "no-store")
	c.String(http.StatusTooManyRequests, "尝试次数过多，请稍后再试。 / Too many attempts, please try again later.")
}

func renderForm(c *gin.Context, dep dependency.Dep, message string) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusUnauthorized)
	// html/template escapes the value inside the quoted attribute; the
	// escaped PATH form additionally keeps "#" and "?" in file names from
	// truncating the form target.
	_ = passwordTemplate.Execute(c.Writer, map[string]string{
		"Message": message,
		"Action":  c.Request.URL.EscapedPath(),
	})
}
