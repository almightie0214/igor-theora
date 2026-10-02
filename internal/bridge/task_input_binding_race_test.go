package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

var errTaskInputProbe = errors.New("test stops after packet binding, before provider dispatch")

// Executes real Studio loop admission and the actual Bridge input guard. The
// dispatch port reports a deliberate no-send failure, never model/effect success.
func executeTaskInputProbe(ctx context.Context, rt *bridgeRuntime, q flow.ExecutionRequest, m studio.RunManifest, authority studio.ExecutionAuthority, observe func(studio.InvocationRequest)) (studio.LoopResult, error) {
	var material struct{ Role struct{ Output string } }
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return studio.LoopResult{}, err
	}
	input := studio.InvocationRequest{ID: "probe", Scope: studio.InvocationScope{Provider: "provider", Principal: "fixture", Model: "model", Protocol: "fixture-protocol"}, RouteRevision: "fixture", CapabilityRevision: "fixture", OutputContract: material.Role.Output, Content: []studio.InvocationContent{{ID: "fixture-reference", Role: "user", Kind: "text", Text: "Observe the real operator input boundary only."}}}
	c := studio.LoopCommand{Lane: m.Admission.Lane, Run: m.ID, Claim: &studio.CallExecutionClaim{Project: string(q.Project), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}, Progress: studio.ProgressPolicy{Revision: "task-input-probe", WindowSteps: 2}}
	return studio.NewAgentExecutor(rt.agents.store, authority).ExecutePreparedRun(ctx, c, input, func(_ context.Context, packet studio.InvocationRequest) (string, error) {
		observe(packet)
		return "", errTaskInputProbe
	})
}

func approveInputRaceAmendment(t *testing.T, api *LocalAPI, token, id string) flow.TaskRequirementsReceipt {
	t.Helper()
	preview := localResult[flow.TaskRequirementsPreview](t, api, token, "/api/task/requirements/preview", localRequirementsPreview{Project: "project", Goal: "goal", Task: "A", Proposed: "new accepted requirements for input ordering"})
	return localResult[flow.TaskRequirementsReceipt](t, api, token, "/api/task/requirements/approve", localRequirementsApproval{Project: "project", CommandID: id, Preview: preview})
}

func TestTaskInputRealBridgeBindingRetainsPacketAgainstAdoption(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "bind-first")
	m := admitDetailFixture(t, rt, q)
	original := operatorInput(t, api, token, "input-before-bind", "use current constraints; this grants no authority")
	approved := approveInputRaceAmendment(t, api, token, "amend-after-bind")
	guard := taskInputGuard(rt.root)
	frozen, release := make(chan struct{}), make(chan struct{})
	authority := studio.ExecutionAuthority{TaskInput: func(ctx context.Context, claim studio.CallExecutionClaim, apply func(studio.TaskInputBoundary) error) error {
		return guard(ctx, claim, func(b studio.TaskInputBoundary) error {
			if err := apply(b); err != nil {
				return err
			}
			close(frozen)
			<-release
			return nil
		})
	}}
	packets := make(chan studio.InvocationRequest, 1)
	finished := make(chan error, 1)
	go func() {
		_, err := executeTaskInputProbe(t.Context(), rt, q, m, authority, func(p studio.InvocationRequest) { packets <- p })
		finished <- err
	}()
	select {
	case <-frozen:
	case err := <-finished:
		t.Fatalf("did not reach binding: %v", err)
	}
	attempted, applied := make(chan struct{}), make(chan error, 1)
	go func() {
		close(attempted)
		_, err := rt.root.flow.ApplyTaskRequirements(t.Context(), api.flowCaller(), "project", approved.CommandID, inputRaceRequirementsGuard(t.Context(), rt, nil))
		applied <- err
	}()
	<-attempted
	close(release)
	if err := <-applied; !errors.Is(err, flow.ErrRequirementsPending) {
		t.Fatal(err)
	}
	packet := <-packets
	if err := <-finished; err == nil {
		t.Fatal("no-send failure reported success")
	}
	assertInputRaceReceipt(t, rt, original, packet, "1")
}

