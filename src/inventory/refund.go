package inventory

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
)

// Refund statuses.
const (
	RefundStatusPending  = "pending"
	RefundStatusApproved = "approved"
	RefundStatusRejected = "rejected"
	RefundStatusCanceled = "canceled"
)

// RevokeOutcome reports what an entitlement revocation actually did, so the
// caller can tell "deducted" apart from "nothing needed deducting" instead of
// treating a silent no-op as success.
type RevokeOutcome int

const (
	// RevokeSkipped means the benefit no longer applies: membership lapsed, the
	// user moved to another group, or the order carried no days.
	RevokeSkipped RevokeOutcome = iota
	// RevokeApplied means the days were deducted (or the group reverted).
	RevokeApplied
	// RevokeFailed means the deduction was attempted and errored.
	RevokeFailed
)

func (o RevokeOutcome) String() string {
	switch o {
	case RevokeApplied:
		return "applied"
	case RevokeFailed:
		return "failed"
	default:
		return "skipped"
	}
}

// RefundRequest is a user's refund claim for one fulfilled order.
type RefundRequest struct {
	ID           int        `json:"id"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	PaymentID    int        `json:"payment_id"`
	UserID       int        `json:"user_id"`
	Status       string     `json:"status"`
	Amount       int64      `json:"amount"` // Final refund amount in the currency min unit, admin-adjustable.
	ChannelID    string     `json:"channel_id"`
	ChannelName  string     `json:"channel_name"`
	AccountInfo  string     `json:"account_info"` // Bank/WeChat account text, or empty when a QR code is used.
	QRCodeID     *int       `json:"qrcode_id"`    // Reference to refund_qrcodes when the user uploaded a QR code.
	UserNote     string     `json:"user_note"`
	AdminNote    string     `json:"admin_note"`
	CalcSnapshot string     `json:"calc_snapshot"` // JSON: how the amount was computed at request time.
	HandledBy    *int       `json:"handled_by"`
	HandledAt    *time.Time `json:"handled_at"`
}

// RefundQRCode links a user to a QR code image archived in the admin's drive.
type RefundQRCode struct {
	ID        int       `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UserID    int       `json:"user_id"`
	FileID    int       `json:"file_id"` // File row id inside the archive owner's drive.
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Mime      string    `json:"mime"`
}

// RefundListArgs filters refund requests for the admin console.
type RefundListArgs struct {
	*PaginationArgs
	Status  string
	UserID  int
	HasUser bool
}

type RefundListResult struct {
	*PaginationResults
	Requests []*RefundRequest
}

// RefundUpdateFields carries the editable columns of a request.
type RefundUpdateFields struct {
	Status    *string
	Amount    *int64
	AdminNote *string
	HandledBy *int
	HandledAt *time.Time
	// ExpectStatus, when set, makes the update conditional on the row still
	// being in that status. A concurrent approve/reject/cancel therefore
	// cannot overwrite the state decided by the operation that won the race.
	ExpectStatus *string
}

const refundColumns = `id, created_at, updated_at, payment_id, user_id, status, amount,
 channel_id, channel_name, account_info, qrcode_id, user_note, admin_note, calc_snapshot,
 handled_by, handled_at`

