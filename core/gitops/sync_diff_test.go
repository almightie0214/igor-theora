package gitops

import (
	"context"
	"strings"
	"testing"
)

func TestSyncDiffShowsSelectedSideAndOutsideChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, dir, base := repository(t)
	tree := taskTree(t, r, dir, base)
	put(t, tree, "file", "Goal side\n")
	goal := capture(t, r, tree, 1)
	put(t, dir, "file", "main side\n")
	gitTest(t, dir, "add", "file")
	gitTest(t, dir, "commit", "-qm", "main changes")
	main := gitTest(t, dir, "rev-parse", "HEAD")
	files, err := r.MergeHead(ctx, tree, main)
	if err != nil || len(files) != 1 {
		t.Fatalf("merge %v %v", files, err)
	}
	put(t, tree, "file", "main side\n")
	put(t, tree, "outside.txt", "fix round outside\n")
	merged := capture(t, r, tree, 2)
	text, err := r.SyncDiff(ctx, goal, main, merged, files)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"## Conflict file file: " + goal + ".." + merged, "## Conflict file file: " + main + ".." + merged, "-Goal side", "+main side", "## Changes outside conflict files\noutside.txt", "+fix round outside"} {
		if !strings.Contains(text, part) {
			t.Fatalf("missing %q in %s", part, text)
		}
	}
	for _, ids := range [][3]string{{"bad", main, merged}, {goal, "bad", merged}, {goal, main, "bad"}} {
		if _, err := r.SyncDiff(ctx, ids[0], ids[1], ids[2], files); err == nil {
			t.Fatal("accepted invalid commit")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.SyncDiff(canceled, goal, main, merged, files); err == nil {
		t.Fatal("accepted canceled diff")
	}
}
