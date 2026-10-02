package studio

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func taskInputFixture(t *testing.T) (*Store, LoopCommand, TaskMessageCommand, TaskInputBoundary) {
	t.Helper()
	s, note := messageFixture(t)
	m, err := s.Manifest(t.Context(), note.Lane, note.Run)
	if err != nil {
		t.Fatal(err)
	}
	o := m.Admission.Origin.WorkExecution
	c := TaskMessageCommand{Project: note.Lane.Room.Project, Goal: string(o.Goal), Task: string(o.Task), Command: "task-input", Body: "Original reference", RequirementsRevision: "1"}
	b := TaskInputBoundary{Project: c.Project, Goal: c.Goal, Task: c.Task, RequirementsRevision: "2", Requirements: "Current requirements", Target: string(o.WorkUnit), Eligible: true, AllowUntargeted: true}
	if _, err = s.db.Exec(`INSERT INTO studio_loops(run_id,request) VALUES(?, '{}')`, note.Run); err != nil {
		t.Fatal(err)
	}
	claim := originExecutionClaim(o)
	return s, LoopCommand{Lane: note.Lane, Run: note.Run, Claim: &claim}, c, b
}

func TestTaskMessageRunlessReplayAfterTerminal(t *testing.T) {
	s, c, input, _ := taskInputFixture(t)
	first, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil || first.Run != "" || first.State != "waiting" || first.TimelineSequence == 0 || first.RecordedAt == "" {
		t.Fatal(first, err)
	}
	// Finish races with later receipt: acceptance does not depend on Run liveness.
	if _, err = s.db.Exec(`UPDATE studio_loops SET result='{}' WHERE run_id=?`, c.Run); err != nil {
		t.Fatal(err)
	}
	again, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil || again != first {
		t.Fatal(again, err)
	}
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	exact, err := reopened.TaskMessage(t.Context(), input.Project, input.Goal, input.Task, input.Command)
	if err != nil || exact != first {
		t.Fatal(exact, err)
	}
}

