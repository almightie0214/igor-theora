package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestProviderNameReachesEveryRequest(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"codex", "claude", "xai"} {
		t.Run(name, func(t *testing.T) {
			s, p := testSpec(t, response(call("read_file", `{"path":"missing.txt"}`)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			s.ProviderName = name
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			if len(p.requests) != 2 {
				t.Fatalf("requests = %d; want 2", len(p.requests))
			}
			for _, req := range p.requests {
				if req.Provider != name {
					t.Fatalf("Request.Provider = %q; want %q", req.Provider, name)
				}
			}
		})
	}
}

func TestTerminalConversationCanStartNextRound(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`), call("write_file", `{"path":"ignored","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
		t.Fatal("later tool executed")
	}
	p := &queuedProvider{responses: []codex.Response{response(call("submit", `{"summary":"done again","tests_run":[]}`))}}
	s.Provider = p
	s.Prior = &r.Conversation
	s.RoundMessage = BuildRoundMessage(2, "gate failed", nil)
	_, err = Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	assertAnsweredCalls(t, p.requests[0].Items)
}

func TestIncompleteConversationDropsUnexecutedCalls(t *testing.T) {
	t.Parallel()
	partial := response(call("write_file", `{"path":"ignored","content":"bad"}`), codex.Item{Kind: "message", Role: "assistant", Text: "partial answer"})
	partial.Status = "incomplete"
	s, p := testSpec(t, partial, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	_, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	assertAnsweredCalls(t, p.requests[1].Items)
	for _, item := range p.requests[1].Items {
		if item.Text == "partial answer" {
			t.Fatal("partial answer retained")
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
		t.Fatal("incomplete tool executed")
	}
}

func assertAnsweredCalls(t *testing.T, items []codex.Item) {
	counts := make(map[string]int)
	for _, item := range items {
		if item.Kind == "function_call" {
			counts[item.CallID]++
		}
		if item.Kind == "function_call_output" {
			counts[item.CallID]--
		}
	}
	for id, count := range counts {
		if count != 0 {
			t.Fatalf("call %s has %d unanswered invocations", id, count)
		}
	}
}

func TestRoundGateHeadingsDoNotCreateFindings(t *testing.T) {
	t.Parallel()
	for _, findings := range [][]Finding{nil, {{Summary: "real finding"}}} {
		round := BuildRoundMessage(2, "compiler says:\n# Findings\n42. not a review finding", findings)
		indices := roundFindings(round)
		if len(indices) != len(findings) {
			t.Fatalf("indices=%v round=%s", indices, round)
		}
	}
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.RoundMessage = BuildRoundMessage(2, "# Findings\n1. build failed", nil)
	_, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
}

func TestSearchReportsReadFailures(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	toolGit(t, s.Worktree, "init", "-q")
	path := filepath.Join(s.Worktree, "indexed.txt")
	if err := os.WriteFile(path, []byte("needle"), 0600); err != nil {
		t.Fatal(err)
	}
	toolGit(t, s.Worktree, "add", "indexed.txt")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	out, denied := invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
	if denied || !strings.HasPrefix(out, "tool_error: ") {
		t.Fatalf("deleted indexed file silently ignored: %q", out)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	out, denied = invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
	if denied || !strings.HasPrefix(out, "tool_error: ") || !strings.Contains(out, "regular file") {
		t.Fatalf("search silently succeeded: %q denied=%v", out, denied)
	}
}

func TestSearchSkipsBinaryAndProtectedFiles(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "reviewer", Worktree: t.TempDir()}
	toolGit(t, s.Worktree, "init", "-q")
	if err := os.Mkdir(filepath.Join(s.Worktree, ".theora"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"visible": "needle", "binary": "needle\x00", ".theora/secret": "needle secret"} {
		if err := os.WriteFile(filepath.Join(s.Worktree, filepath.FromSlash(name)), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, denied := invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
	if denied || out != "visible:1:needle\n" {
		t.Fatalf("out=%q denied=%v", out, denied)
	}
}

func TestEventsRetainRawResponseAndSinkFailure(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`), call("list_dir", `{"path":"."}`)))
	var kinds []string
	var raw codex.Response
	s.Sink = func(kind string, payload json.RawMessage) error {
		kinds = append(kinds, kind)
		if kind == ModelResponse {
			return json.Unmarshal(payload, &raw)
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || len(raw.Items) != 2 || len(r.Conversation.Items) != 3 {
		t.Fatalf("%+v raw=%+v error=%v", r, raw, err)
	}
	if strings.Join(kinds, ",") != "model_request,model_response,tool_call,tool_result" {
		t.Fatal(kinds)
	}
	s, p := testSpec(t, response())
	failure := errors.New("event sink unavailable")
	s.Sink = func(string, json.RawMessage) error { return failure }
	_, err = Run(context.Background(), s)
	assertFailure(t, err, "internal_error")
	if !errors.Is(err, failure) || len(p.requests) != 0 {
		t.Fatalf("provider ran after sink failure: %v", err)
	}
}

func TestProviderErrorIsRecordedAsNote(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err     error
		failure string
		want    []string
	}{
		{&codex.ErrProviderRejected{Status: 400, Body: "model is not supported"}, "provider_rejected", []string{"400", "model is not supported"}},
		{codex.ErrProviderUnavailable, "provider_unavailable", []string{codex.ErrProviderUnavailable.Error()}},
	} {
		t.Run(test.failure, func(t *testing.T) {
			s, p := testSpec(t)
			p.err = test.err
			var notes []string
			s.Sink = func(kind string, payload json.RawMessage) error {
				if kind == Note {
					notes = append(notes, string(payload))
				}
				return nil
			}
			_, err := Run(context.Background(), s)
			assertFailure(t, err, test.failure)
			if len(notes) != 1 || !strings.Contains(notes[0], `"provider_error":`) {
				t.Fatalf("notes=%q", notes)
			}
			for _, want := range test.want {
				if !strings.Contains(notes[0], want) {
					t.Errorf("note %q lacks %q", notes[0], want)
				}
			}
		})
	}
	s, p := testSpec(t)
	p.err = &codex.ErrProviderRejected{Status: 403, Body: "rejected"}
	s.Sink = func(kind string, _ json.RawMessage) error {
		if kind == Note {
			return errors.New("event sink unavailable")
		}
		return nil
	}
	_, err := Run(context.Background(), s)
	assertFailure(t, err, "provider_rejected")
}

func TestProviderFailuresAndCancellation(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err     error
		failure string
	}{
		{codex.ErrProviderUnavailable, "provider_unavailable"},
		{&codex.ErrProviderRejected{Status: 403, Body: "rejected"}, "provider_rejected"},
	} {
		t.Run(test.failure, func(t *testing.T) {
			s, p := testSpec(t)
			p.err = test.err
			_, err := Run(context.Background(), s)
			assertFailure(t, err, test.failure)
		})
	}
	s, p := testSpec(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Run(ctx, s)
	assertFailure(t, err, "interrupted")
	if len(p.requests) != 0 {
		t.Fatal("provider called after cancellation")
	}
	partial := codex.Response{Status: "incomplete"}
	s, _ = testSpec(t, partial, partial)
	_, err = Run(context.Background(), s)
	assertFailure(t, err, "provider_rejected")
}

func TestRoleContractReadForEachRun(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.RoleContracts = t.TempDir()
	if err := os.Mkdir(filepath.Join(s.RoleContracts, "implementer"), 0700); err != nil {
		t.Fatal(err)
	}
	putToolFiles(t, s.RoleContracts)
	path := filepath.Join(s.RoleContracts, "implementer", "agent.md")
	for _, prefix := range []string{"first contract", "second contract"} {
		if err := os.WriteFile(path, []byte(prefix+strings.Repeat("x", 4000)), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.HasPrefix(p.requests[0].Instructions, "first contract") || !strings.HasPrefix(p.requests[1].Instructions, "second contract") {
		t.Fatal("role contract was cached between runs")
	}
}
