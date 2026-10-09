package gitops

import (
	"context"
	"reflect"
	"testing"
)

func TestSyncReads(t *testing.T) {
	ctx := context.Background()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "candidate\n")
	candidate := capture(t, r, path, 1)
	put(t, dir, "file", "upstream\n")
	gitTest(t, dir, "add", "file")
	gitTest(t, dir, "commit", "-qm", "Upstream")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	if _, err := r.MergeHead(ctx, path, head); err != nil {
		t.Fatal(err)
	}
	files, err := r.ConflictFiles(ctx, path)
	if err != nil || !reflect.DeepEqual(files, []string{"file"}) {
		t.Fatalf("files: %v %v", files, err)
	}
	put(t, path, "file", "combined\n")
	merged := capture(t, r, path, 2)
	parents, err := r.CommitParents(ctx, merged)
	if err != nil || !reflect.DeepEqual(parents, []string{candidate, head}) {
		t.Fatalf("parents: %v %v", parents, err)
	}
	if _, err := r.CommitParents(ctx, "invalid"); err == nil {
		t.Fatal("invalid commit accepted")
	}
	if _, err := r.ConflictFiles(ctx, dir); err == nil {
		t.Fatal("non-owned tree accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.CommitParents(canceled, merged); err == nil {
		t.Fatal("canceled read succeeded")
	}
}
