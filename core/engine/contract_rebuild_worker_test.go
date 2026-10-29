package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseRebuildSkip(t *testing.T) {
	for _, input := range []struct {
		name, format, movement, skip string
		build                        bool
	}{
		{"same", "sha1", "same", "head", false},
		{"docs", "sha1", "docs", "head", false},
		{"build", "sha1", "build", "head", true},
		{"diverged-build", "sha1", "diverged-build", "head", true},
		{"diverged-docs", "sha1", "diverged-docs", "head", false},
		{"older", "sha1", "older", "head", false},
		{"sha256", "sha256", "same", "head", false},
		{"empty", "sha1", "same", "", true},
		{"short", "sha1", "same", "short", true},
		{"nonhex", "sha1", "same", strings.Repeat("g", 40), true},
		{"unknown", "sha1", "same", strings.Repeat("f", 40), true},
	} {
		t.Run(input.name, func(t *testing.T) {
			f, failed := rebuildSkipHistory(t, input.format, input.movement)
			head := f.remoteHead()
			recordBuildGoal(f, head)
			skip, baseline := input.skip, f.base
			if skip == "head" {
				skip, baseline = failed, failed
			} else if skip == "short" {
				skip = failed[:12]
			}
			t.Setenv("THEORA_REBUILD_SKIP", skip)
			enableBuild(f)
			f.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
				return gate.CommandResult{}, errors.New("fixture build finished")
			}
			f.e = New(f.deps)
			e, log := f.e, f.log
			designOK(t, e.initRebuild(f.ctx))
			if !e.buildOn || e.buildTried != baseline || e.state.BinaryRevision != f.base {
				t.Fatalf("initial revision: enabled=%t tried=%s binary=%s", e.buildOn, e.buildTried, e.state.BinaryRevision)
			}
			if baseline == f.base && !strings.Contains(log.String(), `"level":"WARN"`) {
				t.Fatal("invalid skip did not warn", log.String())
			}
			designOK(t, e.checkRebuild(f.ctx))
			if (e.building != nil) != input.build {
				t.Fatalf("build started=%t want=%t; logs=%s", e.building != nil, input.build, log.String())
			}
			if e.building != nil {
				out := awaitSignal(t, f.ctx, e.building.done)
				e.building.done <- out
				designOK(t, e.collectBuild(f.ctx))
				if out.err == nil || !strings.Contains(out.err.Error(), "fixture build finished") {
					t.Fatalf("build did not reach command: %v", out.err)
				}
			}
		})
	}
}

func rebuildSkipHistory(t *testing.T, format, movement string) (*fixture, string) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"core/change.go": "base\n"})
	failed := f.commit(map[string]string{"core/change.go": "failed\n"})
	if format == "sha256" {
		g := f.git.(*fakeGit)
		g.state.mu.Lock()
		id := strings.Repeat("a", 64)
		g.state.commits[id] = g.state.commits[failed]
		g.state.mu.Unlock()
		f.resetHead(id)
		failed = id
	}
	if strings.HasPrefix(movement, "diverged") || movement == "older" {
		f.resetHead(f.base)
	}
	if movement != "same" && movement != "older" {
		body := "failed\n"
		if strings.HasSuffix(movement, "build") {
			body = "next\n"
		}
		f.commit(map[string]string{"core/change.go": body, "docs/change.md": "documentation\n"})
	}
	f.moveMain(f.head())
	return f, failed
}

func commitBuildFile(f *fixture, path, body string) {
	head := f.commit(map[string]string{path: body})
	f.moveMain(head)
	recordBuildGoal(f, head)
}

func awaitBuild(f *fixture, job *buildJob) {
	t := f.t
	if job == nil {
		t.Fatal("rebuild did not launch a worker")
	}
	select {
	case out := <-job.done:
		job.done <- out
	case <-f.waitCtx.Done():
		t.Fatal("rebuild worker did not finish")
	}
}