func (c *vasClient) CreateRefundRequest(ctx context.Context, req *RefundRequest) (*RefundRequest, error) {
	now := time.Now()
	query, args := c.rebind(
		`INSERT INTO refund_requests
		 (created_at, updated_at, payment_id, user_id, status, amount, channel_id, channel_name,
		  account_info, qrcode_id, user_note, admin_note, calc_snapshot)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, now, req.PaymentID, req.UserID, req.Status, req.Amount, req.ChannelID, req.ChannelName,
		req.AccountInfo, req.QRCodeID, req.UserNote, req.AdminNote, req.CalcSnapshot)
	lastID, err := c.insertReturningID(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to create refund request: %w", err)
	}
	return c.GetRefundRequestByID(ctx, int(lastID))
}

func (c *vasClient) refundScan(rows *entsql.Rows) (*RefundRequest, error) {
	var (
		r           RefundRequest
		qrcodeID    sql.NullInt64
		handledBy   sql.NullInt64
		handledAt   sql.NullTime
		accountInfo sql.NullString
		adminNote   sql.NullString
		userNote    sql.NullString
		snapshot    sql.NullString
		channelID   sql.NullString
		channelName sql.NullString
	)
	if err := rows.Scan(&r.ID, &r.CreatedAt, &r.UpdatedAt, &r.PaymentID, &r.UserID, &r.Status,
		&r.Amount, &channelID, &channelName, &accountInfo, &qrcodeID, &userNote, &adminNote,
		&snapshot, &handledBy, &handledAt); err != nil {
		return nil, err
	}
	r.ChannelID = channelID.String
	r.ChannelName = channelName.String
	r.AccountInfo = accountInfo.String
	r.UserNote = userNote.String
	r.AdminNote = adminNote.String
	r.CalcSnapshot = snapshot.String
	if qrcodeID.Valid {
		v := int(qrcodeID.Int64)
		r.QRCodeID = &v
	}
	if handledBy.Valid {
		v := int(handledBy.Int64)
		r.HandledBy = &v
	}
	if handledAt.Valid {
		t := handledAt.Time
		r.HandledAt = &t
	}
	return &r, nil
}

func (c *vasClient) GetRefundRequestByID(ctx context.Context, id int) (*RefundRequest, error) {
	query, args := c.rebind(
		`SELECT `+refundColumns+` FROM refund_requests WHERE id = ? AND deleted_at IS NULL`, id)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query refund request: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, ErrRefundNotFound
	}
	return c.refundScan(rows)
}

// LockPaymentForRefund takes an exclusive row lock on a fulfilled order so
// concurrent refund submissions for the same order are serialized: the second
// transaction blocks until the first commits, then sees the request the first
// one inserted. It must be called inside a transaction, otherwise the lock is
// released immediately.
func (c *vasClient) LockPaymentForRefund(ctx context.Context, id int) error {
	query := `SELECT id FROM payments WHERE id = ? AND status = ?`
	// SQLite does not understand FOR UPDATE; it serializes writers on its own.
	if c.client.Driver().Dialect() == dialect.MySQL || c.client.Driver().Dialect() == dialect.Postgres {
		query += ` FOR UPDATE`
	}
	query, args := c.rebind(query, id, "fulfilled")
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return fmt.Errorf("failed to lock payment: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return ErrPaymentNotFound
	}
	return nil
}

// GetActiveRefundByPayment returns the PENDING or APPROVED request of an
// order, if any. Approved requests must block resubmission so one order can
// never be refunded twice.
func (c *vasClient) GetActiveRefundByPayment(ctx context.Context, paymentID int) (*RefundRequest, error) {
	query, args := c.rebind(
		`SELECT `+refundColumns+` FROM refund_requests WHERE payment_id = ? AND status IN (?, ?)
		 AND deleted_at IS NULL ORDER BY id DESC LIMIT 1`, paymentID, RefundStatusPending, RefundStatusApproved)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query refund request: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, ErrRefundNotFound
	}
	return c.refundScan(rows)
}

func (c *vasClient) ListRefundsForUser(ctx context.Context, userID int) ([]*RefundRequest, error) {
	query, args := c.rebind(
		`SELECT `+refundColumns+` FROM refund_requests WHERE user_id = ? AND deleted_at IS NULL ORDER BY id DESC`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list refund requests: %w", err)
	}
	defer rows.Close()
	res := make([]*RefundRequest, 0, 4)
	for rows.Next() {
		r, err := c.refundScan(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, r)
	}
	return res, rows.Err()
}

func (c *vasClient) ListRefundsAdmin(ctx context.Context, args *RefundListArgs) (*RefundListResult, error) {
	conditions := "deleted_at IS NULL"
	queryArgs := []any{}
	if args != nil {
		if args.Status != "" {
			conditions += " AND status = ?"
			queryArgs = append(queryArgs, args.Status)
		}
		if args.HasUser && args.UserID > 0 {
			conditions += " AND user_id = ?"
			queryArgs = append(queryArgs, args.UserID)
		}
	}
	countQuery, countArgs := c.rebind("SELECT COUNT(*) FROM refund_requests WHERE "+conditions, queryArgs...)
	countRows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, countQuery, countArgs, countRows); err != nil {
		return nil, fmt.Errorf("failed to count refund requests: %w", err)
	}
	var total int
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			countRows.Close()
			return nil, err
		}
	}
	countRows.Close()

	page, pageSize := 1, 20
	if args != nil && args.PaginationArgs != nil {
		if args.Page > 0 {
			page = args.Page
		}
		if args.PageSize > 0 {
			pageSize = args.PageSize
		}
	}
	query, listArgs := c.rebind("SELECT "+refundColumns+" FROM refund_requests WHERE "+conditions+
		" ORDER BY id DESC LIMIT ? OFFSET ?", append(queryArgs, pageSize, (page-1)*pageSize)...)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, listArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to list refund requests: %w", err)
	}
	defer rows.Close()
	res := make([]*RefundRequest, 0, 8)
	for rows.Next() {
		r, err := c.refundScan(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, r)
	}
	return &RefundListResult{
		PaginationResults: &PaginationResults{Page: page, PageSize: pageSize, TotalItems: total},
		Requests:          res,
	}, rows.Err()
}

func (c *vasClient) UpdateRefundRequest(ctx context.Context, id int, fields *RefundUpdateFields) error {
	sets := "updated_at = ?"
	queryArgs := []any{time.Now()}
	if fields.Status != nil {
		sets += ", status = ?"
		queryArgs = append(queryArgs, *fields.Status)
	}
	if fields.Amount != nil {
		sets += ", amount = ?"
		queryArgs = append(queryArgs, *fields.Amount)
	}
	if fields.AdminNote != nil {
		sets += ", admin_note = ?"
		queryArgs = append(queryArgs, *fields.AdminNote)
	}
	if fields.HandledBy != nil {
		sets += ", handled_by = ?"
		queryArgs = append(queryArgs, *fields.HandledBy)
	}
	if fields.HandledAt != nil {
		sets += ", handled_at = ?"
		queryArgs = append(queryArgs, *fields.HandledAt)
	}
	where := "id = ? AND deleted_at IS NULL"
	queryArgs = append(queryArgs, id)
	// A conditional update lets the caller assert the status it decided on.
	// If another operation (another admin, or the user canceling) already moved
	// the row, the update matches nothing and the caller learns it lost the race.
	if fields.ExpectStatus != nil {
		where += " AND status = ?"
		queryArgs = append(queryArgs, *fields.ExpectStatus)
	}
	query, args := c.rebind("UPDATE refund_requests SET "+sets+" WHERE "+where, queryArgs...)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to update refund request: %w", err)
	}
	if fields.ExpectStatus != nil {
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to check refund request update: %w", err)
		}
		if affected == 0 {
			return ErrRefundStatusConflict
		}
	}
	return nil
}

func (c *vasClient) CountRefundsByUserAndStatus(ctx context.Context, userID int, status string) (int, error) {
	query, args := c.rebind(
		`SELECT COUNT(*) FROM refund_requests WHERE user_id = ? AND status = ? AND deleted_at IS NULL`,
		userID, status)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return 0, fmt.Errorf("failed to count refund requests: %w", err)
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

const qrcodeColumns = `id, created_at, user_id, file_id, path, size, mime`

func (c *vasClient) CreateRefundQRCode(ctx context.Context, code *RefundQRCode) (*RefundQRCode, error) {
	now := time.Now()
	query, args := c.rebind(
		`INSERT INTO refund_qrcodes (created_at, updated_at, user_id, file_id, path, size, mime)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now, now, code.UserID, code.FileID, code.Path, code.Size, code.Mime)
	lastID, err := c.insertReturningID(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to create refund qr code: %w", err)
	}
	code.ID = int(lastID)
	code.CreatedAt = now
	return code, nil
}

