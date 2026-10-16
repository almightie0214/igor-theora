package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type countedBuildGit struct {
	Git
	diffs int
}

func (g *countedBuildGit) BuildChanged(ctx context.Context, base, head string) (bool, error) {
	g.diffs++
	return g.Git.BuildChanged(ctx, base, head)
}

func TestRebuildTriggersOnCoreChange(t *testing.T) {
	t.Parallel()
	for _, variant := range gitVariantRows("TestRebuildTriggersOnCoreChange") {
		t.Run(variant.name, func(t *testing.T) {
			t.Parallel()
			if step, failure := strings.CutSuffix(variant.name, " failure"); failure {
				testRebuildFailure(t, step, variant.maker())
			} else {
				testRebuildPath(t, variant.name, variant.maker())
			}
		})
	}
}

func testRebuildPath(t *testing.T, path string, makeFixture fixtureMaker) {
	f := makeFixture(t, oneTask(), nil)
	git := &countedBuildGit{Git: f.git}
	f.deps.Git, f.deps.Revision = git, func() string { return f.base }
	calls := 0
	f.deps.BuildCommand = func(_ context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
		calls++
		checkBuildCommand(t, f, dir, argv, calls, opts)
		return gate.CommandResult{ExitCode: 0}, nil
	}
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	f.tick() // same revision: head only, no diff
	if git.diffs != 0 {
		t.Fatal("diffed unchanged binary head")
	}
	commitBuildFile(f, path, "change\n")
	head := f.head()
	if path == "docs/change.md" {
		for range 3 {
			f.tick()
		}
		if calls != 0 || git.diffs != 1 {
			t.Fatalf("docs: commands=%d diffs=%d", calls, git.diffs)
		}
		return
	}
	f.tick()
	awaitBuild(t, f.e.building)
	err := f.e.Run(f.ctx)
	var restart *ErrRestartInto
	if !errors.As(err, &restart) {
		t.Fatalf("Run: %v", err)
	}
	executable, _ := os.Executable()
	want := filepath.Join(f.dir, ".theora", "runtime", "theora-"+head[:12]+filepath.Ext(executable))
	if restart.Binary != want || calls != 2 || git.diffs != 1 {
		t.Fatalf("binary=%s commands=%d diffs=%d", restart.Binary, calls, git.diffs)
	}
	if !f.e.stopping {
		t.Fatal("returned before stopping")
	}
	state := readState(t, f)
	if state.BinaryRevision != f.base || state.LastRestart.Reason != "rebuild: "+head || !state.LastRestart.At.Equal(f.clock.Now()) {
		t.Fatalf("state: %+v", state)
	}
}

func commitBuildFile(f *fixture, path, body string) {
	commitOnMain(f, path, body)
}

func checkBuildCommand(t *testing.T, f *fixture, dir string, argv []string, call int, opts gate.Options) {
	wantDir := filepath.Join(f.dir, ".theora", "worktrees", "build")
	if dir != wantDir || opts.Timeout != 10*time.Minute {
		t.Fatalf("build dir=%s timeout=%s", dir, opts.Timeout)
	}
	checkBuildCheckout(t, f, dir)
	if call%2 == 1 {
		if len(argv) != 6 || argv[0] != "go" || argv[1] != "build" || argv[2] != "-o" || argv[4] != "-buildvcs=false" || argv[5] != "./cmd/theora" {
			t.Fatalf("build argv: %v", argv)
		}
		if err := os.WriteFile(argv[3], []byte("built binary"), 0700); err != nil {
			t.Fatal(err)
		}
	} else if len(argv) != 2 || argv[1] != "version" {
		t.Fatalf("version argv: %v", argv)
	}
}

func checkBuildCheckout(t *testing.T, f *fixture, dir string) {
	branch, registered, err := f.git.RegisteredBranch(f.ctx, dir)
	if err != nil || !registered || branch != "" {
		t.Fatal("build checkout is not detached")
	}
	if f.treeHead(dir) != f.remoteHead() {
		t.Fatal("wrong build head")
	}
}

func testRebuildFailure(t *testing.T, step string, makeFixture fixtureMaker) {
	f := makeFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	calls := 0
	f.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		calls++
		if (step == "build" && argv[0] == "go") || (step == "version" && argv[1] == "version") {
			return gate.CommandResult{ExitCode: 1}, nil
		}
		return gate.CommandResult{ExitCode: 0}, nil
	}
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	commitBuildFile(f, "core/change.go", "change\n")
	f.tick()
	awaitBuild(t, f.e.building)
	f.tick()
	f.tick()
	expected := 1
	if step == "version" {
		expected = 2
	}
	if calls != expected || strings.Count(f.log.String(), "automatic rebuild failed") != 1 {
		t.Fatalf("commands=%d log=%s", calls, f.log.String())
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "build")); !os.IsNotExist(err) {
		t.Fatalf("build tree not removed: %v", err)
	}
	commitBuildFile(f, "core/change.go", "next change\n")
	f.tick()
	awaitBuild(t, f.e.building)
	f.tick()
	if calls != 2*expected || strings.Count(f.log.String(), "automatic rebuild failed") != 2 {
		t.Fatal("next head not tried")
	}
	f.clock.advance(time.Hour)
	f.done() // A failed rebuild must not block ordinary attempts or integration.
}

