package gitops

import (
	"context"
	"testing"
)

func TestCheckRefRemembersValidNames(t *testing.T) {
	r, dir, _ := repository(t)
	ctx := context.Background()
	if !r.refs.valid["main"] {
		t.Fatalf("Open did not remember main: %v", r.refs.valid)
	}
	if err := r.checkRef(ctx, "theora/g/t/a1"); err != nil {
		t.Fatal(err)
	}
	if !r.refs.valid["theora/g/t/a1"] {
		t.Fatalf("valid name not remembered: %v", r.refs.valid)
	}
	for i := 0; i < 2; i++ {
		if err := r.checkRef(ctx, "bad..name"); err == nil {
			t.Fatalf("check %d accepted bad..name", i)
		}
		if _, ok := r.refs.valid["bad..name"]; ok {
			t.Fatalf("invalid name remembered: %v", r.refs.valid)
		}
	}
	gitTest(t, dir, "branch", "other")
	copied, err := r.WithBranch(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if copied.refs != r.refs {
		t.Fatal("WithBranch copy does not share refs")
	}
	if !r.refs.valid["other"] {
		t.Fatalf("WithBranch name not remembered in shared refs: %v", r.refs.valid)
	}
}

func TestWithBranch(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	put(t, dir, "file", "other\n")
	gitTest(t, dir, "checkout", "-q", "-b", "other")
	gitTest(t, dir, "commit", "-qam", "other")
	other := gitTest(t, dir, "rev-parse", "HEAD")
	copied, err := r.WithBranch(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if copied == r || copied.path != r.path || copied.branch != "other" {
		t.Fatalf("copy = %+v, original = %+v", copied, r)
	}
	if head, err := copied.Head(ctx); err != nil || head != other {
		t.Fatalf("copy head = %q, %v; want %q", head, err, other)
	}
	if head, err := r.Head(ctx); err != nil || head != base || r.branch != "main" {
		t.Fatalf("original head = %q (%s), %v; want %q on main", head, r.branch, err, base)
	}
	checkWithBranchErrors(t, r, dir)
}

// checkWithBranchErrors expects the same errors as Open for a missing branch
// and an invalid name, leaving the original Repo on its branch.
func checkWithBranchErrors(t *testing.T, r *Repo, dir string) {
	ctx := context.Background()
	for _, branch := range []string{"missing", "bad..name"} {
		got, err := r.WithBranch(ctx, branch)
		if err == nil || got != nil {
			t.Fatalf("WithBranch(%q) = %v, %v; want error", branch, got, err)
		}
		_, openErr := Open(ctx, dir, branch)
		if openErr == nil || openErr.Error() != err.Error() {
			t.Fatalf("WithBranch(%q) error %q differs from Open error %v", branch, err, openErr)
		}
	}
	if r.branch != "main" {
		t.Fatalf("original branch changed to %q", r.branch)
	}
}
