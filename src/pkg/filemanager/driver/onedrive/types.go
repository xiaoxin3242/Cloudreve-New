package onedrive

import (
	"encoding/gob"
	"net/http"
	"net/url"
)

// RespError 接口返回错误
type RespError struct {
	APIError APIError `json:"error"`

	// StatusCode is the HTTP status code of the failed response. It is not part
	// of the Graph error body, so it is filled in by the caller after decoding
	// and never serialised. Callers use it to tell a transient server side
	// failure (5xx) apart from a permanent rejection (4xx) without having to
	// pattern match the human readable message.
	StatusCode int `json:"-"`

	// cause keeps the underlying error so callers can tell a credential
	// problem apart from a genuine API rejection with errors.Is/As. It is
	// never serialised: the error body stays exactly what the Graph API
	// returned.
	cause error
}

// Unwrap exposes the underlying error to errors.Is/errors.As.
func (e *RespError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// APIError 接口返回的错误内容
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// UploadSessionResponse 分片上传会话
type UploadSessionResponse struct {
	DataContext        string   `json:"@odata.context"`
	ExpirationDateTime string   `json:"expirationDateTime"`
	NextExpectedRanges []string `json:"nextExpectedRanges"`
	UploadURL          string   `json:"uploadUrl"`
}

// FileInfo 文件元信息
type FileInfo struct {
	// Graph DriveItem id. Populated for Meta/ListChildren responses; used to
	// address uploads via items/{id}:/<name>:/content when the path-based URL
	// would exceed Microsoft's 400-character request URL limit.
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Size            int64           `json:"size"`
	Image           imageInfo       `json:"image"`
	ParentReference parentReference `json:"parentReference"`
	DownloadURL     string          `json:"@microsoft.graph.downloadUrl"`
	File            *file           `json:"file"`
	Folder          *folder         `json:"folder"`
}

type file struct {
	MimeType string `json:"mimeType"`
}

type folder struct {
	ChildCount int `json:"childCount"`
}

type imageInfo struct {
	Height int `json:"height"`
	Width  int `json:"width"`
}

type parentReference struct {
	Path string `json:"path"`
	Name string `json:"name"`
	ID   string `json:"id"`
}

// UploadResult 上传结果
type UploadResult struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size uint64 `json:"size"`
}

// BatchRequests 批量操作请求
type BatchRequests struct {
	Requests []BatchRequest `json:"requests"`
}

// BatchRequest 批量操作单个请求
type BatchRequest struct {
	ID      string            `json:"id"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Body    interface{}       `json:"body,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// BatchResponses 批量操作响应
type BatchResponses struct {
	Responses []BatchResponse `json:"responses"`
}

// BatchResponse 批量操作单个响应
type BatchResponse struct {
	ID     string `json:"id"`
	Status int    `json:"status"`
}

// ThumbResponse 获取缩略图的响应
type ThumbResponse struct {
	Value []map[string]interface{} `json:"value"`
	URL   string                   `json:"url"`
}

// ListResponse 列取子项目响应
type ListResponse struct {
	Value    []FileInfo `json:"value"`
	Context  string     `json:"@odata.context"`
	NextLink string     `json:"@odata.nextLink,omitempty"`
}

// oauthEndpoint OAuth接口地址
type oauthEndpoint struct {
	token     url.URL
	authorize url.URL
}

// OAuthError OAuth相关接口的错误响应
type OAuthError struct {
	ErrorType        string `json:"error"`
	ErrorDescription string `json:"error_description"`
	CorrelationID    string `json:"correlation_id"`
}

// Site SharePoint 站点信息
type Site struct {
	Description string `json:"description"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	WebUrl      string `json:"webUrl"`
}

func init() {
	gob.Register(Credential{})
}

// Error 实现error接口
func (err RespError) Error() string {
	return err.APIError.Message
}

// IsTransient reports whether the failure is a server side hiccup that is worth
// retrying. Graph returns 500 InternalError / 503 ServiceUnavailable /
// 504 GatewayTimeout for problems that usually go away on their own, so
// treating them as permanent turns a single bad second into a hard failure of
// whatever workflow was in progress (a whole archive extraction, for example).
// Throttling (429) is handled separately through the Retry-After header.
func (err *RespError) IsTransient() bool {
	if err == nil {
		return false
	}

	switch err.StatusCode {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}

	return false
}