func TestTaskMessageTimelinePagesAfterTerminal(t *testing.T) {
	s, c, input, _ := taskInputFixture(t)
	first, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_loops SET result='{}' WHERE run_id=?`, c.Run); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	input.Command = "after-terminal"
	if _, err = reopened.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	page, high, err := reopened.TaskMessageTimeline(t.Context(), input.Project, input.Goal, input.Task, 0, 0, 1)
	if err != nil || len(page) != 1 || page[0] != first {
		t.Fatal(page, err)
	}
	next, _, err := reopened.TaskMessageTimeline(t.Context(), input.Project, input.Goal, input.Task, first.TimelineSequence, high, 1)
	if err != nil || len(next) != 1 || next[0].Command != "after-terminal" {
		t.Fatal(next, err)
	}
	if _, err = reopened.TaskMessage(t.Context(), input.Project, input.Goal, "foreign", input.Command); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestTaskMessageFixedEmptyBoundary(t *testing.T) {
	s, c, input, b := taskInputFixture(t)
	if batch, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "empty", b); err != nil || len(batch) != 0 {
		t.Fatal(batch, err)
	}
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	if batch, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "empty", b); err != nil || len(batch) != 0 {
		t.Fatal(batch, err)
	}
}

func TestTaskMessageAmbiguousTargetAndRequirementsReplay(t *testing.T) {
	s, c, input, b := taskInputFixture(t)
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	b.AllowUntargeted = false
	if batch, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "ambiguous", b); err != nil || len(batch) != 0 {
		t.Fatal(batch, err)
	}
	targeted := input
	targeted.Command = "targeted"
	targeted.Target = b.Target
	if _, err := s.SubmitTaskMessage(t.Context(), targeted); err != nil {
		t.Fatal(err)
	}
	batch, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "targeted", b)
	if err != nil || len(batch) != 1 || batch[0].Command != "targeted" {
		t.Fatal(batch, err)
	}
	b.RequirementsRevision = "3"
	b.Requirements = "New requirements"
	b.AllowUntargeted = true
	replay, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "targeted", b)
	if err != nil || !reflect.DeepEqual(batch, replay) {
		t.Fatal(replay, err)
	}
	next, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "next", b)
	if err != nil || len(next) != 1 || next[0].RequirementsRevision != "1" || next[0].EffectiveRequirementsRevision != "3" || next[0].EffectiveRequirements != "New requirements" {
		t.Fatal(next, err)
	}
}

func TestTaskInputPrepareFailureRetainsExactBoundary(t *testing.T) {
	s, c, input, b := taskInputFixture(t)
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	var guard sync.Mutex
	port := ExecutionAuthority{TaskInput: func(ctx context.Context, claim CallExecutionClaim, apply func(TaskInputBoundary) error) error {
		guard.Lock()
		defer guard.Unlock()
		return apply(b)
	}}
	e := NewAgentExecutor(s, port)
	request := InvocationRequest{ID: "prepare-call"}
	dispatched := 0
	dispatch := func(context.Context, InvocationRequest) (string, error) { dispatched++; return "dispatch", nil }
	fail := errors.New("prepare response lost")
	if _, err := e.dispatchInvocationInbox(t.Context(), c, &request, dispatch, func(context.Context, *InvocationRequest) error { return fail }); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	receipt, err := s.TaskMessage(t.Context(), input.Project, input.Goal, input.Task, input.Command)
	if err != nil || receipt.Invocation != "prepare-call" || receipt.State != "invocation_received" || dispatched != 0 {
		t.Fatal(receipt, err)
	}
	input.Command = "late"
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	b.Requirements = "Later requirements"
	b.RequirementsRevision = "3"
	if _, err := e.dispatchInvocationInbox(t.Context(), c, &request, dispatch, nil); err != nil {
		t.Fatal(err)
	}
	if len(request.Content) != 1 || !strings.Contains(request.Content[0].Text, "Current requirements") || strings.Contains(request.Content[0].Text, "Later requirements") || !strings.Contains(request.Content[0].Text, "Ask BEFORE the affected action") {
		t.Fatal(request.Content)
	}
	late, err := s.TaskMessage(t.Context(), input.Project, input.Goal, input.Task, input.Command)
	if err != nil || late.State != "waiting" {
		t.Fatal(late, err)
	}
}

func TestTaskInputBoundaryValidatesManifestScope(t *testing.T) {
	s, c, input, b := taskInputFixture(t)
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	b.Task = "foreign"
	if _, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "foreign", b); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	b.Task = input.Task
	b.Eligible = false
	if batch, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "ineligible", b); err != nil || len(batch) != 0 {
		t.Fatal(batch, err)
	}
}

func TestTaskMessageSubscriptionAndSnapshotShareEvidenceSequence(t *testing.T) {
	s, _, input, _ := taskInputFixture(t)
	input.Task = "task-with-no-run"
	sub, _, err := s.SubscribeProjectRunLog(t.Context(), input.Project, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Cancel()
	first, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-sub.Events():
		if event.Batch.Sequence != first.TimelineSequence || event.Batch.Run != "" || event.Batch.Target != "task_input" || len(event.Batch.Observations) != 0 {
			t.Fatal(event)
		}
	case <-t.Context().Done():
		t.Fatal("no input publication")
	}
	if _, err = s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	input.Command = "next-publication"
	second, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	event := <-sub.Events()
	if event.Batch.Sequence != second.TimelineSequence {
		t.Fatal("replay published a duplicate", event)
	}
}

func TestTaskMessageConcurrentReceiptReplayAndBinding(t *testing.T) {
	s, c, input, b := taskInputFixture(t)
	start := make(chan struct{})
	receipts := make(chan TaskMessageReceipt, 2)
	errs := make(chan error, 3)
	for i := 0; i < 2; i++ {
		go func() { <-start; r, e := s.SubmitTaskMessage(context.Background(), input); receipts <- r; errs <- e }()
	}
	go func() {
		<-start
		_, e := s.bindLaneMessages(context.Background(), c.Lane, c.Run, "racing", b)
		errs <- e
	}()
	close(start)
	for i := 0; i < 3; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	a, z := <-receipts, <-receipts
	if a.Sequence != z.Sequence || a.TimelineSequence != z.TimelineSequence {
		t.Fatal(a, z)
	}
	batch, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "racing", b)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "after-race", b)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch)+len(next) != 1 {
		t.Fatal(batch, next)
	}
}

func TestTaskMessageExplicitTargetSelectionPreservesOriginal(t *testing.T) {
	s, c, input, b := taskInputFixture(t)
	original, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	b.AllowUntargeted = false
	selectTarget := TaskMessageTargetCommand{Project: input.Project, Goal: input.Goal, Task: input.Task, Command: "choose-work", MessageCommand: input.Command, Target: b.Target}
	first, err := s.SelectTaskMessageTarget(t.Context(), selectTarget)
	if err != nil {
		t.Fatal(err)
	}
	changed := selectTarget
	changed.Command = "stale-selection"
	changed.Target = "another-work"
	if _, err = s.SelectTaskMessageTarget(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	assertSelectedTaskInputProvenance(t, s, input, original, b.Target)
	batch, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "selected-call", b)
	if err != nil || len(batch) != 1 || batch[0].Command != input.Command || batch[0].SelectedTargetCommand != selectTarget.Command {
		t.Fatal(batch, err)
	}
	replay, err := s.SelectTaskMessageTarget(t.Context(), selectTarget)
	if err != nil || first != replay {
		t.Fatal(replay, err)
	}
	changed.ExpectedSelection = selectTarget.Command
	if _, err = s.SelectTaskMessageTarget(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestTaskMessageReplayRejectsChangedProvenance(t *testing.T) {
	s, _, input, _ := taskInputFixture(t)
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	var err error
	changed := input
	changed.RequirementsRevision = "2"
	if _, err = s.SubmitTaskMessage(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	changed = input
	changed.Target = "other-work"
	if _, err = s.SubmitTaskMessage(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}

}

func TestTaskMessageSnapshotAndSubscriptionHighWater(t *testing.T) {
	s, _, input, _ := taskInputFixture(t)
	input.Task = "task-with-no-run"
	first, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.OpenRunLogSnapshot(t.Context(), input.Project, input.Goal, input.Task)
	if err != nil || snapshot.HighWater() != first.TimelineSequence || len(snapshot.Candidates()) != 0 {
		t.Fatal(snapshot, err)
	}
	another, high, err := s.SubscribeProjectRunLog(t.Context(), input.Project, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer another.Cancel()
	if high != first.TimelineSequence {
		t.Fatal(high, first)
	}

}

func assertSelectedTaskInputProvenance(t *testing.T, s *Store, input TaskMessageCommand, original TaskMessageReceipt, target string) {
	t.Helper()
	selected, err := s.TaskMessage(t.Context(), input.Project, input.Goal, input.Task, input.Command)
	if err != nil || selected.Target != "" || selected.SelectedTarget != target || selected.Sequence != original.Sequence || selected.Body != original.Body {
		t.Fatal(selected, err)
	}

}

func TestTaskMessageOlderTargetReceiptSurvivesLaterChoice(t *testing.T) {
	s, _, input, b := taskInputFixture(t)
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	first := TaskMessageTargetCommand{Project: input.Project, Goal: input.Goal, Task: input.Task, Command: "first-choice", MessageCommand: input.Command, Target: b.Target}
	original, err := s.SelectTaskMessageTarget(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.Command = "second-choice"
	second.Target = "new-choice"
	second.ExpectedSelection = first.Command
	if _, err = s.SelectTaskMessageTarget(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	replay, found, err := s.QueryTaskMessageTarget(t.Context(), first)
	if err != nil || !found || replay != original {
		t.Fatal(replay, found, err)
	}
	first.Target = "changed-command"
	if _, _, err = s.QueryTaskMessageTarget(t.Context(), first); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestTaskMessageInterpretationCorrectionDoesNotRequireAmendment(t *testing.T) {
	s, c, input, boundary := taskInputFixture(t)
	input.Body = "The registered requirements are complete. The origin link is provenance, not an additional requirement. Correct the interpretation and use normal recovery."
	input.RequirementsRevision = boundary.RequirementsRevision
	if _, err := s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	messages, err := s.bindLaneMessages(t.Context(), c.Lane, c.Run, "clarification-call", boundary)
	if err != nil || len(messages) != 1 {
		t.Fatal(messages, err)
	}
	prompt := taskMessagePrompt(messages[0])
	for _, guidance := range []string{"clarification or correction of interpretation", "does not itself require amendment approval", "Existing owners still decide continuation versus fresh execution", "genuine unresolved user choice", "this input grants no tool authority", input.Body} {
		if !strings.Contains(prompt, guidance) {
			t.Fatalf("missing interpretation boundary %q", guidance)
		}
	}
	if messages[0].RequirementsRevision != boundary.RequirementsRevision || messages[0].EffectiveRequirementsRevision != boundary.RequirementsRevision {
		t.Fatal("clarification changed requirements", messages[0])
	}
}
