package gitops

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestFirstParents(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "right.txt", "right\n")
	right := capture(t, r, path, 1)
	put(t, dir, "left.txt", "left\n")
	gitTest(t, dir, "add", "left.txt")
	gitTest(t, dir, "commit", "-m", "Left")
	left := gitTest(t, dir, "rev-parse", "HEAD")
	integration, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	merged, err := r.Merge(context.Background(), integration, left, right)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.FirstParents(context.Background(), merged)
	if err != nil || !slices.Equal(got, []string{merged, left, base}) {
		t.Fatal(got, err)
	}
	// The API must not use the UI log's 50-entry cutoff.
	tree := gitTest(t, dir, "rev-parse", merged+"^{tree}")
	head := merged
	for i := 0; i < 65; i++ {
		head = gitTest(t, dir, "commit-tree", tree, "-p", head, "-m", "Design change")
	}
	deep, err := r.FirstParents(context.Background(), head)
	if err != nil || len(deep) != 68 || !slices.Equal(deep[65:], got) {
		t.Fatal(deep, err)
	}
	for _, bad := range []string{"--all", "HEAD", strings.Repeat("0", 40)} {
		if _, err := r.FirstParents(context.Background(), bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.FirstParents(ctx, merged); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