func assertInputRaceReceipt(t *testing.T, rt *bridgeRuntime, original studio.TaskMessageReceipt, packet studio.InvocationRequest, revision string) {
	t.Helper()
	receipt, err := rt.agents.store.TaskMessage(t.Context(), "project", "goal", "A", original.Command)
	if err != nil || receipt.State != "invocation_received" || receipt.Invocation != packet.ID || receipt.RequirementsRevision != "1" || receipt.EffectiveRequirementsRevision != revision {
		t.Fatal(receipt, err)
	}
	raw, err := json.Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), original.Body) {
		t.Fatal("packet omitted original operator input")
	}
}

func inputRaceRequirementsGuard(ctx context.Context, rt *bridgeRuntime, afterCommit func()) func([]flow.WorkRecoveryBinding, func([]flow.WorkRecoveryBinding) error) error {
	return func(sources []flow.WorkRecoveryBinding, commit func([]flow.WorkRecoveryBinding) error) error {
		bindings := make([]studio.WorkRecoveryBinding, len(sources))
		for i, source := range sources {
			bindings[i] = studioRecoveryBinding(source)
		}
		err := rt.agents.store.WithTaskRequirementsBoundary(ctx, bindings, func(groups []studio.WorkRecoveryBinding) error {
			if err := commit(flowRequirementsBindings(groups)); err != nil {
				return err
			}
			if afterCommit != nil {
				afterCommit()
			}
			return nil
		})
		if errors.Is(err, studio.ErrConflict) {
			return flow.ErrRequirementsPending
		}
		return err
	}
}

func TestTaskInputRealBridgeAdoptionBeforeFreshBinding(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	original := operatorInput(t, api, token, "before-adoption", "clarification with its original baseline")
	approved := approveInputRaceAmendment(t, api, token, "adopt-first")
	committed, release := make(chan struct{}), make(chan struct{})
	applied := make(chan error, 1)
	go func() {
		_, err := rt.root.flow.ApplyTaskRequirements(t.Context(), api.flowCaller(), "project", approved.CommandID, inputRaceRequirementsGuard(t.Context(), rt, func() { close(committed); <-release }))
		applied <- err
	}()
	select {
	case <-committed:
	case err := <-applied:
		t.Fatalf("adoption did not commit: %v", err)
	}
	attempted, claimed := make(chan struct{}), make(chan flow.ClaimReceipt, 1)
	claimError := make(chan error, 1)
	go func() {
		close(attempted)
		r, err := rt.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "after-adoption", ReplayClass: flow.ReplaySideEffectFree})
		claimed <- r
		claimError <- err
	}()
	<-attempted
	close(release)
	if err := <-applied; err != nil {
		t.Fatal(err)
	}
	claim := <-claimed
	if err := <-claimError; err != nil || claim.Request != nil || claim.Reason != "execution_held" {
		t.Fatal("adoption silently started execution", claim, err)
	}
	localStartTarget(t, api, token, flow.ExecutionTarget{Kind: flow.TargetTask, Project: "project", Goal: "goal", Task: "A"}, "explicit-start-after-adoption", flow.StartExact)
	q := harnessClaim(t, rt.root.flow, "explicit-claim-after-adoption")
	m := admitDetailFixture(t, rt, q)
	var packet studio.InvocationRequest
	result, err := executeTaskInputProbe(t.Context(), rt, q, m, studio.ExecutionAuthority{TaskInput: taskInputGuard(rt.root)}, func(p studio.InvocationRequest) { packet = p })
	if err == nil || packet.ID == "" || result.Outcome == "completed" {
		t.Fatal("probe did not stop after real binding", result, err)
	}
	assertInputRaceReceipt(t, rt, original, packet, "2")
	raw, err := json.Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), approved.Preview.Proposed) {
		t.Fatal("new effective requirements missing", string(raw))
	}
}
