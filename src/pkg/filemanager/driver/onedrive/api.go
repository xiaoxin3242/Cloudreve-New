package onedrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/chunk"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/chunk/backoff"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/request"
)

const (
	// SmallFileSize 单文件上传接口最大尺寸
	SmallFileSize uint64 = 4 * 1024 * 1024
	// ChunkSize 服务端中转分片上传分片大小
	ChunkSize uint64 = 10 * 1024 * 1024
	// ListRetry 列取请求重试次数
	ListRetry       = 1
	chunkRetrySleep = time.Second * 5

	// maxSafeURLLength is the ceiling for a path-addressed request URL.
	// Microsoft rejects request URLs longer than 400 characters server-side
	// (SharePoint/ASP.NET "maxUrlLength", not adjustable by the client); a
	// percent-escaped deep path — sync-conflict folder names routinely hit
	// 300+ characters — blows past it and Graph answers with a cryptic
	// "The length of the URL for this request exceeds the configured
	// maxUrlLength value". Stay comfortably below the hard limit so the
	// expand/thumbnails query strings and similar suffixes still fit.
	maxSafeURLLength = 380

	// parentIDTTL bounds the cached parent item id lifetime. OneDrive item
	// ids survive moves and renames, but a folder can be deleted and
	// recreated (sync conflicts do this routinely); a stale cached id makes
	// Graph answer 404, which triggers a one-shot re-resolution instead.
	parentIDTTL = 15 * time.Minute
)

// parentIDEntry is one cached "folder path -> Graph item id" mapping.
type parentIDEntry struct {
	id      string
	expires time.Time
}

// parentIDCache is process-level: driver instances are rebuilt per request
// (manager.GetStorageDriver has no pooling), so a per-client cache would
// never be hit. Keyed by endpoint+drive resource so SharePoint sites and
// personal drives never share entries.
var parentIDCache sync.Map

const (
	notFoundError = "itemNotFound"
)

type RetryCtx struct{}

// GetSourcePath 获取文件的绝对路径
func (info *FileInfo) GetSourcePath() string {
	res, err := url.PathUnescape(info.ParentReference.Path)
	if err != nil {
		return ""
	}

	return strings.TrimPrefix(
		path.Join(
			strings.TrimPrefix(res, "/drive/root:"),
			info.Name,
		),
		"/",
	)
}

func (client *client) getRequestURL(api string, opts ...Option) string {
	options := newDefaultOption()
	for _, o := range opts {
		o.apply(options)
	}

	base, _ := url.Parse(client.endpoints.endpointURL)
	if base == nil {
		return ""
	}

	if options.useDriverResource {
		base.Path = path.Join(base.Path, client.endpoints.driverResource, api)
	} else {
		base.Path = path.Join(base.Path, api)
	}

	return base.String()
}

// ListChildren 根据路径列取子对象
func (client *client) ListChildren(ctx context.Context, path string) ([]FileInfo, error) {
	var requestURL string
	dst := strings.TrimPrefix(path, "/")
	if dst == "" {
		requestURL = client.getRequestURL("root/children")
	} else {
		// Item-id addressing kicks in automatically for paths whose URL
		// would exceed Microsoft's limit, so conflict-renamed folders stay
		// listable over WebDAV too.
		listURL, _, err := client.uploadRequestURL(ctx, dst, ":/children")
		if err != nil {
			return nil, err
		}
		requestURL = listURL
	}

	// Add pagination parameter
	requestURL += "?$top=5000"

	var allFiles []FileInfo

	for {
		res, err := client.requestWithStr(ctx, "GET", requestURL, "", 200)
		if err != nil {
			retried := 0
			if v, ok := ctx.Value(RetryCtx{}).(int); ok {
				retried = v
			}
			if retried < ListRetry {
				retried++
				client.l.Debug("Failed to list path %q: %s, will retry in 5 seconds.", path, err)
				time.Sleep(time.Duration(5) * time.Second)
				return client.ListChildren(context.WithValue(ctx, RetryCtx{}, retried), path)
			}
			return nil, err
		}

		var (
			decodeErr error
			fileInfo  ListResponse
		)
		decodeErr = json.Unmarshal([]byte(res), &fileInfo)
		if decodeErr != nil {
			return nil, decodeErr
		}

		// Append current page results
		allFiles = append(allFiles, fileInfo.Value...)

		// Check if there's a next page
		if fileInfo.NextLink == "" {
			break
		}

		// Use the next link for the next iteration
		client.l.Debug("Load next page, next link: %s", fileInfo.NextLink)
		requestURL = fileInfo.NextLink
	}

	return allFiles, nil
}

