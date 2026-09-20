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
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectCancelledFinalizationRequiresExplicitTaskWake(t *testing.T) {
	f := productPipelineFixture(t)
	registerGateRecoveryTask(t, f)
	source, w, submission := waitProjectNativeCommitBeforeCapture(t, f)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	// Stop joins the actual executor after requesting cancellation. A native
	// commit exists, while capture/finalization must not have completed yet.
	capture := filepath.Join(filepath.Dir(w.Path), fmt.Sprintf("implementation-capture-%x", sha256.Sum256([]byte(source.Request.RunID))))
	if _, err := os.Lstat(capture); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancellation missed commit-before-capture boundary", err)
	}
	files := productGitOwnerFiles(t, filepath.Dir(w.Path), filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD"))
	refs := developmentGit(t, w.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)")
	reopenProductGateFixture(t, f)
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", source.Request.RunID, "finalize")
	if err != nil {
		t.Fatal(err)
	}
	var stopped flow.SettleCommand
	if json.Unmarshal(source.Result, &stopped) != nil || stopped.Reason != "cancelled" || source.RunState != "suspended" || source.Operation.State != "unknown" {
		t.Fatal("native finalizer cancellation lost its typed protected result", source, err)
	}
	observed, err := studio.ObserveImplementationCommit(t.Context(), w, submission)
	if err != nil || !observed.EffectsSettled || observed.Commit == "" {
		t.Fatal("original native commit did not settle", observed, err)
	}
	for range 2 {
		f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
		time.Sleep(100 * time.Millisecond)
		if after := productGitOwnerFiles(t, filepath.Dir(w.Path), filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD")); !reflect.DeepEqual(after, files) {
			t.Fatal("plain wake performed new capture/owner writes after cancellation")
		}
		if developmentGit(t, w.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)") != refs {
			t.Fatal("plain wake changed refs after cancellation")
		}
	}
	resumeCancelledFinalization(t, f, source, w, observed.Commit)
	t.Log("real native commit -> joined executor cancellation before capture -> owner reopen -> plain wake preserves files/index/refs -> explicit Task wake completes remaining capture once")
}

func resumeCancelledFinalization(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource, w studio.WorktreeReceipt, commit string) {
	t.Helper()
	var control flow.ExecutionControlQuery
	f.api(t, "/api/flow/control/query", localQuery{Project: "project"}, &control)
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), source.Request.Project, source.Request.Goal)
	if err != nil {
		t.Fatal(err)
	}
	command := sessionWakeCommand{Project: "project", Goal: source.Request.Goal, Task: source.Request.Task, CommandID: "resume-cancelled-finalization", ResumeStopped: true, ExpectedRevision: state.Snapshot.Bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: control.ScopeRevision, ExpectedControlRevision: control.Control.Revision}
	f.api(t, "/api/development/wake", command, nil)
	accepted := waitProductStoppedOwnerResult(t, f, source)
	_, owner := productFinalizationRecoveryReceipt(t, f, source)
	assertProductStoppedOwnerAcceptance(t, source, owner.Digest, accepted)
	after, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", source.Request.RunID, "finalize")
	if err != nil || !bytes.Equal(after.Result, source.Result) || after.ResultDigest != source.ResultDigest || after.CurrentClaimToken != source.CurrentClaimToken {
		t.Fatal("explicit continuation rewrote cancelled result", err)
	}
	if head := developmentGit(t, w.Path, "rev-parse", "HEAD"); head != commit {
		t.Fatal("explicit continuation repeated the completed commit", head, commit)
	}
}

func waitProjectNativeCommitBeforeCapture(t *testing.T, f *sessionFixture) (flow.ExecutionOperationSource, studio.WorktreeReceipt, studio.ImplementationSubmission) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	var source flow.ExecutionOperationSource
	for time.Now().Before(deadline) {
		run := productStageRun(t, f, flow.DevelopmentFinalize)
		if run != "" {
			current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "finalize")
			if err == nil {
				source = current
				break
			}
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatal(err)
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if source.Request.RunID == "" {
		t.Fatal("no actual finalizer operation")
	}
	w, submission := projectCommitMismatchWorkspace(t, f, source)
	slot := filepath.Join(filepath.Dir(w.Path), fmt.Sprintf("implementation-commit-%x", sha256.Sum256([]byte(submission.NodeRun))))
	receipt := filepath.Join(slot, "git-implementation-commit-receipt.json")
	for time.Now().Before(deadline) {
		if _, err := os.Lstat(receipt); err == nil {
			return source, w, submission
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("native commit receipt not reached")
	return source, w, submission
}
