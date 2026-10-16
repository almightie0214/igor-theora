package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestContinuationFits(t *testing.T) {
	t.Parallel()
	items := compactionPacket()
	items = append(items, compactionExchange("old", 100)...)
	items = append(items, codex.Item{Kind: "message", Role: "user", Text: "# Turn\ncurrent"})
	if !ContinuationFits(items, 2000, 2.4) || ContinuationFits(nil, 2000, 2.4) || ContinuationFits(items, 0, 2.4) {
		t.Fatal("small valid continuation or invalid input")
	}
	// Below high-water but above protected low-water, even before a pending
	// call grows into a large tool result.
	items[len(items)-1].Text += strings.Repeat("x", 950)
	items = append(items, codex.Item{Kind: "function_call", CallID: "large", Name: "read_file", Arguments: `{}`})
	if float64(inputChars(items))/2.4 >= 1000 || ContinuationFits(items, 2000, 2.4) {
		t.Fatal("protected input must be checked below high-water")
	}
	items = append(items, codex.Item{Kind: "function_call_output", CallID: "large", Output: strings.Repeat("x", 2500)})
	if _, err := planCompaction(items, 2000, 2.4); err == nil || ContinuationFits(items, 2000, 2.4) {
		t.Fatal("high-water protected overflow must fail planning")
	}
	items = compactionPacket()
	items = append(items, compactionExchange("old", 3000)...)
	items = append(items, compactionExchange("latest", 10)...)
	items = append(items, codex.Item{Kind: "message", Role: "user", Text: "# Turn\ncurrent"})
	if _, err := planCompaction(items, 2000, 2.4); err != nil || !ContinuationFits(items, 2000, 2.4) {
		t.Fatal("compactable high-water input rejected", err)
	}
}

func TestCompactionProtectsTurn(t *testing.T) {
	t.Parallel()
	for _, beforeFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(beforeFirst), func(t *testing.T) {
			t.Parallel()
			first := response(call("list_dir", `{"path":"."}`))
			first.Usage.Input = 100000
			replies := []codex.Response{first, deltaResponse(`{"notes":["old turn"]}`), response(call("submit", `{"summary":"done","tests_run":[]}`))}
			size := 100000
			if beforeFirst {
				size, replies = 240000, replies[1:]
			}
			s, p := compactionSpec(t, 200000, size, replies...)
			old := codex.Item{Kind: "message", Role: "user", Text: "# Turn\nold user request"}
			s.Prior.Items = append(s.Prior.Items[:1], append([]codex.Item{old}, s.Prior.Items[1:]...)...)
			s.RoundMessage = "# Turn\n지금: 2026-10-14T00:00:00Z\ncurrent user request 原文"
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, req := range p.requests {
				if req.Instructions == CheckpointInstructions {
					count++
					if !strings.Contains(req.Items[0].Text, "old user request") {
						t.Fatal("old Turn was not removed")
					}
				}
			}
			if count != 1 {
				t.Fatal("compaction did not execute", count)
			}
			last := p.requests[len(p.requests)-1]
			found := false
			for _, item := range last.Items {
				if item.Text == old.Text {
					t.Fatal("old Turn retained")
				}
				found = found || item.Text == s.RoundMessage
			}
			if !found {
				t.Fatal("latest Turn changed or removed")
			}
		})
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

