package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

//go:embed console
var consoleFiles embed.FS

func taskAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 3 || parts[0] != "task" {
		return false
	}
	_, err := taskReference(parts[1] + "/" + parts[2])
	return err == nil
}

func consoleAcceptsHTML(header string) bool {
	for _, part := range strings.Split(header, ",") {
		media := strings.TrimSpace(part)
		if cut := strings.IndexByte(media, ';'); cut >= 0 {
			media = strings.TrimSpace(media[:cut])
		}
		if strings.EqualFold(media, "text/html") {
			return true
		}
	}
	return false
}

func consoleUsagePage(r *http.Request) bool {
	return r.URL.Path == "/usage" && consoleAcceptsHTML(r.Header.Get("Accept"))
}

func uiKnownPath(path string) bool {
	if _, ok := designAddress(path, "/api/design/stream/"); ok {
		return true
	}
	if consolePage(path) || consoleWritePath(path) || path == "/manifest.webmanifest" || path == "/push-worker.js" || consoleAppIconSize(path) != 0 {
		return true
	}
	if strings.HasPrefix(path, "/static/") {
		return consoleStaticKnown(consoleFiles, path)
	}
	switch path {
	case "/api/push", "/api/notices", "/api/assistant/avatar", "/api/mcp", "/visual", "/api/projects", "/api/project-board", "/api/project-done", "/api/project/inspect", "/api/project/folders", "/api/compare", "/api/compare/candidates", "/api/design", "/events", "/run", "/api/snapshot", "/api/done", "/api/usage", "/api/quotas", "/api/settings", "/api/settings/models", "/api/settings/cache", "/task/answer", "/task/grant", "/task/retry", "/task/tell", "/goal/close", "/goal/revert":
		return true
	}
	return consoleResourcePath(path)
}

func consoleResourcePath(path string) bool {
	if compareReportPath(path, "/api/compare/report/") {
		return true
	}
	if _, ok := designAddress(path, "/api/design/"); ok {
		return true
	}
	if _, ok := designAddress(path, "/api/design/attachment/"); ok {
		return true
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if parts[0] == "api" {
		return len(parts) == 3 && parts[1] == "goal" && parts[2] != "" || len(parts) == 4 && (parts[1] == "task" || parts[1] == "log")
	}
	if parts[0] == "log" {
		return len(parts) == 3
	}
	if parts[0] == "status" || parts[0] == "usage" {
		return len(parts) == 1 || len(parts) == 2 && parts[1] != ""
	}
	return false
}

func consolePage(path string) bool {
	switch path {
	case "/compare", "/design", "/", "/tasks", "/done", "/projects", "/usage-view", "/settings", "/settings/accounts", "/settings/mcp", "/settings/chat", "/settings/roles", "/settings/notify", "/settings/execution", "/settings/theme":
		return true
	}
	_, design := designAddress(path, "/design/")
	return design || taskAddress(path) || compareReportPath(path, "/compare/report/")
}

func consoleShellPath(path string) bool {
	return consolePage(path) || path == "/usage"
}

func consoleRead(w http.ResponseWriter, r *http.Request, s *store.Store, project string) bool {
	if consoleAppAsset(w, r) {
		return true
	}
	path := r.URL.Path
	if path == "/static/lang.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(consoleLanguageModule(lang.Current()))
		return true
	}
	if strings.HasPrefix(path, "/static/") {
		consoleServeStatic(w, r, consoleFiles)
		return true
	}
	if path == "/visual" || consoleShellPath(path) && (path != "/usage" || consoleUsagePage(r)) {
		name, media := "index.html", "text/html; charset=utf-8"
		if path == "/visual" {
			name = "visual.html"
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:")
		}
		consoleAsset(w, r, project, name, media)
		return true
	}
	if !strings.HasPrefix(path, "/api/") {
		return false
	}
	if !consoleReadSite(r) {
		consoleJSON(w, nil, errors.New("forbidden fetch site"), http.StatusForbidden)
		return true
	}
	if path == "/api/assistant/avatar" {
		consoleAssistantAvatar(w, r, project)
		return true
	}
	if path == "/api/design" || strings.HasPrefix(path, "/api/design/") {
		consoleDesignRead(w, r, s, project)
		return true
	}
	value, err, code := consoleAPI(r, s, project)
	consoleJSON(w, value, err, code)
	return true
}

