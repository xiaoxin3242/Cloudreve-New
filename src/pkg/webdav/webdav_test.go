package webdav

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/lock"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/gin-gonic/gin"
)

type copyMoveOperationsStub struct {
	calls      []string
	deleteErr  error
	moveErr    error
	renameErr  error
	moveIsCopy bool
}

func (s *copyMoveOperationsStub) Delete(context.Context, []*fs.URI, ...fs.Option) error {
	s.calls = append(s.calls, "delete")
	return s.deleteErr
}

func (s *copyMoveOperationsStub) MoveOrCopy(_ context.Context, _ []*fs.URI, _ *fs.URI, isCopy bool, _ ...fs.Option) error {
	s.calls = append(s.calls, "move")
	s.moveIsCopy = isCopy
	return s.moveErr
}

func (s *copyMoveOperationsStub) Rename(context.Context, *fs.URI, string) (fs.File, error) {
	s.calls = append(s.calls, "rename")
	return nil, s.renameErr
}

func TestParseOverwrite(t *testing.T) {
	tests := []struct {
		value string
		want  bool
		err   bool
	}{
		{value: "", want: true},
		{value: "T", want: true},
		{value: "F", want: false},
		{value: "true", err: true},
	}

	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			got, err := parseOverwrite(test.value)
			if (err != nil) != test.err {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != test.want {
				t.Fatalf("unexpected overwrite value: %v", got)
			}
		})
	}
}

func TestPerformCopyMove(t *testing.T) {
	src := mustWebDAVTestURI(t, "cloudreve://my/source.temp")
	dst := mustWebDAVTestURI(t, "cloudreve://my/source.txt")
	dstFolder := dst.DirUri()

	t.Run("overwrite disabled", func(t *testing.T) {
		operations := &copyMoveOperationsStub{}
		status, err := performCopyMove(context.Background(), operations, src, dst, dstFolder, false, false, true)
		if status != http.StatusPreconditionFailed || !errors.Is(err, errDestinationExists) {
			t.Fatalf("unexpected result: status=%d err=%v", status, err)
		}
		if len(operations.calls) != 0 {
			t.Fatalf("unexpected operations: %v", operations.calls)
		}
	})

	t.Run("overwrite existing move", func(t *testing.T) {
		operations := &copyMoveOperationsStub{}
		status, err := performCopyMove(context.Background(), operations, src, dst, dstFolder, false, true, true)
		if err != nil || status != http.StatusNoContent {
			t.Fatalf("unexpected result: status=%d err=%v", status, err)
		}
		if got := operations.calls; len(got) != 3 || got[0] != "delete" || got[1] != "move" || got[2] != "rename" {
			t.Fatalf("unexpected operation order: %v", got)
		}
		if operations.moveIsCopy {
			t.Fatal("move was executed as copy")
		}
	})

	t.Run("new copy", func(t *testing.T) {
		operations := &copyMoveOperationsStub{}
		status, err := performCopyMove(context.Background(), operations, src, dst, dstFolder, true, true, false)
		if err != nil || status != http.StatusCreated {
			t.Fatalf("unexpected result: status=%d err=%v", status, err)
		}
		// The copy must be created directly under the destination name via a
		// rename override; a copy-then-rename flow collides with the UNIQUE
		// (file_children, name) constraint for same-directory copies.
		if got := operations.calls; len(got) != 1 || got[0] != "move" {
			t.Fatalf("unexpected operation order: %v", got)
		}
		if !operations.moveIsCopy {
			t.Fatal("copy was executed as move")
		}
	})
}

// confirmLockStub isolates the two-resource confirmation path. The embedded
// interface supplies the rest of FileManager; only ConfirmLock is exercised.
type confirmLockStub struct {
	manager.FileManager
	srcReleases   int
	dstReleases   int
	srcErr        error
	dstErr        error
	dstSawSession bool
	lockCalls     int
	unlockCalls   int
	lockErr       error
}

type stubLockSession struct{}

func (stubLockSession) LastToken() string { return "stub-token" }

