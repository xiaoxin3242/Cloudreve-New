package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
)

var (
	ErrPromotionProfileNotFound        = errors.New("promotion profile not found")
	ErrPromotionProfileCodeTaken       = errors.New("promotion referral code already taken")
	ErrPromotionVisitNotFound          = errors.New("promotion visit not found")
	ErrPromotionRegistrationNotFound   = errors.New("promotion registration not found")
	ErrPromotionRewardNotFound         = errors.New("promotion reward not found")
	ErrPromotionRewardDuplicated       = errors.New("promotion reward already exists for the same source")
	ErrPromotionRewardStatusConflict   = errors.New("promotion reward status was changed by another operation")
	ErrPromotionOrderConfirmNotFound   = errors.New("promotion order confirm not found")
	ErrPromotionWithdrawalNotFound     = errors.New("promotion withdrawal not found")
	ErrPromotionWithdrawalConflict     = errors.New("promotion withdrawal status was changed by another operation")
	ErrPromotionActiveWithdrawalExists = errors.New("an active promotion withdrawal already exists")
	ErrPromotionClaimNotFound          = errors.New("promotion claim not found")
	ErrPromotionClaimConflict          = errors.New("promotion claim status was changed by another operation")
	ErrPromotionRewardValueConflict    = errors.New("promotion reward value is insufficient")
	ErrPromotionQRCodeNotFound         = errors.New("promotion qr code not found")
)

// Promotion profile lifecycle states.
const (
	PromotionProfileStatusPending  = "pending"
	PromotionProfileStatusActive   = "active"
	PromotionProfileStatusRejected = "rejected"
	PromotionProfileStatusDisabled = "disabled"
)

// Promotion reward types.
const (
	PromotionRewardTypeCash = "cash"
	PromotionRewardTypeDays = "days"
)

// Promotion reward states. Cash rewards start frozen and become available once
// the source order is confirmed; days rewards start pending and are granted
// into the promoter's group on confirmation.
const (
	PromotionRewardStatusFrozen    = "frozen"    // cash: awaiting order confirmation
	PromotionRewardStatusAvailable = "available" // cash: withdrawable
	PromotionRewardStatusLocked    = "locked"    // cash: captured by a pending withdrawal
	PromotionRewardStatusPaid      = "paid"      // cash: withdrawal approved
	PromotionRewardStatusReversed  = "reversed"  // cash: refunded / ruled violation
	PromotionRewardStatusPending   = "pending"   // days: awaiting order confirmation
	PromotionRewardStatusGranted   = "granted"   // days: applied to the promoter's group
	PromotionRewardStatusCancelled = "cancelled" // days: source order refunded before confirmation
)

// Promotion order confirmation sources.
const (
	PromotionConfirmSourceManual = "manual"
	PromotionConfirmSourceAuto   = "auto"
)

// Promotion withdrawal states. Withdrawals always require manual admin review.
const (
	PromotionWithdrawalStatusPending  = "pending"
	PromotionWithdrawalStatusApproved = "approved"
	PromotionWithdrawalStatusRejected = "rejected"
)

// Promotion claim states. A claim consumes part of a days reward's value and
// can only be revoked by an admin (value flows back to the reward).
const (
	PromotionClaimStatusActive  = "active"
	PromotionClaimStatusRevoked = "revoked"
)

type (
	// PromotionProfile is one user's referral program membership.
	PromotionProfile struct {
		ID               int
		CreatedAt        time.Time
		UpdatedAt        time.Time
		UserID           int
		Status           string
		ReferralCode     string
		RealnameSnapshot bool
		AppliedAt        *time.Time
		ReviewedAt       *time.Time
		ReviewedBy       *int
		DisabledReason   string
	}

	PromotionProfileCreateArgs struct {
		UserID           int
		Status           string
		ReferralCode     string
		RealnameSnapshot bool
	}

	PromotionProfileUpdateFields struct {
		Status         string
		ReviewedBy     *int
		DisabledReason string
	}

	PromotionProfileListArgs struct {
		*PaginationArgs
		Status    string
		UserID    int
		Code      string
		EmailLike string
	}

	PromotionProfileListResult struct {
		*PaginationResults
		Profiles []*PromotionProfile
	}

	// PromotionVisit records one attributed visit of a referral link.
	PromotionVisit struct {
		ID          int
		CreatedAt   time.Time
		PromoterID  int
		Code        string
		VisitorHash string
		Referer     string
		Landing     string
	}

	// PromotionRegistration binds an invitee to a promoter forever.
	PromotionRegistration struct {
		ID         int
		CreatedAt  time.Time
		UpdatedAt  time.Time
		UserID     int
		PromoterID int
		CodeUsed   string
		IPHash     string
		Suspicious bool
	}

	PromotionRegistrationListArgs struct {
		*PaginationArgs
		PromoterID int
		UserID     int
	}

	PromotionRegistrationListResult struct {
		*PaginationResults
		Registrations []*PromotionRegistration
	}

	// PromotionReward is one bonus ledger entry, either cash or days.
	PromotionReward struct {
		ID              int
		CreatedAt       time.Time
		UpdatedAt       time.Time
		PromoterID      int
		InviteeID       int
		Type            string
		OrderID         *int
		ProductName     string
		CashPercent     int
		CashAmountMinor int64
		Days            int
		Status          string
		IdempotencyKey  string
		Note            string
		SettledAt       *time.Time
		ReversedAt      *time.Time
		ReversedReason  string
		// Days/value pool: ValueMinor is the monetary value the days reward
		// converts into (round(days * per-day value)); ValueRemaining is what
		// the promoter can still claim products with. Cash rewards keep both 0.
		ValueMinor     int64
		ValueRemaining int64
	}

	PromotionRewardListArgs struct {
		*PaginationArgs
		PromoterID int
		InviteeID  int
		Type       string
		Status     string
		OrderID    int
	}

	PromotionRewardListResult struct {
		*PaginationResults
		Rewards []*PromotionReward
	}

	// PromotionRewardSummary aggregates cash and days rewards of one promoter.
	PromotionRewardSummary struct {
		AvailableMinor int64
		FrozenMinor    int64
		LockedMinor    int64
		PaidMinor      int64
		ReversedMinor  int64
		DaysGranted    int64
		DaysPending    int64
		// Value pool: ClaimableValueMinor sums the value the promoter can
		// still claim products with; PendingValueMinor sums the value frozen
		// behind unconfirmed orders.
		ClaimableValueMinor int64
		PendingValueMinor   int64
	}

	// PromotionRewardTransition carries extra fields for a status change.
	PromotionRewardTransition struct {
		Note          string
		Settled       bool // set settled_at on success
		ClearReversal bool // clear reversed_at / reversed_reason (undo path)
	}

	// PromotionClaim records one value-pool redemption: a promoter converted
	// part of a days reward's value into a concrete product (membership or
	// storage pack).
	PromotionClaim struct {
		ID              int
		CreatedAt       time.Time
		UpdatedAt       time.Time
		PromoterID      int
		RewardID        int
		OrderID         *int
		ProductType     string
		ProductID       string
		ProductName     string
		SpecDays        int
		ValueSpent      int64
		GroupSwitch     bool
		PreviousGroupID int
		ConvertedValue  int64
		Note            string
		Status          string
	}

	PromotionClaimListArgs struct {
		*PaginationArgs
		PromoterID int
		RewardID   int
		Status     string
	}

	PromotionClaimListResult struct {
		*PaginationResults
		Claims []*PromotionClaim
	}

	// PromotionOrderConfirm tracks the confirmation state of one referred
	// order. Rewards settle when the order gets confirmed.
	PromotionOrderConfirm struct {
		ID            int
		CreatedAt     time.Time
		UpdatedAt     time.Time
		OrderID       int
		PromoterID    int
		InviteeID     int
		PaidAt        time.Time
		ExpiresAt     time.Time
		ConfirmedAt   *time.Time
		ConfirmSource string
	}

	// PromotionWithdrawal is one payout request; review is always manual.
	PromotionWithdrawal struct {
		ID          int
		CreatedAt   time.Time
		UpdatedAt   time.Time
		PromoterID  int
		AmountMinor int64
		Method      string
		Account     string
		QrcodeID    *int
		Status      string
		AdminNote   string
		RequestedAt time.Time
		HandledAt   *time.Time
		HandledBy   *int
	}

	PromotionWithdrawalListArgs struct {
		*PaginationArgs
		PromoterID int
		Status     string
	}

	PromotionWithdrawalListResult struct {
		*PaginationResults
		Withdrawals []*PromotionWithdrawal
	}

	// PromotionRankEntry is one row of the monthly reward leaderboard.
	PromotionRankEntry struct {
		PromoterID int
		CashMinor  int64
		Days       int64
		ScoreMinor int64
		Invitees   int64
		Month      string // YYYY-MM
	}
)