func consoleAsset(w http.ResponseWriter, r *http.Request, project, name, media string) {
	data, err := consoleAssetBytes(consoleFiles, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if name == "index.html" {
		data, err = consoleLanguagePage(data, lang.Current())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", media)
	_, _ = w.Write(data)
}

func consoleLanguagePage(data []byte, code string) ([]byte, error) {
	page, err := template.New("index").Funcs(template.FuncMap{"t": func(id string) string { return lang.Text(code, id) }}).Parse(string(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = page.Execute(&out, struct{ Language string }{code})
	return out.Bytes(), err
}

func consoleLanguageModule(code string) []byte {
	table, _ := json.Marshal(lang.Table(code))
	value, _ := json.Marshal(code)
	languages, _ := json.Marshal(lang.Languages())
	return []byte("export const dictionary=" + string(table) + ";\nexport const langCode=" + string(value) + ";\nexport const languages=" + string(languages) + ";\nexport function t(id,...args){return (Object.hasOwn(dictionary,id)?dictionary[id]:id).replace(/\\{(\\d+)\\}/g,(match,n)=>args[n]===undefined?match:String(args[n]));}\n")
}

func consoleAssetBytes(fsys fs.FS, name string) ([]byte, error) {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return nil, fs.ErrNotExist
	}
	dir := "console/" + name + ".d"
	entries, err := fs.ReadDir(fsys, dir)
	if err == nil {
		return consoleJoinFiles(fsys, dir, entries)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return fs.ReadFile(fsys, "console/"+name)
}

func consoleJoinFiles(fsys fs.FS, dir string, entries []fs.DirEntry) ([]byte, error) {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	var out []byte
	for _, name := range names {
		data, err := fs.ReadFile(fsys, dir+"/"+name)
		if err != nil {
			return nil, err
		}
		out = append(out, data...)
	}
	return out, nil
}

func consoleAssetType(name string) string {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return ""
	}
	switch path.Ext(name) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	default:
		return ""
	}
}

func consoleStaticKnown(fsys fs.FS, requestPath string) bool {
	if requestPath == "/static/lang.js" {
		return true
	}
	name, ok := strings.CutPrefix(requestPath, "/static/")
	if !ok || consoleAssetType(name) == "" {
		return false
	}
	return consoleAssetPresent(fsys, name)
}

func consoleAssetPresent(fsys fs.FS, name string) bool {
	if _, err := fs.Stat(fsys, "console/"+name+".d"); err == nil {
		return true
	}
	_, err := fs.Stat(fsys, "console/"+name)
	return err == nil
}

func consoleServeStatic(w http.ResponseWriter, r *http.Request, fsys fs.FS) bool {
	name, ok := strings.CutPrefix(r.URL.Path, "/static/")
	if !ok {
		return false
	}
	data, err := consoleAssetBytes(fsys, name)
	media := consoleAssetType(name)
	if media == "" || err != nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", media)
	_, _ = w.Write(data)
	return true
}

func consoleReadSite(r *http.Request) bool {
	path, site := r.URL.Path, r.Header.Get("Sec-Fetch-Site")
	protected := path == "/api/push" || path == "/api/notices" || path == "/api/design" || strings.HasPrefix(path, "/api/design/") || path == "/api/assistant/avatar" || path == "/api/mcp" || path == "/api/settings" || path == "/api/settings/models" || path == "/api/settings/cache" || path == "/api/project/inspect" || path == "/api/project/folders"
	return !protected || site == "" || site == "same-origin" || site == "none"
}

func consoleJSON(w http.ResponseWriter, value any, err error, code int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		value = consoleRow{"error": strings.NewReplacer("\n", " ", "\r", " ").Replace(err.Error())}
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func consoleAPI(r *http.Request, s *store.Store, project string) (value any, err error, code int) {
	for attempt := 0; attempt < 3; attempt++ {
		if consoleDetailPath(r.URL.Path) {
			value, err, code = consoleProjectDetailAPI(r, s, project)
		} else {
			value, err, code = consoleCurrentAPI(r, s, project)
		}
		if !errors.Is(err, store.ErrExecutionGeneration) {
			break
		}
	}
	return value, err, code
}

func consoleCurrentAPI(r *http.Request, s *store.Store, project string) (any, error, int) {
	if r.URL.Path == "/api/compare" || r.URL.Path == "/api/compare/candidates" || compareReportPath(r.URL.Path, "/api/compare/report/") {
		return consoleCompareAPI(r, s, time.Now())
	}
	return consoleListedAPI(r, s, project)
}

func consoleListedAPI(r *http.Request, s *store.Store, project string) (any, error, int) {
	var value any
	var err error
	switch r.URL.Path {
	case "/api/projects", "/api/project-board", "/api/project-done":
		return consoleProjectAPI(r, project)
	case "/api/project/inspect":
		return projectInspectAPI(r)
	case "/api/project/folders":
		return projectFoldersAPI(r)
	case "/api/snapshot":
		value, err = consoleSnapshot(r.Context(), s, project)
	case "/api/quotas":
		value, err = consoleQuotas(r.Context(), project)
	case "/api/settings":
		value, err = consoleSettingsView(r.Context(), s, project, time.Now(), r.URL.Query().Get("profiles") == "1")
	case "/api/mcp":
		value, err = consoleMCP(project)
	case "/api/settings/models":
		value, err = (&consoleControl{home: project, models: consoleModels}).settingsModels(r.Context())
	case "/api/usage":
		value, err = consoleUsageAPI(r, s, project, time.Now())
	case "/api/done":
		value, err = consoleDone(r.Context(), s, r.URL.Query())
	default:
		return consoleResourceAPI(r, s)
	}
	return value, err, consoleErrorCode(err)
}

func consoleResourceAPI(r *http.Request, s *store.Store) (any, error, int) {
	if r.URL.Path == "/api/settings/cache" {
		value, err := consoleCacheAPI(r.Context(), s, r.URL.RawQuery)
		return value, err, consoleErrorCode(err)
	}
	var value any
	var err error
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
	if len(parts) == 2 && parts[0] == "goal" && parts[1] != "" {
		value, err = consoleGoal(r.Context(), s, parts[1])
		return value, err, consoleErrorCode(err)
	}
	if len(parts) != 3 || parts[0] != "task" && parts[0] != "log" {
		return nil, errors.New("not found"), 404
	}
	if parts[0] == "task" {
		value, err = consoleTask(r.Context(), s, parts[1]+"/"+parts[2])
	} else if _, detail := r.URL.Query()["event"]; detail {
		value, err = consoleLogDetail(r, s)
	} else {
		value, err = consoleLog(r, s)
	}
	return value, err, consoleErrorCode(err)
}

func consoleErrorCode(err error) int {
	if err == nil {
		return 200
	}
	if errors.Is(err, store.ErrExecutionGeneration) {
		return 409
	}
	var invalid *consoleInputError
	if errors.As(err, &invalid) || errors.Is(err, store.ErrTaskNotFound) {
		return 400
	}
	if errors.Is(err, store.ErrEventNotFound) || errors.Is(err, store.ErrGoalNotFound) {
		return 404
	}
	return 500
}

type consoleInputError struct{ error }

func consoleInvalid(text string) error { return &consoleInputError{errors.New(text)} }

// A test replaces this so the inspect read can be shown not to fetch or write.
var consoleProjectInspect = inspectProjectGit

// Validation only: a path add would refuse comes back as failures, not a created directory.
func projectInspectAPI(r *http.Request) (any, error, int) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, consoleInvalid("invalid project query encoding"), 400
	}
	if len(query) != 1 || len(query["path"]) != 1 {
		return nil, consoleInvalid("path query is required"), 400
	}
	path := query.Get("path")
	if err := consoleProjectPathError(path); err != nil {
		return projectInspectInvalid(err), nil, 200
	}
	head := ""
	inspect := func(ctx context.Context, path string) (projectRepository, string, []error) {
		repo, current, failures := consoleProjectInspect(ctx, path)
		head = current
		return repo, current, failures
	}
	repo, branch, plan, failures := projectSetup(r.Context(), filepath.Clean(path), inspect)
	branches := []string{}
	if repo != nil && projectHasGit(path) {
		text, err := repo.LocalIndex(r.Context(), "", "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/")
		if err != nil {
			failures = append(failures, err)
		} else {
			branches = append(branches, strings.Fields(text)...)
			sort.Strings(branches)
		}
	}
	row := projectInspectRow(filepath.Clean(path), branch, plan, failures)
	row["branches"], row["head"] = branches, head
	return row, nil, 200
}
