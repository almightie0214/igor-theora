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
	f.write(path, body)
	f.gitCmd("add", path)
	f.gitCmd("commit", "-qm", path)
	return f.gitCmd("rev-parse", "HEAD")
}

func TestE2ERebuildSkipsOlderHead(t *testing.T) {
	t.Parallel()
	t.Run("release", func(t *testing.T) {
		t.Parallel()
		f := newGitFixture(t, oneTask(), nil)
		newer := commitOnMain(f, "docs/note.md", "note\n")
		f.gitCmd("branch", "release", f.base)
		f.deps.Revision = func() string { return newer }
		f.gitCmd("reset", "--hard", f.base)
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
		f := newGitFixture(t, oneTask(), nil)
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

func TestRebuildWritesRevisionFile(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		f := newGitFixture(t, oneTask(), nil)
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
		f := newGitFixture(t, oneTask(), nil)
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
	f := newGitFixture(t, oneTask(), nil)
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