func (c *vasClient) qrScan(rows *entsql.Rows) (*RefundQRCode, error) {
	var q RefundQRCode
	if err := rows.Scan(&q.ID, &q.CreatedAt, &q.UserID, &q.FileID, &q.Path, &q.Size, &q.Mime); err != nil {
		return nil, err
	}
	return &q, nil
}

func (c *vasClient) ListRefundQRCodes(ctx context.Context, userID int) ([]*RefundQRCode, error) {
	query, args := c.rebind(
		`SELECT `+qrcodeColumns+` FROM refund_qrcodes WHERE user_id = ? AND deleted_at IS NULL ORDER BY id DESC`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list refund qr codes: %w", err)
	}
	defer rows.Close()
	res := make([]*RefundQRCode, 0, 4)
	for rows.Next() {
		q, err := c.qrScan(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, q)
	}
	return res, rows.Err()
}

func (c *vasClient) GetRefundQRCode(ctx context.Context, id, userID int) (*RefundQRCode, error) {
	query, args := c.rebind(
		`SELECT `+qrcodeColumns+` FROM refund_qrcodes WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, id, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query refund qr code: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, ErrRefundQRCodeNotFound
	}
	return c.qrScan(rows)
}

// GetRefundQRCodeByID looks up one QR code without an ownership filter; callers
// are responsible for authorization (owner or admin).
func (c *vasClient) GetRefundQRCodeByID(ctx context.Context, id int) (*RefundQRCode, error) {
	query, args := c.rebind(
		`SELECT `+qrcodeColumns+` FROM refund_qrcodes WHERE id = ? AND deleted_at IS NULL`, id)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query refund qr code: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, ErrRefundQRCodeNotFound
	}
	return c.qrScan(rows)
}

func (c *vasClient) DeleteRefundQRCode(ctx context.Context, id, userID int) error {
	now := time.Now()
	query, args := c.rebind(
		`UPDATE refund_qrcodes SET deleted_at = ?, updated_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		now, now, id, userID)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to delete refund qr code: %w", err)
	}
	return nil
}

