package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/ent"
)

var (
	// ErrRealnameTemplateNotFound is returned when a template does not exist.
	ErrRealnameTemplateNotFound = errors.New("realname template not found")
	// ErrRealnameVerificationNotFound is returned when a verification record
	// does not exist.
	ErrRealnameVerificationNotFound = errors.New("realname verification not found")
)

// Realname verification statuses.
const (
	RealnameStatusPending        = "pending"
	RealnameStatusPendingPayment = "pending_payment"
	RealnameStatusProcessing     = "processing"
	RealnameStatusVerified       = "verified"
	RealnameStatusRejected       = "rejected"
	RealnameStatusExpired        = "expired"
	RealnameStatusRevoked        = "revoked"
)

// Realname price units.
const (
	RealnamePriceUnitCredit  = "credit"
	RealnamePriceUnitBalance = "balance"
	RealnamePriceUnitPayment = "payment"
)

// RealnameTemplate is an administrator-defined verification template.
type RealnameTemplate struct {
	ID          int       `json:"id"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
	UpdatedAt   time.Time `json:"updated_at,omitempty"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Provider    string    `json:"provider"`
	Methods     []string  `json:"methods"`
	Price       int64     `json:"price"`
	PriceUnit   string    `json:"price_unit"`
	PriceMark   string    `json:"price_mark,omitempty"`
	FreeCount   int       `json:"free_count"`
	ValidMonths int       `json:"valid_months"`
	H5Type      int       `json:"h5_type"`
	Notice      string    `json:"notice,omitempty"`
	Sort        int       `json:"sort"`
	// PreviewRequired additionally gates viewer sessions on verification.
	PreviewRequired bool `json:"preview_required"`
	Enabled         bool `json:"enabled"`
}

// RealnameVerification is a single verification attempt of a user.
type RealnameVerification struct {
	ID            int        `json:"id"`
	CreatedAt     time.Time  `json:"created_at,omitempty"`
	UpdatedAt     time.Time  `json:"updated_at,omitempty"`
	UserID        int        `json:"user_id"`
	TemplateID    int        `json:"template_id"`
	Provider      string     `json:"provider"`
	Method        string     `json:"method"`
	Status        string     `json:"status"`
	RealNameEnc   string     `json:"-"`
	RealNameMask  string     `json:"real_name_mask,omitempty"`
	IDCardEnc     string     `json:"-"`
	IDCardMask    string     `json:"id_card_mask,omitempty"`
	IDCardValidTo *time.Time `json:"id_card_valid_to,omitempty"`
	Token         string     `json:"-"`
	ProviderRef   string     `json:"provider_ref,omitempty"`
	OrderID       int        `json:"order_id,omitempty"`
	Fee           int64      `json:"fee"`
	VerifiedAt    *time.Time `json:"verified_at,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	FailReason    string     `json:"fail_reason,omitempty"`
	Extra         string     `json:"-"`
	UserName      string     `json:"user_name,omitempty"`
	UserEmail     string     `json:"user_email,omitempty"`
}

// RealnameOperationLog is one audit entry of a verification record.
type RealnameOperationLog struct {
	ID             int       `json:"id"`
	VerificationID int       `json:"verification_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	Action         string    `json:"action"`
	Detail         string    `json:"detail,omitempty"`
	OperatorID     int       `json:"operator_id,omitempty"`
}

// ExpiringVerification is a verified record approaching (or past) expiry.
type ExpiringVerification struct {
	ID           int
	UserID       int
	Email        string
	Nick         string
	RealNameMask string
	ExpiresAt    time.Time
}

// RealnameVerificationFilter narrows down verification list queries.
type RealnameVerificationFilter struct {
	UserID     int
	TemplateID int
	Status     string
	Keyword    string
	Page       int
	PageSize   int
	// GroupByUser collapses the list to one row per user (their newest attempt).
	// It is off by default so an older client, which still operates on record
	// ids, keeps the flat list.
	GroupByUser bool
}

