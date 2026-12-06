package workflows

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/conf"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/diagnostics"
)

const (
	// extractSource is the diagnostics Source value used by archive extraction
	// failures. It is separate from http/webdav/ftp so the admin page can filter
	// "show me only failed extraction uploads": the code these entries carry
	// (CodeObjectExist) is also produced by ordinary HTTP uploads, and without a
	// dedicated source the two are indistinguishable.
	extractSource = "extract"

	// extractUploadCode is used when the failure carries no recognizable
	// application error. 40002 (CodeUploadFailed) keeps the entry in the
	// "warning" bucket under the same rule the HTTP pipeline uses.
	extractUploadCode = serializer.CodeUploadFailed

	// metaCacheKey mirrors davgateway.MetaCacheKey, written by the node
	// registration handshake. Read here so the task worker does not need to
	// import the gin-heavy davgateway package.
	metaCacheKey = "cr_dav_gateway_meta"

	// extractReportTimeout bounds the forward RPC. Extraction is a background
	// job, so a slow master must not pin a goroutine for long.
	extractReportTimeout = 5 * time.Second
)

// extractReportSlots caps concurrent forwards. Dropping is preferred over
// queueing when the master is unreachable and every entry fails.
var extractReportSlots = make(chan struct{}, 16)

// reportExtractUploadFailure records an archive extraction failure that happened
// while creating the upload session for one entry inside the archive.
//
// Extraction uploads every entry as a whole new file through
// FileManager.Update with fs.WithNoEntityType(). When that fails the task stops
// with a single line ("failed to upload file ... in archive file: ..."), which
// used to leave no trace on /admin/diagnostics: the failure never passes through
// the HTTP error pipeline, and on a slave node the local collector is not even
// started.
//
// The detail deliberately contains the facts needed to tell the two real sources
// of "Object existed" apart:
//
//   - dbfs.PrepareUpload rejects the request because the target path already
//     exists and is not a regular file (a concurrent extraction, a retried run
//     or an archive with duplicate entries left a folder behind);
//   - CreateFile hits a database unique constraint because the placeholder row
//     was inserted concurrently by another writer.
//
// ent.IsConstraintError() swallows the constraint name, so the raw error text is
// reproduced verbatim.
func reportExtractUploadFailure(ctx context.Context, dep dependency.Dep, node cluster.Node,
	archiveName, entryName string, entrySize int64, targetPath string,
	userID, taskID int, err error) {

	if dep == nil || err == nil {
		return
	}

	code, level := extractFailureLevel(err)
	message := fmt.Sprintf("Failed to extract %q from archive %q: %s", entryName, archiveName, err.Error())
	detail := extractFailureDetail(archiveName, entryName, entrySize, targetPath, userID, taskID, err)

	// A slave process does not start the diagnostics collector, so
	// diagnostics.Report() is a no-op there and the entry would be lost.
	//
	// The branch must be chosen by the process mode, NOT by node.IsMaster():
	// SlaveExtractArchiveTask obtains its node handle from NodePool.Get(),
	// which returns the *master* node (that handle is exactly how the slave
	// talks back to the master), so IsMaster() is true inside a slave process
	// as well. Testing it here silently routed every slave failure to the
	// no-op local collector, which is why /admin/diagnostics stayed empty.
	if node != nil && dep.ConfigProvider().System().Mode == conf.SlaveMode {
		forwardExtractFailure(ctx, dep, node, &fs.StatelessLogService{
			Source:  extractSource,
			Level:   level,
			Code:    code,
			Message: message,
			Detail:  detail,
			Path:    targetPath,
			Method:  "extract",
			UserID:  userID,
		})
		return
	}

	diagnostics.Report(diagnostics.Entry{
		Source:  extractSource,
		Level:   level,
		Code:    code,
		Message: message,
		Detail:  detail,
		Path:    targetPath,
		Method:  "extract",
		UserID:  userID,
	})
}

