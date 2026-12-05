package explorer

import (
	"fmt"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster/routes"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager/entitysource"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/audit"
	"github.com/cloudreve/Cloudreve/v4/service/realname"
	"github.com/gin-gonic/gin"
)

type (
	EntityDownloadParameterCtx struct{}
	EntityDownloadService      struct {
		Name       string `uri:"name" binding:"required"`
		SpeedLimit int64  `uri:"speed"`
		Src        string `uri:"src"`
	}
)

// Serve serves file content
func (s *EntityDownloadService) Serve(c *gin.Context) error {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	m := manager.NewFileManager(dep, user)
	defer m.Recycle()

	entitySource, err := m.GetEntitySource(c, hashid.FromContext(c))
	if err != nil {
		return fmt.Errorf("failed to get entity source: %w", err)
	}

	defer entitySource.Close()

	// Real-name restriction. The content endpoint serves both personal
	// downloads and share downloads, so the permission bit is chosen from the
	// file ownership. The legacy exemption is evaluated against the requester:
	// an unverified visitor must not gain access merely because the file was
	// uploaded by an older user.
	entity := entitySource.Entity()
	ownerID := 0
	if entity != nil {
		if creator := entity.CreatedBy(); creator != nil {
			ownerID = creator.ID
		}
	}
	if err := realname.EnsureDownloadPermission(c, dep, user, ownerID); err != nil {
		if entity == nil || !realname.LegacyFileAllowed(c, dep, user, entity.CreatedAt()) {
			return err
		}
	}

	// Set cache header for public resource
	settings := dep.SettingProvider()
	maxAge := settings.PublicResourceMaxAge(c)
	c.Header("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAge))

	isDownload := c.Query(routes.IsDownloadQuery) != ""
	isThumb := c.Query(routes.IsThumbQuery) != ""

	// File audit re-check at serve time: a signed content URL can outlive the
	// flag (the file may be marked violating between the URL being issued and
	// the actual transfer, including through share downloads). One entity can
	// be referenced by several files (deduplication), so every referencing
	// file is checked - a single violating parent blocks the content.
	//
	// The lookup goes through FileClient rather than entity.Model().QueryFile():
	// the latter rebuilds an ent client from the entity's unexported config,
	// which only query-builder rows carry. An entity created by hand (for
	// example fs.NewEmptyEntity, whose config is the zero value) made that call
	// dereference a nil interceptor set and panic with
	// "invalid memory address or nil pointer dereference" on every download of
	// such an entity.
	auditAction := inventory.FileAuditActionPreview
	if isDownload && !isThumb {
		auditAction = inventory.FileAuditActionDownload
	}
	// A zero id means the entity has no database row yet (fs.NewEmptyEntity is
	// returned by DBFS.GetEntity for entityID 0). It cannot be referenced by
	// any file, so there is nothing to audit - and querying by id 0 would be
	// rejected as invalid.
	if entity != nil && entity.Model() != nil && entity.ID() > 0 {
		refFiles, refErr := dep.FileClient().GetFilesByEntityID(c.Request.Context(), entity.ID())
		if refErr != nil {
			return fmt.Errorf("failed to load referencing files: %w", refErr)
		}
		for _, refFile := range refFiles {
			if err := inventory.FileAuditEnsureAllowed(c.Request.Context(), refFile.ID, auditAction); err != nil {
				// The public cache header was already set; a blocked response
				// must never be cached by browsers or CDN edges.
				c.Header("Cache-Control", "no-store, no-cache, must-revalidate")
				return err
			}
		}
	}

	if isDownload && !isThumb {
		entry := &audit.LogEntry{Name: s.Name}
		if entitySource.Entity() != nil {
			entry.From = entitySource.Entity().Source()
		}
		audit.Record(c, audit.EventEntityDownloaded, entry,
			audit.WithEntity(hashid.FromContext(c)))
	}
	entitySource.Serve(c.Writer, c.Request,
		entitysource.WithSpeedLimit(s.SpeedLimit),
		entitysource.WithDownload(isDownload),
		entitysource.WithDisplayName(s.Name),
		entitysource.WithContext(c),
		entitysource.WithThumb(isThumb),
	)
	return nil
}

type (
	SetCurrentVersionParamCtx struct{}
	SetCurrentVersionService  struct {
		Uri     string `json:"uri" uri:"uri" binding:"required"`
		Version string `json:"version" uri:"version" binding:"required"`
	}
)

// Set sets the current version of the file
func (s *SetCurrentVersionService) Set(c *gin.Context) error {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	m := manager.NewFileManager(dep, user)
	defer m.Recycle()

	uri, err := fs.NewUriFromString(s.Uri)
	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "unknown uri", err)
	}

	versionId, err := dep.HashIDEncoder().Decode(s.Version, hashid.EntityID)
	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "unknown version id", err)
	}

	if err := m.SetCurrentVersion(c, uri, versionId); err != nil {
		return fmt.Errorf("failed to set current version: %w", err)
	}

	return nil
}

type (
	DeleteVersionParamCtx struct{}
	DeleteVersionService  struct {
		Uri     string `json:"uri" uri:"uri" binding:"required"`
		Version string `json:"version" uri:"version" binding:"required"`
	}
)

// Delete deletes the version of the file
func (s *DeleteVersionService) Delete(c *gin.Context) error {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	m := manager.NewFileManager(dep, user)
	defer m.Recycle()

	uri, err := fs.NewUriFromString(s.Uri)
	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "unknown uri", err)
	}

	versionId, err := dep.HashIDEncoder().Decode(s.Version, hashid.EntityID)
	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "unknown version id", err)
	}

	if err := m.DeleteVersion(c, uri, versionId); err != nil {
		return fmt.Errorf("failed to delete version: %w", err)
	}

	return nil
}