// RealnameClient stores real-name templates and verification records.
type RealnameClient interface {
	ListTemplates(ctx context.Context, onlyEnabled bool) ([]*RealnameTemplate, error)
	GetTemplate(ctx context.Context, id int) (*RealnameTemplate, error)
	CreateTemplate(ctx context.Context, t *RealnameTemplate) (*RealnameTemplate, error)
	UpdateTemplate(ctx context.Context, t *RealnameTemplate) error
	DeleteTemplate(ctx context.Context, id int) error

	GetLatestVerification(ctx context.Context, userID int) (*RealnameVerification, error)
	// GetActiveVerifiedVerification returns a verified record that has not
	// expired, regardless of whether newer failed/cancelled attempts exist.
	GetActiveVerifiedVerification(ctx context.Context, userID int) (*RealnameVerification, error)
	// GetLatestVerifiedHistory returns the newest record that actually passed
	// verification, even if it was later revoked or reset. Legacy-file exemption
	// needs its verified_at, which a newer pending/reset row no longer carries.
	GetLatestVerifiedHistory(ctx context.Context, userID int) (*RealnameVerification, error)
	// ActiveVerifiedUsers maps user ids to the id of their still-valid verified
	// record, so the list can mark holders even when their newest attempt failed.
	ActiveVerifiedUsers(ctx context.Context, userIDs []int, now time.Time) (map[int]int, error)
	GetVerification(ctx context.Context, id int) (*RealnameVerification, error)
	GetVerificationByToken(ctx context.Context, token string) (*RealnameVerification, error)
	CountVerifications(ctx context.Context, userID int, status string) (int, error)
	// CountVerifiedHistory counts how many times a template's verification
	// actually succeeded for a user. Free quotas must not reset just because an
	// admin revoked or reset the record afterwards.
	CountVerifiedHistory(ctx context.Context, userID int, templateID int) (int, error)
	CreateVerification(ctx context.Context, v *RealnameVerification) (*RealnameVerification, error)
	UpdateVerification(ctx context.Context, v *RealnameVerification) error
	// UpdateVerificationExtra rewrites only the free-form extra JSON. It is used
	// where a caller must persist bookkeeping (an upgrade marker) without
	// clobbering status/token fields that a concurrent admin action may have
	// changed since the record was read.
	UpdateVerificationExtra(ctx context.Context, id int, extra string) error
	// UpdateVerificationStatusFrom atomically moves a record from one status to
	// another (binding the given order id) only while it still holds fromStatus.
	// It reports whether the row was updated, so a caller can distinguish its own
	// transition from a concurrent admin change and avoid resurrecting a record
	// that was just revoked or reset.
	UpdateVerificationStatusFrom(ctx context.Context, id int, from, to string, orderID int) (bool, error)
	ListVerifications(ctx context.Context, filter RealnameVerificationFilter) ([]*RealnameVerification, int, error)
	ListExpiringVerifications(ctx context.Context, from, to time.Time) ([]*ExpiringVerification, error)
	// ListExpiredVerifiedUsers returns ids of users still holding a verified record
	// whose validity window has ended. The expiry job uses it to revert the group
	// upgrade that record granted.
	ListExpiredVerifiedUsers(ctx context.Context, now time.Time, limit int) ([]int, error)
	// ExpireVerifiedBefore flips a user's ended verified records to "expired" so
	// the next expiry run no longer returns them. verified_at is untouched, so the
	// free-quota count and legacy-file exemption stay intact.
	ExpireVerifiedBefore(ctx context.Context, userID int, now time.Time) error
	AddLog(ctx context.Context, verificationID, userID, operatorID int, action, detail string) error
	ListLogs(ctx context.Context, verificationID int) ([]*RealnameOperationLog, error)
	// ListLogsByUser returns the newest operation logs of every record owned by
	// a user, which backs the per-user detail view.
	ListLogsByUser(ctx context.Context, userID int, limit int) ([]*RealnameOperationLog, error)
	// ListVerificationsByUser returns all records of one user, newest first.
	ListVerificationsByUser(ctx context.Context, userID int, limit int) ([]*RealnameVerification, error)
	// ListPendingPaymentVerifications returns unpaid records that are already bound
	// to an order and were created after the given time, oldest first. The
	// background sync pushes them through the gateway again so a payment completed
	// while the buyer's page was closed still gets fulfilled.
	ListPendingPaymentVerifications(ctx context.Context, createdAfter time.Time, limit int) ([]*RealnameVerification, error)
	PurgeLogsBefore(ctx context.Context, before time.Time) (int64, error)
}

// NewRealnameClient creates a RealnameClient backed by SQL so that the
// additive tables do not require regenerating ent code.
func NewRealnameClient(client *ent.Client) RealnameClient {
	return &realnameClient{client: client}
}

type realnameClient struct {
	client *ent.Client
}

func (c *realnameClient) ListTemplates(ctx context.Context, onlyEnabled bool) ([]*RealnameTemplate, error) {
	query := `SELECT id, created_at, updated_at, name, description, provider, methods, price, price_unit,
COALESCE(price_mark, ''), free_count, valid_months, h5_type, COALESCE(notice, ''), sort, preview_required, enabled
FROM realname_templates WHERE deleted_at IS NULL`
	if onlyEnabled {
		query += ` AND enabled = true`
	}
	query += ` ORDER BY sort ASC, id ASC`

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, []any{}, rows); err != nil {
		return nil, fmt.Errorf("failed to list realname templates: %w", err)
	}
	defer rows.Close()

	var res []*RealnameTemplate
	for rows.Next() {
		t, err := scanRealnameTemplate(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, t)
	}
	return res, rows.Err()
}

func (c *realnameClient) GetTemplate(ctx context.Context, id int) (*RealnameTemplate, error) {
	query, args := c.rebind(`SELECT id, created_at, updated_at, name, description, provider, methods, price, price_unit,
COALESCE(price_mark, ''), free_count, valid_months, h5_type, COALESCE(notice, ''), sort, preview_required, enabled
FROM realname_templates WHERE id = ? AND deleted_at IS NULL`, id)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get realname template: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, ErrRealnameTemplateNotFound
	}
	return scanRealnameTemplate(rows.ColumnScanner)
}

