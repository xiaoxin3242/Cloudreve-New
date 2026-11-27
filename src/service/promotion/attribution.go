package promotion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

// ReportVisitService records one attributed visit. It is anonymous: the
// visitor never logs in, so only IP+UA hashes are stored.
type ReportVisitService struct {
	Code    string `json:"code" form:"code" binding:"required"`
	Referer string `json:"referer" form:"referer"`
	Landing string `json:"landing" form:"landing"`
}

// Report validates the referral code and appends one visit row. The same
// visitor within 24h counts as a single UV, so repeated pings are silently
// dropped without an error (the cookie is still refreshed client-side).
func (s *ReportVisitService) Report(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled {
		// Anonymous endpoint: never leak whether the feature is on.
		return serializer.Response{}
	}

	profile, err := dep.VASClient().GetPromotionProfileByCode(c, s.Code)
	if err != nil || profile.Status != inventory.PromotionProfileStatusActive {
		return serializer.Response{}
	}

	visitorHash := visitorFingerprint(c)
	if visitorHash == "" {
		return serializer.Response{}
	}

	// 24h UV dedup.
	since := time.Now().Add(-24 * time.Hour)
	seen, err := dep.VASClient().HasPromotionVisitHash(c, profile.UserID, visitorHash, since)
	if err == nil && seen {
		return serializer.Response{}
	}

	_, _ = dep.VASClient().CreatePromotionVisit(c, &inventory.PromotionVisit{
		// promoter_id stores the promoter's USER id across every promotion
		// table (visits, registrations, rewards, confirms, withdrawals) so
		// that joins, stats and admin views stay consistent.
		PromoterID:  profile.UserID,
		Code:        profile.ReferralCode,
		VisitorHash: visitorHash,
		Referer:     truncate(s.Referer, 512),
		Landing:     truncate(s.Landing, 512),
	})

	return serializer.Response{}
}

// visitorFingerprint hashes the client IP + User-Agent; no raw IP is stored.
func visitorFingerprint(c *gin.Context) string {
	ip := c.ClientIP()
	if ip == "" {
		return ""
	}
	ua := c.GetHeader("User-Agent")
	digest := sha256.Sum256([]byte("promotion-visitor:" + ip + "|" + ua))
	return hex.EncodeToString(digest[:16])
}

func truncate(s string, max int) string {
	// Cut on a rune boundary: a byte-level cut would split a multi-byte
	// character in half and store invalid UTF-8.
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// AttributeRegistration binds a new user to the promoter of the given code.
// Called right after a successful sign-up; failures never fail the
// registration itself.
func AttributeRegistration(c context.Context, userID int, referralCode string) {
	if referralCode == "" {
		return
	}

	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled {
		return
	}

	profile, err := dep.VASClient().GetPromotionProfileByCode(c, referralCode)
	if err != nil || profile.Status != inventory.PromotionProfileStatusActive {
		return
	}

	// The promoter should not refer themselves.
	if profile.UserID == userID {
		return
	}

	ipHash := visitorFingerprintOfContext(c)
	suspicious := sameIPAsPromoter(c, dep, profile.UserID, ipHash)
	if _, err := dep.VASClient().CreatePromotionRegistration(c, &inventory.PromotionRegistration{
		UserID: userID,
		// promoter_id = promoter's user id (see CreatePromotionVisit).
		PromoterID: profile.UserID,
		CodeUsed:   profile.ReferralCode,
		IPHash:     ipHash,
		Suspicious: suspicious,
	}); err != nil && !errors.Is(err, inventory.ErrPromotionRegistrationNotFound) {
		dep.Logger().Warning("Failed to bind referral registration for user %d: %s", userID, err)
	}
}

// sameIPAsPromoter reports whether the registering IP hash was already used
// by the promoter's own registration (self-referral suspicion marker). The
// users table carries no last-login IP column, so the promoter's attributed
// registration IP is the best available proxy.
func sameIPAsPromoter(c context.Context, dep dependency.Dep, promoterUserID int, ipHash string) bool {
	if ipHash == "" {
		return false
	}
	matched, err := dep.VASClient().HasPromotionRegistrationIP(c, promoterUserID, ipHash)
	return err == nil && matched
}

// visitorFingerprintOfContext hashes the current request fingerprint.
func visitorFingerprintOfContext(c context.Context) string {
	if ginCtx, ok := c.(*gin.Context); ok {
		return visitorFingerprint(ginCtx)
	}
	return ""
}
