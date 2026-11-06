package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
)

func checkScreenWireBrowser(t *testing.T, base, first, second, renamed screenWire) {
	t.Helper()
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "screen_wire_test.mjs"), `
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {boot,run,flush,document,projects,rows,goals,snapshot} from './console_dom_fixture.mjs';
const frames=JSON.parse(await readFile(new URL('./frames.json',import.meta.url),'utf8'));
const source=JSON.parse(frames[0]).sources[0],view=source.snapshot;
projects.splice(0,projects.length,{...view.project,current:true});
rows.splice(0,rows.length,...view.tasks,...view.graph_tasks);
goals.splice(0,goals.length,...view.goals);
Object.assign(snapshot,view);
const send=async(type,data)=>{await run('events.handlers.'+type+'({data:'+JSON.stringify(data)+'})');await flush();};
boot('http://fixture.invalid/projects',undefined,false,null,null,false);
await send('base',frames[0]);
document.querySelector('.project-table [data-project="'+source.project+'"]').click();await flush();
document.querySelector('[data-project-tab="goals"]').click();await flush();
const issue=url=>document.querySelectorAll('a').find(a=>a.getAttribute('href')===url)||null;
const link=()=>issue('https://github.com/team/repo/issues/9');
assert.equal(link(),null);
await send('rows',frames[1]);assert.ok(link(),'first repo delta must enable issue link');
await send('rows',frames[2]);assert.equal(link(),null);
assert.ok(issue('https://github.com/team/changed/issues/9'));
await send('rows',frames[3]);
assert.match(document.querySelector('#project-filter').textContent,/Renamed source/);
console.log('PASS serialized projectStream base/rows update issue links and source name');
`)
	data, err := json.Marshal([]string{base.raw, first.raw, second.raw, renamed.raw})
	designOK(t, err)
	writeTestFile(t, filepath.Join(dir, "frames.json"), string(data))
	runConsoleBrowser(t, dir, "screen_wire_test.mjs")
}

type screenGitBoundaryWriter struct {
	http.ResponseWriter
	calls *atomic.Int64
	base  chan int64
}

func (w screenGitBoundaryWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w screenGitBoundaryWriter) Flush() {
	select {
	case w.base <- w.calls.Load():
	default:
	}
	w.ResponseWriter.(http.Flusher).Flush()
}

func checkScreenBaseGit(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	seedTask(t, s)
	h, _ := consoleSourceHost(t)
	publishConsoleSource(t, h, "source")
	writeTestFile(t, filepath.Join(project, ".git"), "fixture")
	signals := screenSignals(t.Context(), project)
	registry := consoleProjectSources(project)
	src, err := signals.screenSource(t.Context(), registry, registry.Sources[0])
	designOK(t, err)
	feed := newScreenFeed()
	t.Cleanup(func() { signals.screenRemove([]*screenSource{src}, feed) })
	var calls atomic.Int64
	src.metadata = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls.Add(1)
		if args[0] == "for-each-ref" {
			return []byte("origin"), nil
		}
		if strings.Join(args, " ") != "config --local --get remote.origin.url" {
			return nil, fmt.Errorf("unexpected metadata call: %v", args)
		}
		return []byte("https://github.com/team/repo.git"), nil
	}
	baseCalls := make(chan int64, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signals.projectStream(screenGitBoundaryWriter{w, &calls, baseCalls}, r, project)
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events", nil)
	designOK(t, err)
	response, err := server.Client().Do(req)
	designOK(t, err)
	defer response.Body.Close()
	compareEqual(t, awaitSignal(t, baseCalls), int64(0))
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			var data consoleRow
			designOK(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &data))
			if sources, ok := data["sources"].([]any); ok {
				engine := sources[0].(map[string]any)["snapshot"].(map[string]any)["engine"].(map[string]any)
				_, exists := engine["next_ready"]
				compareEqual(t, exists, false)
			} else if project, ok := data["project"].(map[string]any); ok {
				compareEqual(t, project["repo"], "https://github.com/team/repo")
				compareEqual(t, calls.Load(), int64(2))
				return
			}
		}
	}
	t.Fatal("missing repo delta", scanner.Err())
}

func TestConsolePush(t *testing.T) {
	testHome(t)
	dir := consoleModuleDir(t, "console_push_test.mjs", "console_dom_fixture.mjs")
	runConsoleBrowser(t, dir, "console_push_test.mjs")
}

func TestConsolePushWorker(t *testing.T) {
	testHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	handler := uiHandler(nil, "", "127.0.0.1:7470", "")
	var worker string
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		r := httptest.NewRequest(method, "http://localhost:7470/push-worker.js", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if method == http.MethodGet {
			if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
				t.Fatalf("worker response: %d %s", w.Code, w.Header().Get("Content-Type"))
			}
			worker = w.Body.String()
		}
		if method == http.MethodPost && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("worker POST: %d", w.Code)
		}
	}
	dir := consoleModuleDir(t, "console_push_worker_test.mjs", "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "console", "push-worker.js"), worker)
	runConsoleBrowser(t, dir, "console_push_worker_test.mjs")
}

func TestConsoleTaskQuestion(t *testing.T) {
	testHome(t)
	consoleQuestionDelete(t)
	consoleQuestionAnswerStatus(t)
}

func runConsoleBrowser(t *testing.T, dir, script string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(contractContext(t), "node", append([]string{script}, args...)...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
}
