package agent

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAgentLoop(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"LoopEndsOnSubmitAndIgnoresLaterCalls", checkLoopEndsOnSubmitAndIgnoresLaterCalls},
		{"TerminalConversationCanStartNextRound", checkTerminalConversationCanStartNextRound},
		{"IncompleteConversationDropsUnexecutedCalls", checkIncompleteConversationDropsUnexecutedCalls},
		{"EventsRetainRawResponseAndSinkFailure", checkEventsRetainRawResponseAndSinkFailure},
		{"delegate calls", checkDelegateCalls},
		{"join notices", checkJoinNotices},
		{"join errors", checkJoinErrors},
		{"close before temp removal", checkCloseBeforeTempRemoval},
		{"lane summary bounds", checkLaneSummaryBounds},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkDelegateCalls(t *testing.T) {
	valid := `{"lanes":[{"paths":["a"],"brief":"change a"},{"paths":["b"],"brief":"change b"}]}`
	failure := errors.New("start lane failed")
	for _, tc := range []struct {
		name, args, output string
		cause              error
		invoked            bool
	}{
		{"started", valid, "lane runs 12 and 13", nil, true},
		{"empty result", valid, "", nil, true},
		{"refused", valid, "tool_error: overlapping paths", nil, true},
		{"failed", valid, "", failure, true},
		{"bad arguments", `{}`, `tool_error: missing argument "lanes"`, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("delegate", tc.args), call("write_file", `{"path":"parent","content":"done"}`)), response(roleEnd("implementer")))
			invoked := false
			s.Delegate = func(ctx context.Context, lanes []Lane) (string, error) {
				invoked = true
				want := []Lane{{Paths: []string{"a"}, Brief: "change a"}, {Paths: []string{"b"}, Brief: "change b"}}
				if ctx.Err() != nil || !reflect.DeepEqual(lanes, want) {
					t.Fatalf("lanes=%+v ctx=%v", lanes, ctx.Err())
				}
				return tc.output, tc.cause
			}
			r, err := Run(t.Context(), s)
			if invoked != tc.invoked {
				t.Fatalf("callback invoked=%v", invoked)
			}
			if tc.cause != nil {
				assertFailure(t, err, "internal_error")
				if !errors.Is(err, failure) || len(p.requests) != 1 {
					t.Fatalf("result=%s requests=%d err=%v", r.Kind, len(p.requests), err)
				}
				if _, err := os.Stat(filepath.Join(s.Worktree, "parent")); !os.IsNotExist(err) {
					t.Fatalf("write after failed delegate: %v", err)
				}
				return
			}
			if err != nil || r.Kind != "submit" || len(p.requests) != 2 {
				t.Fatalf("result=%s requests=%d err=%v", r.Kind, len(p.requests), err)
			}
			if out := skillOutput(t, p.requests[1].Items, "delegate"); out != tc.output {
				t.Fatalf("delegate output=%q", out)
			}
			data, err := os.ReadFile(filepath.Join(s.Worktree, "parent"))
			if err != nil || string(data) != "done" {
				t.Fatalf("parent did not continue: %q %v", data, err)
			}
			found := false
			for _, tool := range p.requests[0].Tools {
				found = found || tool.Name == "delegate"
			}
			if !found {
				t.Fatal("delegate not advertised")
			}
		})
	}
}

func checkJoinNotices(t *testing.T) {
	for _, terminal := range []codex.Item{roleEnd("implementer"), call("ask_user", `{"question":"decide"}`)} {
		t.Run(terminal.Name, func(t *testing.T) {
			s, p := testSpec(t, response(terminal, call("write_file", `{"path":"ignored","content":"bad"}`)), response(terminal))
			joins, checks := 0, 0
			notice := "## lane 1 run 12\nsubmitted\nlane summary"
			s.Join = func(context.Context) (string, error) {
				joins++
				if joins == 1 {
					return notice, nil
				}
				return "", nil
			}
			s.CheckSubmit = func() error {
				checks++
				if joins != 2 {
					t.Fatal("submit checked before joining")
				}
				return nil
			}
			r, err := Run(t.Context(), s)
			if terminal.Name == "ask_user" {
				assertFailure(t, err, "needs_input")
			} else if err != nil || checks != 1 {
				t.Fatalf("checks=%d err=%v", checks, err)
			}
			if r.Kind != terminal.Name || joins != 2 || len(p.requests) != 2 {
				t.Fatalf("result=%s joins=%d requests=%d", r.Kind, joins, len(p.requests))
			}
			if out := skillOutput(t, p.requests[1].Items, terminal.Name); out != notice {
				t.Fatalf("join output=%q", out)
			}
			assertAnsweredCalls(t, p.requests[1].Items)
			if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
				t.Fatalf("trailing call executed: %v", err)
			}
		})
	}
}

