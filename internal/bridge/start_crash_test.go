package bridge

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func runStartCrashStage(t *testing.T, r flow.Root, probe *crashDriver) {
	t.Helper()
	b := harnessBundle()
	if _, err := r.Publish(t.Context(), flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	caller := flow.ExecutionControlCaller{Project: b.Project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}
	preview, err := r.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: flow.ExecutionTarget{Kind: flow.TargetProject, Project: b.Project}})
	if err != nil {
		t.Fatal(err)
	}
	command := flow.StartExecutionCommand{Target: preview.Target, CommandID: "start-crash", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "start crash transaction"}
	emitCrashEvidence(t, crashEvidence{Start: &command})
	probe.armed = true
	if _, err := r.StartExecution(t.Context(), caller, command); err != nil {
		t.Fatal(err)
	}
}

func TestStartTransactionCrashKeepsOneReceiptAndWorkflowSet(t *testing.T) {
	for _, boundary := range []string{"before", "after"} {
		t.Run(boundary, func(t *testing.T) {
			dir := t.TempDir()
			evidence := killAtFlowBoundary(t, dir, "start/"+boundary)
			if evidence.Start == nil {
				t.Fatal("missing exact Start request")
			}
			rt, err := openRuntime(t.Context(), resolvedTestConfig(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = rt.Close() })
			command := *evidence.Start
			caller := flow.ExecutionControlCaller{Project: command.Target.Project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}
			_, found, err := rt.root.flow.LookupExecutionStart(t.Context(), caller, command)
			if err != nil || found != (boundary == "after") {
				t.Fatal("Start transaction visibility violated", found, err)
			}
			session := developmentSession{rt: rt}
			first, err := session.startExecution(t.Context(), caller, command)
			if err != nil {
				t.Fatal(err)
			}
			wake := session.signal.observe()
			replay, err := session.startExecution(t.Context(), caller, command)
			if err != nil || !reflect.DeepEqual(first, replay) {
				t.Fatal("Start receipt changed", err)
			}
			select {
			case <-wake:
				t.Fatal("Start receipt replay dispatched work")
			default:
			}
			// Publication retains one authored workflow per Task; Start adds its execution workflow.
			var workflows, executions int
			if err := rt.database.QueryRow(`SELECT (SELECT count(*) FROM flow_workflows WHERE project='project'),(SELECT count(*) FROM flow_executions WHERE project='project')`).Scan(&workflows, &executions); err != nil {
				t.Fatal(err)
			}
			if workflows != 2*len(first.Workflows) || executions != 0 {
				t.Fatal("Start duplicated workflow or dispatched an execution", workflows, executions, first.Workflows)
			}
		})
	}
}
