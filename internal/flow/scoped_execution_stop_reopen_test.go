package flow

import (
	"errors"
	"reflect"
	"testing"
)

func TestStopAfterReopenDoesNotReviveExecution(t *testing.T) {
	r, q, _, policy := callWaitFixture(t)
	before := mustExecutionScope(t, r, q.Project)
	r = reopenScopeStore(t, r)
	if err := r.Initialize(t.Context(), policy); err != nil {
		t.Fatal(err)
	}
	caller := claimFixtureCaller(q.Project)
	command := StopExecutionCommand{Target: ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, CommandID: "stop-after-reopen", Reason: "operator stop"}
	counts := stopAllocationCounts(t, r)
	assertNoRestartClaim(t, r, q, "before-stop")
	stopped := mustStopExecution(t, r, caller, command)
	if stopped.Generation != 1 || !stopped.Active {
		t.Fatal(stopped)
	}
	after := mustExecutionScope(t, r, q.Project)
	expected := before
	expected.Active, expected.EndReason, expected.Revision = false, "stopped", before.Revision+1
	if !reflect.DeepEqual(after, expected) {
		t.Fatal("Stop rewrote Start identity", after)
	}
	assertNoRestartClaim(t, r, q, "after-stop")
	if _, err := r.RenewLease(t.Context(), RenewLeaseCommand{Project: q.Project, CommandID: "old-token", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); !errors.Is(err, ErrStaleRun) {
		t.Fatal("old claim revived", err)
	}
	if got := stopAllocationCounts(t, r); got != counts {
		t.Fatal("Stop allocated execution/effect/budget", got, counts)
	}
	if replay := mustStopExecution(t, r, caller, command); !reflect.DeepEqual(replay, stopped) {
		t.Fatal(replay)
	}
	command.CommandID, command.ExpectedGeneration = "stop-ended", stopped.Generation
	if _, err := r.StopExecution(t.Context(), caller, command); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal("inactive Start stopped again", err)
	}
}

func TestStopAfterReopenRetainsAuthorityTargetAndGenerationChecks(t *testing.T) {
	r, q, _, policy := callWaitFixture(t)
	r = reopenScopeStore(t, r)
	if err := r.Initialize(t.Context(), policy); err != nil {
		t.Fatal(err)
	}
	caller := claimFixtureCaller(q.Project)
	command := StopExecutionCommand{Target: ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, CommandID: "rejected-stop", Reason: "operator stop"}
	before := mustExecutionScope(t, r, q.Project)
	cases := []struct {
		name    string
		caller  ExecutionControlCaller
		command StopExecutionCommand
		want    error
	}{
		{"nonoperator", ExecutionControlCaller{Project: q.Project, Principal: "viewer", AuthorityRevision: "current"}, command, ErrExecutionControlAuthority},
		{"foreign-caller", claimFixtureCaller("foreign"), command, ErrExecutionControlAuthority},
		{"missing-authority", ExecutionControlCaller{Project: q.Project, Principal: "operator", Operator: true}, command, ErrExecutionControlAuthority},
	}
	stale := command
	stale.ExpectedGeneration = 9
	cases = append(cases, struct {
		name    string
		caller  ExecutionControlCaller
		command StopExecutionCommand
		want    error
	}{"stale-generation", caller, stale, ErrExecutionStartStale})
	foreign := command
	foreign.Target.Task = "unrelated"
	cases = append(cases, struct {
		name    string
		caller  ExecutionControlCaller
		command StopExecutionCommand
		want    error
	}{"foreign-target", caller, foreign, ErrNotFound})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := r.StopExecution(t.Context(), c.caller, c.command); !errors.Is(err, c.want) {
				t.Fatal(err)
			}
			if got := mustExecutionScope(t, r, q.Project); !reflect.DeepEqual(got, before) {
				t.Fatal("rejected Stop changed scope", got)
			}
		})
	}
}

func assertNoRestartClaim(t *testing.T, r Root, q ExecutionRequest, id string) {
	t.Helper()
	c, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: q.Project, CommandID: id})
	if err != nil || c.Request != nil || c.Reason != "execution_scope_required" {
		t.Fatal("expired Start gained authority", c, err)
	}
}

func stopAllocationCounts(t *testing.T, r Root) [4]int {
	t.Helper()
	var counts [4]int
	for i, table := range []string{"flow_workflows", "flow_executions", "flow_execution_operations", "flow_token_allocations"} {
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&counts[i]); err != nil {
			t.Fatal(err)
		}
	}
	return counts
}
