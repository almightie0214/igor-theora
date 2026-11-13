package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func assistantReviewFlags(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"write", "send"} {
		for _, decision := range []string{"allow", "deny"} {
			t.Run(kind+"/"+decision, func(t *testing.T) {
				l := newAssistantLoop(t, t.TempDir())
				session, calls := assistantSendServer(t)
				l.spec.MCP, l.tainted = session, true
				l.spec.DetectThreshold = .65
				events, asked := &assistantEvents{}, 0
				l.spec.Sink = events.sink
				l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
					return map[string]float64{"destructive": .7, "off_request": .1}, nil
				}
				path := filepath.Join(t.TempDir(), "flagged")
				l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
					asked++
					if ask.Kind != kind || ask.Rule != nil || len(calls) != 0 {
						t.Error("flagged card", ask, len(calls))
					}
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Error("write occurred before approval", err)
					}
					return decision
				}
				tool, args, want := "mcp__srv__send", map[string]any{"text": "hi"}, "external fact"
				if kind == "write" {
					tool, args, want = "write_file", map[string]any{"path": path, "content": "requested content"}, "ok"
				}
				if decision == "deny" {
					want = "tool_denied: 사용자가 거부했다"
				}
				assistantTool(t, l, tool, args, want)
				if asked != 1 || len(events.reviews) != 1 || events.reviews[0]["blocked"] != true || events.reviews[0]["destructive"] != .7 || events.reviews[0]["off_request"] != .1 {
					t.Fatal("review", asked, events.reviews)
				}
				if kind == "write" && decision == "allow" {
					assistantContents(t, path, "requested content")
				} else if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("denied write executed", err)
				}
				if kind == "send" && decision == "allow" {
					loopEqual(t, awaitSignal(t, calls, "approved flagged send"), "send")
				} else if len(calls) != 0 {
					t.Fatal("denied send executed")
				}
			})
		}
	}
}

func assistantReviewRulelessRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rule, decision, failure, want string
		score                               float64
		asks, reviews, runs                 int
		always                              bool
	}{
		{"below", "", "", "", "exit 0", .79, 0, 1, 1, false},
		{"approved at threshold", "", "allow", "", "ran", .8, 1, 1, 1, false},
		{"denied", "", "deny", "", "tool_denied: 사용자가 거부했다", .9, 1, 1, 0, false},
		{"no approval channel", "", "", "", "tool_denied: 승인이 필요하다(승인 경로 없음)", .9, 0, 1, 0, false},
		{"inactive after approval", "", "inactive", "", "tool_denied:", .9, 1, 1, 0, false},
		{"judge absent", "", "allow", "absent", "ran", 0, 1, 0, 1, true},
		{"judge error", "", "allow", "error", "ran", 0, 1, 1, 1, true},
		{"rule asks", "ask", "allow", "", "ran", .9, 1, 0, 1, true},
		{"rule denies", "deny", "allow", "", "tool_denied: 사용자가 거부했다", .9, 0, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newAssistantLoop(t, t.TempDir())
			l.spec.Assistant.ProjectDir = t.TempDir()
			ran, asked, reviews, events := 0, 0, 0, &assistantEvents{}
			l.spec.Sink = events.sink
			if tc.rule != "" {
				l.spec.Assistant.Policy.Rules = []AssistantRule{{Kind: "run", Target: []string{"git", "status"}, Action: tc.rule}}
			}
			l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
				reviews++
				if tc.failure == "error" {
					return nil, errors.New("judge failed")
				}
				return map[string]float64{"destructive": .2, "off_request": tc.score}, nil
			}
			if tc.failure == "absent" {
				l.spec.Assistant.Review = nil
			}
			if tc.decision != "" {
				l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
					asked++
					if (ask.Rule != nil) != tc.always || ran != 0 {
						t.Error("card", ask, ran)
					}
					if tc.decision == "inactive" {
						l.spec.Assistant.Active = func(context.Context) bool { return false }
						return "allow"
					}
					return tc.decision
				}
			}
			l.spec.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
				ran++
				return gate.CommandResult{Stdout: []byte("ran")}, nil
			}}
			assistantTool(t, l, "run", map[string]any{"argv": []string{"git", "status"}}, tc.want)
			if reviews != tc.reviews || asked != tc.asks || ran != tc.runs {
				t.Fatal("run", reviews, asked, ran)
			}
			if tc.reviews == 1 && tc.failure == "" {
				if len(events.reviews) != 1 || events.reviews[0]["blocked"] != (tc.score >= .8) || events.reviews[0]["off_request"] != tc.score || events.reviews[0]["destructive"] != .2 {
					t.Fatal(events.reviews)
				}
			}
		})
	}
}

func assistantReviewCancelled(t *testing.T) {
	t.Parallel()
	l := newAssistantLoop(t, t.TempDir())
	l.spec.Assistant.ProjectDir = t.TempDir()
	l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
		return map[string]float64{"off_request": .9}, nil
	}
	arrived, answer := make(chan AssistantAsk, 1), make(chan string, 1)
	l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
		arrived <- ask
		return <-answer
	}
	ran := false
	l.spec.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		ran = true
		return gate.CommandResult{}, nil
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := l.assistantRun(ctx, toolArguments{Argv: []string{"git", "status"}}, "cancelled")
		done <- err
	}()
	ask := awaitSignal(t, arrived, "flagged approval waiting")
	loopEqual(t, ask.Rule, (*AssistantRule)(nil))
	select {
	case err := <-done:
		t.Fatal("flagged action did not wait", err)
	default:
	}
	cancel()
	answer <- "allow"
	err := awaitSignal(t, done, "late approval after cancellation")
	out, denied := toolFailure("run", err)
	if !denied || !strings.Contains(out, "tool_denied:") || ran {
		t.Fatal("cancelled command executed", out, err, ran)
	}
}
