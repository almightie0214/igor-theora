package bridge

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Ordinary interpretation correction is not a requirements amendment. This
// portable fixture freezes an eligible call then stops before provider/effect dispatch; Review's real Gate
// remains a separate Windows acceptance prerequisite.
func TestTaskOperatorClarificationStartsNewWorkflowWithoutAmendment(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	source := harnessClaim(t, rt.root.flow, "clarification-source")
	old := admitDetailFixture(t, rt, source)
	settleBriefingStop(t, rt, source)
	requirements := localResult[flow.TaskRequirementsQuery](t, api, token, "/api/task/requirements/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A"})
	prior := localResult[flow.RunDetail](t, api, token, "/api/run/query", localRunQuery{Project: "project", Goal: "goal", Run: source.RunID})
	saved := operatorInput(t, api, token, "ordinary-clarification", "Interpret the existing acceptance condition using the supplied input; no requirements change is requested.")
	session := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config, Tasks: []DevelopmentTaskConfig{{Goal: "goal", Task: "A", Units: map[flow.WorkID]AgentBinding{"produce": {ExecutorKey: "test-script"}}}}}}
	api.developmentRoutes(session)
	target := flow.ExecutionTarget{Project: "project", Kind: flow.TargetTask, Goal: "goal", Task: "A"}
	receipt := localStartTarget(t, api, token, target, "clarification-start", flow.StartExact)
	if receipt.CommandID != "clarification-start" {
		t.Fatal(receipt)
	}
	next := harnessClaim(t, rt.root.flow, "clarification-successor")
	if next.RunID == source.RunID || next.Task != source.Task || next.FreshRecovery != nil || next.WorkflowRun == source.WorkflowRun {
		t.Fatal("Start did not create independent work", next)
	}
	fresh := admitClarificationSuccessor(t, rt, next)
	if fresh.ID == old.ID {
		t.Fatal("recovery overwrote old admission")
	}
	assertOrdinaryClarificationHistory(t, api, token, rt, source, old, requirements, prior)
	pending := localResult[localTaskMessages](t, api, token, "/api/task/messages/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A", Command: saved.Command})
	if len(pending.Entries) != 1 || pending.Entries[0].State != "waiting" || pending.Entries[0].RequirementsRevision != "1" {
		t.Fatal("recovery claimed injection before a call", pending)
	}
	assertClarificationInvocation(t, rt, next, fresh, saved)
}

func assertClarificationInvocation(t *testing.T, rt *bridgeRuntime, next flow.ExecutionRequest, fresh studio.RunManifest, saved studio.TaskMessageReceipt) {
	t.Helper()
	var packet studio.InvocationRequest
	result, err := executeTaskInputProbe(t.Context(), rt, next, fresh, studio.ExecutionAuthority{TaskInput: taskInputGuard(rt.root)}, func(p studio.InvocationRequest) { packet = p })
	if err == nil || packet.ID == "" || result.Outcome == "completed" {
		t.Fatal("clarification probe did not stop before provider dispatch", result, err)
	}
	assertInputRaceReceipt(t, rt, saved, packet, "1")
	included, err := rt.agents.store.TaskMessage(t.Context(), saved.Project, saved.Goal, saved.Task, saved.Command)
	if err != nil || included.Run != fresh.ID {
		t.Fatal("clarification was not bound to exact successor", included, err)
	}
}

func admitClarificationSuccessor(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) studio.RunManifest {
	t.Helper()
	revision, err := rt.root.crew.QueryCurrent(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	binding := AgentBinding{ExecutorKey: q.ExecutorKey, Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: crew.AgentID(crew.DefaultRoles()[0].ID)}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "project"}, Output: flow.Port{Name: "out", Type: "text"}, Outcome: "done"}
	fresh, err := rt.agents.admit(t.Context(), q, binding)
	if err != nil {
		t.Fatal(err)
	}
	return fresh
}

func assertOrdinaryClarificationHistory(t *testing.T, api *LocalAPI, token string, rt *bridgeRuntime, source flow.ExecutionRequest, old studio.RunManifest, requirements flow.TaskRequirementsQuery, prior flow.RunDetail) {
	t.Helper()
	current := localResult[flow.TaskRequirementsQuery](t, api, token, "/api/task/requirements/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A"})
	if current.RequirementsRevision != requirements.RequirementsRevision || current.Effective != requirements.Effective || len(current.Amendments) != 0 {
		t.Fatal("ordinary clarification changed requirements", current)
	}
	historical := localResult[flow.RunDetail](t, api, token, "/api/run/query", localRunQuery{Project: "project", Goal: "goal", Run: source.RunID})
	if !reflect.DeepEqual(prior, historical) {
		t.Fatal("Start rewrote parked result", prior, historical)
	}
	original, err := rt.agents.store.Manifest(t.Context(), old.Admission.Lane, old.ID)
	if err != nil || !reflect.DeepEqual(original, old) {
		t.Fatal("Start rewrote original admission", err)
	}
}
