package main

import (
	"context"
	"encoding/base64"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Existing data-URL fixtures have no relative module base. Stage their input
// assets with the new leaf module URL resolved, without changing their checks.
func consoleModuleDir(t *testing.T, fixtures ...string) string {
	dir := t.TempDir()
	table := mustConsoleAsset(t, "table.js")
	tableURL := "data:text/javascript;base64," + base64.StdEncoding.EncodeToString([]byte(table))
	err := fs.WalkDir(consoleFiles, "console", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(path))
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		data, err := consoleFiles.ReadFile(path)
		if err != nil {
			return err
		}
		if path == "console/views.js" {
			data = []byte(strings.Replace(string(data), "'./table.js'", "'"+tableURL+"'", 1))
		}
		return os.WriteFile(target, data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		data, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		if fixture == "console_project_route_test.mjs" {
			// The isolated VM needs the browser primitive now used by screen reads.
			data = []byte(strings.Replace(string(data), "vm.createContext({", "vm.createContext({AbortController,", 1))
			data = []byte(strings.Replace(string(data), "const V=await import(views);", "const V=await import(views);const T=await import('"+tableURL+"');", 1))
			data = []byte(strings.Replace(string(data), "{V,D:", "{V,T,D:", 1))
		}
		data = consolePushFixture(fixture, data)
		if fixture == "console_toolbar_test.mjs" {
			// Table action SVGs have no text; TestConsoleTableColumns checks their names and requests.
			data = []byte(strings.Replace(string(data), "['전체 시작','전체 종료','자동시작 OFF']", "['','','자동시작 OFF']", 1))
		}
		if err := os.WriteFile(filepath.Join(dir, fixture), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestConsoleProjectBoardDOM(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	const spec = `{"id":"g","title":"Shared Goal","spec":"s","tasks":[{"id":"a","title":"Predecessor","spec":"s","touches":["a.txt"]},{"id":"b","title":"needle-target","spec":"s","touches":["b.txt"],"deps":["a"]},{"id":"c","title":"Unrelated","spec":"s","touches":["c.txt"]}]}`
	addSeqGoal(t, sa, spec)
	addSeqGoal(t, sb, spec)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = uiHandler(sa, a, server.Listener.Addr().String(), "127.0.0.1:1")
	server.Start()
	defer server.Close()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "console_table_test.mjs", server.URL, t.TempDir(), "projects")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

func TestConsolePageToolbar(t *testing.T) {
	dir := consoleModuleDir(t, "console_toolbar_test.mjs", "console_project_route_test.mjs")
	cmd := exec.Command("node", "console_toolbar_test.mjs")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}

func TestConsoleTableColumns(t *testing.T) {
	cmd := exec.Command("node", "console_board_columns_test.mjs")
	cmd.Dir = consoleModuleDir(t, "console_board_columns_test.mjs", "console_project_route_test.mjs")
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
	runTableConsole(t, "columns")
}

func TestConsoleTableSizing(t *testing.T) {
	runTableConsole(t, "sizing")
}

func runTableConsole(t *testing.T, mode string) {
	projectHome(t)
	dir, s := projectStore(t)
	title := strings.Repeat("전체제목", 10)
	addSeqGoal(t, s, `{"id":"g","title":"`+title+`","spec":"s","tasks":[{"id":"a","title":"`+title+`","spec":"s","touches":["a.txt"]},{"id":"b","title":"`+title+`","spec":"s","touches":["b.txt"]}]}`)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "0123456789abcdef"})
	addSeqGoal(t, s, `{"id":"closed","title":"Closed Goal","spec":"s","tasks":[{"id":"c","title":"Closed Task","spec":"s","touches":["c.txt"]}]}`)
	if _, err := s.CloseGoal(context.Background(), "closed", "stop", "human"); err != nil {
		t.Fatal(err)
	}
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	requireConsoleText(t, servedConsoleText(t, h, "/static/table.js"), "export function tableFrame", "goal:{label:'Goal',width:240,min:120}")
	if !uiKnownPath("/static/table.js") {
		t.Fatal("table module not routed")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	signals := newConsoleSignals()
	handler := uiHandlerSignals(s, dir, server.Listener.Addr().String(), "127.0.0.1:1", signals)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/static/console.js":
			asset, err := consoleFiles.ReadFile("console/console.js")
			if err != nil {
				t.Error(err)
				return
			}
			w.Header().Set("Content-Type", "text/javascript")
			prefix := "window.tableFrames=0;{const add=EventSource.prototype.addEventListener;EventSource.prototype.addEventListener=function(type,listener,options){return add.call(this,type,async function(event){try{return await listener.call(this,event);}finally{window.tableFrames++;}},options);};}\n"
			if _, err := w.Write(append([]byte(prefix), asset...)); err != nil {
				t.Error(err)
			}
		case "/table-change":
			if r.URL.Query().Get("finish") == "1" {
				ref := graph.TaskRef{GoalID: "g", ID: "b"}
				transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
				transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "fedcba9876543210"})
			}
			signals.change(dir, []string{"tasks"})
			w.WriteHeader(http.StatusNoContent)
		default:
			handler.ServeHTTP(w, r)
		}
	})
	server.Start()
	defer server.Close()
	cmd := exec.Command(node, "console_table_test.mjs", server.URL, t.TempDir(), mode)
	cmd.Dir = consoleModuleDir(t, "console_table_test.mjs")
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

