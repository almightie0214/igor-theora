package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProjectFolders(t *testing.T) {
	testHome(t)
	t.Run("list", caseProjectFoldersList)
	t.Run("roots", caseProjectFoldersRoots)
	t.Run("query", caseProjectFoldersQuery)
	t.Run("create", caseProjectFoldersCreate)
	t.Run("site", caseProjectFoldersSite)
	t.Run("source", caseProjectFoldersSource)
}

func caseProjectFoldersList(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	for _, names := range [][]string{{"b", "A"}, {"B", "a"}} {
		dir := t.TempDir()
		for _, name := range names {
			if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		writeTestFile(t, filepath.Join(dir, "f.txt"), "file")
		projectLink(t, t.TempDir(), filepath.Join(dir, "linked"))
		out := projectRequest(h, "GET", "/api/project/folders?path="+url.QueryEscape(dir+string(filepath.Separator)+"missing"+string(filepath.Separator)+".."), "", "")
		var got struct {
			Path, Parent string
			Folders      []map[string]string
		}
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &got) != nil {
			t.Fatal(out.Code, out.Body)
		}
		want := []map[string]string{{"name": names[1], "path": filepath.Join(dir, names[1])}, {"name": names[0], "path": filepath.Join(dir, names[0])}}
		if got.Path != filepath.Clean(dir) || got.Parent != filepath.Dir(dir) || !reflect.DeepEqual(got.Folders, want) {
			t.Fatal("directory listing", got, want)
		}
	}
}

func caseProjectFoldersRoots(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	root := t.TempDir()
	for filepath.Dir(root) != root {
		root = filepath.Dir(root)
	}
	out := projectRequest(h, "GET", "/api/project/folders?path=", "", "")
	var roots struct {
		Path, Parent string
		Folders      []map[string]string
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &roots) != nil || roots.Path != "" || roots.Parent != "" {
		t.Fatal(out.Code, out.Body)
	}
	found := false
	for _, folder := range roots.Folders {
		if folder["path"] == root && folder["name"] == root {
			found = true
		}
	}
	if !found {
		t.Fatal("local root missing", root, roots)
	}
	out = projectRequest(h, "GET", "/api/project/folders?path="+url.QueryEscape(root), "", "")
	var listing map[string]json.RawMessage
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &listing) != nil || string(listing["parent"]) != `""` {
		t.Fatal("root parent", out.Code, out.Body)
	}
}

func caseProjectFoldersQuery(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "file"), "file")
	for _, tc := range []struct {
		query string
		code  int
		text  string
	}{
		{"path=relative", 400, "path must be an absolute project path"},
		{"path=" + url.QueryEscape(filepath.Join(dir, "missing")), 404, "폴더가 없습니다"},
		{"path=" + url.QueryEscape(filepath.Join(dir, "file")), 400, "폴더가 아닙니다"},
		{"", 400, "path query is required"},
		{"path=&path=", 400, "path query is required"},
		{"path=&unknown=1", 400, "path query is required"},
		{"path=%zz", 400, "invalid project query encoding"},
		{"path=" + url.QueryEscape(dir+"\x00"), 500, "폴더를 읽지 못했습니다:"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			out := projectRequest(h, "GET", "/api/project/folders?"+tc.query, "", "")
			if out.Code != tc.code || !strings.Contains(out.Body.String(), tc.text) {
				t.Fatal(out.Code, out.Body)
			}
		})
	}
}

