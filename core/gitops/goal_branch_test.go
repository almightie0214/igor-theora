package gitops

import (
	"context"
	"testing"
)

func TestGitCreateGoalBranch(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	head, err := r.CreateGoalBranch(ctx, "goal/g1", base)
	if err != nil || head != base {
		t.Fatalf("create: %v %s", err, head)
	}
	if got := gitTest(t, dir, "rev-parse", "refs/heads/goal/g1"); got != base {
		t.Fatalf("ref %s, want %s", got, base)
	}
	put(t, dir, "file", "next\n")
	gitTest(t, dir, "add", "file")
	gitTest(t, dir, "commit", "-m", "next")
	next := gitTest(t, dir, "rev-parse", "HEAD")
	again, err := r.CreateGoalBranch(ctx, "goal/g1", next)
	if err != nil || again != base || gitTest(t, dir, "rev-parse", "refs/heads/goal/g1") != base {
		t.Fatalf("existing branch changed: %s %v", again, err)
	}
	if _, err := r.CreateGoalBranch(ctx, "theora/g1", base); err == nil {
		t.Fatal("accepted task ref")
	}
	if got := gitTest(t, dir, "for-each-ref", "--format=%(refname)", "refs/heads/theora/g1"); got != "" {
		t.Fatalf("task ref created: %s", got)
	}
}