// Meta 根据资源ID或文件路径获取文件元信息
func (client *client) Meta(ctx context.Context, id string, path string) (*FileInfo, error) {
	var requestURL string
	if id != "" {
		requestURL = client.getRequestURL("items/" + id)
	} else {
		dst := strings.TrimPrefix(path, "/")
		// Falls back to item-id addressing ("items/{parentId}:/{name}") when
		// the path-based URL would exceed Microsoft's 400-character limit;
		// CompleteUpload's post-upload size check depends on this staying
		// reachable for deep conflict-renamed paths.
		metaURL, _, err := client.uploadRequestURL(ctx, dst, "")
		if err != nil {
			return nil, err
		}
		requestURL = metaURL
	}

	res, err := client.requestWithStr(ctx, "GET", requestURL+"?expand=thumbnails", "", 200)
	if err != nil {
		return nil, err
	}

	var (
		decodeErr error
		fileInfo  FileInfo
	)
	decodeErr = json.Unmarshal([]byte(res), &fileInfo)
	if decodeErr != nil {
		return nil, decodeErr
	}

	return &fileInfo, nil

}

// CreateUploadSession 创建分片上传会话
func (client *client) CreateUploadSession(ctx context.Context, dst string, opts ...Option) (string, error) {
	options := newDefaultOption()
	for _, o := range opts {
		o.apply(options)
	}

	dst = strings.TrimPrefix(dst, "/")
	// Large files hit the same URL-length ceiling as small ones: the session
	// creation URL carries the full destination path too.
	requestURL, _, err := client.uploadRequestURL(ctx, dst, ":/createUploadSession")
	if err != nil {
		return "", err
	}
	body := map[string]map[string]interface{}{
		"item": {
			"@microsoft.graph.conflictBehavior": options.conflictBehavior,
		},
	}
	bodyBytes, _ := json.Marshal(body)

	res, err := client.requestWithStr(ctx, "POST", requestURL, string(bodyBytes), 200)
	if err != nil {
		return "", err
	}

	var (
		decodeErr     error
		uploadSession UploadSessionResponse
	)
	decodeErr = json.Unmarshal([]byte(res), &uploadSession)
	if decodeErr != nil {
		return "", decodeErr
	}

	return uploadSession.UploadURL, nil
}

// GetSiteIDByURL 通过 SharePoint 站点 URL 获取站点ID
func (client *client) GetSiteIDByURL(ctx context.Context, siteUrl string) (string, error) {
	siteUrlParsed, err := url.Parse(siteUrl)
	if err != nil {
		return "", err
	}

	hostName := siteUrlParsed.Hostname()
	relativePath := strings.Trim(siteUrlParsed.Path, "/")
	requestURL := client.getRequestURL(fmt.Sprintf("sites/%s:/%s", hostName, relativePath), WithDriverResource(false))
	res, reqErr := client.requestWithStr(ctx, "GET", requestURL, "", 200)
	if reqErr != nil {
		return "", reqErr
	}

	var (
		decodeErr error
		siteInfo  Site
	)
	decodeErr = json.Unmarshal([]byte(res), &siteInfo)
	if decodeErr != nil {
		return "", decodeErr
	}

	return siteInfo.ID, nil
}