func TestCompactionKeepsCallPairs(t *testing.T) {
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

func TestPlanCompactionIsPure(t *testing.T) {
	t.Parallel()
	items := compactionPacket()
	items = append(items, compactionExchange("old", 1200)...)
	items = append(items, compactionExchange("middle", 10)...)
	items = append(items, compactionExchange("latest", 10)...)
	before := copyCompactionItems(items)
	first, err := planCompaction(items, 1500, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	second, err := planCompaction(items, 1500, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(items, before) {
		t.Fatal("planner is nondeterministic or changed the input")
	}
	if !reflect.DeepEqual(first.Removed, []int{1, 2, 3, 4}) {
		t.Fatalf("did not choose the smallest oldest removal: %v", first.Removed)
	}
	if !reflect.DeepEqual(first.Suffix, items[5:]) {
		t.Fatal("retained suffix changed, including reasoning")
	}
	first.Suffix[0].Raw[0] = '!'
	if !reflect.DeepEqual(items, before) {
		t.Fatal("plan aliases input reasoning bytes")
	}
	if _, err := planCompaction(items, 1, 2.4); err == nil {
		t.Fatal("expected protected input error")
	}
	if !reflect.DeepEqual(items, before) {
		t.Fatal("failure changed input")
	}
}

func copyCompactionItems(items []codex.Item) []codex.Item {
	result := append([]codex.Item(nil), items...)
	for index := range result {
		result[index].Raw = append(json.RawMessage(nil), items[index].Raw...)
	}
	return result
}

func TestCompactionProtectsPacketAndLatestRound(t *testing.T) {
	t.Parallel()
	for _, heading := range []string{"# Round 3", "# Restart", "# Operator answer"} {
		t.Run(heading, func(t *testing.T) {
			items := compactionPacket()
			items = append(items, codex.Item{Kind: "message", Role: "user", Text: "# Round 2\nold findings"})
			items = append(items, compactionExchange("old", 1000)...)
			items = append(items, codex.Item{Kind: "message", Role: "user", Text: heading + "\ncurrent instructions"})
			latestInstruction := len(items) - 1
			items = append(items, compactionExchange("complete", 10)...)
			completeStart := latestInstruction + 1
			items = append(items, codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning"}`)},
				codex.Item{Kind: "function_call", CallID: "pending-a", Name: "search", Arguments: `{}`},
				codex.Item{Kind: "function_call", CallID: "pending-b", Name: "search", Arguments: `{}`},
				codex.Item{Kind: "function_call_output", CallID: "pending-a", Output: "partial"})
			before := copyCompactionItems(items)
			plan, err := planCompaction(items, 1500, 2.4)
			if err != nil {
				t.Fatal(err)
			}
			gone := make(map[int]bool)
			for _, index := range plan.Removed {
				gone[index] = true
			}
			if gone[0] || gone[latestInstruction] || gone[1] != (heading == "# Round 3") {
				t.Fatalf("packet/latest instruction/old round protection wrong: %v", plan.Removed)
			}
			for index := completeStart; index < len(items); index++ {
				if gone[index] {
					t.Fatalf("complete or unanswered group removed: %d", index)
				}
			}
			if !reflect.DeepEqual(items, before) {
				t.Fatal("input changed")
			}
			assertCompactionPairs(t, items, plan)
		})
	}
}

func TestCompactionGuidanceAndCheckpoint(t *testing.T) {
	t.Parallel()
	previous := checkpoint{Generation: 2, checkpointDelta: checkpointDelta{Decisions: []string{"keep decision"}}}
	data, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	items := compactionPacket()
	items = append(items, codex.Item{Kind: "message", Role: "user", Text: "# Checkpoint\n" + string(data)},
		codex.Item{Kind: "message", Role: "user", Text: strings.Repeat("submit 또는 tool을 호출하라", 100)})
	items = append(items, compactionExchange("latest", 10)...)
	plan, err := planCompaction(items, 1000, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Previous, &previous) || !reflect.DeepEqual(plan.Removed, []int{2}) {
		t.Fatalf("checkpoint was not merge material or guidance protected: %+v", plan)
	}
	if !reflect.DeepEqual(plan.Suffix, items[3:]) {
		t.Fatal("old checkpoint remains in suffix")
	}
}

func TestCompactionRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		items  []codex.Item
		window int
	}{
		{"empty", nil, 1000},
		{"window", compactionPacket(), 0},
		{"packet only", compactionPacket(), 1000},
		{"latest only", append(compactionPacket(), compactionExchange("latest", 10)...), 1000},
		{"protected packet", append([]codex.Item{{Kind: "message", Role: "user", Text: strings.Repeat("p", 1000)}}, compactionExchange("latest", 10)...), 1000},
		{"orphan output", append(compactionPacket(), codex.Item{Kind: "function_call_output", CallID: "missing"}), 1000},
		{"unknown item", append(compactionPacket(), codex.Item{Kind: "alien"}), 1000},
		{"bad checkpoint", append(compactionPacket(), codex.Item{Kind: "message", Role: "user", Text: "# Checkpoint\nnot JSON"}), 1000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := copyCompactionItems(tc.items)
			if _, err := planCompaction(tc.items, tc.window, 2.4); err == nil {
				t.Fatal("expected failure")
			}
			if !reflect.DeepEqual(tc.items, before) {
				t.Fatal("failure changed input")
			}
		})
	}
}

