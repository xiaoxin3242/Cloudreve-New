package controllers

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/explorer"
	"github.com/cloudreve/Cloudreve/v4/service/shortlink"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

const maxBatchIDs = 200

type shortLinkCreateService struct {
	Uri           string `json:"uri"`
	DirectLinkID  string `json:"direct_link_id"`
	Slug          string `json:"slug"`
	Remark        string `json:"remark"`
	ForceDownload *bool  `json:"force_download"`
	// DomainID binds the new link to a managed short link domain; 0 keeps the
	// default domain. Users may only pick enabled domains, admins any domain.
	DomainID int `json:"domain_id"`
	// Optional share guard: an RFC3339 expiry stamp (empty = never expires) and
	// a visit cap (0/negative = unlimited). Both are owner/admin adjustable.
	ExpiresAt string `json:"expires_at"`
	MaxVisits *int64 `json:"max_visits"`
}

// parseExpiry turns an optional RFC3339 stamp into a pointer; an empty string
// clears the expiry. A malformed stamp must not silently become "never".
func parseExpiry(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeParamErr, "invalid expiry time", err)
	}
	return &t, nil
}

// domainPayload is the user-facing shape of a managed domain: just what the
// domain selectors need, sorted by the admin-configured weight (a domain the
// user is explicitly granted sorts first).
type domainPayload struct {
	ID   int    `json:"id"`
	URL  string `json:"url"`
	Note string `json:"note,omitempty"`
	// Weight orders the domain inside the user-facing picker.
	Weight int64 `json:"weight"`
	// Per-domain slug rules; the selector hints follow them.
	MinLength    int `json:"min_length"`
	MaxLength    int `json:"max_length"`
	RandomLength int `json:"random_length"`
}

// domainUserPayload is the search-result shape of the allowed-user picker.
type domainUserPayload struct {
	ID    int64  `json:"id"`
	Nick  string `json:"nick"`
	Email string `json:"email"`
}

// resolveUserDomain validates a domain chosen by a regular user: it must exist,
// be enabled and - when the admin restricted it to specific users - the caller
// must be on that list. The policy endpoint only hides restricted domains in
// the picker, so this server-side check is what actually keeps a hand-crafted
// request from binding a link to a bespoke domain the user may not use.
func resolveUserDomain(c *gin.Context, dep dependency.Dep, domainID int) (int, error) {
	if domainID <= 0 {
		return 0, nil
	}
	d, err := shortlink.DomainByID(c, dep, domainID)
	if err != nil {
		return 0, serializer.NewError(serializer.CodeDBError, "failed to read short link domain", err)
	}
	if d == nil || !d.Enabled {
		return 0, serializer.NewError(serializer.CodeParamErr, "short link domain is not available", nil)
	}
	if user := inventory.UserFromContext(c); user != nil && len(d.AllowedUsers) > 0 && !isAdmin(user) {
		allowed := false
		for _, id := range d.AllowedUsers {
			if int64(user.ID) == id {
				allowed = true
				break
			}
		}
		if !allowed {
			return 0, serializer.NewError(serializer.CodeGroupNotAllowed, "you are not allowed to use this short link domain", nil)
		}
	}
	return domainID, nil
}

// UserShortLinkPolicy describes the slug and remark rules for the create/edit
// dialogs, so the hint always matches the server configuration.
func UserShortLinkPolicy(c *gin.Context) {
	dep := dependency.FromContext(c)
	s := shortlink.LoadSettings(c, dep)
	user := inventory.UserFromContext(c)
	var userID int64
	if user != nil {
		userID = int64(user.ID)
	}
	domains, err := shortlink.EnabledDomainsForUser(c, dep, userID)
	if err != nil {
		// The dialogs still work with the default domain; an unreadable domain
		// table must not take the whole policy down.
		domains = []*shortlink.Domain{}
	}
	payload := make([]domainPayload, 0, len(domains))
	for _, d := range domains {
		payload = append(payload, domainPayload{
			ID: d.ID, URL: d.URL, Note: d.Note, Weight: d.Weight,
			MinLength:    d.MinLength,
			MaxLength:    d.MaxLength,
			RandomLength: d.RandomLength,
		})
	}
	c.JSON(200, serializer.Response{Data: struct {
		Enabled       bool            `json:"enabled"`
		AllowCustom   bool            `json:"allow_custom"`
		Symbols       string          `json:"symbols"`
		MinLength     int             `json:"min_length"`
		MaxLength     int             `json:"max_length"`
		RemarkMax     int             `json:"remark_max"`
		ForceDownload bool            `json:"force_download"`
		Domains       []domainPayload `json:"domains"`
		DomainHint    string          `json:"domain_hint"`
		Prefix        string          `json:"prefix"`
		BaseDomain    string          `json:"base_domain"`
		// The default domain carries its own rules: length bounds for custom
		// slugs, the random length and the picker weight.
		DefaultDomain struct {
			MinLength    int   `json:"min_length"`
			MaxLength    int   `json:"max_length"`
			RandomLength int   `json:"random_length"`
			Weight       int64 `json:"weight"`
		} `json:"default_domain"`
		MaskIP       bool `json:"mask_ip"`
		VisitSearch  bool `json:"visit_search"`
		BlockAdmin   bool `json:"block_admin"`
		BlockUser    bool `json:"block_user"`
		HotlinkUser  bool `json:"hotlink_user"`
		HotlinkAdmin bool `json:"hotlink_admin"`
		// Optional folder direct link features: the dialogs hide the
		// controls when the admin switched them off.
		FolderLinkPassword bool `json:"folder_link_password"`
	}{s.Enabled && shortlink.Ready(), s.AllowCustom, s.SymbolSet(), shortlink.SlugMinLen, shortlink.SlugMaxLen, shortlink.RemarkMaxLen, s.ForceDownload, payload, s.DomainHint,
		s.Prefix, shortlink.DomainBase(c, dep, s, dep.SettingProvider().SiteURL(c).String(), 0),
		struct {
			MinLength    int   `json:"min_length"`
			MaxLength    int   `json:"max_length"`
			RandomLength int   `json:"random_length"`
			Weight       int64 `json:"weight"`
		}{s.DefaultMinLength, s.DefaultMaxLength, s.Length, s.DefaultWeight},
		s.MaskIP, s.VisitSearch, s.BlockAdmin, s.BlockUser, s.HotlinkUser, s.HotlinkAdmin, s.FolderLinkPassword}})
}

// UserCreateShortLink creates a short link for one of the current user's files.
func UserCreateShortLink(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}

	var s shortLinkCreateService
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}

	settings := shortlink.LoadSettings(c, dep)
	if !settings.Enabled || !shortlink.Ready() {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "short link is disabled", nil)))
		return
	}
	if !shortlink.AllowUserRequest(user.ID, settings.UserRateLimit) {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "too many requests, please retry later", nil)))
		return
	}

	siteBase := dep.SettingProvider().SiteURL(c).String()
	directLinkID, fileName, err := resolveOwnedDirectLink(c, dep, user, s)
	if err != nil {
		c.JSON(200, serializer.Err(c, err))
		return
	}

	// A missing force_download keeps the configured default; an explicit value from
	// the dialog always wins, so the user can turn the default off for one link.
	forceDownload := settings.ForceDownload
	if s.ForceDownload != nil {
		forceDownload = *s.ForceDownload
	}

	remark := strings.TrimSpace(s.Remark)
	if err := shortlink.ValidateRemark(remark); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}

	domainID, dErr := resolveUserDomain(c, dep, s.DomainID)
	if dErr != nil {
		c.JSON(200, serializer.Err(c, dErr))
		return
	}

	expiresAt, pErr := parseExpiry(s.ExpiresAt)
	if pErr != nil {
		c.JSON(200, serializer.Err(c, pErr))
		return
	}
	maxVisits := int64(0)
	if s.MaxVisits != nil && *s.MaxVisits > 0 {
		maxVisits = *s.MaxVisits
	}

	// Reuse only an automatic creation: an explicit slug is a deliberate request
	// for that exact code, so returning an older link would silently ignore it.
	if strings.TrimSpace(s.Slug) == "" {
		if existing, _ := shortlink.FindExisting(c, dep, directLinkID, user.ID, domainID, forceDownload, remark, siteBase); existing != nil {
			c.JSON(200, serializer.Response{Data: existing})
			return
		}
	}

	fileID, ownerID := directLinkMeta(c, dep, directLinkID)
	if ownerID == 0 {
		ownerID = user.ID
	}

	link, err := shortlink.Create(c, dep, shortlink.CreateInput{
		Slug:          s.Slug,
		DirectLinkID:  directLinkID,
		FileID:        fileID,
		FileName:      fileName,
		OwnerID:       ownerID,
		CreatedBy:     user.ID,
		Remark:        remark,
		ForceDownload: forceDownload,
		DomainID:      domainID,
		ExpiresAt:     expiresAt,
		MaxVisits:     maxVisits,
	}, settings, siteBase)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}
	c.JSON(200, serializer.Response{Data: link})
}

