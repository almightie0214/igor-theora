package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestCompaction(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"CompactionUsesMeasuredInput", checkCompactionUsesMeasuredInput},
		{"CompactionMeasuresWholeRequest", checkCompactionMeasuresWholeRequest},
		{"CompactionKeepsCallPairs", checkCompactionKeepsCallPairs},
		{"CompactionFailsWhenProtectedOrUnchanged", checkCompactionFailsWhenProtectedOrUnchanged},
		{"CompactionFitsTargetWindow", checkCompactionFitsTargetWindow},
		{"CompactionSplitsDeltas", checkCompactionSplitsDeltas},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

// refuseWindow is the refusal fileProvider gives when the chosen target's own
// window is smaller than the request, and a zero response otherwise.
func refuseWindow(req codex.Request, window int) (codex.Response, error) {
	if window > 0 && req.NeedsWindow > window {
		return codex.Response{}, &codex.ErrWindowTooSmall{Provider: req.Provider, Model: req.Model, ContextTokens: window}
	}
	return codex.Response{}, nil
}

// narrowWindow refuses the request for a window no matter what it needs, which
// is what a fixture uses when the conversation must be small on purpose.
func narrowWindow(window int) (codex.Response, error) {
	return codex.Response{}, &codex.ErrWindowTooSmall{Provider: "codex", Model: "test-model", ContextTokens: window}
}

func compactionNote(data json.RawMessage) map[string]any {
	var value struct {
		Compaction map[string]any `json:"compaction"`
	}
	if json.Unmarshal(data, &value) != nil {
		return nil
	}
	return value.Compaction
}

func checkCompactionUsesMeasuredInput(t *testing.T) {
	t.Parallel()
	// An unmeasured conversation carries no window requirement, so even a small
	// target receives it; the refusal judgment waits for the measure (§7.5).
	s, _ := compactionSpec(t, 500000, 700000)
	s.Prior.CharsPerToken = 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if req.NeedsWindow != 0 {
			t.Fatalf("unmeasured request required window %d", req.NeedsWindow)
		}
		r := response(call("submit", `{"summary":"done","tests_run":[]}`))
		r.Usage.Input = requestChars(req) / 4
		return r, nil
	})
	if r, err := Run(context.Background(), s); err != nil || r.Kind != "submit" {
		t.Fatalf("kind=%s err=%v", r.Kind, err)
	}
	// The requirement is the items at the start line plus the fixed prompt's
	// share, so growing instructions grows it by that share (§7.5).
	t.Run("request window", func(t *testing.T) {
		items := compactionPacket()
		items[0].Text += strings.Repeat("x", 1000000-inputChars(items))
		l := loop{spec: Spec{ContextTokens: 500000}}
		l.result.Conversation.Items = items
		if l.requestWindow(codex.Request{Items: items}) != 0 {
			t.Fatal("unmeasured conversation required a window")
		}
		l.result.Conversation.MeasureInput(codex.Request{Items: items}, 250000)
		l.result.Conversation.MeasureInput(codex.Request{Items: items}, 0)
		l.result.Conversation.MeasureInput(codex.Request{}, 1)
		if l.result.Conversation.CharsPerToken != 4 {
			t.Fatal("last positive measure lost")
		}
		req := codex.Request{Items: items}
		measured := l.requestWindow(req)
		if measured != 500001 {
			t.Fatalf("window = %d, want 500001", measured)
		}
		grown := req
		grown.Instructions = strings.Repeat("i", 400)
		if delta := l.requestWindow(grown) - measured; delta != 100 {
			t.Fatalf("instructions added %d to the window, want 100", delta)
		}
		l.result.Conversation.CharsPerToken = 0
		if l.requestWindow(req) != 0 {
			t.Fatal("unmeasured conversation required a window")
		}
	})
}