func (c *realnameClient) CreateTemplate(ctx context.Context, t *RealnameTemplate) (*RealnameTemplate, error) {
	methods, err := json.Marshal(t.Methods)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal template methods: %w", err)
	}

	now := time.Now()
	id, err := c.insertReturningID(ctx, `INSERT INTO realname_templates
(created_at, updated_at, name, description, provider, methods, price, price_unit, price_mark, free_count, valid_months, h5_type, notice, sort, preview_required, enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, now, t.Name, t.Description, t.Provider, string(methods), t.Price, t.PriceUnit, t.PriceMark,
		t.FreeCount, t.ValidMonths, t.H5Type, t.Notice, t.Sort, t.PreviewRequired, t.Enabled)
	if err != nil {
		return nil, fmt.Errorf("failed to create realname template: %w", err)
	}

	t.ID = int(id)
	t.CreatedAt = now
	t.UpdatedAt = now
	return t, nil
}

func (c *realnameClient) UpdateTemplate(ctx context.Context, t *RealnameTemplate) error {
	methods, err := json.Marshal(t.Methods)
	if err != nil {
		return fmt.Errorf("failed to marshal template methods: %w", err)
	}

	query, args := c.rebind(`UPDATE realname_templates SET updated_at = ?, name = ?, description = ?, provider = ?,
methods = ?, price = ?, price_unit = ?, price_mark = ?, free_count = ?, valid_months = ?, h5_type = ?, notice = ?, sort = ?, preview_required = ?, enabled = ?
WHERE id = ? AND deleted_at IS NULL`,
		time.Now(), t.Name, t.Description, t.Provider, string(methods), t.Price, t.PriceUnit, t.PriceMark,
		t.FreeCount, t.ValidMonths, t.H5Type, t.Notice, t.Sort, t.PreviewRequired, t.Enabled, t.ID)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to update realname template: %w", err)
	}
	return nil
}

func (c *realnameClient) DeleteTemplate(ctx context.Context, id int) error {
	query, args := c.rebind(`UPDATE realname_templates SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		time.Now(), time.Now(), id)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to delete realname template: %w", err)
	}
	return nil
}

func (c *realnameClient) GetLatestVerification(ctx context.Context, userID int) (*RealnameVerification, error) {
	query, args := c.rebind(`SELECT id, created_at, updated_at, user_id, template_id, provider, method, status,
COALESCE(real_name_enc, ''), COALESCE(real_name_mask, ''), COALESCE(id_card_enc, ''), COALESCE(id_card_mask, ''),
id_card_valid_to, COALESCE(token, ''), COALESCE(provider_ref, ''), COALESCE(order_id, 0), fee, verified_at, expires_at,
COALESCE(fail_reason, ''), COALESCE(extra, '')
FROM realname_verifications WHERE user_id = ? AND deleted_at IS NULL ORDER BY id DESC LIMIT 1`, userID)
	return c.queryOneVerification(ctx, query, args)
}

// GetActiveVerifiedVerification returns the newest verified record that is
// still valid. A later failed or cancelled attempt must not revoke a holder's
// real-name status, so callers that decide "is this user verified" should use
// this instead of GetLatestVerification.
func (c *realnameClient) GetActiveVerifiedVerification(ctx context.Context, userID int) (*RealnameVerification, error) {
	query, args := c.rebind(`SELECT id, created_at, updated_at, user_id, template_id, provider, method, status,
COALESCE(real_name_enc, ''), COALESCE(real_name_mask, ''), COALESCE(id_card_enc, ''), COALESCE(id_card_mask, ''),
id_card_valid_to, COALESCE(token, ''), COALESCE(provider_ref, ''), COALESCE(order_id, 0), fee, verified_at, expires_at,
COALESCE(fail_reason, ''), COALESCE(extra, '')
FROM realname_verifications
WHERE user_id = ? AND deleted_at IS NULL AND status = ?
AND (expires_at IS NULL OR expires_at > ?)
ORDER BY id DESC LIMIT 1`, userID, RealnameStatusVerified, time.Now())
	row, err := c.queryOneVerification(ctx, query, args)
	if errors.Is(err, ErrRealnameVerificationNotFound) {
		// "No valid record" is a normal answer, not a failure: callers decide the
		// next step from (nil, nil). Reporting it as an error made every
		// first-time verification fail with a 50001.
		return nil, nil
	}
	return row, err
}

// GetLatestVerifiedHistory returns the newest record that went through a
// successful verification. A later reset clears verified_at on that row, so
// this may return an older revoked record whose timestamp is still intact.
func (c *realnameClient) GetLatestVerifiedHistory(ctx context.Context, userID int) (*RealnameVerification, error) {
	query, args := c.rebind(`SELECT id, created_at, updated_at, user_id, template_id, provider, method, status,
COALESCE(real_name_enc, ''), COALESCE(real_name_mask, ''), COALESCE(id_card_enc, ''), COALESCE(id_card_mask, ''),
id_card_valid_to, COALESCE(token, ''), COALESCE(provider_ref, ''), COALESCE(order_id, 0), fee, verified_at, expires_at,
COALESCE(fail_reason, ''), COALESCE(extra, '')
FROM realname_verifications
WHERE user_id = ? AND deleted_at IS NULL AND verified_at IS NOT NULL
ORDER BY id DESC LIMIT 1`, userID)
	return c.queryOneVerification(ctx, query, args)
}

