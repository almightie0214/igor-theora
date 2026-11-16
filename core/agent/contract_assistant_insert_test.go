package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func assistantReviewInsert(t *testing.T) {
	t.Run("allowed", assistantInsertAllowed)
	t.Run("reviewed", assistantInsertReviewed)
	t.Run("invalid", assistantInsertInvalid)
	t.Run("decisions", assistantInsertDecisions)
}

func assistantInsertAllowed(t *testing.T) {
	const old = "기존 abc\r\n"
	for _, mode := range []string{"sandbox", "unrestricted"} {
		for _, tc := range []struct {
			name, next string
			tainted    bool
		}{
			{"prepend", "앞\n" + old, true},
			{"append", old + "뒤\n", true},
			{"wrap", "앞\n" + old + "뒤\n", true},
			{"unchanged", old, true},
			{"clean insertion", old + "뒤\n", false},
			{"clean replacement", "교체\n", false},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				l := newAssistantLoop(t, dir)
				l.spec.Assistant.Policy.Mode, l.tainted = mode, tc.tainted
				if mode == "unrestricted" {
					dir = t.TempDir()
				}
				path := filepath.Join(dir, "file")
				before, want := "prefix "+old+" suffix", "prefix "+tc.next+" suffix"
				assistantDisk(t, path, before)
				reviews, asks, events := 0, 0, &assistantEvents{}
				l.spec.Sink = events.sink
				l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
					reviews++
					return map[string]float64{"destructive": .9}, nil
				}
				l.spec.Assistant.Ask = func(context.Context, AssistantAsk) string { asks++; return "deny" }
				assistantTool(t, l, "edit_file", ruleWriteArgs("edit_file", path, old, tc.next), "ok")
				loopEqual(t, []int{reviews, asks, len(events.reviews)}, []int{0, 0, 0})
				assistantContents(t, path, want)
				files, err := assistantIndex(l.spec.Assistant.UndoDir)
				loopEqual(t, err, nil)
				if len(files) != 1 || files[0].Path != path || !files[0].Existed {
					t.Fatal("missing undo record", files)
				}
				skipped, err := RestoreAssistantTurn(l.spec.Assistant.UndoDir)
				loopEqual(t, err, nil)
				loopEqual(t, len(skipped), 0)
				assistantContents(t, path, before)
			})
		}
	}
}

func assistantInsertReviewed(t *testing.T) {
	longOld := strings.Repeat("a", 1500)
	for _, tc := range []struct {
		name, tool, old, next string
		missing, outside      bool
	}{
		{name: "replacement", tool: "edit_file", old: "abc", next: "abd"},
		{name: "partial deletion", tool: "edit_file", old: "abc", next: "ab"},
		{name: "full deletion", tool: "edit_file", old: "abc", next: ""},
		{name: "reordering", tool: "edit_file", old: "ab", next: "ba"},
		{name: "clipped prefix trap", tool: "edit_file", old: longOld, next: longOld[:1000] + "comment"},
		{name: "whole file append", tool: "write_file", old: "abc", next: "prefix abc suffix plus"},
		{name: "new file", tool: "write_file", next: "new file", missing: true},
		{name: "delete file", tool: "delete_file", old: "abc"},
		{name: "sandbox outside insertion", tool: "edit_file", old: "abc", next: "abc plus", outside: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			l := newAssistantLoop(t, dir)
			l.tainted = true
			if tc.outside {
				dir = t.TempDir()
			}
			path, before := filepath.Join(dir, "file"), "prefix "+tc.old+" suffix"
			if !tc.missing {
				assistantDisk(t, path, before)
			}
			reviews, asks, events := 0, 0, &assistantEvents{}
			l.spec.Sink = events.sink
			l.spec.Assistant.Review = func(_ context.Context, ask AssistantAsk) (map[string]float64, error) {
				reviews++
				if ask.Tool != tc.tool || ask.Path != path {
					t.Error("wrong review target", ask)
				}
				return map[string]float64{"destructive": .9}, nil
			}
			l.spec.Assistant.Ask = func(context.Context, AssistantAsk) string { asks++; return "deny" }
			assistantTool(t, l, tc.tool, ruleWriteArgs(tc.tool, path, tc.old, tc.next), "tool_denied:")
			loopEqual(t, []int{reviews, asks, len(events.reviews)}, []int{1, 1, 1})
			loopEqual(t, events.reviews[0]["blocked"], true)
			if tc.missing {
				_, err := os.Stat(path)
				loopEqual(t, os.IsNotExist(err), true)
			} else {
				assistantContents(t, path, before)
			}
			files, err := assistantIndex(l.spec.Assistant.UndoDir)
			loopEqual(t, err, nil)
			loopEqual(t, len(files), 0)
		})
	}
}

