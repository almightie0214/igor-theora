package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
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
	case "/compare", "/design", "/", "/tasks", "/done", "/projects", "/usage-view", "/settings", "/settings/accounts", "/settings/mcp", "/settings/chat", "/settings/roles", "/settings/notify", "/settings/execution", "/settings/theme", "/settings/gestures":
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

func consoleGoal(ctx context.Context, s *store.Store, id string) (consoleRow, error) {
	goal, err := s.Goal(ctx, id)
	if err != nil {
		return nil, err
	}
	tasks, err := s.Tasks(ctx, id)
	if err != nil {
		return nil, err
	}
	view, err := consoleExecutionSnapshot(ctx, s, "")
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	if view["execution"].(consoleRow)["available"] == true {
		for _, task := range view["tasks"].([]consoleRow) {
			if task["goal"] == id {
				task["execution_control"] = view["execution"]
				rows = append(rows, task)
			}
		}
	} else {
		for _, task := range tasks {
			rows = append(rows, consoleRow{"id": task.ID, "title": task.Title, "status": task.Status, "seq": task.Seq})
		}
	}
	return consoleRow{"id": goal.ID, "title": goal.Title, "summary": goal.Summary, "spec": goal.Spec, "design": goal.Design, "issue": goal.Issue, "seq": goal.Seq, "status": graph.GoalStatus(tasks), "execution": view["execution"], "tasks": rows}, nil
}

// Match a Task start's unfinished walk so a search-hidden ancestor still completes the detail.
func consoleExecutionBefore(task consoleRow, tasks []consoleRow) []consoleRow {
	byKey := map[string]consoleRow{}
	for _, row := range tasks {
		byKey[row["goal"].(string)+"/"+row["id"].(string)] = row
	}
	seen := map[string]bool{}
	visit := []consoleRow{task}
	for i := 0; i < len(visit); i++ {
		row := visit[i]
		for _, id := range row["before"].([]string) {
			if !strings.Contains(id, "/") {
				id = row["goal"].(string) + "/" + id
			}
			next := byKey[id]
			if seen[id] || next == nil || next["status"] == graph.Done || next["closed"] == true {
				continue
			}
			seen[id] = true
			visit = append(visit, next)
		}
	}
	rows := []consoleRow{}
	for _, row := range visit[1:] {
		rows = append(rows, consoleRow{"goal": row["goal"], "id": row["id"], "seq": row["seq"], "title": row["title"], "status": row["status"]})
	}
	return rows
}

func consoleTask(ctx context.Context, s *store.Store, name string) (consoleRow, error) {
	ref, err := taskReference(name)
	if err != nil {
		return nil, consoleInvalid(err.Error())
	}
	stored, err := s.Task(ctx, ref)
	if err != nil {
		return nil, err
	}
	view, err := consoleExecutionSnapshot(ctx, s, "")
	if err != nil {
		return nil, err
	}
	tasks := view["tasks"].([]consoleRow)
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	for _, run := range runs {
		rows = append(rows, consoleRow{"id": run.ID, "attempt": run.Attempt, "round": run.Round, "stage": run.Stage, "status": run.Status, "failure": run.Failure, "started_at": run.StartedAt, "finished_at": run.FinishedAt, "uncached": run.Usage.Input - run.Usage.CachedInput, "input": run.Usage.Input, "cached": run.Usage.CachedInput, "output": run.Usage.Output})
	}
	for _, task := range tasks {
		if task["goal"] == ref.GoalID && task["id"] == ref.ID {
			task["brief"] = nil
			if stored.Brief != "" {
				task["brief"] = json.RawMessage(stored.Brief)
			}
			task["runs"] = rows
			task["execution_control"] = view["execution"]
			if task["execution"] != nil {
				task["execution_before"] = consoleExecutionBefore(task, tasks)
			}
			related, err := consoleRelated(ctx, s, ref)
			if err != nil {
				return nil, err
			}
			task["related"] = related
			return task, nil
		}
	}
	return nil, store.ErrTaskNotFound
}

func consoleDone(ctx context.Context, s *store.Store, query url.Values) (consoleRow, error) {
	page := 1
	if text := query.Get("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return nil, consoleInvalid("page must be a positive integer")
		}
		page = n
	}
	_, tasks, _, err := consoleTasks(ctx, s)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	q := strings.ToLower(query.Get("q"))
	for _, t := range tasks {
		text := fmt.Sprint(t["goal"], " ", t["id"], " ", t["title"], " ", t["spec"])
		if t["status"] == graph.Done && strings.Contains(strings.ToLower(text), q) {
			rows = append(rows, t)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["updated_at"].(string) > rows[j]["updated_at"].(string) })
	total := len(rows)
	start := total
	if page <= total/50+1 {
		start = min((page-1)*50, total)
	}
	return consoleRow{"rows": rows[start:min(start+50, total)], "total": total, "page": page}, nil
}

func consoleUsage(ctx context.Context, s *store.Store, project, by string) (consoleRow, error) {
	result, err := consoleUsageRows(ctx, s, by)
	if err != nil {
		return nil, err
	}
	judge := projectJudge(project)
	view, err := judgeView(ctx, s, judge, project, time.Now())
	result["judge"] = view
	if err != nil || view == nil || by != "" && by != "goal" {
		return result, err
	}
	jev, err := s.JudgeUsageBy(ctx, "")
	if err != nil {
		return nil, err
	}
	var all store.JudgeTotal
	for _, row := range result["rows"].([]consoleRow) {
		total := jev[row["id"].(string)]
		row["jev"] = judgeUsageCost(judge, total)
		all.TypeSafeInputTokens += total.TypeSafeInputTokens
		all.TypeSafeRows += total.TypeSafeRows
	}
	result["total"].(consoleRow)["jev"] = judgeUsageCost(judge, all)
	return result, nil
}

func consoleUsageRows(ctx context.Context, s *store.Store, by string) (consoleRow, error) {
	if by == "model" {
		return consoleModelUsage(ctx, s)
	}
	var rows []store.UsageRow
	var err error
	switch by {
	case "", "goal":
		rows, err = s.Usage(ctx, "")
	case "stage":
		rows, err = s.StageUsage(ctx)
	default:
		return nil, consoleInvalid("by must be goal, stage or model")
	}
	if err != nil {
		return nil, err
	}
	if by == "" || by == "goal" {
		goals, _, _, err := consoleTasks(ctx, s)
		if err != nil {
			return nil, err
		}
		rank := map[string]int{}
		for i, goal := range goals {
			rank[goal["id"].(string)] = i + 1
		}
		sort.Slice(rows, func(i, j int) bool {
			a, b := rank[rows[i].ID], rank[rows[j].ID]
			if a == 0 || b == 0 {
				if a != b {
					return b == 0
				}
				return rows[i].ID < rows[j].ID
			}
			return a < b
		})
	}
	result := []consoleRow{}
	var total store.UsageRow
	for _, row := range rows {
		result = append(result, consoleUsageRow(row))
		total.Runs += row.Runs
		total.Failed += row.Failed
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
	}
	return consoleRow{"rows": result, "total": consoleUsageRow(total)}, nil
}

func consoleUsageRow(row store.UsageRow) consoleRow {
	return consoleRow{"id": row.ID, "runs": row.Runs, "failed": row.Failed, "uncached": row.Input - row.Cached, "input": row.Input, "cached": row.Cached, "output": row.Output}
}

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