// ActiveVerifiedUsers returns, for each requested user, the id of their newest
// verified record that has not expired. Users without one are absent from the
// map. It is used by the admin list to mark holders in a single query.
func (c *realnameClient) ActiveVerifiedUsers(ctx context.Context, userIDs []int, now time.Time) (map[int]int, error) {
	res := make(map[int]int, len(userIDs))
	if len(userIDs) == 0 {
		return res, nil
	}

	placeholders := make([]string, len(userIDs))
	args := make([]any, 0, len(userIDs)+2)
	for i, id := range userIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	args = append(args, RealnameStatusVerified, now)

	query, qargs := c.rebind(`SELECT user_id, MAX(id) FROM realname_verifications
WHERE user_id IN (`+strings.Join(placeholders, ",")+`) AND deleted_at IS NULL
AND status = ? AND (expires_at IS NULL OR expires_at > ?)
GROUP BY user_id`, args...)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, qargs, rows); err != nil {
		return nil, fmt.Errorf("failed to list active realname verifications: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var userID, verificationID int
		if err := rows.Scan(&userID, &verificationID); err != nil {
			return nil, err
		}
		res[userID] = verificationID
	}
	return res, rows.Err()
}

func (c *realnameClient) GetVerification(ctx context.Context, id int) (*RealnameVerification, error) {
	query, args := c.rebind(`SELECT id, created_at, updated_at, user_id, template_id, provider, method, status,
COALESCE(real_name_enc, ''), COALESCE(real_name_mask, ''), COALESCE(id_card_enc, ''), COALESCE(id_card_mask, ''),
id_card_valid_to, COALESCE(token, ''), COALESCE(provider_ref, ''), COALESCE(order_id, 0), fee, verified_at, expires_at,
COALESCE(fail_reason, ''), COALESCE(extra, '')
FROM realname_verifications WHERE id = ? AND deleted_at IS NULL`, id)
	return c.queryOneVerification(ctx, query, args)
}

func (c *realnameClient) GetVerificationByToken(ctx context.Context, token string) (*RealnameVerification, error) {
	query, args := c.rebind(`SELECT id, created_at, updated_at, user_id, template_id, provider, method, status,
COALESCE(real_name_enc, ''), COALESCE(real_name_mask, ''), COALESCE(id_card_enc, ''), COALESCE(id_card_mask, ''),
id_card_valid_to, COALESCE(token, ''), COALESCE(provider_ref, ''), COALESCE(order_id, 0), fee, verified_at, expires_at,
COALESCE(fail_reason, ''), COALESCE(extra, '')
FROM realname_verifications WHERE token = ? AND deleted_at IS NULL LIMIT 1`, token)
	return c.queryOneVerification(ctx, query, args)
}

func (c *realnameClient) queryOneVerification(ctx context.Context, query string, args []any) (*RealnameVerification, error) {
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query realname verification: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, ErrRealnameVerificationNotFound
	}
	return scanRealnameVerification(rows.ColumnScanner)
}

func (c *realnameClient) CountVerifications(ctx context.Context, userID int, status string) (int, error) {
	query := `SELECT COUNT(*) FROM realname_verifications WHERE deleted_at IS NULL AND user_id = ?`
	args := []any{userID}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query, args = c.rebind(query, args...)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return 0, fmt.Errorf("failed to count realname verifications: %w", err)
	}
	defer rows.Close()

	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, fmt.Errorf("failed to scan verification count: %w", err)
		}
	}
	return total, nil
}

// CountVerifiedHistory counts successful verifications of a template for one
// user, regardless of the record's current status. VerifiedAt survives a reset
// so a revoked or restarted record still counts as a used free attempt.
func (c *realnameClient) CountVerifiedHistory(ctx context.Context, userID int, templateID int) (int, error) {
	query, args := c.rebind(`SELECT COUNT(*) FROM realname_verifications
WHERE deleted_at IS NULL AND user_id = ? AND template_id = ? AND verified_at IS NOT NULL`,
		userID, templateID)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return 0, fmt.Errorf("failed to count verified realname history: %w", err)
	}
	defer rows.Close()

	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, fmt.Errorf("failed to scan verified history count: %w", err)
		}
	}
	return total, nil
}

// nullIfEmpty stores an empty string as NULL. The token column is unique, and
// every database treats repeated NULLs as distinct while repeated empty strings
// collide, so pending-payment records (which have no token yet) must use NULL.
func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// jsonOrNull stores empty or malformed JSON as NULL. The extra column is a JSON
// type on MySQL/Postgres, which rejects an empty string with "Invalid JSON
// text" and fails the whole insert/update instead of tolerating it.
func jsonOrNull(s string) any {
	s = strings.TrimSpace(s)
	if s == "" || !json.Valid([]byte(s)) {
		return nil
	}
	return s
}

