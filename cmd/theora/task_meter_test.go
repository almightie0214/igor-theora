package main_test

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestTaskProviderCost(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{"hive", "vertex", "gemini", "custom:local"} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			home, profile := configuredHome(t)
			settings := map[string]any{
				"roles":         allRoles(modelTarget(provider, "chat")),
				"task_defaults": map[string]string{"max_cost_usd": "0.000010"},
				"prices":        map[string]any{provider + "/planner": map[string]string{"date": "2026-12-20", "input": "1", "cached_input": "0.5", "cache_write": "3", "output": "2"}},
			}
			testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), settings)
			if provider == "custom:local" {
				c := startConsole(t, home, profile, "")
				c.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{{ID: provider, BaseURL: "http://localhost:8080/v1", Format: "chat_completions"}}}, 200)
				c.call("POST", "/api/accounts", map[string]string{"provider": provider}, 200)
				c.stop()
			} else {
				key := filepath.Join(profile, ".theora", "secrets", provider+"-auth.json")
				if provider == "vertex" {
					testdir.WriteJSON(t, key, accountVertexCredential(t))
				} else {
					testdir.WriteJSON(t, key, map[string]string{"provider": provider, "api_key": "fake-key"})
				}
			}
			j := consoleAddJob(t, home, profile, projectRepo(t))
			server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Host == "oauth2.googleapis.com" {
					io.WriteString(w, `{"access_token":"fixture-vertex","expires_in":3600,"token_type":"Bearer"}`)
					return
				}
				if r.Method != "POST" {
					w.WriteHeader(404)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if provider == "custom:local" && (r.Host+r.URL.Path != "localhost:8080/v1/chat/completions" || r.Header.Get("Authorization") != "") {
					t.Error("wrong custom role endpoint or auth")
				}
				if provider == "hive" || provider == "custom:local" {
					io.WriteString(w, "data: "+`{"choices":[{"index":0,"delta":{"content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":4}}}`+"\n\ndata: [DONE]\n\n")
				} else {
					io.WriteString(w, "data: "+`{"candidates":[{"content":{"role":"model","parts":[{"text":"OK"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":2,"thoughtsTokenCount":1,"cachedContentTokenCount":4}}`+"\n\n")
				}
			})
			if err := taskRunnerWithServer(t, home, profile, j.id, server)(t.Context()); err != nil {
				t.Fatal(err)
			}
			c := startConsole(t, home, profile, "")
			var v struct {
				Summary store.TaskSummary
				Meter   struct {
					Cost   string `json:"cost_usd"`
					Tokens int
				}
			}
			c.get("/api/tasks/"+j.id, &v)
			if v.Summary.Reason != "cost_limit" || v.Meter.Tokens == 0 || v.Meter.Tokens%9 != 0 || v.Meter.Cost != fmt.Sprintf("%.12f", float64(v.Meter.Tokens/9)*0.000014) {
				t.Fatal(v)
			}
		})
	}
}

func TestTaskUsageWriteFailure(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	c := startConsole(t, j.home, j.profile, "")
	c.waitCleanup()
	path := "/api/tasks/" + j.id
	c.call("POST", path+"/limits", map[string]int{"max_tokens": 20}, 200)
	db := policyDB(t, j.home)
	if _, err := db.Exec(`CREATE TRIGGER block_usage BEFORE INSERT ON usage WHEN new.input=13 BEGIN SELECT RAISE(ABORT,'usage blocked'); END`); err != nil {
		t.Fatal(err)
	}
	j.plan = []codex.Item{testdir.Call("spawn", "description", "another piece")}
	answers := j.answers()
	both := make(chan struct{})
	var requests atomic.Int32
	answers["author"] = func(r *http.Request, q codex.Request) (codex.Response, error) {
		index := requests.Add(1)
		if index == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(20 * time.Second):
			t.Error("concurrent requests missing")
		}
		res := testdir.Reply(testdir.Call("report", "status", "done", "summary", "done"))
		res.Usage.Input = 11 + int(index)*2
		return res, nil
	}
	if err := taskRunner(t, j.home, j.profile, j.id, testdir.ByModel(answers))(t.Context()); err == nil || !strings.Contains(err.Error(), "usage blocked") {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TRIGGER block_usage"); err != nil {
		t.Fatal(err)
	}
	var view store.ConsoleDetail
	c.get(path, &view)
	if view.Summary.Usage.Input != 15 || view.Summary.Reason != "usage_pending" {
		t.Fatal(view.Summary, string(view.Meter))
	}
	if err := taskRunner(t, j.home, j.profile, j.id, testdir.ByModel(answers))(t.Context()); err == nil {
		t.Fatal("exceeded budget")
	}
	c.get(path, &view)
	if requests.Load() != 2 || view.Summary.Usage.Input != 28 || view.Summary.Reason != "token_limit" {
		t.Fatal(view.Summary, string(view.Meter))
	}
}

