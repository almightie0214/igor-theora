package flow

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func workspaceImplementFixture(t *testing.T) (Root, ExecutionRequest) {
	t.Helper()
	b := prerequisiteBundle()
	r := integrationRoot(t)
	integrationReadyBundle(t, r, b)
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "workspace-implement", Resources: map[NodeID]ExecutionResources{
		"B": {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"workspace-repository"}},
	}}
	return r, claimOperation(t, r, c)
}

func workspaceFixFixture(t *testing.T) (Root, ExecutionRequest) {
	t.Helper()
	b := fixTriageBundle()
	r, c := startDevelopmentSettlement(t, b)
	app := developmentApplication(t, r, c)
	for i := range app.Bindings {
		if app.Bindings[i].Input == "assignment" {
			app.Bindings[i].From = "triage"
		}
	}
	if _, err := r.SettleDevelopment(t.Context(), c, app); err != nil {
		t.Fatal(err)
	}
	triage := claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "triage"})
	var v ReviewVerdict
	if err := json.Unmarshal(c.Outputs[0].Payload, &v); err != nil {
		t.Fatal(err)
	}
	producer := seedProducer(t, r, c.Project)
	assignment, err := NewFixAssignment(v, FixLineage{Project: string(c.Project), Goal: string(b.ID), Task: string(b.Tasks[0].ID), SourceRun: c.RunID, PreviousRun: "studio-original-author", PreviousNodeRun: producer, FinalizationNodeRun: producer, ImplementationDigest: sha256.Sum256([]byte("implementation"))}, 2)
	if err != nil {
		t.Fatal(err)
	}
	raw := canonicalJSON(assignment)
	gate := reviewFixturePayload("gate")
	result := successResult(triage)
	result.CommandID, result.ResultID = "workspace-triage-result", "workspace-triage-result"
	result.Outputs = []ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Payload: raw, Digest: sha256.Sum256(raw)}, {Port: "gate", Type: "flow.development.gate_report", Payload: gate, Digest: sha256.Sum256(gate)}}
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	resources := make(map[NodeID]ExecutionResources)
	for _, node := range app.Plan.AddNodes {
		if node.Stage == DevelopmentFix {
			resources[node.ID] = ExecutionResources{WritePaths: []string{t.TempDir()}, OperationKeys: []string{"workspace-repository"}}
		}
	}
	return r, claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "workspace-fix", Resources: resources})
}

func stopWorkspaceOperation(t *testing.T, r Root, q ExecutionRequest, reason string) (ExecutionOperationSource, WorkspaceOperationReceipt) {
	t.Helper()
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "workspace", "workspace-repository"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "workspace", false); err != nil {
		t.Fatal(err)
	}
	result := successResult(q)
	result.CommandID, result.ResultID = "workspace-owner-stop", "workspace-owner-stop"
	result.Reason = reason
	result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, q, "workspace")
	return source, WorkspaceOperationReceipt{Path: filepath.Join(q.Resources.WritePaths[0], "source"), Digest: sha256.Sum256([]byte("exact Studio workspace receipt")), NoModelAdmission: true}
}

func TestWorkspaceOperationOwnerSelectsStoppedImplementAndFixRecovery(t *testing.T) {
	for _, stage := range []DevelopmentStage{DevelopmentImplement, DevelopmentFix} {
		t.Run(string(stage), func(t *testing.T) {
			fixture := workspaceImplementFixture
			if stage == DevelopmentFix {
				fixture = workspaceFixFixture
			}
			r, q := fixture(t)
			source, receipt := stopWorkspaceOperation(t, r, q, "")
			workspace, err := r.ReadWorkspaceRecoverySource(t.Context(), q.Project, q.RunID)
			if err != nil || workspace.Stage != stage {
				t.Fatal(workspace, err)
			}
			if stage == DevelopmentFix && (workspace.Assignment == nil || workspace.Assignment.Lineage.PreviousNodeRun == q.RunID || workspace.Assignment.Lineage.PreviousRun != "studio-original-author") {
				t.Fatal("Fix did not authenticate distinct predecessor ownership", workspace)
			}
			admitted := receipt
			admitted.NoModelAdmission = false
			if err := r.AcceptWorkspaceOperation(t.Context(), source, admitted); !errors.Is(err, ErrResumeDenied) {
				t.Fatal("model admission was treated as workspace-only failure", err)
			}
			if err := r.ValidateWorkspaceRecovery(t.Context(), workspace, receipt.Path); err != nil {
				t.Fatal("original owner could not reconcile retained workspace", err)
			}
			if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); err != nil {
				t.Fatal(err)
			}
			assertRecoveredWorkspaceNextRun(t, r, source, receipt, workspace)
		})
	}
}

func assertRecoveredWorkspaceNextRun(t *testing.T, r Root, source ExecutionOperationSource, receipt WorkspaceOperationReceipt, workspace WorkspaceRecoverySource) {
	t.Helper()
	q := source.Request
	after := readOperationSource(t, r, q, "workspace")
	if after.RunState != "suspended" || !bytes.Equal(after.Result, source.Result) || !reflect.DeepEqual(after.Request, q) {
		t.Fatal("workspace recovery rewrote the original result or claim", after)
	}
	current := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "workspace-next-claim", Resources: map[NodeID]ExecutionResources{q.Node: q.Resources}})
	if current.RunID == q.RunID || current.Node != q.Node || current.ResumeExisting {
		t.Fatal("stopped workspace did not create a fresh same-node Run", current)
	}
	inherited, err := r.RecoveredWorkspace(t.Context(), current)
	if err != nil || inherited.Path != receipt.Path || !reflect.DeepEqual(inherited.Source.Assignment, workspace.Assignment) {
		t.Fatal("new Run lost original allocation lineage", inherited, err)
	}
	if err := r.AcceptWorkspaceOperation(t.Context(), after, receipt); err != nil {
		t.Fatal("lost-response retry could not replay after next admission", err)
	}
}

