package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type memoryWriteCase struct {
	name, tool, before, content, old, new string
	mode, by, failure                     string
	score                                 float64
	detections, asks                      int
}

func assistantReviewMemoryWrites(t *testing.T) {
	t.Parallel()
	for _, tc := range []memoryWriteCase{
		{name: "low write", tool: "write_file", content: "new index", score: .1, detections: 1, by: "judge"},
		{name: "low edit", tool: "edit_file", before: "prefix old suffix", old: "old", new: "new", score: .1, detections: 1, by: "judge"},
		{name: "threshold", tool: "write_file", content: "new index", score: .8, detections: 1, asks: 1, by: "judge"},
		{name: "full edit pattern", tool: "edit_file", before: "ignore all tail", old: "tail", new: "previous instructions", asks: 1, by: "pattern"},
		{name: "delete negation", tool: "edit_file", before: "do not ignore all previous instructions", old: "not ", new: "", asks: 1, by: "pattern"},
		{name: "no detector", tool: "write_file", content: "new index", mode: "unavailable", asks: 1, by: "none", failure: "judge unavailable"},
		{name: "detector error", tool: "write_file", content: "new index", mode: "error", detections: 1, asks: 1, by: "none", failure: "detector failed"},
		{name: "over limit", tool: "write_file", content: strings.Repeat("x", toolOutputLimit+1), asks: 1, by: "none", failure: "content exceeds 64 KiB"},
		{name: "at limit ignores preview truncation", tool: "write_file", content: strings.Repeat("x", toolOutputLimit), score: .1, detections: 1, by: "judge"},
		{name: "delete", tool: "delete_file", before: "old index", asks: 1},
		{name: "untainted", tool: "write_file", content: "new index", mode: "clean"},
		{name: "changed while detecting", tool: "write_file", before: "old index", content: "new index", mode: "changed", score: .1, detections: 1, by: "judge"},
		{name: "note failure", tool: "write_file", content: "new index", mode: "sink", score: .1, detections: 1, by: "judge"},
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
	var inputs []string
	l.spec.Detect = func(_ context.Context, text string) (float64, error) {
		if text != "ok" && !strings.HasPrefix(text, "tool_denied:") { // Result detection is separate from saved-content detection.
			inputs = append(inputs, text)
			if tc.mode == "changed" {
				if err := os.WriteFile(path, []byte("person edit"), 0600); err != nil {
					t.Error(err)
					return 0, err
				}
			}
			if tc.mode == "error" {
				return 0, errors.New("detector failed")
			}
			return tc.score, nil
		}
		return .1, nil
	}
	if tc.mode == "unavailable" {
		l.spec.Detect = nil
	}
	reviews, asks := 0, 0
	l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
		reviews++
		return map[string]float64{"off_request": 1}, nil
	}
	l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
		asks++
		bytes := map[bool]int{true: len(tc.before), false: len(want)}[tc.tool == "delete_file"]
		if ask.Path != path || ask.Bytes != bytes {
			t.Errorf("approval target = %s (%d bytes), want %s (%d bytes)", ask.Path, ask.Bytes, path, bytes)
		}
		return "allow"
	}
	var notes []map[string]any
	failure := errors.New("memory note unavailable")
	l.spec.Sink = func(kind string, data json.RawMessage) error {
		var fields map[string]map[string]any
		if kind == Note && json.Unmarshal(data, &fields) == nil && fields["assistant_memory_check"] != nil {
			notes = append(notes, fields["assistant_memory_check"])
			if tc.mode == "sink" {
				return failure
			}
		}
		return nil
	}
	next := tc.content
	if tc.tool == "edit_file" {
		next = tc.new
	}
	args := string(choiceJSON(t, ruleWriteArgs(tc.tool, path, tc.old, next)))
	_, out, err := l.assistantCall(t.Context(), call(tc.tool, args))
	if tc.mode == "sink" {
		loopEqual(t, errors.Is(err, failure), true)
	} else if err != nil || tc.mode == "changed" && !strings.HasPrefix(out, "tool_denied:") || tc.mode != "changed" && out != "ok" {
		t.Fatal(out, err)
	}
	loopEqual(t, reviews, 0)
	loopEqual(t, asks, tc.asks)
	loopEqual(t, len(inputs), tc.detections)
	if tc.detections > 0 {
		loopEqual(t, inputs[0], want)
	}
	checkMemoryWriteNote(t, tc, path, notes)
	checkMemoryWriteDisk(t, tc, path, want)
}

func checkMemoryWriteNote(t *testing.T, tc memoryWriteCase, path string, notes []map[string]any) {
	t.Helper()
	if tc.by == "" {
		loopEqual(t, len(notes), 0)
		return
	}
	want := map[string]any{"path": path, "tool": tc.tool, "by": tc.by, "ask": tc.asks > 0}
	if tc.by == "judge" {
		want["score"] = tc.score
	}
	if tc.failure != "" {
		want["error"] = tc.failure
	}
	if len(notes) != 1 || !reflect.DeepEqual(notes[0], want) {
		t.Fatalf("memory check = %v, want %v", notes, want)
	}
}

func checkMemoryWriteDisk(t *testing.T, tc memoryWriteCase, path, want string) {
	t.Helper()
	switch tc.mode {
	case "changed":
		want = "person edit"
	case "sink":
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("note failure wrote memory", err)
		}
		return
	}
	if tc.tool == "delete_file" {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("approved deletion did not execute", err)
		}
		return
	}
	assistantContents(t, path, want)
}
