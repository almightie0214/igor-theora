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
	"time"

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
		{"CompactionPercent", checkCompactionPercent},
		{"CompactionSplitsDeltas", checkCompactionSplitsDeltas},
		{"look delivery across compaction", checkLookCompaction},
		{"initial request fits with RoundInPrior", checkInitialRequestFitsRoundInPrior},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func refuseWindow(req codex.Request, window int) (codex.Response, error) {
	if window > 0 && req.NeedsWindow > window {
		return codex.Response{}, &codex.ErrWindowTooSmall{Provider: req.Provider, Model: req.Model, ContextTokens: window}
	}
	return codex.Response{}, nil
}

// An unconditional refusal lets a deliberately small fixture exercise compaction.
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
	s, _ := compactionSpec(t, 500000, 700000)
	s.Prior.CharsPerToken = 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if req.NeedsWindow != 0 {
			err := fmt.Errorf("unmeasured request required window %d", req.NeedsWindow)
			t.Error(err)
			return codex.Response{}, err
		}
		r := response(call("submit", `{"summary":"done","tests_run":[]}`))
		r.Usage.Input = requestChars(req) / 4
		return r, nil
	})
	if r, err := Run(context.Background(), s); err != nil || r.Kind != "submit" {
		t.Fatalf("kind=%s err=%v", r.Kind, err)
	}
	t.Run("request window", func(t *testing.T) {
		items := compactionPacket()
		items[0].Text += strings.Repeat("x", 1000000-inputChars(items))
		l := loop{spec: Spec{ContextTokens: 500000, Limits: limitsWithDefaults(Limits{})}}
		l.result.Conversation.Items = items
		if l.requestWindow(codex.Request{Items: items}) != 0 {
			t.Fatal("unmeasured conversation required a window")
		}
		l.result.Conversation.MeasureInput(codex.Request{Items: items}, codex.Response{Usage: codex.Usage{Input: 250000}})
		l.result.Conversation.MeasureInput(codex.Request{Items: items}, codex.Response{})
		l.result.Conversation.MeasureInput(codex.Request{}, codex.Response{Usage: codex.Usage{Input: 1}})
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

func checkCompactionPercent(t *testing.T) {
	t.Parallel()
	for _, percent := range []int{0, 49, 50, 95, 96} {
		t.Run(fmt.Sprintf("limits %d", percent), func(t *testing.T) {
			limits := limitsWithDefaults(Limits{CompactionPercent: percent})
			want := percent
			if want == 0 {
				want = 50
			}
			if limits.CompactionPercent != want {
				t.Fatalf("percent = %d, want %d", limits.CompactionPercent, want)
			}
			if err := validateLimits(limits); (err != nil) != (want < 50 || want > 95) {
				t.Fatalf("percent %d: %v", percent, err)
			}
		})
	}
	s, _ := compactionSpec(t, 500000, 700000)
	var first []int
	for _, percent := range []int{50, 80} {
		t.Run(fmt.Sprintf("target at %d", percent), func(t *testing.T) {
			s.Limits.CompactionPercent = percent
			normal, deltas := 0, 0
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				if CheckpointRequest(req) {
					deltas++
					return deltaResponse(`{"notes":["fitted"]}`), nil
				}
				normal++
				if normal == 1 {
					first = append(first, req.NeedsWindow)
				}
				if r, err := refuseWindow(req, 400000); err != nil {
					return r, err
				}
				return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
			})
			r, err := Run(t.Context(), s)
			wantDeltas := 0
			if percent == 50 {
				wantDeltas = 1
			}
			if err != nil || r.Kind != "submit" || deltas != wantDeltas || normal != wantDeltas+1 {
				t.Fatalf("kind=%s normal=%d deltas=%d err=%v", r.Kind, normal, deltas, err)
			}
		})
	}
	if len(first) != 2 || first[0] <= 400000 || first[1] > 400000 || first[1] >= first[0] {
		t.Fatalf("same input windows at 50 and 80 percent = %v", first)
	}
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
				err := errors.New("first request did not carry the role file instructions")
				t.Error(err)
				return codex.Response{}, err
			}
			r = response(call("read_file", `{"path":"large"}`))
		} else {
			output := 0
			for _, item := range req.Items {
				if checkpointMessage(item) {
					err := errors.New("checkpoint message on a request below the start line")
					t.Error(err)
					return codex.Response{}, err
				}
				if item.Kind == "function_call_output" {
					output += len(item.Output)
				}
			}
			if output < 20000 {
				err := fmt.Errorf("tool result has %d chars", output)
				t.Error(err)
				return codex.Response{}, err
			}
			prev := requests[len(requests)-2]
			ratio := float64(requestChars(prev)) / float64(requestChars(prev)/4)
			fixed := float64(requestChars(req) - inputChars(req.Items))
			want := int(math.Floor(float64(inputChars(req.Items))/(ratio*0.5)+fixed/ratio)) + 1
			if req.NeedsWindow != want {
				err := fmt.Errorf("needs window %d, want %d", req.NeedsWindow, want)
				t.Error(err)
				return codex.Response{}, err
			}
			if itemsOnly := int(math.Floor(float64(inputChars(req.Items))/(ratio*0.5))) + 1; req.NeedsWindow <= itemsOnly {
				err := fmt.Errorf("needs window %d counts no fixed prompt (items only %d)", req.NeedsWindow, itemsOnly)
				t.Error(err)
				return codex.Response{}, err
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
				// Progress warnings can separate parallel results.
				items = append(items[:4], codex.Item{Kind: "function_call", CallID: "old-b", Name: "search", Arguments: `{}`}, items[4])
				items = append(items, codex.Item{Kind: "message", Role: "user", Text: "같은 호출을 반복하고 있다"},
					codex.Item{Kind: "function_call_output", CallID: "old-b", Output: "result"})
				oldEnd = len(items)
			}
			items = append(items, compactionExchange("new-a", 10)...)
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

func checkCompactionFitsTargetWindow(t *testing.T) {
	t.Parallel()
	for _, percent := range []int{50, 80} {
		t.Run(fmt.Sprintf("refusal compacts at %d percent", percent), func(t *testing.T) { checkRefusalCompacts(t, percent) })
	}
	t.Run("folded checkpoint matches the note", checkNoteCheckpointFolded)
	t.Run("small refusal then a large target stops compacting", checkRefusalThenLargeTarget)
	t.Run("same window again fails", checkSameWindowFails)
}

func checkRefusalCompacts(t *testing.T, percent int) {
	s, _ := compactionSpec(t, 500000, 700000)
	s.Limits.CompactionPercent = percent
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
				err := fmt.Errorf("fixture does not need a larger window: %d", req.NeedsWindow)
				t.Error(err)
				return codex.Response{}, err
			}
			return narrowWindow(300000)
		}
		if normal != 2 || req.NeedsWindow > 300000 || !checkpointMessage(req.Items[1]) {
			err := fmt.Errorf("resent request needs %d", req.NeedsWindow)
			t.Error(err)
			return codex.Response{}, err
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
	base := itemWindow(sent[0], 300000, 2.4)
	if note["start_tokens"] != float64(int(float64(base)*float64(percent)/100)) {
		t.Fatalf("start_tokens = %v, base %d", note["start_tokens"], base)
	}
	assertNoteCheckpoint(t, note, r.Conversation.Items)
}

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
	commands := note["checkpoint"].(map[string]any)["commands"].([]any)
	if len(commands) >= len(prior.Commands) {
		t.Fatalf("fixture did not trim: %d commands kept", len(commands))
	}
	if len(commands) < 2 || commands[0].(map[string]any)["count"] == nil {
		t.Fatalf("folded commands = %v", commands)
	}
	assertNoteCheckpoint(t, note, r.Conversation.Items)
}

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
			return refuseWindow(req, 300000)
		}
		// Checking the target's window distinguishes it from the compaction start line.
		if _, err := refuseWindow(req, 500000); err != nil {
			t.Errorf("large target refused request %d: %d needed", normal, req.NeedsWindow)
			return codex.Response{}, err
		}
		if normal == 2 {
			if req.NeedsWindow > 300000 {
				err := fmt.Errorf("compacted request still needs %d", req.NeedsWindow)
				t.Error(err)
				return codex.Response{}, err
			}
			// Growth past the refused window exposes compaction using a stale target.
			return response(codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("a", 400000)}, call("read_file", `{"path":"file.go"}`)), nil
		}
		if req.NeedsWindow <= 300000 {
			err := fmt.Errorf("grown request needs %d, so the small target would take it", req.NeedsWindow)
			t.Error(err)
			return codex.Response{}, err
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

func checkCompactionSplitsDeltas(t *testing.T) {
	t.Parallel()
	t.Run("chunks in group order", checkSplitChunks)
	t.Run("one group too large fails", checkGroupTooLarge)
	t.Run("chunks retain usage past token and duration limits", checkUsageBetweenChunks)
	t.Run("provider failure keeps the pairs", checkSplitChunkFailure)
}

// Two removable groups let the summary target force a causal-boundary split.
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
	assertChunkHistory(t, deltaRequests[1:])
	want := removedRecords(t, items, deltaRequests[0], 200000)
	if got := chunkRecords(t, deltaRequests[1:]); !reflect.DeepEqual(got, want) {
		t.Fatalf("removed records = %v, want %v", got, want)
	}
	merged := note["checkpoint"].(map[string]any)["decisions"].([]any)
	if !reflect.DeepEqual(merged, []any{"chunk 1", "chunk 2"}) {
		t.Fatalf("merged decisions = %v", merged)
	}
}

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

