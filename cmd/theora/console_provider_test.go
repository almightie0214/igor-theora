package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior H8: an unchanged rejected account keeps its reason and the next account serves requests.
func TestSRTConsoleProviderStop(t *testing.T) {
	testdir.SRT(t)
	j := consoleNewJob(t)
	const body = "credentials expired"
	err := runTaskCLI(t, j.home, j.profile, j.id, func(*http.Request, codex.Request) (codex.Response, error) {
		return codex.Response{}, &testdir.HTTPError{Status: http.StatusUnauthorized, Body: body}
	})
	if err == nil {
		t.Fatal("Task continued after its only account was rejected")
	}
	c := startConsole(t, j.home, j.profile, "")
	checkRejection(t, j, c, body)
	testdir.Write(t, filepath.Join(j.profile, ".theora", "secrets", "codex-auth-2.json"), `{"provider":"codex","api_key":"second-key"}`)
	next := consoleAddJob(t, j.home, j.profile, j.repo)
	var used atomic.Bool
	answer := next.answer()
	if err := runTaskCLI(t, j.home, j.profile, next.id, func(r *http.Request, req codex.Request) (codex.Response, error) {
		if r.Header.Get("Authorization") != "Bearer second-key" {
			t.Error("called the rejected account")
		}
		used.Store(true)
		return answer(r, req)
	}); err != nil || !used.Load() {
		t.Fatalf("next account: used %v, error %v", used.Load(), err)
	}
	var d struct {
		Decisions []struct {
			Kind, Reason string
			Raw          string `json:"provider_detail"`
		}
	}
	c.get("/api/tasks/"+j.id, &d)
	for _, choice := range d.Decisions {
		if choice.Kind == "stop" && strings.Contains(choice.Reason, "다시 로그인") && choice.Raw == body {
			return
		}
	}
	t.Fatalf("missing stop explanation: %+v", d.Decisions)
}

func checkRejection(t *testing.T, j *consoleJob, c *testConsole, reason string) {
	t.Helper()
	var result struct {
		Accounts []struct {
			Account   string
			State     json.RawMessage
			Rejection *struct {
				Status int
				Reason string
			}
		}
	}
	c.get("/api/accounts", &result)
	out, err := childCLI(t, j.home, j.profile, "", "status").CombinedOutput()
	if err != nil {
		t.Fatalf("status: %v: %s", err, out)
	}
	for _, a := range result.Accounts {
		if a.Account != "codex" {
			continue
		}
		if a.State != nil {
			t.Fatal("account exposed stored state")
		}
		if reason == "" {
			if a.Rejection != nil || strings.Contains(string(out), "거부됨") {
				t.Fatalf("stale rejection: %+v, %s", a.Rejection, out)
			}
		} else if a.Rejection == nil || a.Rejection.Status != 401 || a.Rejection.Reason != reason || !strings.Contains(string(out), reason) || !strings.Contains(string(out), "theora login codex") {
			t.Fatalf("missing current rejection: %+v, %s", a.Rejection, out)
		}
		return
	}
	t.Fatal("missing account")
}

// Behavior H7: replacing the rejected key lets the account complete a Task and removes its saved rejection.
func TestSRTConsoleProviderNewCredential(t *testing.T) {
	testdir.SRT(t)
	j := consoleNewJob(t)
	const reason = "expired credential"
	if err := runTaskCLI(t, j.home, j.profile, j.id, func(*http.Request, codex.Request) (codex.Response, error) {
		return codex.Response{}, &testdir.HTTPError{Status: 401, Body: reason}
	}); err == nil {
		t.Fatal("expected rejection")
	}
	c := startConsole(t, j.home, j.profile, "")
	checkRejection(t, j, c, reason)
	path := filepath.Join(j.profile, ".theora", "secrets", "codex-auth.json")
	testdir.Write(t, path, `{"provider":"codex","api_key":"updated-key"}`)
	next := consoleAddJob(t, j.home, j.profile, j.repo)
	var used atomic.Bool
	answer := next.answer()
	if err := runTaskCLI(t, j.home, j.profile, next.id, func(r *http.Request, req codex.Request) (codex.Response, error) {
		if r.Header.Get("Authorization") != "Bearer updated-key" {
			t.Error("did not use updated key")
		}
		used.Store(true)
		return answer(r, req)
	}); err != nil || !used.Load() {
		t.Fatalf("updated key: used %v, error %v", used.Load(), err)
	}
	// Returning to the original revision exposes any rejection that was merely hidden.
	testdir.Write(t, path, `{"provider":"codex","api_key":"fixture"}`)
	checkRejection(t, j, c, "")
	testdir.Write(t, path, `{"provider":"codex","api_key":"updated-key"}`)
	checkRejection(t, j, c, "")
}

