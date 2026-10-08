package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func compactionSpec(t *testing.T, window, size int, replies ...codex.Response) (Spec, *queuedProvider) {
	s, p := testSpec(t, replies...)
	toolGit(t, s.Worktree, "init", "-q")
	toolGit(t, s.Worktree, "config", "user.name", "Test")
	toolGit(t, s.Worktree, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(s.Worktree, "file.txt"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	toolGit(t, s.Worktree, "add", "file.txt")
	toolGit(t, s.Worktree, "commit", "-qm", "base")
	s.BaseCommit = strings.TrimSpace(toolGit(t, s.Worktree, "rev-parse", "HEAD"))
	s.ContextTokens = window
	s.Limits.MaxInputChars = window * 12 / 5
	s.ProviderName, s.Model, s.Effort = "codex", "test-model", "high"
	s.Prior = &Conversation{Items: []codex.Item{
		{Kind: "message", Role: "user", Text: "packet"},
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","secret":"raw-only"}`)},
		{Kind: "function_call", CallID: "old", Name: "run", Arguments: `{"argv":["go","test","./core/agent"]}`},
		{Kind: "function_call_output", CallID: "old", Output: strings.Repeat("x", size) + "\n[exit 7]"},
		{Kind: "message", Role: "assistant", Text: "latest"},
	}}
	return s, p
}

func deltaResponse(text string) codex.Response {
	return response(codex.Item{Kind: "message", Role: "assistant", Text: text})
}

func TestCompactionTriggersAtHalfWindow(t *testing.T) {
	t.Parallel()
	for _, window := range []int{1050000, 500000, 1000000} {
		for _, chars := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d_chars_%t", window, chars), func(t *testing.T) {
				first := response(call("list_dir", `{"path":"."}`))
				first.Usage.Input, first.Usage.CachedInput = window/2, window/2
				size := 10000
				replies := []codex.Response{first, deltaResponse(`{"notes":["decision"]}`), response(call("list_dir", `{"path":"."}`)), response(call("submit", `{"summary":"done","tests_run":[]}`))}
				deltaIndex := 1
				if chars {
					size = window * 12 / 10
					replies = replies[1:]
					deltaIndex = 0
				}
				s, p := compactionSpec(t, window, size, replies...)
				var kinds []string
				var note map[string]json.RawMessage
				s.Sink = func(kind string, data json.RawMessage) error {
					kinds = append(kinds, kind)
					if kind == Note {
						_ = json.Unmarshal(data, &note)
					}
					return nil
				}
				r, err := Run(context.Background(), s)
				if err != nil || r.Kind != "submit" {
					t.Fatalf("result=%s error=%v", r.Kind, err)
				}
				count := 0
				for _, req := range p.requests {
					if req.Instructions == CheckpointInstructions {
						count++
					}
				}
				if count != 1 {
					t.Fatalf("compactions=%d requests=%d", count, len(p.requests))
				}
				assertCheckpointRequest(t, s, p.requests[deltaIndex], p.requests[deltaIndex+1])
				if note["compaction"] == nil {
					t.Fatal("missing compaction note")
				}
				for i, kind := range kinds {
					if kind == Note && (i+2 >= len(kinds) || kinds[i+1] != ModelRequest || kinds[i+2] != ModelResponse) {
						t.Fatalf("note order: %v", kinds)
					}
				}
			})
		}
	}
}

func assertCheckpointRequest(t *testing.T, s Spec, req, after codex.Request) {
	if len(req.Tools) != 0 || len(req.Items) != 1 || req.Items[0].Role != "user" || req.Model != s.Model || req.Effort != s.Effort || req.Provider != s.ProviderName {
		t.Fatalf("delta request=%+v", req)
	}
	if strings.Contains(req.Items[0].Text, "raw-only") {
		t.Fatal("reasoning Raw sent to delta")
	}
	next := after.Items
	if next[0].Text != "packet" || !checkpointMessage(next[1]) {
		t.Fatalf("missing packet/checkpoint: %+v", next[:2])
	}
}

