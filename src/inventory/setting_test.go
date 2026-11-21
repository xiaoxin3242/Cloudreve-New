package inventory

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/ent"
	_ "modernc.org/sqlite"
)

// TestSettingSetCreatesMissingRow covers settings that were introduced by a
// later build (for example the real-name session TTL): the row does not exist,
// and a plain UPDATE would report success while saving nothing.
func TestSettingSetCreatesMissingRow(t *testing.T) {
	ctx := context.Background()

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "setting.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE "settings" (
  "id" integer NOT NULL PRIMARY KEY AUTOINCREMENT,
  "created_at" datetime NOT NULL,
  "updated_at" datetime NOT NULL,
  "deleted_at" datetime NULL,
  "name" varchar(255) NOT NULL,
  "value" text NOT NULL
)`); err != nil {
		t.Fatalf("create setting table: %v", err)
	}
	if _, err := db.Exec(`CREATE UNIQUE INDEX "settings_name" ON "settings" ("name")`); err != nil {
		t.Fatalf("create setting index: %v", err)
	}

	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	t.Cleanup(func() {
		_ = client.Close()
	})
	c := NewSettingClient(client, nil)

	if err := c.Set(ctx, map[string]string{"realname_session_ttl_minutes": "60"}); err != nil {
		t.Fatalf("set a missing setting: %v", err)
	}
	if got, err := c.Get(ctx, "realname_session_ttl_minutes"); err != nil || got != "60" {
		t.Fatalf("value after insert: %q err=%v", got, err)
	}

	// Updating an existing row must keep working.
	if err := c.Set(ctx, map[string]string{"realname_session_ttl_minutes": "90"}); err != nil {
		t.Fatalf("update an existing setting: %v", err)
	}
	if got, err := c.Get(ctx, "realname_session_ttl_minutes"); err != nil || got != "90" {
		t.Fatalf("value after update: %q err=%v", got, err)
	}
}