func checkUsageBetweenChunks(t *testing.T) {
	s := splitSpec(t)
	normal, chunks := 0, 0
	var events []EventRecord
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			if req.NeedsWindow > 65000 {
				return refuseWindow(req, 65000)
			}
			chunks++
			s.Clock.(*fixedClock).advance(3 * time.Hour)
			r := deltaResponse(`{"decisions":["one"]}`)
			r.Usage = codex.Usage{Input: 5, Output: 1000001}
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
	if err != nil || r.Kind != "submit" || normal != 2 || chunks < 2 {
		t.Fatalf("kind=%s normal=%d chunks=%d error=%v", r.Kind, normal, chunks, err)
	}
	if r.Usage.Input != 5*chunks || r.Usage.Output != 1000001*chunks {
		t.Fatalf("usage = %+v", r.Usage)
	}
	responses, notes := 0, 0
	for _, event := range events {
		if event.Kind == ModelResponse {
			responses++
		}
		if event.Kind == Note && compactionNote([]byte(event.Payload)) != nil {
			notes++
		}
	}
	if responses != chunks+1 || notes != 1 {
		t.Fatalf("responses=%d notes=%d chunks=%d", responses, notes, chunks)
	}
}

func checkSplitChunkFailure(t *testing.T) {
	for _, tc := range providerFailureCases() {
		t.Run(tc.name, func(t *testing.T) {
			s := splitSpec(t)
			normal, chunks := 0, 0
			var events []EventRecord
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				if CheckpointRequest(req) {
					if req.NeedsWindow > 65000 {
						return refuseWindow(req, 65000)
					}
					chunks++
					if chunks == 1 {
						return deltaResponse(`{"decisions":["one"]}`), nil
					}
					return tc.resp, tc.cause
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
			assertFailure(t, err, tc.failure)
			if tc.cause != nil && !errors.Is(err, tc.cause) || chunks != 2 || normal != 1 {
				t.Fatalf("error = %v chunks=%d normal=%d", err, chunks, normal)
			}
			if tc.resp.Error != "" && !strings.Contains(err.Error(), tc.resp.Error) {
				t.Fatalf("checkpoint failure lost provider details: %v", err)
			}
			assertCompactionOrder(t, events, tc.cause == nil)
		})
	}
}

func assertCompactionOrder(t *testing.T, events []EventRecord, finalResponse bool) {
	var kinds []string
	for _, event := range events {
		if event.Kind == Note && strings.Contains(event.Payload, `"compaction":`) {
			t.Fatalf("successful compaction note: %s", event.Payload)
		}
		if event.Kind == ModelRequest || event.Kind == ModelResponse {
			kinds = append(kinds, event.Kind)
		}
	}
	// Refusals emit requests without responses.
	want := []string{ModelRequest, ModelRequest, ModelRequest, ModelResponse, ModelRequest}
	if finalResponse {
		want = append(want, ModelResponse)
	}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", kinds, want)
	}
}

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

