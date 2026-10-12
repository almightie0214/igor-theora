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

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestEngineReusesRepository(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1"}}, nil)
	f.gitCmd("checkout", "-q", "-b", "other")
	f.gitCmd("-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-q", "--allow-empty", "-m", "other")
	other := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "-q", "main")
	if other == f.base {
		t.Fatal("other branch must have its own commit")
	}
	mainRepo, err := f.e.repo(f.ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	opened := f.e.opened
	if opened == nil {
		t.Fatal("first call did not keep the opened repository")
	}
	otherRepo, err := f.e.repo(f.ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if f.e.opened != opened {
		t.Fatal("second call replaced the opened repository")
	}
	if head, err := mainRepo.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("main head = %q, %v; want %q", head, err, f.base)
	}
	if head, err := otherRepo.Head(f.ctx); err != nil || head != other {
		t.Fatalf("other head = %q, %v; want %q", head, err, other)
	}
	if repo, err := f.e.repo(f.ctx, "missing"); err == nil || repo != nil {
		t.Fatalf("missing branch = %v, %v; want error", repo, err)
	}
	if f.e.opened != opened {
		t.Fatal("missing branch dropped the opened repository")
	}
	if head, err := opened.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("opened head = %q, %v; want %q", head, err, f.base)
	}
}

func TestEngineUsesDepsRepository(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1"}}, nil)
	f.gitCmd("checkout", "-q", "-b", "other")
	f.gitCmd("-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-q", "--allow-empty", "-m", "other")
	other := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "-q", "main")
	if other == f.base {
		t.Fatal("other branch must have its own commit")
	}
	heads := map[string]string{"main": f.base, "other": other}

	// A *gitops.Repo in Deps.Git is used as is. ProjectPath points at a
	// directory that is not a repository, so an Open here would fail.
	direct := New(Deps{Git: f.git, ProjectPath: t.TempDir(), Branch: "main"})
	checkBranchHeads(t, f, direct, heads)
	if direct.opened != f.git {
		t.Fatalf("direct: opened = %p, want Deps.Git %p", direct.opened, f.git)
	}
	if head, err := f.git.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("Deps.Git head = %q, %v; want %q", head, err, f.base)
	}

	// A wrapper exposes the original Repo, including its shared lock.
	wrapped := New(Deps{Git: &pushGit{Git: f.git}, ProjectPath: f.dir, Branch: "main"})
	checkBranchHeads(t, f, wrapped, heads)
	if wrapped.opened != f.git {
		t.Fatalf("wrapped: opened = %p, want the original repository %p", wrapped.opened, f.git)
	}
	if head, err := wrapped.opened.Head(f.ctx); err != nil || head != f.base {
		t.Fatalf("wrapped opened head = %q, %v; want %q", head, err, f.base)
	}
}

// checkBranchHeads calls e.repo for each branch and checks that the returned
// repository's Head is that branch's commit and that opened stays the same.
func checkBranchHeads(t *testing.T, f *fixture, e *Engine, heads map[string]string) {
	var first *gitops.Repo
	for i, branch := range []string{"other", "main"} {
		repo, err := e.repo(f.ctx, branch)
		if err != nil {
			t.Fatalf("%s: %v", branch, err)
		}
		if i == 0 {
			first = e.opened
		} else if e.opened != first {
			t.Fatalf("%s: opened changed between calls", branch)
		}
		if head, err := repo.Head(f.ctx); err != nil || head != heads[branch] {
			t.Fatalf("%s head = %q, %v; want %q", branch, head, err, heads[branch])
		}
	}
}

func TestEngineRepositoryOpenFailureIsNotKept(t *testing.T) {
	t.Parallel()
	e := &Engine{deps: Deps{ProjectPath: t.TempDir(), Branch: "main"}}
	for i := 0; i < 2; i++ {
		if repo, err := e.repo(t.Context(), "main"); err == nil || repo != nil {
			t.Fatalf("call %d = %v, %v; want open error", i, repo, err)
		}
		if e.opened != nil {
			t.Fatalf("call %d kept a failed open", i)
		}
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
		case <-time.After(10 * time.Second):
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
	deadline := time.NewTimer(10 * time.Second)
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
	f := newFixture(t, oneTask(), nil)
	f.e = New(Deps{Git: &countedBuildGit{Git: &pushGit{Git: f.git}}, ProjectPath: t.TempDir(), Branch: "main"})
	repo, err := f.e.repo(f.ctx, "fixture/main")
	if err == nil {
		t.Fatal("missing branch accepted")
	}
	f.gitCmd("branch", "fixture/main", "main")
	repo, err = f.e.repo(f.ctx, "fixture/main")
	if err != nil || f.e.opened != f.git {
		t.Fatalf("wrapper repository: %p, %v", f.e.opened, err)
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
	f := newFixture(t, oneTask(), nil)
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
	case <-time.After(10 * time.Second):
		t.Fatal("fixture reader did not finish after writer")
	}
}
