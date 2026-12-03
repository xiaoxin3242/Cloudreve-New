package webdav

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
	"github.com/gofrs/uuid"
)

// DavWriteIntentPrefix is the KV key prefix for WebDAV gateway write-intent
// markers. While a slave gateway PUT is in flight, the marker conflicts other
// gateway prepares on the same URI, eliminating the TOCTOU window between the
// prepare-time lock/audit checks and the actual storage write.
const DavWriteIntentPrefix = "cr_dav_write_intent/"

// davPrepareMustFallback reports whether a gateway PUT against policy must be
// relayed to master up front instead of attempted on the slave. slaveNodeID is
// the ID of the node running this gateway (0 when unknown).
//
// Only cases that the slave can never serve qualify:
//   - policy-level relay: the operator explicitly asked for server-relayed
//     transfers;
//   - master local disk (NodeID == 0): the files live on the master's own
//     filesystem, which the slave cannot reach;
//   - node storage (remote) belonging to a different node: this slave would
//     have to proxy the body through a third node, and the policy's node edge
//     is not part of the prepare payload, so the remote driver has no target.
//
// OneDrive deliberately does NOT qualify: slaves ship a slaveCredManager that
// fetches the OAuth access token from master over a signed RPC and then talks
// to Microsoft Graph directly, so the file body never touches the master. It
// relays only when that token fetch fails at write time (see
// IsCredentialUnavailable).
//
// Every other backend (oss/cos/s3/ks3/obs/qiniu/upyun) carries its credentials
// inside the storage policy record, which master includes in the prepare
// response, so the slave can talk to the backend directly.
func davPrepareMustFallback(policy *ent.StoragePolicy, slaveNodeID int) bool {
	if policy == nil {
		return false
	}

	if policy.Settings != nil && policy.Settings.Relay {
		return true
	}

	switch policy.Type {
	case types.PolicyTypeLocal:
		return policy.NodeID == 0
	case types.PolicyTypeRemote:
		// Belongs to this very node: CastStoragePolicyOnSlave rewrites it to
		// local, so writing locally is correct (and free of an extra hop).
		// Anything else must be handled by master.
		return slaveNodeID == 0 || policy.NodeID != slaveNodeID
	}

	return false
}