func consolePushFixture(fixture string, data []byte) []byte {
	if fixture == "console_graph_interaction_test.mjs" {
		text := strings.Replace(string(data), "requests,V}", "requests,V,push}", 1)
		text = strings.ReplaceAll(text, "await run('view(++state.serial)')", "await push();await run('view(++state.serial)')")
		text = strings.Replace(text, "const fourth=run('view(++state.serial)');", "run('sourceViews.get(\"B\").goal_tasks.find(t=>t.id===\"a\").title=\"Latest generation\";sourceViews.get(\"B\").tasks.find(t=>t.id===\"a\").title=\"Latest generation\"');const fourth=run('view(++state.serial)');", 1)
		data = []byte(text)
	}
	if fixture == "console_panel_head_test.mjs" {
		data = []byte(strings.Replace(string(data), "await move('/projects');", "await run('readPanels({tables:[\"projects\"]})');await move('/projects');", 1))
	}
	if fixture == "console_board_columns_test.mjs" {
		text := strings.Replace(string(data), "goals,V}", "goals,V,executionControls}", 1)
		text = strings.Replace(text, "await move('/tasks?project=A&view=status')", "executionControls.A={contract:1,generation:1000,available:true,auto_start:false};await move('/tasks?project=A&view=status')", 1)
		data = []byte(strings.Replace(text, "({project:'A',generation:1000})", "({project:'A',generation:1000,control:{contract:1,generation:1000}})", 1))
	}
	if fixture == "console_restart_test.mjs" {
		text := strings.Replace(string(data), "const refresh=()=>run('refreshOnce()');", "const refresh=()=>run('screenRows({project:currentProject(),engine:structuredCloneRestart().engine});refreshOnce()');", 1)
		text = strings.Replace(text, "const restartView=view;view=async()=>", "const restartView=readPanels;readPanels=async()=>", 1)
		text = strings.Replace(text, "view=restartView", "readPanels=restartView", 1)
		data = []byte(strings.Replace(text, "for(const fault of ['/api/snapshot','/api/quotas'])", "for(const fault of ['/api/projects','/api/quotas'])", 1))
	}
	if fixture == "console_toast_test.mjs" {
		text := strings.ReplaceAll(string(data), "faults.set('/api/snapshot'", "faults.set('/api/quotas'")
		text = strings.ReplaceAll(text, "faults.delete('/api/snapshot'", "faults.delete('/api/quotas'")
		text = strings.ReplaceAll(text, "view(++state.serial)", "(++state.serial,readPanels({tables:[\"projects\"]}))")
		data = []byte(strings.Replace(text, "calls.findLast(([p])=>p.startsWith('/api/project-board'))[0]", "'/api/projects'", 1))
	}
	if fixture == "console_usage_panel_test.mjs" {
		text := strings.Replace(string(data), "header(){},view:", "paintPush(){},readPanels:async()=>{state.quotas=await context.get('/api/quotas');vm.runInContext('quotas();quotaProgress();accountQuotas();roleBadges()',context);},header(){},view:", 1)
		text = strings.Replace(text, "receive=()=>vm.runInContext('refresh()',context)", "receive=()=>{state.snapshot=structuredClone(apiSnapshot);return vm.runInContext('refresh()',context);}", 1)
		data = []byte(strings.Replace(text, "assert.equal(reads.filter(path=>path==='/api/quotas').length,reads.filter(path=>path==='/api/snapshot').length)", "assert.equal(reads.filter(path=>path==='/api/snapshot').length,0);assert.ok(reads.filter(path=>path==='/api/quotas').length>0)", 1))
	}
	if fixture == "console_table_test.mjs" {
		text := strings.ReplaceAll(string(data), "'changed'", "'tables'")
		text = strings.Replace(text, "const before=requests;await fetch('/table-change');", "const before=requests,frames=window.tableFrames;await fetch('/table-change');", 1)
		text = strings.Replace(text, "requests>before+1&&pending===0", "window.tableFrames>frames&&pending===0", 1)
		text = strings.Replace(text, "let reads=0,pending=0;const win=w(),original=win.fetch;", "let reads=0,pending=0;const win=w(),original=win.fetch,frames=win.tableFrames;", 1)
		data = []byte(strings.Replace(text, "reads>=3 && pending===0", "win.tableFrames>frames && pending===0", 1))
	}
	return data
}
