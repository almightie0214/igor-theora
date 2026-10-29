package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func projectFoldersRoutes() []consoleRoute {
	return []consoleRoute{{path: "/api/project/folders", method: http.MethodGet, fetchSite: true,
		api: func(r *http.Request, _ *store.Store, _ string) (any, error, int) { return projectFoldersAPI(r) },
	}}
}

func projectFoldersWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/project/folder", true, false, consoleRouteBody{media: "application/json", limit: 64 * 1024},
		func(_ *consoleControl, _ context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
			return projectFolderCreate(data)
		})}
}

func projectFoldersAPI(r *http.Request) (any, error, int) {
	language := lang.Current()
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid("invalid project query encoding"), 400
	}
	if len(query) != 1 || len(query["path"]) != 1 {
		return nil, consoleInvalid("path query is required"), 400
	}
	path := query.Get("path")
	if path == "" {
		return consoleRow{"path": "", "parent": "", "folders": projectFolderRoots()}, nil, 200
	}
	if code, err := projectFolderCheck(path); err != nil {
		return nil, err, code
	}
	path = filepath.Clean(path)
	entries, err := os.ReadDir(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New(lang.Text(language, "폴더가 없습니다")), 404
		}
		return nil, fmt.Errorf(lang.Text(language, "폴더를 읽지 못했습니다: %w"), err), 500
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i].Name(), entries[j].Name()
		if strings.ToLower(a) == strings.ToLower(b) {
			return a < b
		}
		return strings.ToLower(a) < strings.ToLower(b)
	})
	folders := []consoleRow{}
	for _, entry := range entries {
		if entry.IsDir() {
			folders = append(folders, consoleRow{"name": entry.Name(), "path": filepath.Join(path, entry.Name())})
		}
	}
	parent := filepath.Dir(path)
	if parent == path {
		parent = ""
	}
	return consoleRow{"path": path, "parent": parent, "folders": folders}, nil, 200
}

func projectFolderRoots() []consoleRow {
	candidates := []string{"/"}
	for drive := 'A'; drive <= 'Z'; drive++ {
		candidates = append(candidates, string(drive)+":\\")
	}
	folders := []consoleRow{}
	for _, path := range candidates {
		if !filepath.IsAbs(path) {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			folders = append(folders, consoleRow{"name": path, "path": path})
		}
	}
	return folders
}

func projectFolderCheck(path string) (int, error) {
	language := lang.Current()
	if err := consoleProjectPathError(path); err != nil {
		return 400, err
	}
	info, err := os.Stat(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return 404, errors.New(lang.Text(language, "폴더가 없습니다"))
	}
	if err != nil {
		return 500, fmt.Errorf(lang.Text(language, "폴더를 읽지 못했습니다: %w"), err)
	}
	if !info.IsDir() {
		return 400, errors.New(lang.Text(language, "폴더가 아닙니다"))
	}
	return 200, nil
}

func projectFolderCreate(data []byte) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if code, err := projectFolderCheck(input.Path); err != nil {
		if code == 404 {
			code = 400
		}
		return nil, code, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, 400, errors.New(lang.Text(language, "폴더 이름을 입력하세요"))
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `\/:*?"<>|`) || strings.ContainsFunc(name, unicode.IsControl) || strings.HasSuffix(name, ".") {
		return nil, 400, errors.New(lang.Text(language, "폴더 이름에 쓸 수 없는 글자가 있습니다"))
	}
	path := filepath.Join(input.Path, name)
	if err := os.Mkdir(path, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, 400, errors.New(lang.Text(language, "이미 있는 이름입니다"))
		}
		return nil, 500, fmt.Errorf(lang.Text(language, "폴더를 만들지 못했습니다: %w"), err)
	}
	return consoleRow{"path": path}, 200, nil
}