func checkCompactionMeasuresWholeRequest(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t)
	s.ContextTokens = 500000
	roleText := "# Whole-request role contract\n"
	roleText += strings.Repeat("i", 60000-len(roleText))
	putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "agent.md"), roleText)
	s.Packet = strings.Repeat("p", 300)
	if err := os.WriteFile(filepath.Join(s.Worktree, "large"), []byte(strings.Repeat("x", 20000)), 0600); err != nil {
		t.Fatal(err)
	}
	var requests []codex.Request
	deltas := 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		requests = append(requests, req)
		if CheckpointRequest(req) {
			deltas++
			return deltaResponse(`{"notes":["unexpected"]}`), nil
		}
		var r codex.Response
		if len(requests) == 1 {
			if !strings.Contains(req.Instructions, roleText) {
				t.Fatal("first request did not carry the role file instructions")
			}
			r = response(call("read_file", `{"path":"large"}`))
		} else {
			output := 0
			for _, item := range req.Items {
				if checkpointMessage(item) {
					t.Fatal("checkpoint message on a request below the start line")
				}
				if item.Kind == "function_call_output" {
					output += len(item.Output)
				}
			}
			if output < 20000 {
				t.Fatalf("tool result has %d chars", output)
			}
			// The ratio comes from the previous response's whole-request measure, so
			// the requirement counts the fixed prompt as well (§7.5). An items-only
			// measure would yield a smaller requirement.
			prev := requests[len(requests)-2]
			ratio := float64(requestChars(prev)) / float64(requestChars(prev)/4)
			fixed := float64(requestChars(req) - inputChars(req.Items))
			want := int(math.Floor(float64(inputChars(req.Items))/(ratio*compactionHighWater)+fixed/ratio)) + 1
			if req.NeedsWindow != want {
				t.Fatalf("needs window %d, want %d", req.NeedsWindow, want)
			}
			if itemsOnly := int(math.Floor(float64(inputChars(req.Items))/(ratio*compactionHighWater))) + 1; req.NeedsWindow <= itemsOnly {
				t.Fatalf("needs window %d counts no fixed prompt (items only %d)", req.NeedsWindow, itemsOnly)
			}
			r = response(call("submit", `{"summary":"done","tests_run":[]}`))
		}
		r.Usage.Input = requestChars(req) / 4
		return r, nil
	})
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || deltas != 0 || len(requests) != 2 {
		t.Fatalf("kind=%s requests=%d deltas=%d err=%v", r.Kind, len(requests), deltas, err)
	}
}

func checkCompactionKeepsCallPairs(t *testing.T) {
	t.Parallel()
	for _, parallel := range []bool{false, true} {
		t.Run(fmt.Sprint(parallel), func(t *testing.T) {
			items := compactionPacket()
			items = append(items, compactionExchange("old-a", 1000)...)
			oldEnd := len(items)
			if parallel {
				// A second call in the same response, followed by guidance between
				// results (the loop's progress warning can produce this order).
				items = append(items[:4], codex.Item{Kind: "function_call", CallID: "old-b", Name: "search", Arguments: `{}`}, items[4])
				items = append(items, codex.Item{Kind: "message", Role: "user", Text: "같은 호출을 반복하고 있다"},
					codex.Item{Kind: "function_call_output", CallID: "old-b", Output: "result"})
				oldEnd = len(items)
			}
			items = append(items, compactionExchange("new-a", 10)...)
			// Two parallel calls in the latest complete response must both stay.
			if parallel {
				lastOutput := items[len(items)-1]
				items = append(items[:len(items)-1], codex.Item{Kind: "function_call", CallID: "new-b", Name: "search", Arguments: `{}`}, lastOutput,
					codex.Item{Kind: "function_call_output", CallID: "new-b", Output: "new result"})
			}
			plan, err := planCompaction(items, 1500, 2.4)
			if err != nil {
				t.Fatal(err)
			}
			gone := make(map[int]bool)
			for _, index := range plan.Removed {
				gone[index] = true
			}
			for index := 1; index < oldEnd; index++ {
				if items[index].Role != "user" && !gone[index] {
					t.Fatalf("old response item %d was separated from its group", index)
				}
			}
			for index := oldEnd; index < len(items); index++ {
				if gone[index] {
					t.Fatalf("latest complete group item %d removed", index)
				}
			}
			assertCompactionPairs(t, items, plan)
		})
	}
}

func checkCompactionFailsWhenProtectedOrUnchanged(t *testing.T) {
	t.Parallel()
	for _, items := range [][]codex.Item{
		{{Kind: "message", Role: "user", Text: "packet"}, {Kind: "message", Role: "assistant", Text: "latest"}},
		{{Kind: "message", Role: "user", Text: strings.Repeat("x", 40000)}, {Kind: "message", Role: "assistant", Text: "latest"}},
	} {
		if _, err := planCompaction(items, 50000, 2.4); err == nil {
			t.Fatal("protected/no removable input accepted")
		}
	}
	items := []codex.Item{{Kind: "message", Role: "user", Text: "packet"}, {Kind: "message", Role: "assistant", Text: "old"}, {Kind: "message", Role: "assistant", Text: "latest"}}
	_, _, err := compactedItems(items, compactionPlan{Removed: []int{1}, Suffix: items[2:]}, checkpoint{}, 500000, 2.4)
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.Failure != "compaction_failed" || !strings.Contains(err.Error(), "did not reduce") {
		t.Fatalf("error=%v", err)
	}
}