func caseProjectFoldersCreate(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	dir := t.TempDir()
	for _, name := range []string{"new", " trimmed "} {
		body := string(mustJSON(t, consoleRow{"path": dir, "name": name}))
		out := consolePost(h, "/project/folder", body)
		var got map[string]string
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got, map[string]string{"path": filepath.Join(dir, strings.TrimSpace(name))}) {
			t.Fatal(out.Code, out.Body)
		}
		if info, err := os.Stat(got["path"]); err != nil || !info.IsDir() {
			t.Fatal("folder not created", info, err)
		}
	}
	writeTestFile(t, filepath.Join(dir, "f.txt"), "file")
	for _, tc := range []struct {
		name, path, text string
		unknown          bool
	}{
		{"new", dir, "이미 있는 이름입니다", false},
		{"", dir, "폴더 이름을 입력하세요", false},
		{"   ", dir, "폴더 이름을 입력하세요", false},
		{"..", dir, "쓸 수 없는 글자", false},
		{".", dir, "쓸 수 없는 글자", false},
		{"a/b", dir, "쓸 수 없는 글자", false},
		{`a\b`, dir, "쓸 수 없는 글자", false},
		{"a:b", dir, "쓸 수 없는 글자", false},
		{"a*b", dir, "쓸 수 없는 글자", false},
		{"a?b", dir, "쓸 수 없는 글자", false},
		{`a"b`, dir, "쓸 수 없는 글자", false},
		{"a<b", dir, "쓸 수 없는 글자", false},
		{"a>b", dir, "쓸 수 없는 글자", false},
		{"a|b", dir, "쓸 수 없는 글자", false},
		{"a\x01b", dir, "쓸 수 없는 글자", false},
		{"x.", dir, "쓸 수 없는 글자", false},
		{"child", filepath.Join(dir, "missing"), "폴더가 없습니다", false},
		{"child", "relative", "path must be an absolute project path", false},
		{"child", filepath.Join(dir, "f.txt"), "폴더가 아닙니다", false},
		{"child", dir, "unknown field", true},
	} {
		t.Run(tc.name+tc.path, func(t *testing.T) {
			before := projectFolderNames(t, dir)
			input := consoleRow{"path": tc.path, "name": tc.name}
			if tc.unknown {
				input["unknown"] = true
			}
			out := consolePost(h, "/project/folder", string(mustJSON(t, input)))
			if out.Code != 400 || !strings.Contains(out.Body.String(), tc.text) {
				t.Fatal(out.Code, out.Body)
			}
			if after := projectFolderNames(t, dir); !reflect.DeepEqual(before, after) {
				t.Fatal("refused request changed directory", before, after)
			}
		})
	}
	before := projectFolderNames(t, dir)
	out := consolePost(h, "/project/folder", string(mustJSON(t, consoleRow{"path": dir, "name": strings.Repeat("x", 1024)})))
	if out.Code != 500 || !strings.Contains(out.Body.String(), "폴더를 만들지 못했습니다:") || !reflect.DeepEqual(before, projectFolderNames(t, dir)) {
		t.Fatal("OS creation failure", out.Code, out.Body)
	}
}

func projectFolderNames(t *testing.T, path string) []string {
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func caseProjectFoldersSite(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	dir := t.TempDir()
	for _, method := range []string{"GET", "POST"} {
		path, body := "/api/project/folders?path="+url.QueryEscape(dir), ""
		if method == "POST" {
			path, body = "/project/folder", string(mustJSON(t, consoleRow{"path": dir, "name": "forbidden"}))
		}
		req := httptest.NewRequest(method, "http://localhost:1234"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != http.StatusForbidden {
			t.Fatal(method, out.Code, out.Body)
		}
		if names := projectFolderNames(t, dir); len(names) != 0 {
			t.Fatal("cross-site request wrote directory", names)
		}
	}
}

func caseProjectFoldersSource(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	cwd, _, _, h := writeConsole(t)
	dir := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "other", Path: dir}})
	sources := consoleProjectSources(cwd).Sources
	if len(sources) != 2 || sources[1].Current {
		t.Fatal("foreign source missing", sources)
	}
	out := consolePost(h, "/project/folder?project="+sources[1].ID, string(mustJSON(t, consoleRow{"path": dir, "name": "forbidden"})))
	if out.Code != 400 || len(projectFolderNames(t, dir)) != 0 {
		t.Fatal("foreign source created directory", out.Code, out.Body)
	}
}
