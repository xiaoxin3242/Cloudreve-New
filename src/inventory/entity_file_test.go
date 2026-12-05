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

func newEntityFileTestClient(t *testing.T) (FileClient, *ent.Client, context.Context, *ent.User, *ent.StoragePolicy) {
	t.Helper()
	ctx := context.Background()
	client := enttest.Open(t, "sqlite3", filepath.Join(t.TempDir(), "entity_file.db"))
	t.Cleanup(func() { _ = client.Close() })

	encoder, err := hashid.New("entity-file-test")
	require.NoError(t, err)

	group, err := client.Group.Create().
		SetName("ef-test").
		SetPermissions(&boolset.BooleanSet{}).
		Save(ctx)
	require.NoError(t, err)

	u, err := client.User.Create().
		SetEmail("ef@example.com").
		SetNick("ef").
		SetGroupID(group.ID).
		Save(ctx)
	require.NoError(t, err)

	// entity.storage_policy_entities is a foreign key, so a real policy row is
	// required before an entity can be inserted.
	policy, err := client.StoragePolicy.Create().
		SetName("ef-policy").
		SetType("local").
		SetServer("").
		SetBucketName("").
		SetIsPrivate(true).
		SetAccessKey("").
		SetSecretKey("").
		SetMaxSize(0).
		SetDirNameRule("uploads/{uid}/{path}").
		SetFileNameRule("{random}").
		Save(ctx)
	require.NoError(t, err)

	return NewFileClient(client, conf.SQLiteDB, encoder), client, ctx, u, policy
}

// GetFilesByEntityID replaces (*ent.Entity).QueryFile() at the content-serving
// call site. One entity is shared by several files through deduplication, so
// every referencing file must come back.
func TestGetFilesByEntityIDReturnsAllReferencingFiles(t *testing.T) {
	fc, client, ctx, u, policy := newEntityFileTestClient(t)

	entity, err := client.Entity.Create().
		SetType(0).
		SetSize(10).
		SetSource("source").
		SetStoragePolicyEntities(policy.ID).
		SetCreatedBy(u.ID).
		Save(ctx)
	require.NoError(t, err)

	// Two files deduplicate onto the same entity.
	first, err := client.File.Create().
		SetName("first.excalidraw").
		SetType(0).
		SetOwnerID(u.ID).
		Save(ctx)
	require.NoError(t, err)
	second, err := client.File.Create().
		SetName("second.excalidraw").
		SetType(0).
		SetOwnerID(u.ID).
		Save(ctx)
	require.NoError(t, err)

	require.NoError(t, client.Entity.UpdateOne(entity).AddFileIDs(first.ID, second.ID).Exec(ctx))

	files, err := fc.GetFilesByEntityID(ctx, entity.ID)
	require.NoError(t, err)
	require.Len(t, files, 2)

	names := []string{files[0].Name, files[1].Name}
	require.ElementsMatch(t, []string{"first.excalidraw", "second.excalidraw"}, names)
}

// An entity nobody references yields an empty slice, not an error.
func TestGetFilesByEntityIDWithoutReferences(t *testing.T) {
	fc, client, ctx, u, policy := newEntityFileTestClient(t)

	entity, err := client.Entity.Create().
		SetType(0).
		SetSize(1).
		SetSource("source").
		SetStoragePolicyEntities(policy.ID).
		SetCreatedBy(u.ID).
		Save(ctx)
	require.NoError(t, err)

	files, err := fc.GetFilesByEntityID(ctx, entity.ID)
	require.NoError(t, err)
	require.Empty(t, files)
}

// A non-positive id is a programming error, not a query for "everything".
func TestGetFilesByEntityIDRejectsInvalidID(t *testing.T) {
	fc, _, ctx, _, _ := newEntityFileTestClient(t)

	_, err := fc.GetFilesByEntityID(ctx, 0)
	require.Error(t, err)
	_, err = fc.GetFilesByEntityID(ctx, -1)
	require.Error(t, err)
}
