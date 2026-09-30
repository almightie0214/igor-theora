package bridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

type projectDirectory struct{ Name, Path string }
type projectDirectoryList struct {
	Path, Parent string
	Roots        []string
	Folders      []projectDirectory
}

// The existing local operator can navigate directory names, never file contents.
// Browsing is read-only; only /projects/open registers the final selected path.
func (p *projectConnections) directories(ctx context.Context, path string) (projectDirectoryList, error) {
	var out projectDirectoryList
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if path == "" && p.defaults.Development != nil {
		path = p.defaults.Development.GitRepository
	}
	if !filepath.IsAbs(path) || strings.ContainsRune(path, '\x00') {
		return out, errProjectFolder
	}
	path, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return out, errProjectFolder
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return out, errProjectFolder
	}
	out = projectDirectoryList{Path: path, Roots: projectFolderRoots(), Folders: []projectDirectory{}}
	if parent := filepath.Dir(path); parent != path {
		out.Parent = parent
	}
	for _, entry := range entries {
		if entry.IsDir() {
			out.Folders = append(out.Folders, projectDirectory{entry.Name(), filepath.Join(path, entry.Name())})
		}
	}
	return out, nil
}
