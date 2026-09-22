//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestContinuationReplacementRetainsAdmittedCrew(t *testing.T) {
	for _, role := range []crew.RoleID{crew.RoleReviewer, crew.RoleFixer, crew.RoleImplementer} {
		t.Run(string(role), func(t *testing.T) {
			rt, binding := developmentRuntimeWithReview(t, nil)
			binding.Crew.Agent = crew.AgentID(role)
			binding.Crew.Tools = []crew.ToolID{"workspace.read"}
			harnessPublish(t, rt.root.flow)
			original := harnessClaim(t, rt.root.flow, "original-route")
			admitReplacementCrewFixture(t, rt, original, binding)
			stopped := fakeResult(original)
			stopped.Class, stopped.Reason, stopped.Outcome = "parked", "model_capability_options_unavailable", ""
			stopped.Outputs, stopped.Checkpoint = nil, []byte(`{}`)
			if _, err := rt.root.flow.Settle(t.Context(), stopped); err != nil {
				t.Fatal(err)
			}
			if _, err := rt.root.flow.ResumeParked(t.Context(), flow.ResumeParkedCommand{Project: original.Project, CommandID: "correct-route", ExpectedRun: original.RunID}); err != nil {
				t.Fatal(err)
			}
			next := harnessClaim(t, rt.root.flow, "admitted-successor")
			retained := admitReplacementCrewFixture(t, rt, next, binding)
			retry := fakeResult(next)
			retry.Class, retry.Outcome, retry.Outputs = "retryable_failure", "", nil
			if _, err := rt.root.flow.Settle(t.Context(), retry); err != nil {
				t.Fatal(err)
			}
			replacement := harnessClaim(t, rt.root.flow, "replacement")
			current, err := rt.root.crew.QueryCurrent(t.Context(), "project")
			if err != nil {
				t.Fatal(err)
			}
			current.Routes[0].Effort = "medium"
			if _, err := rt.root.crew.Publish(t.Context(), crew.PublishCommand{Project: current.Project, Command: "later-configuration", ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes}); err != nil {
				t.Fatal(err)
			}
			binding.Crew.Revision, binding.Crew.ConfigDigest = 0, crew.Digest{}
			session := &developmentSession{rt: rt}
			bound, err := session.bindContinuationCrew(t.Context(), replacement, binding, retained)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := rt.root.crew.Resolve(t.Context(), bound.Crew)
			if err != nil || snapshot.Digest() != retained.Admission.CrewDigest {
				t.Fatal("replacement selected newer Crew instead of retained admission", err)
			}
		})
	}
}

func admitReplacementCrewFixture(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) studio.RunManifest {
	t.Helper()
	material, err := rt.root.flow.ReadClaimMaterial(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	request, err := studioClaimRequest(q, material)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := rt.root.crew.Resolve(t.Context(), b.Crew)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snapshot.Material())
	captured, err := studio.CaptureCrewMaterial(raw, snapshot.Digest())
	if err != nil {
		t.Fatal(err)
	}
	m, err := rt.agents.admitOrigin(t.Context(), q, b, request, captured, snapshot.Material())
	if err != nil {
		t.Fatal(err)
	}
	return m
}
