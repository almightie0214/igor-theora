package gitops

import (
	"context"
	"strings"
	"testing"
)

func TestAdvanceBranchCreatesFastForwardsAndRefusesRewind(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	if _, ok, err := r.BranchHead(ctx, "release"); err != nil || ok {
		t.Fatalf("missing ref: ok=%v err=%v", ok, err)
	}
	put(t, dir, "file", "next\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-m", "next")
	next := gitTest(t, dir, "rev-parse", "HEAD")
	if _, err := r.AdvanceBranch(ctx, "release", next, ""); err != nil {
		t.Fatal(err)
	}
	got, ok, err := r.BranchHead(ctx, "release")
	if err != nil || !ok || got != next {
		t.Fatalf("created %s ok=%v err=%v", got, ok, err)
	}
	if _, err := r.AdvanceBranch(ctx, "release", base, next); err == nil {
		t.Fatal("accepted a rewind")
	}
	if got, _, err := r.BranchHead(ctx, "release"); err != nil || got != next {
		t.Fatalf("rewind moved the ref to %s: %v", got, err)
	}
	msg := gitTest(t, dir, "reflog", "show", "-1", "--format=%gs", "refs/heads/release")
	if strings.Contains(msg, "Fast-forward") {
		t.Fatalf("unborn ref used merge: %s", msg)
	}
}
