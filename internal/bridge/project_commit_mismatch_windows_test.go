//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectCommitHeadMismatchAllowsIndependentWork(t *testing.T) {
	testProjectCommitRefusalAllowsIndependentWork(t, true)
}

func TestProjectFailedCommitReceiptAllowsIndependentWork(t *testing.T) {
	testProjectCommitRefusalAllowsIndependentWork(t, false)
}

func testProjectCommitRefusalAllowsIndependentWork(t *testing.T, changeHead bool) {
	f, independent := ownerPermissionFixture(t)
	repository := f.session.Tasks[0].Stages[flow.DevelopmentFinalize].Development.GitRepository
	// The disposable source repository rejects the real native commit only.
	// No owner receipt or successful lifecycle row is seeded or removed.
	developmentGit(t, repository, "config", "commit.cleanup", "theora-r1-invalid")
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "commit-mismatch-policy",
		Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "commit mismatch regression"}, nil)
	approveOwnerPermissionTasks(t, f, false)
	source, w, submission := waitProjectCommitMismatchFault(t, f)
	if developmentGit(t, w.Path, "rev-parse", "HEAD") != submission.SourceHead {
		t.Fatal("fault must precede any successful source commit")
	}
	old := f.server.runtime.database
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := old.Ping(); err == nil {
		t.Fatal("original Flow and Studio owners were not closed")
	}
	developmentGit(t, repository, "config", "--unset", "commit.cleanup")
	if changeHead {
		advanceProjectCommitMismatchHead(t, w)
	}
	openOwnerPermissionSession(t, f)
	current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", source.Request.RunID, "finalize")
	if err != nil || current.RuntimeEpoch <= source.RuntimeEpoch {
		t.Fatal("owners did not reopen with fresh runtime authority", err)
	}
	before := snapshotProjectCommitMismatch(t, f, source.Request.RunID)
	original := source
	original.RuntimeEpoch = 0
	if !reflect.DeepEqual(original, before.Source) {
		t.Fatal("owner reopen changed original operation, claim or stopped result")
	}
	for range 2 {
		var want error
		if changeHead {
			want = studio.ErrConflict
		}
		observed, err := f.server.runtime.agents.store.ObserveImplementationRecovery(t.Context(), studio.ImplementationRecoveryCommand{
			Worktree: w, Submission: submission, Finalization: studio.ImplementationFinalization{
				Node: string(source.Request.Node), RunID: source.Request.RunID, Epoch: source.Request.Epoch}})
		if observed.EffectsSettled || !errors.Is(err, want) {
			t.Fatal("persistent physical mismatch must remain an operation-local wait", observed, err)
		}
		f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	}
	approveOwnerPermissionTasks(t, f, true)
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	waitOwnerPermissionIndependent(t, f, independent)
	assertUnknownEffectProjectionAllowsIndependentWork(t, f, source)
	if after := snapshotProjectCommitMismatch(t, f, source.Request.RunID); !reflect.DeepEqual(before, after) {
		t.Fatal("independent admission changed source intent/receipt/result/claim/hold, checkout, index, refs or budget")
	}
	t.Logf("real native commit failure -> restored config (HEAD changed=%t) -> owner reopen -> ordinary project wake -> independent employee finalization; source and failed receipt remain protected", changeHead)
}

func assertUnknownEffectProjectionAllowsIndependentWork(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) {
	t.Helper()
	q := source.Request
	var detail flow.RunDetail
	f.api(t, "/api/run/query", localRunQuery{Project: q.Project, Goal: q.Goal, Run: q.RunID}, &detail)
	if len(detail.Operations) != 1 || detail.Operations[0].State != "unknown" || detail.Operations[0].RequiredConfirmation != "exact_owner_receipt" || !slices.Contains(detail.Operations[0].AllowedActions, "run_non_conflicting_work") {
		t.Fatal("run API did not expose the retained operation and allowed independent work", detail.Operations)
	}
	var projection ExecutionProjection
	f.api(t, "/api/execution/query", ExecutionProjectionRequest{Project: q.Project, Goal: q.Goal, Limit: 100}, &projection)
	brief := findRunBriefing(t, projection, q.Task, q.RunID)
	matches := 0
	for _, interruption := range brief.Interruptions {
		if interruption.Cause != "effect_unknown" {
			continue
		}
		matches++
		if interruption.Owner != "studio_effect_owner" || interruption.NextAction != "confirm_exact_effect_receipt" || interruption.Wake.Kind != "receipt_changed" || interruption.Wake.Condition != "exact effect receipt or owner confirmation arrives" || interruption.Wake.Automatic {
			t.Fatal("execution API exposed contradictory unknown-effect guidance", interruption)
		}
	}
	if matches != 1 {
		t.Fatal("execution API must expose one unknown-effect owner, next action and wake condition", brief.Interruptions)
	}
}

func waitProjectCommitMismatchFault(t *testing.T, f *sessionFixture) (flow.ExecutionOperationSource, studio.WorktreeReceipt, studio.ImplementationSubmission) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		run := productStageRun(t, f, flow.DevelopmentFinalize)
		if run != "" && f.server.development.observe().Active == 0 {
			source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "finalize")
			if err == nil && source.RunState == "suspended" && source.Operation.State == "unknown" {
				w, submission := projectCommitMismatchWorkspace(t, f, source)
				assertProjectCommitIntentWithoutReceipt(t, w, submission)
				return source, w, submission
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				t.Fatal(err)
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("source did not reach actual commit intent before owner receipt")
	return flow.ExecutionOperationSource{}, studio.WorktreeReceipt{}, studio.ImplementationSubmission{}
}