func checkJoinErrors(t *testing.T) {
	for _, kind := range []string{"duration", "parent", "internal"} {
		t.Run(kind, func(t *testing.T) {
			s, p := testSpec(t, response(roleEnd("implementer")))
			s.Limits.MaxRunDuration = time.Minute
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()
			failure := errors.New("join failed")
			s.Join = func(ctx context.Context) (string, error) {
				switch kind {
				case "duration":
					s.Clock.(*fixedClock).advance(time.Minute)
				case "parent":
					cancel()
				default:
					return "", failure
				}
				<-ctx.Done()
				return "", ctx.Err()
			}
			r, err := Run(parent, s)
			want := map[string]string{"duration": "budget_exhausted", "parent": "interrupted", "internal": "internal_error"}[kind]
			assertFailure(t, err, want)
			var runErr *RunError
			errors.As(err, &runErr)
			if kind == "duration" && runErr.Budget != "limit" || kind == "internal" && !errors.Is(err, failure) {
				t.Fatal(err)
			}
			if r.Kind != "" || len(p.requests) != 1 {
				t.Fatalf("accepted terminal after join error: %+v", r)
			}
		})
	}
}

func checkCloseBeforeTempRemoval(t *testing.T) {
	for _, kind := range []string{"submit", "provider", "cancel", "prepare"} {
		t.Run(kind, func(t *testing.T) {
			s, p := testSpec(t, response(roleEnd("implementer")))
			s.TempDir = filepath.Join(t.TempDir(), "run")
			marker := filepath.Join(s.TempDir, "lane", "marker")
			putSkillText(t, marker, "still here")
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()
			var loopCtx context.Context
			s.Provider = designStreamProvider(func(ctx context.Context, req codex.Request) (codex.Response, error) {
				loopCtx = ctx
				return p.Complete(ctx, req)
			})
			switch kind {
			case "provider":
				p.err = codex.ErrProviderUnavailable
			case "cancel":
				p.before = cancel
			case "prepare":
				s.Provider = nil
			}
			closed := 0
			s.Close = func() {
				closed++
				if loopCtx != nil && loopCtx.Err() == nil {
					t.Error("loop context not canceled before Close")
				}
				if data, err := os.ReadFile(marker); err != nil || string(data) != "still here" {
					t.Errorf("temporary files removed before Close: %q %v", data, err)
				}
			}
			_, err := Run(parent, s)
			want := map[string]string{"provider": "provider_unavailable", "cancel": "interrupted", "prepare": "internal_error"}[kind]
			if want != "" {
				assertFailure(t, err, want)
			} else if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(s.TempDir); !os.IsNotExist(err) || closed != 1 {
				t.Fatalf("Close count=%d temp stat=%v", closed, err)
			}
		})
	}
}

func checkLaneSummaryBounds(t *testing.T) {
	for _, tc := range []struct {
		name string
		lane bool
		size int
	}{
		{"lane oversized", true, 2001},
		{"lane boundary", true, 2000},
		{"parent unrestricted", false, 2001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := Submit{Summary: "done\n" + strings.Repeat("界", tc.size-5), TestsRun: []string{}}
			if tc.lane {
				value.Adjacent = []Adjacent{{File: "ignored", Rule: "ignored"}}
			}
			raw, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			s, p := testSpec(t, response(call("submit", string(raw))), response(roleEnd("implementer")))
			s.Lane = tc.lane
			if tc.lane {
				s.RoundMessage = "# Findings\n1. parent finding"
			}
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "submit" {
				t.Fatalf("result=%s err=%v", r.Kind, err)
			}
			if tc.lane && tc.size > 2000 {
				if len(p.requests) != 2 || !strings.HasPrefix(skillOutput(t, p.requests[1].Items, "submit"), "submit rejected: lane summary") {
					t.Fatal("oversized summary was not rejected")
				}
			} else if len(p.requests) != 1 || r.Submit.Summary != value.Summary {
				t.Fatalf("valid summary not accepted: requests=%d", len(p.requests))
			}
		})
	}
}

func checkLoopEndsOnSubmitAndIgnoresLaterCalls(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":["go test"]}`), call("write_file", `{"path":"bad","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || r.Submit.Summary != "done" || len(p.requests) != 1 {
		t.Fatalf("result=%+v error=%v", r, err)
	}
	if len(r.Conversation.Items) != 3 {
		t.Fatalf("conversation=%+v", r.Conversation)
	}
}

func checkTerminalConversationCanStartNextRound(t *testing.T) {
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

func checkIncompleteConversationDropsUnexecutedCalls(t *testing.T) {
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

func checkEventsRetainRawResponseAndSinkFailure(t *testing.T) {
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
