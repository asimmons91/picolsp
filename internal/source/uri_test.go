package source

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFileURIRoundTripsSpecialPaths(t *testing.T) {
	root := t.TempDir()
	names := []string{
		"plain.p8",
		"with space.p8",
		"literal%20escape.p8",
		"literal%2Fslash.p8",
		"café.p8",
		"♥.lua",
	}
	for _, name := range names {
		path := filepath.Join(root, name)
		raw := FileURI(path)
		back, ok := URIToPath(raw)
		if !ok {
			t.Fatalf("URIToPath(%q) failed for %q", raw, path)
		}
		if back != path {
			t.Errorf("roundtrip %q -> %q -> %q, want %q", path, raw, back, path)
		}
		if raw2 := FileURI(back); raw2 != raw {
			t.Errorf("FileURI not idempotent: %q -> %q", raw, raw2)
		}
	}
}

func TestURIToPathVariantsAndRejections(t *testing.T) {
	cases := []struct {
		uri  string
		want string
		ok   bool
	}{
		{"file:///tmp/proj/game.p8", "/tmp/proj/game.p8", true},
		{"file://localhost/tmp/proj/game.p8", "/tmp/proj/game.p8", true},
		{"file:///tmp/a%2520b/game.p8", "/tmp/a%20b/game.p8", true},
		{"file:///tmp/a%20b/game.p8", "/tmp/a b/game.p8", true},
		{"file://remotehost/tmp/game.p8", "", false},
		{"untitled:Untitled-1", "", false},
		{"not a uri", "", false},
		{"http://example.com/x", "", false},
		{"file://", "", false},
		{"file:game.p8", "", false},
		{"file:foo%20bar.p8", "", false},
	}
	for _, tc := range cases {
		got, ok := URIToPath(tc.uri)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("URIToPath(%q) = %q,%v want %q,%v", tc.uri, got, ok, tc.want, tc.ok)
		}
	}
}

func TestFileURIDrivePathEncoding(t *testing.T) {
	// Exercise the Windows drive-path branch deterministically without needing
	// to run on Windows: fileURIForSlash is internal and path-independent.
	if got := fileURIForTest(`C:/proj/game.p8`); !strings.HasPrefix(got, "file:///C:/proj/game.p8") {
		t.Fatalf("windows drive URI = %q, want file:///C:/proj/game.p8", got)
	}
	if got := normalizeDrivePath(`c:/proj/game.p8`, true); got != `C:/proj/game.p8` {
		t.Fatalf("drive normalization = %q", got)
	}
	if got := normalizeDrivePath(`c:/proj/game.p8`, false); got != `c:/proj/game.p8` {
		t.Fatalf("posix drive normalization = %q", got)
	}
}