// UserListShortLinks returns the current user's short links for one file.
func UserListShortLinks(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}

	uri := strings.TrimSpace(c.Query("uri"))
	if uri == "" {
		c.JSON(200, serializer.Response{Data: []*shortlink.Link{}})
		return
	}

	siteBase := dep.SettingProvider().SiteURL(c).String()
	directLinkID, _, err := resolveOwnedDirectLink(c, dep, user, shortLinkCreateService{Uri: uri})
	if err != nil {
		// No direct link exists yet: the file simply has no short links.
		c.JSON(200, serializer.Response{Data: []*shortlink.Link{}})
		return
	}

	items, err := shortlink.FindByDirectLink(c, dep, directLinkID, user.ID, siteBase)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list short links", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: items})
}

// UserDeleteShortLink removes a short link created by the current user.
func UserDeleteShortLink(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}

	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	link, err := shortlink.Get(c, dep, id, "")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if link == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}
	if link.CreatedBy != user.ID && !canAccessFile(user, link.OwnerID) {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}
	if _, err := shortlink.Delete(c, dep, []int{id}); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to delete short link", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: nil})
}

// UserShortLinkStats returns the visit statistics of one of the user's links.
func UserShortLinkStats(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}

	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	link, err := shortlink.Get(c, dep, id, "")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if link == nil || (link.CreatedBy != user.ID && !canAccessFile(user, link.OwnerID)) {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}

	res, err := shortlink.LinkStatsFor(c, dep, id, c.Query("range"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to aggregate visits", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: res})
}

// UserListMyShortLinks returns every short link owned by the current user.
func UserListMyShortLinks(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}

	// Newest first by default: a link that was just created has no hits yet, so
	// the global default (most visited) would hide it behind older links.
	orderBy := strings.TrimSpace(c.Query("order_by"))
	if orderBy == "" {
		orderBy = "created_at"
	}

	f := shortlink.Filter{
		Keyword:        strings.TrimSpace(c.Query("keyword")),
		Status:         strings.TrimSpace(c.Query("status")),
		OrderBy:        orderBy,
		OrderDirection: strings.TrimSpace(c.Query("order_direction")),
		Page:           queryInt(c, "page", 1),
		PageSize:       queryInt(c, "page_size", 20),
		// "My short links" means the links this user created; owner_id is the
		// owner of the target file, which may be somebody else.
		CreatedBy:  user.ID,
		VisitRange: strings.TrimSpace(c.Query("visit_range")),
	}

	res, err := shortlink.List(c, dep, f, dep.SettingProvider().SiteURL(c).String())
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list short links", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: res})
}

