package gitops

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// halfEntry writes what git worktree add has written to .git/worktrees/<name>
// when another Git process reads the list: gitdir, and commondir created but
// still empty.
func halfEntry(t *testing.T, dir string) string {
	entry := filepath.Join(dir, ".git", "worktrees", "half")
	if err := os.MkdirAll(entry, 0700); err != nil {
		t.Fatal(err)
	}
	gitdir := filepath.Join(dir, ".theora", "worktrees", "half", ".git")
	put(t, entry, "gitdir", filepath.ToSlash(gitdir)+"\n")
	put(t, entry, "commondir", "")
	return entry
}

// The half-written entry is what made a concurrent add exit 128 ("failed to
// read .git/worktrees/<name>/commondir").
func TestWorktreeAddFailsOnHalfEntry(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	halfEntry(t, dir)
	path := filepath.Join(dir, ".theora", "worktrees", "g--t--a1")
	if err := r.AddWorktree(context.Background(), path, "theora/g/t/a1", base); err == nil {
		t.Fatal("add succeeded beside a half-written worktree entry")
	}
}

// While another worktree command holds the registry of a repository (here:
// the test, with a half-written entry on disk), AddWorktree through a Repo
// opened separately on the same path waits, and then succeeds.
func TestWorktreeAddWaitsForRegistry(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	other, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	held, _ := treeLocks.LoadOrStore(r.path, new(sync.Mutex))
	held.(*sync.Mutex).Lock()
	unlock := held.(*sync.Mutex).Unlock
	entry := halfEntry(t, dir)
	done := make(chan error, 1)
	go func() {
		path := filepath.Join(dir, ".theora", "worktrees", "g--t--a1")
		done <- other.AddWorktree(context.Background(), path, "theora/g/t/a1", base)
	}()
	select {
	case err := <-done:
		unlock()
		t.Fatalf("add ran while the registry was held: %v", err)
	case <-time.After(2 * time.Second):
	}
	if err := os.RemoveAll(entry); err != nil {
		unlock()
		t.Fatal(err)
	}
	unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("add did not finish after the registry was released")
	}
}
