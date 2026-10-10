package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type holdMerge struct {
	*testHosting
	hold chan struct{}
}

func (h holdMerge) MergePR(ctx context.Context, n int, head string) (string, []gitops.CommandResult, error) {
	select {
	case <-h.hold:
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
	return h.testHosting.MergePR(ctx, n, head)
}

type holdGate struct {
	entered chan struct{}
	release chan struct{}
}

func (g holdGate) Run(ctx context.Context, _ string, _ [][]string, _ gate.Options) (gate.Report, error) {
	select {
	case g.entered <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
		return gate.Report{Passed: true}, nil
	case <-ctx.Done():
		return gate.Report{}, ctx.Err()
	}
}

func commitOnMain(f *fixture, path, body string) string {
	f.write(path, body)
	f.gitCmd("add", path)
	f.gitCmd("commit", "-qm", path)
	return f.gitCmd("rev-parse", "HEAD")
}

func TestE2ERebuildWatchesReleaseBranch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.gitCmd("branch", "release", f.base)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("core/change.go", "package change\n"), nil
	})
	enableBuild(f)
	h := enableRelease(f)
	hold := make(chan struct{})
	f.e.deps.Hosting = holdMerge{h, hold}
	prepareRelease(f)
	f.tick()
	if f.e.building != nil {
		t.Fatal("integration merge started a rebuild")
	}
	close(hold)
	var built string
	f.until(func() bool {
		if f.e.building == nil {
			return false
		}
		built = f.e.building.head
		return true
	})
	local := f.gitCmd("rev-parse", "refs/heads/release")
	remote := f.gitCmd("rev-parse", "origin/release")
	if built != local || built != remote || built == f.base {
		t.Fatalf("built %s local %s remote %s base %s", built, local, remote, f.base)
	}
}

func TestE2EReleaseAdvancesLocalReleaseBranch(t *testing.T) {
	t.Parallel()
	t.Run("cas", func(t *testing.T) {
		t.Parallel()
		f, run := finishReleaseAtBase(t)
		assertReleaseAdvanced(t, f, run, false)
	})
	t.Run("checkout", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		enableRelease(f)
		f.gitCmd("branch", "release", f.base)
		path := filepath.Join(t.TempDir(), "checkout")
		f.gitCmd("worktree", "add", path, "release")
		prepareRelease(f)
		run := waitRelease(f, 1)
		assertReleaseAdvanced(t, f, run, true)
		if got := f.gitCmd("-C", path, "rev-parse", "HEAD"); got != f.gitCmd("rev-parse", "origin/release") {
			t.Fatalf("checkout %s did not follow", got)
		}
	})
	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		enableRelease(f)
		f.gitCmd("branch", "release", f.base)
		path := filepath.Join(t.TempDir(), "checkout")
		f.gitCmd("worktree", "add", path, "release")
		if err := os.WriteFile(filepath.Join(path, "t1.txt"), []byte("local edit\n"), 0600); err != nil {
			t.Fatal(err)
		}
		before := f.gitCmd("rev-parse", "refs/heads/release")
		prepareRelease(f)
		run := waitRelease(f, 1)
		if got := f.gitCmd("rev-parse", "refs/heads/release"); got != before {
			t.Fatalf("failed advance moved %s to %s", before, got)
		}
		if !strings.Contains(f.log.String(), "release branch not advanced") {
			t.Fatal(f.log.String())
		}
		value := releaseValue(t, run)
		if run.Status != "succeeded" || value.MergedCommit == "" || value.MergedCommit != f.task("t1").MergedCommit {
			t.Fatalf("run %+v merged %s", run, f.task("t1").MergedCommit)
		}
	})
	t.Run("startup", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		prepareRelease(f)
		enableRelease(f)
		f.gitCmd("branch", "release", f.base)
		f.gitCmd("branch", "--set-upstream-to=origin/release", "release")
		f.gitCmd("checkout", "-b", "ahead", "release")
		ahead := commitOnMain(f, "docs/ahead.md", "ahead\n")
		f.gitCmd("push", "origin", "HEAD:refs/heads/release")
		f.gitCmd("checkout", "main")
		entered, release := make(chan struct{}, 1), make(chan struct{})
		f.deps.Gate = holdGate{entered, release}
		f.e = New(f.deps)
		f.tick()
		select {
		case <-entered:
		case <-time.After(30 * time.Second):
			t.Fatal("release did not reach the gate")
		}
		if got := f.gitCmd("rev-parse", "refs/heads/release"); got != ahead {
			t.Fatalf("startup left local release at %s, want %s", got, ahead)
		}
		close(release)
		if err := f.e.stop(f.ctx); err != nil {
			t.Fatal(err)
		}
	})
}

