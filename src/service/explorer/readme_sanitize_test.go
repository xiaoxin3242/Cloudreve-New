package explorer

import (
	"strings"
	"testing"
)

// The README announcement renders owner-provided markdown in the site origin
// for anonymous visitors: raw HTML is stripped by the renderer, and the
// sanitizer must additionally remove event handlers, dangerous URL schemes
// and script-class elements.
func TestSanitizeReadmeHTML(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		absent  []string
		present []string
	}{
		{
			name:   "plain markdown survives",
			in:     "<p>hello <strong>world</strong></p>",
			present: []string{"hello", "<strong>"},
		},
		{
			name:   "javascript link scheme removed",
			in:     `<p><a href="javascript:alert(1)">click</a></p>`,
			absent: []string{"javascript:"},
			present: []string{"<a>"},
		},
		{
			name:   "vbscript and non-image data urls removed",
			in:     `<a href="vbscript:msgbox(1)">a</a><img src="data:text/html,evil"><img src="data:image/png;base64,ok">`,
			absent: []string{"vbscript:", "data:text/html"},
			present: []string{"data:image/png"},
		},
		{
			name:   "event handlers removed",
			in:     `<p onclick="alert(1)" onMouseOver="x()">text</p>`,
			absent: []string{"onclick", "onmouseover"},
			present: []string{"<p>"},
		},
		{
			name:   "script and iframe elements dropped",
			in:     `<p>keep</p><script>alert(1)</script><iframe src="x"></iframe>`,
			absent: []string{"script", "iframe", "alert"},
			present: []string{"keep"},
		},
		{
			name:   "safe absolute and relative links kept",
			in:     `<a href="https://example.com">a</a><a href="/page">b</a><a href="#anchor">c</a>`,
			present: []string{"https://example.com", "/page", "#anchor"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := sanitizeReadmeHTML(tc.in, map[string]string{}, false)
			for _, s := range tc.absent {
				if strings.Contains(strings.ToLower(out), strings.ToLower(s)) {
					t.Errorf("output must not contain %q, got: %s", s, out)
				}
			}
			for _, s := range tc.present {
				if !strings.Contains(out, s) {
					t.Errorf("output must contain %q, got: %s", s, out)
				}
			}
		})
	}
}

// Relative image/link references in the README resolve to the direct link
// of the matching child entry; unmatched relative paths are dropped.
func TestSanitizeReadmeHTMLRelativeRefs(t *testing.T) {
	links := map[string]string{
		"shot.png": "https://www.qmpan.com/f/abc/shot.png",
		"1.bin":    "https://www.qmpan.com/f/def/1.bin",
	}

	out := sanitizeReadmeHTML(
		`<p><img src="shot.png"><a href="1.bin">download</a><a href="missing.png">dead</a></p>`,
		links,
		false,
	)
	if !strings.Contains(out, `src="https://www.qmpan.com/f/abc/shot.png"`) {
		t.Errorf("relative image must resolve to the child direct link, got: %s", out)
	}
	if !strings.Contains(out, `href="https://www.qmpan.com/f/def/1.bin"`) {
		t.Errorf("relative link must resolve to the child direct link, got: %s", out)
	}
	if strings.Contains(out, `missing.png`) {
		t.Errorf("unmatched relative references must be dropped, got: %s", out)
	}

	// Absolute URLs and in-page anchors pass through untouched.
	out = sanitizeReadmeHTML(
		`<a href="https://example.com">ext</a><a href="#top">anchor</a>`,
		links,
		false,
	)
	for _, want := range []string{"https://example.com", "#top"} {
		if !strings.Contains(out, want) {
			t.Errorf("output must contain %q, got: %s", want, out)
		}
	}
}

// While guarded (download-only scope, locked), images degrade into clickable
// links pointing at the guarded path, so the announcement never renders a
// broken image and never leaks the direct URL.
func TestSanitizeReadmeHTMLGuardedImages(t *testing.T) {
	links := map[string]string{
		"shot.png": "/f/abc/测速文件/shot.png-guarded",
	}
	out := sanitizeReadmeHTML(`<p><img src="shot.png" alt="截图"></p>`, links, true)
	if strings.Contains(out, "<img") {
		t.Errorf("guarded images must not stay img nodes, got: %s", out)
	}
	if !strings.Contains(out, `<a href="/f/abc/测速文件/shot.png-guarded">截图</a>`) {
		t.Errorf("guarded images must become alt-labelled links, got: %s", out)
	}

	// Dangerous schemes must be dropped BEFORE the img is degraded into a
	// link: the link href must never inherit them.
	out = sanitizeReadmeHTML(`<img src="javascript:alert(1)" alt="x">`, links, true)
	if strings.Contains(strings.ToLower(out), "javascript") {
		t.Errorf("guarded degradation must not carry dangerous schemes, got: %s", out)
	}

	// An img whose reference matches nothing is dropped entirely, not kept
	// with a raw src.
	out = sanitizeReadmeHTML(`<img src="missing.png" alt="y">`, links, true)
	if strings.Contains(out, "missing.png") {
		t.Errorf("unmatched relative src must be dropped, got: %s", out)
	}
}