// EnsurePromotionSchema creates the tables backing the referral program. Every
// statement is idempotent, so it is safe to run on every boot.
func EnsurePromotionSchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var statements []string
	switch drv.Dialect() {
	case dialect.MySQL:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_profiles`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`deleted_at`" + ` datetime NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'pending',
  ` + "`referral_code`" + ` varchar(32) NOT NULL,
  ` + "`realname_snapshot`" + ` bool NOT NULL DEFAULT false,
  ` + "`applied_at`" + ` datetime NULL,
  ` + "`reviewed_at`" + ` datetime NULL,
  ` + "`reviewed_by`" + ` bigint NULL,
  ` + "`disabled_reason`" + ` text NULL,
  PRIMARY KEY (` + "`id`" + `),
  UNIQUE KEY ` + "`promotion_profiles_user_id`" + ` (` + "`user_id`" + `),
  UNIQUE KEY ` + "`promotion_profiles_referral_code`" + ` (` + "`referral_code`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_visits`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`promoter_id`" + ` bigint NOT NULL,
  ` + "`code`" + ` varchar(32) NOT NULL,
  ` + "`visitor_hash`" + ` varchar(64) NOT NULL,
  ` + "`referer`" + ` text NULL,
  ` + "`landing`" + ` text NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`promotion_visits_promoter_id`" + ` (` + "`promoter_id`" + `, ` + "`id`" + `),
  KEY ` + "`promotion_visits_visitor_hash`" + ` (` + "`visitor_hash`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_registrations`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`user_id`" + ` bigint NOT NULL,
  ` + "`promoter_id`" + ` bigint NOT NULL,
  ` + "`code_used`" + ` varchar(32) NOT NULL,
  ` + "`ip_hash`" + ` varchar(64) NULL,
  ` + "`suspicious`" + ` bool NOT NULL DEFAULT false,
  PRIMARY KEY (` + "`id`" + `),
  UNIQUE KEY ` + "`promotion_registrations_user_id`" + ` (` + "`user_id`" + `),
  KEY ` + "`promotion_registrations_promoter_id`" + ` (` + "`promoter_id`" + `, ` + "`id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_rewards`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`promoter_id`" + ` bigint NOT NULL,
  ` + "`invitee_id`" + ` bigint NOT NULL,
  ` + "`type`" + ` varchar(16) NOT NULL,
  ` + "`order_id`" + ` bigint NULL,
  ` + "`product_name`" + ` text NULL,
  ` + "`cash_percent`" + ` int NOT NULL DEFAULT 0,
  ` + "`cash_amount_minor`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`days`" + ` int NOT NULL DEFAULT 0,
  ` + "`value_minor`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`value_remaining`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`status`" + ` varchar(32) NOT NULL,
  ` + "`idempotency_key`" + ` varchar(128) NOT NULL,
  ` + "`note`" + ` text NULL,
  ` + "`settled_at`" + ` datetime NULL,
  ` + "`reversed_at`" + ` datetime NULL,
  ` + "`reversed_reason`" + ` text NULL,
  PRIMARY KEY (` + "`id`" + `),
  UNIQUE KEY ` + "`promotion_rewards_idempotency_key`" + ` (` + "`idempotency_key`" + `),
  KEY ` + "`promotion_rewards_promoter_id`" + ` (` + "`promoter_id`" + `, ` + "`id`" + `),
  KEY ` + "`promotion_rewards_invitee_id`" + ` (` + "`invitee_id`" + `),
  KEY ` + "`promotion_rewards_order_id`" + ` (` + "`order_id`" + `),
  KEY ` + "`promotion_rewards_status`" + ` (` + "`status`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_order_confirms`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`order_id`" + ` bigint NOT NULL,
  ` + "`promoter_id`" + ` bigint NOT NULL,
  ` + "`invitee_id`" + ` bigint NOT NULL,
  ` + "`paid_at`" + ` datetime NOT NULL,
  ` + "`expires_at`" + ` datetime NOT NULL,
  ` + "`confirmed_at`" + ` datetime NULL,
  ` + "`confirm_source`" + ` varchar(16) NULL,
  PRIMARY KEY (` + "`id`" + `),
  UNIQUE KEY ` + "`promotion_order_confirms_order_id`" + ` (` + "`order_id`" + `),
  KEY ` + "`promotion_order_confirms_promoter_id`" + ` (` + "`promoter_id`" + `),
  KEY ` + "`promotion_order_confirms_expires_at`" + ` (` + "`expires_at`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_withdrawals`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`promoter_id`" + ` bigint NOT NULL,
  ` + "`amount_minor`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`method`" + ` varchar(64) NOT NULL,
  ` + "`account`" + ` text NOT NULL,
  ` + "`qrcode_id`" + ` bigint NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'pending',
  ` + "`admin_note`" + ` text NULL,
  ` + "`requested_at`" + ` datetime NOT NULL,
  ` + "`handled_at`" + ` datetime NULL,
  ` + "`handled_by`" + ` bigint NULL,
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`promotion_withdrawals_promoter_id`" + ` (` + "`promoter_id`" + `, ` + "`id`" + `),
  KEY ` + "`promotion_withdrawals_status`" + ` (` + "`status`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ` + "`promotion_claims`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`updated_at`" + ` datetime NOT NULL,
  ` + "`promoter_id`" + ` bigint NOT NULL,
  ` + "`reward_id`" + ` bigint NOT NULL,
  ` + "`order_id`" + ` bigint NULL,
  ` + "`product_type`" + ` varchar(16) NOT NULL,
  ` + "`product_id`" + ` varchar(64) NOT NULL,
  ` + "`product_name`" + ` text NULL,
  ` + "`spec_days`" + ` int NOT NULL DEFAULT 0,
  ` + "`value_spent`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`group_switch`" + ` bool NOT NULL DEFAULT false,
  ` + "`previous_group_id`" + ` int NOT NULL DEFAULT 0,
  ` + "`converted_value`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`note`" + ` text NULL,
  ` + "`status`" + ` varchar(32) NOT NULL DEFAULT 'active',
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`promotion_claims_promoter_id`" + ` (` + "`promoter_id`" + `, ` + "`id`" + `),
  KEY ` + "`promotion_claims_reward_id`" + ` (` + "`reward_id`" + `),
  KEY ` + "`promotion_claims_status`" + ` (` + "`status`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		}
	case dialect.Postgres:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS "promotion_profiles" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  "user_id" bigint NOT NULL,
  "status" varchar(32) NOT NULL DEFAULT 'pending',
  "referral_code" varchar(32) NOT NULL,
  "realname_snapshot" bool NOT NULL DEFAULT false,
  "applied_at" timestamptz NULL,
  "reviewed_at" timestamptz NULL,
  "reviewed_by" bigint NULL,
  "disabled_reason" text NULL,
  PRIMARY KEY ("id"),
  UNIQUE ("user_id"),
  UNIQUE ("referral_code")
)`,
			`CREATE TABLE IF NOT EXISTS "promotion_visits" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "promoter_id" bigint NOT NULL,
  "code" varchar(32) NOT NULL,
  "visitor_hash" varchar(64) NOT NULL,
  "referer" text NULL,
  "landing" text NULL,
  PRIMARY KEY ("id")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_visits_promoter_id" ON "promotion_visits" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_visits_visitor_hash" ON "promotion_visits" ("visitor_hash")`,
			`CREATE TABLE IF NOT EXISTS "promotion_registrations" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "user_id" bigint NOT NULL,
  "promoter_id" bigint NOT NULL,
  "code_used" varchar(32) NOT NULL,
  "ip_hash" varchar(64) NULL,
  "suspicious" bool NOT NULL DEFAULT false,
  PRIMARY KEY ("id"),
  UNIQUE ("user_id")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_registrations_promoter_id" ON "promotion_registrations" ("promoter_id", "id")`,
			`CREATE TABLE IF NOT EXISTS "promotion_rewards" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "promoter_id" bigint NOT NULL,
  "invitee_id" bigint NOT NULL,
  "type" varchar(16) NOT NULL,
  "order_id" bigint NULL,
  "product_name" text NULL,
  "cash_percent" int NOT NULL DEFAULT 0,
  "cash_amount_minor" bigint NOT NULL DEFAULT 0,
  "days" int NOT NULL DEFAULT 0,
  "value_minor" bigint NOT NULL DEFAULT 0,
  "value_remaining" bigint NOT NULL DEFAULT 0,
  "status" varchar(32) NOT NULL,
  "idempotency_key" varchar(128) NOT NULL,
  "note" text NULL,
  "settled_at" timestamptz NULL,
  "reversed_at" timestamptz NULL,
  "reversed_reason" text NULL,
  PRIMARY KEY ("id"),
  UNIQUE ("idempotency_key")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_promoter_id" ON "promotion_rewards" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_invitee_id" ON "promotion_rewards" ("invitee_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_order_id" ON "promotion_rewards" ("order_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_status" ON "promotion_rewards" ("status")`,
			`CREATE TABLE IF NOT EXISTS "promotion_order_confirms" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "order_id" bigint NOT NULL,
  "promoter_id" bigint NOT NULL,
  "invitee_id" bigint NOT NULL,
  "paid_at" timestamptz NOT NULL,
  "expires_at" timestamptz NOT NULL,
  "confirmed_at" timestamptz NULL,
  "confirm_source" varchar(16) NULL,
  PRIMARY KEY ("id"),
  UNIQUE ("order_id")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_order_confirms_promoter_id" ON "promotion_order_confirms" ("promoter_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_order_confirms_expires_at" ON "promotion_order_confirms" ("expires_at")`,
			`CREATE TABLE IF NOT EXISTS "promotion_withdrawals" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "promoter_id" bigint NOT NULL,
  "amount_minor" bigint NOT NULL DEFAULT 0,
  "method" varchar(64) NOT NULL,
  "account" text NOT NULL,
  "qrcode_id" bigint NULL,
  "status" varchar(32) NOT NULL DEFAULT 'pending',
  "admin_note" text NULL,
  "requested_at" timestamptz NOT NULL,
  "handled_at" timestamptz NULL,
  "handled_by" bigint NULL,
  PRIMARY KEY ("id")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_withdrawals_promoter_id" ON "promotion_withdrawals" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_withdrawals_status" ON "promotion_withdrawals" ("status")`,
			`CREATE TABLE IF NOT EXISTS "promotion_claims" (
  "id" bigserial NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "promoter_id" bigint NOT NULL,
  "reward_id" bigint NOT NULL,
  "order_id" bigint NULL,
  "product_type" varchar(16) NOT NULL,
  "product_id" varchar(64) NOT NULL,
  "product_name" text NULL,
  "spec_days" int NOT NULL DEFAULT 0,
  "value_spent" bigint NOT NULL DEFAULT 0,
  "group_switch" bool NOT NULL DEFAULT false,
  "previous_group_id" int NOT NULL DEFAULT 0,
  "converted_value" bigint NOT NULL DEFAULT 0,
  "note" text NULL,
  "status" varchar(32) NOT NULL DEFAULT 'active',
  PRIMARY KEY ("id")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_claims_promoter_id" ON "promotion_claims" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_claims_reward_id" ON "promotion_claims" ("reward_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_claims_status" ON "promotion_claims" ("status")`,
		}
	default:
		statements = []string{
			`CREATE TABLE IF NOT EXISTS "promotion_profiles" (
  "id" integer PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "deleted_at" datetime NULL,
  "user_id" bigint NOT NULL,
  "status" varchar(32) NOT NULL DEFAULT 'pending',
  "referral_code" varchar(32) NOT NULL,
  "realname_snapshot" bool NOT NULL DEFAULT false,
  "applied_at" datetime NULL,
  "reviewed_at" datetime NULL,
  "reviewed_by" bigint NULL,
  "disabled_reason" text NULL,
  UNIQUE ("user_id"),
  UNIQUE ("referral_code")
)`,
			`CREATE TABLE IF NOT EXISTS "promotion_visits" (
  "id" integer PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "promoter_id" bigint NOT NULL,
  "code" varchar(32) NOT NULL,
  "visitor_hash" varchar(64) NOT NULL,
  "referer" text NULL,
  "landing" text NULL
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_visits_promoter_id" ON "promotion_visits" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_visits_visitor_hash" ON "promotion_visits" ("visitor_hash")`,
			`CREATE TABLE IF NOT EXISTS "promotion_registrations" (
  "id" integer PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "user_id" bigint NOT NULL,
  "promoter_id" bigint NOT NULL,
  "code_used" varchar(32) NOT NULL,
  "ip_hash" varchar(64) NULL,
  "suspicious" bool NOT NULL DEFAULT false,
  UNIQUE ("user_id")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_registrations_promoter_id" ON "promotion_registrations" ("promoter_id", "id")`,
			`CREATE TABLE IF NOT EXISTS "promotion_rewards" (
  "id" integer PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "promoter_id" bigint NOT NULL,
  "invitee_id" bigint NOT NULL,
  "type" varchar(16) NOT NULL,
  "order_id" bigint NULL,
  "product_name" text NULL,
  "cash_percent" int NOT NULL DEFAULT 0,
  "cash_amount_minor" bigint NOT NULL DEFAULT 0,
  "days" int NOT NULL DEFAULT 0,
  "value_minor" bigint NOT NULL DEFAULT 0,
  "value_remaining" bigint NOT NULL DEFAULT 0,
  "status" varchar(32) NOT NULL,
  "idempotency_key" varchar(128) NOT NULL,
  "note" text NULL,
  "settled_at" datetime NULL,
  "reversed_at" datetime NULL,
  "reversed_reason" text NULL,
  UNIQUE ("idempotency_key")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_promoter_id" ON "promotion_rewards" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_invitee_id" ON "promotion_rewards" ("invitee_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_order_id" ON "promotion_rewards" ("order_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_rewards_status" ON "promotion_rewards" ("status")`,
			`CREATE TABLE IF NOT EXISTS "promotion_order_confirms" (
  "id" integer PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "order_id" bigint NOT NULL,
  "promoter_id" bigint NOT NULL,
  "invitee_id" bigint NOT NULL,
  "paid_at" datetime NOT NULL,
  "expires_at" datetime NOT NULL,
  "confirmed_at" datetime NULL,
  "confirm_source" varchar(16) NULL,
  UNIQUE ("order_id")
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_order_confirms_promoter_id" ON "promotion_order_confirms" ("promoter_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_order_confirms_expires_at" ON "promotion_order_confirms" ("expires_at")`,
			`CREATE TABLE IF NOT EXISTS "promotion_withdrawals" (
  "id" integer PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "promoter_id" bigint NOT NULL,
  "amount_minor" bigint NOT NULL DEFAULT 0,
  "method" varchar(64) NOT NULL,
  "account" text NOT NULL,
  "qrcode_id" bigint NULL,
  "status" varchar(32) NOT NULL DEFAULT 'pending',
  "admin_note" text NULL,
  "requested_at" datetime NOT NULL,
  "handled_at" datetime NULL,
  "handled_by" bigint NULL
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_withdrawals_promoter_id" ON "promotion_withdrawals" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_withdrawals_status" ON "promotion_withdrawals" ("status")`,
			`CREATE TABLE IF NOT EXISTS "promotion_claims" (
  "id" integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "promoter_id" bigint NOT NULL,
  "reward_id" bigint NOT NULL,
  "order_id" bigint NULL,
  "product_type" varchar(16) NOT NULL,
  "product_id" varchar(64) NOT NULL,
  "product_name" text NULL,
  "spec_days" int NOT NULL DEFAULT 0,
  "value_spent" bigint NOT NULL DEFAULT 0,
  "group_switch" bool NOT NULL DEFAULT false,
  "previous_group_id" int NOT NULL DEFAULT 0,
  "converted_value" bigint NOT NULL DEFAULT 0,
  "note" text NULL,
  "status" varchar(32) NOT NULL DEFAULT 'active'
)`,
			`CREATE INDEX IF NOT EXISTS "promotion_claims_promoter_id" ON "promotion_claims" ("promoter_id", "id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_claims_reward_id" ON "promotion_claims" ("reward_id")`,
			`CREATE INDEX IF NOT EXISTS "promotion_claims_status" ON "promotion_claims" ("status")`,
		}
	}

	return ExecuteStatements(ctx, client, l, statements)
}

// EnsurePromotionColumns adds value-pool columns that earlier builds created
// without. The rewards table is created with CREATE TABLE IF NOT EXISTS, which
// never alters an existing table, so upgraded installations need this pass.
func EnsurePromotionColumns(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	type column struct {
		name  string
		mysql string
		pg    string
		other string
	}

	for _, col := range []column{
		{"value_minor", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0"},
		{"value_remaining", "BIGINT NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0", "bigint NOT NULL DEFAULT 0"},
	} {
		exists, err := existsColumn(ctx, client, "promotion_rewards", col.name)
		if err != nil {
			if l != nil {
				l.Warning("Failed to inspect promotion_rewards.%s: %s", col.name, err)
			}
			continue
		}
		if exists {
			continue
		}

		var stmt string
		switch drv.Dialect() {
		case dialect.MySQL:
			stmt = "ALTER TABLE `promotion_rewards` ADD COLUMN `" + col.name + "` " + col.mysql
		case dialect.Postgres:
			stmt = `ALTER TABLE "promotion_rewards" ADD COLUMN "` + col.name + `" ` + col.pg
		default:
			stmt = `ALTER TABLE "promotion_rewards" ADD COLUMN "` + col.name + `" ` + col.other
		}
		if err := ExecuteStatements(ctx, client, l, []string{stmt}); err != nil && l != nil {
			l.Warning("Failed to add column promotion_rewards.%s: %s", col.name, err)
		}
	}
	return nil
}

func isPromotionDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Duplicate entry") ||
		strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "duplicate key value") ||
		strings.Contains(msg, "23505")
}

const promotionProfileColumns = `id, created_at, updated_at, user_id, status, referral_code, realname_snapshot,
applied_at, reviewed_at, reviewed_by, disabled_reason`

func scanPromotionProfile(rows entsql.ColumnScanner) (*PromotionProfile, error) {
	p := &PromotionProfile{}
	var (
		appliedAt  sql.NullTime
		reviewedAt sql.NullTime
		reviewedBy sql.NullInt64
		reason     sql.NullString
	)
	if err := rows.Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt, &p.UserID, &p.Status, &p.ReferralCode,
		&p.RealnameSnapshot, &appliedAt, &reviewedAt, &reviewedBy, &reason); err != nil {
		return nil, fmt.Errorf("failed to scan promotion profile: %w", err)
	}

	if appliedAt.Valid {
		t := appliedAt.Time
		p.AppliedAt = &t
	}
	if reviewedAt.Valid {
		t := reviewedAt.Time
		p.ReviewedAt = &t
	}
	if reviewedBy.Valid {
		id := int(reviewedBy.Int64)
		p.ReviewedBy = &id
	}
	p.DisabledReason = reason.String
	return p, nil
}

func (c *vasClient) queryPromotionProfiles(ctx context.Context, query string, args []any) ([]*PromotionProfile, error) {
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query promotion profiles: %w", err)
	}
	defer rows.Close()

	var res []*PromotionProfile
	for rows.Next() {
		profile, err := scanPromotionProfile(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, profile)
	}
	return res, nil
}

func (c *vasClient) CreatePromotionProfile(ctx context.Context, args *PromotionProfileCreateArgs) (*PromotionProfile, error) {
	now := time.Now()
	status := args.Status
	if status == "" {
		status = PromotionProfileStatusPending
	}
	code := strings.ToUpper(strings.TrimSpace(args.ReferralCode))

	query, queryArgs := c.rebind(
		`INSERT INTO promotion_profiles (created_at, updated_at, user_id, status, referral_code, realname_snapshot, applied_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now, now, args.UserID, status, code, args.RealnameSnapshot, now,
	)
	lastID, err := c.insertReturningID(ctx, query, queryArgs...)
	if err != nil {
		if isPromotionDuplicateKeyError(err) {
			return nil, ErrPromotionProfileCodeTaken
		}
		return nil, fmt.Errorf("failed to create promotion profile: %w", err)
	}

	return &PromotionProfile{
		ID:               int(lastID),
		CreatedAt:        now,
		UpdatedAt:        now,
		UserID:           args.UserID,
		Status:           status,
		ReferralCode:     code,
		RealnameSnapshot: args.RealnameSnapshot,
		AppliedAt:        &now,
	}, nil
}

func (c *vasClient) GetPromotionProfileByUser(ctx context.Context, userID int) (*PromotionProfile, error) {
	query, args := c.rebind(
		`SELECT `+promotionProfileColumns+` FROM promotion_profiles WHERE user_id = ? AND deleted_at IS NULL LIMIT 1`, userID,
	)
	profiles, err := c.queryPromotionProfiles(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, ErrPromotionProfileNotFound
	}
	return profiles[0], nil
}

func (c *vasClient) GetPromotionProfileByID(ctx context.Context, id int) (*PromotionProfile, error) {
	query, args := c.rebind(
		`SELECT `+promotionProfileColumns+` FROM promotion_profiles WHERE id = ? AND deleted_at IS NULL LIMIT 1`, id,
	)
	profiles, err := c.queryPromotionProfiles(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, ErrPromotionProfileNotFound
	}
	return profiles[0], nil
}

func (c *vasClient) GetPromotionProfileByCode(ctx context.Context, code string) (*PromotionProfile, error) {
	query, args := c.rebind(
		`SELECT `+promotionProfileColumns+` FROM promotion_profiles WHERE UPPER(referral_code) = ? AND deleted_at IS NULL LIMIT 1`,
		strings.ToUpper(strings.TrimSpace(code)),
	)
	profiles, err := c.queryPromotionProfiles(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, ErrPromotionProfileNotFound
	}
	return profiles[0], nil
}

func (c *vasClient) ListPromotionProfiles(ctx context.Context, args *PromotionProfileListArgs) (*PromotionProfileListResult, error) {
	var (
		where     []string
		queryArgs []any
	)
	where = append(where, "deleted_at IS NULL")

	if args.Status != "" {
		where = append(where, "status = ?")
		queryArgs = append(queryArgs, args.Status)
	}
	if args.UserID > 0 {
		where = append(where, "user_id = ?")
		queryArgs = append(queryArgs, args.UserID)
	}
	if args.Code != "" {
		where = append(where, "UPPER(referral_code) = ?")
		queryArgs = append(queryArgs, strings.ToUpper(args.Code))
	}

	whereSQL := strings.Join(where, " AND ")
	countQuery, countArgs := c.rebind(`SELECT COUNT(*) FROM promotion_profiles WHERE `+whereSQL, queryArgs...)
	total, err := c.count(ctx, countQuery, countArgs...)
	if err != nil {
		return nil, err
	}

	pageSize := args.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		// Hard cap: page_size is a raw query parameter and an unbounded value
		// would let a single request scan the whole table.
		pageSize = 100
	}
	order := "DESC"
	if strings.EqualFold(string(args.Order), "asc") {
		order = "ASC"
	}

	query, finalArgs := c.rebind(
		`SELECT `+promotionProfileColumns+` FROM promotion_profiles WHERE `+whereSQL+` ORDER BY id `+order+` LIMIT ? OFFSET ?`,
		append(queryArgs, pageSize, args.Page*pageSize)...,
	)
	profiles, err := c.queryPromotionProfiles(ctx, query, finalArgs)
	if err != nil {
		return nil, err
	}

	return &PromotionProfileListResult{
		Profiles: profiles,
		PaginationResults: &PaginationResults{
			TotalItems: total,
			Page:       args.Page,
			PageSize:   pageSize,
		},
	}, nil
}

func (c *vasClient) UpdatePromotionProfile(ctx context.Context, id int, fields *PromotionProfileUpdateFields) error {
	now := time.Now()
	query, args := c.rebind(
		`UPDATE promotion_profiles SET status = ?, reviewed_at = ?, reviewed_by = ?, disabled_reason = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		fields.Status, now, fields.ReviewedBy, fields.DisabledReason, now, id,
	)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to update promotion profile: %w", err)
	}
	return nil
}

// GetPromotionProfileActiveByUser is a convenience wrapper returning nil when
// the user has no profile or the profile is not active.
func (c *vasClient) GetActivePromotionProfile(ctx context.Context, userID int) (*PromotionProfile, error) {
	profile, err := c.GetPromotionProfileByUser(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrPromotionProfileNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if profile.Status != PromotionProfileStatusActive {
		return nil, nil
	}
	return profile, nil
}

func (c *vasClient) CreatePromotionVisit(ctx context.Context, v *PromotionVisit) (*PromotionVisit, error) {
	now := time.Now()
	query, queryArgs := c.rebind(
		`INSERT INTO promotion_visits (created_at, promoter_id, code, visitor_hash, referer, landing)
VALUES (?, ?, ?, ?, ?, ?)`,
		now, v.PromoterID, v.Code, v.VisitorHash, v.Referer, v.Landing,
	)
	lastID, err := c.insertReturningID(ctx, query, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("failed to create promotion visit: %w", err)
	}

	return &PromotionVisit{
		ID:          int(lastID),
		CreatedAt:   now,
		PromoterID:  v.PromoterID,
		Code:        v.Code,
		VisitorHash: v.VisitorHash,
		Referer:     v.Referer,
		Landing:     v.Landing,
	}, nil
}

// HasPromotionVisitHash reports whether the same visitor already visited the
// promoter within the given window (UV dedup).
func (c *vasClient) HasPromotionVisitHash(ctx context.Context, promoterID int, hash string, since time.Time) (bool, error) {
	query, args := c.rebind(
		`SELECT COUNT(*) FROM promotion_visits WHERE promoter_id = ? AND visitor_hash = ? AND created_at >= ?`,
		promoterID, hash, since,
	)
	total, err := c.count(ctx, query, args...)
	if err != nil {
		return false, err
	}
	return total > 0, nil
}

// CountPromotionVisits returns total page views and unique visitors.
func (c *vasClient) CountPromotionVisits(ctx context.Context, promoterID int) (int, int, error) {
	pv, err := c.count(ctx, `SELECT COUNT(*) FROM promotion_visits WHERE promoter_id = ?`, promoterID)
	if err != nil {
		return 0, 0, err
	}
	uv, err := c.count(ctx, `SELECT COUNT(DISTINCT visitor_hash) FROM promotion_visits WHERE promoter_id = ?`, promoterID)
	if err != nil {
		return 0, 0, err
	}
	return pv, uv, nil
}

const promotionRegistrationColumns = `id, created_at, updated_at, user_id, promoter_id, code_used, ip_hash, suspicious`

func scanPromotionRegistration(rows entsql.ColumnScanner) (*PromotionRegistration, error) {
	r := &PromotionRegistration{}
	var ipHash sql.NullString
	if err := rows.Scan(&r.ID, &r.CreatedAt, &r.UpdatedAt, &r.UserID, &r.PromoterID, &r.CodeUsed, &ipHash, &r.Suspicious); err != nil {
		return nil, fmt.Errorf("failed to scan promotion registration: %w", err)
	}
	r.IPHash = ipHash.String
	return r, nil
}

func (c *vasClient) queryPromotionRegistrations(ctx context.Context, query string, args []any) ([]*PromotionRegistration, error) {
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query promotion registrations: %w", err)
	}
	defer rows.Close()

	var res []*PromotionRegistration
	for rows.Next() {
		reg, err := scanPromotionRegistration(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, reg)
	}
	return res, nil
}

func (c *vasClient) CreatePromotionRegistration(ctx context.Context, r *PromotionRegistration) (*PromotionRegistration, error) {
	now := time.Now()
	query, queryArgs := c.rebind(
		`INSERT INTO promotion_registrations (created_at, updated_at, user_id, promoter_id, code_used, ip_hash, suspicious)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now, now, r.UserID, r.PromoterID, r.CodeUsed, r.IPHash, r.Suspicious,
	)
	lastID, err := c.insertReturningID(ctx, query, queryArgs...)
	if err != nil {
		if isPromotionDuplicateKeyError(err) {
			// The invitee is already bound to a promoter; first attribution
			// wins and later codes are silently ignored.
			return nil, ErrPromotionRegistrationNotFound
		}
		return nil, fmt.Errorf("failed to create promotion registration: %w", err)
	}

	return &PromotionRegistration{
		ID:         int(lastID),
		CreatedAt:  now,
		UpdatedAt:  now,
		UserID:     r.UserID,
		PromoterID: r.PromoterID,
		CodeUsed:   r.CodeUsed,
		IPHash:     r.IPHash,
		Suspicious: r.Suspicious,
	}, nil
}

func (c *vasClient) GetPromotionRegistrationByUser(ctx context.Context, userID int) (*PromotionRegistration, error) {
	query, args := c.rebind(
		`SELECT `+promotionRegistrationColumns+` FROM promotion_registrations WHERE user_id = ? LIMIT 1`, userID,
	)
	regs, err := c.queryPromotionRegistrations(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(regs) == 0 {
		return nil, ErrPromotionRegistrationNotFound
	}
	return regs[0], nil
}

func (c *vasClient) ListPromotionRegistrations(ctx context.Context, args *PromotionRegistrationListArgs) (*PromotionRegistrationListResult, error) {
	var (
		where     []string
		queryArgs []any
	)
	if args.PromoterID > 0 {
		where = append(where, "promoter_id = ?")
		queryArgs = append(queryArgs, args.PromoterID)
	}
	if args.UserID > 0 {
		where = append(where, "user_id = ?")
		queryArgs = append(queryArgs, args.UserID)
	}
	whereSQL := "1=1"
	if len(where) > 0 {
		whereSQL = strings.Join(where, " AND ")
	}

	countQuery, countArgs := c.rebind(`SELECT COUNT(*) FROM promotion_registrations WHERE `+whereSQL, queryArgs...)
	total, err := c.count(ctx, countQuery, countArgs...)
	if err != nil {
		return nil, err
	}

	pageSize := args.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		// Hard cap: page_size is a raw query parameter and an unbounded value
		// would let a single request scan the whole table.
		pageSize = 100
	}
	query, finalArgs := c.rebind(
		`SELECT `+promotionRegistrationColumns+` FROM promotion_registrations WHERE `+whereSQL+` ORDER BY id DESC LIMIT ? OFFSET ?`,
		append(queryArgs, pageSize, args.Page*pageSize)...,
	)
	regs, err := c.queryPromotionRegistrations(ctx, query, finalArgs)
	if err != nil {
		return nil, err
	}

	return &PromotionRegistrationListResult{
		Registrations: regs,
		PaginationResults: &PaginationResults{
			TotalItems: total,
			Page:       args.Page,
			PageSize:   pageSize,
		},
	}, nil
}

// CountPromotionRegistrations returns how many invitees registered under the
// promoter.
func (c *vasClient) CountPromotionRegistrations(ctx context.Context, promoterID int) (int, error) {
	return c.count(ctx, `SELECT COUNT(*) FROM promotion_registrations WHERE promoter_id = ?`, promoterID)
}

// HasPromotionRegistrationIP reports whether the given user already has a
// registration record from the supplied IP hash. It is used for self-referral
// suspicion detection.
func (c *vasClient) HasPromotionRegistrationIP(ctx context.Context, userID int, ipHash string) (bool, error) {
	if ipHash == "" {
		return false, nil
	}
	query, args := c.rebind(
		`SELECT COUNT(*) FROM promotion_registrations WHERE user_id = ? AND ip_hash = ?`, userID, ipHash,
	)
	n, err := c.count(ctx, query, args...)
	return n > 0, err
}

// CountConfirmedInvitees returns how many distinct invitees of the promoter
// have at least one confirmed referred order (i.e. paid customers).
func (c *vasClient) CountConfirmedInvitees(ctx context.Context, promoterID int) (int, error) {
	return c.count(ctx,
		`SELECT COUNT(DISTINCT invitee_id) FROM promotion_order_confirms WHERE promoter_id = ? AND confirmed_at IS NOT NULL`,
		promoterID)
}

const promotionRewardColumns = `id, created_at, updated_at, promoter_id, invitee_id, type, order_id, product_name,
cash_percent, cash_amount_minor, days, status, idempotency_key, note, settled_at, reversed_at, reversed_reason,
value_minor, value_remaining`

func scanPromotionReward(rows entsql.ColumnScanner) (*PromotionReward, error) {
	r := &PromotionReward{}
	var (
		orderID    sql.NullInt64
		product    sql.NullString
		note       sql.NullString
		settledAt  sql.NullTime
		reversedAt sql.NullTime
		reason     sql.NullString
	)
	if err := rows.Scan(&r.ID, &r.CreatedAt, &r.UpdatedAt, &r.PromoterID, &r.InviteeID, &r.Type, &orderID, &product,
		&r.CashPercent, &r.CashAmountMinor, &r.Days, &r.Status, &r.IdempotencyKey, &note, &settledAt, &reversedAt, &reason,
		&r.ValueMinor, &r.ValueRemaining); err != nil {
		return nil, fmt.Errorf("failed to scan promotion reward: %w", err)
	}

	if orderID.Valid {
		id := int(orderID.Int64)
		r.OrderID = &id
	}
	r.ProductName = product.String
	r.Note = note.String
	if settledAt.Valid {
		t := settledAt.Time
		r.SettledAt = &t
	}
	if reversedAt.Valid {
		t := reversedAt.Time
		r.ReversedAt = &t
	}
	r.ReversedReason = reason.String
	return r, nil
}

func (c *vasClient) queryPromotionRewards(ctx context.Context, query string, args []any) ([]*PromotionReward, error) {
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query promotion rewards: %w", err)
	}
	defer rows.Close()

	var res []*PromotionReward
	for rows.Next() {
		reward, err := scanPromotionReward(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, reward)
	}
	return res, nil
}

func (c *vasClient) CreatePromotionReward(ctx context.Context, r *PromotionReward) (*PromotionReward, error) {
	now := time.Now()
	query, queryArgs := c.rebind(
		`INSERT INTO promotion_rewards (created_at, updated_at, promoter_id, invitee_id, type, order_id, product_name,
cash_percent, cash_amount_minor, days, status, idempotency_key, note, value_minor, value_remaining)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, now, r.PromoterID, r.InviteeID, r.Type, r.OrderID, r.ProductName,
		r.CashPercent, r.CashAmountMinor, r.Days, r.Status, r.IdempotencyKey, r.Note, r.ValueMinor, r.ValueRemaining,
	)
	lastID, err := c.insertReturningID(ctx, query, queryArgs...)
	if err != nil {
		if isPromotionDuplicateKeyError(err) {
			return nil, ErrPromotionRewardDuplicated
		}
		return nil, fmt.Errorf("failed to create promotion reward: %w", err)
	}

	return &PromotionReward{
		ID:              int(lastID),
		CreatedAt:       now,
		UpdatedAt:       now,
		PromoterID:      r.PromoterID,
		InviteeID:       r.InviteeID,
		Type:            r.Type,
		OrderID:         r.OrderID,
		ProductName:     r.ProductName,
		CashPercent:     r.CashPercent,
		CashAmountMinor: r.CashAmountMinor,
		Days:            r.Days,
		Status:          r.Status,
		IdempotencyKey:  r.IdempotencyKey,
		Note:            r.Note,
		ValueMinor:      r.ValueMinor,
		ValueRemaining:  r.ValueRemaining,
	}, nil
}

func (c *vasClient) GetPromotionRewardByID(ctx context.Context, id int) (*PromotionReward, error) {
	query, args := c.rebind(`SELECT `+promotionRewardColumns+` FROM promotion_rewards WHERE id = ? LIMIT 1`, id)
	rewards, err := c.queryPromotionRewards(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(rewards) == 0 {
		return nil, ErrPromotionRewardNotFound
	}
	return rewards[0], nil
}

func (c *vasClient) ListPromotionRewards(ctx context.Context, args *PromotionRewardListArgs) (*PromotionRewardListResult, error) {
	var (
		where     []string
		queryArgs []any
	)
	if args.PromoterID > 0 {
		where = append(where, "promoter_id = ?")
		queryArgs = append(queryArgs, args.PromoterID)
	}
	if args.InviteeID > 0 {
		where = append(where, "invitee_id = ?")
		queryArgs = append(queryArgs, args.InviteeID)
	}
	if args.Type != "" {
		where = append(where, "type = ?")
		queryArgs = append(queryArgs, args.Type)
	}
	if args.Status != "" {
		where = append(where, "status = ?")
		queryArgs = append(queryArgs, args.Status)
	}
	if args.OrderID > 0 {
		where = append(where, "order_id = ?")
		queryArgs = append(queryArgs, args.OrderID)
	}
	whereSQL := "1=1"
	if len(where) > 0 {
		whereSQL = strings.Join(where, " AND ")
	}

	countQuery, countArgs := c.rebind(`SELECT COUNT(*) FROM promotion_rewards WHERE `+whereSQL, queryArgs...)
	total, err := c.count(ctx, countQuery, countArgs...)
	if err != nil {
		return nil, err
	}

	pageSize := args.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		// Hard cap: page_size is a raw query parameter and an unbounded value
		// would let a single request scan the whole table.
		pageSize = 100
	}
	order := "DESC"
	if strings.EqualFold(string(args.Order), "asc") {
		order = "ASC"
	}

	query, finalArgs := c.rebind(
		`SELECT `+promotionRewardColumns+` FROM promotion_rewards WHERE `+whereSQL+` ORDER BY id `+order+` LIMIT ? OFFSET ?`,
		append(queryArgs, pageSize, args.Page*pageSize)...,
	)
	rewards, err := c.queryPromotionRewards(ctx, query, finalArgs)
	if err != nil {
		return nil, err
	}

	return &PromotionRewardListResult{
		Rewards: rewards,
		PaginationResults: &PaginationResults{
			TotalItems: total,
			Page:       args.Page,
			PageSize:   pageSize,
		},
	}, nil
}

// TransitionPromotionReward atomically moves a reward from one of the expected
// states to a new state. It returns false when the current status no longer
// matches any of the expected ones.
func (c *vasClient) TransitionPromotionReward(ctx context.Context, id int, from []string, to string, extra *PromotionRewardTransition) (bool, error) {
	if extra == nil {
		extra = &PromotionRewardTransition{}
	}
	if len(from) == 0 {
		return false, nil
	}

	now := time.Now()
	var (
		set  []string
		args []any
	)
	set = append(set, "status = ?", "updated_at = ?")
	args = append(args, to, now)
	if extra.Settled {
		set = append(set, "settled_at = ?")
		args = append(args, now)
	}
	if extra.ClearReversal {
		set = append(set, "reversed_at = NULL", "reversed_reason = ''")
	}
	if extra.Note != "" {
		set = append(set, "note = ?")
		args = append(args, extra.Note)
	}
	if to == PromotionRewardStatusReversed {
		set = append(set, "reversed_at = ?")
		args = append(args, now)
	}
	args = append(args, id)
	for _, f := range from {
		args = append(args, f)
	}

	query := `UPDATE promotion_rewards SET ` + strings.Join(set, ", ") + ` WHERE id = ? AND status IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(from)), ",") + `)`
	query, finalArgs := c.rebind(query, args...)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, finalArgs, &res); err != nil {
		return false, fmt.Errorf("failed to transition promotion reward: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// SumPromotionRewards aggregates the reward ledger of one promoter by state.
func (c *vasClient) SumPromotionRewards(ctx context.Context, promoterID int) (*PromotionRewardSummary, error) {
	query, args := c.rebind(
		`SELECT
COALESCE(SUM(CASE WHEN type = 'cash' AND status = 'available' THEN cash_amount_minor ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'cash' AND status = 'frozen' THEN cash_amount_minor ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'cash' AND status = 'locked' THEN cash_amount_minor ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'cash' AND status = 'paid' THEN cash_amount_minor ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'cash' AND status = 'reversed' THEN cash_amount_minor ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'days' AND status = 'granted' THEN days ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'days' AND status = 'pending' THEN days ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'days' AND status = 'available' THEN value_remaining ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'days' AND status = 'pending' THEN value_minor ELSE 0 END), 0)
FROM promotion_rewards WHERE promoter_id = ?`, promoterID,
	)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to sum promotion rewards: %w", err)
	}
	defer rows.Close()

	summary := &PromotionRewardSummary{}
	if !rows.Next() {
		return summary, nil
	}
	if err := rows.Scan(&summary.AvailableMinor, &summary.FrozenMinor, &summary.LockedMinor, &summary.PaidMinor,
		&summary.ReversedMinor, &summary.DaysGranted, &summary.DaysPending,
		&summary.ClaimableValueMinor, &summary.PendingValueMinor); err != nil {
		return nil, fmt.Errorf("failed to scan promotion reward summary: %w", err)
	}
	return summary, nil
}

// ListPromotionRewardsByOrders returns all rewards attached to the given
// orders, grouped by order id.
func (c *vasClient) ListPromotionRewardsByOrders(ctx context.Context, orderIDs []int) (map[int][]*PromotionReward, error) {
	if len(orderIDs) == 0 {
		return map[int][]*PromotionReward{}, nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(orderIDs)), ",")
	queryArgs := make([]any, 0, len(orderIDs))
	for _, id := range orderIDs {
		queryArgs = append(queryArgs, id)
	}
	query, finalArgs := c.rebind(
		`SELECT `+promotionRewardColumns+` FROM promotion_rewards WHERE order_id IN (`+placeholders+`)`, queryArgs...,
	)
	rewards, err := c.queryPromotionRewards(ctx, query, finalArgs)
	if err != nil {
		return nil, err
	}

	res := make(map[int][]*PromotionReward, len(rewards))
	for _, reward := range rewards {
		if reward.OrderID == nil {
			continue
		}
		res[*reward.OrderID] = append(res[*reward.OrderID], reward)
	}
	return res, nil
}

const promotionConfirmColumns = `id, created_at, updated_at, order_id, promoter_id, invitee_id, paid_at, expires_at,
confirmed_at, confirm_source`

func scanPromotionConfirm(rows entsql.ColumnScanner) (*PromotionOrderConfirm, error) {
	cf := &PromotionOrderConfirm{}
	var confirmedAt sql.NullTime
	var source sql.NullString
	if err := rows.Scan(&cf.ID, &cf.CreatedAt, &cf.UpdatedAt, &cf.OrderID, &cf.PromoterID, &cf.InviteeID,
		&cf.PaidAt, &cf.ExpiresAt, &confirmedAt, &source); err != nil {
		return nil, fmt.Errorf("failed to scan promotion order confirm: %w", err)
	}
	if confirmedAt.Valid {
		t := confirmedAt.Time
		cf.ConfirmedAt = &t
	}
	cf.ConfirmSource = source.String
	return cf, nil
}

func (c *vasClient) queryPromotionConfirms(ctx context.Context, query string, args []any) ([]*PromotionOrderConfirm, error) {
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query promotion order confirms: %w", err)
	}
	defer rows.Close()

	var res []*PromotionOrderConfirm
	for rows.Next() {
		cf, err := scanPromotionConfirm(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, cf)
	}
	return res, nil
}

func (c *vasClient) CreatePromotionOrderConfirm(ctx context.Context, cf *PromotionOrderConfirm) (*PromotionOrderConfirm, error) {
	now := time.Now()
	query, queryArgs := c.rebind(
		`INSERT INTO promotion_order_confirms (created_at, updated_at, order_id, promoter_id, invitee_id, paid_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now, now, cf.OrderID, cf.PromoterID, cf.InviteeID, cf.PaidAt, cf.ExpiresAt,
	)
	lastID, err := c.insertReturningID(ctx, query, queryArgs...)
	if err != nil {
		if isPromotionDuplicateKeyError(err) {
			// One order can only have one confirm row; return the existing one.
			return c.GetPromotionOrderConfirmByOrder(ctx, cf.OrderID)
		}
		return nil, fmt.Errorf("failed to create promotion order confirm: %w", err)
	}

	return &PromotionOrderConfirm{
		ID:         int(lastID),
		CreatedAt:  now,
		UpdatedAt:  now,
		OrderID:    cf.OrderID,
		PromoterID: cf.PromoterID,
		InviteeID:  cf.InviteeID,
		PaidAt:     cf.PaidAt,
		ExpiresAt:  cf.ExpiresAt,
	}, nil
}

