package assembly

import (
	"errors"
	"os"

	"github.com/asimmons91/picolsp/internal/source"
)

// OSResolver implements Resolver over the host filesystem.
type OSResolver struct{}

func (OSResolver) Stat(path string) (FileInfo, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return FileInfo{}, err
	}
	return FileInfo{IsDir: fi.IsDir(), IsRegular: fi.Mode().IsRegular()}, nil
}

func (OSResolver) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (OSResolver) URI(path string) string { return source.FileURI(path) }

// ErrNotFound can be wrapped by custom resolvers to signal a missing target.
var ErrNotFound = errors.New("include target not found")
