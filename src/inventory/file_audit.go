package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	entsql "entgo.io/ent/dialect/sql"
)

// File audit statuses.
const (
	FileAuditStatusNormal    = "normal"
	FileAuditStatusViolation = "violation"
)

// File audit appeal statuses.
const (
	FileAuditAppealPending  = "pending"
	FileAuditAppealApproved = "approved"
	FileAuditAppealRejected = "rejected"
)

// ErrAuditAppealStatusConflict is returned when an appeal update lost the
// optimistic concurrency race (the row is no longer in the expected status).
var ErrAuditAppealStatusConflict = fmt.Errorf("file audit appeal status conflict")

// FileAuditPermissions is the fine-grained access control attached to a
// violation record. A nil field means "allow" (default behavior); false
// forbids the action for the flagged file.
type FileAuditPermissions struct {
	Download       *bool `json:"download,omitempty"`
	DirectLink     *bool `json:"direct_link,omitempty"`
	ShortLink      *bool `json:"shortlink,omitempty"`
	Preview        *bool `json:"preview,omitempty"`
	WebDAVVisible  *bool `json:"webdav_visible,omitempty"`
	WebDAVDownload *bool `json:"webdav_download,omitempty"`
	WebDAVModify   *bool `json:"webdav_modify,omitempty"`
}

// Allowed reports whether the action is permitted. Missing flags allow.
func (p *FileAuditPermissions) Allowed(key string) bool {
	if p == nil {
		return true
	}
	switch key {
	case "download":
		return p.Download == nil || *p.Download
	case "direct_link":
		return p.DirectLink == nil || *p.DirectLink
	case "shortlink":
		return p.ShortLink == nil || *p.ShortLink
	case "preview":
		return p.Preview == nil || *p.Preview
	case "webdav_visible":
		return p.WebDAVVisible == nil || *p.WebDAVVisible
	case "webdav_download":
		return p.WebDAVDownload == nil || *p.WebDAVDownload
	case "webdav_modify":
		return p.WebDAVModify == nil || *p.WebDAVModify
	}
	return true
}

func (p *FileAuditPermissions) String() string {
	if p == nil {
		return ""
	}
	data, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return string(data)
}

// ParseFileAuditPermissions decodes the stored JSON; nil/invalid means default.
func ParseFileAuditPermissions(raw string) *FileAuditPermissions {
	if raw == "" {
		return nil
	}
	var p FileAuditPermissions
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil
	}
	return &p
}

// FileAuditRecord is the audit state of one file. The latest non-deleted
// record per file is the file's current state; older rows are history.
type FileAuditRecord struct {
	ID          int        `json:"id"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	FileID      int        `json:"file_id"`
	OwnerID     *int       `json:"owner_id"`
	Status      string     `json:"status"`
	Reason      string     `json:"reason"`
	Permissions string     `json:"permissions"`
	MarkedBy    *int       `json:"marked_by"`
	MarkedAt    *time.Time `json:"marked_at"`
}

// ParsedPermissions returns the decoded permission flags (nil = all allowed).
func (r *FileAuditRecord) ParsedPermissions() *FileAuditPermissions {
	return ParseFileAuditPermissions(r.Permissions)
}

// FileAuditAppeal is a user's appeal against a violation record.
type FileAuditAppeal struct {
	ID          int        `json:"id"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	RecordID    *int       `json:"record_id"`
	FileID      int        `json:"file_id"`
	UserID      int        `json:"user_id"`
	Reason      string     `json:"reason"`
	Attachments string     `json:"attachments"` // JSON array of appeal image ids.
	Status      string     `json:"status"`
	AdminNote   string     `json:"admin_note"`
	HandledBy   *int       `json:"handled_by"`
	HandledAt   *time.Time `json:"handled_at"`
}

