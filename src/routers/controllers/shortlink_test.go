package controllers

import "testing"

func TestParseDirectLinkURL(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantHash string
		wantName string
		wantOK   bool
	}{
		{"root", "https://example.com/f/abc123/file.txt", "abc123", "file.txt", true},
		{"forced download", "https://example.com/f/d/abc123/file.txt", "abc123", "file.txt", true},
		{"sub path", "https://example.com/cloudreve/f/abc123/file.txt", "abc123", "file.txt", true},
		{"sub path forced", "https://example.com/cloudreve/f/d/abc123/file.txt", "abc123", "file.txt", true},
		{"folder in file name", "https://example.com/f/abc123/a/b.txt", "abc123", "a/b.txt", true},
		{"escaped file name", "https://example.com/f/abc123/hello%20world.txt", "abc123", "hello world.txt", true},
		{"provider url", "https://cdn.example.com/objects/abc123/file.txt", "", "", false},
		{"missing file name", "https://example.com/f/abc123", "", "", false},
		{"truncated forced url", "https://example.com/f/d/abc123", "", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hash, name, ok := parseDirectLinkURL(tc.raw)
			if ok != tc.wantOK || hash != tc.wantHash || name != tc.wantName {
				t.Fatalf("parseDirectLinkURL(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.raw, hash, name, ok, tc.wantHash, tc.wantName, tc.wantOK)
			}
		})
	}
}