func TestE2EReleaseStartupLeavesReleaseWithoutUpstream(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	enableRelease(f)
	f.gitCmd("branch", "release", f.base)
	f.gitCmd("checkout", "-b", "ahead", "release")
	commitOnMain(f, "docs/ahead.md", "ahead\n")
	f.gitCmd("push", "origin", "HEAD:refs/heads/release")
	f.gitCmd("checkout", "main")
	before := f.gitCmd("rev-parse", "refs/heads/release")
	entered, release := make(chan struct{}, 1), make(chan struct{})
	f.deps.Gate = holdGate{entered, release}
	f.e = New(f.deps)
	f.tick()
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("release did not reach the gate")
	}
	if got := f.gitCmd("rev-parse", "refs/heads/release"); got != before {
		t.Fatalf("startup without upstream moved local release from %s to %s", before, got)
	}
	if strings.Contains(f.log.String(), "release branch not advanced") {
		t.Fatal(f.log.String())
	}
	close(release)
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func finishReleaseAtBase(t *testing.T) (*fixture, store.Run) {
	f := newFixture(t, oneTask(), nil)
	enableRelease(f)
	f.gitCmd("branch", "release", f.base)
	prepareRelease(f)
	return f, waitRelease(f, 1)
}

func assertReleaseAdvanced(t *testing.T, f *fixture, run store.Run, checkout bool) {
	local := f.gitCmd("rev-parse", "refs/heads/release")
	remote := f.gitCmd("rev-parse", "origin/release")
	if local != remote || local == f.base {
		t.Fatalf("local %s remote %s base %s", local, remote, f.base)
	}
	msg := f.gitCmd("reflog", "show", "-1", "--format=%gs", "refs/heads/release")
	if checkout != strings.Contains(msg, "Fast-forward") {
		t.Fatalf("checkout=%v reflog %q", checkout, msg)
	}
	value := releaseValue(t, run)
	if run.Status != "succeeded" || value.MergedCommit == "" || value.MergedCommit != f.task("t1").MergedCommit {
		t.Fatalf("run %+v merged %s", run, f.task("t1").MergedCommit)
	}
}

func TestE2ERebuildSkipsOlderHead(t *testing.T) {
	t.Parallel()
	t.Run("release", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		newer := commitOnMain(f, "docs/note.md", "note\n")
		f.gitCmd("branch", "release", f.base)
		f.deps.Revision = func() string { return newer }
		f.deps.ReleaseBranch = "release"
		f.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			t.Error("older head was built")
			return gate.CommandResult{}, nil
		}
		f.e = New(f.deps)
		f.tick()
		f.tick()
		f.tick()
		if strings.Count(f.log.String(), "rebuild skipped: head is not a descendant") != 1 {
			t.Fatal(f.log.String())
		}
	})
	t.Run("integration", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		newer := commitOnMain(f, "docs/note.md", "note\n")
		f.gitCmd("reset", "--hard", f.base)
		f.deps.Revision = func() string { return newer }
		f.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			t.Error("older head was built")
			return gate.CommandResult{}, nil
		}
		f.e = New(f.deps)
		f.tick()
		f.tick()
		f.tick()
		if f.e.building != nil || strings.Count(f.log.String(), "rebuild skipped: head is not a descendant") != 1 {
			t.Fatal(f.log.String())
		}
	})
}

func TestE2ERebuildFollowsIntegrationWithoutRelease(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.gitCmd("branch", "release", f.base)
	enableBuild(f)
	head := commitOnMain(f, "core/change.go", "package change\n")
	f.tick()
	if f.e.building == nil || f.e.building.head != head {
		t.Fatal("empty release_branch did not follow the integration head")
	}
}