func checkRegistryFallback(t *testing.T) {
	j := consoleNewJob(t)
	dir := filepath.Join(j.profile, ".theora", "secrets")
	for _, suffix := range []string{"", "-2"} {
		testdir.WriteJSON(t, filepath.Join(dir, "codex-auth"+suffix+".json"), accountOAuth("codex"))
	}
	testdir.Write(t, filepath.Join(dir, "coral-auth.json"), `{"provider":"coral","api_key":"working-key"}`)
	roles := allRoles(modelTarget("coral", "chat"))
	roles.Implementer = append([]config.Target{
		{Provider: "codex", Model: "unlisted", Effort: "low"},
		modelTarget("codex", "second"),
	}, roles.Implementer...)
	writeSettings(t, j.home, roles)
	var queries atomic.Int32
	reply := testdir.ModelHandler(t, j.answer())
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "registry.npmjs.org" && r.URL.Path == "/@openai/codex/latest" {
			queries.Add(1)
			http.Error(w, "offline", 503)
			return
		}
		if r.Host != "inference.coralbricks.ai" {
			t.Errorf("unexpected provider %s", r.Host)
		}
		reply(w, r)
	})
	client, err := testdir.ModelClient(server)
	if err != nil {
		t.Fatal(err)
	}
	if err := taskRunnerWithClient(t, j.home, j.profile, j.id, client)(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, j.home, j.profile, "")
	var d struct {
		Switches []struct{ Summary string } `json:"provider_switches"`
	}
	c.get("/api/tasks/"+j.id, &d)
	if queries.Load() != 1 || len(d.Switches) != 1 || d.Switches[0].Summary != "codex/unlisted · 클라이언트 버전 조회 실패 → coral/author" {
		t.Fatalf("registry requests %d, switches %+v", queries.Load(), d.Switches)
	}
	for e := range c.events(t.Context(), "0") {
		if e.Kind == "ready" {
			break
		}
		if e.Kind == "model_response" && strings.Contains(e.Data, "registry.npmjs.org") && strings.Contains(e.Data, "503") {
			return
		}
	}
	t.Fatal("missing registry error on the successful response")
}

func checkUnlistedModel(t *testing.T) {
	j := consoleNewJob(t)
	testdir.WriteJSON(t, filepath.Join(j.profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	roles := allRoles(modelTarget("codex", "chat"))
	unlisted := config.Target{Provider: "codex", Model: "unlisted", Effort: "low"}
	roles.Implementer = append([]config.Target{unlisted}, roles.Implementer...)
	roles.Reviewer = append([]config.Target{unlisted}, roles.Reviewer...)
	writeSettings(t, j.home, roles)
	var registry, catalog atomic.Int32
	reply := testdir.ModelHandler(t, j.answer())
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "registry.npmjs.org/@openai/codex/latest":
			registry.Add(1)
			io.WriteString(w, `{"version":"1.8.42"}`)
		case "chatgpt.com/backend-api/codex/models":
			catalog.Add(1)
			io.WriteString(w, `{"models":[{"slug":"chat","context_window":100000}]}`)
		default:
			reply(w, r)
		}
	})
	client, err := testdir.ModelClient(server)
	if err != nil {
		t.Fatal(err)
	}
	if err := taskRunnerWithClient(t, j.home, j.profile, j.id, client)(t.Context()); err != nil {
		t.Fatal(err)
	}
	if registry.Load() != 1 || catalog.Load() != 1 {
		t.Fatalf("registry %d, catalog %d", registry.Load(), catalog.Load())
	}
	c := startConsole(t, j.home, j.profile, "")
	var d struct {
		Switches []struct{ Summary string } `json:"provider_switches"`
	}
	c.get("/api/tasks/"+j.id, &d)
	for _, role := range []string{"implementer", "reviewer"} {
		want := "codex/unlisted · 건너뜀 · roles." + role + ": 목록에 없음 → codex/"
		if !slices.ContainsFunc(d.Switches, func(s struct{ Summary string }) bool { return strings.Contains(s.Summary, want) }) {
			t.Fatalf("missing %s in %+v", want, d.Switches)
		}
	}
}

