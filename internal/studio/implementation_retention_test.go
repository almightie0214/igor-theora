package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func TestImplementationConcurrentRetentionAndForeignPin(t *testing.T) {
	c, port := implementationFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make(chan ImplementationReference, 2)
	for range 2 {
		wg.Go(func() {
			r, err := CaptureImplementation(ctx, c, port)
			if err != nil {
				t.Error(err)
				return
			}
			results <- r
		})
	}
	wg.Wait()
	close(results)
	var ref ImplementationReference
	for r := range results {
		if ref.Object != "" && ref != r {
			t.Fatal("duplicate capture identity")
		}
		ref = r
	}
	if ref.Object == "" {
		t.Fatal("no retained capture")
	}
	bad := ref
	bad.Digest = sha256.Sum256([]byte("tampered"))
	if _, err := ReadImplementation(ctx, c.Worktree.GitRepository, bad); err == nil {
		t.Fatal("wrong digest accepted")
	}
	// A foreign value at the retention key is never overwritten or repaired.
	worktreeGit(t, c.Worktree.GitRepository, "update-ref", implementationRef(ref), c.Worktree.BaseCommit)
	if _, err := CaptureImplementation(ctx, c, port); err == nil {
		t.Fatal("foreign retention ref overwritten")
	}
	if got := strings.TrimSpace(worktreeGit(t, c.Worktree.GitRepository, "rev-parse", implementationRef(ref))); got != c.Worktree.BaseCommit {
		t.Fatal("foreign pin changed")
	}
	if _, err := ReadImplementation(ctx, c.Worktree.GitRepository, ref); err == nil {
		t.Fatal("foreign pin read accepted")
	}
}

func TestImplementationSHA256Repository(t *testing.T) {
	t.Setenv("GIT_DEFAULT_HASH", "sha256")
	c, port := implementationFixture(t)
	ctx := context.Background()
	ref, err := CaptureImplementation(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Commit) != 64 || len(ref.Object) != 64 {
		t.Fatal("fixture did not exercise SHA-256 objects")
	}
	if _, err := ReadImplementation(ctx, c.Worktree.GitRepository, ref); err != nil {
		t.Fatal(err)
	}
}

func TestImplementationInterruptedBeforePinCanRetry(t *testing.T) {
	c, port := implementationFixture(t)
	ctx := context.Background()
	r, err := CaptureImplementation(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an object write followed by interruption before the retention ref.
	worktreeGit(t, c.Worktree.GitRepository, "update-ref", "-d", implementationRef(r), r.Object)
	if _, err = ReadImplementation(ctx, c.Worktree.GitRepository, r); err == nil {
		t.Fatal("unretained evidence accepted")
	}
	again, err := CaptureImplementation(ctx, c, port)
	if err != nil || r != again {
		t.Fatal("interrupted retention not retryable", err)
	}
}

func TestImplementationRejectsGitlinksAndReplacementObjects(t *testing.T) {
	t.Run("gitlink", func(t *testing.T) {
		c, port := implementationFixture(t)
		worktreeGit(t, c.Worktree.Path, "update-index", "--add", "--cacheinfo", "160000,"+c.Worktree.BaseCommit+",nested")
		worktreeGit(t, c.Worktree.Path, "-c", "core.hooksPath=", "-c", "user.name=test", "-c", "user.email=test@localhost", "commit", "-qm", "gitlink")
		c.Commit = strings.TrimSpace(worktreeGit(t, c.Worktree.Path, "rev-parse", "HEAD"))
		if _, err := CaptureImplementation(context.Background(), c, port); err == nil {
			t.Fatal("external submodule retention promised")
		}
	})
	t.Run("replacement", func(t *testing.T) {
		c, port := implementationFixture(t)
		ctx := context.Background()
		r, err := CaptureImplementation(ctx, c, port)
		if err != nil {
			t.Fatal(err)
		}
		before, err := ReadImplementation(ctx, c.Worktree.GitRepository, r)
		if err != nil {
			t.Fatal(err)
		}
		worktreeGit(t, c.Worktree.GitRepository, "replace", c.Commit, c.Worktree.BaseCommit)
		after, err := ReadImplementation(ctx, c.Worktree.GitRepository, r)
		if err != nil || after != before {
			t.Fatal("replacement rewrote immutable evidence", err)
		}
		raw, _ := json.Marshal(after)
		if sha256.Sum256(raw) != r.Digest {
			t.Fatal("digest changed")
		}
	})
}
