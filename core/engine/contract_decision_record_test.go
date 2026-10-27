package engine

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDecisionRecord(t *testing.T) {
	t.Run("authors and review", checkDecisionAuthors)
	t.Run("interrupted publication", checkDecisionReset)
}

func checkDecisionAuthors(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	var mu sync.Mutex
	steps := [3]int{}
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		i := laneRequestIndex(req)
		mu.Lock()
		step := steps[i]
		steps[i]++
		mu.Unlock()
		if step == 0 {
			decision := toolCall("record_decision", map[string]any{"situation": fmt.Sprintf("situation %d", i), "choice": "choice", "reason": "reason", "paths": []string{"file.txt"}})
			if i == 0 {
				return response(decision, toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
			}
			return response(decision), nil
		}
		if i == 0 {
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "implemented"}), laneTerminal("submit")), nil
		}
		return response(laneTerminal("submit")), nil
	})
	parent := a.runID
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(rows) != 3 {
		t.Fatalf("decisions: %+v %v", rows, err)
	}
	lanes := laneRows(t, f, parent)
	owners := map[int64]bool{parent: false, lanes[0].ID: true, lanes[1].ID: true}
	for _, row := range rows {
		lane, ok := owners[row.RunID]
		if !ok || lane != row.Lane || row.CallID != "record_decision" {
			t.Fatalf("wrong author: %+v", row)
		}
		delete(owners, row.RunID)
	}
	if len(owners) != 0 {
		t.Fatalf("missing authors: %v", owners)
	}
	path := filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a.base, a.candidate = f.base, f.base
	if err := f.e.reviewPacket(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	a.packet.Role = "reviewer"
	packet := agent.BuildPacket(a.packet)
	if a.packet.Decisions != string(data) || !strings.Contains(packet, string(data)) {
		t.Fatalf("review does not contain file: %s", packet)
	}
}

func checkDecisionReset(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	path := filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	var spec agent.Spec
	f.e.bindDecision(&spec, a, a.runID, false)
	input := agent.Decision{Situation: "상황 원문", Choice: "선택 원문", Reason: "근거 원문", Paths: []string{"src/example.go"}}
	if _, err := spec.RecordDecision(f.ctx, "interrupted", input); err == nil {
		t.Fatal("publication failure returned success")
	}
	rows, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(rows) != 1 {
		t.Fatalf("event before publication: %+v %v", rows, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("D%d", rows[0].Seq)
	data, err := os.ReadFile(path)
	if err != nil || strings.Count(string(data), "## "+id+"\n") != 1 {
		t.Fatalf("reset file: %s %v", data, err)
	}
	requireText(t, string(data), input.Situation, input.Choice, input.Reason, input.Paths[0])
	afterReset, err := f.db.Decisions(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || !reflect.DeepEqual(afterReset, rows) {
		t.Fatalf("reset events: %+v %v", afterReset, err)
	}
	checkDecisionRetry(t, f, spec, input, path, id, data, rows)
}

func checkDecisionRetry(t *testing.T, f *fixture, spec agent.Spec, input agent.Decision, path, id string, data []byte, rows []store.Decision) {
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	got, err := spec.RecordDecision(f.ctx, "interrupted", input)
	if err != nil || got != id {
		t.Fatalf("retry: %s %v", got, err)
	}
	restored, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, restored) {
		t.Fatalf("retry file: %s %v", restored, err)
	}
	afterRetry, err := f.db.Decisions(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || !reflect.DeepEqual(afterRetry, rows) {
		t.Fatalf("retry events: %+v %v", afterRetry, err)
	}
}
