package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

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
	head := f.commit(map[string]string{path: body})
	f.moveMain(head)
	return head
}

func TestE2ERebuildSkipsOlderHead(t *testing.T) {
	t.Parallel()
	t.Run("release", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, oneTask(), nil)
		newer := f.commit(map[string]string{"docs/note.md": "note\n"})
		g := f.git.(*fakeGit)
		g.state.mu.Lock()
		g.state.branches["release"] = f.base
		g.state.mu.Unlock()
		f.deps.Revision = func() string { return newer }
		f.resetHead(f.base)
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
		newer := f.commit(map[string]string{"docs/note.md": "note\n"})
		f.resetHead(f.base)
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
	f := newGitFixture(t, oneTask(), nil)
	f.gitCmd("branch", "release", f.base)
	enableBuild(f)
	// The general fixture waits for Task workers, not this rebuild worker.
	// Finish its worktree cleanup before TempDir removes the repository.
	t.Cleanup(func() {
		if job := f.e.building; job != nil {
			job.cancel()
			awaitBuild(t, job)
		}
	})
	head := commitOnMain(f, "core/change.go", "package change\n")
	f.tick()
	if f.e.building == nil || f.e.building.head != head {
		t.Fatal("empty release_branch did not follow the integration head")
	}
}

func TestE2ERebuildIgnoresLocalOnlyCommit(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	enableBuild(f)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	t.Cleanup(func() {
		if job := f.e.building; job != nil {
			job.cancel()
			awaitBuild(t, job)
		}
	})
	head := f.commit(map[string]string{"core/change.go": "package change\n"})
	f.tick()
	if f.e.building != nil || f.e.buildTried != f.base || f.remoteHead() != f.base {
		t.Fatal("local-only commit triggered a rebuild")
	}
	f.moveMain(head)
	// A checkout behind the published head must not prevent its build either.
	f.resetHead(f.base)
	f.tick()
	if f.e.building == nil || f.e.building.head != head {
		t.Fatal("published change did not build from the integration head")
	}
	awaitBuild(t, f.e.building)
	if revision, ok := BinaryRevisionOf(runtimeBinary(f, head)); !ok || revision != head {
		t.Fatal("binary was not built for the published head", revision, ok)
	}
}

func TestE2ERebuildBuildsAfterDivergedRevision(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	revision := f.commit(map[string]string{"core/local.go": "package local\n"})
	f.resetHead(f.base)
	head := commitOnMain(f, "core/merged.go", "package merged\n")
	f.resetHead(revision)
	for _, pair := range [][2]string{{revision, head}, {head, revision}} {
		ancestor, err := f.git.IsAncestor(f.ctx, pair[0], pair[1])
		if err != nil || ancestor {
			t.Fatal("fixture commits did not diverge", ancestor, err)
		}
	}
	enableBuild(f)
	f.deps.Revision = func() string { return revision }
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	t.Cleanup(func() {
		if job := f.e.building; job != nil {
			job.cancel()
			awaitBuild(t, job)
		}
	})
	f.tick()
	if f.e.building == nil || f.e.building.head != head {
		t.Fatal("diverged revision did not build the integration head", f.log.String())
	}
	if _, err := f.e.checkBuildHead(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitBuild(t, f.e.building)
	log := f.log.String()
	if strings.Contains(log, "rebuild skipped") || strings.Count(log, "rebuild from diverged revision") != 1 || !strings.Contains(log, revision) || !strings.Contains(log, head) {
		t.Fatal(log)
	}
	if built, ok := BinaryRevisionOf(runtimeBinary(f, head)); !ok || built != head {
		t.Fatal("binary was not built for the integration head", built, ok)
	}
}

func TestRebuildHeadLookup(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"upstream error", "head error", "empty head", "local ref"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			enableBuild(f)
			head := f.commit(map[string]string{"core/change.go": "package change\n"})
			want := ""
			switch mode {
			case "upstream error":
				f.failNext("Upstream", fmt.Errorf("upstream unavailable"))
			case "head error":
				f.failNext("RemoteHead", fmt.Errorf("head unavailable"))
			case "empty head":
				g := f.git.(*fakeGit)
				g.state.mu.Lock()
				g.state.tracking["main"] = ""
				g.state.mu.Unlock()
			case "local ref":
				g := f.git.(*fakeGit)
				g.state.mu.Lock()
				delete(g.state.tracking, "main")
				g.state.mu.Unlock()
				if _, err := f.git.CasRef(f.ctx, f.e.localRef(), head, ""); err != nil {
					t.Fatal(err)
				}
				f.resetHead(f.base)
				want = head
			}
			got, ok, err := f.e.judgmentHead(f.ctx)
			if (err != nil) != strings.HasSuffix(mode, "error") {
				t.Fatal("unexpected head lookup error", err)
			}
			if err == nil && (got != want || ok != (want != "")) {
				t.Fatal(got, ok, err)
			}
			if len(f.calls("Fetch")) != 0 || f.e.building != nil {
				t.Fatal("head lookup fetched or started a build")
			}
		})
	}
}

func TestRebuildClearsSkippedHeadAfterNewAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	revision := f.commit(map[string]string{"core/local.go": "package local\n"})
	f.resetHead(f.base)
	enableBuild(f)
	f.deps.Revision = func() string { return revision }
	f.deps.BuildCommand = func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		return gate.CommandResult{ExitCode: 1}, nil
	}
	f.e = New(f.deps)
	if err := f.e.checkRebuild(f.ctx); err != nil || f.e.skippedHead != f.base {
		t.Fatal("older head was not recorded", err)
	}
	head := commitOnMain(f, "core/merged.go", "package merged\n")
	if err := f.e.checkRebuild(f.ctx); err != nil || f.e.building == nil || f.e.buildTried != head || f.e.skippedHead != "" {
		t.Fatal("new build attempt did not clear skipped head", err)
	}
	awaitBuild(t, f.e.building)
	if err := f.e.collectBuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.moveMain(f.base)
	if err := f.e.checkRebuild(f.ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Count(f.log.String(), "rebuild skipped: head is not a descendant") != 2 {
		t.Fatal("older head was not judged against the new revision", f.log.String())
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