func (s *confirmLockStub) ConfirmLock(ctx context.Context, _ fs.File, uri *fs.URI, tokens ...string) (func(), fs.LockSession, error) {
	if _, probe := ctx.Value(ifProbeCtxKey{}).(bool); probe {
		for _, token := range tokens {
			if (token == "src-token" && uri.Name() == "src.txt") ||
				(token == "dst-token" && uri.Name() == "dst.txt") {
				return func() {}, nil, nil
			}
		}
		return nil, nil, lock.ErrConfirmationFailed
	}
	expected := "src-token"
	if uri.Name() != "src.txt" {
		expected = "dst-token"
		if _, ok := ctx.Value(fs.LockSessionCtxKey{}).(fs.LockSession); ok {
			s.dstSawSession = true
		}
	}
	matched := false
	for _, token := range tokens {
		if token == expected {
			matched = true
			break
		}
	}
	if !matched {
		return nil, nil, lock.ErrConfirmationFailed
	}
	if uri.Name() == "src.txt" {
		if s.srcErr != nil {
			return nil, nil, s.srcErr
		}
		return func() { s.srcReleases++ }, stubLockSession{}, nil
	}
	if _, ok := ctx.Value(fs.LockSessionCtxKey{}).(fs.LockSession); ok {
		s.dstSawSession = true
	}
	if s.dstErr != nil {
		return nil, nil, s.dstErr
	}
	return func() { s.dstReleases++ }, stubLockSession{}, nil
}

func (s *confirmLockStub) Lock(context.Context, time.Duration, *ent.User, bool, lock.Application, *fs.URI, string) (fs.LockSession, error) {
	s.lockCalls++
	if s.lockErr != nil {
		return nil, s.lockErr
	}
	return stubLockSession{}, nil
}

func (s *confirmLockStub) Unlock(_ context.Context, tokens ...string) error {
	s.unlockCalls += len(tokens)
	return nil
}

func confirmLockTestContext(t *testing.T, ifHeader string) *gin.Context {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("MOVE", "/dav/src.txt", nil)
	c.Request.Header.Set("If", ifHeader)
	return c
}

func TestConfirmLockReleasesSourceOnDestinationFailure(t *testing.T) {
	src := mustWebDAVTestURI(t, "cloudreve://my/src.txt")
	dst := mustWebDAVTestURI(t, "cloudreve://my/dst.txt")

	tests := []struct {
		name       string
		dstErr     error
		wantStatus int
	}{
		{
			name:       "destination token mismatch",
			dstErr:     lock.ErrConfirmationFailed,
			wantStatus: http.StatusPreconditionFailed,
		},
		{
			name:       "destination confirmation error",
			dstErr:     errors.New("backend failure"),
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stub := &confirmLockStub{dstErr: test.dstErr}
			release, _, status, err := confirmLock(
				confirmLockTestContext(t, "(<src-token><dst-token>)"), stub, nil, nil, nil, src, dst,
			)
			if err == nil || status != test.wantStatus {
				t.Fatalf("unexpected failure: status=%d err=%v", status, err)
			}
			if release != nil {
				t.Fatal("a failed confirmation must not return a release function")
			}
			if stub.srcReleases != 1 {
				t.Fatalf("source lock was not released: count=%d", stub.srcReleases)
			}
			if stub.dstReleases != 0 {
				t.Fatalf("destination lock was released on failure: count=%d", stub.dstReleases)
			}
			if !stub.dstSawSession {
				t.Fatal("destination confirmation did not receive the source lock session")
			}
		})
	}
}

func TestConfirmLockReleasesBothOnSuccess(t *testing.T) {
	src := mustWebDAVTestURI(t, "cloudreve://my/src.txt")
	dst := mustWebDAVTestURI(t, "cloudreve://my/dst.txt")
	stub := &confirmLockStub{}

	release, _, status, err := confirmLock(
		confirmLockTestContext(t, "(<src-token><dst-token>)"), stub, nil, nil, nil, src, dst,
	)
	if err != nil || status != 0 || release == nil {
		t.Fatalf("unexpected result: status=%d err=%v releaseNil=%t", status, err, release == nil)
	}
	release()
	if stub.srcReleases != 1 || stub.dstReleases != 1 {
		t.Fatalf("unexpected release counts: src=%d dst=%d", stub.srcReleases, stub.dstReleases)
	}
	if !stub.dstSawSession {
		t.Fatal("destination confirmation did not receive the source lock session")
	}
}

