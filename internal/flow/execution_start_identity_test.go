package flow

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestCheckpointStartReplayAndRepeatedStops(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		preview := mustStartPreview(t, r, caller, target, StartExact)
		command := startCommand(preview, fmt.Sprintf("checkpoint-start-%d", i))
		command.Checkpoints = []ExecutionStartCheckpoint{{Goal: b.ID, Task: target.Task, Reference: "refs/checkpoints/selected"}}
		commit := fmt.Sprintf("%040x", i+1)
		command.ResolvedCommits = map[TaskID]string{target.Task: commit}
		receipt, err := r.StartExecution(t.Context(), caller, command)
		if err != nil || len(receipt.Workflows) != 1 {
			t.Fatal(receipt, err)
		}
		w := receipt.Workflows[0]
		if seen[w.WorkflowRun] || w.StartCommit != commit {
			t.Fatal(w)
		}
		seen[w.WorkflowRun] = true
		assertCheckpointStartReplay(t, r, caller, command, receipt)
		assertCheckpointStartClaim(t, r, b, i, w)
		stop, err := r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: target, CommandID: fmt.Sprintf("stop-%d", i), ExpectedGeneration: preview.HoldGeneration, Reason: "end this attempt"})
		if err != nil || !stop.Active {
			t.Fatal(stop, err)
		}
	}
	pending, err := r.PendingExecutionRequests(t.Context(), b.Project)
	if err != nil || len(pending) > 1 {
		t.Fatal("old workflow dispatched", pending, err)
	}
}

func assertCheckpointStartReplay(t *testing.T, r Root, caller ExecutionControlCaller, command StartExecutionCommand, receipt ExecutionStartReceipt) {
	t.Helper()
	command.ResolvedCommits[command.Target.Task] = "ffffffffffffffffffffffffffffffffffffffff"
	replay, err := r.StartExecution(t.Context(), caller, command)
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal("ref movement changed replay", replay, err)
	}
	command.Checkpoints[0].Reference = "refs/checkpoints/different"
	if _, err = r.StartExecution(t.Context(), caller, command); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed intent accepted", err)
	}
}

func assertCheckpointStartClaim(t *testing.T, r Root, b GoalBundle, attempt int, w ExecutionStartedWorkflow) {
	t.Helper()
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: fmt.Sprintf("claim-%d", attempt)})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	if claim.Request.StartCommit != w.StartCommit || claim.Request.WorkflowRun != w.WorkflowRun || claim.Request.ResumeExisting {
		t.Fatal("wrong immutable start", claim.Request)
	}
	if _, err = r.ReadClaimMaterial(t.Context(), *claim.Request); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentStartRequestReplaysOneWorkflow(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, StartExact)
	command := startCommand(preview, "concurrent-start")
	type result struct {
		receipt ExecutionStartReceipt
		err     error
	}
	results := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() { out, err := r.StartExecution(t.Context(), caller, command); results <- result{out, err} }()
	}
	a, z := <-results, <-results
	if a.err != nil || z.err != nil || !reflect.DeepEqual(a.receipt, z.receipt) || len(a.receipt.Workflows) != 1 {
		t.Fatal(a, z)
	}
	var count int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_workflows WHERE project=? AND task_id=? AND reason='execution_start'`, b.Project, b.Tasks[0].ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestConcurrentDistinctStartsRegisterOnlyOneWorkflow(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, StartExact)
	type result struct {
		receipt ExecutionStartReceipt
		err     error
	}
	ready, results := make(chan struct{}), make(chan result, 2)
	for _, id := range []string{"concurrent-A", "concurrent-B"} {
		go func() {
			<-ready
			out, err := r.StartExecution(t.Context(), caller, startCommand(preview, id))
			results <- result{out, err}
		}()
	}
	close(ready)
	accepted, already := 0, 0
	for range 2 {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		switch got.receipt.Disposition {
		case StartAccepted:
			accepted++
		case StartAlreadyRunning:
			already++
			if len(got.receipt.Workflows) != 0 {
				t.Fatal("concurrent Start created another workflow", got.receipt)
			}
		}
	}
	var count int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_workflows WHERE project=? AND task_id=? AND reason='execution_start'`, b.Project, b.Tasks[0].ID).Scan(&count); err != nil || count != 1 || accepted != 1 || already != 1 {
		t.Fatal("distinct Starts were not serialized", count, accepted, already, err)
	}
}