func TestRebuildWritesRevisionFile(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		enableBuild(f)
		head := commitOnMain(f, "core/change.go", "package change\n")
		f.tick()
		awaitBuild(t, f.e.building)
		if f.e.building.head != head {
			t.Fatalf("built %s, want %s", f.e.building.head, head)
		}
		binary := runtimeBinary(f, head)
		data, err := os.ReadFile(binary + ".revision")
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(binary)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("%s\n%d %d\n", head, info.Size(), info.ModTime().UnixNano())
		if string(data) != want {
			t.Fatalf("revision file %q, want %q", data, want)
		}
	})
	t.Run("write failure", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		enableBuild(f)
		f.e.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
			if argv[0] == "go" {
				return gate.CommandResult{}, os.WriteFile(argv[3], []byte("built"), 0700)
			}
			return gate.CommandResult{}, os.Mkdir(argv[0]+".revision", 0700)
		}
		commitOnMain(f, "core/change.go", "package change\n")
		f.tick()
		awaitBuild(t, f.e.building)
		if err := f.e.Tick(f.ctx); err != nil {
			t.Fatal(err)
		}
		if f.e.switching != nil {
			t.Fatal("write failure replaced the binary")
		}
		if !strings.Contains(f.log.String(), "automatic rebuild failed") {
			t.Fatal(f.log.String())
		}
	})
}

func TestBinaryRevisionPrefersRevisionFile(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := exe + ".revision"
	previous, readErr := os.ReadFile(path)
	defer func() {
		if readErr != nil {
			os.Remove(path)
			return
		}
		os.WriteFile(path, previous, 0600)
	}()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	fallback := BinaryRevision()
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	head := "0123456789abcdef0123456789abcdef01234567"
	body := fmt.Sprintf("%s\n%d %d\n", head, info.Size(), info.ModTime().UnixNano())
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if got := BinaryRevision(); got != head {
		t.Fatalf("got %s, want %s", got, head)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := BinaryRevision(); got != fallback {
		t.Fatalf("missing file %s, want VCS %s", got, fallback)
	}
}

func TestBinaryRevisionIgnoresStaleRevisionFile(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	path := exe + ".revision"
	previous, readErr := os.ReadFile(path)
	defer func() {
		os.Chtimes(exe, info.ModTime(), info.ModTime())
		if readErr != nil {
			os.Remove(path)
			return
		}
		os.WriteFile(path, previous, 0600)
	}()
	head := "abcdef0123456789abcdef0123456789abcdef01"
	body := fmt.Sprintf("%s\n%d %d\n", head, info.Size(), info.ModTime().UnixNano())
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	next := info.ModTime().Add(time.Second)
	if err := os.Chtimes(exe, next, next); err != nil {
		t.Fatal(err)
	}
	if got := BinaryRevision(); got == head {
		t.Fatal("stale revision file was used")
	}
	f := newFixture(t, oneTask(), nil)
	enableBuild(f)
	built := commitOnMain(f, "core/change.go", "package change\n")
	binary := runtimeBinary(f, built)
	if err := os.MkdirAll(filepath.Dir(binary), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary+".revision", []byte("old\n1 2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	saw := false
	f.e.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "go" {
			if _, err := os.Stat(argv[3] + ".revision"); !os.IsNotExist(err) {
				t.Errorf("old revision file remained at build start: %v", err)
			}
			saw = true
			return gate.CommandResult{}, os.WriteFile(argv[3], []byte("built"), 0700)
		}
		return gate.CommandResult{}, nil
	}
	f.tick()
	awaitBuild(t, f.e.building)
	if !saw {
		t.Fatal("build did not start")
	}
}

func runtimeBinary(f *fixture, head string) string {
	executable, err := os.Executable()
	if err != nil {
		f.t.Fatal(err)
	}
	return filepath.Join(f.deps.ProjectPath, ".theora", "runtime", "theora-"+head[:12]+filepath.Ext(executable))
}
