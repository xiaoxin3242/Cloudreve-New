package promotion

import (
	"fmt"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

// RankService renders the monthly reward leaderboard, visible to every
// signed-in user (also shown pre-application as an incentive).
type RankService struct {
	Month string `form:"month" json:"month"` // YYYY-MM, empty = current month
}

func (s *RankService) Rank(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled || !cfg.RankEnabled {
		return serviceError(ErrFeatureDisabled, "Leaderboard is disabled")
	}

	now := time.Now()
	monthStart, monthEnd, monthLabel, err := monthWindow(now, s.Month)
	if err != nil {
		return serviceError(ErrInvalidMonth, "Invalid month")
	}

	entries, err := dep.VASClient().SumMonthlyPromotionRewards(c, monthStart, monthEnd, cfg.RankDayValue, cfg.RankTopN)
	if err != nil {
		return serviceError(err, "Failed to compute leaderboard")
	}

	views := make([]map[string]any, 0, len(entries))
	for i, entry := range entries {
		name := fmt.Sprintf("用户%d", entry.PromoterID)
		if user, err := dep.UserClient().GetByID(c, entry.PromoterID); err == nil {
			if cfg.RankMask {
				name = maskName(user.Nick, user.Email)
			} else if user.Nick != "" {
				name = user.Nick
			} else {
				name = user.Email
			}
		}

		// Only expose (and score) the reward kinds the admin actually
		// enabled, mirroring the overview/preview filtering: a disabled
		// kind must not leak as a zero column in the leaderboard.
		score := int64(0)
		view := map[string]any{
			"rank":        i + 1,
			"promoter_id": hashUserID(dep, entry.PromoterID),
			"name":        name,
			"invitees":    entry.Invitees,
		}
		if cfg.CashEnabled {
			view["cash_minor"] = entry.CashMinor
			score += entry.CashMinor
		}
		if cfg.DaysEnabled {
			view["days"] = entry.Days
			score += int64(entry.Days) * cfg.RankDayValue
		}
		view["score_minor"] = score
		views = append(views, view)
	}

	return serializer.Response{Data: map[string]any{
		"month":           monthLabel,
		"day_value_minor": cfg.RankDayValue,
		"entries":         views,
	}}
}

// monthWindow resolves the [start, end) window of a natural month.
func monthWindow(now time.Time, month string) (time.Time, time.Time, string, error) {
	year, mon, _ := now.Date()
	start := time.Date(year, mon, 1, 0, 0, 0, 0, now.Location())
	label := start.Format("2006-01")

	if month != "" {
		parsed, err := time.ParseInLocation("2006-01", month, now.Location())
		if err != nil {
			return time.Time{}, time.Time{}, "", err
		}
		start = parsed
		label = parsed.Format("2006-01")
	}

	end := start.AddDate(0, 1, 0)
	return start, end, label, nil
}