// FileAuditAppealImage links a user to an evidence image archived in the
// admin-specified drive, mirroring RefundQRCode.
type FileAuditAppealImage struct {
	ID        int       `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UserID    int       `json:"user_id"`
	FileID    int       `json:"file_id"` // File row id inside the archive owner's drive.
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Mime      string    `json:"mime"`
}

type (
	// FileAuditListArgs filters audit records for the admin console.
	FileAuditListArgs struct {
		*PaginationArgs
		Status  string
		FileIDs []int
	}

	FileAuditListResult struct {
		*PaginationResults
		Records []*FileAuditRecord
	}

	// FileAuditAppealListArgs filters appeals for the admin console.
	FileAuditAppealListArgs struct {
		*PaginationArgs
		Status string
		UserID int
	}

	FileAuditAppealListResult struct {
		*PaginationResults
		Appeals []*FileAuditAppeal
	}
)

const (
	fileAuditRecordColumns = `id, created_at, updated_at, file_id, owner_id, status, reason,
 permissions, marked_by, marked_at`
	fileAuditAppealColumns = `id, created_at, updated_at, record_id, file_id, user_id, reason,
 attachments, status, admin_note, handled_by, handled_at`
	fileAuditImageColumns = `id, created_at, user_id, file_id, path, size, mime`
)

func (c *vasClient) scanAuditRecord(rows entsql.ColumnScanner) (*FileAuditRecord, error) {
	var (
		r           FileAuditRecord
		owner       sql.NullInt64
		reason      sql.NullString
		permissions sql.NullString
		markedBy    sql.NullInt64
		markedAt    sql.NullTime
	)
	if err := rows.Scan(&r.ID, &r.CreatedAt, &r.UpdatedAt, &r.FileID, &owner, &r.Status,
		&reason, &permissions, &markedBy, &markedAt); err != nil {
		return nil, err
	}
	if owner.Valid {
		v := int(owner.Int64)
		r.OwnerID = &v
	}
	r.Reason = reason.String
	r.Permissions = permissions.String
	if markedBy.Valid {
		v := int(markedBy.Int64)
		r.MarkedBy = &v
	}
	if markedAt.Valid {
		v := markedAt.Time
		r.MarkedAt = &v
	}
	return &r, nil
}

func (c *vasClient) scanAuditAppeal(rows entsql.ColumnScanner) (*FileAuditAppeal, error) {
	var (
		a         FileAuditAppeal
		recordID  sql.NullInt64
		reason    sql.NullString
		attach    sql.NullString
		adminNote sql.NullString
		handledBy sql.NullInt64
		handledAt sql.NullTime
	)
	if err := rows.Scan(&a.ID, &a.CreatedAt, &a.UpdatedAt, &recordID, &a.FileID, &a.UserID,
		&reason, &attach, &a.Status, &adminNote, &handledBy, &handledAt); err != nil {
		return nil, err
	}
	if recordID.Valid {
		v := int(recordID.Int64)
		a.RecordID = &v
	}
	a.Reason = reason.String
	a.Attachments = attach.String
	a.AdminNote = adminNote.String
	if handledBy.Valid {
		v := int(handledBy.Int64)
		a.HandledBy = &v
	}
	if handledAt.Valid {
		v := handledAt.Time
		a.HandledAt = &v
	}
	return &a, nil
}

func (c *vasClient) scanAuditImage(rows entsql.ColumnScanner) (*FileAuditAppealImage, error) {
	var (
		img  FileAuditAppealImage
		mime sql.NullString
	)
	if err := rows.Scan(&img.ID, &img.CreatedAt, &img.UserID, &img.FileID, &img.Path, &img.Size, &mime); err != nil {
		return nil, err
	}
	img.Mime = mime.String
	return &img, nil
}

// CreateAuditRecord appends one audit record. The latest record per file is
// the file's current state, so marking twice keeps the full history.
func (c *vasClient) CreateAuditRecord(ctx context.Context, rec *FileAuditRecord) (*FileAuditRecord, error) {
	now := time.Now()
	markedAt := any(now)
	if rec.MarkedAt != nil {
		markedAt = *rec.MarkedAt
	}
	query, args := c.rebind(
		`INSERT INTO file_audit_records
		 (created_at, updated_at, file_id, owner_id, status, reason, permissions, marked_by, marked_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, now, rec.FileID, rec.OwnerID, rec.Status, rec.Reason, rec.Permissions, rec.MarkedBy, markedAt)
	lastID, err := c.insertReturningID(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to create file audit record: %w", err)
	}
	return c.GetAuditRecordByID(ctx, int(lastID))
}

