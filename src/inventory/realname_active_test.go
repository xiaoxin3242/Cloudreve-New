package inventory

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/ent"
	_ "modernc.org/sqlite"
)

func newRealnameTestDB(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "realname.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)

	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	t.Cleanup(func() {
		_ = client.Close()
	})

	// Columns must match the projection used by queryOneVerification.
	if _, err := db.Exec(`CREATE TABLE realname_verifications (
  id integer PRIMARY KEY AUTOINCREMENT,
  created_at datetime NOT NULL,
  updated_at datetime NOT NULL,
  deleted_at datetime NULL,
  user_id integer NOT NULL,
  template_id integer NOT NULL,
  provider varchar(64) NOT NULL,
  method varchar(64) NOT NULL,
  status varchar(32) NOT NULL,
  real_name_enc text NULL,
  real_name_mask varchar(64) NOT NULL DEFAULT '',
  id_card_enc text NULL,
  id_card_mask varchar(64) NOT NULL DEFAULT '',
  id_card_valid_to datetime NULL,
  token text NULL,
  provider_ref varchar(128) NULL,
  order_id integer NULL,
  fee bigint NOT NULL DEFAULT 0,
  verified_at datetime NULL,
  expires_at datetime NULL,
  fail_reason text NULL,
  extra text NULL
)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	return client, db
}

func insertRealnameRow(t *testing.T, db *sql.DB, status string, expiresAt any) {
	t.Helper()
	now := time.Now()
	if _, err := db.Exec(`INSERT INTO realname_verifications
(created_at, updated_at, user_id, template_id, provider, method, status, expires_at)
VALUES (?, ?, 1, 1, 'ojwyun', 'h5_authority', ?, ?)`, now, now, status, expiresAt); err != nil {
		t.Fatalf("insert row: %v", err)
	}
}

// TestGetActiveVerifiedVerificationMissing is the regression test for the
// production 50001: a user without any valid record used to get an error, which
// Submit then reported as an internal failure, blocking every first-time user.
func TestGetActiveVerifiedVerificationMissing(t *testing.T) {
	client, db := newRealnameTestDB(t)
	rc := NewRealnameClient(client)
	ctx := context.Background()

	got, err := rc.GetActiveVerifiedVerification(ctx, 1)
	if err != nil {
		t.Fatalf("a missing record must not be an error, got %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil record, got %+v", got)
	}

	insertRealnameRow(t, db, RealnameStatusPending, nil)
	got, err = rc.GetActiveVerifiedVerification(ctx, 1)
	if err != nil || got != nil {
		t.Fatalf("a pending record must not count as verified: %+v %v", got, err)
	}
}

func TestGetActiveVerifiedVerificationValidity(t *testing.T) {
	client, db := newRealnameTestDB(t)
	rc := NewRealnameClient(client)
	ctx := context.Background()

	insertRealnameRow(t, db, RealnameStatusVerified, time.Now().Add(-time.Hour))
	got, err := rc.GetActiveVerifiedVerification(ctx, 1)
	if err != nil || got != nil {
		t.Fatalf("an expired record must not count: %+v %v", got, err)
	}

	insertRealnameRow(t, db, RealnameStatusVerified, time.Now().Add(time.Hour))
	got, err = rc.GetActiveVerifiedVerification(ctx, 1)
	if err != nil {
		t.Fatalf("valid record lookup: %v", err)
	}
	if got == nil {
		t.Fatal("a valid record must be returned")
	}
	if got.Status != RealnameStatusVerified {
		t.Fatalf("unexpected status %q", got.Status)
	}
}
