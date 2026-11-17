// Package realname abstracts real-name verification providers so that new
// vendors can be added without touching business code: implement Provider,
// register it here, and configure it from the admin settings page.
package realname

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Verification methods supported by the abstraction.
const (
	MethodFace        = "face"         // 人脸认证
	MethodVideo       = "video"        // 视频活体检测
	MethodFaceVideo   = "face_video"   // 活体检测人脸认证
	MethodH5Authority = "h5_authority" // H5 权威源实人认证
)

// Config carries provider credentials supplied by the admin settings.
type Config struct {
	Endpoint string
	Key      string // legacy V1 key
	KeyCode  string // V2 Authorization keycode
}

// SubmitRequest is a normalized verification request.
type SubmitRequest struct {
	Method     string
	Name       string
	IDCard     string
	ReturnURL  string
	NotifyURL  string
	PageTitle  string
	LivingType string
	// H5Type is the H5 authority verification type: 1 quick, 2 OCR, 3 OCR or
	// manual entry.
	H5Type string
}

// SubmitResult carries the provider session token and the URL the user must
// open to finish verification.
type SubmitResult struct {
	Token string `json:"token"`
	URL   string `json:"url"`
	Raw   string `json:"-"`
}

// QueryResult is the normalized result of a verification session.
type QueryResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Raw     string `json:"-"`
}

// CallbackResult is a normalized provider callback.
type CallbackResult struct {
	Success bool   `json:"success"`
	Token   string `json:"token"`
	Message string `json:"message"`
}

// Provider is implemented by every real-name verification vendor.
type Provider interface {
	// Name is the stable identifier stored in templates and settings.
	Name() string
	// Methods lists supported verification methods.
	Methods() []string
	// Submit creates a verification session.
	Submit(ctx context.Context, cfg Config, req SubmitRequest) (*SubmitResult, error)
	// Query fetches the current state of a verification session.
	Query(ctx context.Context, cfg Config, method, token string) (*QueryResult, error)
	// VerifyCallback validates a provider callback and normalizes it.
	VerifyCallback(cfg Config, params map[string]string) (*CallbackResult, error)
}

var (
	registryMu sync.RWMutex
	registry   = map[string]Provider{}
)

// ErrProviderNotFound is returned when a provider name is unknown.
var ErrProviderNotFound = errors.New("realname provider not found")

// Register adds a provider to the global registry. Registering the same name
// twice replaces the previous implementation, which keeps hot-pluggable
// providers possible during tests.
func Register(p Provider) {
	if p == nil || p.Name() == "" {
		return
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[p.Name()] = p
}

// Get returns a registered provider by name.
func Get(name string) (Provider, error) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	p, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrProviderNotFound, name)
	}
	return p, nil
}

// Names returns the sorted list of registered provider names.
func Names() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()

	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// MethodInfos describes the methods exposed by every provider, used by admin
// UIs to render selectable options dynamically.
type MethodInfo struct {
	Provider string   `json:"provider"`
	Methods  []string `json:"methods"`
}

// Describe returns provider capabilities for dynamic admin rendering.
func Describe() []MethodInfo {
	registryMu.RLock()
	defer registryMu.RUnlock()

	res := make([]MethodInfo, 0, len(registry))
	for name, p := range registry {
		res = append(res, MethodInfo{Provider: name, Methods: p.Methods()})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Provider < res[j].Provider })
	return res
}

func init() {
	Register(NewOjwyunProvider())
}
