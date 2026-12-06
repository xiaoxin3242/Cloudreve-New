package manager

import (
	"testing"
	"unicode/utf8"
)

// TestNormalizeArchiveEntryName pins the encoding fix for ZIP entries packed on
// Simplified Chinese Windows. Those archives store raw GBK bytes without the
// UTF-8 flag, and writing them straight into the file table produced invalid
// UTF-8: PostgreSQL rejected the row (surfacing as an opaque "Failed to create
// file") and SQLite stored unreadable garbage.
func TestNormalizeArchiveEntryName(t *testing.T) {
	// "如无法使用，看我.txt" encoded as GBK, byte for byte as it appears inside
	// the archive and in the diagnostics payload.
	gbkName := "\xc8\xe7\xce\xde\xb7\xa8\xca\xb9\xd3\xc3\xa3\xac\xbf\xb4\xce\xd2.txt"

	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "valid utf8 is untouched",
			in:   "aegisub-portable/automation/autoload/karaoke-auto-leadin.lua",
			want: "aegisub-portable/automation/autoload/karaoke-auto-leadin.lua",
		},
		{
			name: "ascii is untouched",
			in:   "resources/app.asar",
			want: "resources/app.asar",
		},
		{
			name: "empty stays empty",
			in:   "",
			want: "",
		},
		{
			name: "already valid chinese is untouched",
			in:   "解压测试/说明.txt",
			want: "解压测试/说明.txt",
		},
		{
			name: "gbk name is decoded",
			in:   gbkName,
			want: "如无法使用，看我.txt",
		},
		{
			name: "gbk name with directory prefix is decoded",
			in:   "Clash.for.Windows-0.20.16-ikuuu/" + gbkName,
			want: "Clash.for.Windows-0.20.16-ikuuu/如无法使用，看我.txt",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NormalizeArchiveEntryName(tc.in)
			if got != tc.want {
				t.Fatalf("NormalizeArchiveEntryName(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("result %q is not valid UTF-8", got)
			}
		})
	}
}

// TestNormalizeArchiveEntryNameNeverReturnsInvalidUTF8 is the property that
// actually matters: whatever bytes come out of an archive, the value written to
// the database must be storable.
func TestNormalizeArchiveEntryNameNeverReturnsInvalidUTF8(t *testing.T) {
	inputs := []string{
		"\xff\xfe",
		"\x80\x81\x82",
		"mix\xc8\xe7tail",
		"\x00\x01\x02",
	}

	for _, in := range inputs {
		got := NormalizeArchiveEntryName(in)
		if !utf8.ValidString(got) {
			t.Fatalf("NormalizeArchiveEntryName(%q) = %q, which is not valid UTF-8", in, got)
		}
	}
}