func TestCompactionLowWaterBoundary(t *testing.T) {
	t.Parallel()
	latest := compactionExchange("latest", 10)
	// The budget reserves 5% of window for a new checkpoint: raw may use
	// exactly 480 characters at a 1000-token window, including packet.
	fillerSize := 480 - inputChars(compactionPacket()) - inputChars(latest) - inputChars([]codex.Item{{Kind: "message", Role: "user"}})
	for _, extra := range []int{0, 1} {
		items := append(compactionPacket(), compactionExchange("old", 1000)...)
		items = append(items, codex.Item{Kind: "message", Role: "user", Text: strings.Repeat("界", fillerSize+extra)})
		items = append(items, latest...)
		plan, err := planCompaction(items, 1000, 2.4)
		if err != nil {
			t.Fatal(err)
		}
		want := []int{1, 2, 3, 4}
		if extra == 1 {
			want = append(want, 5)
		}
		assertCheckpointValue(t, "minimal removal at boundary", plan.Removed, want)
		if !compactionFits(inputChars(compactionPacket())+inputChars(plan.Suffix), 1000, 2.4) {
			t.Fatal("retained input plus checkpoint reserve exceeds low-water")
		}
	}
}

func TestCompactionRejectsBrokenPairs(t *testing.T) {
	t.Parallel()
	duplicateCall := append(compactionPacket(), compactionExchange("same", 10)...)
	duplicateCall = append(duplicateCall, compactionExchange("same", 10)...)
	duplicateOutput := append(compactionPacket(), compactionExchange("same", 10)...)
	duplicateOutput = append(duplicateOutput, codex.Item{Kind: "function_call_output", CallID: "same"})
	missingID := append(compactionPacket(), codex.Item{Kind: "function_call", Name: "search"})
	multipleCheckpoints := append(compactionPacket(), codex.Item{Kind: "message", Role: "user", Text: "# Checkpoint\n{}"}, codex.Item{Kind: "message", Role: "user", Text: "# Checkpoint\n{}"})
	for _, items := range [][]codex.Item{duplicateCall, duplicateOutput, missingID, multipleCheckpoints} {
		if _, err := planCompaction(items, 1000, 2.4); err == nil {
			t.Fatal("expected invalid conversation error")
		}
	}
}

func TestCompactionMergesCheckpoints(t *testing.T) {
	t.Parallel()
	prev := checkpoint{Generation: 4, ChangedFiles: []string{"old.go"},
		Commands:       []checkpointCommand{{CallID: "old", Argv: []string{"go", "test"}, Exit: 0}},
		Rounds:         []checkpointRound{{Round: 1, Kind: "gate"}},
		RetiredOutputs: []checkpointOutput{{CallID: "old", Tool: "run", Args: "go test", Bytes: 12}},
		checkpointDelta: checkpointDelta{
			Decisions: []string{"A", "A", "B"}, Notes: []string{"path.go", "symbol"},
			OpenFindings: []string{"old finding"}, Blockers: []string{"old blocker"}, RemainingWork: []string{"old work"},
		}}
	delta, err := parseCheckpointDelta([]byte(`{"decisions":["B","C","C"],"notes":["symbol","new.go"],"open_findings":[],"blockers":null,"remaining_work":["new work"]}`))
	if err != nil {
		t.Fatal(err)
	}
	delta.ChangedFiles = []string{"new.go"}
	delta.Commands = []checkpointCommand{{CallID: "new", Argv: []string{"go", "build"}, Exit: 1}}
	delta.Rounds = []checkpointRound{{Round: 2, Kind: "review"}}
	delta.RetiredOutputs = []checkpointOutput{{CallID: "new", Tool: "search", Args: "symbol", Bytes: 20}}
	merged := mergeCheckpoint(prev, delta)
	assertCheckpointValue(t, "generation", merged.Generation, 5)
	assertCheckpointValue(t, "changed files", merged.ChangedFiles, []string{"new.go"})
	assertCheckpointValue(t, "model fields", merged.checkpointDelta, checkpointDelta{
		Decisions: []string{"A", "B", "C"}, Notes: []string{"path.go", "symbol", "new.go"},
		OpenFindings: []string{}, Blockers: []string{"old blocker"}, RemainingWork: []string{"new work"},
	})
	assertCheckpointValue(t, "commands", merged.Commands, append(append([]checkpointCommand(nil), prev.Commands...), delta.Commands...))
	assertCheckpointValue(t, "rounds", merged.Rounds, append(append([]checkpointRound(nil), prev.Rounds...), delta.Rounds...))
	assertCheckpointValue(t, "outputs", merged.RetiredOutputs, append(append([]checkpointOutput(nil), prev.RetiredOutputs...), delta.RetiredOutputs...))
	unchanged, err := parseCheckpointDelta([]byte(`{"decisions":null,"notes":[],"open_findings":null,"blockers":[],"remaining_work":null}`))
	if err != nil {
		t.Fatal(err)
	}
	next := mergeCheckpoint(merged, unchanged)
	assertCheckpointValue(t, "second merge model fields", next.checkpointDelta, checkpointDelta{
		Decisions: merged.Decisions, Notes: merged.Notes, OpenFindings: []string{},
		Blockers: []string{}, RemainingWork: merged.RemainingWork,
	})
	merged.Commands[0].Argv[0] = "changed"
	merged.Commands[1].Argv[0] = "changed"
	if prev.Commands[0].Argv[0] != "go" || delta.Commands[0].Argv[0] != "go" {
		t.Fatal("merge aliases inputs")
	}
	for _, key := range []string{"changed_files", "commands", "rounds", "retired_outputs", "generation", "unknown", "Decisions"} {
		if _, err := parseCheckpointDelta([]byte(fmt.Sprintf(`{"%s":null}`, key))); err == nil {
			t.Fatalf("accepted forbidden delta key %s", key)
		}
	}
}

