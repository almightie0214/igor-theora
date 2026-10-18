package gitops

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestGitConcurrentReadersAndWriters(t *testing.T) {
	r, dir, base := repository(t)
	gitTest(t, dir, "config", "user.name", "Test")
	gitTest(t, dir, "config", "user.email", "test@local")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	const workers, iterations = 4, 10
	start, done := make(chan struct{}), make(chan error, workers)
	trees := t.TempDir()
	for worker := 0; worker < workers; worker++ {
		go func(worker int) {
			<-start
			for i := 0; i < iterations; i++ {
				if err := stressGit(ctx, r, dir, trees, base, worker, i); err != nil {
					done <- fmt.Errorf("worker %d iteration %d: %w", worker, i, err)
					return
				}
			}
			done <- nil
		}(worker)
	}
	close(start)
	for worker := 0; worker < workers; worker++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if head, err := r.Head(ctx); err != nil || head == base {
		t.Fatal("commits did not reach main", head, err)
	}
	for worker := 0; worker < 4; worker++ {
		want := []string{"value8\n", "value9\n", "value6\n", "value7\n"}[worker]
		out, err := r.Local(ctx, dir, "config", "--get", fmt.Sprintf("stress.key%d", worker))
		if err != nil || out != want {
			t.Fatal("config writes lost", out, err)
		}
	}
	if !t.Failed() {
		t.Log("220 concurrent local Git commands completed with zero errors")
	}
}

func stressGit(ctx context.Context, r *Repo, dir, trees, base string, worker, i int) error {
	var commands [][]string
	switch worker {
	case 0:
		tree, branch := filepath.Join(trees, "tree"), "stress-tree"
		commands = [][]string{{"worktree", "add", "-b", branch, tree, base}, {"worktree", "remove", "--force", tree}, {"branch", "-D", branch}}
	case 1:
		commands = [][]string{{"commit", "--allow-empty", "-m", fmt.Sprintf("stress %d", i)}}
	case 2:
		commands = [][]string{{"update-ref", "refs/heads/stress-ref", base}}
	case 3:
		commands = [][]string{{"config", fmt.Sprintf("stress.key%d", i%4), fmt.Sprintf("value%d", i)}}
	}
	// Keep readers interleaved with writers even with only four workers.
	commands = append(commands, []string{"rev-parse", "HEAD"}, []string{"show", "--format=%H", "HEAD"}, []string{"log", "-1", "--format=%H"}, []string{"diff", base, "HEAD"})
	for _, args := range commands {
		if _, err := r.Local(ctx, dir, args...); err != nil {
			return err
		}
	}
	return nil
}
