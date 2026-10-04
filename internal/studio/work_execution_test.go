package studio

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestHistoricalStudioMappingUsesProjectAndExecution(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "historical-identities.sqlite"))
	c := manifestFixture(t, s)
	first, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	room, err := s.CreateRoom(t.Context(), "q", "other-room")
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.CreateLane(t.Context(), room, c.Lane.Agent, c.Lane.RoleRevision, "other-lane")
	if err != nil {
		t.Fatal(err)
	}
	a := first.Admission
	q := *a.Origin.WorkExecution
	q.Project = "q"
	a.Lane, a.Origin.WorkExecution = lane, &q
	var crewFields map[string]json.RawMessage
	if err:=json.Unmarshal(a.Crew,&crewFields);err!=nil{t.Fatal(err)}
	crewFields["Project"] = json.RawMessage(`"q"`)
	a.Crew,err=json.Marshal(crewFields);if err!=nil{t.Fatal(err)}
	a.CrewDigest=sha256.Sum256(a.Crew)
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	// An existing database may use the same project-local Flow ID while its
	// globally unique Studio ID differs. Preserve that immutable historical pair.
	if _, err = s.db.Exec(`INSERT INTO studio_runs(run_id,project,work_execution,lane,admission) VALUES(?,?,?,?,?)`, "historical-studio-q", "q", q.RunID, lane.ID, raw); err != nil {
		t.Fatal(err)
	}
	other, err := s.WorkExecutionManifest(t.Context(), "q", q.RunID)
	if err != nil || other.ID != "historical-studio-q" || other.Digest != sha256.Sum256(raw) {
		t.Fatal("historical project pair lost", other.ID, err)
	}
	again, err := s.WorkExecutionManifest(t.Context(), "p", q.RunID)
	if err != nil || again.ID != first.ID || again.Digest != first.Digest {
		t.Fatal("project-local Flow IDs were conflated", again.ID, err)
	}
}

func TestWorkExecutionOriginIsTheOnlyExecutorIdentity(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "origin.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	var before []byte
	if err := s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, manifest.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	original := originExecutionClaim(manifest.Admission.Origin.WorkExecution)
	current := original
	loop := LoopCommand{Claim: &current}
	executor := &AgentExecutor{}
	if err := executor.bindExecutionClaim(t.Context(), &loop, manifest); err != nil {
		t.Fatal(err)
	}
	reopened, err := s.WorkExecutionManifest(t.Context(), original.Project, original.RunID)
	if err != nil || reopened.Digest != manifest.Digest || originExecutionClaim(reopened.Admission.Origin.WorkExecution) != original {
		t.Fatal("takeover changed frozen origin", err)
	}
	var after []byte
	if err := s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, manifest.ID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("origin bytes changed", err)
	}
	current.RunID = "foreign-execution"
	if err := executor.bindExecutionClaim(t.Context(), &loop, manifest); !errors.Is(err, ErrConflict) {
		t.Fatal("foreign claim accepted", err)
	}
}

func TestWorkExecutionRejectsPriorOriginAndStoreWithoutConversion(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "current.sqlite"))
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := json.Marshal(manifest.Admission)
	if err != nil {
		t.Fatal(err)
	}
	prior = bytes.ReplaceAll(prior, []byte(`"WorkExecution"`), []byte(`"NodeRun"`))
	if err := decodeManifest(manifest.ID, prior, new(RunManifest)); err == nil {
		t.Fatal("prior origin parser remains active")
	}
	// Test-only physical prior schema; the runtime must reject it before any DDL.
	if _, err := s.db.Exec(`ALTER TABLE studio_runs RENAME COLUMN work_execution TO node_run`); err != nil {
		t.Fatal(err)
	}
	var before []byte
	if err := s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, manifest.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(t.Context(), s.db); !errors.Is(err, ErrUnavailable) {
		t.Fatal("prior store was not rejected", err)
	}
	var after []byte
	if err := s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id=?`, manifest.ID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("source bytes changed", err)
	}
}

func TestWorkExecutionWorkspaceDoesNotSelectTranscript(t *testing.T) {
	s, source, workspace, command := workspaceSessionFixture(t)
	command.Request.ContextSourceRun = ""
	command.Request.SessionPurpose = "fresh-perspective"
	if _, err := s.WorkSession(t.Context(), command.Request); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("workspace source selected transcript", err)
	}
	plan, err := s.PlanWorkWorkspace(t.Context(), command)
	if err != nil || plan.Session == nil || plan.Session.ID != source.ID || plan.Workspace == nil || *plan.Workspace != workspace {
		t.Fatal("workspace source was lost", plan, err)
	}
	command.Request.WorkspaceSourceRun = "missing"
	if _, err := s.PlanWorkWorkspace(t.Context(), command); err == nil {
		t.Fatal("missing workspace used another source")
	}
}

func TestWorkExecutionAccountingSourceRetainsOriginalAccount(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "accounting.sqlite"))
	command := manifestFixture(t, s)
	source, loop := admitWorkflowBudgetLoop(t, s, command)
	loop.Budget.InputTokens = 37
	if err := s.recordBudget(t.Context(), source.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLoop(t.Context(), &loop); err != nil {
		t.Fatal(err)
	}
	q := command.Origin.WorkExecution
	q.RunID = "new-execution"
	q.WorkUnit = "new-work"
	q.SessionPurpose = "fresh-perspective"
	q.Material = cloneTaskMaterial(q.Material)
	q.Material.WorkUnit = json.RawMessage(`{"ID":"new-work"}`)
	q.ContextSourceRun, q.WorkspaceSourceRun = "", ""
	q.AccountingSourceRun = source.Admission.Origin.WorkExecution.RunID
	next, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal("accounting admission", err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: command.Lane})
	if err != nil {
		t.Fatal("accounting budget acquisition", err)
	}
	if next.Admission.Session == source.Admission.Session || next.Admission.SessionSource != nil || next.Admission.Accounting == nil || result.Budget.Identity != loop.Budget.Identity || result.Budget.InputTokens != 37 {
		t.Fatal("fresh context reset or replaced original accounting", next.Admission, result.Budget)
	}
	if _, err := admitSessionFixture(s, t.Context(), command); err != nil {
		t.Fatal("accounting replay changed receipt", err)
	}
	assertWorkflowTokens(t, s, q.WorkflowRun, 37, 0)
}
