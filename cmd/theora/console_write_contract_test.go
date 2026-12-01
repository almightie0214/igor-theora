//theora:reads web/index.html web/vite.config.ts web/package-lock.json web/src/main.tsx

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleWriteSourceBoundary(t *testing.T) {
	testHome(t)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	home := filepath.Join(a, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	sa, err := store.Open(filepath.Join(a, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sa.Close() })
	signals := newConsoleSignals(context.Background())
	c := newConsoleControl(context.Background(), a, "", signals)
	h := uiHandlerControl(sa, a, "127.0.0.1:1234", "", signals, c)
	sources := consoleProjectSources(a).Sources
	foreign, current := sources[1].ID, sources[0].ID
	target, err := json.Marshal(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/settings/limits", "/project/add", "/engine/wake"} {
		body := `{"path":` + string(target) + `}`
		if path == "/settings/limits" {
			body = `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`
		}
		if path == "/engine/wake" {
			body = `{}`
		}
		if out := projectRequest(h, "POST", path+"?project="+foreign, "application/json", body); out.Code != 400 || strings.Contains(out.Body.String(), "max_parallel_tasks") || strings.Contains(out.Body.String(), "repository") {
			t.Fatal(path, "foreign source was accepted past the boundary", out.Code, out.Body)
		}
		if out := projectRequest(h, "POST", path+"?project="+foreign+"&project="+foreign, "application/json", body); out.Code != 400 {
			t.Fatal(path, "repeated source", out.Code, out.Body)
		}
	}
	if out := projectRequest(h, "POST", "/settings/limits?project="+strings.Repeat("0", 64), "application/json", `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`); out.Code != 400 {
		t.Fatal("unknown source", out.Code, out.Body)
	}
	if out := projectRequest(h, "POST", "/settings/limits?project="+current+"&days=7", "application/json", `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`); out.Code != 400 {
		t.Fatal("extra query", out.Code, out.Body)
	}
	if out := projectRequest(h, "POST", "/settings/limits?project="+current, "application/json", `{"human_wait":"20m","max_parallel_tasks":3,"compaction_percent":50,"run_idle_timeout":"30m"}`); out.Code != 200 {
		t.Fatal("current source", out.Code, out.Body)
	}
	// A remove by list name would succeed if the source boundary let the request through, so 400 is the boundary itself.
	checkForeignProjectWrites(t, h, foreign, filepath.Base(b))
}

func checkForeignProjectWrites(t *testing.T, h http.Handler, foreign, name string) {
	for _, path := range []string{"/project/remove", "/project/rename", "/project/prefix", "/project/path"} {
		body := string(mustJSON(t, consoleRow{"name": name}))
		if path == "/project/rename" {
			body = string(mustJSON(t, consoleRow{"name": name, "new_name": "other"}))
		}
		if path == "/project/prefix" {
			body = string(mustJSON(t, consoleRow{"name": name, "prefix": "XY"}))
		}
		if path == "/project/path" {
			body = string(mustJSON(t, consoleRow{"name": name, "path": filepath.Join(t.TempDir(), "moved")}))
		}
		if out := projectRequest(h, "POST", path+"?project="+foreign, "application/json", body); out.Code != 400 {
			t.Fatal(path, "foreign source reached the list", out.Code, out.Body)
		}
	}
}

func checkConsoleGoalAdd(t *testing.T, body string, want []graph.Task) {
	if len(body) <= 64*1024 {
		t.Fatal("goal card fixture must exceed 64 KiB")
	}
	_, s, _, h := writeConsole(t)
	t.Setenv("PATH", t.TempDir())
	r := consolePost(h, "/goal/add", body)
	var response map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &response); err != nil || r.Code != 200 || response["goal"] != "G-1" {
		t.Fatal("console registration must return assigned goal ID without CLI width", r.Code, r.Body, err)
	}
	var card struct{ Design string }
	designOK(t, json.Unmarshal([]byte(body), &card))
	goal, err := s.Goal(context.Background(), "G-1")
	if err != nil || goal.Design != card.Design {
		t.Fatalf("stored design: %v, bytes=%d; want %d", err, len(goal.Design), len(card.Design))
	}
	got, err := s.Tasks(context.Background(), "G-1")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, want, err)
	}
	for _, bad := range []string{
		strings.Replace(body, `"title":"goal"`, `"id":"G-9","title":"goal"`, 1),
		strings.Replace(body, `["1"]`, `["99"]`, 1),
		strings.Replace(body, `"title":"goal"`, `"title":"goal","unknown":true`, 1),
	} {
		if r := consolePost(h, "/goal/add", bad); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
}