// A target whose window cannot hold the request refuses it; the loop compacts
// for that window and sends again, and only a smaller window shrinks it again
// (§7.5).
func checkCompactionFitsTargetWindow(t *testing.T) {
	t.Parallel()
	t.Run("refusal compacts for that window", checkRefusalCompacts)
	t.Run("folded checkpoint matches the note", checkNoteCheckpointFolded)
	t.Run("small refusal then a large target stops compacting", checkRefusalThenLargeTarget)
	t.Run("same window again fails", checkSameWindowFails)
}

func checkRefusalCompacts(t *testing.T) {
	s, _ := compactionSpec(t, 500000, 700000)
	normal, deltas := 0, 0
	var notes []map[string]any
	var sent []codex.Request
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		sent = append(sent, req)
		if CheckpointRequest(req) {
			deltas++
			return deltaResponse(`{"notes":["fitted"]}`), nil
		}
		normal++
		if normal == 1 {
			if req.NeedsWindow <= 300000 {
				t.Fatalf("fixture does not need a larger window: %d", req.NeedsWindow)
			}
			return narrowWindow(300000)
		}
		if normal != 2 || req.NeedsWindow > 300000 || !checkpointMessage(req.Items[1]) {
			t.Fatalf("resent request needs %d", req.NeedsWindow)
		}
		return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
	})
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note {
			if note := compactionNote(data); note != nil {
				notes = append(notes, note)
			}
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || len(notes) != 1 || deltas != 1 {
		t.Fatalf("kind=%s notes=%d deltas=%d err=%v", r.Kind, len(notes), deltas, err)
	}
	note := notes[0]
	if note["context_tokens"] != float64(300000) || note["chunks"] != float64(1) {
		t.Fatalf("note = %+v", note)
	}
	// The start line is the window left after the fixed prompt, at 50%.
	base := itemWindow(sent[0], 300000, 2.4)
	if note["start_tokens"] != float64(int(float64(base)*compactionHighWater)) {
		t.Fatalf("start_tokens = %v, base %d", note["start_tokens"], base)
	}
	// The note quotes the checkpoint the conversation actually carries (§7.5).
	assertNoteCheckpoint(t, note, r.Conversation.Items)
}

// assertNoteCheckpoint checks that the note's checkpoint is the one the
// compacted conversation carries, so trimming is visible in the note.
func assertNoteCheckpoint(t *testing.T, note map[string]any, items []codex.Item) {
	if len(items) < 2 || !strings.HasPrefix(items[1].Text, "# Checkpoint\n") {
		t.Fatal("compacted conversation has no checkpoint message")
	}
	carried, err := json.Marshal(note["checkpoint"])
	if err != nil {
		t.Fatal(err)
	}
	var fromNote, fromItems checkpoint
	if err := json.Unmarshal(carried, &fromNote); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(items[1].Text[len("# Checkpoint\n"):]), &fromItems); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromNote, fromItems) {
		t.Fatalf("note checkpoint = %s; conversation checkpoint = %s", carried, items[1].Text)
	}
}

