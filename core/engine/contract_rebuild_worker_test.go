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
	"testing/synctest"
)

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

func caseRebuildWorkerAllowsCompletedAttempts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildWorkerAllowsCompletedAttempts)
}

func bubblecaseRebuildWorkerAllowsCompletedAttempts(t *testing.T) {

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
	f.e.startAfter = time.Time{}
	f.done()
	if f.task("T-1").Status != graph.Done || len(f.e.active) != 0 || len(f.e.building.done) != 0 {
		t.Fatal("attempt collection did not progress while rebuild remained blocked")
	}

	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func caseRebuildPublication(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"success", "npm-ci-exit", "npm-ci-error", "npm-build-exit", "npm-build-error", "build-exit", "build-error", "version-exit", "version-mismatch"} {
		t.Run(outcome, parallelFixtureBubble(func(t *testing.T) {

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
		}))
	}
	t.Run("worktree preparation", caseRebuildTreePreparation)
	t.Run("source_root", checkRebuildSourceRoot)
}

func checkRebuildSourceRoot(t *testing.T) { synctest.Test(t, bubblecheckRebuildSourceRoot) }

// A prepared build names its source root once and keeps the default trimpath.
func checkPreparedArgv(t *testing.T, argv []string, root string) {
	physical, err := filepath.EvalSymlinks(root)
	if err != nil && !os.IsNotExist(err) {
		t.Error(err)
		return
	}
	if physical == "" {
		physical = root
	}
	text := strings.Join(argv, "\n")
	requireText(t, text, "-trimpath", "github.com/almightie0214/igor-theora/core/config.BuildSourceRoot="+physical)
	if strings.Count(text, "BuildSourceRoot=") != 1 {
		t.Error("source root injection repeated", argv)
	}
}

func bubblecheckRebuildSourceRoot(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	head := f.commit(map[string]string{"go.mod": "module github.com/almightie0214/igor-theora\n"})
	enableBuild(f)
	var commands [][]string
	wantDir := filepath.Join(f.dir, ".theora", "worktrees", "build")
	f.e.deps.BuildCommand = func(_ context.Context, dir string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		commands = append(commands, argv)
		if argv[0] == "npm" {
			if dir != filepath.Join(wantDir, "web") {
				t.Errorf("npm directory=%q want=%q", dir, filepath.Join(wantDir, "web"))
			}
			return gate.CommandResult{}, nil
		}
		if argv[0] == "go" {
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
	if len(commands) != 4 || !slices.Equal(commands[0], []string{"npm", "ci", "--prefer-offline", "--no-audit", "--no-fund"}) || !slices.Equal(commands[1], []string{"npm", "run", "build"}) || !slices.Equal(commands[3], []string{f.deps.BinaryPath + ".build", "version"}) {
		t.Fatal("build command sequence changed", commands)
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
	webDir := filepath.Join(f.dir, ".theora", "worktrees", "build", "web")
	npmStep := 0
	f.e.deps.BuildCommand = func(ctx context.Context, path string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "npm" {
			npmStep++
			return runRebuildNpmCommand(t, webDir, path, argv, npmStep, outcome)
		}
		if strings.HasPrefix(outcome, "npm-") {
			t.Errorf("go step %q ran after %s", argv, outcome)
		}
		if argv[0] == "go" {
			return runRebuildGoCommand(ctx, f, path, argv, binary, head, outcome)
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

func runRebuildNpmCommand(t *testing.T, webDir, path string, argv []string, step int, outcome string) (gate.CommandResult, error) {
	if path != webDir {
		t.Errorf("npm workdir %q; want %q", path, webDir)
	}
	want := []string{"npm", "ci", "--prefer-offline", "--no-audit", "--no-fund"}
	errKey, exitKey := "npm-ci-error", "npm-ci-exit"
	if step > 1 {
		want = []string{"npm", "run", "build"}
		errKey, exitKey = "npm-build-error", "npm-build-exit"
	}
	if !slices.Equal(argv, want) {
		t.Errorf("npm step %d command %q; want %q", step, argv, want)
	}
	if outcome == errKey {
		return gate.CommandResult{}, errors.New(errKey)
	}
	if outcome == exitKey {
		return gate.CommandResult{ExitCode: 1}, nil
	}
	return gate.CommandResult{}, nil
}

func runRebuildGoCommand(ctx context.Context, f *fixture, path string, argv []string, binary, head, outcome string) (gate.CommandResult, error) {
	t := f.t
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return gate.CommandResult{}, err
	}
	want := []string{"go", "build", "-trimpath", "-o", binary + ".build", "-ldflags", "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision=" + head + ` -X "github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=` + root + `"`, "./cmd/theora"}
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

type buildCheckoutErrorGit struct{ Git }

func (g buildCheckoutErrorGit) CheckoutDetached(context.Context, string, string) error {
	return errors.New("checkout failed")
}

func caseRebuildTreePreparation(t *testing.T) {
	for _, input := range []string{"owner only", "checkout failure", "unowned directory"} {
		t.Run(input, parallelFixtureBubble(func(t *testing.T) {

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
		}))
	}
}

func caseRebuildStartupBusy(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	enableBuild(f)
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
		t.Run(input, fixtureBubble(func(t *testing.T) {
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
		}))
	}
}