// forwardExtractFailure ships the entry to the master. Reporting must never
// affect the task result, so every outcome other than success is only logged at
// debug level, and the request runs detached from the caller's context (the
// extraction context is cancelled as soon as the task returns).
func forwardExtractFailure(ctx context.Context, dep dependency.Dep, node cluster.Node, payload *fs.StatelessLogService) {
	l := dep.Logger()

	select {
	case extractReportSlots <- struct{}{}:
	default:
		// Same backpressure policy as the WebDAV gateway: dropping beats turning a
		// flood of failures into a flood of RPCs.
		l.Debug("Extract task: dropping diagnostics report, too many already in flight")
		return
	}

	base := extractReportContext(ctx, dep)
	go func() {
		defer func() { <-extractReportSlots }()

		reportCtx, cancel := context.WithTimeout(base, extractReportTimeout)
		defer cancel()

		if err := node.ReportProtocolLog(reportCtx, payload); err != nil {
			l.Debug("Extract task: failed to forward diagnostics entry: %s", err)
		}
	}()
}

// extractReportContext keeps the metadata keys the master RPC needs but drops
// the caller's cancellation. Without it a task that is being cancelled would
// cancel the very report explaining why it failed.
func extractReportContext(ctx context.Context, dep dependency.Dep) context.Context {
	base := context.WithoutCancel(ctx)

	// The task context already carries both keys via prepareSlaveTaskCtx. Only
	// fill them in again when they are missing, so a report built from a bare
	// context still resolves the master endpoint.
	if cluster.MasterSiteUrlFromContext(base) == "" {
		if val, ok := metaString(dep, "master_url"); ok {
			base = context.WithValue(base, cluster.MasterSiteUrlCtx{}, val)
		}
	}
	if cluster.NodeIdFromContext(base) == 0 {
		if val, ok := metaString(dep, "node_id"); ok {
			base = context.WithValue(base, cluster.SlaveNodeIDCtx{}, val)
		}
	}

	return base
}

// metaString reads one key from the slave's cached master metadata.
func metaString(dep dependency.Dep, key string) (string, bool) {
	if dep == nil {
		return "", false
	}

	kv := dep.KV()
	if kv == nil {
		return "", false
	}

	raw, ok := kv.Get(metaCacheKey)
	if !ok {
		return "", false
	}

	meta, ok := raw.(map[string]string)
	if !ok {
		return "", false
	}

	val := strings.TrimSpace(meta[key])
	return val, val != ""
}

// extractFailureLevel maps the error to a diagnostics code and level. Client
// faults ("Object existed", "path not exist", permission denials) are recorded
// as warnings so a single broken archive cannot bury real server errors. A
// warning is still written to the table, which is what makes the entry visible.
func extractFailureLevel(err error) (int, string) {
	var appErr serializer.AppError
	if errors.As(err, &appErr) {
		code := appErr.ErrCode()
		if code > 0 && code < 50000 {
			return code, "warning"
		}
		return code, "error"
	}

	return extractUploadCode, "warning"
}

// extractFailureDetail renders the diagnostic payload as a key=value list: the
// admin page shows it in a monospace block, and the point is to be readable
// while copying it into a bug report.
func extractFailureDetail(archiveName, entryName string, entrySize int64, targetPath string, userID, taskID int, err error) string {
	var b strings.Builder

	fmt.Fprintf(&b, "archive=%s\n", archiveName)
	fmt.Fprintf(&b, "entry=%s\n", entryName)
	fmt.Fprintf(&b, "entry_size=%d\n", entrySize)
	fmt.Fprintf(&b, "target_path=%s\n", targetPath)
	fmt.Fprintf(&b, "user_id=%d\n", userID)
	fmt.Fprintf(&b, "task_id=%d\n", taskID)
	fmt.Fprintf(&b, "error=%s\n", err.Error())

	// Spell out which branch produced "Object existed". The two candidates are
	// indistinguishable from the error text alone and need different fixes: a
	// leftover non-file node on the target path versus a database unique
	// constraint raised by a concurrent writer.
	var appErr serializer.AppError
	switch {
	case errors.As(err, &appErr) && appErr.ErrCode() == serializer.CodeObjectExist:
		fmt.Fprintf(&b, "diagnosis=CodeObjectExist (%d)\n", serializer.CodeObjectExist)
		b.WriteString("diagnosis_hint=target path already occupied by a non-file node, or a unique constraint collided with a concurrent upload of the same path\n")
		if appErr.RawError != nil {
			fmt.Fprintf(&b, "raw_error=%s\n", appErr.RawError.Error())
		}
	default:
		b.WriteString("diagnosis=other\n")
	}

	return b.String()
}