// GatewayPrepare runs the same pre-flight checks as the master-side WebDAV PUT
// handler (lock conflict validation + file audit interception) and creates an
// upload session for a slave WebDAV gateway PUT. It is invoked through the
// slave RPC endpoint. When the target storage policy cannot be written by the
// slave (master local disk, or policy-level relay enabled), the returned
// response instructs the slave to relay the PUT to master instead.
func GatewayPrepare(c *gin.Context, user *ent.User, fm manager.FileManager, davPath, ifHeader string, size int64) (*fs.StatelessDavPrepareResponse, error) {
	// The slave relays the client's original `If` header; feed it into the
	// request so confirmLock can evaluate it.
	if ifHeader != "" {
		c.Request.Header.Set("If", ifHeader)
	} else {
		c.Request.Header.Del("If")
	}

	_, reqPath, status, err := stripPrefix(davPath, user)
	if err != nil {
		// Preserve the denial reason: a dot-path blocked by the
		// "block system files" option must map to 403 just like it does on
		// the master's direct WebDAV path, not to a generic 400 param error.
		if errors.Is(err, errSystemFileDisabled) || status == http.StatusForbidden {
			return nil, serializer.NewError(serializer.CodeNoPermissionErr, "system files are disabled for this account", err)
		}
		return nil, serializer.NewError(serializer.CodeParamErr, "invalid dav path", err)
	}

	ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}

	if user.Edges.DavAccounts != nil && len(user.Edges.DavAccounts) > 0 &&
		user.Edges.DavAccounts[0].Options.Enabled(int(types.DavAccountDisableSysFiles)) {
		if strings.HasPrefix(reqPath.Name(), ".") {
			return nil, serializer.NewError(serializer.CodeNoPermissionErr, "system files are disabled for this account", nil)
		}
	}

	release, ls, _, err := confirmLock(c, fm, user, ancestor, nil, uri, nil)
	if err != nil {
		// Keep the original error (e.g. CodeLockConflict) intact so the slave
		// gateway can map it to the proper HTTP status (423).
		return nil, err
	}
	defer release()
	ctx := fs.LockSessionToContext(c, ls)

	dep := dependency.FromContext(c)

	// Write-intent marker check: another gateway PUT to the same URI is
	// still in flight.
	if uri != nil {
		if _, occupied := dep.KV().Get(DavWriteIntentPrefix + uri.String()); occupied {
			return nil, serializer.NewError(serializer.CodeConflictUploadOngoing, "target is being written by another WebDAV request", nil)
		}
	}

	// File audit guard: overwriting an existing violating file is blocked
	// unless its audit record allows WebDAV modification. New files are
	// unaffected.
	if uri != nil {
		if existing, getErr := fm.Get(c, uri); getErr == nil && existing.Type() == types.FileTypeFile {
			if err := inventory.FileAuditEnsureAllowed(c, existing.ID(), inventory.FileAuditActionWebDAVModify); err != nil {
				return nil, err
			}
		}
	}

	// WebDAV PUT always overwrites: declare a version entity so that
	// PrepareUpload accepts an existing target file (a nil EntityType makes
	// it reject the request with ErrFileExisted). New files also take the
	// version-entity placeholder, same as the browser upload flow.
	entityTypeVersion := types.EntityTypeVersion
	fileData := &fs.UploadRequest{
		Props: &fs.UploadProps{
			Uri:                 uri,
			Size:                size,
			EntityType:          &entityTypeVersion,
			UploadSessionID:     uuid.Must(uuid.NewV4()).String(),
			ExpireAt:            time.Now().Add(dep.SettingProvider().UploadSessionTTL(c)),
			EncryptionSupported: []types.Cipher{types.CipherAES256CTR},
		},
		Mode: fs.ModeOverwrite,
	}

	session, err := fm.PrepareUpload(ctx, fileData)
	if err != nil {
		return nil, err
	}

	// Decide whether the slave can execute the upload locally. A master
	// local-disk policy or a policy with relay enabled must fall back to
	// master-side handling (relay through slave transparently). OAuth-backed
	// storage (OneDrive) relays too: its tokens live only in the master's
	// database, so a slave-local attempt fails outright.
	fallback := davPrepareMustFallback(session.Policy, cluster.NodeIdFromContext(ctx))

	// The fallback branch relays the whole PUT to master, which prepares its
	// own session. Release this prepare-only session (placeholder file, entity
	// row, reserved quota and lock) before returning, otherwise every fallback
	// PUT leaks a placeholder + quota reservation that no one ever completes.
	if fallback && uri != nil {
		_ = fm.CancelUploadSession(ctx, uri, session.Props.UploadSessionID)
	}

	// Only create the write-intent marker for the local-execution branch.
	// The fallback branch relays the PUT to master; creating a marker here
	// would block the relayed request itself.
	if !fallback && uri != nil {
		// The marker only needs to cover the local storage write (the client
		// body is already buffered before prepare), so cap it at 1 hour to
		// avoid self-locking the URI for a full upload session TTL if the
		// slave crashes before releasing it.
		ttl := max(1, int(dep.SettingProvider().UploadSessionTTL(c).Seconds()))
		ttl = min(ttl, 3600)
		if err := dep.KV().Set(DavWriteIntentPrefix+uri.String(), session.Props.UploadSessionID, ttl); err != nil {
			return nil, serializer.NewError(serializer.CodeInternalSetting, "Failed to create write intent marker", err)
		}
	}

	return &fs.StatelessDavPrepareResponse{
		Session:          session,
		Req:              fileData,
		FallbackToMaster: fallback,
	}, nil
}
