package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExecutionWorkspaceObservationPreservesOwnerFailureCategory(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name, receipt string
		prepare       func(string)
		want          string
	}{
		{name: "missing receipt", want: "receipt_missing"},
		{name: "invalid receipt", receipt: "{", want: "receipt_invalid"},
		{name: "stale ownership", prepare: func(path string) {
			raw, _ := json.Marshal(WorktreeReceipt{Path: path + "-other"})
			writeWorkspaceObservationReceipt(t, path, raw)
		}, want: "ownership_stale"},
		{name: "missing path", prepare: func(path string) {
			raw, _ := json.Marshal(WorktreeReceipt{Path: path})
			writeWorkspaceObservationReceipt(t, path, raw)
		}, want: "workspace_path_missing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source")
			if test.receipt != "" {
				writeWorkspaceObservationReceipt(t, path, []byte(test.receipt))
			}
			if test.prepare != nil {
				test.prepare(path)
			}
			got := observeExecutionWorkspace(ctx, ExecutionRun{ID: "run", workspace: path}, time.Now().UTC())
			if got.State != test.want || got.Allocation == "" || got.Evidence == "" || got.ObservedAt.IsZero() || got.FailureDigest == ([32]byte{}) {
				t.Fatalf("observation=%+v", got)
			}
		})
	}
}

func TestExecutionSourcePublishesReadableBoundedEvidence(t *testing.T) {
	fixture := newExecutionSourceFixture(t)
	workspace, source := publishExecutionSource(t, fixture)
	assertPublishedExecutionWorkspace(t, workspace)
	assertExecutionSourceProjection(t, fixture, source)
	assertStableExecutionSource(t, fixture, source)
	assertChangedExecutionSource(t, fixture, source)
}

func publishExecutionSource(t *testing.T, fixture executionSourceFixture) (ExecutionWorkspaceObservation, ExecutionEvidenceReference) {
	t.Helper()
	workspace, source, err := fixture.store.ObserveExecutionSource(t.Context(), fixture.run)
	if err != nil || !source.Available || source.Reference == "" || source.Size == 0 {
		t.Fatal(source, err)
	}
	return workspace, source
}

func assertPublishedExecutionWorkspace(t *testing.T, workspace ExecutionWorkspaceObservation) {
	t.Helper()
	if workspace.State != "observed_non_atomic" || workspace.ContentDigest == ([32]byte{}) {
		t.Fatal(workspace)
	}
}

func assertStableExecutionSource(t *testing.T, fixture executionSourceFixture, source ExecutionEvidenceReference) {
	t.Helper()
	sealed, err := fixture.store.ExecutionSourceReference(t.Context(), fixture.run)
	if err != nil || sealed.Reference != source.Reference || sealed.ProjectionDigest != source.ProjectionDigest || sealed.Digest != source.Digest {
		t.Fatal(sealed, source, err)
	}
	_, stable, err := fixture.store.ObserveExecutionSource(t.Context(), fixture.run)
	if err != nil || stable.Reference != source.Reference || stable.ProjectionDigest != source.ProjectionDigest {
		t.Fatal("unchanged workspace rotated source evidence", stable, source, err)
	}
}

func assertChangedExecutionSource(t *testing.T, fixture executionSourceFixture, source ExecutionEvidenceReference) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(fixture.worktree.Path, "changed.txt"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	_, changed, err := fixture.store.ObserveExecutionSource(t.Context(), fixture.run)
	if err != nil || changed.Reference == source.Reference || changed.Digest == source.Digest {
		t.Fatal("workspace change did not rotate source evidence", changed, source, err)
	}
}

type executionSourceFixture struct {
	store                *Store
	manifest             RunManifest
	worktree             WorktreeReceipt
	run                  ExecutionRun
	project, executionID string
}

func newExecutionSourceFixture(t *testing.T) executionSourceFixture {
	t.Helper()
	s, manifest, worktree, _ := workspaceSessionFixture(t)
	request := manifest.Admission.Origin.WorkExecution
	page, err := s.QueryExecutionRuns(t.Context(), request.Project, []string{request.RunID}, 0, MaxQueryEntries)
	if err != nil || len(page.Runs) != 1 {
		t.Fatal(page, err)
	}
	return executionSourceFixture{store: s, manifest: manifest, worktree: worktree, run: page.Runs[0], project: request.Project, executionID: request.RunID}
}