func caseRebuildWorkerAllowsActionsAndCompletedAttempts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.BinaryPath = filepath.Join(t.TempDir(), "theora")
	f.deps.Revision = func() string { return f.base }
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	f.deps.BuildCommand = func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return gate.CommandResult{}, ctx.Err()
		case <-release:
			return gate.CommandResult{}, errors.New("fixture build finished")
		}
	}
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	commitBuildFile(f, "core/change.go", "change\n")
	ticked := make(chan error, 1)
	go func() { ticked <- f.e.Tick(f.ctx) }()
	awaitSignal(t, f.waitCtx, entered)
	select {
	case err := <-ticked:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.waitCtx.Done():
		t.Fatal("tick waited for rebuild")
	}
	acted := make(chan error, 1)
	a := maestroActions{ctx: f.ctx, engine: f.e}
	go func() { acted <- a.apply(func() error { return nil }) }()
	select {
	case err := <-acted:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.waitCtx.Done():
		t.Fatal("Maestro action waited for rebuild")
	}
	f.e.startAfter = time.Time{}
	f.done()
	if f.task("t1").Status != graph.Done || len(f.e.active) != 0 || len(f.e.building.done) != 0 {
		t.Fatal("attempt collection did not progress while rebuild remained blocked")
	}

	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func caseRebuildPublication(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"success", "build-exit", "build-error", "version-exit", "version-mismatch"} {
		t.Run(outcome, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			enableBuild(f)
			if err := f.e.initRebuild(f.ctx); err != nil {
				t.Fatal(err)
			}
			head := f.commit(map[string]string{"AGENTS.md": "first contract\n"})
			checkRebuildPublication(f, head, outcome)
			path := filepath.Join(f.dir, ".theora", "worktrees", "build")
			dir, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer dir.Close()
			before, err := dir.Stat()
			if err != nil {
				t.Fatal(err)
			}
			f.write(filepath.Join(".theora", "worktrees", "build", "extra.txt"), "not in head")
			head = f.commit(map[string]string{"AGENTS.md": "second contract\n", "core/change.go": "second source\n"})
			checkRebuildPublication(f, head, outcome)
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("build directory replaced: %v", err)
			}
			if _, err := os.Stat(filepath.Join(path, "extra.txt")); !os.IsNotExist(err) {
				t.Fatalf("file outside head remains: %v", err)
			}
			for name, want := range map[string]string{"AGENTS.md": "second contract\n", "core/change.go": "second source\n"} {
				if body, err := os.ReadFile(filepath.Join(path, name)); err != nil || string(body) != want {
					t.Fatalf("build %s=%q error=%v; want %q", name, body, err, want)
				}
			}
		})
	}
	t.Run("worktree preparation", caseRebuildTreePreparation)
	t.Run("source_root", checkRebuildSourceRoot)
}

func checkRebuildSourceRoot(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	head := f.commit(map[string]string{"go.mod": "module github.com/almightie0214/igor-theora\n"})
	enableBuild(f)
	var commands [][]string
	f.e.deps.BuildCommand = func(_ context.Context, dir string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		commands = append(commands, argv)
		if argv[0] == "go" {
			wantDir := filepath.Join(f.dir, ".theora", "worktrees", "build")
			if dir != wantDir {
				t.Errorf("build directory=%q want=%q", dir, wantDir)
			}
			checkPreparedArgv(t, argv, wantDir)
			requireText(t, strings.Join(argv, "\n"), "github.com/almightie0214/igor-theora/core/engine.BuildRevision="+head)
			index := slices.Index(argv, "-o")
			if index < 0 || index+1 >= len(argv) {
				return gate.CommandResult{}, errors.New("missing build output")
			}
			return gate.CommandResult{}, os.WriteFile(argv[index+1], []byte(head), 0700)
		}
		return gate.CommandResult{Stdout: []byte(head)}, nil
	}
	if err := f.e.buildBinary(f.ctx, head); err != nil {
		t.Fatal(err)
	}
	if len(commands) != 2 || !slices.Equal(commands[1], []string{f.deps.BinaryPath + ".build", "version"}) {
		t.Fatal("binary version check changed", commands)
	}
	body, err := os.ReadFile(f.deps.BinaryPath + ".new")
	if err != nil || string(body) != head {
		t.Fatalf("prepared build not published: %q %v", body, err)
	}
}

func checkRebuildPublication(f *fixture, head, outcome string) {
	t, binary := f.t, f.deps.BinaryPath
	if err := os.WriteFile(binary+".new", []byte("candidate A"), 0700); err != nil {
		t.Fatal(err)
	}
	setRebuildCommand(f, head, outcome)
	err := f.e.buildBinary(f.ctx, head)
	if (err == nil) != (outcome == "success") {
		t.Fatalf("build outcome %s: %v", outcome, err)
	}
	want := "candidate A"
	if outcome == "success" {
		want = head
	}
	if body, err := os.ReadFile(binary + ".new"); err != nil || string(body) != want {
		t.Fatalf("published candidate=%q error=%v; want %q", body, err, want)
	}
	if _, err := os.Stat(binary + ".build"); !os.IsNotExist(err) {
		t.Fatalf("build output remains: %v", err)
	}
	path := filepath.Join(f.dir, ".theora", "worktrees", "build")
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("build worktree missing: %v", err)
	}
	if actual := f.treeHead(path); actual != head {
		t.Fatalf("retained worktree head=%s; want %s", actual, head)
	}
}

func setRebuildCommand(f *fixture, head, outcome string) {
	t, binary := f.t, f.deps.BinaryPath
	f.e.deps.BuildCommand = func(ctx context.Context, path string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "go" {
			want := []string{"go", "build", "-o", binary + ".build", "-ldflags", "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision=" + head, "./cmd/theora"}
			if !slices.Equal(argv, want) {
				t.Errorf("build command %q; want %q", argv, want)
			}
			if actual, err := f.git.WorktreeHead(ctx, path); err != nil || actual != head {
				t.Errorf("build worktree head=%s error=%v", actual, err)
			}
			if err := os.WriteFile(binary+".build", []byte(head), 0700); err != nil {
				return gate.CommandResult{}, err
			}
			if outcome == "build-error" {
				return gate.CommandResult{}, errors.New("compiler unavailable")
			}
			if outcome == "build-exit" {
				return gate.CommandResult{ExitCode: 1}, nil
			}
			return gate.CommandResult{}, nil
		}
		if !slices.Equal(argv, []string{binary + ".build", "version"}) {
			t.Errorf("version command %q", argv)
		}
		if outcome == "version-exit" {
			return gate.CommandResult{ExitCode: 1}, nil
		}
		if outcome == "version-mismatch" {
			return gate.CommandResult{Stdout: []byte("another revision")}, nil
		}
		return gate.CommandResult{Stdout: []byte("theora " + head + "\n")}, nil
	}
}