// GetUploadSessionStatus 查询上传会话状态
func (client *client) GetUploadSessionStatus(ctx context.Context, uploadURL string) (*UploadSessionResponse, error) {
	res, err := client.requestWithStr(ctx, "GET", uploadURL, "", 200)
	if err != nil {
		return nil, err
	}

	var (
		decodeErr     error
		uploadSession UploadSessionResponse
	)
	decodeErr = json.Unmarshal([]byte(res), &uploadSession)
	if decodeErr != nil {
		return nil, decodeErr
	}

	return &uploadSession, nil
}

// UploadChunk 上传分片
func (client *client) UploadChunk(ctx context.Context, uploadURL string, content io.Reader, current *chunk.ChunkGroup) (*UploadSessionResponse, error) {
	res, err := client.request(
		ctx, "PUT", uploadURL, content,
		request.WithContentLength(current.Length()),
		request.WithHeader(http.Header{
			"Content-Range": {current.RangeHeader()},
		}),
		request.WithoutHeader([]string{"Authorization", "Content-Type"}),
		request.WithTimeout(0),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to upload OneDrive chunk #%d: %w", current.Index(), err)
	}

	if current.IsLast() {
		return nil, nil
	}

	var (
		decodeErr error
		uploadRes UploadSessionResponse
	)
	decodeErr = json.Unmarshal([]byte(res), &uploadRes)
	if decodeErr != nil {
		return nil, decodeErr
	}

	return &uploadRes, nil
}

// Upload 上传文件
func (client *client) Upload(ctx context.Context, file *fs.UploadRequest) error {
	// 决定是否覆盖文件
	overwrite := "fail"
	if file.Mode&fs.ModeOverwrite == fs.ModeOverwrite {
		overwrite = "replace"
	}

	size := int(file.Props.Size)
	dst := file.Props.SavePath

	// 小文件，使用简单上传接口上传
	if size <= int(SmallFileSize) {
		_, err := client.SimpleUpload(ctx, dst, file, int64(size), WithConflictBehavior(overwrite))
		return err
	}

	// 大文件，进行分片
	// 创建上传会话
	uploadURL, err := client.CreateUploadSession(ctx, dst, WithConflictBehavior(overwrite))
	if err != nil {
		return err
	}

	// Initial chunk groups
	chunks := chunk.NewChunkGroup(file, client.chunkSize, &backoff.ConstantBackoff{
		Max:   client.settings.ChunkRetryLimit(ctx),
		Sleep: chunkRetrySleep,
	}, client.settings.UseChunkBuffer(ctx), client.l, client.settings.TempPath(ctx))

	uploadFunc := func(current *chunk.ChunkGroup, content io.Reader) error {
		_, err := client.UploadChunk(ctx, uploadURL, content, current)
		return err
	}

	// upload chunks
	for chunks.Next() {
		if err := chunks.Process(uploadFunc); err != nil {
			if err := client.DeleteUploadSession(ctx, uploadURL); err != nil {
				client.l.Warning("Failed to delete upload session: %s", err)
			}
			return fmt.Errorf("failed to upload chunk #%d: %w", chunks.Index(), err)
		}
	}

	return nil
}

// DeleteUploadSession 删除上传会话
func (client *client) DeleteUploadSession(ctx context.Context, uploadURL string) error {
	_, err := client.requestWithStr(ctx, "DELETE", uploadURL, "", 204)
	if err != nil {
		return err
	}

	return nil
}