// A prior checkpoint large enough to need many folds: the note must quote the
// trimmed checkpoint the conversation carries, not the untrimmed merge (§7.5).
func checkNoteCheckpointFolded(t *testing.T) {
	s, _ := compactionSpec(t, 20000, 1000)
	s.Prior.CharsPerToken = 2.4
	prior := checkpoint{Generation: 3}
	for i := 0; i < 60; i++ {
		prior.Commands = append(prior.Commands, checkpointCommand{CallID: fmt.Sprintf("c-%02d", i), Argv: []string{"go", "test", "./core/agent"}, Exit: 0})
	}
	body, err := json.Marshal(prior)
	if err != nil {
		t.Fatal(err)
	}
	items := []codex.Item{s.Prior.Items[0], {Kind: "message", Role: "user", Text: "# Checkpoint\n" + string(body)}}
	items = append(items, compactionExchange("old-a", 90000)...)
	s.Prior.Items = append(items, codex.Item{Kind: "message", Role: "assistant", Text: "latest"})
	normal, deltas := 0, 0
	var note map[string]any
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			deltas++
			return deltaResponse(`{"notes":["folded"]}`), nil
		}
		normal++
		if normal == 1 {
			return narrowWindow(20000)
		}
		return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
	})
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note {
			if value := compactionNote(data); value != nil {
				note = value
			}
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || note == nil || deltas != 1 {
		t.Fatalf("kind=%s deltas=%d note=%v err=%v", r.Kind, deltas, note != nil, err)
	}
	// The fixture must actually fold: 60 entries cannot fit the checkpoint cap.
	commands := note["checkpoint"].(map[string]any)["commands"].([]any)
	if len(commands) >= len(prior.Commands) {
		t.Fatalf("fixture did not trim: %d commands kept", len(commands))
	}
	if len(commands) < 2 || commands[0].(map[string]any)["count"] == nil {
		t.Fatalf("folded commands = %v", commands)
	}
	assertNoteCheckpoint(t, note, r.Conversation.Items)
}

// A small target refusing the request makes the loop compact once; when the
// conversation grows past that small window and only the large target takes it,
// no second compaction happens (§0 assertion 2).
func checkRefusalThenLargeTarget(t *testing.T) {
	s, _ := compactionSpec(t, 500000, 700000)
	normal, deltas := 0, 0
	var notes []map[string]any
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			deltas++
			return deltaResponse(`{"notes":["fitted"]}`), nil
		}
		normal++
		if normal == 1 {
			// The small target cannot take the conversation as it is.
			return refuseWindow(req, 300000)
		}
		// The large target answers like fileProvider: it refuses only what does
		// not fit its own window, so the loop cannot pass by comparing start
		// lines instead of the answering target's window.
		if _, err := refuseWindow(req, 500000); err != nil {
			t.Fatalf("large target refused request %d: %d needed", normal, req.NeedsWindow)
		}
		if normal == 2 {
			if req.NeedsWindow > 300000 {
				t.Fatalf("compacted request still needs %d", req.NeedsWindow)
			}
			// A large assistant message grows the conversation past the small
			// target's window before the next request.
			return response(codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("a", 400000)}, call("read_file", `{"path":"file.go"}`)), nil
		}
		// Only the small target's window is exceeded, so a loop that kept
		// the refused window instead of the answering target's would compact
		// again here.
		if req.NeedsWindow <= 300000 {
			t.Fatalf("grown request needs %d, so the small target would take it", req.NeedsWindow)
		}
		return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
	})
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note {
			if note := compactionNote(data); note != nil {
				notes = append(notes, note)
			}
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || normal != 3 {
		t.Fatalf("kind=%s normal=%d err=%v", r.Kind, normal, err)
	}
	// Exactly one compaction for the one refusal; a larger later window neither
	// compacts again nor takes a smaller target's place.
	if len(notes) != 1 || deltas != 1 {
		t.Fatalf("notes=%d deltas=%d", len(notes), deltas)
	}
	if notes[0]["context_tokens"] != float64(300000) {
		t.Fatalf("note = %+v", notes[0])
	}
}

func checkSameWindowFails(t *testing.T) {
	s, _ := compactionSpec(t, 500000, 700000)
	normal, deltas := 0, 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			deltas++
			return deltaResponse(`{"notes":["fitted"]}`), nil
		}
		normal++
		return narrowWindow(300000)
	})
	_, err := Run(context.Background(), s)
	assertFailure(t, err, "compaction_failed")
	if normal != 2 || deltas != 1 {
		t.Fatalf("normal=%d deltas=%d", normal, deltas)
	}
}

// A delta request refused for its own window is split at group boundaries, and
// each chunk carries the merged summary of the chunks before it (§7.5).
func checkCompactionSplitsDeltas(t *testing.T) {
	t.Parallel()
	t.Run("chunks in group order", checkSplitChunks)
	t.Run("one group too large fails", checkGroupTooLarge)
	t.Run("budget stops before the second chunk", checkBudgetBetweenChunks)
	t.Run("provider failure keeps the pairs", checkSplitChunkFailure)
}

