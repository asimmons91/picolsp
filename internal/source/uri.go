package source

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

	golspuri "go.lsp.dev/uri"
)

// FileURI returns a normalized file:// URI for a host filesystem path.
func FileURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	// Use the same vscode-uri-compatible canonical encoding as the LSP
	// transport so incoming and outgoing document URIs compare equal on every
	// platform (notably Windows drive letters and colon encoding).
	return string(golspuri.File(filepath.Clean(path)))
}

func fileURIForTest(slashPath string) string {
	// Exercise the Windows path branch deterministically on any host.
	return string(golspuri.FileFor(golspuri.PlatformWindows, filepath.FromSlash(slashPath)))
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