// uploadRequestURL builds the request URL for a file addressed by its
// absolute destination path. Path addressing ("root:/<path><suffix>") is
// preferred because it is stateless, but Microsoft rejects URLs longer than
// 400 characters with an un-actionable "maxUrlLength" error. When the
// path-based URL would be too long, the parent folder's Graph item id is
// resolved (cached, TTL-bounded) and the upload is addressed as
// "items/<id>:/<name><suffix>" instead — the URL then only carries a short
// id plus the file name, however deep the folder tree is.
//
// suffix is the path suffix after the file name ("/content" or
// "/createUploadSession"); query strings are appended by the caller. The
// returned bool reports whether item-id addressing was used, so callers can
// react to a 404 with a one-shot re-resolution of a stale cached id.
func (client *client) uploadRequestURL(ctx context.Context, dst, suffix string) (string, bool, error) {
	dst = strings.TrimPrefix(dst, "/")
	pathURL := pathAddressedURL(client, dst, suffix)
	if len(pathURL) <= maxSafeURLLength {
		return pathURL, false, nil
	}

	parentPath, name := splitDstParent(dst)
	if parentPath == "" {
		// A file in the drive root has no folder prefix; its path URL cannot
		// realistically exceed the limit. Reachable only via a hand-crafted
		// dst like "/<380-char-name>".
		return "", false, fmt.Errorf(
			"the request URL for %q is %d characters, exceeding Microsoft's 400-character limit; shorten the file name",
			dst, len(pathURL),
		)
	}

	id, err := client.resolveParentID(ctx, parentPath)
	if err != nil {
		return "", false, fmt.Errorf(
			"the request URL for %q is %d characters, exceeding Microsoft's 400-character limit, and resolving the parent folder failed: %w — rename or shorten the folder",
			dst, len(pathURL), err,
		)
	}

	client.l.Debug("Path-addressed URL for %q exceeds %d characters (%d); falling back to item-id addressing via parent %q",
		dst, maxSafeURLLength, len(pathURL), parentPath)
	return itemAddressedURL(client, id, name, suffix), true, nil
}

// resolveParentID returns the Graph item id of the folder at parentPath,
// consulting the process-level TTL cache first.
func (client *client) resolveParentID(ctx context.Context, parentPath string) (string, error) {
	key := parentIDCacheKey(client, parentPath)
	if v, ok := parentIDCache.Load(key); ok {
		if e, ok := v.(parentIDEntry); ok && time.Now().Before(e.expires) {
			return e.id, nil
		}
		parentIDCache.Delete(key)
	}

	// The Meta call itself is path-addressed; if even the folder URL is too
	// long there is no way to resolve an id — fail with an actionable error
	// instead of letting Graph return the cryptic maxUrlLength message.
	metaURL := pathAddressedURL(client, parentPath, "")
	if len(metaURL)+len("?expand=thumbnails") > maxSafeURLLength {
		return "", fmt.Errorf(
			"the folder path itself is %d characters (request URL would be %d), too long to resolve",
			len(parentPath), len(metaURL),
		)
	}

	info, err := client.Meta(ctx, "", parentPath)
	if err != nil {
		return "", err
	}
	if info.ID == "" {
		return "", errors.New("Graph response carries no item id for the parent folder")
	}

	parentIDCache.Store(key, parentIDEntry{id: info.ID, expires: time.Now().Add(parentIDTTL)})
	return info.ID, nil
}

// invalidateParentID drops the cached item id for a folder whose id turned
// out to be stale (404 on upload), so the next resolution re-fetches it.
func (client *client) invalidateParentID(parentPath string) {
	parentIDCache.Delete(parentIDCacheKey(client, parentPath))
}

// splitDstParent splits "folder/sub/file.png" into ("folder/sub", "file.png").
// The parent has no leading or trailing slash; empty when dst is a bare file
// name (drive root).
func splitDstParent(dst string) (string, string) {
	parentPath, name := path.Split(dst)
	return strings.TrimSuffix(parentPath, "/"), name
}

// pathAddressedURL builds "root:/<path><suffix>" under the endpoint base.
func pathAddressedURL(client *client, p, suffix string) string {
	return client.getRequestURL("root:/" + p + suffix)
}

// itemAddressedURL builds "items/<id>:/<name><suffix>" under the endpoint
// base. Percent-escaping happens inside getRequestURL, so names with
// non-ASCII characters stay well under the URL limit — an emoji costs 12
// escaped characters here instead of dragging the whole folder path along.
func itemAddressedURL(client *client, id, name, suffix string) string {
	return client.getRequestURL("items/" + id + ":/" + name + suffix)
}

// parentIDCacheKey namespaces the cache entry by endpoint and drive resource:
// two policies pointing at different SharePoint sites must never share ids.
func parentIDCacheKey(client *client, parentPath string) string {
	return client.endpoints.endpointURL + "\x00" + client.endpoints.driverResource + "\x00" + parentPath
}