func (c *vasClient) CountRefundQRCodes(ctx context.Context, userID int) (int, error) {
	query, args := c.rebind(
		`SELECT COUNT(*) FROM refund_qrcodes WHERE user_id = ? AND deleted_at IS NULL`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return 0, fmt.Errorf("failed to count refund qr codes: %w", err)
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

func (c *vasClient) GetStoragePackByID(ctx context.Context, id int) (*StoragePack, error) {
	query, args := c.rebind(
		`SELECT id, name, active_since, expire_at, size, user_storage_packs, payment_id, sku_id, renew_log
		 FROM storage_packs WHERE id = ?`, id)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to query storage pack: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, ErrStoragePackNotFound
	}
	return scanStoragePack(rows)
}

func (c *vasClient) DeleteStoragePackByID(ctx context.Context, id int) error {
	query, args := c.rebind(`DELETE FROM storage_packs WHERE id = ?`, id)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, args, &res); err != nil {
		return fmt.Errorf("failed to delete storage pack: %w", err)
	}
	return nil
}

// RefundGroupDays subtracts days the order contributed from the user's group
// expiry. When the expiry lapses the user falls back to the previous group,
// mirroring the semantics of the natural expiry job.
//
// The returned RevokeOutcome tells the caller what actually happened. Every
// early exit used to return a bare nil, so "nothing to revoke" was
// indistinguishable from "days were deducted", and the audit trail recorded
// revoked=true for refunds where the membership was never touched.
func (c *vasClient) RefundGroupDays(ctx context.Context, userID, groupID, days int) (RevokeOutcome, error) {
	if days <= 0 {
		return RevokeSkipped, nil
	}

	query, args := c.rebind(
		`SELECT group_users, group_expires, previous_group FROM users WHERE id = ?`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return RevokeFailed, fmt.Errorf("failed to query user group: %w", err)
	}
	var (
		currentGroup int
		expire       sql.NullTime
		previous     sql.NullInt64
	)
	if err := rows.Scan(&currentGroup, &expire, &previous); err != nil {
		rows.Close()
		return RevokeFailed, fmt.Errorf("failed to scan user group: %w", err)
	}
	rows.Close()

	now := time.Now()
	if currentGroup != groupID || !expire.Valid || !expire.Time.After(now) {
		// Membership already lapsed, or the user is on a different group than
		// the one this order granted. Nothing to revoke — but say so instead of
		// reporting success.
		return RevokeSkipped, nil
	}

	newExpire := expire.Time.AddDate(0, 0, -days)
	if newExpire.After(now) {
		q, a := c.rebind(`UPDATE users SET group_expires = ? WHERE id = ?`, newExpire, userID)
		var res sql.Result
		if err := c.client.Driver().Exec(ctx, q, a, &res); err != nil {
			return RevokeFailed, fmt.Errorf("failed to shorten group expiry: %w", err)
		}
		return RevokeApplied, nil
	}

	// The refund consumed the whole membership: fall back to the previous group.
	fallback := 2 // default registered group
	if previous.Valid && int(previous.Int64) > 0 {
		fallback = int(previous.Int64)
	}
	q, a := c.rebind(
		`UPDATE users SET group_users = ?, previous_group = ?, group_expires = NULL WHERE id = ?`,
		fallback, currentGroup, userID)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, q, a, &res); err != nil {
		return RevokeFailed, fmt.Errorf("failed to revert user group: %w", err)
	}
	return RevokeApplied, nil
}