// splitSpec is a conversation whose compaction removes two of three causal
// groups, so a summary target can be asked to split them at that boundary.
func splitSpec(t *testing.T) Spec {
	s, _ := compactionSpec(t, 200000, 1000)
	s.Prior.CharsPerToken = 3.5
	items := []codex.Item{s.Prior.Items[0]}
	for _, id := range []string{"old-a", "old-b", "old-c"} {
		items = append(items, compactionExchange(id, 90000)...)
	}
	s.Prior.Items = append(items, codex.Item{Kind: "message", Role: "assistant", Text: "latest"})
	return s
}

func checkSplitChunks(t *testing.T) {
	s := splitSpec(t)
	items := append([]codex.Item(nil), s.Prior.Items...)
	normal, chunks := 0, 0
	var deltaRequests []codex.Request
	var note map[string]any
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if !CheckpointRequest(req) {
			normal++
			if normal == 1 {
				return narrowWindow(200000)
			}
			return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
		}
		deltaRequests = append(deltaRequests, req)
		// The whole removal does not fit the summary target's window; one group
		// at a time does.
		if req.NeedsWindow > 65000 {
			return refuseWindow(req, 65000)
		}
		chunks++
		return deltaResponse(fmt.Sprintf(`{"decisions":["chunk %d"]}`, chunks)), nil
	})
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == Note {
			if value := compactionNote(data); value != nil {
				note = value
			}
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || note == nil || chunks != 2 {
		t.Fatalf("kind=%s chunks=%d note=%v err=%v", r.Kind, chunks, note != nil, err)
	}
	if note["chunks"] != float64(chunks) || note["context_tokens"] != float64(200000) {
		t.Fatalf("note = %+v", note)
	}
	// Each answered chunk after the first carries the chunks before it.
	assertChunkHistory(t, deltaRequests[1:])
	// The chunks together remove each item of every removed group exactly once,
	// in the conversation's order (§7.5).
	want := removedRecords(t, items, deltaRequests[0], 200000)
	if got := chunkRecords(t, deltaRequests[1:]); !reflect.DeepEqual(got, want) {
		t.Fatalf("removed records = %v, want %v", got, want)
	}
	// The merged decisions keep the chunk order and nothing else.
	merged := note["checkpoint"].(map[string]any)["decisions"].([]any)
	if !reflect.DeepEqual(merged, []any{"chunk 1", "chunk 2"}) {
		t.Fatalf("merged decisions = %v", merged)
	}
}

// removedRecords lists the item identities of the whole removal the first
// summary request asked for, so the split chunks can be checked against it.
func removedRecords(t *testing.T, items []codex.Item, whole codex.Request, window int) []string {
	base := itemWindow(whole, window, 3.5)
	plan, err := planCompaction(items, base, 3.5)
	if err != nil {
		t.Fatal(err)
	}
	var records []string
	for _, index := range plan.Removed {
		records = append(records, itemIdentity(items[index]))
	}
	if len(records) == 0 {
		t.Fatal("fixture removes nothing")
	}
	return records
}

func itemIdentity(item codex.Item) string {
	return strings.Join([]string{item.Kind, item.CallID, item.Text, item.Output}, "|")
}

// chunkRecords lists the answered chunks' removed records in the order the
// summary requests carried them.
func chunkRecords(t *testing.T, requests []codex.Request) []string {
	var records []string
	for _, req := range requests {
		_, list := checkpointSections(t, req.Items[0].Text)
		if len(list) == 0 {
			t.Fatal("empty chunk")
		}
		for _, record := range list {
			records = append(records, strings.Join([]string{record["kind"], record["call_id"], record["text"], record["output"]}, "|"))
		}
	}
	return records
}

// assertChunkHistory checks that each answered chunk receives the merged summary
// of the chunks before it. The first entry is the refused whole-removal request.
func assertChunkHistory(t *testing.T, requests []codex.Request) {
	for i, req := range requests {
		prior, _ := checkpointSections(t, req.Items[0].Text)
		if i == 0 {
			if string(prior) != "null" {
				t.Fatalf("first summary prior = %s", prior)
			}
			continue
		}
		if !strings.Contains(string(prior), fmt.Sprintf("chunk %d", i)) {
			t.Fatalf("chunk %d prior = %s", i+1, prior)
		}
	}
}

func checkGroupTooLarge(t *testing.T) {
	s, _ := compactionSpec(t, 200000, 400000)
	s.Prior.CharsPerToken = 3.5
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			return narrowWindow(100)
		}
		return narrowWindow(200000)
	})
	_, err := Run(context.Background(), s)
	assertFailure(t, err, "compaction_failed")
}

