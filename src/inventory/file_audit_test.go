package inventory

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/ent/enttest"
	"github.com/stretchr/testify/require"
)

func newFileAuditTestClient(t *testing.T) (*vasClient, context.Context) {
	t.Helper()
	ctx := context.Background()
	client := enttest.Open(t, "sqlite3", filepath.Join(t.TempDir(), "file_audit.db"))
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, EnsureFileAuditSchema(ctx, client, nil))
	return NewVASClient(client).(*vasClient), ctx
}

func approvedNow() *time.Time {
	now := time.Now()
	return &now
}

func strPtr(s string) *string {
	return &s
}

// TestFileAuditRecordLifecycle covers marking history, latest-record lookup
// and the violations map.
func TestFileAuditRecordLifecycle(t *testing.T) {
	vas, ctx := newFileAuditTestClient(t)

	owner := 7
	admin := 1
	rec, err := vas.CreateAuditRecord(ctx, &FileAuditRecord{
		FileID:   42,
		OwnerID:  &owner,
		Status:   FileAuditStatusViolation,
		Reason:   "copyright",
		MarkedBy: &admin,
	})
	require.NoError(t, err)
	require.Equal(t, 42, rec.FileID)
	require.Equal(t, FileAuditStatusViolation, rec.Status)

	// Latest lookup returns the violation.
	latest, err := vas.GetLatestAuditRecord(ctx, 42)
	require.NoError(t, err)
	require.NotNil(t, latest)
	require.Equal(t, FileAuditStatusViolation, latest.Status)

	// A newer normal record supersedes the violation.
	deny := false
	restore, err := vas.CreateAuditRecord(ctx, &FileAuditRecord{
		FileID:      42,
		Status:      FileAuditStatusNormal,
		Permissions: (&FileAuditPermissions{Download: &deny}).String(),
	})
	require.NoError(t, err)
	require.NotEmpty(t, restore.ID)

	latest, err = vas.GetLatestAuditRecord(ctx, 42)
	require.NoError(t, err)
	require.Equal(t, FileAuditStatusNormal, latest.Status)

	// LatestAuditRecords skips clean files and keeps violations.
	_, err = vas.CreateAuditRecord(ctx, &FileAuditRecord{
		FileID: 43,
		Status: FileAuditStatusViolation,
		Reason: "spam",
	})
	require.NoError(t, err)
	records, err := vas.LatestAuditRecords(ctx, []int{42, 43, 44})
	require.NoError(t, err)
	require.Len(t, records, 2)
	require.Equal(t, FileAuditStatusNormal, records[42].Status)
	require.Equal(t, FileAuditStatusViolation, records[43].Status)
	_, ok := records[44]
	require.False(t, ok)
}

// TestFileAuditPermissions covers the flag decoding and Allowed() semantics.
func TestFileAuditPermissions(t *testing.T) {
	// Empty permissions allow everything.
	require.True(t, ParseFileAuditPermissions("").Allowed("download"))

	allow := true
	deny := false
	p := &FileAuditPermissions{Download: &deny, DirectLink: &allow}
	require.False(t, p.Allowed("download"))
	require.True(t, p.Allowed("direct_link"))
	require.True(t, p.Allowed("preview"))

	// Round-trip through the stored JSON string.
	decoded := ParseFileAuditPermissions(p.String())
	require.NotNil(t, decoded)
	require.False(t, decoded.Allowed("download"))
	require.True(t, decoded.Allowed("shortlink"))

	// Invalid JSON falls back to allow-all.
	require.True(t, ParseFileAuditPermissions("{invalid").Allowed("download"))
}

// TestFileAuditAppealLifecycle covers the appeal state machine.
func TestFileAuditAppealLifecycle(t *testing.T) {
	vas, ctx := newFileAuditTestClient(t)

	recordID := 1
	appeal, err := vas.CreateAuditAppeal(ctx, &FileAuditAppeal{
		RecordID:    &recordID,
		FileID:      42,
		UserID:      7,
		Reason:      "it is a false positive",
		Attachments: "[1,2]",
	})
	require.NoError(t, err)
	require.Equal(t, FileAuditAppealPending, appeal.Status)

	active, err := vas.GetActiveAuditAppeal(ctx, 42)
	require.NoError(t, err)
	require.NotNil(t, active)
	require.Equal(t, appeal.ID, active.ID)

	// Approve conditionally on the pending status.
	admin := 1
	now := approvedNow()
	approved := FileAuditAppealApproved
	require.NoError(t, vas.UpdateAuditAppeal(ctx, appeal.ID, &AuditAppealUpdateFields{
		Status:       &approved,
		AdminNote:    strPtr("restored"),
		HandledBy:    &admin,
		HandledAt:    now,
		ExpectStatus: strPtr(FileAuditAppealPending),
	}))

	// A second conditional update must lose the race.
	rejected := FileAuditAppealRejected
	require.ErrorIs(t, vas.UpdateAuditAppeal(ctx, appeal.ID, &AuditAppealUpdateFields{
		Status:       &rejected,
		ExpectStatus: strPtr(FileAuditAppealPending),
	}), ErrAuditAppealStatusConflict)

	// No active appeal remains.
	active, err = vas.GetActiveAuditAppeal(ctx, 42)
	require.NoError(t, err)
	require.Nil(t, active)

	appeals, err := vas.ListAuditAppealsForUser(ctx, 7)
	require.NoError(t, err)
	require.Len(t, appeals, 1)
	require.Equal(t, FileAuditAppealApproved, appeals[0].Status)
	require.Equal(t, "[1,2]", appeals[0].Attachments)
}

// TestFileAuditAppealImages covers evidence image registration and lookup.
func TestFileAuditAppealImages(t *testing.T) {
	vas, ctx := newFileAuditTestClient(t)

	img, err := vas.CreateAuditAppealImage(ctx, &FileAuditAppealImage{
		UserID: 7,
		FileID: 100,
		Path:   "/违规申诉举证/appeal_7_1.png",
		Size:   2048,
		Mime:   "image/png",
	})
	require.NoError(t, err)
	require.Equal(t, "/违规申诉举证/appeal_7_1.png", img.Path)

	got, err := vas.GetAuditAppealImageByID(ctx, img.ID)
	require.NoError(t, err)
	require.Equal(t, "image/png", got.Mime)

	count, err := vas.CountAuditAppealImages(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	count, err = vas.CountAuditAppealImages(ctx, 8)
	require.NoError(t, err)
	require.Equal(t, 0, count)
}
