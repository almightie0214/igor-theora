package flow

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

func TestExecutionControlClaimPauseRace(t *testing.T) {
	for i := range 20 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			r, b, caller, pause := controlFixture(t)
			ctx := context.Background()
			start := make(chan struct{})
			claims := make(chan ClaimReceipt, 1)
			errors := make(chan error, 2)
			command := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "race-claim"}
			go func() { <-start; receipt, err := r.Claim(ctx, command); claims <- receipt; errors <- err }()
			go func() { <-start; _, err := r.SetExecutionPaused(ctx, caller, pause); errors <- err }()
			close(start)
			for range 2 {
				if err := <-errors; err != nil {
					t.Error(err)
				}
			}
			claim := <-claims
			q, err := r.QueryExecutionControl(ctx, caller, b.Project)
			if err != nil || !q.Control.Paused {
				t.Fatal(q, err)
			}
			assertControlRaceOutcome(t, r, command, claim, q)
			command.CommandID = "after-pause"
			blocked, err := r.Claim(ctx, command)
			if err != nil || blocked.Request != nil || blocked.Reason != "execution_paused" {
				t.Fatal(blocked, err)
			}
		})
	}
}

func assertControlRaceOutcome(t *testing.T, r Root, command ClaimCommand, claim ClaimReceipt, q ExecutionControlQuery) {
	t.Helper()
	if claim.Request == nil {
		if claim.Reason != "execution_paused" || len(q.ExistingRuns) != 0 {
			t.Fatal(claim, q)
		}
		return
	}
	if len(q.ExistingRuns) != 1 || q.ExistingRuns[0].Run != claim.Request.RunID || q.ExistingRuns[0].State != "running" {
		t.Fatal(q)
	}
	replay, err := r.Claim(context.Background(), command)
	if err != nil || !replay.Replayed || !reflect.DeepEqual(replay.Request, claim.Request) {
		t.Fatal(replay, err)
	}
}

func TestExecutionControlDrainAndParkAreSeparate(t *testing.T) {
	for _, class := range []string{"success", "parked", "effect_unknown"} {
		t.Run(class, func(t *testing.T) {
			r, b, caller, c := controlFixture(t)
			ctx := context.Background()
			claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim-a"})
			if err != nil || claim.Request == nil {
				t.Fatal(claim, err)
			}
			before := executionOwnedRows(t, r)
			if _, err = r.SetExecutionPaused(ctx, caller, c); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, executionOwnedRows(t, r)) {
				t.Fatal("pause changed Run or reservation")
			}
			result := successResult(*claim.Request)
			result.Class = class
			result.Outputs = nil // scope fixture Units declare no output ports.
			joinExecutionFixture(t, r, result.Project, result.RunID)
			if _, err = r.Settle(ctx, result); err != nil {
				t.Fatal(err)
			}
			c.CommandID, c.ExpectedRevision, c.Paused = "resume", 1, false
			before = executionOwnedRows(t, r)
			if _, err = r.SetExecutionPaused(ctx, caller, c); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, executionOwnedRows(t, r)) {
				t.Fatal("resume changed Run or reservation")
			}
			assertControlSettlement(t, r, *claim.Request, class)
		})
	}
}