func (c *realnameClient) CreateVerification(ctx context.Context, v *RealnameVerification) (*RealnameVerification, error) {
	now := time.Now()
	id, err := c.insertReturningID(ctx, `INSERT INTO realname_verifications
(created_at, updated_at, user_id, template_id, provider, method, status, real_name_enc, real_name_mask,
id_card_enc, id_card_mask, id_card_valid_to, token, provider_ref, order_id, fee, verified_at, expires_at, fail_reason, extra)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, now, v.UserID, v.TemplateID, v.Provider, v.Method, v.Status, v.RealNameEnc, v.RealNameMask,
		v.IDCardEnc, v.IDCardMask, v.IDCardValidTo, nullIfEmpty(v.Token), v.ProviderRef, v.OrderID, v.Fee,
		v.VerifiedAt, v.ExpiresAt, v.FailReason, jsonOrNull(v.Extra))
	if err != nil {
		return nil, fmt.Errorf("failed to create realname verification: %w", err)
	}

	v.ID = int(id)
	v.CreatedAt = now
	v.UpdatedAt = now
	return v, nil
}

func (c *realnameClient) UpdateVerification(ctx context.Context, v *RealnameVerification) error {
	query, args := c.rebind(`UPDATE realname_verifications SET updated_at = ?, provider = ?, method = ?, status = ?,
real_name_enc = ?, real_name_mask = ?, id_card_enc = ?, id_card_mask = ?, id_card_valid_to = ?,
token = ?, provider_ref = ?, order_id = ?, fee = ?, verified_at = ?, expires_at = ?, fail_reason = ?, extra = ?
WHERE id = ? AND deleted_at IS NULL`,
		time.Now(), v.Provider, v.Method, v.Status, v.RealNameEnc, v.RealNameMask, v.IDCardEnc, v.IDCardMask,
		v.IDCardValidTo, nullIfEmpty(v.Token), v.ProviderRef, v.OrderID, v.Fee, v.VerifiedAt, v.ExpiresAt, v.FailReason,
		jsonOrNull(v.Extra), v.ID)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to update realname verification: %w", err)
	}
	return nil
}

func (c *realnameClient) UpdateVerificationExtra(ctx context.Context, id int, extra string) error {
	if id <= 0 {
		return nil
	}
	query, args := c.rebind(`UPDATE realname_verifications SET updated_at = ?, extra = ?
WHERE id = ? AND deleted_at IS NULL`, time.Now(), jsonOrNull(extra), id)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to update realname verification extra: %w", err)
	}
	return nil
}

func (c *realnameClient) UpdateVerificationStatusFrom(ctx context.Context, id int, from, to string, orderID int) (bool, error) {
	if id <= 0 {
		return false, nil
	}
	query, args := c.rebind(`UPDATE realname_verifications SET status = ?, order_id = ?, updated_at = ?
WHERE id = ? AND status = ? AND deleted_at IS NULL`, to, orderID, time.Now(), id, from)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return false, fmt.Errorf("failed to transition realname verification status: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to check realname verification transition: %w", err)
	}
	return affected > 0, nil
}

func (c *realnameClient) ListVerifications(ctx context.Context, filter RealnameVerificationFilter) ([]*RealnameVerification, int, error) {
	where := []string{"v.deleted_at IS NULL"}
	var args []any

	if filter.UserID > 0 {
		where = append(where, "v.user_id = ?")
		args = append(args, filter.UserID)
	}
	if filter.TemplateID > 0 {
		where = append(where, "v.template_id = ?")
		args = append(args, filter.TemplateID)
	}
	if filter.Status != "" {
		where = append(where, "v.status = ?")
		args = append(args, filter.Status)
	}
	if filter.Keyword != "" {
		where = append(where, "(u.email LIKE ? OR u.nick LIKE ? OR v.real_name_mask LIKE ?)")
		kw := "%" + filter.Keyword + "%"
		args = append(args, kw, kw, kw)
	}
	// Snapshot the conditions before the per-user collapse is added: without a
	// column filter the row count equals the number of distinct users, which can
	// skip the correlated subquery entirely.
	baseWhere := append([]string(nil), where...)
	baseArgs := append([]any(nil), args...)

	if filter.GroupByUser {
		// Keep only each user's newest attempt so the list reads as one row per
		// person. A correlated subquery keeps this portable across all dialects.
		if filter.Status == RealnameStatusVerified {
			// Filtering by "verified" must surface everyone who still holds a
			// valid verification, even if their newest attempt failed later on.
			where = append(where, `v.id = (
SELECT MAX(v2.id) FROM realname_verifications v2
WHERE v2.user_id = v.user_id AND v2.deleted_at IS NULL
AND v2.status = ? AND (v2.expires_at IS NULL OR v2.expires_at > ?))`)
			args = append(args, RealnameStatusVerified, time.Now())
		} else {
			where = append(where, `v.id = (
SELECT MAX(v2.id) FROM realname_verifications v2
WHERE v2.user_id = v.user_id AND v2.deleted_at IS NULL)`)
		}
	}

	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}

	var countQuery string
	var countArgs []any
	if filter.GroupByUser && filter.Status == "" && filter.Keyword == "" && filter.TemplateID == 0 {
		// No filter depends on "the newest row per user", so counting distinct
		// users matches the grouped page while skipping one subquery per row
		// (measured ~5x faster on a 200k-row table).
		countQuery, countArgs = c.rebind(`SELECT COUNT(DISTINCT v.user_id) FROM realname_verifications v
WHERE `+strings.Join(baseWhere, " AND "), baseArgs...)
	} else {
		countQuery, countArgs = c.rebind(`SELECT COUNT(*) FROM realname_verifications v
LEFT JOIN users u ON u.id = v.user_id WHERE `+strings.Join(where, " AND "), args...)
	}
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, countQuery, countArgs, rows); err != nil {
		return nil, 0, fmt.Errorf("failed to count realname verification list: %w", err)
	}
	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, 0, err
		}
	}
	rows.Close()

	listQuery, listArgs := c.rebind(`SELECT v.id, v.created_at, v.updated_at, v.user_id, v.template_id, v.provider, v.method, v.status,
COALESCE(v.real_name_enc, ''), COALESCE(v.real_name_mask, ''), COALESCE(v.id_card_enc, ''), COALESCE(v.id_card_mask, ''),
v.id_card_valid_to, COALESCE(v.token, ''), COALESCE(v.provider_ref, ''), COALESCE(v.order_id, 0), v.fee,
v.verified_at, v.expires_at, COALESCE(v.fail_reason, ''), COALESCE(v.extra, ''), COALESCE(u.nick, ''), COALESCE(u.email, '')
FROM realname_verifications v LEFT JOIN users u ON u.id = v.user_id
WHERE `+strings.Join(where, " AND ")+` ORDER BY v.id DESC LIMIT ? OFFSET ?`,
		append(args, pageSize, (page-1)*pageSize)...)

	rows = new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, listQuery, listArgs, rows); err != nil {
		return nil, 0, fmt.Errorf("failed to list realname verifications: %w", err)
	}
	defer rows.Close()

	var res []*RealnameVerification
	for rows.Next() {
		v, err := scanRealnameVerificationWithUser(rows.ColumnScanner)
		if err != nil {
			return nil, 0, err
		}
		res = append(res, v)
	}
	return res, total, rows.Err()
}

func (c *realnameClient) ListExpiringVerifications(ctx context.Context, from, to time.Time) ([]*ExpiringVerification, error) {
	query, args := c.rebind(`SELECT v.id, v.user_id, COALESCE(u.email, ''), COALESCE(u.nick, ''),
COALESCE(v.real_name_mask, ''), v.expires_at
FROM realname_verifications v JOIN users u ON u.id = v.user_id
WHERE v.deleted_at IS NULL AND v.status = ? AND v.expires_at IS NOT NULL
AND v.expires_at >= ? AND v.expires_at <= ? AND u.deleted_at IS NULL AND COALESCE(u.email, '') <> ''
ORDER BY v.expires_at ASC LIMIT 500`, RealnameStatusVerified, from, to)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list expiring realname verifications: %w", err)
	}
	defer rows.Close()

	var res []*ExpiringVerification
	for rows.Next() {
		item := &ExpiringVerification{}
		if err := rows.Scan(&item.ID, &item.UserID, &item.Email, &item.Nick, &item.RealNameMask, &item.ExpiresAt); err != nil {
			return nil, fmt.Errorf("failed to scan expiring verification: %w", err)
		}
		res = append(res, item)
	}
	return res, rows.Err()
}

func (c *realnameClient) ListExpiredVerifiedUsers(ctx context.Context, now time.Time, limit int) ([]int, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	query, args := c.rebind(`SELECT DISTINCT user_id FROM realname_verifications
WHERE deleted_at IS NULL AND status = ? AND expires_at IS NOT NULL AND expires_at <= ?
ORDER BY user_id LIMIT ?`, RealnameStatusVerified, now, limit)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list expired realname users: %w", err)
	}
	defer rows.Close()

	var res []int
	for rows.Next() {
		var uid int
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("failed to scan expired realname user: %w", err)
		}
		res = append(res, uid)
	}
	return res, rows.Err()
}

func (c *realnameClient) ExpireVerifiedBefore(ctx context.Context, userID int, now time.Time) error {
	if userID <= 0 {
		return nil
	}
	query, args := c.rebind(`UPDATE realname_verifications SET status = ?, updated_at = ?
WHERE user_id = ? AND deleted_at IS NULL AND status = ? AND expires_at IS NOT NULL AND expires_at <= ?`,
		RealnameStatusExpired, time.Now(), userID, RealnameStatusVerified, now)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to expire realname verifications for user %d: %w", userID, err)
	}
	return nil
}

func (c *realnameClient) AddLog(ctx context.Context, verificationID, userID, operatorID int, action, detail string) error {
	now := time.Now()
	query, args := c.rebind(`INSERT INTO realname_operation_logs
(created_at, updated_at, verification_id, user_id, operator_id, action, detail) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now, now, nullInt(verificationID), nullInt(userID), nullInt(operatorID), action, detail)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to write realname operation log: %w", err)
	}
	return nil
}

