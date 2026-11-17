package realname

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const ojwyunDefaultEndpoint = "https://face.ojwyun.cn"

// OjwyunProvider implements the Ojwyun real-name verification API (V1 face /
// video / face+video, and V2 H5 authority source).
type OjwyunProvider struct {
	client *http.Client
}

// NewOjwyunProvider creates an Ojwyun provider with a sane HTTP timeout.
func NewOjwyunProvider() *OjwyunProvider {
	return &OjwyunProvider{
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

func (o *OjwyunProvider) Name() string { return "ojwyun" }

func (o *OjwyunProvider) Methods() []string {
	return []string{MethodFace, MethodVideo, MethodFaceVideo, MethodH5Authority}
}

func (o *OjwyunProvider) Submit(ctx context.Context, cfg Config, req SubmitRequest) (*SubmitResult, error) {
	endpoint := strings.TrimRight(cfg.Endpoint, "/")
	if endpoint == "" {
		endpoint = ojwyunDefaultEndpoint
	}

	form := url.Values{}
	form.Set("name", req.Name)
	form.Set("idcard", req.IDCard)

	var (
		path   string
		header = map[string]string{}
	)

	switch req.Method {
	case MethodFace:
		path = "/api/face"
		form.Set("key", cfg.Key)
	case MethodVideo:
		path = "/api/video"
		form.Set("key", cfg.Key)
	case MethodFaceVideo:
		path = "/api/face_video"
		form.Set("key", cfg.Key)
	case MethodH5Authority:
		path = "/apiV2/initialize_1000"
		header["Authorization"] = "KEYCODE " + cfg.KeyCode
		h5Type := req.H5Type
		if h5Type == "" {
			h5Type = "1"
		}
		form.Set("type", h5Type)
		if req.ReturnURL != "" {
			form.Set("returnurl", req.ReturnURL)
		}
		if req.NotifyURL != "" {
			form.Set("notifyurl", req.NotifyURL)
		}
		if req.PageTitle != "" {
			form.Set("pageTitle", req.PageTitle)
		}
		if req.LivingType != "" {
			form.Set("livingType", req.LivingType)
		}
	default:
		return nil, fmt.Errorf("ojwyun: unsupported method %q", req.Method)
	}

	body, err := o.postForm(ctx, endpoint+path, header, form)
	if err != nil {
		return nil, err
	}

	var resp struct {
		Code  json.RawMessage `json:"code"`
		Msg   string          `json:"msg"`
		Token string          `json:"token"`
		URL   string          `json:"url"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("ojwyun: invalid submit response: %w", err)
	}
	if code := rawCode(resp.Code); code != 200 {
		msg := resp.Msg
		if msg == "" {
			msg = string(body)
		}
		return nil, fmt.Errorf("ojwyun: submit failed (code %d): %s", code, msg)
	}
	if resp.Token == "" || resp.URL == "" {
		return nil, errors.New("ojwyun: submit response missing token or url")
	}

	return &SubmitResult{Token: resp.Token, URL: resp.URL, Raw: string(body)}, nil
}

func (o *OjwyunProvider) Query(ctx context.Context, cfg Config, method, token string) (*QueryResult, error) {
	endpoint := strings.TrimRight(cfg.Endpoint, "/")
	if endpoint == "" {
		endpoint = ojwyunDefaultEndpoint
	}

	var (
		path   string
		header = map[string]string{}
	)

	switch method {
	case MethodFace:
		path = "/api/face_cx"
	case MethodVideo:
		path = "/api/video_cx"
	case MethodFaceVideo:
		path = "/api/videos_cx"
	case MethodH5Authority:
		path = "/apiV2/query_1000"
		header["Authorization"] = "KEYCODE " + cfg.KeyCode
	default:
		return nil, fmt.Errorf("ojwyun: unsupported method %q", method)
	}

	form := url.Values{}
	form.Set("token", token)

	body, err := o.postForm(ctx, endpoint+path, header, form)
	if err != nil {
		return nil, err
	}

	var resp struct {
		Code    json.RawMessage `json:"code"`
		Msg     string          `json:"msg"`
		Success json.RawMessage `json:"success"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("ojwyun: invalid query response: %w", err)
	}
	if code := rawCode(resp.Code); code != 200 {
		msg := resp.Msg
		if msg == "" {
			msg = string(body)
		}
		return nil, fmt.Errorf("ojwyun: query failed (code %d): %s", code, msg)
	}

	return &QueryResult{
		Success: rawBool(resp.Success),
		Message: resp.Message,
		Raw:     string(body),
	}, nil
}

// VerifyCallback validates the notifyurl/returnurl callback signature:
// sign = base64(md5(success + token)), where md5 returns the hex digest.
func (o *OjwyunProvider) VerifyCallback(cfg Config, params map[string]string) (*CallbackResult, error) {
	success := params["success"]
	token := params["token"]
	sign := params["sign"]
	if success == "" || token == "" || sign == "" {
		return nil, errors.New("ojwyun: callback missing success/token/sign")
	}

	sum := md5.Sum([]byte(success + token))
	expected := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(sum[:])))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(sign)) != 1 {
		return nil, errors.New("ojwyun: callback signature mismatch")
	}

	return &CallbackResult{
		Success: strings.EqualFold(success, "true"),
		Token:   token,
		Message: params["msg"],
	}, nil
}

func (o *OjwyunProvider) postForm(ctx context.Context, target string, header map[string]string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("ojwyun: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range header {
		req.Header.Set(k, v)
	}

	resp, err := o.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ojwyun: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("ojwyun: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ojwyun: http %d: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

func rawCode(raw json.RawMessage) int {
	if len(raw) == 0 {
		return -1
	}
	var n int
	if err := json.Unmarshal(raw, &n); err == nil {
		return n
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		v, err := strconv.Atoi(strings.TrimSpace(s))
		if err == nil {
			return v
		}
	}
	return -1
}

func rawBool(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		return b
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.EqualFold(strings.TrimSpace(s), "true") || strings.TrimSpace(s) == "1"
	}
	return false
}