func (c *vasClient) GetPromotionOrderConfirmByOrder(ctx context.Context, orderID int) (*PromotionOrderConfirm, error) {
	query, args := c.rebind(
		`SELECT `+promotionConfirmColumns+` FROM promotion_order_confirms WHERE order_id = ? LIMIT 1`, orderID,
	)
	cfs, err := c.queryPromotionConfirms(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(cfs) == 0 {
		return nil, ErrPromotionOrderConfirmNotFound
	}
	return cfs[0], nil
}

// ListPromotionOrderConfirmsByOrders returns the confirm rows of the given
// orders, keyed by order id. Missing keys mean the order is not referred.
func (c *vasClient) ListPromotionOrderConfirmsByOrders(ctx context.Context, orderIDs []int) (map[int]*PromotionOrderConfirm, error) {
	if len(orderIDs) == 0 {
		return map[int]*PromotionOrderConfirm{}, nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(orderIDs)), ",")
	queryArgs := make([]any, 0, len(orderIDs))
	for _, id := range orderIDs {
		queryArgs = append(queryArgs, id)
	}
	query, finalArgs := c.rebind(
		`SELECT `+promotionConfirmColumns+` FROM promotion_order_confirms WHERE order_id IN (`+placeholders+`)`, queryArgs...,
	)
	cfs, err := c.queryPromotionConfirms(ctx, query, finalArgs)
	if err != nil {
		return nil, err
	}

	res := make(map[int]*PromotionOrderConfirm, len(cfs))
	for _, cf := range cfs {
		res[cf.OrderID] = cf
	}
	return res, nil
}