// realnameLogLimit caps how many entries a detail view returns. Callback
// failures can be written on every provider retry, so an unbounded read would
// eventually return a huge payload for a single record.
const realnameLogLimit = 200

// ListLogs returns the operation history of a verification, oldest first.
func (c *realnameClient) ListLogs(ctx context.Context, verificationID int) ([]*RealnameOperationLog, error) {
	query, args := c.rebind(`SELECT id, created_at, COALESCE(operator_id, 0), action, COALESCE(detail, '')
FROM realname_operation_logs
WHERE verification_id = ? AND deleted_at IS NULL
ORDER BY id DESC
LIMIT ?`, verificationID, realnameLogLimit)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list realname operation logs: %w", err)
	}
	defer rows.Close()

	var res []*RealnameOperationLog
	for rows.Next() {
		var entry RealnameOperationLog
		if err := rows.Scan(&entry.ID, &entry.CreatedAt, &entry.OperatorID, &entry.Action, &entry.Detail); err != nil {
			return nil, fmt.Errorf("failed to scan realname operation log: %w", err)
		}
		res = append(res, &entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// The query keeps the newest entries; the timeline expects chronological order.
	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	return res, nil
}

// ListVerificationsByUser returns every record of a user, newest first. It
// backs the per-user admin detail view where history must stay visible.
func (c *realnameClient) ListVerificationsByUser(ctx context.Context, userID int, limit int) ([]*RealnameVerification, error) {
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	query, args := c.rebind(`SELECT id, created_at, updated_at, user_id, template_id, provider, method, status,
COALESCE(real_name_enc, ''), COALESCE(real_name_mask, ''), COALESCE(id_card_enc, ''), COALESCE(id_card_mask, ''),
id_card_valid_to, COALESCE(token, ''), COALESCE(provider_ref, ''), COALESCE(order_id, 0), fee, verified_at, expires_at,
COALESCE(fail_reason, ''), COALESCE(extra, '')
FROM realname_verifications
WHERE user_id = ? AND deleted_at IS NULL
ORDER BY id DESC LIMIT ?`, userID, limit)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list realname verifications by user: %w", err)
	}
	defer rows.Close()

	var res []*RealnameVerification
	for rows.Next() {
		v, err := scanRealnameVerification(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, v)
	}
	return res, rows.Err()
}

