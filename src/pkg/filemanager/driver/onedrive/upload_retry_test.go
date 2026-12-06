package onedrive

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/chunk/backoff"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
)

// TestRespErrorIsTransient pins down which Graph failures are worth a retry.
// Getting this wrong in either direction is costly: treating a permanent 4xx
// as transient burns the retry budget and delays a failure the user needs to
// see, while treating a 5xx as permanent aborts a whole archive extraction
// over a momentary server hiccup.
func TestRespErrorIsTransient(t *testing.T) {
	cases := []struct {
		name       string
		statusCode int
		want       bool
	}{
		{name: "429 throttled", statusCode: http.StatusTooManyRequests, want: true},
		{name: "500 internal error", statusCode: http.StatusInternalServerError, want: true},
		{name: "502 bad gateway", statusCode: http.StatusBadGateway, want: true},
		{name: "503 unavailable", statusCode: http.StatusServiceUnavailable, want: true},
		{name: "504 gateway timeout", statusCode: http.StatusGatewayTimeout, want: true},
		{name: "400 bad request", statusCode: http.StatusBadRequest, want: false},
		{name: "401 unauthorized", statusCode: http.StatusUnauthorized, want: false},
		{name: "403 forbidden", statusCode: http.StatusForbidden, want: false},
		{name: "404 not found", statusCode: http.StatusNotFound, want: false},
		{name: "409 conflict", statusCode: http.StatusConflict, want: false},
		{name: "507 insufficient storage", statusCode: http.StatusInsufficientStorage, want: false},
		{name: "unset status code", statusCode: 0, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := &RespError{StatusCode: tc.statusCode}
			if got := err.IsTransient(); got != tc.want {
				t.Fatalf("IsTransient() for status %d = %v, want %v", tc.statusCode, got, tc.want)
			}
		})
	}

	t.Run("nil receiver", func(t *testing.T) {
		var err *RespError
		if got := err.IsTransient(); got {
			t.Fatal("nil RespError must not be transient")
		}
	})
}

// TestIsTransientUploadError covers the classification used by SimpleUpload to
// decide whether a small file upload may be replayed.
func TestIsTransientUploadError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "plain error", err: errors.New("boom"), want: false},
		{
			name: "graph 500 wrapped by manager",
			err: fmt.Errorf("failed to upload new entity: %w",
				&RespError{StatusCode: http.StatusInternalServerError}),
			want: true,
		},
		{
			name: "graph 503 nested twice",
			err: fmt.Errorf("outer: %w",
				fmt.Errorf("inner: %w", &RespError{StatusCode: http.StatusServiceUnavailable})),
			want: true,
		},
		{
			name: "graph 409 conflict is permanent",
			err:  fmt.Errorf("wrapped: %w", &RespError{StatusCode: http.StatusConflict}),
			want: false,
		},
		{
			name: "graph 400 is permanent",
			err:  &RespError{StatusCode: http.StatusBadRequest},
			want: false,
		},
		{
			name: "throttling wrapped as RetryableError",
			err: fmt.Errorf("wrapped: %w",
				&backoff.RetryableError{Err: &RespError{StatusCode: http.StatusTooManyRequests}}),
			want: true,
		},
		{
			name: "RetryableError without graph cause",
			err:  &backoff.RetryableError{Err: errors.New("transport reset")},
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTransientUploadError(tc.err); got != tc.want {
				t.Fatalf("isTransientUploadError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// TestIsNilSeeker pins the check that decides whether an upload body can be
// replayed. fs.UploadRequest always implements Seek, so a bare type assertion
// to io.Seeker succeeds even when its internal Seeker is nil; without this
// extra check the extraction path (which opens a sequential stream out of the
// archive and never sets Seeker) was treated as replayable, Seek(0) returned
// "no seeker", and the retry was abandoned on the very first transient error.
func TestIsNilSeeker(t *testing.T) {
	t.Run("upload request without seeker", func(t *testing.T) {
		req := &fs.UploadRequest{File: io.NopCloser(strings.NewReader("data"))}
		if !isNilSeeker(req) {
			t.Fatal("UploadRequest without Seeker must be reported as non-replayable")
		}
	})

	t.Run("upload request with seeker", func(t *testing.T) {
		req := &fs.UploadRequest{
			File:   io.NopCloser(strings.NewReader("data")),
			Seeker: strings.NewReader("data"),
		}
		if isNilSeeker(req) {
			t.Fatal("UploadRequest with a Seeker must be reported as replayable")
		}
	})

	t.Run("plain reader", func(t *testing.T) {
		if isNilSeeker(strings.NewReader("data")) {
			t.Fatal("a plain non-UploadRequest body must not be flagged")
		}
	})
}