func (c *vasClient) ListPaymentsByCreator(ctx context.Context, userID int) ([]*Payment, error) {
	query, args := c.rebind(
		`SELECT id, created_at, updated_at, trade_no, product_type, product_props, provider_id, name,
		 price_unit, price_mark, price_id, provider_reference_id, price_one_unit, qyt, status,
		 anonymous_email, language, creator
		 FROM payments WHERE creator = ? AND deleted_at IS NULL ORDER BY id DESC`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list user payments: %w", err)
	}
	defer rows.Close()
	res := make([]*Payment, 0, 8)
	for rows.Next() {
		// scanPayment routes product_props through sql.NullString, which both
		// SQLite (string) and MySQL ([]byte) drivers can scan into.
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, p)
	}
	return res, rows.Err()
}

func (c *vasClient) ListActiveRefundIDsByUser(ctx context.Context, userID int) (map[int]string, error) {
	query, args := c.rebind(
		`SELECT payment_id, status FROM refund_requests
		 WHERE user_id = ? AND deleted_at IS NULL AND status IN (?, ?)`,
		userID, RefundStatusPending, RefundStatusApproved)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list user refunds: %w", err)
	}
	defer rows.Close()
	res := map[int]string{}
	for rows.Next() {
		var (
			pid    int64
			status string
		)
		if err := rows.Scan(&pid, &status); err != nil {
			return nil, err
		}
		res[int(pid)] = status
	}
	return res, rows.Err()
}

// GetUserGroupExpiry reports the user's current group, its expiry and the SKU
// that term was bought under.
//
// The SKU is returned alongside the group because "same group, different spec"
// overwrites group_expires exactly like a group switch does, so callers that
// need to know whether a term is still intact must compare both. It is "" for
// users whose term predates SKU tracking, which callers must read as "unknown"
// rather than as a mismatch.
func (c *vasClient) GetUserGroupExpiry(ctx context.Context, userID int) (int, *time.Time, string, error) {
	query, args := c.rebind(
		`SELECT group_users, group_expires, group_sku FROM users WHERE id = ?`, userID)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return 0, nil, "", fmt.Errorf("failed to query user group: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, nil, "", ErrPaymentNotFound
	}
	var (
		groupID int
		expire  sql.NullTime
		sku     sql.NullString
	)
	if err := rows.Scan(&groupID, &expire, &sku); err != nil {
		return 0, nil, "", err
	}
	if !expire.Valid {
		return groupID, nil, sku.String, nil
	}
	t := expire.Time
	return groupID, &t, sku.String, nil
}
