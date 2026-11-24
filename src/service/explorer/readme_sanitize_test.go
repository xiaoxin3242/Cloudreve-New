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
			out := sanitizeReadmeHTML(tc.in)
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
