package bridge

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestFreshRecoveryLongFamilyPreparesOrdinarySession(t *testing.T) {
	rt, err := openRuntime(t.Context(), resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	b := harnessBundle()
	b.Tasks[0].Workflow.Units[0].ContextKey = strings.Repeat("f", 256)
	if _, err = rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
	source := harnessClaim(t, rt.root.flow, "long-family-source")
	q := restartLongFamilyClaim(t, rt.root.flow, source)
	store, err := studio.OpenStore(t.Context(), rt.database)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := store.PrepareWorkSession(t.Context(), studio.PrepareWorkSessionCommand{Project: string(q.Project), CommandID: "prepare-long-family", WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: studio.WorkSessionHandoff{Goal: string(q.Goal), Task: string(q.Task), Facts: json.RawMessage(`{}`)}})
	if err != nil || prepared.ContextKey == source.ContextKey || prepared.Session == "" {
		t.Fatal("fresh family failed ordinary Session preparation", prepared, err)
	}
}

func restartLongFamilyClaim(t *testing.T, r flow.Root, source flow.ExecutionRequest) flow.ExecutionRequest {
	t.Helper()
	stop := fakeResult(source)
	stop.Class, stop.Reason, stop.Outcome, stop.Outputs = "fatal_failure", "portable_source_unavailable", "", nil
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	if err := r.AbortExecutionStart(t.Context(), source.Project, "fixture-scope", nil); err != nil {
		t.Fatal(err)
	}
	startFlowFixture(t, r, source.Project, "fresh-long-family")
	command, err := r.PlanTaskCompletionRecovery(t.Context(), source.Project, source.Goal, source.Task)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	command.OwnerEvidence = &flow.TaskCompletionOwnerEvidence{FreshEligible: true, Sources: binding.Sources}
	if _, err = r.RecoverTaskCompletion(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	return harnessClaim(t, r, "fresh-long-family-claim")
}

func TestWorkContextAdmissionCrashReusesPreparedSessionAndStartState(t *testing.T) {
	for _, boundary := range []string{"prepared_before_selection", "selected_before_admission", "admitted_response_lost"} {
		t.Run(boundary, func(t *testing.T) {
			rt, q, binding, _ := workAdmissionFixture(t)
			request, prior := crashPreparationFixture(t, rt, q)
			admitted := interruptWorkAdmission(t, rt, q, binding, &request, boundary)
			prepared, rawBefore := readCrashPreparation(t, rt, q)
			assertSourceFreePreparation(t, prepared, prior)
			reopened, err := studio.OpenStore(t.Context(), rt.database)
			if err != nil {
				t.Fatal(err)
			}
			rt.agents = newAgentRuntime(rt.root)
			rt.agents.store = reopened
			retried, err := rt.agents.admit(t.Context(), q, binding)
			if err != nil {
				t.Fatal(err)
			}
			assertCrashAdmissionState(t, q, binding, request, prepared, admitted, retried)
			_, rawAfter := readCrashPreparation(t, rt, q)
			if !bytes.Equal(rawBefore, rawAfter) {
				t.Fatal("re-entry rewrote preparation bytes")
			}
			assertCrashSessionSelection(t, rt, q, prepared)
			stale := q
			stale.ClaimToken = "expired-claim"
			if _, err = rt.agents.admit(t.Context(), stale, binding); !errors.Is(err, flow.ErrStaleRun) {
				t.Fatal("re-entry bypassed claim fencing", err)
			}
		})
	}
}

func crashPreparationFixture(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) (studio.WorkExecutionRequest, studio.WorkSessionPreparation) {
	t.Helper()
	material, err := rt.root.flow.ReadClaimMaterial(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	request, err := studioClaimRequest(q, material)
	if err != nil {
		t.Fatal(err)
	}
	// A different family's old conversation must not become the source
	// when the incoming family has no Session selection yet.
	prior, err := rt.agents.store.PrepareWorkSession(t.Context(), studio.PrepareWorkSessionCommand{Project: string(q.Project), CommandID: "old-family-session", WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: "old-family", Handoff: studio.WorkSessionHandoff{Goal: string(q.Goal), Task: string(q.Task), Facts: json.RawMessage(`{"remaining":"OLD_WORK_ONLY"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	return request, prior
}

func interruptWorkAdmission(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, binding AgentBinding, request *studio.WorkExecutionRequest, boundary string) studio.RunManifest {
	t.Helper()
	if boundary == "prepared_before_selection" {
		if _, err := rt.database.Exec(`CREATE TRIGGER fail_selection BEFORE INSERT ON flow_work_context_admissions BEGIN SELECT RAISE(ABORT,'selection interrupted'); END`); err != nil {
			t.Fatal(err)
		}
	}
	err := rt.agents.prepareWorkSelection(t.Context(), q, request)
	if boundary == "prepared_before_selection" {
		if err == nil {
			t.Fatal("selection fault did not interrupt admission")
		}
		if _, err = rt.root.flow.WorkContextAdmission(t.Context(), q); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("partial selection escaped rollback", err)
		}
		if _, err = rt.database.Exec(`DROP TRIGGER fail_selection`); err != nil {
			t.Fatal(err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	if boundary == "admitted_response_lost" {
		admitted, err := rt.agents.admit(t.Context(), q, binding)
		if err != nil {
			t.Fatal(err)
		}
		return admitted
	}
	if _, err = rt.agents.store.WorkExecutionManifest(t.Context(), string(q.Project), q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("crash boundary already admitted the work", err)
	}
	return studio.RunManifest{}
}

func assertSourceFreePreparation(t *testing.T, prepared, prior studio.WorkSessionPreparation) {
	t.Helper()
	if prepared.Session == prior.Session || prepared.Fresh || prepared.Handoff.SourceExecution != "" || prepared.Handoff.WorkspaceSourceRun != "" || bytes.Contains(prepared.Handoff.Facts, []byte("OLD_WORK_ONLY")) {
		t.Fatal("source-free preparation reused a prior family or fresh-perspective handoff", prepared)
	}
}

func assertCrashAdmissionState(t *testing.T, q flow.ExecutionRequest, binding AgentBinding, request studio.WorkExecutionRequest, prepared studio.WorkSessionPreparation, admitted, retried studio.RunManifest) {
	t.Helper()
	if retried.Admission.Session != prepared.Session || retried.Admission.SessionSource != nil || retried.Admission.ContextView != binding.ContextView || retried.Admission.Execution != binding.Execution {
		t.Fatal("re-entry changed Session or initial state", retried)
	}
	if !reflect.DeepEqual(retried.Admission.Origin.WorkExecution.Material, request.Material) || len(retried.Admission.Origin.WorkExecution.Checkpoint) != 0 || retried.Admission.Origin.WorkExecution.RemainingWork != q.RemainingWork {
		t.Fatal("re-entry changed the admitted work inputs")
	}
	if admitted.ID != "" && !reflect.DeepEqual(admitted, retried) {
		t.Fatal("lost response replay changed immutable admission")
	}
}

func readCrashPreparation(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) (studio.WorkSessionPreparation, []byte) {
	t.Helper()
	var raw []byte
	if err := rt.database.QueryRow(`SELECT receipt FROM studio_session_preparations WHERE project=? AND command_id=?`, q.Project, "prepare-context-"+q.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var preparation studio.WorkSessionPreparation
	if err := json.Unmarshal(raw, &preparation); err != nil {
		t.Fatal(err)
	}
	return preparation, raw
}

func assertCrashSessionSelection(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, prepared studio.WorkSessionPreparation) {
	t.Helper()
	selected, err := rt.root.flow.WorkContextAdmission(t.Context(), q)
	if err != nil || selected.Session != prepared.Session || selected.Preparation != prepared.ID || selected.HandoffDigest != prepared.Digest || selected.CommandID != "select-context-"+q.RunID || selected.Revision != 1 {
		t.Fatal("re-entry replaced the bound selection", selected, err)
	}
	var sessions int
	if err = rt.database.QueryRow(`SELECT count(*) FROM studio_sessions WHERE project=? AND workflow=? AND purpose=? AND context_key=?`, q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatal("crash created another Session for the incoming family", sessions, err)
	}
}