func caseConsoleRolesSaveAndConflict(t *testing.T) {
	t.Run("RemovedFixRoundsKey", caseConsoleRemovedFixRoundsKey)
	t.Run("PartialRevision", caseConsolePartialRevision)
	t.Run("language", caseLimitLanguages)
	testHome(t)
	dir, _, _, h := writeConsole(t)
	path := settingsFileIn("theora.json")
	writeTestFile(t, path, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"retro":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"},"checker":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"},"librarian":{"provider":"codex","model":"gpt-6.1-sol","effort":"low"}}}`)
	settings, err := consoleSettings(dir)
	if err != nil || len(settings["roles"].(map[string][]config.Role)) != 5 {
		t.Fatal(settings, err)
	}
	roles := settings["roles"].(map[string][]config.Role)
	before := append([]config.Role{}, roles["reviewer"]...)
	roles["reviewer"][0].ServiceTier = "priority"
	body, _ := json.Marshal(consoleRow{"role": "reviewer", "before": before, "entries": roles["reviewer"]})
	out := consolePost(h, "/settings/roles", string(body))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	var response consoleRolesSnapshot
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	if json.Unmarshal(out.Body.Bytes(), &response) != nil || err != nil || !reflect.DeepEqual(cfg.Roles.Reviewer.Entries(), roles["reviewer"]) || !reflect.DeepEqual(response.Roles, consoleRoleLists(cfg.Roles)) || response.Revision == "" || len(response.Inherited) != 0 {
		t.Fatalf("saved %+v response %+v: %v", cfg.Roles, response, err)
	}
	for _, name := range []string{"retro", "checker", "librarian"} {
		if response.Roles[name][0].ServiceTier != "priority" || response.Roles[name][0].Effort != "low" {
			t.Fatal("optional tier must follow reviewer without claiming whole-role inheritance", name, response)
		}
	}
	saved := readFileString(t, path)
	if r := consolePost(h, "/settings/roles", string(body)); r.Code != 409 || readFileString(t, path) != saved {
		t.Fatal(r.Code, r.Body)
	}
	t.Run("CheckerSelectAndDisable", caseConsoleCheckerSelectAndDisable)
}

func caseConsoleRemovedFixRoundsKey(t *testing.T) {
	testHome(t)
	_, _, c, h := writeConsole(t)
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	const original = `{"limits":{"max_parallel_tasks":2}}`
	writeTestFile(t, settingsPath(), original)
	const limits = `{"max_parallel_tasks":3,"compaction_percent":80,"run_idle_timeout":"45m","human_wait":"25m"`
	out := consolePost(h, "/settings/limits", limits+`,"max_fix_rounds":5}`)
	designStatus(t, out, 400, "max_fix_rounds")
	if readFileString(t, settingsPath()) != original || wakes != 0 {
		t.Fatal("rejected key changed settings")
	}
	out = consolePost(h, "/settings/limits", limits+`}`)
	designStatus(t, out, 200, "")
	var saved, want consoleRow
	designOK(t, json.Unmarshal(out.Body.Bytes(), &saved))
	designOK(t, json.Unmarshal([]byte(limits+`}`), &want))
	compareEqual(t, saved, want)
	var settings struct{ Limits consoleRow }
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings))
	if _, exists := settings.Limits["max_fix_rounds"]; exists {
		t.Fatal("removed key in settings", settings)
	}
}

func caseLimitLanguages(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	home, err := os.UserHomeDir()
	designOK(t, err)
	for _, language := range lang.Languages() {
		designOK(t, lang.Save(home, language.Code))
		for _, row := range []struct{ path, body, message string }{
			{"/judge/cap", `{"monthly_usd_cap":null}`, "월 상한은 0 이상의 유한한 금액이어야 합니다."},
		} {
			r := consolePost(h, row.path, row.body)
			var data struct{ Error string }
			designOK(t, json.Unmarshal(r.Body.Bytes(), &data))
			want := lang.Text(language.Code, row.message)
			if r.Code != 400 || data.Error != want || language.Code != "ko" && want == row.message {
				t.Fatal("limit error language", language.Code, row.path, r.Code, data.Error)
			}
		}
	}
}

func caseConsoleCheckerSelectAndDisable(t *testing.T) {
	testHome(t)
	dir, _, _, h := writeConsole(t)
	path := settingsFileIn("theora.json")
	writeTestFile(t, path, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"}}}`)
	original := readFileString(t, path)
	if out := consolePost(h, "/settings/roles", `{"role":"maestro","before":[],"entries":[]}`); out.Code != 400 || !strings.Contains(out.Body.String(), "unknown role") || readFileString(t, path) != original {
		t.Fatal("deleted role write must leave the file intact", out.Code, out.Body)
	}
	var snapshot consoleRolesSnapshot
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &snapshot))
	if len(snapshot.Roles) != 5 || len(snapshot.Roles["implementer"]) != 1 || len(snapshot.Roles["reviewer"]) != 1 || len(snapshot.Inherited) != 0 {
		t.Fatal("two required roles must load without filling optional roles", snapshot)
	}
	for _, name := range []string{"retro", "checker", "librarian"} {
		for _, selected := range []bool{true, false} {
			settings, err := consoleSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			before := settings["roles"].(map[string][]config.Role)[name]
			entries := []config.Role{}
			if selected {
				if len(before) != 0 || settings["roles_inherited"].(map[string]string)[name] != "" {
					t.Fatal("omitted optional role must stay off", name, settings)
				}
				entries = append(entries, settings["roles"].(map[string][]config.Role)["implementer"]...)
				entries[0].ServiceTier = "default"
			}
			body := mustJSON(t, consoleRow{"role": name, "before": before, "entries": entries})
			out := consolePost(h, "/settings/roles", string(body))
			if out.Code != 200 {
				t.Fatal(name, selected, out.Code, out.Body)
			}
			checkConsoleRoleWritten(t, path, name, entries, out)
		}
	}
}

