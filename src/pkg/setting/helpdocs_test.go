package setting

import (
	"strings"
	"testing"
)

// TestDefaultHelpDocURLIsAbsolute guards the fallback table: an entry without a
// scheme/host would silently produce an unusable "learn more" link on every
// deployment that has not overridden it — the exact failure mode this whole
// mechanism exists to avoid.
func TestDefaultHelpDocURLIsAbsolute(t *testing.T) {
	if len(DefaultHelpDocURL) != 13 {
		t.Fatalf("expected 13 topics, got %d", len(DefaultHelpDocURL))
	}
	for topic, u := range DefaultHelpDocURL {
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			t.Errorf("topic %q has a non-absolute fallback %q", topic, u)
		}
	}
}

// TestResolveHelpDocs covers the merge rule the admin UI relies on: a blank
// field must restore the upstream link (not yield href=""), a whitespace-only
// field counts as blank, and a real override wins verbatim.
func TestResolveHelpDocs(t *testing.T) {
	// No overrides at all: every topic falls back, none is empty.
	empty := resolveHelpDocs(nil)
	if len(empty) != len(DefaultHelpDocURL) {
		t.Fatalf("got %d topics, want %d", len(empty), len(DefaultHelpDocURL))
	}
	for topic, fallback := range DefaultHelpDocURL {
		if empty[topic] != fallback {
			t.Errorf("topic %q = %q, want fallback %q", topic, empty[topic], fallback)
		}
	}

	// A real override wins and leaves the other topics alone.
	withOne := resolveHelpDocs(map[HelpDocTopic]string{
		HelpDocWopi: "https://docs.example.com/wopi-guide",
	})
	if got, want := withOne[HelpDocWopi], "https://docs.example.com/wopi-guide"; got != want {
		t.Errorf("override not applied: %q, want %q", got, want)
	}
	if withOne[HelpDocOIDC] != DefaultHelpDocURL[HelpDocOIDC] {
		t.Errorf("unrelated topic changed: %q", withOne[HelpDocOIDC])
	}

	// Blank and whitespace-only overrides must fall back, never produce "".
	for _, blank := range []string{"", "   ", "\t\n"} {
		res := resolveHelpDocs(map[HelpDocTopic]string{HelpDocGateway: blank})
		if got, want := res[HelpDocGateway], DefaultHelpDocURL[HelpDocGateway]; got != want {
			t.Errorf("override %q: got %q, want fallback %q", blank, got, want)
		}
		if res[HelpDocGateway] == "" {
			t.Errorf("override %q produced an empty href", blank)
		}
	}

	// Surrounding whitespace is trimmed off a real value.
	spaced := resolveHelpDocs(map[HelpDocTopic]string{
		HelpDocThumbnails: "  https://docs.example.com/thumbs  ",
	})
	if got, want := spaced[HelpDocThumbnails], "https://docs.example.com/thumbs"; got != want {
		t.Errorf("whitespace not trimmed: %q, want %q", got, want)
	}
}
