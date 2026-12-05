package inventory

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/ent/directlink"
	"github.com/cloudreve/Cloudreve/v4/ent/schema"
	"github.com/cloudreve/Cloudreve/v4/pkg/conf"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
)

const (
	DirectLinkTypeFile   = 0
	DirectLinkTypeFolder = 1

	// Password scopes for folder direct links: full protection guards the
	// listing AND every child path; listing-only guards the browsing page
	// while direct child paths stay open (the file name acts as the token);
	// download-only leaves the browsing page open but guards every child
	// path (visitors see what is inside, downloading needs the password).
	PasswordScopeFull         = 0
	PasswordScopeListingOnly  = 1
	PasswordScopeDownloadOnly = 2
)

type (
	DirectLinkClient interface {
		TxOperator
		// GetByNameID get direct link by name and id
		GetByNameID(ctx context.Context, id int, name string) (*ent.DirectLink, error)
		// RenameForFile refreshes the stored name snapshot of every direct
		// link bound to a file, so the /f/{id}/{name} address keeps resolving
		// after the file was renamed.
		RenameForFile(ctx context.Context, fileID int, newName string) (int, error)
		// GetByID get direct link by id
		GetByID(ctx context.Context, id int) (*ent.DirectLink, error)
		// GetType gets the type of direct link, file or folder
		GetType(ctx context.Context, id int) (int, error)
		// SetType sets the type of direct link
		SetType(ctx context.Context, id int, linkType int) error
		// GetPasswordHash returns the bcrypt hash of the folder direct link
		// password; an empty string means no password is set (the optional
		// protection is off for that link).
		GetPasswordHash(ctx context.Context, id int) (string, error)
		// SetPasswordHash stores or clears (empty string) the folder direct
		// link password.
		SetPasswordHash(ctx context.Context, id int, hash string) error
		// GetPasswordScope returns the protection scope: 0 = full (listing
		// and child paths), 1 = listing only. Only meaningful when a password
		// hash is set.
		GetPasswordScope(ctx context.Context, id int) (int, error)
		// SetPasswordScope stores the protection scope.
		SetPasswordScope(ctx context.Context, id int, scope int) error
		// Delete delete direct link by id
		Delete(ctx context.Context, id int) error
	}
	LoadDirectLinkFile struct{}
)

func NewDirectLinkClient(client *ent.Client, dbType conf.DBType, hasher hashid.Encoder) DirectLinkClient {
	return &directLinkClient{
		client:      client,
		hasher:      hasher,
		maxSQlParam: sqlParamLimit(dbType),
	}
}

type directLinkClient struct {
	maxSQlParam int
	client      *ent.Client
	hasher      hashid.Encoder
}

func (c *directLinkClient) SetClient(newClient *ent.Client) TxOperator {
	return &directLinkClient{client: newClient, hasher: c.hasher, maxSQlParam: c.maxSQlParam}
}

func (c *directLinkClient) GetClient() *ent.Client {
	return c.client
}

func (d *directLinkClient) GetByID(ctx context.Context, id int) (*ent.DirectLink, error) {
	return withDirectLinkEagerLoading(ctx, d.client.DirectLink.Query().Where(directlink.ID(id))).
		First(ctx)
}

func (d *directLinkClient) GetByNameID(ctx context.Context, id int, name string) (*ent.DirectLink, error) {
	res, err := withDirectLinkEagerLoading(ctx, d.client.DirectLink.Query().Where(directlink.ID(id), directlink.Name(name))).
		First(ctx)
	if err != nil {
		if !ent.IsNotFound(err) {
			return nil, err
		}
		// The name column is a snapshot taken when the link was created;
		// renaming the file afterwards leaves it stale (see
		// directLinkClient.RenameForFile). The name segment of /f/{id}/{name}
		// would then stop matching and a perfectly healthy link would 404 -
		// and the 404 handler would hand the visitor to the admin repair
		// rules, which may point at an entirely different folder. The id is
		// the authoritative part of the address, so retry without the name
		// instead of failing the whole request.
		res, err = withDirectLinkEagerLoading(ctx, d.client.DirectLink.Query().Where(directlink.ID(id))).
			First(ctx)
		if err != nil {
			return nil, err
		}
	}

	// Increase download counter
	_, _ = d.client.DirectLink.Update().Where(directlink.ID(res.ID)).SetDownloads(res.Downloads + 1).Save(ctx)

	return res, nil
}

// RenameForFile refreshes the name snapshot of every direct link that points at
// fileID. The name is both the last segment of the public /f/{id}/{name} address
// and the key GetByNameID matches on, so leaving it behind on a rename breaks
// existing links: the old URL keeps working only by accident and the new one is
// never advertised. Every direct link of the file is refreshed, not just the
// first one: links created under different group speed limits are separate rows
// and must stay consistent with the file they serve.
func (d *directLinkClient) RenameForFile(ctx context.Context, fileID int, newName string) (int, error) {
	if fileID <= 0 || newName == "" {
		return 0, nil
	}

	affected, err := d.client.DirectLink.Update().
		Where(directlink.FileID(fileID)).
		SetName(newName).
		Save(ctx)
	if err != nil {
		return affected, err
	}

	// short_links carries a second snapshot of the same name, taken when the
	// short link was created. It backs the management list when the joined
	// direct link is gone and is part of the keyword search, so it must follow
	// the rename too. The update is deliberately best effort: the table is
	// created by the short link module at boot and does not exist on a build
	// where that module never ran, which must not fail the rename.
	//
	// It lives here rather than in the short link package because the package
	// imports the file manager (for the redirect path), so calling into it from
	// the rename hook would be an import cycle.
	query := "UPDATE short_links SET file_name = ?, updated_at = ? WHERE file_id = ?"
	if d.client.Driver().Dialect() == dialect.Postgres {
		query = "UPDATE short_links SET file_name = $1, updated_at = $2 WHERE file_id = $3"
	}
	if err := d.client.Driver().Exec(ctx, query, []any{newName, time.Now(), fileID}, new(sql.Result)); err != nil {
		return affected, nil
	}

	return affected, nil
}