func checkConsoleRoleWritten(t *testing.T, path, name string, entries []config.Role, out *httptest.ResponseRecorder) {
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	var response consoleRolesSnapshot
	if err != nil || json.Unmarshal(out.Body.Bytes(), &response) != nil || !reflect.DeepEqual(consoleRoleLists(cfg.Roles)[name], entries) || !reflect.DeepEqual(response.Roles[name], entries) || response.Inherited[name] != "" {
		t.Fatal(name, cfg.Roles, response, err)
	}
	var written struct{ Roles map[string]map[string]any }
	if err := json.Unmarshal([]byte(readFileString(t, path)), &written); err != nil {
		t.Fatal(err)
	}
	selected := len(entries) != 0
	if selected && written.Roles[name]["service_tier"] != "default" || !selected && written.Roles[name] != nil {
		t.Fatal("Fast off must survive reload against reviewer priority", name, written)
	}
}

func caseConsoleWritesRejectForeignOrigin(t *testing.T) {
	t.Run("wake registered projects", checkConsoleEngineWake)
	testHome(t)
	_, _, _, h := writeConsole(t)
	paths := []string{"/settings/roles", "/provider/connect", "/provider/disconnect", "/provider/order", "/project/add", "/project/remove", "/project/rename", "/project/prefix", "/project/path", "/goal/add", "/quota/refresh", "/engine/start", "/engine/wake", "/engine/stop", "/ui/restart", "/ui/stop"}
	for _, path := range paths {
		req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://foreign.invalid")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != 403 || !strings.Contains(out.Header().Get("Content-Type"), "application/json") || !strings.Contains(out.Body.String(), `"error"`) {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
		req = httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out = httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if path == "/settings/roles" || path == "/goal/add" {
			if out.Code != 200 || !strings.Contains(out.Header().Get("Content-Type"), "text/html") || out.Body.String() != consoleIndex(t, "") {
				t.Fatalf("%s page: %d %s", path, out.Code, out.Body)
			}
		} else if out.Code != 405 || out.Header().Get("Allow") != "POST" {
			t.Fatalf("%s: %d", path, out.Code)
		}
	}
	for _, body := range []string{`{"unknown":1}`, `null`, `{} {}`, `{"x":"` + strings.Repeat("a", 65536) + `"}`} {
		if r := consolePost(h, "/ui/stop", body); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
}

func checkConsoleEngineWake(t *testing.T) {
	testHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, h := writeConsole(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: t.TempDir()}, {Path: t.TempDir()}})
	address, accepted := quotaListener(t)
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".theora", "data", "run.state"), fmt.Sprintf(`{"writer_pid":%d}`, os.Getpid()))
	writeTestFile(t, runtimePath(root, "execution.json"), string(mustJSON(t, executionEndpoint{PID: os.Getpid(), Address: address})))
	for _, body := range []string{`{"unknown":1}`, `null`, `{} {}`} {
		if r := consolePost(h, "/engine/wake", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	if r := consolePost(h, "/engine/wake", `{}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	for i := 0; i < 2; i++ {
		awaitSignal(t, accepted)
	}
}

func consolePost(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "http://localhost:1234"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func quotaListener(t *testing.T) (string, <-chan struct{}) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); listener.Close(); awaitSignal(t, done) })
	accepted := make(chan struct{}, 16)
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
			select {
			case accepted <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return listener.Addr().String(), accepted
}

func writeConsole(t *testing.T) (string, *store.Store, *consoleControl, http.Handler) {
	return writeConsoleWake(t, "127.0.0.1:1")
}

func mustJSON(t *testing.T, value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func caseConsoleProjectManage(t *testing.T) {
	testHome(t)
	t.Run("calls", caseConsoleProjectManageCalls)
	t.Run("refusals", caseConsoleProjectRejects)
	t.Run("inspect", caseConsoleProjectInspect)
}

func caseConsoleProjectManageCalls(t *testing.T) {
	testHome(t)
	projectHome(t)
	_, _, c, h := writeConsole(t)
	dir := t.TempDir()
	var added arguments
	var removed, renamedFrom, renamedTo, movedName, movedPath, movedClone string
	c.projectAdd = func(_ context.Context, a arguments, _ string, out io.Writer) (int, error) {
		added = a
		fmt.Fprint(out, "added")
		return 0, nil
	}
	c.projectRemove = func(_ context.Context, name string, out io.Writer) (int, error) {
		removed = name
		fmt.Fprint(out, "removed")
		return 0, nil
	}
	c.projectRename = func(name, next string, out io.Writer) (int, error) {
		renamedFrom, renamedTo = name, next
		fmt.Fprint(out, "renamed")
		return 0, nil
	}
	c.projectPath = func(_ context.Context, name, path, clone, _ string, out io.Writer, _ projectInspect, _ projectCloneBoundary) (int, error) {
		movedName, movedPath, movedClone = name, path, clone
		fmt.Fprint(out, "moved")
		return 0, nil
	}
	body := string(mustJSON(t, consoleRow{"path": dir, "name": "N", "clone": "https://example.invalid/r.git"}))
	r := consolePost(h, "/project/add", body)
	if r.Code != 200 || added.project != filepath.Clean(dir) || added.name != "N" || added.clone != "https://example.invalid/r.git" || !strings.Contains(r.Body.String(), "added") {
		t.Fatal(r.Code, r.Body, added)
	}
	if r = consolePost(h, "/project/remove", string(mustJSON(t, consoleRow{"name": "N"}))); r.Code != 200 || removed != "N" {
		t.Fatal(r.Code, r.Body, removed)
	}
	if r = consolePost(h, "/project/rename", string(mustJSON(t, consoleRow{"name": "N", "new_name": "M"}))); r.Code != 200 || renamedFrom != "N" || renamedTo != "M" {
		t.Fatal(r.Code, r.Body, renamedFrom, renamedTo)
	}
	next := filepath.Join(t.TempDir(), "next")
	if r = consolePost(h, "/project/path", string(mustJSON(t, consoleRow{"name": "N", "path": next, "clone": "git@host:repo.git"}))); r.Code != 200 || movedName != "N" || movedPath != next || movedClone != "git@host:repo.git" {
		t.Fatal(r.Code, r.Body, movedName, movedPath, movedClone)
	}
}

func caseConsoleProjectRejects(t *testing.T) {
	testHome(t)
	projectHome(t)
	_, _, c, h := writeConsole(t)
	c.projectAdd = func(context.Context, arguments, string, io.Writer) (int, error) {
		t.Fatal("refused add ran")
		return 0, nil
	}
	c.projectPath = func(context.Context, string, string, string, string, io.Writer, projectInspect, projectCloneBoundary) (int, error) {
		t.Fatal("refused path move ran")
		return 0, nil
	}
	dir := t.TempDir()
	for _, body := range []string{
		`{"path":"relative"}`,
		`{"path":""}`,
		string(mustJSON(t, consoleRow{"path": dir, "unknown": 1})),
	} {
		if r := consolePost(h, "/project/add", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	if r := consolePost(h, "/project/remove", `{"name":"N","unknown":1}`); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/project/path", `{"name":"N","path":"relative"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "path must be an absolute project path") {
		t.Fatal(r.Code, r.Body)
	}
	c.projectRemove = func(context.Context, string, io.Writer) (int, error) {
		return 2, fmt.Errorf("%w: 실행 중", errProjectBusy)
	}
	if r := consolePost(h, "/project/remove", `{"name":"N"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "프로젝트가 사용 중이다") {
		t.Fatal(r.Code, r.Body)
	}
	c.projectRemove = projectRemove
	if r := consolePost(h, "/project/remove", `{"name":"missing"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "목록에 없는 프로젝트") {
		t.Fatal(r.Code, r.Body)
	}
}

type projectInspectBody struct {
	State    string      `json:"state"`
	Theora   bool        `json:"theora"`
	Actions  projectPlan `json:"actions"`
	Failures []string    `json:"failures"`
}

func caseConsoleProjectInspect(t *testing.T) {
	testHome(t)
	projectHome(t)
	_, _, c, h := writeConsole(t)
	previous := consoleProjectInspect
	t.Cleanup(func() { consoleProjectInspect = previous })
	dir := t.TempDir()
	writeTestFile(t, projectConfigPath(dir), `{"project":{"branch":"main"}}`)
	checkInspectMissing(t, h)
	checkInspectNoGit(t, h, dir)
	checkInspectFailures(t, c, h, dir)
	checkInspectQuery(t, h, dir)
}

func checkInspectMissing(t *testing.T, h http.Handler) {
	missing := filepath.Join(t.TempDir(), "absent")
	r := consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(missing))
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("inspect created a missing path", err)
	}
}

func checkInspectNoGit(t *testing.T, h http.Handler, dir string) {
	stub := &projectStub{}
	consoleProjectInspect = func(context.Context, string) (projectRepository, string, []error) {
		return stub, "main", nil
	}
	before := projectTree(t, dir)
	view := readProjectInspect(t, h, dir)
	_, _, plan, failures := projectSetup(context.Background(), dir, consoleProjectInspect)
	plan = projectPlanFiles(plan)
	view.Actions = projectPlanFiles(view.Actions)
	if view.State != "no_git" || !view.Theora || len(failures) != 0 || !reflect.DeepEqual(view.Actions, plan) {
		t.Fatal(view, plan, failures)
	}
	for _, call := range stub.calls {
		if len(call.args) > 0 && call.args[0] == "fetch" {
			t.Fatal("inspect fetched", stub.calls)
		}
	}
	if !reflect.DeepEqual(projectTree(t, dir), before) {
		t.Fatal("inspect wrote", before, projectTree(t, dir))
	}
}

func checkInspectFailures(t *testing.T, c *consoleControl, h http.Handler, dir string) {
	consoleProjectInspect = func(context.Context, string) (projectRepository, string, []error) {
		return nil, "", []error{errors.New("invalid repository"), errors.New("path too long")}
	}
	c.projectAdd = func(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
		return projectAddWithGit(ctx, a, cwd, out, consoleProjectInspect, stalledClone())
	}
	added := consolePost(h, "/project/add", string(mustJSON(t, consoleRow{"path": dir})))
	view := readProjectInspect(t, h, dir)
	if added.Code != 400 || view.State != "invalid" {
		t.Fatal(added.Code, added.Body, view)
	}
	want := []string{"invalid repository", "path too long"}
	if !reflect.DeepEqual(view.Failures, want) {
		t.Fatal(view.Failures)
	}
	for _, line := range want {
		if !strings.Contains(added.Body.String(), line) {
			t.Fatal("add hid a failure line", line, added.Body)
		}
	}
	_, _, _, failures := projectSetup(context.Background(), dir, consoleProjectInspect)
	if len(failures) != len(want) || !reflect.DeepEqual(view.Actions, projectPlan{Files: []string{}}) {
		t.Fatal(view.Actions, failures)
	}
}

func checkInspectQuery(t *testing.T, h http.Handler, dir string) {
	if r := consoleGetRequest(h, "/api/project/inspect?path=relative"); r.Code != 200 || !strings.Contains(r.Body.String(), "path must be an absolute project path") {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/project/add", `{"path":"relative"}`); r.Code != 400 || !strings.Contains(r.Body.String(), "path must be an absolute project path") {
		t.Fatal(r.Code, r.Body)
	}
	if r := consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(dir)+"&extra=1"); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consoleGetRequest(h, "/api/project/inspect"); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
}