// ListPendingPaymentVerifications returns records that wait for payment and are
// already bound to an order, oldest first. The background sync uses it to re-check
// those orders with the gateway.
func (c *realnameClient) ListPendingPaymentVerifications(ctx context.Context, createdAfter time.Time, limit int) ([]*RealnameVerification, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query, args := c.rebind(`SELECT id, created_at, updated_at, user_id, template_id, provider, method, status,
COALESCE(real_name_enc, ''), COALESCE(real_name_mask, ''), COALESCE(id_card_enc, ''), COALESCE(id_card_mask, ''),
id_card_valid_to, COALESCE(token, ''), COALESCE(provider_ref, ''), COALESCE(order_id, 0), fee, verified_at, expires_at,
COALESCE(fail_reason, ''), COALESCE(extra, '')
FROM realname_verifications
WHERE deleted_at IS NULL AND status = ? AND COALESCE(order_id, 0) > 0 AND created_at >= ?
ORDER BY id ASC LIMIT ?`, RealnameStatusPendingPayment, createdAfter, limit)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list pending realname payments: %w", err)
	}
	defer rows.Close()

	var res []*RealnameVerification
	for rows.Next() {
		v, err := scanRealnameVerification(rows.ColumnScanner)
		if err != nil {
			return nil, err
		}
		res = append(res, v)
	}
	return res, rows.Err()
}

