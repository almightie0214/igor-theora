package engine

import (
	"bytes"
	"context"
	"errors"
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
	"testing/synctest"
)

func TestDecisionRecord(t *testing.T) {
	t.Run("authors and review", checkDecisionAuthors)
	t.Run("interrupted publication", checkDecisionReset)
	for _, phase := range []string{"decision", "question", "request"} {
		t.Run("storage failure "+phase, fixtureBubble(func(t *testing.T) { checkDecisionStorageFailure(t, phase) }))
	}
	t.Run("canceled callback", checkDecisionCanceled)
}

func checkDecisionStorageFailure(t *testing.T, phase string) {
	f := flowFixture(t)
	a := laneAttempt(t, f)
	table := map[string]string{"decision": "decisions", "question": "advisor_questions", "request": "advisor_requests"}[phase]
	scopeSQL(t, f, `CREATE TRIGGER reject_decision_write BEFORE INSERT ON `+table+`
 BEGIN SELECT RAISE(ABORT,'injected write failure'); END`)
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		if phase == "decision" {
			return response(producerDecision("write", "", "")), nil
		}
		return response(toolCall("ask_reviewer", map[string]any{"question": "기술 선택"})), nil
	})
	err := f.e.implement(f.ctx, a)
	assertDecisionFailure(t, err)
	if f.provider.count("T-1/implementer") != 1 {
		t.Fatal("storage failure continued the model loop")
	}
	checkDecisionWriteState(t, f, a, phase)
	if phase == "request" {
		checkQuestionRequestRetry(t, f, a)
	}
}

func assertDecisionFailure(t *testing.T, err error) {
	var input *agent.InputError
	var run *agent.RunError
	if err == nil || errors.As(err, &input) || !errors.As(err, &run) || run.Failure != "internal_error" {
		t.Fatalf("callback failure became input rejection: %v", err)
	}
}

func checkDecisionWriteState(t *testing.T, f *fixture, a *attemptState, phase string) {
	rows, readErr := f.db.Decisions(f.ctx, ref(a.task))
	if readErr != nil || len(rows) != 0 {
		t.Fatalf("write failure committed decision: %+v %v", rows, readErr)
	}
	children := laneRows(t, f, a.runID)
	inputs, readErr := f.db.TaskInputHistory(f.ctx, ref(a.task))
	if len(children) != 0 || readErr != nil || len(inputs) != 0 {
		t.Fatalf("write failure leaked child/input: %+v %+v %v", children, inputs, readErr)
	}
	events, readErr := f.db.AdvisorSources(f.ctx, a.runID)
	if readErr != nil {
		t.Fatal(readErr)
	}
	questions := 0
	for _, event := range events {
		if event.Kind == "question" {
			questions++
		}
	}
	want := 0
	if phase == "request" {
		want = 1 // The question was committed before the child request failed.
	}
	if questions != want {
		t.Fatalf("question commit boundary: %d, want %d", questions, want)
	}
}

func checkQuestionRequestRetry(t *testing.T, f *fixture, a *attemptState) {
	scopeSQL(t, f, "DROP TRIGGER reject_decision_write")
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return advisorReply(flowRequestID(req), "answer"), nil
	})
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	q := f.e.bindAdvisors(&spec, a)
	defer q.close()
	q.bindProducers(&spec)
	var first int64
	for n := 0; n < 2; n++ {
		id, err := spec.AskReviewer(f.ctx, "ask_reviewer", agent.ReviewQuestion{Question: "기술 선택"})
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			first = id
		}
		if id != first {
			t.Fatalf("question retry changed identity: %d != %d", id, first)
		}
		if _, err := q.join(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if children := laneRows(t, f, a.runID); len(children) != 1 || children[0].Status != "succeeded" {
		t.Fatalf("question retry duplicated/lost child: %+v", children)
	}
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(a.task))
	if err != nil || len(inputs) != 1 || f.provider.count("T-1/reviewer") != 1 {
		t.Fatalf("question retry duplicated/lost result: %+v %v", inputs, err)
	}
}

func checkDecisionCanceled(t *testing.T) { synctest.Test(t, bubblecheckDecisionCanceled) }

func bubblecheckDecisionCanceled(t *testing.T) {
	f := flowFixture(t)
	a := laneAttempt(t, f)
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	q := f.e.bindAdvisors(&spec, a)
	defer q.close()
	q.bindProducers(&spec)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	_, err := spec.RecordDecision(ctx, "cancel", agent.Decision{Situation: "s", Choice: "c", Reason: "r"})
	var input *agent.InputError
	if !errors.Is(err, context.Canceled) || errors.As(err, &input) {
		t.Fatalf("cancellation became input rejection: %v", err)
	}
	_, err = spec.AskReviewer(ctx, "cancel-question", agent.ReviewQuestion{Question: "cancel"})
	if !errors.Is(err, context.Canceled) || errors.As(err, &input) {
		t.Fatalf("question cancellation became input rejection: %v", err)
	}
	rows, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(rows) != 0 {
		t.Fatalf("cancellation wrote decision: %+v %v", rows, err)
	}
}

func checkDecisionAuthors(t *testing.T) { synctest.Test(t, bubblecheckDecisionAuthors) }

func bubblecheckDecisionAuthors(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	var mu sync.Mutex
	steps := [3]int{}
	f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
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
	owners := map[int64]bool{parent: false}
	for _, lane := range laneRows(t, f, parent) {
		if lane.Stage == "implement" {
			owners[lane.ID] = true
		}
	}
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
	path := filepath.Join(f.dir, ".theora", "decisions", "G-1", "T-1.md")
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
	a.packet.Decisions, _, _ = strings.Cut(a.packet.Decisions, "\n# Advisor history\n")
	if a.packet.Decisions != string(data) || !strings.Contains(packet, string(data)) {
		t.Fatalf("review does not contain file: %s", packet)
	}
}

func checkDecisionReset(t *testing.T) { synctest.Test(t, bubblecheckDecisionReset) }

func bubblecheckDecisionReset(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	path := filepath.Join(f.dir, ".theora", "decisions", "G-1", "T-1.md")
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
	afterReset, err := f.db.Decisions(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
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
	afterRetry, err := f.db.Decisions(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	if err != nil || !reflect.DeepEqual(afterRetry, rows) {
		t.Fatalf("retry events: %+v %v", afterRetry, err)
	}
}
