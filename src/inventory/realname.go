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
}

// RealnameClient stores real-name templates and verification records.
type RealnameClient interface {
	ListTemplates(ctx context.Context, onlyEnabled bool) ([]*RealnameTemplate, error)
	GetTemplate(ctx context.Context, id int) (*RealnameTemplate, error)
	CreateTemplate(ctx context.Context, t *RealnameTemplate) (*RealnameTemplate, error)
	UpdateTemplate(ctx context.Context, t *RealnameTemplate) error
	DeleteTemplate(ctx context.Context, id int) error

	GetLatestVerification(ctx context.Context, userID int) (*RealnameVerification, error)
	GetVerification(ctx context.Context, id int) (*RealnameVerification, error)
	GetVerificationByToken(ctx context.Context, token string) (*RealnameVerification, error)
	CountVerifications(ctx context.Context, userID int, status string) (int, error)
	CreateVerification(ctx context.Context, v *RealnameVerification) (*RealnameVerification, error)
	UpdateVerification(ctx context.Context, v *RealnameVerification) error
	ListVerifications(ctx context.Context, filter RealnameVerificationFilter) ([]*RealnameVerification, int, error)
	ListExpiringVerifications(ctx context.Context, from, to time.Time) ([]*ExpiringVerification, error)
	AddLog(ctx context.Context, verificationID, userID, operatorID int, action, detail string) error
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

// nullIfEmpty stores an empty string as NULL. The token column is unique, and
// every database treats repeated NULLs as distinct while repeated empty strings
// collide, so pending-payment records (which have no token yet) must use NULL.
func nullIfEmpty(s string) any {
	if s == "" {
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
		v.VerifiedAt, v.ExpiresAt, v.FailReason, nullIfEmpty(v.Extra))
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
		nullIfEmpty(v.Extra), v.ID)

	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to update realname verification: %w", err)
	}
	return nil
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

	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}

	countQuery, countArgs := c.rebind(`SELECT COUNT(*) FROM realname_verifications v
LEFT JOIN users u ON u.id = v.user_id WHERE `+strings.Join(where, " AND "), args...)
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
