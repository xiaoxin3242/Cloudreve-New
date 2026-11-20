package diagnostics

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func resetHitBuffer() {
	hitMu.Lock()
	hitBuffer = make(map[string]*hitDelta)
	hitMu.Unlock()
}

func TestRecordNotFoundHitAccumulates(t *testing.T) {
	resetHitBuffer()
	defer resetHitBuffer()

	RecordNotFoundHit("/f/a/b.zip")
	RecordNotFoundHit("/f/a/b.zip")
	RecordNotFoundHit("  /f/c  ")

	batch := drainNotFoundHits(0)
	if len(batch) != 2 {
		t.Fatalf("expected 2 paths, got %d", len(batch))
	}
	if got := batch["/f/a/b.zip"]; got == nil || got.count != 2 {
		t.Fatalf("expected 2 hits for /f/a/b.zip, got %#v", got)
	}
	if got := batch["/f/c"]; got == nil || got.count != 1 {
		t.Fatalf("input must be trimmed, got %#v", batch)
	}
	if again := drainNotFoundHits(0); again != nil {
		t.Fatalf("drain must empty the buffer, got %#v", again)
	}
}

func TestRecordNotFoundHitIgnoresEmpty(t *testing.T) {
	resetHitBuffer()
	RecordNotFoundHit("   ")
	if batch := drainNotFoundHits(0); batch != nil {
		t.Fatalf("empty path must be ignored, got %#v", batch)
	}
}

// TestRecordNotFoundHitTruncatesLongPath keeps the buffered key inside the
// column width so the flush cannot fail on an over-long path.
func TestRecordNotFoundHitTruncatesLongPath(t *testing.T) {
	resetHitBuffer()
	defer resetHitBuffer()

	RecordNotFoundHit("/" + strings.Repeat("a", maxRedirectPathLen+50))
	batch := drainNotFoundHits(0)
	if len(batch) != 1 {
		t.Fatalf("expected one path, got %d", len(batch))
	}
	for path := range batch {
		if len(path) > maxRedirectPathLen {
			t.Fatalf("path length %d exceeds %d", len(path), maxRedirectPathLen)
		}
	}
}

// TestRecordNotFoundHitTruncatesMultibyte keeps the truncation on rune
// boundaries: slicing bytes would leave invalid UTF-8 that MySQL rejects.
func TestRecordNotFoundHitTruncatesMultibyte(t *testing.T) {
	resetHitBuffer()
	defer resetHitBuffer()

	long := "/" + strings.Repeat("测", maxRedirectPathLen+100)
	RecordNotFoundHit(long)
	batch := drainNotFoundHits(0)
	if len(batch) != 1 {
		t.Fatalf("expected one path, got %d", len(batch))
	}
	for path := range batch {
		if !utf8.ValidString(path) {
			t.Fatalf("truncated path is not valid UTF-8: %q", path)
		}
		if utf8.RuneCountInString(path) > maxRedirectPathLen {
			t.Fatalf("rune count %d exceeds %d", utf8.RuneCountInString(path), maxRedirectPathLen)
		}
	}
}