// GetAuditRecordByID returns one audit record.
func (c *vasClient) GetAuditRecordByID(ctx context.Context, id int) (*FileAuditRecord, error) {
	rows := new(entsql.Rows)
	query, args := c.rebind(`SELECT `+fileAuditRecordColumns+` FROM file_audit_records WHERE id = ? AND deleted_at IS NULL`, id)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get file audit record: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, sql.ErrNoRows
	}
	return c.scanAuditRecord(rows)
}

// LatestAuditRecords returns the current (latest) audit record for every given
// file id. Files without a record are absent from the map.
func (c *vasClient) LatestAuditRecords(ctx context.Context, fileIDs []int) (map[int]*FileAuditRecord, error) {
	res := make(map[int]*FileAuditRecord, len(fileIDs))
	if len(fileIDs) == 0 {
		return res, nil
	}
	if len(fileIDs) > 9000 {
		return nil, ErrTooManyArguments
	}

	placeholders := ""
	args := make([]any, 0, len(fileIDs))
	for i, id := range fileIDs {
		if i > 0 {
			placeholders += ","
		}
		placeholders += "?"
		args = append(args, id)
	}

	rows := new(entsql.Rows)
	query, queryArgs := c.rebind(
		`SELECT r.id, r.created_at, r.updated_at, r.file_id, r.owner_id, r.status, r.reason,
		 r.permissions, r.marked_by, r.marked_at
		 FROM file_audit_records r
		 JOIN (SELECT file_id, MAX(id) AS max_id FROM file_audit_records
		       WHERE deleted_at IS NULL AND file_id IN (`+placeholders+`) GROUP BY file_id) latest
		 ON r.id = latest.max_id`, args...)
	if err := c.client.Driver().Query(ctx, query, queryArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to list latest audit records: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		rec, err := c.scanAuditRecord(rows)
		if err != nil {
			return nil, err
		}
		res[rec.FileID] = rec
	}
	return res, nil
}

// GetLatestAuditRecord returns the current audit record of one file, or nil
// when the file has never been audited.
func (c *vasClient) GetLatestAuditRecord(ctx context.Context, fileID int) (*FileAuditRecord, error) {
	rows := new(entsql.Rows)
	query, args := c.rebind(`SELECT `+fileAuditRecordColumns+` FROM file_audit_records
	 WHERE deleted_at IS NULL AND file_id = ? ORDER BY id DESC LIMIT 1`, fileID)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get latest audit record: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	return c.scanAuditRecord(rows)
}

// ListAuditRecords lists audit history with pagination for the admin console.
func (c *vasClient) ListAuditRecords(ctx context.Context, args *FileAuditListArgs) (*FileAuditListResult, error) {
	conds := ` FROM file_audit_records WHERE deleted_at IS NULL`
	queryArgs := make([]any, 0, 8)
	if args.Status != "" {
		conds += ` AND status = ?`
		queryArgs = append(queryArgs, args.Status)
	}
	if len(args.FileIDs) > 0 {
		placeholders := ""
		for i, id := range args.FileIDs {
			if i > 0 {
				placeholders += ","
			}
			placeholders += "?"
			queryArgs = append(queryArgs, id)
		}
		conds += ` AND file_id IN (` + placeholders + `)`
	}

	countQuery, countArgs := c.rebind(`SELECT COUNT(*)`+conds, queryArgs...)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, countQuery, countArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to count audit records: %w", err)
	}
	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, err
		}
	}
	rows.Close()

	pageSize := capPageSize(0, args.PageSize, 10)
	order := ` ORDER BY id DESC`
	if args.OrderBy == "created_at" {
		dir := "DESC"
		if args.Order == OrderDirectionAsc {
			dir = "ASC"
		}
		order = ` ORDER BY created_at ` + dir + `, id DESC`
	}
	listQuery, listArgs := c.rebind(`SELECT `+fileAuditRecordColumns+conds+order+` LIMIT ? OFFSET ?`,
		append(queryArgs, pageSize, args.Page*pageSize)...)
	rows = new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, listQuery, listArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to list audit records: %w", err)
	}
	defer rows.Close()

	res := &FileAuditListResult{PaginationResults: &PaginationResults{
		TotalItems: total,
		Page:       args.Page,
		PageSize:   pageSize,
	}}
	for rows.Next() {
		rec, err := c.scanAuditRecord(rows)
		if err != nil {
			return nil, err
		}
		res.Records = append(res.Records, rec)
	}
	return res, nil
}

