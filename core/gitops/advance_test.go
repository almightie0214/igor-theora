package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAdvanceBranchCreatesFastForwardsAndRefusesRewind(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "next\n")
	next := capture(t, r, path, 1)
	if _, err := r.CasRef(ctx, "refs/theora/main", base, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CasRef(ctx, "refs/theora/main", next, base); err != nil {
		t.Fatal(err)
	}
	if got, err := r.RefHead(ctx, "refs/theora/main"); err != nil || got != next {
		t.Fatal(got, err)
	}
	if _, err := r.AdvanceBranch(ctx, "main", next, base); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AdvanceBranch(ctx, "main", base, next); err == nil {
		t.Fatal("accepted rewind")
	}
	if got := gitTest(t, dir, "rev-parse", "HEAD"); got != next {
		t.Fatal(got)
	}
}

func TestCasRefRefusesBadRef(t *testing.T) {
	t.Parallel()
	r, _, base := repository(t)
	ctx := context.Background()
	for _, ref := range []string{"refs/heads/main", "refs/theora/..", "refs/theora/bad name", "refs/theora/", "refs/theora/x..y"} {
		if _, err := r.CasRef(ctx, ref, base, ""); err == nil {
			t.Fatalf("accepted %q", ref)
		}
	}
	ref := "refs/theora/main"
	if _, err := r.CasRef(ctx, ref, base, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CasRef(ctx, ref, base, ""); err == nil {
		t.Fatal("empty old overwrote ref")
	}
	if _, err := r.CasRef(ctx, ref, "bad", base); err == nil {
		t.Fatal("accepted bad commit")
	}
	if _, err := r.CasRef(ctx, ref, base, "bad"); err == nil {
		t.Fatal("accepted bad old")
	}
}

func TestCasRefNoDeref(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "next\n")
	next := capture(t, r, path, 1)
	ref := "refs/theora/main"
	gitTest(t, dir, "symbolic-ref", ref, "refs/heads/main")
	before := gitTest(t, dir, "status", "--porcelain")
	index, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.RefHead(ctx, ref); !errors.Is(err, ErrSymbolicTheoraRef) {
		t.Fatal(err)
	}
	if _, err := r.CasRef(ctx, ref, next, base); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "rev-parse", "refs/heads/main"); got != base {
		t.Fatal(got)
	}
	if got := gitTest(t, dir, "status", "--porcelain"); got != before {
		t.Fatal(got)
	}
	after, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil || string(after) != string(index) {
		t.Fatal("index changed", err)
	}
	if got, err := r.RefHead(ctx, ref); err != nil || got != next {
		t.Fatal(got, err)
	}
}

func TestAdvanceBranchSkipsUncheckedOutBranch(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "direct", "symbolic"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, dir, base := repository(t)
			ctx := context.Background()
			path := taskTree(t, r, dir, base)
			put(t, path, "file", "next\n")
			next := capture(t, r, path, 1)
			old := base
			switch mode {
			case "missing":
				old = ""
			case "direct":
				gitTest(t, dir, "branch", "release", base)
			case "symbolic":
				gitTest(t, dir, "symbolic-ref", "refs/heads/release", "refs/heads/main")
			}
			refs := gitTest(t, dir, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", "refs/heads/")
			status := gitTest(t, dir, "status", "--porcelain")
			if _, err := r.AdvanceBranch(ctx, "release", next, old); !errors.Is(err, ErrBranchNotCheckedOut) {
				t.Fatal(err)
			}
			if got := gitTest(t, dir, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", "refs/heads/"); got != refs {
				t.Fatal("refs changed", got)
			}
			if got := gitTest(t, dir, "status", "--porcelain"); got != status {
				t.Fatal("checkout changed", got)
			}
		})
	}
}