func assertCheckpointValue(t *testing.T, field string, got, want any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %#v, want %#v", field, got, want)
	}
}

func TestCheckpointDeltaRejectsInvalidJSON(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"null", "[]", `{"notes":"text"}`, `{"notes":[1]}`, `{"notes":[null]}`, `{"notes":[]} {}`, `{"notes":[],"notes":null}`, `{"notes":`, `{"notes":[]} garbage`} {
		if _, err := parseCheckpointDelta([]byte(text)); err == nil {
			t.Fatalf("accepted %s", text)
		}
	}
	delta, err := parseCheckpointDelta([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mergeCheckpoint(checkpoint{}, delta), checkpoint{Generation: 1}) {
		t.Fatal("empty initial merge incorrect")
	}
}

func TestCheckpointMergeIsPure(t *testing.T) {
	t.Parallel()
	passed, findings := false, 2
	prev := checkpoint{Generation: 1, ChangedFiles: []string{"before.go"},
		Rounds:          []checkpointRound{{Round: 1, Kind: "gate", Passed: &passed}},
		checkpointDelta: checkpointDelta{Decisions: []string{"A"}, OpenFindings: []string{"old"}},
	}
	delta := checkpoint{ChangedFiles: []string{"after.go"},
		Rounds:          []checkpointRound{{Round: 2, Kind: "review", Findings: &findings}},
		checkpointDelta: checkpointDelta{Decisions: []string{"B"}, RemainingWork: []string{"work"}},
	}
	first := mergeCheckpoint(prev, delta)
	second := mergeCheckpoint(prev, delta)
	assertCheckpointValue(t, "deterministic merge", first, second)
	*first.Rounds[0].Passed = true
	*first.Rounds[1].Findings = 0
	first.Decisions[0] = "changed"
	first.OpenFindings[0] = "changed"
	first.RemainingWork[0] = "changed"
	first.ChangedFiles[0] = "changed"
	assertCheckpointValue(t, "previous passed flag", passed, false)
	assertCheckpointValue(t, "delta finding count", findings, 2)
	assertCheckpointValue(t, "previous decision", prev.Decisions, []string{"A"})
	assertCheckpointValue(t, "previous finding", prev.OpenFindings, []string{"old"})
	assertCheckpointValue(t, "delta work", delta.RemainingWork, []string{"work"})
	assertCheckpointValue(t, "delta changed files", delta.ChangedFiles, []string{"after.go"})
}