func checkLookCompaction(t *testing.T) {
	t.Run("pending images are protected independently", func(t *testing.T) {
		image := codex.Image{Mime: "image/png", Data: []byte("protected bytes")}
		items := compactionPacket()
		items = append(items, codex.Item{Kind: "message", Role: "user", Text: lookHead + "look-1.png", Images: []codex.Image{image}})
		items = append(items, compactionExchange("large", 700000)...)
		items = append(items, codex.Item{Kind: "message", Role: "assistant", Text: "latest"})
		plan, err := planCompaction(items, 300000, 2.4)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range plan.Suffix {
			if reflect.DeepEqual(item.Images, []codex.Image{image}) {
				found = true
			}
		}
		if !found {
			t.Fatal("pending look removed before delivery")
		}
	})
	s, _ := compactionSpec(t, 500000, 700000)
	image := codex.Image{Mime: "image/png", Data: []byte("exact bytes across compaction")}
	s.Look = func(context.Context, LookRequest) (string, codex.Image, error) { return "look-1.png", image, nil }
	normal, deltas := 0, 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			deltas++
			for _, item := range req.Items {
				if len(item.Images) > 0 {
					err := errors.New("checkpoint received image bytes")
					t.Error(err)
					return codex.Response{}, err
				}
			}
			if deltas == 2 && !strings.Contains(req.Items[0].Text, "look-1.png을 보였다") {
				err := errors.New("delivered image was not summarized as a name reminder")
				t.Error(err)
				return codex.Response{}, err
			}
			return deltaResponse(`{"notes":["compacted"]}`), nil
		}
		normal++
		switch normal {
		case 1:
			return response(call("look", `{"path":"screen.png"}`)), nil
		case 2, 5:
			return narrowWindow(300000)
		case 3:
			if err := lookMessage(req.Items, "look", image); err != nil {
				t.Error(err)
				return codex.Response{}, err
			}
			if !checkpointMessage(req.Items[1]) {
				err := errors.New("image request was not compacted")
				t.Error(err)
				return codex.Response{}, err
			}
			return response(codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("a", 400000)}, call("list_dir", `{"path":"."}`)), nil
		case 4:
			for _, item := range req.Items {
				if len(item.Images) > 0 {
					err := errors.New("successful response did not retire image")
					t.Error(err)
					return codex.Response{}, err
				}
			}
			return response(call("read_file", `{"path":"missing"}`)), nil
		default:
			return response(call("submit", `{"summary":"done","tests_run":[]}`)), nil
		}
	})
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit" || normal != 6 || deltas != 2 {
		t.Fatalf("kind=%s normal=%d deltas=%d err=%v", r.Kind, normal, deltas, err)
	}
}

