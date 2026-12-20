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
		if a.Account != "openai" {
			continue
		}
		if a.State != nil {
			t.Fatal("account exposed stored state")
		}
		if reason == "" {
			if a.Rejection != nil || strings.Contains(string(out), "거부됨") {
				t.Fatalf("stale rejection: %+v, %s", a.Rejection, out)
			}
		} else if a.Rejection == nil || a.Rejection.Status != 401 || a.Rejection.Reason != reason || !strings.Contains(string(out), reason) || !strings.Contains(string(out), "theora login openai") {
			t.Fatalf("missing current rejection: %+v, %s", a.Rejection, out)
		}
		return
	}
	t.Fatal("missing account")
}

// Behaviors H7 and H8: a rejected account keeps its reason while it is unchanged, the
// next account serves requests, and replacing the rejected key lets that account
// complete a Task and removes its saved rejection.
func TestSRTConsoleProviderNewCredential(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	j := consoleNewJob(t)
	const reason = "expired credential"
	if err := runTaskCLI(t, j.home, j.profile, j.id, func(*http.Request, codex.Request) (codex.Response, error) {
		return codex.Response{}, &testdir.HTTPError{Status: 401, Body: reason}
	}); err == nil {
		t.Fatal("Task continued after its only account was rejected")
	}
	c := startConsole(t, j.home, j.profile, "")
	checkRejection(t, j, c, reason)
	type decision struct{ Kind, Actor, Reason, Situation string }
	var d struct{ Decisions []decision }
	c.get("/api/tasks/"+j.id, &d)
	if !slices.ContainsFunc(d.Decisions, func(choice decision) bool {
		return choice.Kind == "stop" && strings.Contains(choice.Reason, "다시 로그인") && choice.Actor == "provider" && choice.Situation == reason
	}) {
		t.Fatalf("missing stop explanation: %+v", d.Decisions)
	}
	runWith := func(key string) {
		t.Helper()
		next := consoleAddJob(t, j.home, j.profile, j.repo)
		var used atomic.Bool
		answer := next.answer()
		if err := runTaskCLI(t, j.home, j.profile, next.id, func(r *http.Request, req codex.Request) (codex.Response, error) {
			if r.Header.Get("Authorization") != "Bearer "+key {
				t.Errorf("Task used %q, want %s", r.Header.Get("Authorization"), key)
			}
			used.Store(true)
			return answer(r, req)
		}); err != nil || !used.Load() {
			t.Fatalf("%s: used %v, error %v", key, used.Load(), err)
		}
	}
	testdir.Write(t, filepath.Join(j.profile, ".theora", "secrets", "openai-auth-2.json"), `{"provider":"openai","api_key":"second-key"}`)
	runWith("second-key")
	checkRejection(t, j, c, reason)
	path := filepath.Join(j.profile, ".theora", "secrets", "openai-auth.json")
	testdir.Write(t, path, `{"provider":"openai","api_key":"updated-key"}`)
	runWith("updated-key")
	// Returning to the original revision exposes any rejection that was merely hidden.
	testdir.Write(t, path, `{"provider":"openai","api_key":"fixture"}`)
	checkRejection(t, j, c, "")
	testdir.Write(t, path, `{"provider":"openai","api_key":"updated-key"}`)
	checkRejection(t, j, c, "")
}

func checkUnlistedModel(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	roles := allRoles(modelTarget("openai", "chat"))
	unlisted := config.Target{Provider: "openai", Model: "unlisted", Effort: "low"}
	roles.Implementer = append([]config.Target{unlisted}, roles.Implementer...)
	roles.Reviewer = append([]config.Target{unlisted}, roles.Reviewer...)
	writeSettings(t, j.home, roles)
	var catalog atomic.Int32
	reply := testdir.ModelHandler(t, j.answer())
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "api.openai.com/v1/models":
			catalog.Add(1)
			io.WriteString(w, `{"models":[{"slug":"chat","context_window":100000}]}`)
		default:
			reply(w, r)
		}
	})
	if err := taskRunnerWithServer(t, j.home, j.profile, j.id, server)(t.Context()); err != nil {
		t.Fatal(err)
	}
	if catalog.Load() != 1 {
		t.Fatalf("catalog %d", catalog.Load())
	}
	c := startConsole(t, j.home, j.profile, "")
	var d struct {
		Switches []struct{ Summary string } `json:"provider_switches"`
	}
	c.get("/api/tasks/"+j.id, &d)
	for _, role := range []string{"implementer", "reviewer"} {
		want := "openai/unlisted · 건너뜀 · roles." + role + ": 목록에 없음 → openai/"
		if !slices.ContainsFunc(d.Switches, func(s struct{ Summary string }) bool { return strings.Contains(s.Summary, want) }) {
			t.Fatalf("missing %s in %+v", want, d.Switches)
		}
	}
}

// A call moves past a limited account and past a target its model's list refuses, and the
// Task detail says why for each.
func TestConsoleProviderSwitch(t *testing.T) {
	t.Parallel()
	t.Run("unlisted model across roles", checkUnlistedModel)
	j := consoleNewJob(t)
	testdir.Write(t, filepath.Join(j.profile, ".theora", "secrets", "openai-auth-2.json"), `{"provider":"openai","api_key":"second-key"}`)
	// A settings file written by hand: the list says nothing about this model's effort, so it needs one.
	roles := allRoles(modelTarget("openai", "chat"))
	roles.Implementer = append([]config.Target{
		{Provider: "openai", Model: "unwritten", ContextWindow: 100000},
		{Provider: "openai", Model: "unlisted", Effort: "low"},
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
		Switches []struct {
			Summary  string
			Accounts []string `json:"attempt_accounts"`
		} `json:"provider_switches"`
	}
	c.get("/api/tasks/"+j.id, &d)
	skip := "openai/unwritten · 건너뜀 · roles.implementer: 목록이 effort를 알려 주지 않아 effort를 적어야 합니다 → openai/unlisted · 건너뜀 · roles.implementer: 목록 조회 실패 → openai/author"
	if len(d.Switches) != 2 || strings.Join(d.Switches[0].Accounts, ",") != "openai" || strings.Join(d.Switches[1].Accounts, ",") != "," || !strings.Contains(d.Switches[0].Summary, "계정 한도") || d.Switches[1].Summary != skip {
		t.Fatalf("account switch and skipped target in progress: %+v", d.Switches)
	}
	events := c.events(t.Context(), "0")
	for {
		e := events.next(t, "provider response")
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