func checkBudgetBetweenChunks(t *testing.T) {
	s := splitSpec(t)
	s.Limits.MaxTotalTokens = 10
	normal := 0
	var events []EventRecord
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			if req.NeedsWindow > 65000 {
				return refuseWindow(req, 65000)
			}
			r := deltaResponse(`{"decisions":["one"]}`)
			r.Usage = codex.Usage{Input: 5, Output: 50}
			return r, nil
		}
		normal++
		if normal == 1 {
			return narrowWindow(200000)
		}
		return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
	})
	s.Sink = func(kind string, data json.RawMessage) error {
		events = append(events, EventRecord{Kind: kind, Payload: string(data)})
		return nil
	}
	r, err := Run(context.Background(), s)
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.Failure != "budget_exhausted" || runErr.Budget != "limit" {
		t.Fatalf("error = %v", err)
	}
	if r.Usage.Input != 5 || r.Usage.Output != 50 {
		t.Fatalf("usage = %+v", r.Usage)
	}
	assertCompactionOrder(t, events, false)
}

func checkSplitChunkFailure(t *testing.T) {
	s := splitSpec(t)
	s.Limits.MaxTotalTokens = 1000000
	normal, chunks := 0, 0
	var events []EventRecord
	cause := errors.New("provider down")
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			if req.NeedsWindow > 65000 {
				return refuseWindow(req, 65000)
			}
			chunks++
			if chunks == 1 {
				return deltaResponse(`{"decisions":["one"]}`), nil
			}
			return codex.Response{}, cause
		}
		normal++
		if normal == 1 {
			return narrowWindow(200000)
		}
		return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
	})
	s.Sink = func(kind string, data json.RawMessage) error {
		events = append(events, EventRecord{Kind: kind, Payload: string(data)})
		return nil
	}
	_, err := Run(context.Background(), s)
	if !errors.Is(err, cause) || chunks < 2 {
		t.Fatalf("error = %v chunks=%d", err, chunks)
	}
	assertCompactionOrder(t, events, true)
}

// assertCompactionOrder checks that a failed compaction emitted no success note
// and kept its delta pairs in request/response order.
func assertCompactionOrder(t *testing.T, events []EventRecord, secondRequest bool) {
	var kinds []string
	for _, event := range events {
		if event.Kind == Note && strings.Contains(event.Payload, `"compaction":`) {
			t.Fatalf("successful compaction note: %s", event.Payload)
		}
		if event.Kind == ModelRequest || event.Kind == ModelResponse {
			kinds = append(kinds, event.Kind)
		}
	}
	// The refused main request, the refused whole-removal summary request, the
	// first chunk's pair, and then either nothing or the second chunk's request.
	want := []string{ModelRequest, ModelRequest, ModelRequest, ModelResponse}
	if secondRequest {
		want = append(want, ModelRequest)
	}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", kinds, want)
	}
}

// measuredProvider answers with a scripted response, measuring whole-request chars.
type measuredProvider func(codex.Request) codex.Response

func (p measuredProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	return p(req), nil
}

// windowProvider answers or refuses like fileProvider does for its own target.
type windowProvider func(codex.Request) (codex.Response, error)

func (p windowProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	return p(req)
}

func assertCompactionPairs(t *testing.T, items []codex.Item, plan compactionPlan) {
	gone := make(map[int]bool)
	for _, index := range plan.Removed {
		gone[index] = true
	}
	calls := make(map[string]bool)
	for index, item := range items {
		if item.Kind == "function_call" {
			calls[item.CallID] = gone[index]
		}
	}
	for index, item := range items {
		if item.Kind == "function_call_output" && calls[item.CallID] != gone[index] {
			t.Fatalf("call %s and output split", item.CallID)
		}
	}
}

func compactionExchange(id string, size int) []codex.Item {
	return []codex.Item{
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque"}`)},
		{Kind: "message", Role: "assistant", Text: "reading"},
		{Kind: "function_call", CallID: id, Name: "read_file", Arguments: `{"path":"file.go"}`},
		{Kind: "function_call_output", CallID: id, Output: strings.Repeat("界", size)},
	}
}

func compactionPacket() []codex.Item {
	return []codex.Item{{Kind: "message", Role: "user", Text: "packet"}}
}