func checkInitialRequestFitsRoundInPrior(t *testing.T) {
	s, _ := testSpec(t)
	s.Packet = "packet"
	s.Prior = &Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: "prior"}}, CharsPerToken: 2.4}
	s.RoundMessage = BuildRoundMessage(2, strings.Repeat("f", 20000), nil)
	s.ResumeNote = "resume tail"
	fitsFalse, protFalse, winFalse, err := InitialRequestFits(s, 300000, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	s.RoundInPrior = true
	fitsTrue, protTrue, winTrue, err := InitialRequestFits(s, 300000, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	if fitsTrue != fitsFalse || protTrue != protFalse || winTrue != winFalse {
		t.Fatalf("RoundInPrior changed InitialRequestFits: true=(%v,%d,%d) false=(%v,%d,%d)", fitsTrue, protTrue, winTrue, fitsFalse, protFalse, winFalse)
	}
	noRound := s
	noRound.RoundMessage = ""
	_, protNoRound, _, err := InitialRequestFits(noRound, 300000, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	if protTrue <= protNoRound+19000 {
		t.Fatalf("InitialRequestFits omitted RoundMessage when RoundInPrior=true: with=%d without=%d", protTrue, protNoRound)
	}
	tight := (300000 - winTrue) + int(float64(protNoRound)/(2.4*0.20)) + 1000
	fitsNoRound, _, _, err := InitialRequestFits(noRound, tight, 2.4)
	if err != nil || !fitsNoRound {
		t.Fatalf("tight window without RoundMessage: fits=%v err=%v", fitsNoRound, err)
	}
	fitsTight, _, _, err := InitialRequestFits(s, tight, 2.4)
	if err != nil || fitsTight {
		t.Fatalf("tight window with RoundInPrior=true should reject: fits=%v err=%v", fitsTight, err)
	}
}
