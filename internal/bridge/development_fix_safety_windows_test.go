//go:build theora_fixture && windows

package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"os"
	"path/filepath"
	"testing"
)

func checkDevelopmentFixSafety(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) {
	t.Helper()
	rejectStaleFixBeforeModel(t, rt, q, b)
	rejectReplacedFixBeforeModel(t, rt, q, b)
	w := *b.Development.Workspace
	b.Execution.Workspace = w.Path
	m, err := rt.agents.admit(context.Background(), q, b)
	if err != nil {
		t.Fatal(err)
	}
	rejectLostAssignedImplementation(t, rt, q, b, m)
}

func rejectStaleFixBeforeModel(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) {
	t.Helper()
	w := *b.Development.Workspace
	lock := filepath.Join(w.GitDir, "locked")
	raw, err := os.ReadFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(lock, []byte("foreign owner"), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.WriteFile(lock, raw, 0600)
	var before, after int
	if err = rt.database.QueryRow("SELECT COUNT(*) FROM studio_http_intents").Scan(&before); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(w.Path)
	if err != nil {
		t.Fatal(err)
	}
	material, err := rt.root.flow.ReadClaimMaterial(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.agents.developmentModel(context.Background(), q, b, material); err == nil {
		t.Fatal("stale registration admitted")
	}
	if err = rt.database.QueryRow("SELECT COUNT(*) FROM studio_http_intents").Scan(&after); err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadDir(w.Path)
	if err != nil {
		t.Fatal(err)
	}
	if before != after || len(entries) != len(current) {
		t.Fatal("model dispatch or file write before ownership validation")
	}
}

func rejectReplacedFixBeforeModel(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) {
	t.Helper()
	w := *b.Development.Workspace
	backup := w.Path + "-retained"
	if err := os.Rename(w.Path, backup); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(backup, w.Path)
	if err := os.Mkdir(w.Path, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(w.Path)
	var before, after int
	if err := rt.database.QueryRow("SELECT COUNT(*) FROM studio_http_intents").Scan(&before); err != nil {
		t.Fatal(err)
	}
	material, err := rt.root.flow.ReadClaimMaterial(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.agents.developmentModel(context.Background(), q, b, material); err == nil {
		t.Fatal("replacement checkout admitted")
	}
	if err = rt.database.QueryRow("SELECT COUNT(*) FROM studio_http_intents").Scan(&after); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(w.Path)
	if err != nil || len(entries) != 0 || before != after {
		t.Fatal("replacement received model effects", err)
	}
}

func rejectLostAssignedImplementation(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding, m studio.RunManifest) {
	t.Helper()
	w := *b.Development.Workspace
	head := developmentGit(t, w.Path, "rev-parse", "HEAD")
	// This is an isolated disposable fixture checkout; retained commit objects
	// permit restoring it after demonstrating loss of assigned implementation.
	developmentGit(t, w.Path, "reset", "--hard", w.BaseCommit)
	defer developmentGit(t, w.Path, "reset", "--hard", head)
	command := studio.ImplementationCommand{Worktree: w, Commit: w.BaseCommit, SourceAgentRun: m.ID, Finalization: studio.ImplementationFinalization{WorkUnit: string(q.WorkUnit), RunID: q.RunID, Epoch: q.Epoch}}
	_, err := rt.agents.store.CaptureFixImplementation(context.Background(), m, w, command, rt.agents.developmentLease(q, w.Origin))
	if err == nil {
		t.Fatal("Fix accepted allocation base without assigned implementation")
	}
}