// ListLogsByUser returns the newest logs of all records owned by a user, oldest
// first. Each entry carries its verification id so the UI can group them.
// "admin_view" entries are excluded on purpose: every detail open writes one,
// and with a bounded window they would push the actual verification history
// (submit / provider errors / revokes) out of view. They stay in the table for
// auditing and are still shown by the single-record detail.
func (c *realnameClient) ListLogsByUser(ctx context.Context, userID int, limit int) ([]*RealnameOperationLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	query, args := c.rebind(`SELECT id, COALESCE(verification_id, 0), created_at, COALESCE(operator_id, 0), action, COALESCE(detail, '')
FROM realname_operation_logs
WHERE user_id = ? AND deleted_at IS NULL AND action <> ?
ORDER BY id DESC
LIMIT ?`, userID, "admin_view", limit)

	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list realname operation logs by user: %w", err)
	}
	defer rows.Close()

	var res []*RealnameOperationLog
	for rows.Next() {
		var entry RealnameOperationLog
		if err := rows.Scan(&entry.ID, &entry.VerificationID, &entry.CreatedAt, &entry.OperatorID, &entry.Action, &entry.Detail); err != nil {
			return nil, fmt.Errorf("failed to scan realname operation log: %w", err)
		}
		res = append(res, &entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	return res, nil
}

// purgeBatchSize bounds a single DELETE so draining a large backlog never
// becomes one long-running transaction that blocks the log table.
const (
	purgeBatchSize  = 5000
	purgeMaxBatches = 20
)

// PurgeLogsBefore deletes operation logs older than the given time. It is used
// by the retention job so the log table does not grow without bound, and it
// works in batches to keep each transaction short.
func (c *realnameClient) PurgeLogsBefore(ctx context.Context, before time.Time) (int64, error) {
	var query string
	if c.client.Driver().Dialect() == dialect.MySQL {
		query = `DELETE FROM realname_operation_logs WHERE created_at < ? LIMIT ?`
	} else {
		// MySQL's "DELETE ... LIMIT" is not portable, a sub-select works on both
		// PostgreSQL and SQLite. Ordering by created_at (not id) is what lets the
		// planner use the realname_logs_created index instead of scanning.
		query = `DELETE FROM realname_operation_logs WHERE id IN (
SELECT id FROM realname_operation_logs WHERE created_at < ? ORDER BY created_at LIMIT ?)`
	}

	var total int64
	for batch := 0; batch < purgeMaxBatches; batch++ {
		q, args := c.rebind(query, before, purgeBatchSize)

		var res sql.Result
		if err := c.client.Driver().Exec(ctx, q, args, &res); err != nil {
			return total, fmt.Errorf("failed to purge realname operation logs: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return total, nil
		}
		total += affected
		if affected < purgeBatchSize {
			break
		}
	}
	return total, nil
}

func nullInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func scanRealnameTemplate(rows entsql.ColumnScanner) (*RealnameTemplate, error) {
	t := &RealnameTemplate{}
	var description, priceMark, notice, methods sql.NullString
	if err := rows.Scan(&t.ID, &t.CreatedAt, &t.UpdatedAt, &t.Name, &description, &t.Provider, &methods,
		&t.Price, &t.PriceUnit, &priceMark, &t.FreeCount, &t.ValidMonths, &t.H5Type, &notice, &t.Sort, &t.PreviewRequired, &t.Enabled); err != nil {
		return nil, fmt.Errorf("failed to scan realname template: %w", err)
	}

	t.Description = description.String
	t.PriceMark = priceMark.String
	t.Notice = notice.String
	if methods.String != "" {
		_ = json.Unmarshal([]byte(methods.String), &t.Methods)
	}
	if t.Methods == nil {
		t.Methods = []string{}
	}
	return t, nil
}

func scanRealnameVerification(rows entsql.ColumnScanner) (*RealnameVerification, error) {
	v := &RealnameVerification{}
	var realNameEnc, realNameMask, idCardEnc, idCardMask, token, providerRef, failReason, extra sql.NullString
	var orderID sql.NullInt64
	var idCardValidTo, verifiedAt, expiresAt sql.NullTime
	if err := rows.Scan(&v.ID, &v.CreatedAt, &v.UpdatedAt, &v.UserID, &v.TemplateID, &v.Provider, &v.Method, &v.Status,
		&realNameEnc, &realNameMask, &idCardEnc, &idCardMask, &idCardValidTo, &token, &providerRef, &orderID,
		&v.Fee, &verifiedAt, &expiresAt, &failReason, &extra); err != nil {
		return nil, fmt.Errorf("failed to scan realname verification: %w", err)
	}

	v.RealNameEnc = realNameEnc.String
	v.RealNameMask = realNameMask.String
	v.IDCardEnc = idCardEnc.String
	v.IDCardMask = idCardMask.String
	v.Token = token.String
	v.ProviderRef = providerRef.String
	v.FailReason = failReason.String
	v.Extra = extra.String
	v.OrderID = int(orderID.Int64)
	if idCardValidTo.Valid {
		t := idCardValidTo.Time
		v.IDCardValidTo = &t
	}
	if verifiedAt.Valid {
		t := verifiedAt.Time
		v.VerifiedAt = &t
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		v.ExpiresAt = &t
	}
	return v, nil
}

// scanRealnameVerificationWithUser scans the admin list variant which joins
// users to expose nickname and email alongside the verification record.
func scanRealnameVerificationWithUser(rows entsql.ColumnScanner) (*RealnameVerification, error) {
	v := &RealnameVerification{}
	var realNameEnc, realNameMask, idCardEnc, idCardMask, token, providerRef, failReason, extra, nick, email sql.NullString
	var orderID sql.NullInt64
	var idCardValidTo, verifiedAt, expiresAt sql.NullTime
	if err := rows.Scan(&v.ID, &v.CreatedAt, &v.UpdatedAt, &v.UserID, &v.TemplateID, &v.Provider, &v.Method, &v.Status,
		&realNameEnc, &realNameMask, &idCardEnc, &idCardMask, &idCardValidTo, &token, &providerRef, &orderID,
		&v.Fee, &verifiedAt, &expiresAt, &failReason, &extra, &nick, &email); err != nil {
		return nil, fmt.Errorf("failed to scan realname verification: %w", err)
	}

	v.RealNameEnc = realNameEnc.String
	v.RealNameMask = realNameMask.String
	v.IDCardEnc = idCardEnc.String
	v.IDCardMask = idCardMask.String
	v.Token = token.String
	v.ProviderRef = providerRef.String
	v.FailReason = failReason.String
	v.Extra = extra.String
	v.UserName = nick.String
	v.UserEmail = email.String
	v.OrderID = int(orderID.Int64)
	if idCardValidTo.Valid {
		t := idCardValidTo.Time
		v.IDCardValidTo = &t
	}
	if verifiedAt.Valid {
		t := verifiedAt.Time
		v.VerifiedAt = &t
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		v.ExpiresAt = &t
	}
	return v, nil
}

// insertReturningID executes an INSERT and returns the generated id.
// Postgres rejects sql.Result.LastInsertId, so it needs RETURNING instead.
func (c *realnameClient) insertReturningID(ctx context.Context, query string, args ...any) (int64, error) {
	if c.client.Driver().Dialect() == dialect.Postgres {
		q, a := c.rebind(query+" RETURNING id", args...)
		rows := new(entsql.Rows)
		if err := c.client.Driver().Query(ctx, q, a, rows); err != nil {
			return 0, err
		}
		defer rows.Close()

		if !rows.Next() {
			return 0, sql.ErrNoRows
		}
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		return id, nil
	}

	q, a := c.rebind(query, args...)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, q, a, &res); err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (c *realnameClient) rebind(query string, args ...any) (string, []any) {
	if c.client.Driver().Dialect() != dialect.Postgres {
		return query, args
	}

	var (
		builder strings.Builder
		argIdx  int
	)
	for _, r := range query {
		if r == '?' {
			argIdx++
			builder.WriteString(fmt.Sprintf("$%d", argIdx))
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String(), args
}
