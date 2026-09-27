package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestStudioClaimRequestPreservesConsumedFlowMaterial(t *testing.T) {
	request, material := claimConversionFixture()
	converted, err := studioClaimRequest(request, material)
	if err != nil {
		t.Fatal(err)
	}
	assertClaimRawJSON(t, converted.TaskGraph, request.TaskGraph)
	assertClaimRawJSON(t, converted.ExecutionGraph, request.ExecutionGraph)
	assertClaimRawJSON(t, converted.Inputs, request.Inputs)
	assertClaimRawJSON(t, converted.Policy, request.Policy)
	assertClaimRawJSON(t, converted.ExecutionPolicy, request.ExecutionPolicy)
	assertClaimIdentity(t, converted, request)
	assertClaimMaterial(t, converted, material)
	assertDetachedClaim(t, converted, request, material)
}

func TestStudioClaimRequestPreservesFreshRecoveryProvenance(t *testing.T) {
	request, material := claimConversionFixture()
	request.ContinuationRun, request.ReplacedRuns, request.Checkpoint = "", nil, nil
	request.FreshRecovery = &flow.WorkRecoveryBinding{Project: "project", Goal: "goal", Task: "task", SourceNode: "old-node", SourceRun: "old-run", Sources: []flow.WorkRecoverySource{{Node: "ancestor", Runs: []string{"ancestor-run"}}, {Node: "old-node", Runs: []string{"old-run"}}}, DecisionID: "decision"}
	converted, err := studioClaimRequest(request, material)
	if err != nil {
		t.Fatal(err)
	}
	if converted.FreshRecovery == nil {
		t.Fatal("fresh accounting provenance was not preserved", converted.FreshRecovery)
	}
	actual, _ := json.Marshal(converted.FreshRecovery)
	assertClaimRawJSON(t, actual, request.FreshRecovery)
	request.FreshRecovery.Sources[0].Runs[0] = "changed"
	if converted.FreshRecovery.Sources[0].Runs[0] != "ancestor-run" {
		t.Fatal("recovery request aliases Flow owner evidence")
	}
}

func assertClaimIdentity(t *testing.T, converted studio.NodeRunRequest, request flow.ExecutionRequest) {
	t.Helper()
	if converted.Project != string(request.Project) || converted.Goal != string(request.Goal) || converted.Task != string(request.Task) || converted.Node != string(request.Node) || converted.RunID != request.RunID || converted.ClaimToken != request.ClaimToken {
		t.Fatal("claim identity changed during conversion")
	}
}

func assertClaimMaterial(t *testing.T, converted studio.NodeRunRequest, material flow.ClaimMaterial) {
	t.Helper()
	input := converted.Material.Inputs["source"]
	if !bytes.Equal(input.Payload, material.Inputs["source"].Payload) || input.Digest != material.Inputs["source"].Digest || !reflect.DeepEqual(input.Sources, material.Inputs["source"].Sources) {
		t.Fatal("claim input material changed during conversion")
	}
	if len(converted.InputProjection) != 0 || converted.Material.GoalObjective != material.GoalObjective || converted.Material.TaskObjective != material.TaskObjective {
		t.Fatal("claim material was projected or changed")
	}
}

func assertDetachedClaim(t *testing.T, converted studio.NodeRunRequest, request flow.ExecutionRequest, material flow.ClaimMaterial) {
	t.Helper()
	request.Checkpoint[0] = 'x'
	request.ReplacedRuns[0] = "changed"
	inputMaterial := material.Inputs["source"]
	inputMaterial.Payload[0] = 'x'
	inputMaterial.Sources[0] = "changed"
	input := converted.Material.Inputs["source"]
	if converted.Checkpoint[0] == 'x' || converted.ReplacedRuns[0] == "changed" || input.Payload[0] == 'x' || input.Sources[0] == "changed" {
		t.Fatal("Studio request aliases Flow-owned bytes")
	}
}

