package main

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseUIPostRejectsInvalidForms(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	for _, tc := range []struct{ media, body string }{
		{"", "task=g/t"}, {"application/json", `{"task":"g/t"}`},
		{"text/plain", "task=g/t"}, {"multipart/form-data", "task=g/t"},
		{"application/x-www-form-urlencoded", "task=%ZZ"},
		{"application/x-www-form-urlencoded", "task=g/t&task=g/t"},
		{"application/x-www-form-urlencoded", "extra=bad&task=g/t"},
		{"application/x-www-form-urlencoded", ""},
	} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:7470/task/retry?task=g/t", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.media)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != 400 || strings.Count(resp.Body.String(), "\n") != 1 {
			t.Fatalf("invalid form: %d %q", resp.Code, resp.Body.String())
		}
	}
}

func caseUIRejectsForeignHost(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	handler := uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t))
	for _, host := range []string{"evil.example:7470", "127.0.0.1:8080", "", "127.0.0.1:7470", "localhost:7470"} {
		for _, tc := range []struct {
			method, path string
			code         int
			body         string
		}{
			{"GET", "/", http.StatusOK, consoleIndex(t, dir)},
			{"GET", "/run", http.StatusOK, "stopped"},
			{"POST", "/status", http.StatusMethodNotAllowed, "GET only\n"},
			{"GET", "/nope", http.StatusNotFound, "404 page not found\n"},
			{"GET", "/log/g/t?attempt=0", http.StatusBadRequest, "attempt must be a positive integer\n"},
		} {
			t.Run(host+"/"+tc.method+tc.path, func(t *testing.T) {
				req := httptest.NewRequest(tc.method, "http://127.0.0.1:7470"+tc.path, nil)
				req.Host = host
				resp := httptest.NewRecorder()
				handler.ServeHTTP(resp, req)
				code, body := tc.code, tc.body
				if host != "127.0.0.1:7470" && host != "localhost:7470" {
					code, body = http.StatusForbidden, "forbidden host\n"
				}
				if resp.Code != code || resp.Body.String() != body {
					t.Fatalf("response: %d %q; want %d %q", resp.Code, resp.Body.String(), code, body)
				}
				if got := resp.Header().Get("Cache-Control"); got != "no-store" {
					t.Fatalf("Cache-Control = %q; want no-store", got)
				}
			})
		}
	}
	for _, tc := range []struct {
		host, funnel string
		code         int
		body         string
	}{
		{"pc.tailnet.ts.net", "", http.StatusOK, consoleIndex(t, dir)},
		{"pc.tailnet.ts.net:7470", "", http.StatusForbidden, "forbidden host\n"},
		{"localhost:7470", "?1", http.StatusForbidden, "forbidden host\n"},
	} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:7470/", nil)
		req.Host = tc.host
		if tc.funnel != "" {
			req.Header.Set("Tailscale-Funnel-Request", tc.funnel)
		}
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != tc.code || resp.Body.String() != tc.body {
			t.Fatalf("Host %q Funnel %q: %d %q; want %d %q", tc.host, tc.funnel, resp.Code, resp.Body.String(), tc.code, tc.body)
		}
	}
}

