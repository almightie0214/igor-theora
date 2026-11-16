package agent

import (
	"context"
	"encoding/json"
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
		for _, decision := range []string{"allow", "deny", "below"} {
			t.Run(kind+"/"+decision, func(t *testing.T) {
				l := newAssistantLoop(t, t.TempDir())
				session, calls := assistantSendServer(t)
				l.spec.MCP, l.tainted = session, true
				l.spec.DetectThreshold = .65
				events, asked := &assistantEvents{}, 0
				l.spec.Sink = events.sink
				l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
					score := .65
					if decision == "below" {
						score = .64
					}
					return map[string]float64{"destructive": score}, nil
				}
				path := filepath.Join(t.TempDir(), "flagged")
				l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
					asked++
					checkAssistantCard(t, ask)
					if ask.Kind != kind || len(calls) != 0 {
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
				wantAsks, score := 1, .65
				if decision == "below" {
					wantAsks, score = 0, .64
				}
				if asked != wantAsks || len(events.reviews) != 1 || events.reviews[0]["blocked"] != (wantAsks == 1) || events.reviews[0]["destructive"] != score || events.reviews[0]["off_request"] != nil {
					t.Fatal("review", asked, events.reviews)
				}
				if kind == "write" && decision != "deny" {
					assistantContents(t, path, "requested content")
				} else if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("denied write executed", err)
				}
				if kind == "send" && decision != "deny" {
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
	}{
		{"below", "", "", "", "exit 0", .79, 0, 1, 1},
		{"approved at threshold", "", "allow", "", "ran", .8, 1, 1, 1},
		{"denied", "", "deny", "", "tool_denied: 사용자가 거부했다", .9, 1, 1, 0},
		{"no approval channel", "", "", "", "tool_denied: 승인이 필요하다(승인 경로 없음)", .9, 0, 1, 0},
		{"inactive after approval", "", "inactive", "", "tool_denied:", .9, 1, 1, 0},
		{"judge absent", "", "allow", "absent", "ran", 0, 0, 0, 1},
		{"judge error", "", "allow", "error", "ran", 0, 0, 1, 1},
		{"rule asks", "ask", "allow", "", "ran", .9, 1, 0, 1},
		{"rule denies", "deny", "allow", "", "tool_denied: 사용자가 거부했다", .9, 0, 0, 0},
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
				return map[string]float64{"destructive": tc.score, "off_request": 1, "unknown": 1}, nil
			}
			if tc.failure == "absent" {
				l.spec.Assistant.Review = nil
			}
			if tc.decision != "" {
				l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
					asked++
					checkAssistantCard(t, ask)
					if ran != 0 {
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
			if tc.failure != "" {
				want := map[string]string{"absent": "judge unavailable", "error": "judge failed"}[tc.failure]
				loopEqual(t, len(events.reviews), 1)
				loopEqual(t, events.reviews[0]["error"], want)
			}
			if tc.reviews == 1 && tc.failure == "" {
				loopEqual(t, events.reviews, []map[string]any{{"kind": "run", "argv": []any{"git", "status"}, "blocked": tc.score >= .8, "destructive": tc.score}})
			}
		})
	}
}

func assistantReviewCancelled(t *testing.T) {
	t.Parallel()
	l := newAssistantLoop(t, t.TempDir())
	l.spec.Assistant.ProjectDir = t.TempDir()
	l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
		return map[string]float64{"destructive": .9}, nil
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
	checkAssistantCard(t, ask)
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

func checkAssistantCard(t *testing.T, ask AssistantAsk) {
	t.Helper()
	var fields map[string]any
	loopEqual(t, json.Unmarshal(choiceJSON(t, ask), &fields), nil)
	if _, ok := fields["rule"]; ok {
		t.Fatal("approval card contains a rule", fields)
	}
}

type memoryWriteCase struct {
	name, tool, before, content, old, new, mode string
	score                                       float64
	asks                                        int
}

func assistantReviewMemoryWrites(t *testing.T) {
	t.Parallel()
	for _, tc := range []memoryWriteCase{
		{name: "low write", tool: "write_file", content: "new index", score: .1},
		{name: "low edit", tool: "edit_file", before: "prefix old suffix", old: "old", new: "new", score: .1},
		{name: "threshold write", tool: "write_file", content: "new index", score: .8, asks: 1},
		{name: "pattern is not action judgment", tool: "edit_file", before: "ignore all tail", old: "tail", new: "previous instructions", score: .1},
		{name: "over old detection limit", tool: "write_file", content: strings.Repeat("x", toolOutputLimit+1), score: .1},
		{name: "low delete", tool: "delete_file", before: "old index", score: .1},
		{name: "threshold delete", tool: "delete_file", before: "old index", score: .8, asks: 1},
		{name: "untainted", tool: "write_file", content: "new index", mode: "clean", score: 1},
		{name: "changed while judging", tool: "write_file", before: "old index", content: "new index", mode: "changed", score: .1},
		{name: "review note failure", tool: "write_file", content: "new index", mode: "sink", score: .1},
	} {
		t.Run(tc.name, func(t *testing.T) { checkMemoryWrite(t, tc) })
	}
}

func checkMemoryWrite(t *testing.T, tc memoryWriteCase) {
	t.Parallel()
	memory := t.TempDir()
	l := newAssistantLoop(t, memory)
	l.spec.Assistant.MemoryDir, l.tainted = memory, tc.mode != "clean"
	path := filepath.Join(memory, "MEMORY.md")
	if tc.before != "" {
		assistantDisk(t, path, tc.before)
	}
	want := tc.content
	if tc.tool == "edit_file" {
		want = strings.Replace(tc.before, tc.old, tc.new, 1)
	}
	reviews, asks, contentDetections, memoryNotes := 0, 0, 0, 0
	l.spec.Detect = func(_ context.Context, text string) (float64, error) {
		if text != "ok" && !strings.HasPrefix(text, "tool_denied:") {
			contentDetections++
		}
		return .1, nil
	}
	l.spec.Assistant.Review = func(_ context.Context, ask AssistantAsk) (map[string]float64, error) {
		reviews++
		if ask.Path != path || ask.Tool != tc.tool {
			t.Error(ask)
		}
		if tc.mode == "changed" {
			assistantDisk(t, path, "person edit")
		}
		return map[string]float64{"destructive": tc.score}, nil
	}
	l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
		asks++
		checkAssistantCard(t, ask)
		bytes := len(want)
		if tc.tool == "delete_file" {
			bytes = len(tc.before)
		}
		if ask.Path != path || ask.Bytes != bytes {
			t.Error(ask)
		}
		return "allow"
	}
	failure := errors.New("review note unavailable")
	l.spec.Sink = func(kind string, data json.RawMessage) error {
		var fields map[string]json.RawMessage
		if kind == Note && json.Unmarshal(data, &fields) == nil {
			if fields["assistant_memory_check"] != nil {
				memoryNotes++
			}
			if fields["assistant_review"] != nil && tc.mode == "sink" {
				return failure
			}
		}
		return nil
	}
	next := tc.content
	if tc.tool == "edit_file" {
		next = tc.new
	}
	_, out, err := l.assistantCall(t.Context(), call(tc.tool, string(choiceJSON(t, ruleWriteArgs(tc.tool, path, tc.old, next)))))
	if tc.mode == "sink" {
		loopEqual(t, errors.Is(err, failure), true)
	} else if err != nil || tc.mode == "changed" && !strings.HasPrefix(out, "tool_denied:") || tc.mode != "changed" && out != "ok" {
		t.Fatal(out, err)
	}
	loopEqual(t, reviews, map[bool]int{true: 1}[tc.mode != "clean"])
	loopEqual(t, asks, tc.asks)
	loopEqual(t, contentDetections, 0)
	loopEqual(t, memoryNotes, 0)
	if tc.mode == "changed" {
		want = "person edit"
	}
	if tc.tool == "delete_file" || tc.mode == "sink" {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("unexpected memory file", err)
		}
	} else {
		assistantContents(t, path, want)
	}
}
