//go:build theora_fixture && windows

package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectOwnerPermissionDenialAllowsIndependentWork(t *testing.T) {
	for _, mode := range []string{"denied", "removed", "role_changed"} {
		t.Run(mode, func(t *testing.T) {
			f, other := ownerPermissionFixture(t)
			if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER owner_permission_begin_fault
BEFORE INSERT ON studio_implementation_finalizations
BEGIN SELECT RAISE(ABORT,'owner permission fault before Begin'); END`); err != nil {
				t.Fatal(err)
			}
			f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "permission-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "owner permission regression"}, nil)
			approveOwnerPermissionTasks(t, f, false)
			source := waitOwnerPermissionFault(t, f)
			before := snapshotOwnerPermission(t, f, source.Request.RunID)
			saveOwnerPermissionEvidence(t, mode+"-before", before)
			if before.Submission.Models < 2 || before.Submission.Tools != 1 || before.Submission.Seals != 1 || before.Submission.Result.Budget == nil {
				t.Fatal("fixture requires actual model, Tool and sealed submission evidence")
			}
			publishOwnerPermissionCrew(t, f, mode)
			old := f.server.runtime.database
			if err := f.server.Close(); err != nil {
				t.Fatal(err)
			}
			if err := old.Ping(); err == nil {
				t.Fatal("original owners were not closed")
			}
			openOwnerPermissionSession(t, f)
			current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", source.Request.RunID, "finalize")
			if err != nil || current.RuntimeEpoch <= source.RuntimeEpoch {
				t.Fatal("owners did not reopen in a fresh epoch", current.RuntimeEpoch, err)
			}
			if _, err := f.server.runtime.database.Exec(`DROP TRIGGER owner_permission_begin_fault`); err != nil {
				t.Fatal(err)
			}
			approveOwnerPermissionTasks(t, f, true)
			f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
			waitOwnerPermissionIndependent(t, f, other)
			after := snapshotOwnerPermission(t, f, source.Request.RunID)
			saveOwnerPermissionEvidence(t, mode+"-after", after)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("permission denial changed original operation, hold, submission, budget, source, index or refs")
			}
			t.Logf("%s: actual Begin fault -> owner close/reopen -> ordinary wake/DispatchProjectReady -> independent employee finalization; original run=%s remains unknown with all %d files and source evidence unchanged", mode, source.Request.RunID, len(before.Files))
		})
	}
}

// Both Tasks use ordinary authored graphs and the supported explicit host
// bindings. Separate repositories and employees keep their authority/resources
// independent; the original employee is also recorded by actual model admission.
func ownerPermissionFixture(t *testing.T) (*sessionFixture, flow.GoalBundle) {
	t.Helper()
	f := productPipelineFixture(t)
	for i, title := range []string{"Permission source", "Permission independent"} {
		f.api(t, "/api/authoring/publish", GoalDraft{Project: "project", RegistrationKey: strings.Repeat(fmt.Sprintf("%02x", 145+i), 32), Title: title, Template: "development", Tasks: []GoalDraftTask{{Title: title, Content: "write a unique source record"}}}, nil)
	}
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	var other flow.GoalBundle
	for _, goal := range list.Goals {
		if goal.Bundle.Objective == "Permission source" {
			f.bundle = goal.Bundle
		} else {
			other = goal.Bundle
		}
	}
	if len(list.Goals) != 2 || f.bundle.ID == "" || other.ID == "" {
		t.Fatal("two ordinary authored Tasks required")
	}
	publishOwnerPermissionCrew(t, f, "independent")
	p := *f.session.API.Development
	independent := p
	independent.GitRepository = filepath.Join(projectWorktreeRoot(t), "repo")
	developmentGit(t, p.GitRepository, "clone", "--no-local", p.GitRepository, independent.GitRepository)
	independent.WorktreeRoot, independent.ScratchRoot = projectWorktreeRoot(t), t.TempDir()
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	f.session.API.Development = nil
	f.session.Tasks = []DevelopmentTaskConfig{
		ownerPermissionTaskConfig(f.bundle, &p, crew.AgentID(crew.RoleImplementer)),
		ownerPermissionTaskConfig(other, &independent, "permission-independent"),
	}
	openOwnerPermissionSession(t, f)
	return f, other
}

func ownerPermissionTaskConfig(bundle flow.GoalBundle, p *ProjectDevelopmentConfig, employee crew.AgentID) DevelopmentTaskConfig {
	task := bundle.Tasks[0]
	c := DevelopmentTaskConfig{Goal: bundle.ID, Task: task.ID, Stages: map[flow.DevelopmentStage]AgentBinding{}, GoExecutable: p.GoExecutable,
		InputNode: flow.NodeID(string(task.ID) + "-input"), InputExecutor: "development.input", Specification: task.Description, TriageExecutor: "development.triage"}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish, flow.DevelopmentFix} {
		b := projectStageBinding(crew.ProjectKey(bundle.Project), p, stage)
		b.Crew.Agent = employee
		if stage == flow.DevelopmentReview {
			b.Crew.Agent = crew.AgentID(crew.RoleReviewer)
		} else if stage == flow.DevelopmentFix {
			b.Crew.Agent = crew.AgentID(crew.RoleFixer)
		} else if stage == flow.DevelopmentGate {
			b.Crew.Tools = []crew.ToolID{"workspace.read", "workspace.write", "process.run"}
		}
		c.Stages[stage] = b
	}
	return c
}

func openOwnerPermissionSession(t *testing.T, f *sessionFixture) {
	t.Helper()
	var err error
	f.server, f.token, err = StartDevelopmentSession(context.Background(), f.config, f.session)
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(projectBudgetModel(t, f.model, nil))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func publishOwnerPermissionCrew(t *testing.T, f *sessionFixture, mode string) {
	t.Helper()
	current, err := f.server.runtime.root.crew.QueryCurrent(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(current.Registry.Agents, func(a crew.Agent) bool { return a.ID == crew.AgentID(crew.RoleImplementer) })
	if index < 0 {
		t.Fatal("original employee missing before revocation")
	}
	switch mode {
	case "independent":
		other := current.Registry.Agents[index]
		other.ID = "permission-independent"
		current.Registry.Agents = append(current.Registry.Agents, other)
	case "denied":
		current.Registry.Agents[index].Tools.Authority.Deny = append(current.Registry.Agents[index].Tools.Authority.Deny, "workspace.write")
	case "removed":
		current.Registry.Agents = slices.Delete(current.Registry.Agents, index, index+1)
	case "role_changed":
		current.Registry.Agents[index].Role = crew.RoleFixer
	default:
		t.Fatal("unknown authority change", mode)
	}
	if _, err := f.server.runtime.root.crew.Publish(t.Context(), crew.PublishCommand{Project: current.Project, Command: crew.CommandID("permission-" + mode), ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes}); err != nil {
		t.Fatal(err)
	}
}

func approveOwnerPermissionTasks(t *testing.T, f *sessionFixture, independent bool) {
	t.Helper()
	selection := flow.ExecutionScopeSelection{Mode: flow.ScopeThroughTasks, Endpoints: []flow.ScopeTaskRef{{Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID}}}
	if independent {
		selection = flow.ExecutionScopeSelection{Mode: flow.ScopeProject}
	}
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: selection}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: fmt.Sprintf("permission-scope-%t", independent), Selection: preview.Selection, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
}

func waitOwnerPermissionFault(t *testing.T, f *sessionFixture) flow.ExecutionOperationSource {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		run := productStageRun(t, f, flow.DevelopmentFinalize)
		if run != "" && f.server.development.observe().Active == 0 {
			source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "finalize")
			if err == nil && source.RunState == "suspended" && source.Operation.State == "unknown" {
				if !strings.Contains(string(source.Result), "owner permission fault before Begin") {
					t.Fatal("source did not reach actual Begin fault", string(source.Result))
				}
				return source
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				t.Fatal(err)
			}
		}
		observation := f.server.development.observe()
		for _, message := range []string{observation.LastError, observation.AdmissionError} {
			if observation.Active == 0 && message != "" && !strings.Contains(message, "owner permission fault") {
				t.Fatal("source stopped before injected Begin", observation)
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("source did not reach the real finalization Begin boundary")
	return flow.ExecutionOperationSource{}
}

func waitOwnerPermissionIndependent(t *testing.T, f *sessionFixture, other flow.GoalBundle) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", other.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes {
			if node.Stage == flow.DevelopmentFinalize && state.Snapshot.Nodes[node.ID].State == flow.NodeSucceeded {
				var employee string
				if err := f.server.runtime.database.QueryRow(`SELECT agent FROM flow_work_agents WHERE project=? AND goal=? AND role='implementer'`, other.Project, other.ID).Scan(&employee); err != nil || employee != "permission-independent" {
					t.Fatal("independent work did not use its authorized employee", employee, err)
				}
				return
			}
		}
		observation := f.server.development.observe()
		if observation.AdmissionError != "" && !strings.Contains(observation.AdmissionError, "owner permission fault") {
			t.Fatal("original Crew denial blocked unrelated project dispatch", observation.AdmissionError)
		}
		time.Sleep(25 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, other)
	t.Fatal("independent authorized work did not complete its model/finalizer")
}

type ownerPermissionEvidence struct {
	Source                 flow.ExecutionOperationSource
	Submission             productSubmissionEvidence
	Claim, Resources, Slot []byte
	Files                  map[string][]byte
	Refs                   string
}

func snapshotOwnerPermission(t *testing.T, f *sessionFixture, run string) ownerPermissionEvidence {
	t.Helper()
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "finalize")
	if err != nil || source.Operation.State != "unknown" || source.RunState != "suspended" || source.CurrentEpoch != source.Request.Epoch || source.CurrentClaimToken != source.Request.ClaimToken {
		t.Fatal("original finalizer lost its suspended claim and operation hold", source, err)
	}
	// Runtime generation must advance on reopen, but is not original evidence.
	source.RuntimeEpoch = 0
	var submission studio.ImplementationSubmission
	if err := developmentInput(source.Material, "submission", &submission); err != nil {
		t.Fatal(err)
	}
	e := ownerPermissionEvidence{Source: source, Submission: readProductSubmissionEvidence(t, f, submission.NodeRun)}
	w, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), e.Submission.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	e.Files = productGitOwnerFiles(t, filepath.Dir(w.Path), filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD"))
	e.Refs = developmentGit(t, w.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)")
	err = f.server.runtime.database.QueryRow(`SELECT o.claim,r.resources,json_array(s.run_id,s.epoch,s.claim_token,s.state)
FROM flow_execution_operations o JOIN flow_execution_resources r USING(project,run_id)
JOIN flow_slots s USING(project,run_id) WHERE o.run_id=? AND o.operation_id='finalize' AND s.state='quarantined'`, run).Scan(&e.Claim, &e.Resources, &e.Slot)
	if err != nil {
		t.Fatal("original operation lacks retained resources/quarantine", err)
	}
	var finalizations, artifacts, confirmations int
	err = f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=?),
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM flow_execution_operation_confirmations WHERE run_id=? AND operation_id='finalize')`, run, run, run).Scan(&finalizations, &artifacts, &confirmations)
	if err != nil || finalizations != 0 || artifacts != 0 || confirmations != 0 {
		t.Fatal("denied original finalizer created an intent, result or confirmation", finalizations, artifacts, confirmations, err)
	}
	for _, path := range []string{filepath.Join(w.GitDir, "index.lock"), filepath.Join(filepath.Dir(w.Path), fmt.Sprintf("implementation-commit-%x", sha256.Sum256([]byte(submission.NodeRun)))), filepath.Join(filepath.Dir(w.Path), fmt.Sprintf("implementation-capture-%x", sha256.Sum256([]byte(run))))} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("denied finalizer started native work", path, err)
		}
	}
	return e
}

