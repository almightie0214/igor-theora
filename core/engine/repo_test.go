package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestBindSharesRepository(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, []graph.Task{{ID: "t1"}}, nil)
	f.gitCmd("checkout", "-q", "-b", "task")
	f.gitCmd("-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-q", "--allow-empty", "-m", "task")
	taskHead := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "-q", "main")
	if taskHead == f.base {
		t.Fatal("task branch must have its own commit")
	}
	handles := make(map[string]Git)
	heads := map[string]string{"main": f.base, "task": taskHead}
	for _, branch := range []string{"main", "task"} {
		repo, err := f.git.Bind(f.ctx, branch)
		if err != nil {
			t.Fatal(err)
		}
		handles[branch] = repo
		if head, err := repo.Head(f.ctx); err != nil || head != heads[branch] {
			t.Fatalf("%s head = %q, %v; want %q", branch, head, err, heads[branch])
		}
	}
	if head, err := f.git.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("original head = %q, %v; want %q", head, err, f.base)
	}
	release := holdFixtureWriter(t, f)
	for _, branch := range []string{"main", "task"} {
		ctx, cancel := context.WithTimeout(f.ctx, 250*time.Millisecond)
		_, err := handles[branch].Head(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s reader bypassed writer: %v", branch, err)
		}
	}
	release()
	for branch, repo := range handles {
		if head, err := repo.Head(f.ctx); err != nil || head != heads[branch] {
			t.Fatalf("%s head after writer = %q, %v; want %q", branch, head, err, heads[branch])
		}
	}
}

func TestBindRejectsUnknownBranch(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	for _, branch := range []string{"missing", "bad..branch"} {
		if repo, err := f.git.Bind(f.ctx, branch); err == nil || repo != nil {
			t.Fatalf("%s branch = %v, %v; want error", branch, repo, err)
		}
	}
	f.gitCmd("branch", "missing", "main")
	repo, err := f.git.Bind(f.ctx, "missing")
	if err != nil {
		t.Fatal(err)
	}
	if head, err := repo.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("new branch head = %q, %v; want %q", head, err, f.base)
	}
}

// The real clean filter keeps a writing Git process inside Repo.Local while
// readers try the engine's branch copy and fixture entry point.
func holdFixtureWriter(t *testing.T, f *fixture) func() {
	marker := filepath.Join(t.TempDir(), "started")
	proceed := filepath.Join(t.TempDir(), "continue")
	args := childArgs("git-block", marker, proceed)
	for i := range args {
		args[i] = "'" + strings.ReplaceAll(filepath.ToSlash(args[i]), "'", "'\\''") + "'"
	}
	f.gitCmd("config", "filter.block.clean", strings.Join(args, " "))
	f.write(".gitattributes", "blocked.txt filter=block\n")
	f.write("blocked.txt", "writer\n")
	done := make(chan error, 1)
	go func() { _, err := f.git.Local(f.ctx, f.dir, "add", "blocked.txt"); done <- err }()
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		if err := os.WriteFile(proceed, []byte("go"), 0600); err != nil {
			t.Error(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(30 * time.Second):
			t.Error("writing Git did not finish")
		}
	}
	t.Cleanup(release)
	if err := waitGitMarker(marker); err != nil {
		t.Fatal(err)
	}
	return release
}

func waitGitMarker(path string) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		select {
		case <-ticker.C:
		case <-deadline.C:
			return fmt.Errorf("Git marker wait timed out")
		}
	}
}

func blockGitFilter(marker, proceed string) error {
	if err := os.WriteFile(marker, []byte("started"), 0600); err != nil {
		return err
	}
	if err := waitGitMarker(proceed); err != nil {
		return err
	}
	_, err := io.Copy(os.Stdout, os.Stdin)
	return err
}

func TestEngineWrapperSharesRepoLock(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.e = New(Deps{Git: &countedBuildGit{Git: &pushGit{Git: f.git}}, ProjectPath: t.TempDir(), Branch: "main"})
	repo, err := f.e.repo(f.ctx, "fixture/main")
	if err == nil {
		t.Fatal("missing branch accepted")
	}
	f.gitCmd("branch", "fixture/main", "main")
	repo, err = f.e.repo(f.ctx, "fixture/main")
	if err != nil {
		t.Fatal(err)
	}
	release := holdFixtureWriter(t, f)
	ctx, cancel := context.WithTimeout(f.ctx, 250*time.Millisecond)
	defer cancel()
	if _, err := repo.Head(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("branch reader bypassed writer: %v", err)
	}
	release()
	if head, err := repo.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("reader after writer: %s, %v", head, err)
	}
}

func TestFixtureGitUsesEngineRepo(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	if _, err := f.e.repo(f.ctx, "main"); err != nil {
		t.Fatal(err)
	}
	release := holdFixtureWriter(t, f)
	started, done := make(chan struct{}), make(chan string, 1)
	go func() { close(started); done <- f.gitCmd("rev-parse", "HEAD") }()
	<-started
	select {
	case head := <-done:
		t.Fatalf("fixture reader bypassed writer: %s", head)
	case <-time.After(250 * time.Millisecond):
	}
	release()
	select {
	case head := <-done:
		if head != f.base {
			t.Fatal(head)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("fixture reader did not finish after writer")
	}
}