// UserUpdateShortLink edits one of the current user's short links: rename it,
// switch it on or off, toggle force-download, or point it at another file.
func UserUpdateShortLink(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}

	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}

	link, err := shortlink.Get(c, dep, id, "")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if link == nil || (link.CreatedBy != user.ID && !canAccessFile(user, link.OwnerID)) {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}

	var s struct {
		Slug          *string `json:"slug"`
		Enabled       *bool   `json:"enabled"`
		ForceDownload *bool   `json:"force_download"`
		Uri           *string `json:"uri"`
		Remark        *string `json:"remark"`
		DomainID      *int    `json:"domain_id"`
		// ExpiresAt nil = leave unchanged, "" = clear; MaxVisits nil = leave
		// unchanged, 0/negative = unlimited.
		ExpiresAt *string `json:"expires_at"`
		MaxVisits *int64  `json:"max_visits"`
		// Hotlink guard: nil = leave unchanged, "" = off; domains are one host
		// per line.
		HotlinkMode       *string `json:"hotlink_mode"`
		HotlinkDomains    *string `json:"hotlink_domains"`
		HotlinkAllowEmpty *bool   `json:"hotlink_allow_empty"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}

	settings := shortlink.LoadSettings(c, dep)
	if s.HotlinkMode != nil && !settings.HotlinkUser && !isAdmin(user) {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the hotlink feature is disabled", nil)))
		return
	}

	// Resolve and validate everything before the first write. These writes are
	// separate statements, so the most likely failure (an unreachable target
	// file or an invalid keyword) must not leave a half-applied edit behind.
	var targetDirectLinkID, targetFileID, targetOwnerID int
	var targetFileName string
	if s.Uri != nil {
		uri := strings.TrimSpace(*s.Uri)
		if uri == "" {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "target file is required", nil)))
			return
		}
		directLinkID, fileName, err := resolveOwnedDirectLink(c, dep, user, shortLinkCreateService{Uri: uri})
		if err != nil {
			c.JSON(200, serializer.Err(c, err))
			return
		}
		targetDirectLinkID, targetFileName = directLinkID, fileName
		targetFileID, targetOwnerID = directLinkMeta(c, dep, directLinkID)
	}
	// Binding comes first: the slug length rules follow the TARGET domain, so
	// a rename submitted together with a rebind must be validated against the
	// new domain's min/max (a dedicated domain may allow 1-character slugs).
	targetDomainID := link.DomainID
	if s.DomainID != nil {
		domainID, dErr := resolveUserDomain(c, dep, *s.DomainID)
		if dErr != nil {
			c.JSON(200, serializer.Err(c, dErr))
			return
		}
		targetDomainID = domainID
	}
	if s.Slug != nil {
		if !settings.AllowCustom {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "custom keywords are disabled", nil)))
			return
		}
		trimmed := strings.TrimSpace(*s.Slug)
		// The length rules follow the target domain (defaults when unbinding).
		minLen, maxLen, _ := shortlink.SlugLimitsForDomain(c, dep, settings, targetDomainID)
		if err := shortlink.ValidateSlugLimits(c, dep, trimmed, settings, minLen, maxLen); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
		if trimmed != link.Slug || targetDomainID != link.DomainID {
			// Uniqueness is scoped to the link's target domain.
			taken, err := shortlink.SlugTakenExcept(c, dep, trimmed, targetDomainID, id)
			if err != nil {
				c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to check the keyword", err)))
				return
			}
			if taken {
				c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "the keyword is already in use", nil)))
				return
			}
		}
	}
	if s.Enabled != nil && *s.Enabled && link.Invalidated && targetDirectLinkID == 0 {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr,
			"this short link has no target file, pick a new file first", nil)))
		return
	}
	if s.Remark != nil {
		if err := shortlink.ValidateRemark(strings.TrimSpace(*s.Remark)); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
	}

	// The rebind runs BEFORE the rename: renaming first would write the new
	// slug under the OLD domain, where it may collide with another link's
	// (slug, domain_id) unique index - a raw 500 instead of a friendly error.
	// SetDomain rejects a colliding binding up front, and UpdateSlug afterwards
	// validates the slug against the very domain it just landed on.
	if s.DomainID != nil {
		if _, err := shortlink.SetDomain(c, dep, []int{id}, targetDomainID); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.Slug != nil {
		if err := shortlink.UpdateSlug(c, dep, id, strings.TrimSpace(*s.Slug), settings, targetDomainID); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
	}
	if s.ForceDownload != nil {
		if err := shortlink.SetForceDownload(c, dep, id, *s.ForceDownload); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if targetDirectLinkID > 0 {
		// Picking a new target is what restores a dead link; a live link keeps its
		// current on/off state, so fixing the target of a link the user disabled on
		// purpose does not switch it back on behind their back.
		if err := shortlink.ReplaceTarget(c, dep, id, targetDirectLinkID, targetFileID, targetOwnerID, targetFileName, link.Invalidated); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	// Replacing the target re-enables the link; an explicit enabled value from
	// the same request must win, so it is applied last.
	if s.Enabled != nil {
		if _, err := shortlink.SetEnabled(c, dep, []int{id}, *s.Enabled); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.Remark != nil {
		if err := shortlink.SetRemark(c, dep, id, strings.TrimSpace(*s.Remark)); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.ExpiresAt != nil || s.MaxVisits != nil {
		// Only the provided side changes; the other keeps its stored value.
		expiresAt := link.ExpiresAt
		if s.ExpiresAt != nil {
			var pErr error
			expiresAt, pErr = parseExpiry(*s.ExpiresAt)
			if pErr != nil {
				c.JSON(200, serializer.Err(c, pErr))
				return
			}
		}
		maxVisits := link.MaxVisits
		if s.MaxVisits != nil && *s.MaxVisits > 0 {
			maxVisits = *s.MaxVisits
		}
		if s.MaxVisits != nil && *s.MaxVisits <= 0 {
			maxVisits = 0
		}
		if err := shortlink.SetLinkLimits(c, dep, id, expiresAt, maxVisits); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.HotlinkMode != nil {
		domains := ""
		if s.HotlinkDomains != nil {
			domains = *s.HotlinkDomains
		}
		allowEmpty := link.HotlinkAllowEmpty
		if s.HotlinkAllowEmpty != nil {
			allowEmpty = *s.HotlinkAllowEmpty
		}
		if err := shortlink.SetHotlink(c, dep, id, *s.HotlinkMode, domains, allowEmpty); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
	}

	updated, err := shortlink.Get(c, dep, id, dep.SettingProvider().SiteURL(c).String())
	if err != nil || updated == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to reload short link", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: updated})
}

// AdminShortLinkList returns the paginated management list.
func AdminShortLinkList(c *gin.Context) {
	dep := dependency.FromContext(c)
	siteBase := dep.SettingProvider().SiteURL(c).String()

	res, err := shortlink.List(c, dep, buildAdminFilter(c, dep), siteBase)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list short links", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: res})
}

// buildAdminFilter parses the query shared by the list and the export.
func buildAdminFilter(c *gin.Context, dep dependency.Dep) shortlink.Filter {
	f := shortlink.Filter{
		Keyword:        strings.TrimSpace(c.Query("keyword")),
		Status:         strings.TrimSpace(c.Query("status")),
		OrderBy:        strings.TrimSpace(c.Query("order_by")),
		OrderDirection: strings.TrimSpace(c.Query("order_direction")),
		Page:           queryInt(c, "page", 1),
		PageSize:       queryInt(c, "page_size", 20),
		FileID:         queryInt(c, "file_id", 0),
		VisitRange:     strings.TrimSpace(c.Query("visit_range")),
	}
	if owner := strings.TrimSpace(c.Query("owner")); owner != "" {
		if decoded, err := dep.HashIDEncoder().Decode(owner, hashid.UserID); err == nil {
			f.OwnerID = decoded
		} else if numeric, err := strconv.Atoi(owner); err == nil {
			f.OwnerID = numeric
		}
	}
	f.Since = queryTime(c, "since")
	f.Until = queryTime(c, "until")
	return f
}

// AdminShortLinkExport downloads the filtered list as JSON or CSV.
func AdminShortLinkExport(c *gin.Context) {
	dep := dependency.FromContext(c)
	siteBase := dep.SettingProvider().SiteURL(c).String()

	f := buildAdminFilter(c, dep)
	items, err := shortlink.ExportList(c, dep, f, siteBase, 10000)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to export short links", err)))
		return
	}

	if strings.EqualFold(c.DefaultQuery("format", "json"), "csv") {
		writeShortLinkCSV(c, items, strings.TrimSpace(f.VisitRange) != "")
		return
	}
	jsonDownload(c, "shortlinks.json", items)
}

// writeShortLinkCSV renders the export. withWindow adds the window counters:
// the list request has already attached them when a visit_range was given,
// and dropping them from the file would make the export disagree with the list.
func writeShortLinkCSV(c *gin.Context, items []*shortlink.Link, withWindow bool) {
	var buf bytes.Buffer
	// The BOM keeps Excel from mangling Chinese file names.
	buf.WriteString("\xEF\xBB\xBF")

	writer := csv.NewWriter(&buf)
	header := []string{
		"slug", "url", "direct_link_url", "file_name", "remark", "owner", "enabled", "invalidated",
		"hits", "created_at", "last_access_at", "last_ip",
	}
	if withWindow {
		header = append(header, "visits_window", "file_size", "estimated_traffic")
	}
	_ = writer.Write(header)
	for _, item := range items {
		owner := item.OwnerNick
		if owner == "" {
			owner = item.OwnerEmail
		}
		lastAccess := ""
		if item.LastAccessAt != nil {
			lastAccess = item.LastAccessAt.Format(time.RFC3339)
		}
		fileName := item.FileNameLive
		if fileName == "" {
			fileName = item.FileName
		}
		row := []string{
			csvSafe(item.Slug), csvSafe(item.URL), csvSafe(item.DirectLinkURL), csvSafe(fileName),
			csvSafe(item.Remark), csvSafe(owner),
			strconv.FormatBool(item.Enabled), strconv.FormatBool(item.Invalidated),
			strconv.FormatInt(item.Hits, 10), item.CreatedAt.Format(time.RFC3339),
			lastAccess, csvSafe(item.LastIP),
		}
		if withWindow {
			row = append(row,
				strconv.FormatInt(item.VisitsWindow, 10),
				strconv.FormatInt(item.FileSize, 10),
				strconv.FormatInt(item.EstimatedTraffic, 10),
			)
		}
		_ = writer.Write(row)
	}
	writer.Flush()

	c.Header("Content-Disposition", `attachment; filename="shortlinks.csv"`)
	c.Data(200, "text/csv; charset=utf-8", buf.Bytes())
}

// csvSafe prevents spreadsheet formula injection: a cell starting with =, +, -,
// @, tab or CR is executed as a formula by Excel and Sheets.
func csvSafe(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	return value
}

// AdminShortLinkStats returns the counters used by the page header.
func AdminShortLinkStats(c *gin.Context) {
	dep := dependency.FromContext(c)
	siteBase := dep.SettingProvider().SiteURL(c).String()
	res, err := shortlink.Stats(c, dep, siteBase)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to aggregate short links", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: res})
}

// AdminShortLinkGet returns one short link.
func AdminShortLinkGet(c *gin.Context) {
	dep := dependency.FromContext(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	link, err := shortlink.Get(c, dep, id, dep.SettingProvider().SiteURL(c).String())
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if link == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}
	c.JSON(200, serializer.Response{Data: link})
}

// AdminShortLinkStatsOfLink returns the visit statistics of one link.
func AdminShortLinkStatsOfLink(c *gin.Context) {
	dep := dependency.FromContext(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	link, err := shortlink.Get(c, dep, id, "")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if link == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}
	res, err := shortlink.LinkStatsFor(c, dep, id, c.Query("range"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to aggregate visits", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: res})
}

// AdminShortLinkCreate creates a short link for any direct link.
func AdminShortLinkCreate(c *gin.Context) {
	dep := dependency.FromContext(c)
	admin := inventory.UserFromContext(c)

	var s shortLinkCreateService
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}

	settings := shortlink.LoadSettings(c, dep)
	// Admins may always choose a custom keyword, even when the option is off for
	// regular users.
	settings.AllowCustom = true
	if !shortlink.Ready() {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "short link schema is not ready", nil)))
		return
	}
	directLinkID, fileName, err := resolveDirectLinkByID(c, dep, s.DirectLinkID)
	if err != nil {
		c.JSON(200, serializer.Err(c, err))
		return
	}

	ownerID, fileID := 0, 0
	dlCtx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
	if dl, dlErr := dep.DirectLinkClient().GetByID(dlCtx, directLinkID); dlErr == nil && dl != nil {
		fileID = dl.FileID
		if dl.Edges.File != nil {
			ownerID = dl.Edges.File.OwnerID
		}
	}
	siteBase := dep.SettingProvider().SiteURL(c).String()
	createdBy := 0
	if admin != nil {
		createdBy = admin.ID
	}

	forceDownload := settings.ForceDownload
	if s.ForceDownload != nil {
		forceDownload = *s.ForceDownload
	}

	remark := strings.TrimSpace(s.Remark)
	if err := shortlink.ValidateRemark(remark); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}

	domainID := s.DomainID
	if domainID > 0 {
		if d, dErr := shortlink.DomainByID(c, dep, domainID); dErr != nil || d == nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "short link domain not found", dErr)))
			return
		}
	}

	expiresAt, pErr := parseExpiry(s.ExpiresAt)
	if pErr != nil {
		c.JSON(200, serializer.Err(c, pErr))
		return
	}
	maxVisits := int64(0)
	if s.MaxVisits != nil && *s.MaxVisits > 0 {
		maxVisits = *s.MaxVisits
	}

	link, err := shortlink.Create(c, dep, shortlink.CreateInput{
		Slug:          s.Slug,
		DirectLinkID:  directLinkID,
		FileID:        fileID,
		FileName:      fileName,
		OwnerID:       ownerID,
		CreatedBy:     createdBy,
		Remark:        remark,
		ForceDownload: forceDownload,
		DomainID:      domainID,
		ExpiresAt:     expiresAt,
		MaxVisits:     maxVisits,
	}, settings, siteBase)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}
	c.JSON(200, serializer.Response{Data: link})
}

// AdminShortLinkUserSearch searches users by nick or email for the domain
// allowed-user picker. The two field filters run separately and merge: an
// AND would only find users matching the keyword in both fields. Numeric ids
// are returned because the allowed-user list stores them directly.
func AdminShortLinkUserSearch(c *gin.Context) {
	dep := dependency.FromContext(c)
	keyword := strings.TrimSpace(c.Query("keyword"))
	if len([]rune(keyword)) < 2 {
		c.JSON(200, serializer.Response{Data: []domainUserPayload{}})
		return
	}

	userClient := dep.UserClient()
	seen := map[int]struct{}{}
	out := make([]domainUserPayload, 0, 10)
	for _, field := range []string{"nick", "email"} {
		params := &inventory.ListUserParameters{
			PaginationArgs: &inventory.PaginationArgs{Page: 0, PageSize: 10, OrderBy: "id", Order: "asc"},
		}
		switch field {
		case "nick":
			params.Nick = keyword
		case "email":
			params.Email = keyword
		}
		res, err := userClient.ListUsers(c, params)
		if err != nil {
			continue
		}
		for _, user := range res.Users {
			if _, dup := seen[user.ID]; dup {
				continue
			}
			seen[user.ID] = struct{}{}
			out = append(out, domainUserPayload{ID: int64(user.ID), Nick: user.Nick, Email: user.Email})
		}
	}
	c.JSON(200, serializer.Response{Data: out})
}

// AdminShortLinkDomains lists the managed short link domains.
func AdminShortLinkDomains(c *gin.Context) {
	dep := dependency.FromContext(c)
	// The admin view resolves nick/email for the allowed users; the redirect
	// path keeps using the unenriched list.
	domains, err := shortlink.ListDomainsWithDetails(c, dep)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
		return
	}
	c.JSON(200, serializer.Response{Data: domains})
}

// AdminShortLinkDomainSave creates or updates one managed domain.
func AdminShortLinkDomainSave(c *gin.Context) {
	dep := dependency.FromContext(c)

	var s struct {
		ID           int     `json:"id"`
		URL          string  `json:"url"`
		Note         string  `json:"note"`
		Enabled      *bool   `json:"enabled"`
		Weight       *int64  `json:"weight"`
		FallbackURL  string  `json:"fallback_url"`
		AllowedUsers []int64 `json:"allowed_users"`
		// Per-domain slug rules; 0 = follow the module defaults.
		MinLength    *int `json:"min_length"`
		MaxLength    *int `json:"max_length"`
		RandomLength *int `json:"random_length"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}

	enabled := true
	if s.Enabled != nil {
		enabled = *s.Enabled
	}
	var weight int64
	if s.Weight != nil {
		weight = *s.Weight
	}

	domain, err := shortlink.SaveDomain(c, dep, shortlink.DomainInput{
		ID:           s.ID,
		URL:          s.URL,
		Note:         s.Note,
		Enabled:      enabled,
		Weight:       weight,
		FallbackURL:  s.FallbackURL,
		AllowedUsers: s.AllowedUsers,
		MinLength:    derefInt(s.MinLength),
		MaxLength:    derefInt(s.MaxLength),
		RandomLength: derefInt(s.RandomLength),
	})
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}
	c.JSON(200, serializer.Response{Data: domain})
}