func TestCheckpointMechanicalFields(t *testing.T) {
	t.Parallel()
	s, _ := compactionSpec(t, 500000, 10000)
	if err := os.WriteFile(filepath.Join(s.Worktree, "file.txt"), []byte("changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Worktree, "new.txt"), []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	items := s.Prior.Items
	items = append(items, codex.Item{Kind: "function_call", CallID: "read", Name: "read_file", Arguments: `{"path":"file.txt"}`}, codex.Item{Kind: "function_call_output", CallID: "read", Output: "tool text"},
		codex.Item{Kind: "message", Role: "user", Text: BuildRoundMessage(2, "failed", nil)}, codex.Item{Kind: "message", Role: "user", Text: BuildRoundMessage(3, "", []Finding{{Summary: "one"}, {Summary: "two"}})})
	fields, err := checkpointMechanical(context.Background(), s, items, []int{1, 2, 3, 5, 6, 7, 8})
	if err != nil {
		t.Fatal(err)
	}
	var status, stat strings.Builder
	if err := readGit(context.Background(), s.Worktree, &status, "status", "--porcelain"); err != nil {
		t.Fatal(err)
	}
	if err := readGit(context.Background(), s.Worktree, &stat, "diff", "--stat", s.BaseCommit); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fields.ChangedFiles, []string{status.String(), stat.String()}) || !strings.Contains(status.String(), "new.txt") {
		t.Fatalf("changed_files=%v", fields.ChangedFiles)
	}
	assertCheckpointHistory(t, fields, items)
	for _, key := range []string{"changed_files", "commands", "rounds", "retired_outputs", "generation"} {
		if _, err := parseCheckpointDelta([]byte(`{"` + key + `":null}`)); err == nil {
			t.Fatalf("accepted mechanical key %s", key)
		}
	}
}

func assertCheckpointHistory(t *testing.T, fields checkpoint, items []codex.Item) {
	if len(fields.Commands) != 1 || fields.Commands[0].Exit != 7 || fields.Commands[0].CallID != "old" || !reflect.DeepEqual(fields.Commands[0].Argv, []string{"go", "test", "./core/agent"}) {
		t.Fatalf("commands=%+v", fields.Commands)
	}
	if len(fields.RetiredOutputs) != 2 || fields.RetiredOutputs[0].Bytes != len(items[3].Output) || fields.RetiredOutputs[1].Tool != "read_file" || fields.RetiredOutputs[1].Args != items[5].Arguments {
		t.Fatalf("outputs=%+v", fields.RetiredOutputs)
	}
	if len(fields.Rounds) != 2 || fields.Rounds[0].Kind != "gate" || *fields.Rounds[0].Passed || fields.Rounds[1].Kind != "review" || *fields.Rounds[1].Findings != 2 {
		t.Fatalf("rounds=%+v", fields.Rounds)
	}
}

func TestCheckpointCommandsKeepErrorPrefixedProcessOutput(t *testing.T) {
	t.Parallel()
	s, _ := compactionSpec(t, 500000, 10000)
	s.RunAllow = [][]string{{os.Args[0], "-test.run=^TestCheckpointCommandProcess$", "--"}}
	for _, prefix := range []string{"tool_denied:", "tool_error:"} {
		t.Run(prefix, func(t *testing.T) {
			argv := append(append([]string{}, s.RunAllow[0]...), prefix)
			arguments, _ := json.Marshal(map[string]any{"argv": argv})
			output, denied := runTool(context.Background(), s, argv, "process")
			if denied || !strings.HasPrefix(output, prefix) || !strings.Contains(output, "[exit 7]") {
				t.Fatalf("output=%q denied=%t", output, denied)
			}
			items := []codex.Item{{Kind: "function_call", CallID: "process", Name: "run", Arguments: string(arguments)}, {Kind: "function_call_output", CallID: "process", Output: output}}
			fields, err := checkpointMechanical(context.Background(), s, items, []int{0, 1})
			if err != nil {
				t.Fatal(err)
			}
			want := []checkpointCommand{{CallID: "process", Argv: argv, Exit: 7}}
			if !reflect.DeepEqual(fields.Commands, want) {
				t.Fatalf("commands=%+v want=%+v", fields.Commands, want)
			}
		})
	}
}

func TestCheckpointCommandProcess(t *testing.T) {
	t.Parallel()
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			_, _ = os.Stdout.WriteString(os.Args[i+1] + " something\n[exit 0]\n")
			os.Exit(7)
		}
	}
}