// isNotFoundErr reports whether err is a Graph 404, either carried directly
// or wrapped by intermediate layers.
func isNotFoundErr(err error) bool {
	var respErr *RespError
	if errors.As(err, &respErr) {
		return respErr.StatusCode == http.StatusNotFound || respErr.APIError.Code == notFoundError
	}
	return false
}

// SimpleUpload 上传小文件到dst
//
// Files under SmallFileSize bypass the chunked upload path, which means there is
// no chunk level retry to fall back on: a single transient Graph 5xx would
// otherwise fail the whole upload outright. Retry here so a momentary server
// side hiccup does not abort a larger workflow (extracting an archive uploads
// hundreds of small files one by one). Retries are only attempted when the body
// can be rewound, otherwise a second attempt would send an empty payload.
func (client *client) SimpleUpload(ctx context.Context, dst string, body io.Reader, size int64, opts ...Option) (*UploadResult, error) {
	options := newDefaultOption()
	for _, o := range opts {
		o.apply(options)
	}

	dst = strings.TrimPrefix(dst, "/")
	requestURL, usedItemID, urlErr := client.uploadRequestURL(ctx, dst, ":/content")
	if urlErr != nil {
		return nil, urlErr
	}
	requestURL += ("?@microsoft.graph.conflictBehavior=" + options.conflictBehavior)

	bo := &backoff.ConstantBackoff{
		Max:   client.settings.ChunkRetryLimit(ctx),
		Sleep: chunkRetrySleep,
	}

	// 解压任务交上来的 body 是压缩包内的顺序流（archives.FileInfo.Open 返回的
	// fileInArchive），物理上无法回退：它既不是 io.Seeker，fs.UploadRequest 的
	// Seeker 字段也没被赋值。若不做处理，下面的重试在解压路径上永远不会生效——
	// Seek(0) 会直接返回 "no seeker"，重试立刻放弃，Graph 一次瞬时 500 就足以
	// 让整个压缩包解压中断。
	//
	// 简单上传只处理 SmallFileSize（4MB）以内的文件，因此在这里把 payload 一次性
	// 缓冲到内存即可，代价可控，换来的是每一次尝试都能完整重放。
	var (
		buffered []byte
		seeker   io.Seeker
		err      error
	)
	if s, ok := body.(io.Seeker); ok && !isNilSeeker(body) {
		seeker = s
	} else {
		// 多读一个字节用于发现长度不一致。绝不能在这里静默截断：Content-Length
		// 与实际正文不符会让 Graph 存下截断的内容，而调用方以为上传成功，
		// 最终表现为"解压出来的文件不完整"这种最难排查的症状。
		buffered, err = io.ReadAll(io.LimitReader(body, size+1))
		if err != nil {
			return nil, fmt.Errorf("failed to buffer upload payload for %q: %w", dst, err)
		}
		if int64(len(buffered)) > size {
			return nil, fmt.Errorf("upload payload for %q is larger than the declared size %d", dst, size)
		}
	}

	contentLength := int64(size)
	if buffered != nil {
		// 以实际读到的长度为准：调用方给的 size 来自压缩包元数据，个别情况下
		// 与实际解出的字节数不一致，用错的值会让 Content-Length 与实际正文不符。
		contentLength = int64(len(buffered))
	}

	// The parent item id is cached; if the folder was deleted and recreated
	// (sync conflicts do this routinely) the cached id goes stale and Graph
	// answers 404. Drop the cache, re-resolve once, and retry with the fresh
	// URL without consuming the transient-retry budget.
	reResolved := false
	for {
		attemptBody := body
		if buffered != nil {
			attemptBody = bytes.NewReader(buffered)
		} else if seeker != nil {
			if _, seekErr := seeker.Seek(0, io.SeekStart); seekErr != nil {
				return nil, fmt.Errorf("failed to rewind upload payload for %q: %w", dst, seekErr)
			}
		}

		res, reqErr := client.request(ctx, "PUT", requestURL, attemptBody, request.WithContentLength(contentLength),
			request.WithTimeout(0),
		)
		if reqErr == nil {
			var (
				decodeErr error
				uploadRes UploadResult
			)
			decodeErr = json.Unmarshal([]byte(res), &uploadRes)
			if decodeErr != nil {
				return nil, decodeErr
			}

			return &uploadRes, nil
		}

		// A stale cached parent id surfaces as a 404. Re-resolve it once —
		// anything else (including a second 404) falls through to the
		// permanent-failure path below.
		if usedItemID && !reResolved && isNotFoundErr(reqErr) {
			reResolved = true
			parentPath, _ := splitDstParent(dst)
			client.invalidateParentID(parentPath)
			freshURL, freshUsedID, urlErr := client.uploadRequestURL(ctx, dst, ":/content")
			if urlErr == nil {
				requestURL = freshURL + ("?@microsoft.graph.conflictBehavior=" + options.conflictBehavior)
				usedItemID = freshUsedID
				client.l.Warning("Cached parent item id for %q was stale (404); re-resolved and retrying", dst)
				continue
			}
			// Re-resolution failed; surface the original 404.
			return nil, reqErr
		}

		// Only transient failures (throttling, 5xx) are worth another attempt. A
		// permanent rejection such as a conflict or an invalid path would fail
		// the same way every time, so surface it immediately.
		if !isTransientUploadError(reqErr) {
			return nil, reqErr
		}

		if !bo.Next(reqErr) {
			return nil, reqErr
		}

		client.l.Warning("Retrying OneDrive simple upload of %q, last error: %s", dst, reqErr)
	}
}