func projectCommitMismatchWorkspace(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) (studio.WorktreeReceipt, studio.ImplementationSubmission) {
	t.Helper()
	var submission studio.ImplementationSubmission
	if err := developmentInput(source.Material, "submission", &submission); err != nil {
		t.Fatal(err)
	}
	evidence := readProductSubmissionEvidence(t, f, submission.NodeRun)
	if evidence.Submission != submission || evidence.Models < 2 || evidence.Tools != 1 || evidence.Seals != 1 || evidence.Result.Budget == nil {
		t.Fatal("fixture lacks its actual model, Tool, sealed submission and retained budget")
	}
	w, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), evidence.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	return w, submission
}

func assertProjectCommitIntentWithoutReceipt(t *testing.T, w studio.WorktreeReceipt, submission studio.ImplementationSubmission) {
	t.Helper()
	slot := filepath.Join(filepath.Dir(w.Path), fmt.Sprintf("implementation-commit-%x", sha256.Sum256([]byte(submission.NodeRun))))
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil {
		t.Fatal("missing actual Git owner intent", err)
	}
	var intent struct {
		Worktree   studio.WorktreeReceipt
		Submission studio.ImplementationSubmission
	}
	if err := json.Unmarshal(raw, &intent); err != nil || intent.Worktree != w || intent.Submission != submission {
		t.Fatal("owner intent is not bound to the original allocation and sealed input", err)
	}
	if _, err := os.Lstat(filepath.Join(slot, "receipt.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("fixture crossed the completed owner receipt boundary", err)
	}
}

func advanceProjectCommitMismatchHead(t *testing.T, w studio.WorktreeReceipt) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.Path, "r1-independent-descendant.txt"), []byte("preserve this later commit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, w.Path, "add", "--all")
	developmentGit(t, w.Path, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost",
		"-c", "commit.gpgsign=false", "commit", "--no-verify", "-qm", "Unrelated descendant after interrupted finalization")
	current, err := studio.ReadWorktreeReceipt(t.Context(), w.Path)
	if err != nil || current != w {
		t.Fatal("descendant must preserve the authentic allocation, branch and base ancestry", err)
	}
}

type projectCommitMismatchEvidence struct {
	Source                 flow.ExecutionOperationSource
	Submission             productSubmissionEvidence
	Claim, Resources, Slot []byte
	Owner                  []byte
	Files                  map[string][]byte
	Refs                   string
}

func snapshotProjectCommitMismatch(t *testing.T, f *sessionFixture, run string) projectCommitMismatchEvidence {
	t.Helper()
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "finalize")
	if err != nil || source.RunState != "suspended" || source.Operation.State != "unknown" || source.CurrentEpoch != source.Request.Epoch || source.CurrentClaimToken != source.Request.ClaimToken {
		t.Fatal("original finalizer lost its unknown operation or stopped claim", err)
	}
	source.RuntimeEpoch = 0
	w, submission := projectCommitMismatchWorkspace(t, f, source)
	assertProjectCommitIntentWithoutReceipt(t, w, submission)
	e := projectCommitMismatchEvidence{Source: source, Submission: readProductSubmissionEvidence(t, f, submission.NodeRun),
		Files: productGitOwnerFiles(t, filepath.Dir(w.Path), filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD")),
		Refs:  developmentGit(t, w.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)")}
	err = f.server.runtime.database.QueryRow(`SELECT o.claim,r.resources,json_array(s.run_id,s.epoch,s.claim_token,s.state)
FROM flow_execution_operations o JOIN flow_execution_resources r USING(project,run_id)
JOIN flow_slots s USING(project,run_id) WHERE o.run_id=? AND o.operation_id='finalize' AND s.state='quarantined'`, run).Scan(&e.Claim, &e.Resources, &e.Slot)
	if err != nil {
		t.Fatal("original finalizer lost its protected resources", err)
	}
	e.Owner = readProjectCommitOwnerRecord(t, f.server.runtime.database, run)
	var artifacts, confirmations, runs int
	err = f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM flow_execution_operation_confirmations WHERE run_id=? AND operation_id='finalize'),
(SELECT count(*) FROM flow_runs WHERE project=? AND node_id=?)`, run, run, source.Request.Project, source.Request.Node).Scan(&artifacts, &confirmations, &runs)
	if err != nil || artifacts != 0 || confirmations != 0 || runs != 1 {
		t.Fatal("unknown commit produced an Artifact, confirmation or replacement Run", artifacts, confirmations, runs, err)
	}
	capture := filepath.Join(filepath.Dir(w.Path), fmt.Sprintf("implementation-capture-%x", sha256.Sum256([]byte(run))))
	if _, err := os.Lstat(capture); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unknown commit started capture", err)
	}
	return e
}

func readProjectCommitOwnerRecord(t *testing.T, db *sql.DB, run string) []byte {
	t.Helper()
	rows, err := db.Query(`SELECT * FROM studio_implementation_finalizations WHERE finalization_run=?`, run)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil || !rows.Next() {
		t.Fatal("missing original finalization intent", err, rows.Err())
	}
	values, pointers := make([]any, len(columns)), make([]any, len(columns))
	for i := range values {
		pointers[i] = &values[i]
	}
	if err := rows.Scan(pointers...); err != nil {
		t.Fatal(err)
	}
	for i, value := range values {
		if raw, ok := value.([]byte); ok {
			values[i] = bytes.Clone(raw)
		}
	}
	raw, err := json.Marshal(struct {
		Columns []string
		Values  []any
	}{columns, values})
	if err != nil || rows.Next() || rows.Err() != nil {
		t.Fatal("invalid or duplicate original finalization record", err, rows.Err())
	}
	return raw
}