// ListDueOrderConfirms returns unconfirmed referred orders whose confirmation
// window has elapsed.
func (c *vasClient) ListDueOrderConfirms(ctx context.Context, now time.Time, limit int) ([]*PromotionOrderConfirm, error) {
	if limit <= 0 {
		limit = 100
	}
	query, args := c.rebind(
		`SELECT `+promotionConfirmColumns+` FROM promotion_order_confirms
WHERE confirmed_at IS NULL AND expires_at <= ? ORDER BY id ASC LIMIT ?`, now, limit,
	)
	return c.queryPromotionConfirms(ctx, query, args)
}

// ListUnsettledConfirmedOrderIDs returns order ids that are already confirmed
// but still carry frozen cash or pending days rewards. Used by the cron to
// retry settlement after a transient failure in settleOrder; without this,
// such rewards would be stranded forever once confirmed_at was written.
func (c *vasClient) ListUnsettledConfirmedOrderIDs(ctx context.Context, limit int) ([]int, error) {
	if limit <= 0 {
		limit = 50
	}
	query, args := c.rebind(
		`SELECT DISTINCT r.order_id FROM promotion_rewards r
JOIN promotion_order_confirms cf ON cf.order_id = r.order_id
WHERE cf.confirmed_at IS NOT NULL
  AND ((r.type = 'cash' AND r.status = 'frozen') OR (r.type = 'days' AND r.status = 'pending'))
ORDER BY r.order_id ASC LIMIT ?`, limit,
	)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list unsettled confirmed orders: %w", err)
	}
	defer rows.Close()
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ConfirmPromotionOrderConfirm atomically confirms a referred order. It
// returns false when the order was already confirmed.
func (c *vasClient) ConfirmPromotionOrderConfirm(ctx context.Context, id int, source string, now time.Time) (bool, error) {
	query, args := c.rebind(
		`UPDATE promotion_order_confirms SET confirmed_at = ?, confirm_source = ?, updated_at = ?
WHERE id = ? AND confirmed_at IS NULL`, now, source, now, id,
	)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return false, fmt.Errorf("failed to confirm promotion order: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

const promotionWithdrawalColumns = `id, created_at, updated_at, promoter_id, amount_minor, method, account, qrcode_id,
status, admin_note, requested_at, handled_at, handled_by`

func scanPromotionWithdrawal(rows entsql.ColumnScanner) (*PromotionWithdrawal, error) {
	w := &PromotionWithdrawal{}
	var (
		qrcodeID  sql.NullInt64
		adminNote sql.NullString
		handledAt sql.NullTime
		handledBy sql.NullInt64
	)
	if err := rows.Scan(&w.ID, &w.CreatedAt, &w.UpdatedAt, &w.PromoterID, &w.AmountMinor, &w.Method, &w.Account,
		&qrcodeID, &w.Status, &adminNote, &w.RequestedAt, &handledAt, &handledBy); err != nil {
		return nil, fmt.Errorf("failed to scan promotion withdrawal: %w", err)
	}

	if qrcodeID.Valid {
		id := int(qrcodeID.Int64)
		w.QrcodeID = &id
	}
	w.AdminNote = adminNote.String
	if handledAt.Valid {
		t := handledAt.Time
		w.HandledAt = &t
	}
	if handledBy.Valid {
		id := int(handledBy.Int64)
		w.HandledBy = &id
	}
	return w, nil
}

func (c *vasClient) queryPromotionWithdrawals(ctx context.Context, query string, args []any) ([]*PromotionWithdrawal, error) {
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query promotion withdrawals: %w", err)
	}
	defer rows.Close()

	var res []*PromotionWithdrawal
	for rows.Next() {
		w, err := scanPromotionWithdrawal(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, w)
	}
	return res, nil
}

func (c *vasClient) CreatePromotionWithdrawal(ctx context.Context, w *PromotionWithdrawal) (*PromotionWithdrawal, error) {
	now := time.Now()
	// Atomic claim: at most one pending withdrawal per promoter. The
	// INSERT...SELECT...WHERE NOT EXISTS prevents a concurrent double-submit
	// from creating two pending rows even though the service pre-check also
	// looks for an active withdrawal (check-then-act is racy on its own).
	query, queryArgs := c.rebind(
		`INSERT INTO promotion_withdrawals (created_at, updated_at, promoter_id, amount_minor, method, account, qrcode_id, status, requested_at)
SELECT ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE NOT EXISTS (
  SELECT 1 FROM promotion_withdrawals WHERE promoter_id = ? AND status = ?
)`,
		now, now, w.PromoterID, w.AmountMinor, w.Method, w.Account, w.QrcodeID,
		PromotionWithdrawalStatusPending, now, w.PromoterID, PromotionWithdrawalStatusPending,
	)
	var lastID int64
	if c.client.Driver().Dialect() == dialect.Postgres {
		pgQuery, pgArgs := c.rebind(query+" RETURNING id", queryArgs...)
		rows := new(entsql.Rows)
		if err := c.client.Driver().Query(ctx, pgQuery, pgArgs, rows); err != nil {
			return nil, fmt.Errorf("failed to create promotion withdrawal: %w", err)
		}
		defer rows.Close()
		if !rows.Next() {
			// WHERE NOT EXISTS filtered the insert: another pending request won.
			return nil, ErrPromotionActiveWithdrawalExists
		}
		if err := rows.Scan(&lastID); err != nil {
			return nil, err
		}
	} else {
		var res sql.Result
		if err := c.client.Driver().Exec(ctx, query, queryArgs, &res); err != nil {
			return nil, fmt.Errorf("failed to create promotion withdrawal: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected == 0 {
			return nil, ErrPromotionActiveWithdrawalExists
		}
		lastID, err = res.LastInsertId()
		if err != nil {
			return nil, err
		}
	}

	return &PromotionWithdrawal{
		ID:          int(lastID),
		CreatedAt:   now,
		UpdatedAt:   now,
		PromoterID:  w.PromoterID,
		AmountMinor: w.AmountMinor,
		Method:      w.Method,
		Account:     w.Account,
		QrcodeID:    w.QrcodeID,
		Status:      PromotionWithdrawalStatusPending,
		RequestedAt: now,
	}, nil
}

// GetActivePromotionWithdrawal returns the pending withdrawal of a promoter,
// or nil when none exists.
func (c *vasClient) GetActivePromotionWithdrawal(ctx context.Context, promoterID int) (*PromotionWithdrawal, error) {
	query, args := c.rebind(
		`SELECT `+promotionWithdrawalColumns+` FROM promotion_withdrawals WHERE promoter_id = ? AND status = ? ORDER BY id DESC LIMIT 1`,
		promoterID, PromotionWithdrawalStatusPending,
	)
	ws, err := c.queryPromotionWithdrawals(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(ws) == 0 {
		return nil, nil
	}
	return ws[0], nil
}

// GetPromotionWithdrawalByID looks up one payout request.
func (c *vasClient) GetPromotionWithdrawalByID(ctx context.Context, id int) (*PromotionWithdrawal, error) {
	query, args := c.rebind(
		`SELECT `+promotionWithdrawalColumns+` FROM promotion_withdrawals WHERE id = ? LIMIT 1`, id,
	)
	ws, err := c.queryPromotionWithdrawals(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(ws) == 0 {
		return nil, ErrPromotionWithdrawalNotFound
	}
	return ws[0], nil
}

func (c *vasClient) ListPromotionWithdrawals(ctx context.Context, args *PromotionWithdrawalListArgs) (*PromotionWithdrawalListResult, error) {
	var (
		where     []string
		queryArgs []any
	)
	if args.PromoterID > 0 {
		where = append(where, "promoter_id = ?")
		queryArgs = append(queryArgs, args.PromoterID)
	}
	if args.Status != "" {
		where = append(where, "status = ?")
		queryArgs = append(queryArgs, args.Status)
	}
	whereSQL := "1=1"
	if len(where) > 0 {
		whereSQL = strings.Join(where, " AND ")
	}

	countQuery, countArgs := c.rebind(`SELECT COUNT(*) FROM promotion_withdrawals WHERE `+whereSQL, queryArgs...)
	total, err := c.count(ctx, countQuery, countArgs...)
	if err != nil {
		return nil, err
	}

	pageSize := args.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		// Hard cap: page_size is a raw query parameter and an unbounded value
		// would let a single request scan the whole table.
		pageSize = 100
	}
	order := "DESC"
	if strings.EqualFold(string(args.Order), "asc") {
		order = "ASC"
	}

	query, finalArgs := c.rebind(
		`SELECT `+promotionWithdrawalColumns+` FROM promotion_withdrawals WHERE `+whereSQL+` ORDER BY id `+order+` LIMIT ? OFFSET ?`,
		append(queryArgs, pageSize, args.Page*pageSize)...,
	)
	ws, err := c.queryPromotionWithdrawals(ctx, query, finalArgs)
	if err != nil {
		return nil, err
	}

	return &PromotionWithdrawalListResult{
		Withdrawals: ws,
		PaginationResults: &PaginationResults{
			TotalItems: total,
			Page:       args.Page,
			PageSize:   pageSize,
		},
	}, nil
}

// TransitionPromotionWithdrawal atomically moves a withdrawal between states.
func (c *vasClient) TransitionPromotionWithdrawal(ctx context.Context, id int, from []string, to string, adminID int, note string) (bool, error) {
	if len(from) == 0 {
		return false, nil
	}

	now := time.Now()
	args := []any{to, note, now, adminID, now, id}
	for _, f := range from {
		args = append(args, f)
	}
	query := `UPDATE promotion_withdrawals SET status = ?, admin_note = ?, handled_at = ?, handled_by = ?, updated_at = ?
WHERE id = ? AND status IN (` + strings.TrimSuffix(strings.Repeat("?,", len(from)), ",") + `)`
	query, finalArgs := c.rebind(query, args...)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, finalArgs, &res); err != nil {
		return false, fmt.Errorf("failed to transition promotion withdrawal: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// SumMonthlyPromotionRewards aggregates confirmed rewards per promoter within
// a natural month, for the reward leaderboard. Days rewards contribute their
// day count; cash rewards their amount. Rows are ranked by the combined score
// cash + days * dayValueMinor.
func (c *vasClient) SumMonthlyPromotionRewards(ctx context.Context, monthStart, monthEnd time.Time, dayValueMinor int64, limit int) ([]*PromotionRankEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	// Attribute a reward to the month it was CONFIRMED (settled_at), not the
	// month the order was paid (created_at). Rewards created in one month but
	// auto-confirmed in the next must count toward the confirmation month;
	// using created_at made them invisible in both months. settled_at is set
	// for every available/granted reward; COALESCE covers legacy rows written
	// before that timestamp existed.
	query, args := c.rebind(
		`SELECT promoter_id,
COALESCE(SUM(CASE WHEN type = 'cash' THEN cash_amount_minor ELSE 0 END), 0),
COALESCE(SUM(CASE WHEN type = 'days' THEN days ELSE 0 END), 0),
COUNT(DISTINCT invitee_id)
FROM promotion_rewards
WHERE status IN ('available', 'locked', 'paid', 'granted') AND COALESCE(settled_at, created_at) >= ? AND COALESCE(settled_at, created_at) < ?
GROUP BY promoter_id ORDER BY (COALESCE(SUM(CASE WHEN type = 'cash' THEN cash_amount_minor ELSE 0 END), 0) + COALESCE(SUM(CASE WHEN type = 'days' THEN days ELSE 0 END), 0) * ?) DESC LIMIT ?`,
		monthStart, monthEnd, dayValueMinor, limit,
	)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to sum monthly promotion rewards: %w", err)
	}
	defer rows.Close()

	var res []*PromotionRankEntry
	for rows.Next() {
		entry := &PromotionRankEntry{}
		if err := rows.Scan(&entry.PromoterID, &entry.CashMinor, &entry.Days, &entry.Invitees); err != nil {
			return nil, fmt.Errorf("failed to scan promotion rank entry: %w", err)
		}
		res = append(res, entry)
	}
	return res, nil
}

// DeductPromotionRewardValue atomically consumes part of a days reward's
// remaining value. The conditional UPDATE guarantees the reward still holds
// enough value and is in one of the expected states, so concurrent claims
// cannot overspend the pool. Returns false when no row matched.
func (c *vasClient) DeductPromotionRewardValue(ctx context.Context, rewardID int, statuses []string, amount int64) (bool, error) {
	if len(statuses) == 0 {
		return false, nil
	}
	now := time.Now()
	args := []any{amount, now, rewardID}
	statusClause := ""
	for _, s := range statuses {
		statusClause += "?,"
		args = append(args, s)
	}
	query := `UPDATE promotion_rewards SET value_remaining = value_remaining - ?, updated_at = ?
WHERE id = ? AND status IN (` + strings.TrimSuffix(statusClause, ",") + `) AND value_remaining >= ?`
	args = append(args, amount)
	query, finalArgs := c.rebind(query, args...)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, finalArgs, &res); err != nil {
		return false, fmt.Errorf("failed to deduct promotion reward value: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// RestorePromotionRewardValue credits value back to a days reward, e.g. when
// a claim is revoked or a replaced group's leftover days are converted back
// into the value pool.
func (c *vasClient) RestorePromotionRewardValue(ctx context.Context, rewardID int, amount int64) error {
	if amount <= 0 {
		return nil
	}
	query, args := c.rebind(
		`UPDATE promotion_rewards SET value_remaining = value_remaining + ?, updated_at = ? WHERE id = ?`,
		amount, time.Now(), rewardID,
	)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to restore promotion reward value: %w", err)
	}
	return nil
}

// ListPromotionDaysRewardsMissingValue returns days rewards that were created
// before the value pool existed (value_minor = 0) and still need a backfill.
func (c *vasClient) ListPromotionDaysRewardsMissingValue(ctx context.Context, limit int) ([]*PromotionReward, error) {
	if limit <= 0 {
		limit = 100
	}
	query, args := c.rebind(
		`SELECT `+promotionRewardColumns+` FROM promotion_rewards
WHERE type = 'days' AND status IN ('pending', 'available') AND value_minor <= 0 ORDER BY id LIMIT ?`,
		limit,
	)
	return c.queryPromotionRewards(ctx, query, args)
}

// UpdatePromotionRewardValue writes the backfilled value snapshot onto a
// legacy days reward.
func (c *vasClient) UpdatePromotionRewardValue(ctx context.Context, rewardID int, valueMinor int64) error {
	query, args := c.rebind(
		`UPDATE promotion_rewards SET value_minor = ?, value_remaining = ?, updated_at = ? WHERE id = ?`,
		valueMinor, valueMinor, time.Now(), rewardID,
	)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to update promotion reward value: %w", err)
	}
	return nil
}

const promotionClaimColumns = `id, created_at, updated_at, promoter_id, reward_id, order_id, product_type,
product_id, product_name, spec_days, value_spent, group_switch, previous_group_id, converted_value, note, status`

func scanPromotionClaim(rows entsql.ColumnScanner) (*PromotionClaim, error) {
	cl := &PromotionClaim{}
	var (
		orderID sql.NullInt64
		product sql.NullString
		note    sql.NullString
	)
	if err := rows.Scan(&cl.ID, &cl.CreatedAt, &cl.UpdatedAt, &cl.PromoterID, &cl.RewardID, &orderID, &cl.ProductType,
		&cl.ProductID, &product, &cl.SpecDays, &cl.ValueSpent, &cl.GroupSwitch, &cl.PreviousGroupID,
		&cl.ConvertedValue, &note, &cl.Status); err != nil {
		return nil, fmt.Errorf("failed to scan promotion claim: %w", err)
	}
	if orderID.Valid {
		id := int(orderID.Int64)
		cl.OrderID = &id
	}
	cl.ProductName = product.String
	cl.Note = note.String
	return cl, nil
}

func (c *vasClient) queryPromotionClaims(ctx context.Context, query string, args []any) ([]*PromotionClaim, error) {
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query promotion claims: %w", err)
	}
	defer rows.Close()

	var res []*PromotionClaim
	for rows.Next() {
		claim, err := scanPromotionClaim(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, claim)
	}
	return res, nil
}

// CreatePromotionClaim records one value-pool redemption.
func (c *vasClient) CreatePromotionClaim(ctx context.Context, cl *PromotionClaim) (*PromotionClaim, error) {
	now := time.Now()
	query, queryArgs := c.rebind(
		`INSERT INTO promotion_claims (created_at, updated_at, promoter_id, reward_id, order_id, product_type,
product_id, product_name, spec_days, value_spent, group_switch, previous_group_id, converted_value, note, status)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, now, cl.PromoterID, cl.RewardID, cl.OrderID, cl.ProductType,
		cl.ProductID, cl.ProductName, cl.SpecDays, cl.ValueSpent, cl.GroupSwitch, cl.PreviousGroupID,
		cl.ConvertedValue, cl.Note, cl.Status,
	)
	lastID, err := c.insertReturningID(ctx, query, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("failed to create promotion claim: %w", err)
	}

	return &PromotionClaim{
		ID:              int(lastID),
		CreatedAt:       now,
		UpdatedAt:       now,
		PromoterID:      cl.PromoterID,
		RewardID:        cl.RewardID,
		OrderID:         cl.OrderID,
		ProductType:     cl.ProductType,
		ProductID:       cl.ProductID,
		ProductName:     cl.ProductName,
		SpecDays:        cl.SpecDays,
		ValueSpent:      cl.ValueSpent,
		GroupSwitch:     cl.GroupSwitch,
		PreviousGroupID: cl.PreviousGroupID,
		ConvertedValue:  cl.ConvertedValue,
		Note:            cl.Note,
		Status:          cl.Status,
	}, nil
}

// GetPromotionClaimByID looks up one claim.
func (c *vasClient) GetPromotionClaimByID(ctx context.Context, id int) (*PromotionClaim, error) {
	query, args := c.rebind(`SELECT `+promotionClaimColumns+` FROM promotion_claims WHERE id = ? LIMIT 1`, id)
	claims, err := c.queryPromotionClaims(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if len(claims) == 0 {
		return nil, ErrPromotionClaimNotFound
	}
	return claims[0], nil
}

// ListPromotionClaims lists claims with filters, newest first.
func (c *vasClient) ListPromotionClaims(ctx context.Context, args *PromotionClaimListArgs) (*PromotionClaimListResult, error) {
	if args == nil {
		args = &PromotionClaimListArgs{}
	}

	var (
		where     []string
		queryArgs []any
	)
	if args.PromoterID > 0 {
		where = append(where, "promoter_id = ?")
		queryArgs = append(queryArgs, args.PromoterID)
	}
	if args.RewardID > 0 {
		where = append(where, "reward_id = ?")
		queryArgs = append(queryArgs, args.RewardID)
	}
	if args.Status != "" {
		where = append(where, "status = ?")
		queryArgs = append(queryArgs, args.Status)
	}
	whereSQL := "1=1"
	if len(where) > 0 {
		whereSQL = strings.Join(where, " AND ")
	}

	countQuery, countArgs := c.rebind(`SELECT COUNT(*) FROM promotion_claims WHERE `+whereSQL, queryArgs...)
	total, err := c.count(ctx, countQuery, countArgs...)
	if err != nil {
		return nil, err
	}

	pageSize := args.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	query, finalArgs := c.rebind(
		`SELECT `+promotionClaimColumns+` FROM promotion_claims WHERE `+whereSQL+` ORDER BY id DESC LIMIT ? OFFSET ?`,
		append(queryArgs, pageSize, args.Page*pageSize)...,
	)
	claims, err := c.queryPromotionClaims(ctx, query, finalArgs)
	if err != nil {
		return nil, err
	}
	return &PromotionClaimListResult{
		Claims: claims,
		PaginationResults: &PaginationResults{
			TotalItems: total,
			Page:       args.Page,
			PageSize:   pageSize,
		},
	}, nil
}

// TransitionPromotionClaim atomically moves a claim between states, e.g.
// admin revocation (active -> revoked).
func (c *vasClient) TransitionPromotionClaim(ctx context.Context, id int, from []string, to string, note string) (bool, error) {
	if len(from) == 0 {
		return false, nil
	}
	now := time.Now()
	set := []string{"status = ?", "updated_at = ?"}
	args := []any{to, now}
	if note != "" {
		set = append(set, "note = ?")
		args = append(args, note)
	}
	args = append(args, id)
	for _, f := range from {
		args = append(args, f)
	}

	query := `UPDATE promotion_claims SET ` + strings.Join(set, ", ") + ` WHERE id = ? AND status IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(from)), ",") + `)`
	query, finalArgs := c.rebind(query, args...)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, finalArgs, &res); err != nil {
		return false, fmt.Errorf("failed to transition promotion claim: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// PromotionQRCode links a promoter to a payout QR code image archived in the
// admin-configured drive. Independent from the refund QR code archive so the
// promotion payout flow has its own storage location and limits.
type PromotionQRCode struct {
	ID        int       `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UserID    int       `json:"user_id"`
	FileID    int64     `json:"file_id"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Mime      string    `json:"mime"`
}

const promotionQrcodeColumns = `id, created_at, user_id, file_id, path, size, mime`

func (c *vasClient) CreatePromotionQRCode(ctx context.Context, code *PromotionQRCode) (*PromotionQRCode, error) {
	now := time.Now()
	query, args := c.rebind(
		`INSERT INTO promotion_qrcodes (created_at, updated_at, user_id, file_id, path, size, mime)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now, now, code.UserID, code.FileID, code.Path, code.Size, code.Mime)
	lastID, err := c.insertReturningID(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to create promotion qr code: %w", err)
	}
	code.ID = int(lastID)
	code.CreatedAt = now
	return code, nil
}

func (c *vasClient) promotionQrcodeScan(rows *entsql.Rows) (*PromotionQRCode, error) {
	var q PromotionQRCode
	if err := rows.Scan(&q.ID, &q.CreatedAt, &q.UserID, &q.FileID, &q.Path, &q.Size, &q.Mime); err != nil {
		return nil, err
	}
	return &q, nil
}

func (c *vasClient) ListPromotionQRCodes(ctx context.Context, userID int) ([]*PromotionQRCode, error) {
	query, args := c.rebind(
		`SELECT `+promotionQrcodeColumns+` FROM promotion_qrcodes WHERE user_id = ? AND deleted_at IS NULL ORDER BY id DESC`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list promotion qr codes: %w", err)
	}
	defer rows.Close()

	res := make([]*PromotionQRCode, 0, 4)
	for rows.Next() {
		q, err := c.promotionQrcodeScan(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, q)
	}
	return res, rows.Err()
}

// GetPromotionQRCode looks up one QR code with an ownership filter.
func (c *vasClient) GetPromotionQRCode(ctx context.Context, id, userID int) (*PromotionQRCode, error) {
	query, args := c.rebind(
		`SELECT `+promotionQrcodeColumns+` FROM promotion_qrcodes WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, id, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get promotion qr code: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, ErrPromotionQRCodeNotFound
	}
	return c.promotionQrcodeScan(rows)
}

// GetPromotionQRCodeByID looks up one QR code without an ownership filter;
// callers (admin preview) enforce access themselves. Soft-deleted rows are
// still returned on purpose: historical withdrawal rows keep referencing the
// code, and the physical file stays in the archive drive, so admins must be
// able to re-render the image of an already-reviewed payout.
func (c *vasClient) GetPromotionQRCodeByID(ctx context.Context, id int) (*PromotionQRCode, error) {
	query, args := c.rebind(
		`SELECT `+promotionQrcodeColumns+` FROM promotion_qrcodes WHERE id = ?`, id)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get promotion qr code: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, ErrPromotionQRCodeNotFound
	}
	return c.promotionQrcodeScan(rows)
}

func (c *vasClient) DeletePromotionQRCode(ctx context.Context, id, userID int) error {
	now := time.Now()
	query, args := c.rebind(
		`UPDATE promotion_qrcodes SET deleted_at = ?, updated_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		now, now, id, userID)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to delete promotion qr code: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrPromotionQRCodeNotFound
	}
	return nil
}

func (c *vasClient) CountPromotionQRCodes(ctx context.Context, userID int) (int, error) {
	query, args := c.rebind(
		`SELECT COUNT(*) FROM promotion_qrcodes WHERE user_id = ? AND deleted_at IS NULL`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return 0, fmt.Errorf("failed to count promotion qr codes: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var n int
	if err := rows.Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