// AdminShortLinkDomainDelete removes managed domains and unbinds their links.
func AdminShortLinkDomainDelete(c *gin.Context) {
	dep := dependency.FromContext(c)

	var s struct {
		IDs []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	if len(s.IDs) > maxBatchIDs {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "too many domains in one request", nil)))
		return
	}

	affected, err := shortlink.DeleteDomains(c, dep, s.IDs)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// AdminShortLinkUpdate renames a short link or toggles its download mode.
func AdminShortLinkUpdate(c *gin.Context) {
	dep := dependency.FromContext(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}

	var s struct {
		Slug          *string `json:"slug"`
		ForceDownload *bool   `json:"force_download"`
		Remark        *string `json:"remark"`
		Uri           *string `json:"uri"`
		DomainID      *int    `json:"domain_id"`
		// Same semantics as the user update: nil leaves the value untouched.
		ExpiresAt *string `json:"expires_at"`
		MaxVisits *int64  `json:"max_visits"`
		// Hotlink guard, same semantics; the admin can manage it on any link
		// when the switch allows, otherwise only on their own links.
		HotlinkMode       *string `json:"hotlink_mode"`
		HotlinkDomains    *string `json:"hotlink_domains"`
		HotlinkAllowEmpty *bool   `json:"hotlink_allow_empty"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}

	settings := shortlink.LoadSettings(c, dep)
	// Admins may always choose a custom keyword, even when the option is off for
	// regular users.
	settings.AllowCustom = true
	// The stored row backs the "leave unchanged" semantics of the limit fields
	// and the was-invalidated flag of a target replacement.
	current, err := shortlink.Get(c, dep, id, "")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if current == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}
	if s.Uri != nil {
		uri := strings.TrimSpace(*s.Uri)
		if uri == "" {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "target file is required", nil)))
			return
		}
		directLinkID, fileName, err := resolveAdminDirectLink(c, dep, uri)
		if err != nil {
			c.JSON(200, serializer.Err(c, err))
			return
		}
		fileID, ownerID := directLinkMeta(c, dep, directLinkID)
		// Only a link whose previous target disappeared is switched back on; a
		// link the admin disabled on purpose must stay off after the change.
		if err := shortlink.ReplaceTarget(c, dep, id, directLinkID, fileID, ownerID, fileName, current.Invalidated); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	// The rebind runs BEFORE the rename, mirroring the user update: the slug
	// length rules follow the target domain, and renaming first could collide
	// with the (slug, domain_id) unique index of the old scope.
	targetDomainID := current.DomainID
	if s.DomainID != nil {
		// Admins may bind a link to any managed domain, even a disabled one:
		// the binding survives until the domain is deleted.
		targetDomainID = *s.DomainID
		if _, err := shortlink.SetDomain(c, dep, []int{id}, targetDomainID); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.Slug != nil {
		// The rename lands on the target binding, so the length rules follow it.
		if err := shortlink.UpdateSlug(c, dep, id, *s.Slug, settings, targetDomainID); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
	}
	if s.ForceDownload != nil {
		if err := shortlink.SetForceDownload(c, dep, id, *s.ForceDownload); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.Remark != nil {
		remark := strings.TrimSpace(*s.Remark)
		if err := shortlink.ValidateRemark(remark); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
		if err := shortlink.SetRemark(c, dep, id, remark); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.DomainID != nil {
		// Admins may bind a link to any managed domain, even a disabled one:
		// the binding survives until the domain is deleted.
		if _, err := shortlink.SetDomain(c, dep, []int{id}, *s.DomainID); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.ExpiresAt != nil || s.MaxVisits != nil {
		// Only the provided side changes; the other keeps its stored value.
		expiresAt := current.ExpiresAt
		if s.ExpiresAt != nil {
			var pErr error
			expiresAt, pErr = parseExpiry(*s.ExpiresAt)
			if pErr != nil {
				c.JSON(200, serializer.Err(c, pErr))
				return
			}
		}
		maxVisits := current.MaxVisits
		if s.MaxVisits != nil && *s.MaxVisits > 0 {
			maxVisits = *s.MaxVisits
		}
		if s.MaxVisits != nil && *s.MaxVisits <= 0 {
			maxVisits = 0
		}
		if err := shortlink.SetLinkLimits(c, dep, id, expiresAt, maxVisits); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
			return
		}
	}
	if s.HotlinkMode != nil {
		// hotlink_admin governs links the admin did not create themselves.
		if !settings.HotlinkAdmin && current.CreatedBy != adminCallerID(c) {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the hotlink feature is disabled", nil)))
			return
		}
		domains := ""
		if s.HotlinkDomains != nil {
			domains = *s.HotlinkDomains
		}
		allowEmpty := current.HotlinkAllowEmpty
		if s.HotlinkAllowEmpty != nil {
			allowEmpty = *s.HotlinkAllowEmpty
		}
		if err := shortlink.SetHotlink(c, dep, id, *s.HotlinkMode, domains, allowEmpty); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
	}

	link, err := shortlink.Get(c, dep, id, dep.SettingProvider().SiteURL(c).String())
	if err != nil || link == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to reload short link", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: link})
}

// AdminShortLinkStatus enables or disables one link.
func AdminShortLinkStatus(c *gin.Context) {
	dep := dependency.FromContext(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}

	var s struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	if s.Enabled == nil {
		// An empty body must not read as "disable": that would switch a healthy
		// link off on a malformed request.
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "enabled is required", nil)))
		return
	}
	enabled := *s.Enabled
	link, err := shortlink.Get(c, dep, id, "")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if link == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}
	// Checked up front instead of through the affected count: MySQL reports zero
	// affected rows when the value does not change, which would misreport a
	// repeated enable as a missing target.
	if enabled && link.Invalidated {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr,
			"the target of this short link no longer exists, it cannot be enabled", nil)))
		return
	}
	if _, err := shortlink.SetEnabled(c, dep, []int{id}, enabled); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to update short link", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: nil})
}

// AdminShortLinkBatch applies one action to many links at once.
func AdminShortLinkBatch(c *gin.Context) {
	dep := dependency.FromContext(c)

	var s struct {
		IDs      []int  `json:"ids"`
		Action   string `json:"action"`
		DomainID int    `json:"domain_id"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	if len(s.IDs) > maxBatchIDs {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "too many links in one request", nil)))
		return
	}

	var affected int64
	var err error
	switch s.Action {
	case "enable":
		affected, err = shortlink.SetEnabled(c, dep, s.IDs, true)
	case "disable":
		affected, err = shortlink.SetEnabled(c, dep, s.IDs, false)
	case "delete":
		affected, err = shortlink.Delete(c, dep, s.IDs)
	case "blacklist":
		affected, err = blacklistLinks(c, dep, s.IDs)
	case "delete_invalid":
		affected, err = shortlink.DeleteInvalid(c, dep)
	case "enable_all":
		affected, err = setAllEnabled(c, dep, true)
	case "disable_all":
		affected, err = setAllEnabled(c, dep, false)
	case "set_domain":
		affected, err = shortlink.SetDomain(c, dep, s.IDs, s.DomainID)
	default:
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "unknown action", nil)))
		return
	}
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, err.Error(), err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// resolveAdminDirectLink turns an admin supplied file URI into a direct link
// id. Admins may target any file, so there is no ownership check here.
func resolveAdminDirectLink(c *gin.Context, dep dependency.Dep, uri string) (int, string, error) {
	res, err := (&explorer.GetDirectLinkService{Uris: []string{uri}}).Get(c)
	if err != nil || len(res) == 0 {
		return 0, "", serializer.NewError(serializer.CodeParamErr, "failed to get the direct link", err)
	}
	hashID, name, ok := parseDirectLinkURL(res[0].Link)
	if !ok {
		return 0, "", serializer.NewError(serializer.CodeParamErr,
			"this direct link points at the storage provider directly; enable redirected source in the group settings first", nil)
	}
	id, decodeErr := dep.HashIDEncoder().Decode(hashID, hashid.SourceLinkID)
	if decodeErr != nil {
		return 0, "", serializer.NewError(serializer.CodeParamErr, "invalid direct link", decodeErr)
	}
	return id, name, nil
}