func readProjectInspect(t *testing.T, h http.Handler, dir string) projectInspectBody {
	r := consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(dir))
	var view projectInspectBody
	if err := json.Unmarshal(r.Body.Bytes(), &view); err != nil || r.Code != 200 {
		t.Fatal(r.Code, r.Body, err)
	}
	return view
}

func projectPlanFiles(plan projectPlan) projectPlan {
	if plan.Files == nil {
		plan.Files = []string{}
	}
	return plan
}

func caseConsoleInspectSite(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	req := httptest.NewRequest("GET", "http://localhost:1234/api/project/inspect?path="+urlQuery(t.TempDir()), nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != http.StatusForbidden {
		t.Fatal(out.Code, out.Body)
	}
}

func consoleGetRequest(h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}

func urlQuery(path string) string {
	return url.QueryEscape(path)
}

func projectTree(t *testing.T, root string) []string {
	var names []string
	err := filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		names = append(names, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func writeConsoleWake(t *testing.T, wake string) (string, *store.Store, *consoleControl, http.Handler) {
	dir, s := projectStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	signals := newConsoleSignals(ctx)
	c := newConsoleControl(ctx, dir, wake, signals)
	return dir, s, c, uiHandlerControl(s, dir, "127.0.0.1:1234", wake, signals, c)
}