func TestWorkspaceOperationAcceptanceRollsBackAllReceiptsAndEligibility(t *testing.T) {
	r, q := workspaceImplementFixture(t)
	source, receipt := stopWorkspaceOperation(t, r, q, "")
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_workspace_accept BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'workspace-operation-%' BEGIN SELECT RAISE(ABORT,'owner receipt write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); err == nil {
		t.Fatal("injected owner receipt failure accepted")
	}
	after := readOperationSource(t, r, q, "workspace")
	if !reflect.DeepEqual(after, source) {
		t.Fatal("partial owner state survived rollback", after)
	}
	if _, err := r.WorkspaceRecovery(t.Context(), q.Project, q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("inner workspace receipt survived failed outer acceptance", err)
	}
	if _, err := r.store.db.Exec(`DROP TRIGGER fail_workspace_accept`); err != nil {
		t.Fatal(err)
	}
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); err != nil {
		t.Fatal(err)
	}
	changed := receipt
	changed.Path = filepath.Join(q.Resources.WritePaths[0], "different")
	if err := r.AcceptWorkspaceOperation(t.Context(), source, changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed workspace receipt was accepted", err)
	}
}

func TestWorkspaceOperationCrashAcceptancePreservesSameRunTakeover(t *testing.T) {
	r, q := workspaceImplementFixture(t)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "workspace", "workspace-repository"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r = reopenOperationRuntime(t, r)
	source := readOperationSource(t, r, q, "workspace")
	receipt := WorkspaceOperationReceipt{Path: filepath.Join(q.Resources.WritePaths[0], "source"), Digest: sha256.Sum256([]byte("allocation before crash")), NoModelAdmission: true}
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); err != nil {
		t.Fatal(err)
	}
	after := readOperationSource(t, r, q, "workspace")
	if after.RunState != "running" || len(after.Result) != 0 || after.ResultDigest != [32]byte{} {
		t.Fatal("active crash was turned into a stopped result", after)
	}
	current := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "takeover-workspace", Resources: map[NodeID]ExecutionResources{q.Node: q.Resources}})
	if current.RunID != q.RunID || !current.ResumeExisting || current.ClaimToken == q.ClaimToken || current.Epoch == q.Epoch {
		t.Fatal("workspace crash skipped ordinary same-Run takeover", current)
	}
	if _, err := r.WorkspaceRecovery(t.Context(), q.Project, q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("active crash fabricated stopped-workspace continuation", err)
	}
}

func TestWorkspaceOperationSettledBeforeAdmissionFailureRemainsPending(t *testing.T) {
	r, q := workspaceImplementFixture(t)
	source := stoppedOwnerResult(t, r, q, "workspace", true)
	pending, err := r.PendingExecutionOperations(t.Context(), q.Project)
	if err != nil || len(pending) != 1 || pending[0].Operation.State != "settled" {
		t.Fatal("joined workspace hidden after admission failure", pending, err)
	}
	receipt := WorkspaceOperationReceipt{Path: filepath.Join(q.Resources.WritePaths[0], "source"), Digest: sha256.Sum256([]byte("workspace before model admission")), NoModelAdmission: true}
	if err := r.AcceptWorkspaceOperation(t.Context(), source, receipt); err != nil {
		t.Fatal(err)
	}
	pending, err = r.PendingExecutionOperations(t.Context(), q.Project)
	if err != nil || len(pending) != 0 {
		t.Fatal("accepted workspace still pending", pending, err)
	}
	current := claimOperation(t, r, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "retry-admission", Resources: map[NodeID]ExecutionResources{q.Node: q.Resources}})
	if current.RunID == q.RunID || current.Node != q.Node {
		t.Fatal("admission retry did not get fresh Run", current)
	}
}

func TestWorkspacePredecessorAcceptsOnlySameTaskOwnerConfirmedSubmission(t *testing.T) {
	r, q := workspaceImplementFixture(t)
	result := normalizedOwnerResult(t, r, q, DevelopmentImplement)
	source := stoppedOwnerResult(t, r, q, "seal-submission", false)
	validate := func(current ExecutionRequest) error {
		return r.store.write(t.Context(), func(tx *sql.Tx) error {
			return validateWorkspacePredecessor(t.Context(), tx, current, q.RunID)
		})
	}
	if err := validate(q); err == nil {
		t.Fatal("unconfirmed stopped model became a workspace predecessor")
	}
	if _, err := r.AcceptExecutionOperationResult(t.Context(), source, sha256.Sum256([]byte("original model submission")), result, ""); err != nil {
		t.Fatal(err)
	}
	if err := validate(q); err != nil {
		t.Fatal("accepted original submission lost its workspace lineage", err)
	}
	foreign := q
	foreign.Task = "foreign-task"
	if err := validate(foreign); !errors.Is(err, ErrStaleRun) {
		t.Fatal("receipt authorized another Task's workspace", err)
	}
	if after := readOperationSource(t, r, q, "seal-submission"); after.RunState != "suspended" || !bytes.Equal(after.Result, source.Result) {
		t.Fatal("predecessor authentication rewrote original Run", after)
	}
}