// visitSearchKeyword honours the visit search switch: an empty result keeps
// the query unfiltered when the feature is off.
func visitSearchKeyword(c *gin.Context, settings shortlink.Settings) string {
	if !settings.VisitSearch {
		return ""
	}
	return strings.TrimSpace(c.Query("keyword"))
}

// UserShortLinkVisits returns the visit history of one of the user's links.
func UserShortLinkVisits(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	link, err := shortlink.Get(c, dep, id, "")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to read short link", err)))
		return
	}
	if link == nil || (link.CreatedBy != user.ID && !canAccessFile(user, link.OwnerID)) {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "short link not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	res, err := shortlink.ListVisits(c, dep, shortlink.VisitFilter{
		LinkID:   id,
		Since:    queryTime(c, "since"),
		Until:    queryTime(c, "until"),
		Page:     queryInt(c, "page", 1),
		PageSize: queryInt(c, "page_size", 20),
		Keyword:  visitSearchKeyword(c, settings),
	})
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list visits", err)))
		return
	}
	// The full IP is stored on purpose; user-facing output masks it only when
	// the privacy switch asks for it. The admin endpoint below never masks.
	if settings.MaskIP {
		for _, v := range res.Items {
			v.IP = shortlink.MaskIPString(v.IP)
		}
	}
	c.JSON(200, serializer.Response{Data: res})
}

func resolveOwnedDirectLink(c *gin.Context, dep dependency.Dep, user *entUser, s shortLinkCreateService) (int, string, error) {
	if strings.TrimSpace(s.DirectLinkID) != "" {
		id, name, err := resolveDirectLinkByID(c, dep, s.DirectLinkID)
		if err != nil {
			return 0, "", err
		}
		// Load the file edge: without it the owner check below would be skipped
		// and any user could attach a short link to somebody else's direct link.
		dlCtx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
		dl, dlErr := dep.DirectLinkClient().GetByID(dlCtx, id)
		if dlErr != nil || dl == nil || dl.Edges.File == nil {
			return 0, "", serializer.NewError(serializer.CodeNotFound, "direct link not found", dlErr)
		}
		if !canAccessFile(user, dl.Edges.File.OwnerID) {
			return 0, "", serializer.NewError(serializer.CodeNotFound, "direct link not found", nil)
		}
		return id, name, nil
	}
	if strings.TrimSpace(s.Uri) == "" {
		return 0, "", serializer.NewError(serializer.CodeParamErr, "uri or direct_link_id is required", nil)
	}

	res, err := (&explorer.GetDirectLinkService{Uris: []string{s.Uri}}).Get(c)
	if err != nil || len(res) == 0 {
		return 0, "", serializer.NewError(serializer.CodeParamErr, "failed to get the direct link", err)
	}
	hashID, name, ok := parseDirectLinkURL(res[0].Link)
	if !ok {
		return 0, "", serializer.NewError(serializer.CodeParamErr,
			"this direct link points at the storage provider directly; enable redirected source in the group settings first", nil)
	}
	id, decodeErr := dep.HashIDEncoder().Decode(hashID, hashid.SourceLinkID)
	if decodeErr != nil {
		return 0, "", serializer.NewError(serializer.CodeParamErr, "invalid direct link", decodeErr)
	}
	// The URI is user supplied and may name a file the caller can reach only
	// through a public URL: run the same ownership check as the id branch, or
	// anybody could attach a short link to somebody else's file.
	dlCtx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
	dl, dlErr := dep.DirectLinkClient().GetByID(dlCtx, id)
	if dlErr != nil || dl == nil || dl.Edges.File == nil {
		return 0, "", serializer.NewError(serializer.CodeNotFound, "direct link not found", dlErr)
	}
	if !canAccessFile(user, dl.Edges.File.OwnerID) {
		return 0, "", serializer.NewError(serializer.CodeNotFound, "direct link not found", nil)
	}
	return id, name, nil
}

func resolveDirectLinkByID(c *gin.Context, dep dependency.Dep, raw string) (int, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, "", serializer.NewError(serializer.CodeParamErr, "direct_link_id is required", nil)
	}
	id, err := dep.HashIDEncoder().Decode(raw, hashid.SourceLinkID)
	if err != nil {
		if numeric, numericErr := strconv.Atoi(raw); numericErr == nil {
			id = numeric
		} else {
			return 0, "", serializer.NewError(serializer.CodeParamErr, "invalid direct link id", err)
		}
	}

	ctx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
	dl, err := dep.DirectLinkClient().GetByID(ctx, id)
	if err != nil || dl == nil {
		return 0, "", serializer.NewError(serializer.CodeNotFound, "direct link not found", err)
	}
	return dl.ID, dl.Name, nil
}

// directLinkMeta returns the file id and the file owner behind a direct link.
func directLinkMeta(c *gin.Context, dep dependency.Dep, directLinkID int) (fileID int, ownerID int) {
	ctx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
	dl, err := dep.DirectLinkClient().GetByID(ctx, directLinkID)
	if err != nil || dl == nil {
		return 0, 0
	}
	if dl.Edges.File != nil {
		ownerID = dl.Edges.File.OwnerID
	}
	return dl.FileID, ownerID
}

