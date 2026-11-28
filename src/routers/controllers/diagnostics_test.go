package controllers

import "testing"

// TestValidRedirectTarget guards the admin 302 rule target: only absolute
// http(s) URLs and single-slash site paths may pass, because the value is sent
// back to browsers in a Location header.
func TestValidRedirectTarget(t *testing.T) {
	valid := []string{
		"https://example.com/new.zip",
		"http://example.com",
		"/f/abc/def.zip",
	}
	for _, target := range valid {
		if !validRedirectTarget(target) {
			t.Fatalf("%q must be accepted", target)
		}
	}

	invalid := []string{
		"",
		"javascript:alert(1)",
		"data:text/html,hello",
		"//evil.example",
		`/\evil.example`,
		"ftp://example.com/file",
		"https://example.com/a\r\nSet-Cookie: x=1",
		"relative/path",
	}
	for _, target := range invalid {
		if validRedirectTarget(target) {
			t.Fatalf("%q must be rejected", target)
		}
	}
}