func saveOwnerPermissionEvidence(t *testing.T, name string, evidence ownerPermissionEvidence) {
	t.Helper()
	raw, err := json.MarshalIndent(evidence, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s original evidence SHA256=%x files=%d model=%d Tool=%d receipt=%x", name, sha256.Sum256(raw), len(evidence.Files), evidence.Submission.Models, evidence.Submission.Tools, evidence.Submission.Digest)
	if root := os.Getenv("THEORA_PERMISSION_EVIDENCE"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOwnerPermissionFailuresRemainVisible(t *testing.T) {
	rt, binding := developmentRuntimeFixture(t)
	source := flow.ExecutionOperationSource{Request: flow.ExecutionRequest{Project: "project"}, Material: flow.ClaimMaterial{Work: flow.WorkContract{Role: "implementer"}}}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(cause.Error(), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			if errors.Is(cause, context.DeadlineExceeded) {
				cancel()
				ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
			}
			defer cancel()
			if errors.Is(cause, context.Canceled) {
				cancel()
			}
			err := rt.agents.validateOperationCrew(ctx, source, binding)
			if !errors.Is(err, cause) || ownerOperationBlocked(err) || ownerOperationBlocked(errors.Join(studio.ErrProcessAuthority, err)) {
				t.Fatal("context failure was treated as an operation-local permission decision", err)
			}
		})
	}
	t.Run("corrupt_current_configuration", func(t *testing.T) {
		var revision uint64
		var digest []byte
		if err := rt.database.QueryRow(`SELECT revision,digest FROM crew_revisions WHERE project='project' ORDER BY revision DESC LIMIT 1`).Scan(&revision, &digest); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := rt.database.Exec(`UPDATE crew_revisions SET digest=? WHERE project='project' AND revision=?`, digest, revision); err != nil {
				t.Error(err)
			}
		})
		if _, err := rt.database.Exec(`UPDATE crew_revisions SET digest=zeroblob(32) WHERE project='project' AND revision=?`, revision); err != nil {
			t.Fatal(err)
		}
		err := rt.agents.validateOperationCrew(t.Context(), source, binding)
		if err == nil || !strings.Contains(err.Error(), "Crew content digest mismatch") || errors.Is(err, studio.ErrProcessAuthority) || ownerOperationBlocked(err) {
			t.Fatal("corrupt configuration was hidden as a permission denial", err)
		}
	})
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	err := rt.agents.validateOperationCrew(t.Context(), source, binding)
	if err == nil || errors.Is(err, studio.ErrProcessAuthority) || ownerOperationBlocked(err) {
		t.Fatal("closed backing store was hidden as a permission denial", err)
	}
}