func parseDirectLinkURL(raw string) (hashID, name string, ok bool) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", "", false
	}
	// The site may be mounted under a sub path (for example /cloudreve/f/{id}/{name}),
	// so the "f" segment is searched instead of assumed to be the first one.
	parts := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
	index := -1
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "f" {
			index = i
			break
		}
	}
	if index < 0 {
		return "", "", false
	}
	start := index + 1
	// /f/d/{id}/{name} marks a forced download.
	if start < len(parts) && parts[start] == "d" {
		start++
	}
	if len(parts) < start+2 {
		return "", "", false
	}
	decoded, err := url.PathUnescape(strings.Join(parts[start+1:], "/"))
	if err != nil {
		return "", "", false
	}
	return parts[start], decoded, true
}

func blacklistLinks(c *gin.Context, dep dependency.Dep, ids []int) (int64, error) {
	affected, err := shortlink.SetEnabled(c, dep, ids, false)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		link, err := shortlink.Get(c, dep, id, "")
		if err != nil || link == nil {
			continue
		}
		// AddBlackKeyword keeps the note of an entry the operator already created
		// by hand instead of overwriting it with the automatic text.
		if err := shortlink.AddBlackKeyword(c, dep, link.Slug); err != nil {
			dep.Logger().Debug("Failed to blacklist keyword %q: %s", link.Slug, err)
		}
	}
	return affected, nil
}

func setAllEnabled(c *gin.Context, dep dependency.Dep, enabled bool) (int64, error) {
	ids, err := shortlink.AllIDs(c, dep)
	if err != nil {
		return 0, err
	}
	return shortlink.SetEnabled(c, dep, ids, enabled)
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

func queryTime(c *gin.Context, key string) *time.Time {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return &parsed
		}
	}
	return nil
}

// entUser is a narrow alias so the helper signature stays readable.
type entUser = ent.User

// isAdmin reports whether the user belongs to a group with admin permissions.
func isAdmin(user *ent.User) bool {
	return user != nil && user.Edges.Group != nil &&
		user.Edges.Group.Permissions.Enabled(int(types.GroupPermissionIsAdmin))
}

// adminCallerID returns the admin's own id, 0 when unavailable.
func adminCallerID(c *gin.Context) int {
	if u := inventory.UserFromContext(c); u != nil {
		return u.ID
	}
	return 0
}

