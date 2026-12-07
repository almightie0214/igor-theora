package gate_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// changedRepo snapshots a base, then renames, edits and adds files.
func changedRepo(t *testing.T) (repo *snapshot.Repo, base, candidate string) {
	t.Helper()
	work := testdir.New(t)
	repo, err := snapshot.Open(t.Context(), work, testdir.New(t), "refs/test/snapshots", nil)
	if err != nil {
		t.Fatal(err)
	}
	repo.SetExportBase(testdir.New(t), nil)
	write := func(name, contents string) {
		t.Helper()
		path := filepath.Join(work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"api/handler.go", "api/old.go", "web/page.ts", "Shared/util.go", "notes.md"} {
		write(name, "base")
	}
	base, err = repo.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	write("Shared/util.go", "changed")
	write("notes.md", "changed")
	if err := os.Rename(filepath.Join(work, "api", "old.go"), filepath.Join(work, "renamed.go")); err != nil {
		t.Fatal(err)
	}
	candidate, err = repo.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return repo, base, candidate
}

func TestGateRunsOnlyChecksForChangedPaths(t *testing.T) {
	repo, base, candidate := changedRepo(t)
	def, err := gate.ParseDefinition([]byte(`{"checks":[
		{"run":"echo build"},
		{"run":"echo api","paths":["api","shared/"]},
		{"run":"echo web","paths":["web\\"]},
		{"run":"echo old","paths":["api/old.go"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var brief string
	d := gate.Deps{Repo: repo, Workspace: testdir.New(t), RunDir: testdir.New(t),
		Start: func(_ context.Context, dir, _ string, _ bool) (gate.Worker, error) {
			return commandWorker{dir: dir}, nil
		},
		RecordCheck: func(gate.CheckResult) error { return nil },
		Session: func(_ context.Context, _ string, s session.Session) (session.Result, error) {
			brief = s.Brief
			return session.Result{Report: &session.Report{Status: "done", Summary: "ok"}}, nil
		}}
	v, err := gate.Run(t.Context(), gate.Input{Base: base, Candidate: candidate, Definition: def}, d)
	if err != nil || !v.Pass {
		t.Fatalf("%+v %v", v, err)
	}
	var ran []string
	for _, c := range v.Checks {
		ran = append(ran, c.Command)
	}
	// A rename counts for both names; matching ignores case and whole segments only.
	if !slices.Equal(ran, []string{"echo build", "echo api", "echo old"}) || !slices.Equal(v.Skipped, []string{"echo web"}) {
		t.Fatalf("ran %q, skipped %q", ran, v.Skipped)
	}
	var unchecked []string
	for _, f := range v.Flags {
		if f.Kind == "unchecked" {
			unchecked = append(unchecked, f.Path)
		}
	}
	if !slices.Equal(unchecked, []string{"notes.md"}) {
		t.Fatalf("unchecked %q", unchecked)
	}
	if !strings.Contains(brief, `"skipped_checks":["echo web"]`) || !strings.Contains(brief, "unchecked") {
		t.Fatal("reviewer did not get the skipped checks and unchecked files")
	}
}

func TestParseDefinitionRejectsBadChecks(t *testing.T) {
	for _, data := range []string{
		`{"checks":["echo old-format"]}`,
		`{"checks":[{"run":"echo","path":["a"]}]}`,
		`{"checks":[{"run":" "}]}`,
		`{"checks":[{"run":"echo","paths":["../outside"]}]}`,
		`{"checks":[{"run":"echo","paths":["/abs"]}]}`,
		`{"checks":[{"run":"echo","paths":["C:/abs"]}]}`,
		`{"checks":[{"run":"echo","paths":[""]}]}`,
	} {
		if _, err := gate.ParseDefinition([]byte(data)); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}