type buildCheckoutErrorGit struct{ Git }

func (g buildCheckoutErrorGit) CheckoutDetached(context.Context, string, string) error {
	return errors.New("checkout failed")
}

func caseRebuildTreePreparation(t *testing.T) {
	for _, input := range []string{"owner only", "checkout failure", "unowned directory"} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			enableBuild(f)
			path := filepath.Join(f.dir, ".theora", "worktrees", "build")
			if err := f.git.AddWorktree(f.ctx, path, "", f.base); err != nil {
				t.Fatal(err)
			}
			if input == "owner only" {
				if err := os.RemoveAll(path); err != nil {
					t.Fatal(err)
				}
				checkRebuildPublication(f, f.base, "success")
				return
			}
			dir, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer dir.Close()
			before, err := dir.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if input == "checkout failure" {
				f.e.deps.Git = buildCheckoutErrorGit{f.git}
			} else if err := os.Remove(path + ".owner"); err != nil {
				t.Fatal(err)
			}
			setRebuildCommand(f, f.base, "success")
			if err := f.e.buildBinary(f.ctx, f.base); err == nil {
				t.Fatal("worktree preparation failure did not fail the build")
			}
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("failed preparation replaced build directory: %v", err)
			}
		})
	}
}

func caseRebuildStartupBusy(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	enableBuild(f)
	t.Setenv("THEORA_REBUILD_SKIP", f.base)
	binary := f.deps.BinaryPath
	for _, suffix := range []string{".build", ".new"} {
		if err := os.WriteFile(binary+suffix, []byte("leftover"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	release, err := codex.LockFile(f.ctx, binary+".lock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if release != nil {
			if err := release(); err != nil {
				t.Error(err)
			}
		}
	})
	commitBuildFile(f, "core/change.go", "changed while installation is busy\n")
	ticked := make(chan error, 1)
	go func() { ticked <- f.e.Tick(f.ctx) }()
	if err := awaitSignal(t, f.waitCtx, ticked); err != nil {
		t.Fatal(err)
	}
	f.done()
	if f.e.buildChecked || f.e.buildOn || f.e.building != nil {
		t.Fatal("rebuild activated before startup files could be cleared")
	}
	requireText(t, f.log.String(), "automatic rebuild failed", "binary installation in progress")
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release = nil
	f.tick()
	if f.e.buildChecked || f.e.buildOn || f.e.building != nil {
		t.Fatal("rebuild ignored its retry delay")
	}
	checkBuildFiles(t, binary, "leftover", "leftover")
	f.e.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		return gate.CommandResult{}, errors.New("fixture build finished")
	}
	f.clock.advance(time.Minute)
	f.tick()
	if !f.e.buildChecked || !f.e.buildOn || f.e.building == nil {
		t.Fatal("rebuild did not activate after the existing retry delay")
	}
	awaitBuild(f, f.e.building)
	checkBuildFiles(t, binary, "", "leftover")
}

func checkBuildFiles(t *testing.T, binary, build, candidate string) {
	for suffix, want := range map[string]string{".build": build, ".new": candidate} {
		body, err := os.ReadFile(binary + suffix)
		if want == "" {
			if !os.IsNotExist(err) {
				t.Fatalf("startup kept %s: %q %v", suffix, body, err)
			}
		} else if err != nil || string(body) != want {
			t.Fatalf("startup changed %s: %q %v; want %q", suffix, body, err, want)
		}
	}
}

func caseRebuildStartupFiles(t *testing.T) {
	for _, input := range []string{"source", "other", "lockbusy"} {
		t.Run(input, func(t *testing.T) {
			if input == "lockbusy" {
				caseRebuildStartupBusy(t)
				return
			}
			source := input == "source"
			f := newFixture(t, oneTask(), nil)
			enableBuild(f)
			if !source {
				f.e.state.BinaryRevision = strings.Repeat("a", 40)
			}
			t.Setenv("THEORA_REBUILD_SKIP", f.base)
			for _, suffix := range []string{".build", ".new"} {
				if err := os.WriteFile(f.deps.BinaryPath+suffix, []byte("leftover"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.e.initRebuild(f.ctx); err != nil {
				t.Fatal(err)
			}
			if f.e.buildOn != source {
				t.Fatalf("rebuild enabled=%t; source=%t", f.e.buildOn, source)
			}
			want := "leftover"
			if source {
				want = ""
			}
			checkBuildFiles(t, f.deps.BinaryPath, want, "leftover")
		})
	}
}
