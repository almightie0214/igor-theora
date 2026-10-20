package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"os"
	"path/filepath"

	"strings"
	"testing"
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
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkCompactionUsesMeasuredInput(t *testing.T) {
	t.Parallel()
	for _, zero := range []bool{false, true} {
		t.Run(fmt.Sprintf("zero_%t", zero), func(t *testing.T) {
			s, _ := compactionSpec(t, 500000, 700000)
			s.Prior.CharsPerToken = 0 // Even a large first request has no measure yet.
			if err := os.WriteFile(filepath.Join(s.Worktree, "large"), []byte(strings.Repeat("x", 20000)), 0600); err != nil {
				t.Fatal(err)
			}
			normal, deltas := 0, 0
			s.Provider = measuredProvider(func(req codex.Request) codex.Response {
				if CheckpointRequest(req) {
					deltas++
					if normal != 2 {
						t.Fatalf("compaction after %d normal requests", normal)
					}
					r := deltaResponse(`{"notes":["measured"]}`)
					r.Usage.Input = 999999 // Must not become a conversation measure.
					return r
				}
				normal++
				var r codex.Response
				switch normal {
				case 1:
					if float64(inputChars(req.Items))/2.4 < 250000 {
						t.Fatal("fixture does not cross the old threshold")
					}
					r = response(codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("a", 289000)}, call("list_dir", `{"path":"."}`))
				case 2:
					if deltas != 0 || inputChars(req.Items)/4 >= 250000 {
						t.Fatal("compacted below measured high-water")
					}
					r = response(call("read_file", `{"path":"large"}`))
				default:
					if normal != 3 || deltas != 1 || !checkpointMessage(req.Items[1]) {
						t.Fatalf("normal=%d delta=%d", normal, deltas)
					}
					r = response(call("submit", `{"summary":"done","tests_run":[]}`))
				}
				r.Usage.Input = requestChars(req) / 4
				r.Usage.CachedInput = r.Usage.Input
				if zero && normal == 2 {
					r.Usage.Input, r.Usage.CachedInput = 0, 0
				}
				return r
			})
			var ratio string
			s.Sink = func(kind string, data json.RawMessage) error {
				var value struct {
					Compaction struct {
						Ratio json.RawMessage `json:"chars_per_token"`
					} `json:"compaction"`
				}
				if kind == Note {
					_ = json.Unmarshal(data, &value)
					if value.Compaction.Ratio != nil {
						ratio = string(value.Compaction.Ratio)
					}
				}
				return nil
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "submit" || normal != 3 || deltas != 1 || ratio != "4.00" {
				t.Fatalf("kind=%s normal=%d deltas=%d ratio=%s err=%v", r.Kind, normal, deltas, ratio, err)
			}
		})
	}
	t.Run("unchanged high-water and zero input", func(t *testing.T) {
		items := compactionPacket()
		items[0].Text += strings.Repeat("x", 1000000-inputChars(items))
		l := loop{spec: Spec{ContextTokens: 500000}}
		l.result.Conversation.Items = items
		if l.needsCompaction() {
			t.Fatal("unmeasured first request triggered")
		}
		l.result.Conversation.MeasureInput(codex.Request{Items: items}, 250000)
		l.result.Conversation.MeasureInput(codex.Request{Items: items}, 0)
		l.result.Conversation.MeasureInput(codex.Request{}, 1)
		if l.result.Conversation.CharsPerToken != 4 || !l.needsCompaction() {
			t.Fatal("high-water or last positive measure lost")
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
	s.Provider = measuredProvider(func(req codex.Request) codex.Response {
		requests = append(requests, req)
		if CheckpointRequest(req) {
			deltas++
			return deltaResponse(`{"notes":["unexpected"]}`)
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
					t.Fatal("checkpoint message on a request below high-water")
				}
				if item.Kind == "function_call_output" {
					output += len(item.Output)
				}
			}
			if output < 20000 {
				t.Fatalf("tool result has %d chars", output)
			}
			r = response(call("submit", `{"summary":"done","tests_run":[]}`))
		}
		r.Usage.Input = requestChars(req) / 4
		return r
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
	_, _, err := buildCompactedItems(items, compactionPlan{Removed: []int{1}, Suffix: items[2:]}, checkpoint{}, deltaResponse(`{}`), 500000, 2.4)
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.Failure != "compaction_failed" || !strings.Contains(err.Error(), "did not reduce") {
		t.Fatalf("error=%v", err)
	}
}

func (p measuredProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	return p(req), nil
}

type measuredProvider func(codex.Request) codex.Response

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