// UserFolderLinkPassword sets or clears the OPTIONAL password protection of a
// folder direct link. Links without a stored hash stay open to everyone: the
// feature is opt-in per link, and the admin switch only gates whether users
// may set new passwords.
func UserFolderLinkPassword(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}

	settings := shortlink.LoadSettings(c, dep)
	// The admin switch only gates SETTING a new password. Clearing one must
	// stay possible: it removes protection instead of adding any attack
	// surface, and an owner locked out of the switch could otherwise never
	// un-protect a folder again.
	// NOTE: the switch check for the "set" branch happens further down.

	var s struct {
		DirectLinkID string `json:"direct_link_id"`
		Password     string `json:"password"`
		// Protection scope: 0 = full (default), 1 = listing only.
		Mode *int `json:"mode"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}

	id, _, err := resolveDirectLinkByID(c, dep, s.DirectLinkID)
	if err != nil {
		c.JSON(200, serializer.Err(c, err))
		return
	}
	// Load the file edge for the ownership check, same as short link creation.
	dlCtx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
	dl, dlErr := dep.DirectLinkClient().GetByID(dlCtx, id)
	if dlErr != nil || dl == nil || dl.Edges.File == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "direct link not found", dlErr)))
		return
	}
	if !canAccessFile(user, dl.Edges.File.OwnerID) {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "direct link not found", nil)))
		return
	}
	if linkType, typeErr := dep.DirectLinkClient().GetType(c, id); typeErr != nil || linkType != inventory.DirectLinkTypeFolder {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "password protection only applies to folder direct links", nil)))
		return
	}

	// An empty password clears the protection entirely.
	if strings.TrimSpace(s.Password) == "" {
		if err := dep.DirectLinkClient().SetPasswordHash(c, id, ""); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to clear the password", err)))
			return
		}
		c.JSON(200, serializer.Response{Data: gin.H{"protected": false}})
		return
	}
	// Setting a new password requires the admin switch to be on.
	if !settings.FolderLinkPassword {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed,
			"folder link password protection is disabled by the admin", nil)))
		return
	}
	if len(s.Password) > 72 || len(s.Password) < 4 {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "password must be 4-72 characters", nil)))
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(s.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to hash the password", err)))
		return
	}
	if err := dep.DirectLinkClient().SetPasswordHash(c, id, string(hash)); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to save the password", err)))
		return
	}
	// Persist the protection scope alongside the hash (default full).
	scope := inventory.PasswordScopeFull
	if s.Mode != nil {
		switch *s.Mode {
		case inventory.PasswordScopeListingOnly:
			scope = inventory.PasswordScopeListingOnly
		case inventory.PasswordScopeDownloadOnly:
			scope = inventory.PasswordScopeDownloadOnly
		}
	}
	if err := dep.DirectLinkClient().SetPasswordScope(c, id, scope); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to save the password scope", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: gin.H{"protected": true, "mode": scope}})
}

// canAccessFile reports whether the user may manage the given file.
func canAccessFile(user *ent.User, ownerID int) bool {
	return user != nil && (user.ID == ownerID || isAdmin(user))
}

func jsonDownload(c *gin.Context, filename string, payload any) {
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to encode json", err)))
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(200, "application/json", data)
}

type shortLinkSettingsView struct {
	Enabled       bool   `json:"enabled"`
	Prefix        string `json:"prefix"`
	AllowCustom   bool   `json:"allow_custom"`
	Length        int    `json:"length"`
	Domain        string `json:"domain"`
	ForceDownload bool   `json:"force_download_default"`
	CollectVisits bool   `json:"collect_visits"`
	RetentionDays int    `json:"retention_days"`
	RateLimit     int    `json:"rate_limit"`
	IPRateLimit   int    `json:"ip_rate_limit"`
	ReservedWords string `json:"reserved_words"`
	Symbols       string `json:"symbols"`
	DomainHint    string `json:"domain_hint"`
	MaskIP        bool   `json:"mask_ip"`
	VisitSearch   bool   `json:"visit_search"`
	BlockAdmin    bool   `json:"block_admin"`
	BlockUser     bool   `json:"block_user"`
	HotlinkUser   bool   `json:"hotlink_user"`
	HotlinkAdmin  bool   `json:"hotlink_admin"`
	// The default domain's own slug rules and picker weight.
	DefaultMinLength int   `json:"default_min_length"`
	DefaultMaxLength int   `json:"default_max_length"`
	DefaultWeight    int64 `json:"default_weight"`
	// Optional folder direct link feature switches.
	FolderLinkPassword bool `json:"folder_link_password"`
	FolderLinkReadme   bool `json:"folder_link_readme"`
	Ready              bool `json:"ready"`
}

// AdminShortLinkSettings returns the module configuration.
func AdminShortLinkSettings(c *gin.Context) {
	dep := dependency.FromContext(c)
	// The schema is created on boot; retry here so an operator who opens this page
	// can recover from a transient database failure during startup.
	if !shortlink.Ready() {
		shortlink.Init(c, dep)
	}
	s := shortlink.LoadSettings(c, dep)
	c.JSON(200, serializer.Response{Data: shortLinkSettingsView{
		Enabled:            s.Enabled,
		Prefix:             s.Prefix,
		AllowCustom:        s.AllowCustom,
		Length:             s.Length,
		Domain:             s.Domain,
		ForceDownload:      s.ForceDownload,
		CollectVisits:      s.CollectVisits,
		RetentionDays:      s.RetentionDays,
		RateLimit:          s.UserRateLimit,
		IPRateLimit:        s.IPRateLimit,
		ReservedWords:      strings.Join(s.ReservedWords, ","),
		Symbols:            s.SymbolSet(),
		DomainHint:         s.DomainHint,
		MaskIP:             s.MaskIP,
		VisitSearch:        s.VisitSearch,
		BlockAdmin:         s.BlockAdmin,
		BlockUser:          s.BlockUser,
		HotlinkUser:        s.HotlinkUser,
		HotlinkAdmin:       s.HotlinkAdmin,
		DefaultMinLength:   s.DefaultMinLength,
		DefaultMaxLength:   s.DefaultMaxLength,
		DefaultWeight:      s.DefaultWeight,
		FolderLinkPassword: s.FolderLinkPassword,
		FolderLinkReadme:   s.FolderLinkReadme,
		Ready:              shortlink.Ready(),
	}})
}

// AdminShortLinkSaveSettings persists the module configuration.
func AdminShortLinkSaveSettings(c *gin.Context) {
	dep := dependency.FromContext(c)

	var s struct {
		Enabled       *bool   `json:"enabled"`
		Prefix        *string `json:"prefix"`
		AllowCustom   *bool   `json:"allow_custom"`
		Length        *int    `json:"length"`
		Domain        *string `json:"domain"`
		ForceDownload *bool   `json:"force_download_default"`
		CollectVisits *bool   `json:"collect_visits"`
		RetentionDays *int    `json:"retention_days"`
		RateLimit     *int    `json:"rate_limit"`
		IPRateLimit   *int    `json:"ip_rate_limit"`
		ReservedWords *string `json:"reserved_words"`
		Symbols       *string `json:"symbols"`
		DomainHint    *string `json:"domain_hint"`
		MaskIP        *bool   `json:"mask_ip"`
		VisitSearch   *bool   `json:"visit_search"`
		BlockAdmin    *bool   `json:"block_admin"`
		BlockUser     *bool   `json:"block_user"`
		HotlinkUser   *bool   `json:"hotlink_user"`
		HotlinkAdmin  *bool   `json:"hotlink_admin"`
		// The default domain's own slug rules and picker weight.
		DefaultMinLength *int   `json:"default_min_length"`
		DefaultMaxLength *int   `json:"default_max_length"`
		DefaultWeight    *int64 `json:"default_weight"`
		// Optional folder direct link feature switches.
		FolderLinkPassword *bool `json:"folder_link_password"`
		FolderLinkReadme   *bool `json:"folder_link_readme"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}

	updates := map[string]string{}
	if s.Enabled != nil {
		updates[shortlink.SettingEnabled] = boolString(*s.Enabled)
	}
	if s.Prefix != nil {
		if err := shortlink.ValidatePrefix(*s.Prefix); err != nil {
			c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
			return
		}
		updates[shortlink.SettingPrefix] = shortlink.NormalizePrefix(*s.Prefix)
	}
	if s.AllowCustom != nil {
		updates[shortlink.SettingAllowCustom] = boolString(*s.AllowCustom)
	}
	if s.Length != nil {
		updates[shortlink.SettingLength] = strconv.Itoa(clamp(*s.Length, 4, 16))
	}
	if s.Domain != nil {
		domain := strings.TrimRight(strings.TrimSpace(*s.Domain), "/")
		if domain != "" {
			// Accept "s.example.com" as well: readSettings() already turns a bare
			// host into https, so rejecting it here only made the form stricter
			// than the stored value.
			if !strings.HasPrefix(domain, "http://") && !strings.HasPrefix(domain, "https://") {
				domain = "https://" + strings.TrimPrefix(domain, "//")
			}
			parsed, err := url.Parse(domain)
			if err != nil || parsed.Host == "" {
				c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr,
					"the short link domain is not a valid URL", err)))
				return
			}
			// Only http(s) can serve the redirect: anything else ("ftp://")
			// would silently flow into every generated link.
			if parsed.Scheme != "http" && parsed.Scheme != "https" {
				c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr,
					"the short link domain must use http or https", nil)))
				return
			}
			domain = strings.TrimRight(parsed.String(), "/")
		}
		updates[shortlink.SettingDomain] = domain
	}
	if s.ForceDownload != nil {
		updates[shortlink.SettingForceDownload] = boolString(*s.ForceDownload)
	}
	if s.CollectVisits != nil {
		updates[shortlink.SettingCollectVisits] = boolString(*s.CollectVisits)
	}
	if s.RetentionDays != nil {
		updates[shortlink.SettingVisitRetentionDays] = strconv.Itoa(clamp(*s.RetentionDays, 31, 365))
	}
	if s.RateLimit != nil {
		updates[shortlink.SettingRateLimit] = strconv.Itoa(clamp(*s.RateLimit, 0, 1000))
	}
	if s.IPRateLimit != nil {
		updates[shortlink.SettingIPRateLimit] = strconv.Itoa(clamp(*s.IPRateLimit, 0, 100000))
	}
	if s.ReservedWords != nil {
		updates[shortlink.SettingReservedWords] = strings.TrimSpace(*s.ReservedWords)
	}
	if s.Symbols != nil {
		updates[shortlink.SettingSymbols] = shortlink.NormalizeSymbolsString(*s.Symbols)
	}
	if s.DomainHint != nil {
		// Stored verbatim (it is admin-authored HTML); an empty value is read
		// back as the built-in default pitch.
		updates[shortlink.SettingDomainHint] = strings.TrimSpace(*s.DomainHint)
	}
	if s.MaskIP != nil {
		updates[shortlink.SettingMaskIP] = boolString(*s.MaskIP)
	}
	if s.VisitSearch != nil {
		updates[shortlink.SettingVisitSearch] = boolString(*s.VisitSearch)
	}
	if s.BlockAdmin != nil {
		updates[shortlink.SettingBlockAdmin] = boolString(*s.BlockAdmin)
	}
	if s.BlockUser != nil {
		updates[shortlink.SettingBlockUser] = boolString(*s.BlockUser)
	}
	if s.HotlinkUser != nil {
		updates[shortlink.SettingHotlinkUser] = boolString(*s.HotlinkUser)
	}
	if s.HotlinkAdmin != nil {
		updates[shortlink.SettingHotlinkAdmin] = boolString(*s.HotlinkAdmin)
	}
	if s.DefaultMinLength != nil {
		// The default domain may accept slugs as short as 1 character.
		updates[shortlink.SettingDefaultMinLength] = strconv.Itoa(clamp(*s.DefaultMinLength, 1, 32))
	}
	if s.DefaultMaxLength != nil {
		updates[shortlink.SettingDefaultMaxLength] = strconv.Itoa(clamp(*s.DefaultMaxLength, 1, 32))
	}
	if s.DefaultWeight != nil {
		updates[shortlink.SettingDefaultWeight] = strconv.FormatInt(clamp64(*s.DefaultWeight, 0, 1000000), 10)
	}

	if s.FolderLinkPassword != nil {
		updates[shortlink.SettingFolderLinkPassword] = boolString(*s.FolderLinkPassword)
	}
	if s.FolderLinkReadme != nil {
		updates[shortlink.SettingFolderLinkReadme] = boolString(*s.FolderLinkReadme)
	}

	if len(updates) == 0 {
		c.JSON(200, serializer.Response{Data: nil})
		return
	}
	if err := dep.SettingClient().Set(c, updates); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to save settings", err)))
		return
	}
	shortlink.InvalidateSettings()

	AdminShortLinkSettings(c)
}

// AdminShortLinkKeywords lists the black/white keyword entries.
func AdminShortLinkKeywords(c *gin.Context) {
	dep := dependency.FromContext(c)
	items, err := shortlink.ListKeywords(c, dep)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list keywords", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: items})
}

// AdminShortLinkSaveKeyword adds or updates one keyword.
func AdminShortLinkSaveKeyword(c *gin.Context) {
	dep := dependency.FromContext(c)
	var s struct {
		Keyword string `json:"keyword"`
		Type    string `json:"type"`
		Note    string `json:"note"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	if err := shortlink.UpsertKeyword(c, dep, s.Keyword, s.Type, s.Note); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}
	c.JSON(200, serializer.Response{Data: nil})
}

// AdminShortLinkDeleteKeywords removes keyword entries.
func AdminShortLinkDeleteKeywords(c *gin.Context) {
	dep := dependency.FromContext(c)
	var s struct {
		Keywords []string `json:"keywords"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	if len(s.Keywords) > maxBatchIDs {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "too many keywords in one request", nil)))
		return
	}
	affected, err := shortlink.DeleteKeywords(c, dep, s.Keywords)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to delete keywords", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// AdminShortLinkVisits returns the visit history of one link. The admin sees
