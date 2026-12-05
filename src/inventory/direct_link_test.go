package inventory

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/ent/enttest"
	"github.com/cloudreve/Cloudreve/v4/pkg/boolset"
	"github.com/cloudreve/Cloudreve/v4/pkg/conf"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/stretchr/testify/require"
)

func newDirectLinkTestClient(t *testing.T) (DirectLinkClient, *ent.Client, context.Context) {
	t.Helper()
	ctx := context.Background()
	client := enttest.Open(t, "sqlite3", filepath.Join(t.TempDir(), "direct_link.db"))
	t.Cleanup(func() { _ = client.Close() })

	encoder, err := hashid.New("direct-link-test")
	require.NoError(t, err)

	// The short link table is created by the short link module at boot. The
	// rename hook updates it best effort, so it is created here to assert the
	// snapshot really follows the rename.
	_, err = client.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS short_links (
			id integer PRIMARY KEY, file_id bigint, file_name varchar(255), updated_at datetime)`)
	require.NoError(t, err)

	return NewDirectLinkClient(client, conf.SQLiteDB, encoder), client, ctx
}

// newTestFile creates the minimum file row a direct link can point at.
func newTestFile(t *testing.T, ctx context.Context, client *ent.Client, name string) int {
	t.Helper()
	group, err := client.Group.Create().
		SetName("dl-test").
		SetPermissions(&boolset.BooleanSet{}).
		SetMaxStorage(0).
		SetSpeedLimit(0).
		Save(ctx)
	require.NoError(t, err)
	u, err := client.User.Create().
		SetEmail(name + "@example.com").
		SetNick(name).
		SetGroupID(group.ID).
		Save(ctx)
	require.NoError(t, err)
	f, err := client.File.Create().
		SetName(name).
		SetType(0).
		SetOwnerID(u.ID).
		Save(ctx)
	require.NoError(t, err)
	return f.ID
}

// TestGetByNameIDFallsBackToID is the regression test for a short link
// redirecting to the wrong folder: the name in /f/{id}/{name} is a snapshot, so
// a renamed file left it stale and the lookup failed. The 404 handler then
// applied the admin repair rules, which pointed visitors at another folder.
func TestGetByNameIDFallsBackToID(t *testing.T) {
	client, raw, ctx := newDirectLinkTestClient(t)

	fileID := newTestFile(t, ctx, raw, "小飞机")
	link, err := raw.DirectLink.Create().
		SetName("小飞机").
		SetFileID(fileID).
		SetSpeed(0).
		SetDownloads(0).
		Save(ctx)
	require.NoError(t, err)

	// Exact name still resolves.
	got, err := client.GetByNameID(ctx, link.ID, "小飞机")
	require.NoError(t, err)
	require.Equal(t, link.ID, got.ID)

	// A stale name must still resolve by id: this is what a renamed folder
	// produces, and failing here is what sent visitors to the wrong folder.
	got, err = client.GetByNameID(ctx, link.ID, "蜂鸟")
	require.NoError(t, err)
	require.Equal(t, link.ID, got.ID)

	// An unknown id must not silently borrow another link.
	_, err = client.GetByNameID(ctx, link.ID+9999, "小飞机")
	require.Error(t, err)
}

// TestRenameForFileRefreshesSnapshots asserts that renaming a file updates the
// stored name of every direct link bound to it and the short link snapshot, so
// the advertised /f/{id}/{name} address stays correct instead of merely
// happening to resolve through the id fallback.
func TestRenameForFileRefreshesSnapshots(t *testing.T) {
	client, raw, ctx := newDirectLinkTestClient(t)

	fileID := newTestFile(t, ctx, raw, "小飞机")
	// Two links for the same file, as created under different speed limits.
	for _, speed := range []int{0, 1024} {
		_, err := raw.DirectLink.Create().
			SetName("小飞机").
			SetFileID(fileID).
			SetSpeed(speed).
			SetDownloads(0).
			Save(ctx)
		require.NoError(t, err)
	}
	_, err := raw.ExecContext(ctx,
		`INSERT INTO short_links (id, file_id, file_name) VALUES (1, ?, '小飞机')`, fileID)
	require.NoError(t, err)

	affected, err := client.RenameForFile(ctx, fileID, "蜂鸟")
	require.NoError(t, err)
	require.EqualValues(t, 2, affected)

	links, err := raw.DirectLink.Query().All(ctx)
	require.NoError(t, err)
	require.Len(t, links, 2)
	for _, l := range links {
		require.Equal(t, "蜂鸟", l.Name)
	}

	// The short link snapshot follows too.
	rows, err := raw.QueryContext(ctx, `SELECT file_name FROM short_links WHERE file_id = ?`, fileID)
	require.NoError(t, err)
	require.True(t, rows.Next())
	var stored string
	require.NoError(t, rows.Scan(&stored))
	require.Equal(t, "蜂鸟", stored)
	// Close before the next write: sqlite has a single writer and an open
	// cursor would keep the database locked.
	require.NoError(t, rows.Close())

	// A link of another file is untouched.
	otherFile := newTestFile(t, ctx, raw, "别的文件夹")
	_, err = raw.DirectLink.Create().
		SetName("别的文件夹").
		SetFileID(otherFile).
		SetSpeed(0).
		SetDownloads(0).
		Save(ctx)
	require.NoError(t, err)

	affected, err = client.RenameForFile(ctx, fileID, "新名字")
	require.NoError(t, err)
	require.EqualValues(t, 2, affected)

	links, err = raw.DirectLink.Query().All(ctx)
	require.NoError(t, err)
	for _, l := range links {
		if l.FileID == otherFile {
			require.Equal(t, "别的文件夹", l.Name)
		}
		if l.FileID == fileID {
			require.Equal(t, "新名字", l.Name)
		}
	}
}