func assertControlSettlement(t *testing.T, r Root, request ExecutionRequest, class string) {
	t.Helper()
	ctx := context.Background()
	q, err := r.QueryRuntime(ctx, request.Project, request.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if class == "success" {
		node := q.Snapshot.Units[request.WorkUnit]
		if node.State != WorkSucceeded || node.AcceptedRun != request.RunID || q.Units[request.WorkUnit].SlotState != "" {
			t.Fatal(q)
		}
	} else {
		assertQuerySettlement(t, q, request, class)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: request.Project, Goal: request.Goal, CommandID: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if class == "success" && next.Request == nil {
		t.Fatal(next)
	}
	if class != "success" && next.Request != nil {
		t.Fatal("resume bypassed park/effect", next)
	}
}

func TestExecutionControlReopenPreservesUnknownHistory(t *testing.T) {
	r, b, caller, c := controlFixture(t)
	ctx := context.Background()
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, "d")}
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: otherScopeGoal().Bundle}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	c.ExpectedScopeRevision = 2
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: "other-goal", CommandID: "claim-a", Resources: map[WorkID]ExecutionResources{"other-node": {EffectKeys: []string{"shared"}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	pause, err := r.SetExecutionPaused(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	result := SettleCommand{Project: claim.Request.Project, RunID: claim.Request.RunID, CommandID: "unknown", ResultID: "unknown", ReplayClass: ReplayUnknown, Class: "effect_unknown", EffectState: "unknown"}
	joinExecutionFixture(t, r, result.Project, result.RunID)
	if _, err = r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ApproveExecutionScope(ctx, scopeApprovalDraft(t, r, request, "shrink")); err != nil {
		t.Fatal(err)
	}
	before := executionOwnedRows(t, r)
	reopened := reopenScopeStore(t, r)
	assertControlReopenReceipt(t, reopened, caller, c, pause)
	if err = reopened.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, executionOwnedRows(t, reopened)) {
		t.Fatal("reopen rewrote quarantine")
	}
	blocked, err := reopened.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "blocked"})
	if err != nil || blocked.Request != nil || blocked.Reason != "execution_paused" {
		t.Fatal(blocked, err)
	}
	assertControlEndedHistory(t, reopened, claim.Request.Project, claim.Request.RunID)
	c.ExpectedScopeRevision = 3
	c.CommandID, c.ExpectedRevision, c.Paused = "resume", 1, false
	if _, err = reopened.SetExecutionPaused(ctx, caller, c); err != nil {
		t.Fatal(err)
	}
	assertControlEndedHistory(t, reopened, claim.Request.Project, claim.Request.RunID)
	if !reflect.DeepEqual(before, executionOwnedRows(t, reopened)) {
		t.Fatal("resume rewrote quarantine")
	}
}

func TestExecutionControlProjectIsolation(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	caller := ExecutionControlCaller{Project: "another-project", Principal: "operator", Operator: true, AuthorityRevision: "control-test"}
	pause := SetExecutionPausedCommand{Project: caller.Project, CommandID: "pause", Paused: true, Reason: "pause before approval"}
	if _, err := r.SetExecutionPaused(ctx, caller, pause); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "unaffected"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	caller.Project = b.Project
	if _, err = r.SetExecutionPaused(ctx, caller, pause); err == nil {
		t.Fatal("foreign Project authority accepted")
	}
}

func executionOwnedRows(t *testing.T, r Root) map[string][]string {
	t.Helper()
	out := make(map[string][]string)
	for _, query := range []string{
		`SELECT json_array(project,id,state,hex(fixed_inputs),hex(fixed_policy)) FROM flow_execution_records ORDER BY project,id`,
		`SELECT json_array(project,run_id,hex(resources)) FROM flow_execution_resources ORDER BY project,run_id`,
		`SELECT hex(result_identity) FROM flow_receipts WHERE command_id IN ('claim-a','claim-b') ORDER BY command_id`,
	} {
		rows, err := r.store.db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var value string
			if err = rows.Scan(&value); err != nil {
				t.Fatal(err)
			}
			out[query] = append(out[query], value)
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		if err = rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func assertControlReopenReceipt(t *testing.T, reopened Root, caller ExecutionControlCaller, c SetExecutionPausedCommand, pause ExecutionControlReceipt) {
	t.Helper()
	ctx := context.Background()
	q, err := reopened.QueryExecutionControl(ctx, caller, c.Project)
	if err != nil || !reflect.DeepEqual(q.Control, pause) || len(q.ExistingRuns) != 0 {
		t.Fatal(q, err)
	}
	replay, err := reopened.SetExecutionPaused(ctx, caller, c)
	if err != nil || !reflect.DeepEqual(replay, pause) {
		t.Fatal(replay, err)
	}
}

func assertControlEndedHistory(t *testing.T, r Root, project ProjectKey, run string) {
	t.Helper()
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: project, RunID: run}) {
		t.Fatal("ended executor became live")
	}
	var state, effect string
	if err := r.store.db.QueryRow(`SELECT json_extract(result,'$.Class'),json_extract(result,'$.EffectState') FROM flow_execution_observations WHERE project=? AND run_id=?`, project, run).Scan(&state, &effect); err != nil || state != "effect_unknown" || effect != "unknown" {
		t.Fatal("unknown history changed", state, effect, err)
	}
}