// the stored values verbatim: no IP masking, search behind the same switch as
// the user trail.
func AdminShortLinkVisits(c *gin.Context) {
	dep := dependency.FromContext(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	f := shortlink.VisitFilter{
		LinkID:   id,
		Since:    queryTime(c, "since"),
		Until:    queryTime(c, "until"),
		Page:     queryInt(c, "page", 1),
		PageSize: queryInt(c, "page_size", 50),
		Keyword:  visitSearchKeyword(c, settings),
	}
	res, err := shortlink.ListVisits(c, dep, f)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list visits", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: res})
}

// AdminShortLinkVisitsExport downloads the visits of one link as JSON.
func AdminShortLinkVisitsExport(c *gin.Context) {
	dep := dependency.FromContext(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	f := shortlink.VisitFilter{
		LinkID: id,
		Since:  queryTime(c, "since"),
		Until:  queryTime(c, "until"),
		// The export honours the same filters as the list above, so a filtered
		// view can be downloaded as-is.
		Keyword: visitSearchKeyword(c, settings),
	}
	items, err := shortlink.ExportVisits(c, dep, f, 10000)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to export visits", err)))
		return
	}
	jsonDownload(c, fmt.Sprintf("shortlink-%d-visits.json", id), items)
}

// AdminShortLinkVisitsClear deletes the visits of one link. The link id must be
// positive: a malformed or zero id must never wipe every visit in the table.
func AdminShortLinkVisitsClear(c *gin.Context) {
	dep := dependency.FromContext(c)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid id", err)))
		return
	}
	affected, err := shortlink.ClearVisits(c, dep, id)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to clear visits", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// AdminShortLinkPurgeVisits drops visits older than the retention window.
func AdminShortLinkPurgeVisits(c *gin.Context) {
	dep := dependency.FromContext(c)
	affected, err := shortlink.PurgeVisits(c, dep)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to purge visits", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// derefInt reads an optional int pointer; nil means "not provided".
func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func clamp64(v, min, max int64) int64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// --- block rules (access control) ---

// blockRulePayload is the API shape of one rule.
type blockRulePayload struct {
	ID         int                        `json:"id"`
	OwnerID    int                        `json:"owner_id"`
	Kind       string                     `json:"kind"`
	Name       string                     `json:"name"`
	Logic      string                     `json:"logic"`
	Conditions []shortlink.BlockCondition `json:"conditions"`
	CreatedAt  time.Time                  `json:"created_at"`
}

func blockRuleView(r *shortlink.BlockRule) blockRulePayload {
	return blockRulePayload{
		ID: r.ID, OwnerID: r.OwnerID, Kind: r.Kind, Name: r.Name, Logic: r.Logic,
		Conditions: r.Conditions, CreatedAt: r.CreatedAt,
	}
}

func parseBlockRuleInput(c *gin.Context) (shortlink.BlockRuleInput, int, bool) {
	var s struct {
		ID         int                        `json:"id"`
		Kind       string                     `json:"kind"`
		Name       string                     `json:"name"`
		Logic      string                     `json:"logic"`
		Conditions []shortlink.BlockCondition `json:"conditions"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return shortlink.BlockRuleInput{}, 0, false
	}
	return shortlink.BlockRuleInput{Kind: s.Kind, Name: s.Name, Logic: s.Logic, Conditions: s.Conditions}, s.ID, true
}

// UserShortLinkBlocks lists the block rules of the current user.
func UserShortLinkBlocks(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockUser {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	rules, err := shortlink.ListBlocks(c, dep, user.ID)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list block rules", err)))
		return
	}
	out := make([]blockRulePayload, 0, len(rules))
	for _, r := range rules {
		out = append(out, blockRuleView(r))
	}
	c.JSON(200, serializer.Response{Data: out})
}

// UserShortLinkBlockSave creates or updates one rule of the current user.
func UserShortLinkBlockSave(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockUser {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	in, id, ok := parseBlockRuleInput(c)
	if !ok {
		return
	}
	rule, err := shortlink.SaveBlock(c, dep, user.ID, id, in)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}
	if rule == nil {
		// Defensive: a nil rule must never reach blockRuleView, which would
		// dereference it and panic the whole request.
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "block rule not found", nil)))
		return
	}
	c.JSON(200, serializer.Response{Data: blockRuleView(rule)})
}

// UserShortLinkBlockDelete removes rules of the current user.
func UserShortLinkBlockDelete(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockUser {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	var s struct {
		IDs []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	affected, err := shortlink.DeleteBlocks(c, dep, user.ID, s.IDs)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to delete block rules", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// UserShortLinkBlockHits lists the blocked attempts against the user's rules
// and links. The IP is masked on output when the privacy switch asks for it,
// exactly like the visit trail; the stored value stays complete for the admin.
func UserShortLinkBlockHits(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockUser {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	res, err := shortlink.ListBlockHits(c, dep, user.ID, queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list blocked accesses", err)))
		return
	}
	if settings.MaskIP {
		for _, h := range res.Items {
			h.IP = shortlink.MaskIPString(h.IP)
		}
	}
	c.JSON(200, serializer.Response{Data: res})
}

// UserShortLinkBlockHitsClear wipes the blocked-access log of the user.
func UserShortLinkBlockHitsClear(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockUser {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	affected, err := shortlink.ClearBlockHits(c, dep, user.ID)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to clear blocked accesses", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// AdminShortLinkBlocks lists the global admin rules.
func AdminShortLinkBlocks(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	rules, err := shortlink.ListBlocks(c, dep, 0)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list block rules", err)))
		return
	}
	out := make([]blockRulePayload, 0, len(rules))
	for _, r := range rules {
		out = append(out, blockRuleView(r))
	}
	c.JSON(200, serializer.Response{Data: out})
}

// AdminShortLinkBlockSave creates or updates one global rule (owner 0).
func AdminShortLinkBlockSave(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	in, id, ok := parseBlockRuleInput(c)
	if !ok {
		return
	}
	rule, err := shortlink.SaveBlock(c, dep, 0, id, in)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, err.Error(), err)))
		return
	}
	if rule == nil {
		// Same nil guard as the user-side save: never dereference a nil rule.
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "block rule not found", nil)))
		return
	}
	c.JSON(200, serializer.Response{Data: blockRuleView(rule)})
}

// AdminShortLinkBlockDelete removes global rules.
func AdminShortLinkBlockDelete(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	var s struct {
		IDs []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	affected, err := shortlink.DeleteBlocks(c, dep, 0, s.IDs)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to delete block rules", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// AdminShortLinkBlockHits lists every blocked attempt.
func AdminShortLinkBlockHits(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	res, err := shortlink.ListBlockHits(c, dep, 0, queryInt(c, "page", 1), queryInt(c, "page_size", 20))
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to list blocked accesses", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: res})
}

// AdminShortLinkBlockHitsClear wipes the whole blocked-access log.
func AdminShortLinkBlockHitsClear(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	affected, err := shortlink.ClearBlockHits(c, dep, 0)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to clear blocked accesses", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		Affected int64 `json:"affected"`
	}{Affected: affected}})
}

// AdminShortLinkBlockHitsExport downloads the blocked-access log as JSON.
func AdminShortLinkBlockHitsExport(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	items, err := shortlink.ExportBlockHits(c, dep, 0, 10000)
	if err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to export blocked accesses", err)))
		return
	}
	jsonDownload(c, "shortlink-block-hits.json", items)
}

// --- scope-wide block mode (default deny) ---

// UserShortLinkBlockMode returns the user's "only allow whitelisted visitors"
// switch.
func UserShortLinkBlockMode(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockUser {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		DenyAll bool `json:"deny_all"`
	}{DenyAll: shortlink.CachedDenyAll(c, dep, user.ID)}})
}

// UserShortLinkBlockModeSave flips the user's default deny switch.
func UserShortLinkBlockModeSave(c *gin.Context) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeNotFound, "user not found", nil)))
		return
	}
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockUser {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	var s struct {
		DenyAll bool `json:"deny_all"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	if err := shortlink.SetDenyAll(c, dep, user.ID, s.DenyAll); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to save the block mode", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		DenyAll bool `json:"deny_all"`
	}{DenyAll: s.DenyAll}})
}

// AdminShortLinkBlockMode returns the global default deny switch.
func AdminShortLinkBlockMode(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		DenyAll bool `json:"deny_all"`
	}{DenyAll: shortlink.CachedDenyAll(c, dep, 0)}})
}

// AdminShortLinkBlockModeSave flips the global default deny switch.
func AdminShortLinkBlockModeSave(c *gin.Context) {
	dep := dependency.FromContext(c)
	settings := shortlink.LoadSettings(c, dep)
	if !settings.BlockAdmin {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeGroupNotAllowed, "the block feature is disabled", nil)))
		return
	}
	var s struct {
		DenyAll bool `json:"deny_all"`
	}
	if err := c.ShouldBindJSON(&s); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeParamErr, "invalid request", err)))
		return
	}
	if err := shortlink.SetDenyAll(c, dep, 0, s.DenyAll); err != nil {
		c.JSON(200, serializer.Err(c, serializer.NewError(serializer.CodeDBError, "failed to save the block mode", err)))
		return
	}
	c.JSON(200, serializer.Response{Data: struct {
		DenyAll bool `json:"deny_all"`
	}{DenyAll: s.DenyAll}})
}