func (d *directLinkClient) Delete(ctx context.Context, id int) error {
	ctx = schema.SkipSoftDelete(ctx)
	_, err := d.client.DirectLink.Delete().Where(directlink.ID(id)).Exec(ctx)
	return err
}

// GetType reads the Pro-only direct link type column. It is kept out of the
// generated ent model so schema generation stays untouched.
func (d *directLinkClient) GetType(ctx context.Context, id int) (int, error) {
	query := "SELECT type FROM direct_links WHERE id = ?"
	if d.client.Driver().Dialect() == dialect.Postgres {
		query = "SELECT type FROM direct_links WHERE id = $1"
	}

	rows := new(entsql.Rows)
	if err := d.client.Driver().Query(ctx, query, []any{id}, rows); err != nil {
		return DirectLinkTypeFile, err
	}
	defer rows.Close()

	if !rows.Next() {
		return DirectLinkTypeFile, sql.ErrNoRows
	}

	var linkType int
	if err := rows.Scan(&linkType); err != nil {
		return DirectLinkTypeFile, err
	}
	return linkType, rows.Err()
}

func (d *directLinkClient) SetType(ctx context.Context, id int, linkType int) error {
	query := "UPDATE direct_links SET type = ? WHERE id = ?"
	args := []any{linkType, id}
	if d.client.Driver().Dialect() == dialect.Postgres {
		query = "UPDATE direct_links SET type = $1 WHERE id = $2"
	}

	if err := d.client.Driver().Exec(ctx, query, args, new(sql.Result)); err != nil {
		return fmt.Errorf("failed to update direct link type: %w", err)
	}
	return nil
}

// GetPasswordHash reads the optional folder direct link password hash. Like
// GetType it is kept out of the generated ent model so schema generation
// stays untouched. An empty hash means the protection is not enabled.
func (d *directLinkClient) GetPasswordHash(ctx context.Context, id int) (string, error) {
	query := "SELECT password_hash FROM direct_links WHERE id = ?"
	if d.client.Driver().Dialect() == dialect.Postgres {
		query = "SELECT password_hash FROM direct_links WHERE id = $1"
	}

	rows := new(entsql.Rows)
	if err := d.client.Driver().Query(ctx, query, []any{id}, rows); err != nil {
		return "", err
	}
	defer rows.Close()

	if !rows.Next() {
		return "", sql.ErrNoRows
	}

	var hash sql.NullString
	if err := rows.Scan(&hash); err != nil {
		return "", err
	}
	return hash.String, rows.Err()
}

func (d *directLinkClient) SetPasswordHash(ctx context.Context, id int, hash string) error {
	query := "UPDATE direct_links SET password_hash = ? WHERE id = ?"
	args := []any{hash, id}
	if d.client.Driver().Dialect() == dialect.Postgres {
		query = "UPDATE direct_links SET password_hash = $1 WHERE id = $2"
	}

	if err := d.client.Driver().Exec(ctx, query, args, new(sql.Result)); err != nil {
		return fmt.Errorf("failed to update direct link password: %w", err)
	}
	return nil
}

// GetPasswordScope reads the protection scope; defaulting to full (0) on any
// read problem keeps the safe behavior.
func (d *directLinkClient) GetPasswordScope(ctx context.Context, id int) (int, error) {
	query := "SELECT password_scope FROM direct_links WHERE id = ?"
	if d.client.Driver().Dialect() == dialect.Postgres {
		query = "SELECT password_scope FROM direct_links WHERE id = $1"
	}

	rows := new(entsql.Rows)
	if err := d.client.Driver().Query(ctx, query, []any{id}, rows); err != nil {
		return PasswordScopeFull, err
	}
	defer rows.Close()

	if !rows.Next() {
		return PasswordScopeFull, sql.ErrNoRows
	}

	var scope int
	if err := rows.Scan(&scope); err != nil {
		return PasswordScopeFull, err
	}
	return scope, rows.Err()
}

func (d *directLinkClient) SetPasswordScope(ctx context.Context, id int, scope int) error {
	query := "UPDATE direct_links SET password_scope = ? WHERE id = ?"
	args := []any{scope, id}
	if d.client.Driver().Dialect() == dialect.Postgres {
		query = "UPDATE direct_links SET password_scope = $1 WHERE id = $2"
	}

	if err := d.client.Driver().Exec(ctx, query, args, new(sql.Result)); err != nil {
		return fmt.Errorf("failed to update direct link password scope: %w", err)
	}
	return nil
}

func withDirectLinkEagerLoading(ctx context.Context, q *ent.DirectLinkQuery) *ent.DirectLinkQuery {
	if v, ok := ctx.Value(LoadDirectLinkFile{}).(bool); ok && v {
		q.WithFile(func(m *ent.FileQuery) {
			withFileEagerLoading(ctx, m)
		})
	}
	return q
}