// isNilSeeker reports whether v holds a non-nil interface wrapping a nil
// underlying value. fs.UploadRequest always implements Seek, so a plain type
// assertion succeeds even when its internal Seeker is nil; calling Seek on such
// a value returns "no seeker" instead of rewinding anything.
func isNilSeeker(v any) bool {
	if r, ok := v.(*fs.UploadRequest); ok {
		return !r.Seekable()
	}
	return false
}

// isTransientUploadError reports whether err is a failure that may succeed on a
// fresh attempt.
func isTransientUploadError(err error) bool {
	if err == nil {
		return false
	}

	var retryable *backoff.RetryableError
	if errors.As(err, &retryable) {
		return true
	}

	var respErr *RespError
	if errors.As(err, &respErr) {
		return respErr.IsTransient()
	}

	return false
}

// BatchDelete 并行删除给出的文件，返回删除失败的文件，及第一个遇到的错误。此方法将文件分为
// 20个一组，调用Delete并行删除
func (client *client) BatchDelete(ctx context.Context, dst []string) ([]string, error) {
	groupNum := len(dst)/20 + 1
	finalRes := make([]string, 0, len(dst))
	res := make([]string, 0, 20)
	var err error

	for i := 0; i < groupNum; i++ {
		end := 20*i + 20
		if i == groupNum-1 {
			end = len(dst)
		}

		client.l.Debug("Delete file group: %v.", dst[20*i:end])
		res, err = client.Delete(ctx, dst[20*i:end])
		finalRes = append(finalRes, res...)
	}

	return finalRes, err
}

// Delete 并行删除文件，返回删除失败的文件，及第一个遇到的错误，
// 由于API限制，最多删除20个
func (client *client) Delete(ctx context.Context, dst []string) ([]string, error) {
	body := client.makeBatchDeleteRequestsBody(dst)
	res, err := client.requestWithStr(ctx, "POST", client.getRequestURL("$batch",
		WithDriverResource(false)), body, 200)
	if err != nil {
		return dst, err
	}

	var (
		decodeErr error
		deleteRes BatchResponses
	)
	decodeErr = json.Unmarshal([]byte(res), &deleteRes)
	if decodeErr != nil {
		return dst, decodeErr
	}

	// 取得删除失败的文件
	failed := getDeleteFailed(&deleteRes)
	if len(failed) != 0 {
		return failed, ErrDeleteFile
	}
	return failed, nil
}