// A call moves past a limited account and past a target its model's list refuses, and the
// Task detail says why for each.
func TestConsoleProviderSwitch(t *testing.T) {
	t.Parallel()
	t.Run("registry failure switches provider", checkRegistryFallback)
	t.Run("unlisted model across roles", checkUnlistedModel)
	j := consoleNewJob(t)
	testdir.Write(t, filepath.Join(j.profile, ".theora", "secrets", "codex-auth-2.json"), `{"provider":"codex","api_key":"second-key"}`)
	// A settings file written by hand: the list says nothing about this model's effort, so it needs one.
	roles := allRoles(modelTarget("codex", "chat"))
	roles.Implementer = append([]config.Target{
		{Provider: "codex", Model: "unwritten", ContextWindow: 100000},
		{Provider: "codex", Model: "unlisted", Effort: "low"},
	}, roles.Implementer...)
	writeSettings(t, j.home, roles)
	answers := j.answers()
	plan := answers["planner"]
	answers["planner"] = testdir.Steps(func(r *http.Request, _ codex.Request) (codex.Response, error) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("first attempt used the wrong account")
		}
		return codex.Response{}, &testdir.HTTPError{Status: 429, Body: "{\"error\":{\"type\":\"usage_limit_reached\"}}"}
	}, func(r *http.Request, req codex.Request) (codex.Response, error) {
		if r.Header.Get("Authorization") != "Bearer second-key" {
			t.Error("second attempt used the wrong account")
		}
		return plan(r, req)
	})
	run := taskRunner(t, j.home, j.profile, j.id, testdir.ByModel(answers))
	if err := run(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, j.home, j.profile, "")
	var d struct {
		Switches []struct{ Summary string } `json:"provider_switches"`
	}
	c.get("/api/tasks/"+j.id, &d)
	skip := "codex/unwritten · 건너뜀 · roles.implementer: 목록이 effort를 알려 주지 않아 effort를 적어야 합니다 → codex/unlisted · 건너뜀 · roles.implementer: 목록 조회 실패 → codex/author"
	if len(d.Switches) != 2 || !strings.Contains(d.Switches[0].Summary, "계정 한도") || d.Switches[1].Summary != skip {
		t.Fatalf("account switch and skipped target in progress: %+v", d.Switches)
	}
	for e := range c.events(t.Context(), "0") {
		if e.Kind == "ready" {
			break
		}
		if e.Kind != "model_response" {
			continue
		}
		var event struct {
			Data struct {
				Status string
				Tried  []struct {
					Kind string `json:"error_kind"`
					Raw  string
				}
			}
		}
		if err := json.Unmarshal([]byte(e.Data), &event); err != nil {
			t.Fatal(err)
		}
		if event.Data.Status == "completed" && len(event.Data.Tried) == 1 && event.Data.Tried[0].Kind == "quota" && strings.Contains(event.Data.Tried[0].Raw, "usage_limit_reached") {
			return
		}
	}
	t.Fatal("missing structured response after account switch")
}