func caseUIRejectsForeignOrigin(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	for _, origin := range []string{"absent", "http://127.0.0.1:18321", "http://localhost:18321", "http://evil.example:18321", "null", "", "https://localhost:18321", "http://localhost:7470", "http://localhost:18321/"} {
		t.Run(origin, func(t *testing.T) {
			req := httptest.NewRequest("POST", "http://localhost:18321/goal/close", strings.NewReader("goal=g&reason=local"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if origin != "absent" {
				req.Header.Set("Origin", origin)
			}
			resp := httptest.NewRecorder()
			uiHandler(s, dir, "127.0.0.1:18321", testWakeAddress(t)).ServeHTTP(resp, req)
			code := 403
			if origin == "absent" || origin == "http://127.0.0.1:18321" || origin == "http://localhost:18321" {
				code = 200
			}
			if resp.Code != code {
				t.Fatalf("Origin %q: %d %q; want %d", origin, resp.Code, resp.Body.String(), code)
			}
		})
	}
	handler := uiHandler(s, dir, "127.0.0.1:18321", testWakeAddress(t))
	for _, tc := range []struct {
		origin string
		code   int
	}{
		{"https://pc.tailnet.ts.net", 200},
		{"http://pc.tailnet.ts.net", 403},
	} {
		req := httptest.NewRequest("POST", "http://pc.tailnet.ts.net/goal/close", strings.NewReader("goal=g&reason=local"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", tc.origin)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != tc.code {
			t.Fatalf("Origin %q: %d %q; want %d", tc.origin, resp.Code, resp.Body.String(), tc.code)
		}
	}
}

func caseUIWriteNeedsPost(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	for _, path := range []string{"/task/answer", "/task/tell", "/task/retry", "/goal/close", "/goal/revert"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:7470"+path, nil)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != 405 || resp.Header().Get("Allow") != "POST" {
			t.Fatalf("GET %s: %d %v", path, resp.Code, resp.Header())
		}
	}
	for _, path := range []string{"/status", "/usage", "/nope"} {
		req := httptest.NewRequest("POST", "http://127.0.0.1:7470"+path, nil)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != 405 || resp.Header().Get("Allow") != "GET" {
			t.Fatalf("POST %s: %d %v", path, resp.Code, resp.Header())
		}
	}
}

func checkUIPostMatchesCLI(t *testing.T, tc uiPostCase) {
	dir, s := uiPostStore(t, tc.state)
	cliDir, cliStore := uiPostStore(t, tc.state)
	path, args := "/task/"+tc.action, []string{"task", tc.action, tc.target}
	form := url.Values{"task": {tc.target}}
	want := "ok"
	switch tc.action {
	case "answer", "tell":
		form.Set("text", tc.text)
		args = append(args, tc.text)
	case "close":
		path, args = "/goal/close", []string{"goal", "close", tc.target, tc.text}
		form = url.Values{"goal": {tc.target}, "reason": {tc.text}}
		want = "closed 1 tasks"
	}
	code, out, stderr := invoke(t, cliDir, args...)
	if tc.status != 200 {
		var entry struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(stderr), &entry); err != nil || entry.Error == "" || code == 0 {
			t.Fatalf("CLI error: %d %q %v", code, stderr, err)
		}
		want = entry.Error + "\n"
	} else if code != 0 || stderr != "" || tc.action == "close" && out != "Closed 1 tasks\n" {
		t.Fatalf("CLI result: %d %q %q", code, out, stderr)
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:7470"+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp := httptest.NewRecorder()
	uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
	if resp.Code != tc.status || resp.Body.String() != want || resp.Header().Get("Content-Type") != "text/plain; charset=utf-8" || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("POST result: %d %q %v; want %d %q", resp.Code, resp.Body.String(), resp.Header(), tc.status, want)
	}
	checkUIWrites(t, s, cliStore)
}

func checkUIWrites(t *testing.T, s, cli *store.Store) {
	ctx := context.Background()
	got, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	want, err := cli.Tasks(ctx, "g")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("tasks differ: %+v != %+v (%v)", got, want, err)
	}
	gotEvents, err := s.Events(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	wantEvents, err := cli.Events(ctx, 1)
	if err != nil || len(gotEvents) != len(wantEvents) {
		t.Fatalf("events differ: %+v != %+v (%v)", gotEvents, wantEvents, err)
	}
	for i, event := range gotEvents {
		if event.Kind != wantEvents[i].Kind || event.Payload != wantEvents[i].Payload || !strings.Contains(event.Payload, `"by":"human"`) {
			t.Fatalf("note differs: %+v != %+v", event, wantEvents[i])
		}
	}
}

func uiPostStore(t *testing.T, state string) (string, *store.Store) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	stage := "implement"
	if state == "question-no-run" {
		stage = "review"
	}
	id := seedRun(t, s, stage, 1)
	if state != "ready" {
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	}
	if state == "blocked" || strings.HasPrefix(state, "question") {
		failure := graph.GateFailed
		if strings.HasPrefix(state, "question") {
			failure = graph.NeedsInput
		}
		if err := s.FinishRun(context.Background(), id, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: failure, Question: "Choose?", MaxAttempts: 1})
	}
	return dir, s
}

type uiPostCase struct {
	action, state, target, text string
	status                      int
}

func caseGoalRevertButton(t *testing.T) {
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "goal_revert_test.mjs"), `
import assert from 'node:assert/strict';
import {boot,run,flush,$,document,goals,apiOverrides,writes} from './console_dom_fixture.mjs';
boot('http://fixture.invalid/task/g/t?source=B&from=tasks&project=A');await flush();
await run("detailTab('goal')");await flush();
assert.equal(document.querySelector('[data-action="goal-revert"]'),null);
goals[1].status='done';await run('loadGoal(true)');await flush();
const button=()=>document.querySelector('[data-action="goal-revert"]');
assert.ok(button());assert.equal(button().dataset.source,'B');assert.equal(button().dataset.goal,'g');
button().click();await flush();assert.ok($('goal-revert-confirm').open);
$('goal-revert-confirm').querySelector('[data-action="goal-revert-cancel"]').click();await flush();
assert.equal(writes.length,0);assert.equal($('goal-revert-confirm'),null);
button().click();await flush();
apiOverrides.set('/goal/revert?project=B','BE-9\n');
$('goal-revert-confirm').querySelector('[data-action="goal-revert-ok"]').click();await flush();
assert.equal(writes.length,1);assert.equal(writes[0].url.pathname,'/goal/revert');
assert.equal(writes[0].url.search,'?project=B');
assert.equal(writes[0].options.headers['Content-Type'],'application/x-www-form-urlencoded');
assert.equal(String(writes[0].options.body),'goal=g');
assert.match($('toasts').textContent,/BE-9/);
console.log('PASS done-only revert button, confirmation cancellation, form target source, result toast');
`)
	runConsoleBrowser(t, dir, "goal_revert_test.mjs")
}