// CreateAuditAppeal inserts a user appeal.
func (c *vasClient) CreateAuditAppeal(ctx context.Context, appeal *FileAuditAppeal) (*FileAuditAppeal, error) {
	now := time.Now()
	query, args := c.rebind(
		`INSERT INTO file_audit_appeals
		 (created_at, updated_at, record_id, file_id, user_id, reason, attachments, status)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		now, now, appeal.RecordID, appeal.FileID, appeal.UserID, appeal.Reason, appeal.Attachments, FileAuditAppealPending)
	lastID, err := c.insertReturningID(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to create file audit appeal: %w", err)
	}
	return c.GetAuditAppealByID(ctx, int(lastID))
}

// GetAuditAppealByID returns one appeal.
func (c *vasClient) GetAuditAppealByID(ctx context.Context, id int) (*FileAuditAppeal, error) {
	rows := new(entsql.Rows)
	query, args := c.rebind(`SELECT `+fileAuditAppealColumns+` FROM file_audit_appeals WHERE id = ? AND deleted_at IS NULL`, id)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get file audit appeal: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, sql.ErrNoRows
	}
	return c.scanAuditAppeal(rows)
}

// ListAuditAppealsForUser lists one user's appeals, newest first.
func (c *vasClient) ListAuditAppealsForUser(ctx context.Context, userID int) ([]*FileAuditAppeal, error) {
	rows := new(entsql.Rows)
	query, args := c.rebind(`SELECT `+fileAuditAppealColumns+` FROM file_audit_appeals
	 WHERE deleted_at IS NULL AND user_id = ? ORDER BY id DESC`, userID)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to list appeals: %w", err)
	}
	defer rows.Close()

	var res []*FileAuditAppeal
	for rows.Next() {
		appeal, err := c.scanAuditAppeal(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, appeal)
	}
	return res, nil
}

// ListAuditAppeals lists appeals for the admin console with pagination.
func (c *vasClient) ListAuditAppeals(ctx context.Context, args *FileAuditAppealListArgs) (*FileAuditAppealListResult, error) {
	conds := ` FROM file_audit_appeals WHERE deleted_at IS NULL`
	queryArgs := make([]any, 0, 8)
	if args.Status != "" {
		conds += ` AND status = ?`
		queryArgs = append(queryArgs, args.Status)
	}
	if args.UserID > 0 {
		conds += ` AND user_id = ?`
		queryArgs = append(queryArgs, args.UserID)
	}

	countQuery, countArgs := c.rebind(`SELECT COUNT(*)`+conds, queryArgs...)
	rows := new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, countQuery, countArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to count appeals: %w", err)
	}
	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, err
		}
	}
	rows.Close()

	pageSize := capPageSize(0, args.PageSize, 10)
	listQuery, listArgs := c.rebind(`SELECT `+fileAuditAppealColumns+conds+` ORDER BY id DESC LIMIT ? OFFSET ?`,
		append(queryArgs, pageSize, args.Page*pageSize)...)
	rows = new(entsql.Rows)
	if err := c.client.Driver().Query(ctx, listQuery, listArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to list appeals: %w", err)
	}
	defer rows.Close()

	res := &FileAuditAppealListResult{PaginationResults: &PaginationResults{
		TotalItems: total,
		Page:       args.Page,
		PageSize:   pageSize,
	}}
	for rows.Next() {
		appeal, err := c.scanAuditAppeal(rows)
		if err != nil {
			return nil, err
		}
		res.Appeals = append(res.Appeals, appeal)
	}
	return res, nil
}

// GetActiveAuditAppeal returns the pending appeal of one file, if any.
func (c *vasClient) GetActiveAuditAppeal(ctx context.Context, fileID int) (*FileAuditAppeal, error) {
	rows := new(entsql.Rows)
	query, args := c.rebind(`SELECT `+fileAuditAppealColumns+` FROM file_audit_appeals
	 WHERE deleted_at IS NULL AND file_id = ? AND status = ? ORDER BY id DESC LIMIT 1`, fileID, FileAuditAppealPending)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get active appeal: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	return c.scanAuditAppeal(rows)
}

// UpdateAuditAppeal updates the editable columns of an appeal.
// ExpectStatus, when set, makes the update conditional on the row still being
// in that status, mirroring the refund optimistic concurrency pattern.
func (c *vasClient) UpdateAuditAppeal(ctx context.Context, id int, fields *AuditAppealUpdateFields) error {
	sets := ` updated_at = ?`
	args := []any{time.Now()}
	if fields.Status != nil {
		sets += `, status = ?`
		args = append(args, *fields.Status)
	}
	if fields.AdminNote != nil {
		sets += `, admin_note = ?`
		args = append(args, *fields.AdminNote)
	}
	if fields.HandledBy != nil {
		sets += `, handled_by = ?`
		args = append(args, *fields.HandledBy)
	}
	if fields.HandledAt != nil {
		sets += `, handled_at = ?`
		args = append(args, *fields.HandledAt)
	}
	args = append(args, id)
	if fields.ExpectStatus != nil {
		query, queryArgs := c.rebind(
			`UPDATE file_audit_appeals SET `+sets+` WHERE id = ? AND status = ? AND deleted_at IS NULL`,
			append(args, *fields.ExpectStatus)...)
		var res sql.Result
		if err := c.client.Driver().Exec(ctx, query, queryArgs, &res); err != nil {
			return fmt.Errorf("failed to update appeal: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to check appeal update: %w", err)
		}
		if affected == 0 {
			return ErrAuditAppealStatusConflict
		}
		return nil
	}
	query, queryArgs := c.rebind(
		`UPDATE file_audit_appeals SET `+sets+` WHERE id = ? AND deleted_at IS NULL`, args...)
	var res sql.Result
	if err := c.client.Driver().Exec(ctx, query, queryArgs, &res); err != nil {
		return fmt.Errorf("failed to update appeal: %w", err)
	}
	return nil
}

// CreateAuditAppealImage registers an evidence image archived in the admin drive.
func (c *vasClient) CreateAuditAppealImage(ctx context.Context, img *FileAuditAppealImage) (*FileAuditAppealImage, error) {
	now := time.Now()
	query, args := c.rebind(
		`INSERT INTO file_audit_appeal_images (created_at, updated_at, user_id, file_id, path, size, mime)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now, now, img.UserID, img.FileID, img.Path, img.Size, img.Mime)
	lastID, err := c.insertReturningID(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to create appeal image: %w", err)
	}
	return c.GetAuditAppealImageByID(ctx, int(lastID))
}