func TestRebuildDisabledWithoutProjectRevision(t *testing.T) {
	t.Parallel()
	for _, revision := range []string{"", strings.Repeat("a", 40), "not-a-commit"} {
		t.Run(revision, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.deps.Revision = func() string { return revision }
			f.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
				t.Error("built unrelated project")
				return gate.CommandResult{}, nil
			}
			f.e = New(f.deps)
			f.e.startAfter = f.clock.Now().Add(time.Hour)
			for range 3 {
				f.tick()
			}
			if strings.Count(f.log.String(), "automatic rebuild disabled") != 1 || f.e.buildOn {
				t.Fatal(f.log.String())
			}
		})
	}
}

func TestRebuildUsesProjectExecutor(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	f.write("go.mod", "module buildfixture\n\ngo 1.22\n")
	f.write("cmd/theora/main.go", "package main\nfunc main() {}\n")
	f.moveMain(f.commit(nil))
	f.e = New(f.deps)
	var restart *ErrRestartInto
	if err := f.e.checkRebuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitBuild(t, f.e.building)
	if err := f.e.checkRebuild(f.ctx); !errors.As(err, &restart) {
		t.Fatalf("project executor did not produce binary: %v; %s", err, f.log.String())
	}
	if _, err := os.Stat(restart.Binary); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildCommandTimeoutNotRestart(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	entered := make(chan struct{})
	f.deps.BuildCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
		close(entered)
		<-ctx.Done()
		return gate.CommandResult{ExitCode: -1}, ctx.Err()
	}
	f.e = New(f.deps)
	commitBuildFile(f, "core/change.go", "change\n")
	if err := f.e.checkRebuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	f.clock.advance(10 * time.Minute)
	awaitBuild(t, f.e.building)
	if err := f.e.checkRebuild(f.ctx); err != nil || strings.Count(f.log.String(), "automatic rebuild failed") != 1 {
		t.Fatalf("timeout requested restart: %v %s", err, f.log.String())
	}
}

func TestRebuildStopsActiveRun(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.deps.Revision = func() string { return f.base }
	validated := make(chan struct{})
	f.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "go" {
			if err := os.WriteFile(argv[3], []byte("built binary"), 0700); err != nil {
				return gate.CommandResult{}, err
			}
		} else {
			close(validated)
		}
		return gate.CommandResult{ExitCode: 0}, nil
	}
	f.e = New(f.deps)
	entered := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, entered)
	awaitClockWait(t, f.clock, 1)
	commitBuildFile(f, "core/change.go", "change\n")
	f.clock.advance(f.deps.Limits.TickInterval)
	awaitSignal(t, validated)
	// Run alone consumes the build result. Its completion wake must trigger
	// restart without another clock advance, even if cleanup is still running.
	select {
	case err := <-stopped:
		var restart *ErrRestartInto
		if !errors.As(err, &restart) {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("rebuild did not stop engine")
	}
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 1 || runs[0].Status != "interrupted" || f.task("t1").Status != graph.Running {
		t.Fatalf("task=%+v runs=%+v", f.task("t1"), runs)
	}
	if _, err := os.Stat(runs[0].Worktree); err != nil {
		t.Fatal("attempt tree lost", err)
	}
}

func (g countedBuildGit) GitRepo() *gitops.Repo { return repoFromGit(g.Git) }

func TestBinaryRevisionOf(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"match", "size", "mtime", "missing binary", "missing record", "invalid head"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "binary")
			head := strings.Repeat("a", 40)
			if err := os.WriteFile(path, []byte("binary"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := writeRevisionFile(path, head); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "size":
				if err := os.WriteFile(path, []byte("larger binary"), 0700); err != nil {
					t.Fatal(err)
				}
				err = os.Chtimes(path, info.ModTime(), info.ModTime())
			case "mtime":
				stamp := info.ModTime().Add(time.Hour)
				err = os.Chtimes(path, stamp, stamp)
			case "missing binary":
				err = os.Remove(path)
			case "missing record":
				err = os.Remove(path + ".revision")
			case "invalid head":
				err = os.WriteFile(path+".revision", []byte("not-a-head\n"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, ok := BinaryRevisionOf(path)
			want := ""
			if mode == "match" {
				want = head
			}
			if got != want || ok != (mode == "match") {
				t.Fatalf("revision: %q %t; want %q %t", got, ok, want, mode == "match")
			}
		})
	}
}

func TestRebuildBuildsWithoutVCSStamp(t *testing.T) {
	t.Parallel()
	testRebuildPath(t, "core/change.go", newGitFixture)
}
