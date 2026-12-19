package source

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// FileURI returns a normalized file:// URI for a host filesystem path.
func FileURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	slash := normalizeDrivePath(filepath.ToSlash(filepath.Clean(path)), runtime.GOOS == "windows")
	return fileURIForTest(slash)
}

func fileURIForTest(slashPath string) string {
	// Windows drive paths (C:/...) need a leading slash in the URL path so the
	// drive letter is not emitted as the URI host.
	if len(slashPath) >= 2 && slashPath[1] == ':' && slashPath[0] != '/' {
		slashPath = "/" + slashPath
	}
	u := url.URL{Scheme: "file", Path: slashPath}
	return u.String()
}

func normalizeDrivePath(path string, windows bool) string {
	if !windows || len(path) < 2 || path[1] != ':' {
		return path
	}
	if path[0] >= 'a' && path[0] <= 'z' {
		return string(path[0]-('a'-'A')) + path[1:]
	}
	return path
}

// URIToPath extracts a host path from a file:// URI. Non-file URIs return
// ok=false. url.Parse already percent-decodes URL.Path, so no second unescape
// is applied (literal percent sequences in filenames round-trip).
func URIToPath(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", false
	}
	p := u.Path
	if p == "" || !strings.HasPrefix(p, "/") {
		// Reject relative/opaque file URIs (e.g. "file:game.p8") so malformed
		// client URIs remain inert instead of resolving against process cwd.
		return "", false
	}
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return normalizeDrivePath(filepath.Clean(filepath.FromSlash(p)), runtime.GOOS == "windows"), true
}
