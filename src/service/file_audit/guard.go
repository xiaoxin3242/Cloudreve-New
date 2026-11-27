// Package fileaudit implements the file audit/moderation system: marking
// files as violating, fine-grained access flags, user appeals and the guard
// used by every download/preview/link entry point.
package fileaudit

import (
	"context"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
)

// Guard actions matched against inventory.FileAuditPermissions. Re-exported
// from the inventory guard for service-layer callers.
const (
	ActionDownload       = inventory.FileAuditActionDownload
	ActionDirectLink     = inventory.FileAuditActionDirectLink
	ActionShortLink      = inventory.FileAuditActionShortLink
	ActionPreview        = inventory.FileAuditActionPreview
	ActionWebDAVVisible  = inventory.FileAuditActionWebDAVVisible
	ActionWebDAVDownload = inventory.FileAuditActionWebDAVDownload
	ActionWebDAVModify   = inventory.FileAuditActionWebDAVModify
)

// ViolationError is returned when a file is blocked. The frontend matches
// serializer.CodeFileViolated and renders the custom notice; the reason is
// appended so a blocked user immediately knows why. A structured detail
// (hashid file id + reason) travels as the response Data so the frontend can
// offer a direct appeal entry for the blocked file.
func ViolationError(ctx context.Context, record *inventory.FileAuditRecord) serializer.AppError {
	msg := "File has been flagged as violating"
	detail := serializer.ViolationDetail{}
	if record != nil {
		detail.Reason = record.Reason
		if dep := dependency.FromContext(ctx); dep != nil {
			if encoded, err := dep.HashIDEncoder().Encode([]int{record.FileID, hashid.FileID}); err == nil {
				detail.FileID = encoded
			}
		}
		if record.Reason != "" {
			msg += ": " + record.Reason
		}
	}
	return serializer.NewError(serializer.CodeFileViolated, msg, detail)
}

// ViolationOf returns the current violation record of one file, or nil when
// the file is clean or the audit feature is disabled.
func ViolationOf(ctx context.Context, fileID int) (*inventory.FileAuditRecord, error) {
	dep := dependency.FromContext(ctx)
	cfg := dep.SettingProvider().FileAudit(ctx)
	if !cfg.Enabled {
		return nil, nil
	}
	rec, err := dep.VASClient().GetLatestAuditRecord(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if rec == nil || rec.Status != inventory.FileAuditStatusViolation {
		return nil, nil
	}
	return rec, nil
}

// ViolationsFor returns the violation records for the given file ids. Files
// that are clean (or when the feature is disabled) are absent from the map.
func ViolationsFor(ctx context.Context, fileIDs []int) (map[int]*inventory.FileAuditRecord, error) {
	res := make(map[int]*inventory.FileAuditRecord)
	if len(fileIDs) == 0 {
		return res, nil
	}
	dep := dependency.FromContext(ctx)
	cfg := dep.SettingProvider().FileAudit(ctx)
	if !cfg.Enabled {
		return res, nil
	}
	records, err := dep.VASClient().LatestAuditRecords(ctx, fileIDs)
	if err != nil {
		return nil, err
	}
	for fileID, rec := range records {
		if rec.Status == inventory.FileAuditStatusViolation {
			res[fileID] = rec
		}
	}
	return res, nil
}

// EnsureAllowed rejects when fileID is violating and the action is not
// permitted by the record's permission flags.
func EnsureAllowed(ctx context.Context, fileID int, action string) error {
	rec, err := ViolationOf(ctx, fileID)
	if err != nil {
		return err
	}
	if rec == nil {
		return nil
	}
	if !rec.ParsedPermissions().Allowed(action) {
		return ViolationError(ctx, rec)
	}
	return nil
}

// RegisterGuard installs the service implementation into the inventory-level
// guard registry so lower-level packages (file manager, WebDAV, shortlink)
// can enforce file audit rules without importing this package.
func RegisterGuard(dep dependency.Dep) {
	inventory.RegisterFileAuditGuard(fileAuditDependencyGuard{dep: dep})
}

type fileAuditDependencyGuard struct {
	dep dependency.Dep
}

// EnsureAllowed implements inventory.FileAuditGuard. The dependency-aware
// context carries the per-request dep; calls from lower layers reuse it.
func (g fileAuditDependencyGuard) EnsureAllowed(ctx context.Context, fileID int, action string) error {
	return EnsureAllowed(ctx, fileID, action)
}

// EnsureAllAllowed rejects when any of the files is violating and the action
// is not permitted. It returns the same error shape as the single-file
// ViolationError — reason included — so the frontend extracts and displays
// the first offender's reason with the shared "flagged as violating" marker.
func EnsureAllAllowed(ctx context.Context, fileIDs []int, action string) error {
	violations, err := ViolationsFor(ctx, fileIDs)
	if err != nil {
		return err
	}
	if len(violations) == 0 {
		return nil
	}
	for _, fileID := range fileIDs {
		rec, ok := violations[fileID]
		if !ok {
			continue
		}
		if !rec.ParsedPermissions().Allowed(action) {
			return ViolationError(ctx, rec)
		}
	}
	return nil
}