func assertExecutionSourceProjection(t *testing.T, fixture executionSourceFixture, source ExecutionEvidenceReference) {
	t.Helper()
	read, err := fixture.store.readProjectSource(t.Context(), fixture.project, source.Reference, 0, source.Size)
	if err != nil || !strings.Contains(read.Content, `"WorkExecution":"`+fixture.executionID+`"`) || !strings.Contains(read.Content, `"Workspace"`) || !strings.Contains(read.Content, `"CheckpointState":"context_head_missing"`) {
		t.Fatal(read, err)
	}
	if strings.Contains(read.Content, fixture.manifest.Admission.Execution.Workspace) || strings.Contains(read.Content, string(fixture.manifest.Admission.Lane.ID)) {
		t.Fatal("private workspace or Lane escaped", read.Content)
	}
	if !strings.Contains(source.Excerpt, `"CheckpointState":"context_head_missing"`) {
		t.Fatal("tool-less source evidence missing", source.Excerpt)
	}
}

func TestExecutionSourceIncludesCheckpointAndRemainingWork(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "source-checkpoint.sqlite"))
	selection, _ := selectionFixture(t, s, true)
	manifest, err := s.Manifest(t.Context(), selection.Lane, selection.Run)
	if err != nil {
		t.Fatal(err)
	}
	origin := manifest.Admission.Origin.WorkExecution
	page, err := s.QueryExecutionRuns(t.Context(), origin.Project, []string{origin.RunID}, 0, MaxQueryEntries)
	if err != nil || len(page.Runs) != 1 {
		t.Fatal(page, err)
	}
	_, missing, err := s.ObserveExecutionSource(t.Context(), page.Runs[0])
	if err != nil {
		t.Fatal(err)
	}
	request := contextInvocationFixture(t, s, selection, "source evidence")
	if _, err = s.ComposeInvocationContext(t.Context(), InvocationContextCommand{Lane: selection.Lane, Run: selection.Run, Checkpoint: "exact checkpoint", RemainingWork: "finish recovery", Request: request}); err != nil {
		t.Fatal(err)
	}
	_, source, err := s.ObserveExecutionSource(t.Context(), page.Runs[0])
	if err != nil {
		t.Fatal(err)
	}
	read, err := s.readProjectSource(t.Context(), origin.Project, source.Reference, 0, source.Size)
	if err != nil || !strings.Contains(read.Content, `"CheckpointState":"available"`) || !strings.Contains(read.Content, `"Checkpoint":"exact checkpoint"`) || !strings.Contains(read.Content, `"RemainingWork":"finish recovery"`) {
		t.Fatal(read, err)
	}
	if !strings.Contains(source.Excerpt, "exact checkpoint") || !strings.Contains(source.Excerpt, "finish recovery") {
		t.Fatal("checkpoint absent from inline bounded evidence", source.Excerpt)
	}
	if missing.Digest == source.Digest {
		t.Fatal("checkpoint availability did not change semantic evidence")
	}
}

func TestUntrackedWorkspaceContentReportsBoundsAndReadFailure(t *testing.T) {
	root := t.TempDir()
	var paths strings.Builder
	for i := 0; i < 257; i++ {
		name := fmt.Sprintf("file-%03d", i)
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		paths.WriteString(name + "\x00")
	}
	if _, complete, err := hashUntrackedWorkspaceContent(root, []byte(paths.String())); err != nil || complete {
		t.Fatal("untracked bound not reported", complete, err)
	}
	if _, _, err := hashUntrackedWorkspaceContent(root, []byte("missing\x00")); err == nil {
		t.Fatal("missing untracked content was accepted")
	}
}

func TestExecutionWorkspaceObservationReportsBoundedUntrackedContent(t *testing.T) {
	s, manifest, worktree, _ := workspaceSessionFixture(t)
	for i := 0; i < 257; i++ {
		name := filepath.Join(worktree.Path, fmt.Sprintf("untracked-%03d", i))
		if err := os.WriteFile(name, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	origin := manifest.Admission.Origin.WorkExecution
	page, err := s.QueryExecutionRuns(t.Context(), origin.Project, []string{origin.RunID}, 0, MaxQueryEntries)
	if err != nil || len(page.Runs) != 1 {
		t.Fatal(page, err)
	}
	got := s.ObserveExecutionWorkspace(t.Context(), page.Runs[0])
	if got.State != "observed_bounded" || got.ContentComplete || got.Untracked != 257 || got.ContentDigest == ([32]byte{}) {
		t.Fatal(got)
	}
}

func TestExecutionWorkspaceObservationSeparatesGitReadFailure(t *testing.T) {
	path := t.TempDir()
	got := observeOwnedExecutionWorkspace(context.Background(), ExecutionWorkspaceObservation{State: "receipt_missing"}, WorktreeReceipt{Path: path})
	if got.State != "git_read_failed" || got.FailureDigest == ([32]byte{}) {
		t.Fatalf("observation=%+v", got)
	}
}

func writeWorkspaceObservationReceipt(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "receipt.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