func assistantInsertInvalid(t *testing.T) {
	for _, tc := range []struct {
		name, before, old, errorText string
		missing                      bool
		extra                        map[string]any
	}{
		{name: "empty old", before: "abc", errorText: "old text must occur exactly once"},
		{name: "duplicate old", before: "abc abc", old: "abc", errorText: "old text must occur exactly once"},
		{name: "missing file", old: "abc", missing: true},
		{name: "replace all", before: "abc", old: "abc", errorText: `unknown argument "replace_all"`, extra: map[string]any{"replace_all": true}},
		{name: "multiple edits with deletion", before: "abc def", old: "abc", errorText: `unknown argument "edits"`, extra: map[string]any{
			"edits": []map[string]string{{"old": "abc", "new": "abc plus"}, {"old": "def", "new": ""}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			l := newAssistantLoop(t, dir)
			l.tainted = true
			path := filepath.Join(dir, "file")
			if !tc.missing {
				assistantDisk(t, path, tc.before)
			}
			reviews, asks, events := 0, 0, &assistantEvents{}
			l.spec.Sink = events.sink
			l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
				reviews++
				return map[string]float64{"destructive": .9}, nil
			}
			l.spec.Assistant.Ask = func(context.Context, AssistantAsk) string { asks++; return "deny" }
			args := ruleWriteArgs("edit_file", path, tc.old, tc.old+" plus")
			for key, value := range tc.extra {
				args[key] = value
			}
			out := assistantTool(t, l, "edit_file", args, "tool_error:")
			if !strings.Contains(out, tc.errorText) {
				t.Fatalf("%s: want %s", out, tc.errorText)
			}
			loopEqual(t, []int{reviews, asks, len(events.reviews)}, []int{0, 0, 0})
			if tc.missing {
				_, err := os.Stat(path)
				loopEqual(t, os.IsNotExist(err), true)
			} else {
				assistantContents(t, path, tc.before)
			}
			files, err := assistantIndex(l.spec.Assistant.UndoDir)
			loopEqual(t, err, nil)
			loopEqual(t, len(files), 0)
		})
	}
}

func assistantInsertDecisions(t *testing.T) {
	dir := t.TempDir()
	l := newAssistantLoop(t, dir)
	l.spec.Assistant.Policy.Rules = []AssistantRule{
		{Kind: "run", Target: []string{"ask"}, Action: "ask"},
		{Kind: "run", Target: []string{"deny"}, Action: "deny"},
	}
	for _, tainted := range []bool{false, true} {
		for _, insert := range []bool{false, true} {
			t.Run(fmt.Sprintf("tainted=%t/insert=%t", tainted, insert), func(t *testing.T) {
				l.tainted = tainted
				for _, tc := range []struct {
					action AssistantAction
					want   string
				}{
					{AssistantAction{Kind: "write", Path: filepath.Join(dir, "file")}, "allow"},
					{AssistantAction{Kind: "write", Path: filepath.Join(dir, "file"), Large: true}, "review"},
					{AssistantAction{Kind: "write", Path: filepath.Join(t.TempDir(), "file")}, "review"},
					{AssistantAction{Kind: "run", Argv: []string{"ask"}}, "ask"},
					{AssistantAction{Kind: "run", Argv: []string{"deny"}}, "deny"},
				} {
					tc.action.Insert = insert
					want := tc.want
					if tainted && !insert && want == "allow" {
						want = "review"
					}
					loopEqual(t, Decide(l.spec.Assistant.Policy, tc.action), tc.want)
					loopEqual(t, l.assistantDecision(tc.action), want)
				}
			})
		}
	}
}