// GetAuditAppealImageByID looks up an image without filtering by owner; the
// caller must enforce owner/admin authorization.
func (c *vasClient) GetAuditAppealImageByID(ctx context.Context, id int) (*FileAuditAppealImage, error) {
	rows := new(entsql.Rows)
	query, args := c.rebind(`SELECT `+fileAuditImageColumns+` FROM file_audit_appeal_images WHERE id = ? AND deleted_at IS NULL`, id)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get appeal image: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, sql.ErrNoRows
	}
	return c.scanAuditImage(rows)
}

// CountAuditAppealImages returns the number of images one user has archived.
func (c *vasClient) CountAuditAppealImages(ctx context.Context, userID int) (int, error) {
	rows := new(entsql.Rows)
	query, args := c.rebind(`SELECT COUNT(*) FROM file_audit_appeal_images WHERE user_id = ? AND deleted_at IS NULL`, userID)
	if err := c.client.Driver().Query(ctx, query, args, rows); err != nil {
		return 0, fmt.Errorf("failed to count appeal images: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, nil
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// AuditAppealUpdateFields carries the editable columns of an appeal.
type AuditAppealUpdateFields struct {
	Status       *string
	AdminNote    *string
	HandledBy    *int
	HandledAt    *time.Time
	ExpectStatus *string
}
