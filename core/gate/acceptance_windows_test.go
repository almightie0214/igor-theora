package gate_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type commandWorker struct {
	session.Executor
	dir string
}

func (w commandWorker) Close() error { return nil }

func (w commandWorker) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, error) {
	cmd := exec.CommandContext(ctx, "cmd.exe", "/d", "/c", c.Line)
	cmd.Dir = w.dir
	out, err := cmd.CombinedOutput()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return sandbox.Result{}, err
	}
	return sandbox.Result{Exit: cmd.ProcessState.ExitCode()}, os.WriteFile(c.OutputFile, out, 0600)
}

func TestGatePinnedAcceptance(t *testing.T) {
	work := testdir.New(t)
	repo, err := snapshot.Open(t.Context(), work, testdir.New(t), "refs/test/snapshots", nil)
	if err != nil {
		t.Fatal(err)
	}
	repo.SetExportBase(testdir.New(t), nil)
	take := func() string {
		t.Helper()
		id, err := repo.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(work, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	in := gate.Input{Base: take(), Definition: gate.Definition{Checks: []string{"type NUL > checked"}},
		Outcome: "observable outcome", Criteria: []gate.Criterion{{Text: "public boundary", Verify: "auto"}},
		Constraints: []string{"keep API"}, OutOfScope: []string{"deployment"},
		Decisions: []gate.Decision{{Actor: "orchestrator", Choice: "split work", Reason: "different files"}}}
	write("acceptance.cmd", "@if not exist checked exit /b 9\r\n@if exist works exit /b 0\r\n@echo --- FAIL: TestPublicBoundary\r\n@exit /b 1\r\n")
	write("original fixture", "old")
	write("removed fixture", "expected")
	in.Candidate = take()
	hashes, err := repo.FileHashes(t.Context(), in.Candidate, []string{"acceptance.cmd", "original fixture", "removed fixture"})
	if err != nil {
		t.Fatal(err)
	}
	in.Acceptance = &gate.Acceptance{Command: `.\acceptance.cmd`, FileHashes: hashes}
	var brief, contract string
	d := gate.Deps{Repo: repo, Workspace: testdir.New(t), RunDir: testdir.New(t),
		Start: func(_ context.Context, dir, _ string, _ bool) (gate.Worker, error) {
			return commandWorker{dir: dir}, nil
		},
		RecordCheck: func(gate.CheckResult) error { return nil },
		Session: func(_ context.Context, _ string, s session.Session) (session.Result, error) {
			brief, contract = s.Brief, s.Contract
			return session.Result{Report: &session.Report{Status: "done", Summary: "observed behavior"}}, nil
		}}
	v, err := gate.Run(t.Context(), in, d)
	if err != nil || v.Pass || len(v.Checks) != 2 || v.Checks[1].Exit != 1 || !slices.Equal(v.Checks[1].Keys, []string{"go:TestPublicBoundary"}) {
		t.Fatalf("failed acceptance = %+v, %v", v, err)
	}
	write("works", "ok")
	write("original fixture", "modified")
	if err := os.Remove(filepath.Join(work, "removed fixture")); err != nil {
		t.Fatal(err)
	}
	in.Candidate = take()
	v, err = gate.Run(t.Context(), in, d)
	if err != nil || !v.Pass {
		t.Fatalf("reviewed candidate = %+v, %v", v, err)
	}
	checkAcceptanceReview(t, v, brief, contract)
}

func checkAcceptanceReview(t *testing.T, v gate.Verdict, brief, contract string) {
	t.Helper()
	var changes []string
	for _, f := range v.Flags {
		if f.Kind == "acceptance" {
			changes = append(changes, f.Path)
		}
	}
	if !slices.Equal(changes, []string{"original fixture", "removed fixture"}) {
		t.Fatalf("pinned file changes = %v", changes)
	}
	for _, fact := range []string{"observable outcome", "public boundary", `"verify":"auto"`, "deployment", "keep API", "split work", "different files", `"command":".\\acceptance.cmd"`, `"files":["acceptance.cmd","original fixture","removed fixture"]`} {
		if !strings.Contains(brief, fact) {
			t.Fatalf("missing review evidence %q in %s", fact, brief)
		}
	}
	if !strings.Contains(contract, "verify: auto") {
		t.Fatal("missing acceptance review requirement")
	}
}