type copyCollectionDepthZeroStub struct {
	calls     []string
	deleteErr error
	createErr error
}

func (s *copyCollectionDepthZeroStub) Delete(context.Context, []*fs.URI, ...fs.Option) error {
	s.calls = append(s.calls, "delete")
	return s.deleteErr
}

func (s *copyCollectionDepthZeroStub) Create(_ context.Context, _ *fs.URI, fileType types.FileType, _ ...fs.Option) (fs.File, error) {
	s.calls = append(s.calls, "create")
	if fileType != types.FileTypeFolder {
		return nil, errors.New("not a folder")
	}
	return nil, s.createErr
}

func confirmLockTaggedTestContext(t *testing.T, ifHeader, destination string) *gin.Context {
	t.Helper()
	c := confirmLockTestContext(t, ifHeader)
	c.Request.Host = "example.com"
	if destination != "" {
		c.Request.Header.Set("Destination", destination)
	}
	return c
}

func TestConfirmLockTaggedIfList(t *testing.T) {
	src := mustWebDAVTestURI(t, "cloudreve://my/src.txt")
	dst := mustWebDAVTestURI(t, "cloudreve://my/dst.txt")

	tests := []struct {
		name        string
		ifHeader    string
		destination string
		wantStatus  int
	}{
		{
			name:       "source tag accepts source token",
			ifHeader:   "</dav/src.txt> (<src-token>)",
			wantStatus: 0,
		},
		{
			name:        "destination tag accepts destination token",
			ifHeader:    "</dav/dst.txt> (<dst-token>)",
			destination: "http://example.com/dav/dst.txt",
			wantStatus:  0,
		},
		{
			name:        "destination tag rejects source token",
			ifHeader:    "</dav/dst.txt> (<src-token>)",
			destination: "http://example.com/dav/dst.txt",
			wantStatus:  http.StatusPreconditionFailed,
		},
		{
			name:       "unrelated tag is ignored",
			ifHeader:   "</dav/other.txt> (<src-token>)",
			wantStatus: http.StatusPreconditionFailed,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stub := &confirmLockStub{}
			release, _, status, err := confirmLock(
				confirmLockTaggedTestContext(t, test.ifHeader, test.destination), stub, nil, nil, nil, src, dst,
			)
			if test.wantStatus == 0 {
				if err != nil || status != 0 || release == nil {
					t.Fatalf("unexpected result: status=%d err=%v releaseNil=%t", status, err, release == nil)
				}
				release()
				return
			}
			if err == nil || status != test.wantStatus || release != nil {
				t.Fatalf("unexpected result: status=%d err=%v releaseNil=%t", status, err, release == nil)
			}
		})
	}
}

func TestConfirmLockNotCondition(t *testing.T) {
	src := mustWebDAVTestURI(t, "cloudreve://my/src.txt")
	dst := mustWebDAVTestURI(t, "cloudreve://my/dst.txt")

	t.Run("absent token allows the request", func(t *testing.T) {
		stub := &confirmLockStub{}
		release, _, status, err := confirmLock(
			confirmLockTestContext(t, "(Not <unrelated-token>)"), stub, nil, nil, nil, src, dst,
		)
		if err != nil || status != 0 || release == nil {
			t.Fatalf("unexpected result: status=%d err=%v releaseNil=%t", status, err, release == nil)
		}
		if stub.lockCalls != 2 {
			t.Fatalf("expected temporary locks for both targets, got %d", stub.lockCalls)
		}
		release()
		if stub.unlockCalls != 2 {
			t.Fatalf("expected temporary locks to be released, got %d", stub.unlockCalls)
		}
	})

	t.Run("present token rejects the request", func(t *testing.T) {
		for _, token := range []string{"src-token", "dst-token"} {
			t.Run(token, func(t *testing.T) {
				stub := &confirmLockStub{}
				release, _, status, err := confirmLock(
					confirmLockTestContext(t, "(Not <"+token+">)"), stub, nil, nil, nil, src, dst,
				)
				if err == nil || status != http.StatusPreconditionFailed || release != nil {
					t.Fatalf("unexpected result: status=%d err=%v releaseNil=%t", status, err, release == nil)
				}
				if stub.lockCalls != 0 || stub.unlockCalls != 0 {
					t.Fatalf("unexpected temporary lock calls: lock=%d unlock=%d", stub.lockCalls, stub.unlockCalls)
				}
			})
		}
	})
}

