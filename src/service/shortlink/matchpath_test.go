package shortlink

import "testing"

func TestMatchPathWithSub(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		prefix string
		slug   string
		sub    string
		ok     bool
	}{
		{"plain two segments", "/v/abc", "v", "abc", "", true},
		{"default prefix when empty", "/l/abc", "", "abc", "", true},
		{"one trailing segment", "/v/abc/file.bin", "v", "abc", "file.bin", true},
		{"nested sub path", "/v/abc/folder/file.bin", "v", "abc", "folder/file.bin", true},
		{"escaped sub path kept intact", "/v/abc/%E6%B5%8B%E9%80%9F%E6%96%87%E4%BB%B6/1.bin", "v", "abc", "%E6%B5%8B%E9%80%9F%E6%96%87%E4%BB%B6/1.bin", true},
		{"trailing slash only", "/v/abc/", "v", "abc", "", true},
		{"wrong prefix", "/other/abc", "v", "", "", false},
		{"slug missing", "/v/", "v", "", "", false},
		{"prefix only", "/v", "v", "", "", false},
		{"no leading slash", "v/abc", "v", "", "", false},
		{"empty slug segment", "/v//sub", "v", "", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slug, sub, ok := MatchPathWithSub(tc.path, tc.prefix)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if slug != tc.slug {
				t.Errorf("slug = %q, want %q", slug, tc.slug)
			}
			if sub != tc.sub {
				t.Errorf("sub = %q, want %q", sub, tc.sub)
			}
			// The legacy two-segment helper must stay in sync: any path it
			// accepted must still be accepted with an empty sub path, and
			// vice versa.
			legacySlug, legacyOK := MatchPath(tc.path, tc.prefix)
			if legacyOK != (ok && sub == "") {
				t.Errorf("MatchPath ok = %v, want %v", legacyOK, ok && sub == "")
			}
			if legacyOK && legacySlug != slug {
				t.Errorf("MatchPath slug = %q, want %q", legacySlug, slug)
			}
		})
	}
}