func TestCheckpointHistoryBounds(t *testing.T) {
	t.Parallel()
	var prev checkpoint
	for index := 0; index < 110; index++ {
		prev.Commands = append(prev.Commands, checkpointCommand{CallID: fmt.Sprint(index), Argv: []string{"go"}, Exit: 0})
		prev.Rounds = append(prev.Rounds, checkpointRound{Round: index + 1, Kind: "gate"})
		prev.RetiredOutputs = append(prev.RetiredOutputs, checkpointOutput{CallID: fmt.Sprint(index), Tool: "run"})
	}
	first := mergeCheckpoint(checkpoint{}, prev)
	if _, err := trimCheckpoint(&first, 500000, 2.4); err != nil {
		t.Fatal(err)
	}
	assertCheckpointValue(t, "no arbitrary command count cap", len(first.Commands), 110)
	assertCheckpointValue(t, "no arbitrary round count cap", len(first.Rounds), 110)
	assertCheckpointValue(t, "no arbitrary output count cap", len(first.RetiredOutputs), 110)
	if _, err := trimCheckpoint(&first, 5000, 2.4); err != nil {
		t.Fatal(err)
	}
	assertCheckpointHistoryCounts(t, first, 110, 110, 110)
	if first.Commands[0].Count == 0 || first.Rounds[0].Count == 0 || first.RetiredOutputs[0].Count == 0 {
		t.Fatal("old history was not folded into omitted counts")
	}
	second := mergeCheckpoint(first, checkpoint{Commands: []checkpointCommand{{CallID: "last", Exit: 0}}})
	data, err := trimCheckpoint(&second, 10000, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	assertCheckpointHistoryCounts(t, second, 111, 110, 110)
	if second.Commands[len(second.Commands)-1].CallID != "last" {
		t.Fatal("latest command not retained")
	}
	if !strings.Contains(string(data), `{"count":`) || !strings.Contains(string(data), `"exit":0`) {
		t.Fatal("count-only entries or successful exit missing from JSON")
	}
	parsed, err := parseCheckpoint("# Checkpoint\n" + string(data))
	if err != nil || !reflect.DeepEqual(parsed, second) {
		t.Fatalf("checkpoint round trip failed: %v", err)
	}
}

func TestCompactionProtectsLatestDirectionCheck(t *testing.T) {
	items := compactionPacket()
	old := codex.Item{Kind: "message", Role: "user", Text: "# Direction check\n\n" + strings.Repeat("old", 500)}
	latest := codex.Item{Kind: "message", Role: "user", Text: "# Direction check\n\nfile.txt은 이 Task의 변경 허용 경로 밖이다 (허용: src/)."}
	items = append(items, old)
	items = append(items, compactionExchange("old", 1000)...)
	start := len(items)
	items = append(items, latest)
	items = append(items, compactionExchange("latest", 10)...)
	plan, err := planCompaction(items, 1500, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Suffix, items[start:]) || len(plan.Removed) != start-1 || plan.Removed[0] != 1 {
		t.Fatalf("plan=%+v", plan)
	}
}

func TestCompactionPlanUsesMeasuredRatio(t *testing.T) {
	t.Parallel()
	items := compactionPacket()
	for _, id := range []string{"a", "b", "c", "d"} {
		items = append(items, compactionExchange(id, 12000)...)
	}
	items = append(items, compactionExchange("latest", 10)...)
	small, err := planCompaction(items, 50000, 2.4)
	if err != nil {
		t.Fatal(err)
	}
	measured, err := planCompaction(items, 50000, 4)
	if err != nil {
		t.Fatal(err)
	}
	chars := inputChars(items[:1]) + inputChars(measured.Suffix)
	if len(measured.Removed) >= len(small.Removed) || !compactionFits(chars, 50000, 4) {
		t.Fatalf("removed: ratio4=%d ratio2.4=%d remaining=%d", len(measured.Removed), len(small.Removed), chars)
	}
	// A model field cannot be folded; probe the exact checkpoint character cap.
	value := checkpoint{checkpointDelta: checkpointDelta{Notes: []string{""}}}
	data, err := trimCheckpoint(&value, 50000, 4)
	if err != nil {
		t.Fatal(err)
	}
	const cap = 10000 // window * 5% * 4
	value.Notes[0] = strings.Repeat("x", cap-len("# Checkpoint\n")-len(data))
	data, err = trimCheckpoint(&value, 50000, 4)
	if err != nil || len(data)+len("# Checkpoint\n") != cap {
		t.Fatalf("checkpoint cap=%d err=%v", len(data), err)
	}
	value.Notes[0] += "x"
	if _, err := trimCheckpoint(&value, 50000, 4); err == nil {
		t.Fatal("accepted checkpoint above measured cap")
	}
	if ContinuationFits(items, 50000, 0) {
		t.Fatal("unmeasured continuation accepted")
	}
	if !ContinuationFits(items, 50000, 4) {
		t.Fatal("measured continuation rejected")
	}
}