func TestPerformCopyCollectionDepthZero(t *testing.T) {
	dst := mustWebDAVTestURI(t, "cloudreve://my/copy")

	t.Run("new destination", func(t *testing.T) {
		stub := &copyCollectionDepthZeroStub{}
		status, err := performCopyCollectionDepthZero(context.Background(), stub, dst, true, false)
		if err != nil || status != http.StatusCreated {
			t.Fatalf("unexpected result: status=%d err=%v", status, err)
		}
		if got := stub.calls; len(got) != 1 || got[0] != "create" {
			t.Fatalf("unexpected operations: %v", got)
		}
	})

	t.Run("overwrite existing", func(t *testing.T) {
		stub := &copyCollectionDepthZeroStub{}
		status, err := performCopyCollectionDepthZero(context.Background(), stub, dst, true, true)
		if err != nil || status != http.StatusNoContent {
			t.Fatalf("unexpected result: status=%d err=%v", status, err)
		}
		if got := stub.calls; len(got) != 2 || got[0] != "delete" || got[1] != "create" {
			t.Fatalf("unexpected operations: %v", got)
		}
	})

	t.Run("overwrite disabled", func(t *testing.T) {
		stub := &copyCollectionDepthZeroStub{}
		status, err := performCopyCollectionDepthZero(context.Background(), stub, dst, false, true)
		if status != http.StatusPreconditionFailed || !errors.Is(err, errDestinationExists) {
			t.Fatalf("unexpected result: status=%d err=%v", status, err)
		}
		if len(stub.calls) != 0 {
			t.Fatalf("unexpected operations: %v", stub.calls)
		}
	})
}

func mustWebDAVTestURI(t *testing.T, raw string) *fs.URI {
	t.Helper()
	uri, err := fs.NewUriFromString(raw)
	if err != nil {
		t.Fatal(err)
	}
	return uri
}

// TestDavPrepareMustFallback locks down which storage policies a slave gateway
// must relay to master instead of writing locally. Missing a case here means
// every gateway PUT to that policy returns 500 (the client then sees a hang
// while it retries).
func TestDavPrepareMustFallback(t *testing.T) {
	const selfNode = 5

	cases := []struct {
		name   string
		policy *ent.StoragePolicy
		node   int
		want   bool
	}{
		{
			name:   "nil policy never falls back",
			policy: nil,
			node:   selfNode,
			want:   false,
		},
		{
			name:   "onedrive writes locally (slave fetches its own token)",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeOd, NodeID: 3, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   false,
		},
		{
			name: "onedrive with relay enabled falls back",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeOd,
				Settings: &types.PolicySetting{Relay: true}},
			node: selfNode,
			want: true,
		},
		{
			name:   "master local disk falls back",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeLocal, NodeID: 0},
			node:   selfNode,
			want:   true,
		},
		{
			name:   "slave local disk writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeLocal, NodeID: selfNode},
			node:   selfNode,
			want:   false,
		},
		{
			name: "relay setting forces fallback for oss",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeOss,
				Settings: &types.PolicySetting{Relay: true}},
			node: selfNode,
			want: true,
		},
		{
			name: "oss without relay writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeOss,
				Settings: &types.PolicySetting{}},
			node: selfNode,
			want: false,
		},
		{
			name:   "s3 without settings writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeS3},
			node:   selfNode,
			want:   false,
		},
		{
			name:   "cos writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeCos, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   false,
		},
		{
			name:   "ks3 writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeKs3, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   false,
		},
		{
			name:   "obs writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeObs, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   false,
		},
		{
			name:   "qiniu writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeQiniu, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   false,
		},
		{
			name:   "upyun writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeUpyun, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   false,
		},
		{
			name:   "node storage owned by this node writes locally",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeRemote, NodeID: selfNode, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   false,
		},
		{
			name:   "node storage owned by another node falls back",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeRemote, NodeID: 9, Settings: &types.PolicySetting{}},
			node:   selfNode,
			want:   true,
		},
		{
			name:   "unknown self node id falls back for node storage",
			policy: &ent.StoragePolicy{Type: types.PolicyTypeRemote, NodeID: 9, Settings: &types.PolicySetting{}},
			node:   0,
			want:   true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := davPrepareMustFallback(c.policy, c.node); got != c.want {
				t.Fatalf("davPrepareMustFallback = %v, want %v", got, c.want)
			}
		})
	}
}