func TestTaskMissingUsageInterruptedStop(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	c := startConsole(t, j.home, j.profile, "")
	c.waitCleanup()
	path := "/api/tasks/" + j.id
	c.call("POST", path+"/limits", map[string]int{"max_tokens": 20}, 200)
	db := policyDB(t, j.home)
	// Interrupt the normal stop transaction after the missing response.
	if _, err := db.Exec(`CREATE TRIGGER interrupt_stop BEFORE UPDATE OF stage_name ON tasks WHEN old.end_reason='usage_unknown' BEGIN SELECT RAISE(ABORT,'interrupted stop'); END`); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(404)
			return
		}
		if accountProbe(t, w, r, "openai") {
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: "+`{"type":"response.completed","response":{}}`+"\n\n")
	})
	run := taskRunnerWithServer(t, j.home, j.profile, j.id, server)
	if err := run(t.Context()); err == nil || !strings.Contains(err.Error(), "interrupted stop") {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TRIGGER interrupt_stop"); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context()); err == nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
	var view store.ConsoleDetail
	c.get(path, &view)
	if view.Summary.Reason != "usage_unknown" {
		t.Fatal(view.Summary)
	}
}

func TestSRTNetworkUsageAfterLimit(t *testing.T) {
	t.Parallel()
	for _, target := range []config.Target{jevTarget, {Provider: "google", Model: "gemini-decision-1"}} {
		t.Run(target.Provider, func(t *testing.T) {
			t.Parallel()
			testdir.SRT(t)
			checkDecisionAfterLimit(t, target)
		})
	}
}

func checkDecisionAfterLimit(t *testing.T, target config.Target) {
	j, _, proxy := networkJob(t)
	roles := allRoles(modelTarget("openai", "chat"))
	roles.Judge = []config.Target{target}
	writeSettings(t, j.home, roles)
	testdir.WriteJSON(t, filepath.Join(j.profile, ".theora", "secrets", target.Provider+"-auth.json"), map[string]string{"provider": target.Provider, "api_key": "fixture"})
	c := startConsole(t, j.home, j.profile, "")
	path := "/api/tasks/" + j.id
	c.waitCleanup()
	c.call("POST", path+"/limits", map[string]int{"max_tokens": 10}, 200)
	j.plan = []codex.Item{testdir.Call("spawn", "description", "run the network command")}
	answers := j.answers()
	judging := make(chan struct{})
	reply := make(chan struct{})
	var authors, checks atomic.Int32
	answers["author"] = func(r *http.Request, _ codex.Request) (codex.Response, error) {
		if authors.Add(1) == 1 {
			return testdir.CallReply("shell", "command", networkCommand), nil
		}
		select {
		case <-judging:
		case <-time.After(20 * time.Second):
			t.Error("no network decision")
		}
		res := j.workReply()
		res.Usage.Input = 11
		return res, nil
	}
	chat := testdir.ModelHandler(t, testdir.ByModel(answers))
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "api.openai.com" {
			chat(w, r)
			return
		}
		if checks.Add(1) == 1 {
			close(judging)
		}
		select {
		case <-reply:
		case <-r.Context().Done():
			t.Error("decision canceled")
			return
		case <-time.After(30 * time.Second):
			t.Error("limit not reached")
			return
		}
		if target.Provider == "google" {
			io.WriteString(w, `{"answers":{"q0":{"noul":0.01},"q1":{"noul":0.01}},"usage":{"total_input_tokens":13}}`)
		} else {
			io.WriteString(w, `{"answers":{"needed":{"noul":0.01},"carries_data":{"noul":0.01}},"usage":{"input_tokens":12,"output_tokens":1}}`)
		}
	})
	cmd := childCLI(t, j.home, j.profile, server, "run", j.id)
	cmd.Env = append(cmd.Env, proxy...)
	var log strings.Builder
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var view store.ConsoleDetail
	c.waitResult("parallel response", func() bool {
		c.get(path, &view)
		return view.Summary.Usage.Input >= 11 || view.Summary.Status == "stopped"
	})
	var live struct {
		Meter struct {
			Elapsed int64  `json:"elapsed_ns"`
			Sampled string `json:"sampled_at"`
		}
	}
	c.get(path, &live)
	c.call("POST", path+"/limits", map[string]int{"max_tokens": 100}, 409)
	close(reply)
	if live.Meter.Elapsed <= 0 || live.Meter.Sampled == "" {
		t.Errorf("missing current interval: %+v", live)
	}
	err := cmd.Wait()
	c.get(path, &view)
	if err != nil || view.Summary.Reason != "token_limit" || checks.Load() != 1 || view.Summary.Usage.Input+view.Summary.Usage.Output != 24 {
		t.Fatalf("%v %+v %d %s", err, view.Summary, checks.Load(), log.String())
	}
}
