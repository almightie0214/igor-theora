package conversation

import (
	"cmp"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type ProjectFile struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitempty"`
	rank int
	size int
}

func skipProjectDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", "node_modules", ".theora", "dist", ".vite", ".next", "vendor", "__pycache__", ".venv":
		return true
	}
	return false
}

func projectMatch(path, name, query string) (ProjectFile, bool) {
	f := ProjectFile{Path: path}
	if query == "" {
		f.rank = strings.Count(path, "/")
		return f, true
	}
	base, full := strings.ToLower(name), strings.ToLower(path)
	switch {
	case strings.HasPrefix(base, query):
		f.rank = 0
	case strings.HasPrefix(full, query):
		f.rank = 1
	case strings.Contains(base, query):
		f.rank = 2
	case strings.Contains(full, query):
		f.rank = 3
	default:
		return f, false
	}
	f.size = utf8.RuneCountInString(path)
	return f, true
}

// ProjectFiles searches breadth first so large subtrees cannot crowd out root entries.
func (e *Engine) ProjectFiles(ctx context.Context, repo, query string) ([]ProjectFile, error) {
	if !filepath.IsAbs(repo) {
		return nil, lang.Errorf("프로젝트 절대 경로가 필요함")
	}
	real, err := fileio.ResolveLinks(repo)
	if err != nil {
		return nil, err
	}
	protected, err := e.protectedPaths(real)
	if err != nil {
		return nil, err
	}
	root, err := openProjectDir(real)
	if err != nil {
		return nil, lang.Errorf("프로젝트 폴더를 열 수 없음: %s: %w", repo, err)
	}
	defer root.Close()
	search := projectSearch{remaining: 5000, files: []ProjectFile{}, blocked: make(map[string]bool)}
	for _, path := range protected {
		search.blocked[fileio.NormalizedPath(path)] = true
	}
	search.query = strings.ToLower(strings.ReplaceAll(query, `\`, "/"))
	search.dirs = []string{""}
	for len(search.dirs) > 0 && search.remaining > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir := search.dirs[0]
		search.dirs = search.dirs[1:]
		if err := search.scan(ctx, root, dir); err != nil {
			if dir == "" || ctx.Err() != nil {
				return nil, err
			}
			e.Report(lang.Textf("프로젝트 하위 폴더 검색 실패: %s", filepath.Join(repo, dir)), err)
		}
	}
	slices.SortFunc(search.files, func(a, b ProjectFile) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.size, b.size), strings.Compare(a.Path, b.Path))
	})
	return search.files[:min(50, len(search.files))], nil
}

// Open the resolved path without following a link swapped in after validation.
func openProjectDir(real string) (*os.File, error) {
	volume := filepath.VolumeName(real) + string(filepath.Separator)
	root, err := os.Open(volume)
	if err != nil || real == volume {
		return root, err
	}
	defer root.Close()
	return fileio.OpenLocal(root, real[len(volume):], true)
}

type projectSearch struct {
	query     string
	remaining int
	blocked   map[string]bool
	dirs      []string
	files     []ProjectFile
}

func (s *projectSearch) scan(ctx context.Context, root *os.File, dir string) error {
	folder := root
	if dir != "" {
		var err error
		folder, err = fileio.OpenLocal(root, dir, true)
		if err != nil {
			return err
		}
		defer folder.Close()
	}
	// Bound the directory read itself, even when a single directory exceeds the budget.
	for s.remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := folder.ReadDir(min(128, s.remaining))
		s.remaining -= len(entries)
		for _, entry := range entries {
			s.visit(dir, entry)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *projectSearch) visit(dir string, entry os.DirEntry) {
	name := entry.Name()
	if entry.IsDir() {
		if skipProjectDir(name) {
			return
		}
	} else if !entry.Type().IsRegular() {
		return
	}
	path := name
	if dir != "" {
		path = dir + "/" + name
	}
	if len(s.blocked) > 0 && s.blocked[fileio.NormalizedPath(path)] {
		return
	}
	if entry.IsDir() {
		s.dirs = append(s.dirs, path)
	}
	if match, ok := projectMatch(path, name, s.query); ok {
		match.Dir = entry.IsDir()
		s.files = append(s.files, match)
	}
}
