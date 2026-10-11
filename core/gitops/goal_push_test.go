package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func goalPushRepo(t *testing.T) (*Repo, string, string, string) {
	r, dir, base := repository(t)
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "remote", "add", "publish", remote)
	if _, err := r.CreateGoalBranch(context.Background(), "goal/g1", base); err != nil {
		t.Fatal(err)
	}
	return r, dir, base, remote
}

func TestGoalBranchHeadWaitsForRegistry(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"original", "copy"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _, base, _ := goalPushRepo(t)
			reader := r
			if name == "copy" {
				var err error
				reader, err = r.WithBranch(context.Background(), "goal/g1")
				if err != nil {
					t.Fatal(err)
				}
			}
			unlock, err := r.refs.lock.Lock(context.Background(), true)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				head, err := reader.Head(context.Background())
				if err == nil && head != base {
					err = fmt.Errorf("head %s, want %s", head, base)
				}
				done <- err
			}()
			select {
			case err := <-done:
				unlock()
				t.Fatalf("Head ran while the registry was held: %v", err)
			case <-time.After(2 * time.Second):
			}
			unlock()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(60 * time.Second):
				t.Fatal("Head did not finish after the registry was released")
			}
		})
	}
}

func goalConfig(t *testing.T, dir string) (os.FileInfo, string) {
	config := filepath.Join(dir, ".git", "config")
	info, err := os.Stat(config)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	return info, string(data)
}

func assertGoalConfig(t *testing.T, dir string, before os.FileInfo, data string) {
	after, got := goalConfig(t, dir)
	if got != data || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("publication rewrote config: %v %v", before.ModTime(), after.ModTime())
	}
}

func TestGoalBranchPublicationOutsideRegistry(t *testing.T) {
	t.Parallel()
	r, _, base, remote := goalPushRepo(t)
	copy, err := r.WithBranch(context.Background(), "goal/g1")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	unlock, err := r.refs.lock.Lock(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	go func() { done <- copy.Push(ctx, "publish", "goal/g1") }()
	// Both network publication and completion must proceed with this lock held.
	select {
	case err := <-done:
		unlock()
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		unlock()
		cancel()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			t.Fatal("push did not finish after registry release")
		}
		t.Fatal("publication waited for the registry")
	}
	if gitTest(t, remote, "rev-parse", "refs/heads/goal/g1") != base {
		t.Fatal("publication did not reach the Goal branch")
	}
}

func TestGoalBranchSecondPushLeavesConfig(t *testing.T) {
	t.Parallel()
	for _, configured := range []bool{false, true} {
		t.Run(fmt.Sprint(configured), func(t *testing.T) {
			t.Parallel()
			r, dir, base, remote := goalPushRepo(t)
			ctx := context.Background()
			if configured {
				gitTest(t, dir, "push", "publish", "main")
				gitTest(t, dir, "branch", "--set-upstream-to=publish/main", "goal/g1")
			}
			config := filepath.Join(dir, ".git", "config")
			at := time.Unix(1000000000, 0)
			if err := os.Chtimes(config, at, at); err != nil {
				t.Fatal(err)
			}
			before, data := goalConfig(t, dir)
			if err := r.Push(ctx, "publish", "goal/g1"); err != nil {
				t.Fatal(err)
			}
			assertGoalConfig(t, dir, before, data)
			next := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "next goal task")
			if err := r.CasBranch(ctx, "goal/g1", next, base); err != nil {
				t.Fatal(err)
			}
			if err := r.Push(ctx, "publish", "goal/g1"); err != nil {
				t.Fatal(err)
			}
			assertGoalConfig(t, dir, before, data)
			if gitTest(t, remote, "rev-parse", "refs/heads/goal/g1") != next || gitTest(t, dir, "rev-parse", "main") != base {
				t.Fatal("second task was not published exclusively to the Goal branch")
			}
		})
	}
}

func TestGoalBranchLocalUpstream(t *testing.T) {
	t.Parallel()
	r, dir, base, _ := goalPushRepo(t)
	before, data := goalConfig(t, dir)
	if err := r.Push(context.Background(), ".", "goal/g1"); err != nil {
		t.Fatal(err)
	}
	assertGoalConfig(t, dir, before, data)
	if gitTest(t, dir, "rev-parse", "goal/g1") != base {
		t.Fatal("local publication changed the Goal head")
	}
	if remote, ok, err := r.Upstream(context.Background(), "goal/g1"); err != nil || ok || remote != "" {
		t.Fatalf("local push recorded upstream: %s %v %v", remote, ok, err)
	}
}

func TestGoalBranchPushErrors(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"missing ref", "rejected"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			r, dir, base, remote := goalPushRepo(t)
			branch := "goal/g1"
			if fault == "missing ref" {
				branch = "goal/absent"
			} else {
				next := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "remote task")
				if err := r.PushCommit(context.Background(), "publish", next, branch); err != nil {
					t.Fatal(err)
				}
				gitTest(t, remote, "config", "receive.denyNonFastForwards", "true")
			}
			before, data := goalConfig(t, dir)
			err := r.Push(context.Background(), "publish", branch)
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() == 0 {
				t.Fatalf("push error did not retain the Git exit: %v", err)
			}
			assertGoalConfig(t, dir, before, data)
			if gitTest(t, dir, "rev-parse", "main") != base || gitTest(t, dir, "rev-parse", "goal/g1") != base {
				t.Fatal("failed push changed a local branch")
			}
		})
	}
}

func TestGoalBranchPushInvalidInput(t *testing.T) {
	t.Parallel()
	r, dir, _, remote := goalPushRepo(t)
	before, data := goalConfig(t, dir)
	for _, input := range [][2]string{{"", "goal/g1"}, {"publish", "-goal/g1"}, {"publish", "+goal/g1"}, {"publish", "goal/bad..name"}, {"publish", ""}} {
		if err := r.Push(context.Background(), input[0], input[1]); err == nil {
			t.Fatalf("accepted invalid push input %q", input)
		}
	}
	assertGoalConfig(t, dir, before, data)
	if refs := gitTest(t, remote, "for-each-ref", "--format=%(refname)"); refs != "" {
		t.Fatalf("invalid input published refs: %s", refs)
	}
}

func TestGoalBranchPushWithHeadReads(t *testing.T) {
	t.Parallel()
	r, dir, base, remote := goalPushRepo(t)
	copy, err := r.WithBranch(context.Background(), "goal/g1")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(60 * time.Second):
			t.Fatal("Head reader did not finish")
		}
	}()
	go func() {
		for {
			select {
			case <-ctx.Done():
				done <- nil
				return
			default:
			}
			head, err := r.Head(context.Background())
			if err != nil || head != base {
				done <- fmt.Errorf("concurrent Head: %s %v", head, err)
				return
			}
		}
	}()
	next := base
	for i := 0; i < 20; i++ {
		next = gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", next, "-m", fmt.Sprintf("goal task %d", i))
		gitTest(t, dir, "update-ref", "refs/heads/goal/g1", next)
		if err := copy.Push(ctx, "publish", "goal/g1"); err != nil {
			t.Fatal(err)
		}
	}
	if gitTest(t, remote, "rev-parse", "refs/heads/goal/g1") != next {
		t.Fatal("last Task was not pushed")
	}
}
