package gate_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", c.Line)
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd.exe", "/d", "/c", c.Line)
	}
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
	in := gate.Input{Base: take(), Definition: gate.Definition{Checks: []gate.Check{{Run: "echo ok > checked"}}},
		Outcome: "observable outcome", Criteria: []gate.Criterion{{Text: "public boundary", Verify: "auto"}},
		Constraints: []string{"keep API"}, OutOfScope: []string{"deployment"},
		Decisions: []gate.Decision{{Actor: "orchestrator", Choice: "split work", Reason: "different files"}}}
	name, line := "acceptance.sh", "sh acceptance.sh"
	script := "[ -f checked ] || exit 9\n[ -f works ] && exit 0\necho --- FAIL: TestPublicBoundary\nexit 1\n"
	if runtime.GOOS == "windows" {
		name, line = "acceptance.cmd", `.\acceptance.cmd`
		script = "@if not exist checked exit /b 9\r\n@if exist works exit /b 0\r\n@echo --- FAIL: TestPublicBoundary\r\n@exit /b 1\r\n"
	}
	write(name, script)
	write("original fixture", "old")
	write("removed fixture", "expected")
	in.Candidate = take()
	hashes, err := repo.FileHashes(t.Context(), in.Candidate, []string{name, "original fixture", "removed fixture"})
	if err != nil {
		t.Fatal(err)
	}
	in.Acceptance = &gate.Acceptance{Command: line, FileHashes: hashes}
	var brief string
	d := gate.Deps{Repo: repo, Workspace: testdir.New(t), RunDir: testdir.New(t),
		Start: func(_ context.Context, dir, _ string, _ bool) (gate.Worker, error) {
			return commandWorker{dir: dir}, nil
		},
		RecordCheck: func(gate.CheckResult) error { return nil },
		Session: func(_ context.Context, _ string, s session.Session) (session.Result, error) {
			brief = s.Brief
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
	checkAcceptanceReview(t, v, brief)
}

func checkAcceptanceReview(t *testing.T, v gate.Verdict, brief string) {
	t.Helper()
	var changes []string
	for _, f := range v.Flags {
		if f.Kind == "acceptance" {
			changes = append(changes, f.Path)
		}
	}
	for _, fact := range []string{"deployment", "keep API", "original fixture", "removed fixture"} {
		if !strings.Contains(brief, fact) {
			t.Errorf("missing review evidence %q", fact)
		}
	}
	slices.Sort(changes)
	if !slices.Equal(changes, []string{"original fixture", "removed fixture"}) {
		t.Fatalf("pinned file changes = %v", changes)
	}
}
