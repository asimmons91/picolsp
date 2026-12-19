package source

import (
	"net/url"
	"path/filepath"
	"strings"
)

// FileURI returns a normalized file:// URI for a host filesystem path.
func FileURI(path string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	path = filepath.ToSlash(filepath.Clean(path))
	u := url.URL{Scheme: "file", Path: path}
	return u.String()
}

// URIToPath extracts a host path from a file:// URI. Non-file URIs return
// ok=false.
func URIToPath(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	if u.Host != "" && u.Host != "localhost" {
		return "", false
	}
	p, err := url.PathUnescape(u.Path)
	if err != nil {
		p = u.Path
	}
	if p == "" && u.Opaque != "" {
		p = u.Opaque
	}
	if p == "" {
		return "", false
	}
	if filepath.Separator == '\\' && strings.HasPrefix(p, "/") && len(p) >= 3 && p[2] == ':' {
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p)), true
}
