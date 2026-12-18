package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A numbered read can be reused for an edit without resending the original.
// The CLI must report the work without exporting the source text.
func TestChatMeasuredPatch(t *testing.T) {
	t.Parallel()
	repo := projectRepo(t)
	const name = "private-title.txt"
	path := filepath.Join(repo, name)
	const original = "duplicate\r\nold title\r\nunchanged\r\nduplicate\r\nlast"
	testdir.Write(t, path, original)
	provider := make(chatProvider)
	s := chatControlled(t, repo, provider)
	s.call("PUT", s.path+"/mode", map[string]string{"mode": "auto"}, 200)
	const prompt = "Edit the selected title and remove the second duplicate."
	s.sendMessage(s.path, prompt)
	testdir.Write(t, filepath.Join(repo, "withheld.txt"), "unchanged secret note")
	s.call("POST", "/api/permissions", map[string]string{"project": repo, "action": "read", "target": "withheld.txt", "effect": "ask"}, 200)
	find := testdir.Call("search", "pattern", "unchanged", "glob", "*.txt")
	read := testdir.Call("read", "path", name, "start_line", 2, "end_line", 4)
	reply := testdir.Reply(find, read)
	reply.ReasoningTokens = new(17)
	reply.Usage.Input, reply.Usage.Output = 456, 55
	receive(t, provider, s.events, "read source").reply <- reply
	s.call("POST", s.chatAskPath("search"), map[string]string{"decision": "deny"}, 200)
	next := receive(t, provider, s.events, "apply patch")
	if strings.Contains(testdir.ToolOutput(next.input, find.CallID), "secret note") {
		t.Fatal("search included a denied file")
	}
	text := testdir.ToolOutput(next.input, read.CallID)
	_, tail, ok := strings.Cut(text, "read_id=")
	var id int
	if _, err := fmt.Sscanf(tail, "%d", &id); !ok || err != nil || !strings.Contains(text, "4:duplicate") {
		t.Fatalf("missing read reference: %q", text)
	}
	makePatch := func(to int) []map[string]any {
		return []map[string]any{
			{"start_line": 2, "end_line": 2, "new": "new title\nsubtitle"},
			{"start_line": to, "end_line": to, "new": ""},
		}
	}
	patch := func(to int) string {
		call := testdir.Call("edit", "path", name, "read_id", id, "patch", makePatch(to))
		next.reply <- testdir.Reply(call)
		next = receive(t, provider, s.events, "patch result")
		return testdir.ToolOutput(next.input, call.CallID)
	}
	if msg := patch(5); !strings.HasPrefix(msg, "error:") || !strings.Contains(msg, "lines 2-4") {
		t.Fatal("edited a line outside the read")
	}
	changed := strings.Replace(original, "duplicate\r\nlast", "revised\r\nlast", 1)
	testdir.Write(t, path, changed)
	if !strings.HasPrefix(patch(4), "error:") {
		t.Fatal("overwrote a stale line")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != changed {
		t.Fatalf("partial change: %q %v", b, err)
	}
	testdir.Write(t, path, original)
	apply := testdir.Call("edit", "path", name, "read_id", id, "patch", makePatch(4))
	after := testdir.Call("read", "path", name)
	next.reply <- testdir.Reply(apply, after)
	next = receive(t, provider, s.events, "read after edit")
	if out := testdir.ToolOutput(next.input, after.CallID); !strings.HasPrefix(out, "duplicate\r\nnew title\r\nsubtitle\r\nunchanged\r\nlast") {
		t.Fatalf("wrong edit result: %q", out)
	}
	next.reply <- testdir.Text("Done.")
	s.chatFinish(prompt)
	checkMeasurements(t, s)
}

func checkMeasurements(t *testing.T, s *chatSession) {
	t.Helper()
	path := oneArchivePath(t, s.home, "projects", "*", "conversations", filepath.Base(s.path), "transcript.jsonl")
	raw, err := childCLI(t, s.home, testdir.New(t), "", "measure", path).CombinedOutput()
	if err != nil {
		t.Fatalf("measure: %s %v", raw, err)
	}
	if strings.Contains(string(raw), "private-title") || strings.Contains(string(raw), "subtitle") {
		t.Fatal("leaked edit content")
	}
	var rows []measuredReply
	if err = json.Unmarshal(raw, &rows); err != nil || len(rows) != 6 {
		t.Fatalf("measure: %s %v", raw, err)
	}
	if rows[0].Reasoning != nil {
		t.Fatal("missing reasoning was treated as a measurement")
	}
	checkQueryTiming(t, rows[1])
	checkPatchTiming(t, rows[4])
	checkFileMeasures(t, rows[1], rows[4])
}

type measuredReply struct {
	Reasoning *int `json:"reasoning_tokens"`
	Timing    struct {
		Start, End time.Time
		First      time.Time `json:"first_tool"`
	}
	Tools []struct {
		Name      string
		FileID    int `json:"file_id"`
		FirstLine int `json:"first_line"`
		LastLine  int `json:"last_line"`
		Timing    struct{ Start, End time.Time }
		Edit      *struct {
			Old    int `json:"old_bytes"`
			New    int `json:"new_bytes"`
			Ranges int `json:"patch_ranges"`
		}
	}
}

func checkQueryTiming(t *testing.T, r measuredReply) {
	t.Helper()
	if r.Reasoning == nil || *r.Reasoning != 17 || len(r.Tools) != 2 || r.Timing.Start.IsZero() || r.Timing.First.Before(r.Timing.Start) || r.Timing.End.Before(r.Timing.First) {
		t.Fatal("missing stream timings or reasoning usage")
	}
	a, b := r.Tools[0], r.Tools[1]
	if a.Name != "search" || b.Name != "read" || a.Timing.Start.Before(r.Timing.End) || b.Timing.Start.Before(r.Timing.End) {
		t.Fatal("queries ran before the reply finished or changed order")
	}
	if a.Timing.End.Before(b.Timing.Start) || b.Timing.End.Before(a.Timing.Start) {
		t.Fatal("the independent read and search did not overlap")
	}
}

func checkPatchTiming(t *testing.T, r measuredReply) {
	t.Helper()
	pair := r.Tools
	if len(pair) != 2 || pair[0].Edit == nil || pair[0].Edit.Ranges != 2 || pair[0].Edit.Old != 0 || pair[0].Edit.New != len("new title\nsubtitle") || pair[1].Timing.Start.Before(pair[0].Timing.End) {
		t.Fatal("invalid edit measurement or read crossed a write")
	}
}

func checkFileMeasures(t *testing.T, query, modified measuredReply) {
	t.Helper()
	read, edit, after := query.Tools[1], modified.Tools[0], modified.Tools[1]
	if read.FirstLine != 2 || read.LastLine != 4 || after.FirstLine != 0 || after.LastLine != 0 {
		t.Fatal("cannot distinguish range and full reads")
	}
	if read.FileID == 0 || read.FileID != edit.FileID || read.FileID != after.FileID || query.Tools[0].FileID != 0 {
		t.Fatal("cannot correlate the two reads and the intervening edit")
	}
}