func TestStudioClaimRequestRejectsInvalidClaimMaterial(t *testing.T) {
	request, material := claimConversionFixture()
	tests := map[string]func(*flow.ExecutionRequest, *flow.ClaimMaterial){
		"identity": func(q *flow.ExecutionRequest, _ *flow.ClaimMaterial) { q.Project = "" },
		"node":     func(_ *flow.ExecutionRequest, m *flow.ClaimMaterial) { m.Node.ID = "other" },
		"binding": func(_ *flow.ExecutionRequest, m *flow.ClaimMaterial) {
			input := m.Inputs["source"]
			input.Binding.ID = "other"
			m.Inputs["source"] = input
		},
		"digest": func(_ *flow.ExecutionRequest, m *flow.ClaimMaterial) {
			input := m.Inputs["source"]
			input.Digest = [32]byte{}
			m.Inputs["source"] = input
		},
	}
	for name, corrupt := range tests {
		t.Run(name, func(t *testing.T) {
			q, m := request, material
			m.Inputs = cloneClaimInputs(material.Inputs)
			corrupt(&q, &m)
			if _, err := studioClaimRequest(q, m); !errors.Is(err, studio.ErrConflict) {
				t.Fatalf("invalid material error = %v", err)
			}
		})
	}
}

func TestDevelopmentContinuationWorkspaceUsesClaimMaterialBoundary(t *testing.T) {
	request, material := claimConversionFixture()
	material.Node.ID = "other"
	binding := AgentBinding{Development: &DevelopmentBinding{}, FixPreviousLane: &studio.LaneRef{}}
	_, err := (&agentRuntime{}).developmentContinuationWorkspace(context.Background(), request, binding, material, flow.FixAssignment{})
	if !errors.Is(err, studio.ErrConflict) {
		t.Fatalf("invalid continuation material reached workspace selection: %v", err)
	}
}

func claimConversionFixture() (flow.ExecutionRequest, flow.ClaimMaterial) {
	payload := []byte{0xff, 0x00, 'r', 'a', 'w'}
	binding := flow.ArtifactBinding{ID: "artifact", Project: "project", ProducerRun: "producer", Type: "text"}
	policy := flow.RetryPolicy{Revision: 3, MaxRetries: 2, OnExhausted: flow.ExhaustedPark}
	node := flow.Node{ID: "node", Key: "node", ExecutorKey: "executor", Policy: &policy, Inputs: []flow.Port{{Name: "source", Type: "text"}}}
	request := flow.ExecutionRequest{
		Project:         "project",
		Goal:            "goal",
		Task:            "task",
		Node:            "node",
		RunID:           "run",
		Ordinal:         4,
		Epoch:           5,
		ClaimToken:      "claim",
		TaskGraph:       flow.GraphRevision{ID: "goal-graph", Revision: 6, ContentDigest: [32]byte{1}},
		ExecutionGraph:  flow.GraphRevision{ID: "task-graph", Revision: 7, ContentDigest: [32]byte{2}},
		ExecutorKey:     "executor",
		Inputs:          map[string]flow.ArtifactBinding{"source": binding},
		Policy:          policy,
		ScopeRevision:   8,
		ExecutionPolicy: flow.ExecutionPolicyReceipt{Project: "project", CommandID: "policy", Revision: 9, Principal: "operator", AuthorityRevision: "authority", Reason: "approved", Digest: [32]byte{3}},
		ReplayClass:     flow.ReplaySideEffectFree,
		ReplacedRuns:    []string{"replaced"},
		ContinuationRun: "continued",
		Checkpoint:      []byte{0x00, 0xfe, 'c'},
		RemainingWork:   "finish",
		BudgetReference: "budget",
	}
	material := flow.ClaimMaterial{
		GoalObjective: "goal objective",
		TaskObjective: "task objective",
		Node:          node,
		Inputs: map[string]flow.ClaimArtifact{
			"source": {Binding: binding, Digest: sha256.Sum256(payload), Payload: payload, Sources: []string{"source-artifact"}},
		},
	}
	return request, material
}

func cloneClaimInputs(inputs map[string]flow.ClaimArtifact) map[string]flow.ClaimArtifact {
	cloned := make(map[string]flow.ClaimArtifact, len(inputs))
	for port, input := range inputs {
		input.Payload = bytes.Clone(input.Payload)
		input.Sources = append([]string(nil), input.Sources...)
		cloned[port] = input
	}
	return cloned
}

func assertClaimRawJSON(t *testing.T, actual json.RawMessage, expected any) {
	t.Helper()
	raw, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, raw) || len(actual) == 0 || actual[0] == '"' {
		t.Fatalf("raw JSON changed or string-encoded: %s", actual)
	}
}
