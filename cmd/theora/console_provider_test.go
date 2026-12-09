package main_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestConsoleProviderStop(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	const body = "credentials expired"
	run := taskRunner(t, j.home, j.profile, j.id, func(*http.Request, codex.Request) (codex.Response, error) {
		return codex.Response{}, &testdir.HTTPError{Status: http.StatusUnauthorized, Body: body}
	})
	if err := run(t.Context()); err == nil {
		t.Fatal("Task continued after its only account was rejected")
	}
	c := startConsole(t, j.home, j.profile, "")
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

func TestConsoleProviderSwitch(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	testdir.Write(t, filepath.Join(j.profile, ".theora", "secrets", "codex-auth-2.json"), `{"provider":"codex","api_key":"second-key"}`)
	run := taskRunner(t, j.home, j.profile, j.id, func(r *http.Request, req codex.Request) (codex.Response, error) {
		if testdir.HasTool(req, "spawn") && r.Header.Get("Authorization") != "Bearer second-key" {
			return codex.Response{}, &testdir.HTTPError{Status: 429, Body: `{"error":{"type":"usage_limit_reached"}}`}
		}
		return j.answer(r, req)
	})
	if err := run(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, j.home, j.profile, "")
	var d struct {
		Switches []struct{ Summary string } `json:"provider_switches"`
	}
	c.get("/api/tasks/"+j.id, &d)
	if len(d.Switches) != 1 || !strings.Contains(d.Switches[0].Summary, "계정 한도") {
		t.Fatalf("account switch in progress: %+v", d.Switches)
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