func getDeleteFailed(res *BatchResponses) []string {
	var failed = make([]string, 0, len(res.Responses))
	for _, v := range res.Responses {
		if v.Status != 204 && v.Status != 404 {
			failed = append(failed, v.ID)
		}
	}
	return failed
}

// makeBatchDeleteRequestsBody 生成批量删除请求正文
func (client *client) makeBatchDeleteRequestsBody(files []string) string {
	req := BatchRequests{
		Requests: make([]BatchRequest, len(files)),
	}
	for i, v := range files {
		v = strings.TrimPrefix(v, "/")
		filePath, _ := url.Parse("/" + client.endpoints.driverResource + "/root:/")
		filePath.Path = path.Join(filePath.Path, v)
		req.Requests[i] = BatchRequest{
			ID:     v,
			Method: "DELETE",
			URL:    filePath.EscapedPath(),
		}
	}

	res, _ := json.Marshal(req)
	return string(res)
}

// GetThumbURL 获取给定尺寸的缩略图URL
func (client *client) GetThumbURL(ctx context.Context, dst string) (string, error) {
	dst = strings.TrimPrefix(dst, "/")
	thumbURL, _, err := client.uploadRequestURL(ctx, dst, ":/thumbnails/0")
	if err != nil {
		return "", err
	}
	requestURL := thumbURL + "/large"

	res, err := client.requestWithStr(ctx, "GET", requestURL, "", 200)
	if err != nil {
		return "", err
	}

	var (
		decodeErr error
		thumbRes  ThumbResponse
	)
	decodeErr = json.Unmarshal([]byte(res), &thumbRes)
	if decodeErr != nil {
		return "", decodeErr
	}

	if thumbRes.URL != "" {
		return thumbRes.URL, nil
	}

	if len(thumbRes.Value) == 1 {
		if res, ok := thumbRes.Value[0]["large"]; ok {
			return res.(map[string]interface{})["url"].(string), nil
		}
	}

	return "", ErrThumbSizeNotFound
}

func sysError(err error) *RespError {
	return &RespError{
		APIError: APIError{
			Code:    "system",
			Message: err.Error(),
		},
		cause: err,
	}
}

func (client *client) request(ctx context.Context, method string, url string, body io.Reader, option ...request.Option) (string, error) {
	// 获取凭证
	err := client.UpdateCredential(ctx)
	if err != nil {
		return "", sysError(err)
	}

	opts := []request.Option{
		request.WithHeader(http.Header{
			"Authorization": {"Bearer " + client.credential.String()},
			"Content-Type":  {"application/json"},
		}),
		request.WithContext(ctx),
		request.WithTPSLimit(
			fmt.Sprintf("policy_%d", client.policy.ID),
			client.policy.Settings.TPSLimit,
			client.policy.Settings.TPSLimitBurst,
		),
	}

	// 发送请求
	res := client.httpClient.Request(
		method,
		url,
		body,
		append(opts, option...)...,
	)

	if res.Err != nil {
		return "", sysError(res.Err)
	}

	respBody, err := res.GetResponse()
	if err != nil {
		return "", sysError(err)
	}

	// 解析请求响应
	var (
		errResp   RespError
		decodeErr error
	)
	// 如果有错误
	if res.Response.StatusCode < 200 || res.Response.StatusCode >= 300 {
		decodeErr = json.Unmarshal([]byte(respBody), &errResp)
		if decodeErr != nil {
			client.l.Debug("Onedrive returns unknown response: %s", respBody)
			return "", sysError(decodeErr)
		}

		errResp.StatusCode = res.Response.StatusCode

		if res.Response.StatusCode == 429 {
			client.l.Warning("OneDrive request is throttled.")
			return "", backoff.NewRetryableErrorFromHeader(&errResp, res.Response.Header)
		}

		return "", &errResp
	}

	return respBody, nil
}

func (client *client) requestWithStr(ctx context.Context, method string, url string, body string, expectedCode int) (string, error) {
	// 发送请求
	bodyReader := io.NopCloser(strings.NewReader(body))
	return client.request(ctx, method, url, bodyReader,
		request.WithContentLength(int64(len(body))),
	)
}