// TestShouldRecordWebDAVFailure pins down which responses reach the admin
// diagnostics page. Recording normal protocol outcomes (304, 412 on a stale If
// token) or successes would bury real failures; missing a failure code means an
// administrator cannot see that a mount is broken.
func TestShouldRecordWebDAVFailure(t *testing.T) {
	cases := []struct {
		name   string
		method string
		status int
		err    error
		want   bool
	}{
		{name: "success is not recorded", method: "GET", status: http.StatusOK},
		{name: "created is not recorded", method: "PUT", status: http.StatusCreated},
		{name: "no content is not recorded", method: "DELETE", status: http.StatusNoContent},
		{name: "multistatus is not recorded", method: "PROPFIND", status: 207},
		{name: "redirect is not recorded", method: "GET", status: http.StatusFound},
		{name: "not modified is not recorded", method: "GET", status: http.StatusNotModified},
		{name: "zero status (unhandled) is not recorded", method: "GET", status: 0},

		{name: "unauthorized is recorded", method: "PROPFIND", status: http.StatusUnauthorized, want: true},
		{name: "forbidden is recorded", method: "PUT", status: http.StatusForbidden, want: true},
		{name: "not found is recorded", method: "GET", status: http.StatusNotFound, want: true},
		{name: "conflict is recorded", method: "MKCOL", status: http.StatusConflict, want: true},
		{name: "locked is recorded", method: "PUT", status: http.StatusLocked, want: true},
		{name: "precondition failed is recorded", method: "PUT", status: http.StatusPreconditionFailed, want: true},
		{name: "payload too large is recorded", method: "PUT", status: http.StatusRequestEntityTooLarge, want: true},
		{name: "too many requests is recorded", method: "GET", status: http.StatusTooManyRequests, want: true},
		{name: "server error is recorded", method: "PUT", status: http.StatusInternalServerError, want: true},
		{name: "service unavailable is recorded", method: "GET", status: http.StatusServiceUnavailable, want: true},
		{name: "insufficient storage is recorded", method: "PUT", status: http.StatusInsufficientStorage, want: true},

		// OPTIONS is the client probing capabilities; a failed probe is noise.
		{name: "options is never recorded", method: "OPTIONS", status: http.StatusUnauthorized},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := shouldRecordWebDAVFailure(c.method, c.status, c.err); got != c.want {
				t.Fatalf("shouldRecordWebDAVFailure(%s, %d) = %v, want %v",
					c.method, c.status, got, c.want)
			}
		})
	}
}

// TestWebDAVFailureLevel checks severity mapping: client mistakes are warnings,
// server-side breakage is an error.
func TestWebDAVFailureLevel(t *testing.T) {
	cases := map[int]string{
		http.StatusUnauthorized:        "warning",
		http.StatusForbidden:           "warning",
		http.StatusNotFound:            "warning",
		http.StatusConflict:            "warning",
		http.StatusPreconditionFailed:  "warning",
		http.StatusLocked:              "warning",
		http.StatusInternalServerError: "error",
		http.StatusServiceUnavailable:  "error",
		http.StatusInsufficientStorage: "error",
	}

	for status, want := range cases {
		if got := webDAVFailureLevel(status); got != want {
			t.Fatalf("webDAVFailureLevel(%d) = %q, want %q", status, got, want)
		}
	}
}

// TestWebDAVErrorText verifies the log detail prefers the real error and falls
// back to the status text when the handler only produced a code.
func TestWebDAVErrorText(t *testing.T) {
	if got := webDAVErrorText(errors.New("boom"), http.StatusInternalServerError); got != "boom" {
		t.Fatalf("expected the error text, got %q", got)
	}
	if got := webDAVErrorText(nil, http.StatusNotFound); got == "" {
		t.Fatal("expected status text fallback, got empty")
	}
}