func TestCheckpointCommandsSkipCallsWithoutProcessExit(t *testing.T) {
	t.Parallel()
	s, _ := compactionSpec(t, 500000, 10000)
	for _, args := range []any{map[string]any{"argv": []string{"not-allowed"}}, map[string]any{"argv": "invalid"}} {
		arguments, _ := json.Marshal(args)
		output, _ := invokeTool(t, s, "run", args)
		items := []codex.Item{{Kind: "function_call", CallID: "rejected", Name: "run", Arguments: string(arguments)}, {Kind: "function_call_output", CallID: "rejected", Output: output}}
		fields, err := checkpointMechanical(context.Background(), s, items, []int{0, 1})
		if err != nil || len(fields.Commands) != 0 || len(fields.RetiredOutputs) != 1 {
			t.Fatalf("fields=%+v output=%q error=%v", fields, output, err)
		}
	}
}

func TestCompactionCostExcludedFromBudget(t *testing.T) {
	t.Parallel()
	first := response(call("list_dir", `{"path":"."}`))
	first.Usage = codex.Usage{Input: 250000, CachedInput: 249990, Output: 2}
	delta := deltaResponse(`{}`)
	delta.Usage = codex.Usage{Input: 300000, Output: 3}
	after := response(call("list_dir", `{"path":"."}`))
	after.Usage = codex.Usage{Input: 100000, Output: 5}
	last := response(call("submit", `{"summary":"done","tests_run":[]}`))
	last.Usage = codex.Usage{Input: 40, CachedInput: 20, Output: 7}
	for _, limit := range []int{47, 46} {
		s, _ := compactionSpec(t, 500000, 10000, first, delta, after, last)
		s.Limits.MaxTotalTokens = limit
		r, err := Run(context.Background(), s)
		if limit == 47 && (err != nil || r.Kind != "submit") {
			t.Fatalf("excluded inputs charged: %v", err)
		}
		var runErr *RunError
		if limit == 46 && (!errors.As(err, &runErr) || runErr.Failure != "budget_exhausted") {
			t.Fatalf("output or later input uncharged: %v", err)
		}
		want := codex.Usage{Input: 650040, CachedInput: 250010, Output: 17}
		if r.Usage != want {
			t.Fatalf("usage=%+v want=%+v", r.Usage, want)
		}
	}
}

func TestCompactionProviderErrorsAreRequestFailures(t *testing.T) {
	t.Parallel()
	for _, entry := range []struct {
		err     error
		failure string
	}{
		{codex.ErrProviderUnavailable, "provider_unavailable"},
		{&codex.ErrProviderRejected{Status: 401, Body: "denied"}, "provider_rejected"},
		{codex.ErrContextOverflow, "budget_exhausted"},
	} {
		s, p := compactionSpec(t, 500000, 610000)
		p.err = entry.err
		_, err := Run(context.Background(), s)
		var runErr *RunError
		if !errors.As(err, &runErr) || runErr.Failure != entry.failure || len(p.requests) != 1 {
			t.Fatalf("requests=%d error=%v", len(p.requests), err)
		}
	}
}

func TestCompactionFailsWhenProtectedOrUnchanged(t *testing.T) {
	t.Parallel()
	for _, items := range [][]codex.Item{
		{{Kind: "message", Role: "user", Text: "packet"}, {Kind: "message", Role: "assistant", Text: "latest"}},
		{{Kind: "message", Role: "user", Text: strings.Repeat("x", 40000)}, {Kind: "message", Role: "assistant", Text: "latest"}},
	} {
		if _, err := planCompaction(items, 50000); err == nil {
			t.Fatal("protected/no removable input accepted")
		}
	}
	items := []codex.Item{{Kind: "message", Role: "user", Text: "packet"}, {Kind: "message", Role: "assistant", Text: "old"}, {Kind: "message", Role: "assistant", Text: "latest"}}
	_, _, err := buildCompactedItems(items, compactionPlan{Removed: []int{1}, Suffix: items[2:]}, checkpoint{}, deltaResponse(`{}`), 500000)
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.Failure != "compaction_failed" || !strings.Contains(err.Error(), "did not reduce") {
		t.Fatalf("error=%v", err)
	}
}

func TestCompactionRejectsInvalidDeltaAndSize(t *testing.T) {
	t.Parallel()
	for _, text := range []string{`{"changed_files":[]}`, `{"notes":[3]}`, `{"notes":["` + strings.Repeat("x", 60000) + `"]}`} {
		s, _ := compactionSpec(t, 500000, 610000, deltaResponse(text))
		_, err := Run(context.Background(), s)
		var runErr *RunError
		if !errors.As(err, &runErr) || runErr.Failure != "compaction_failed" {
			t.Fatalf("error=%v", err)
		}
	}
}
