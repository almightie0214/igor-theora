package gitops

import (
	"context"
	"reflect"
	"testing"
)

func TestBaseTreeFiles(t *testing.T) {
	r, dir, base := repository(t)
	put(t, dir, "nested/a b.go", "package a\nfunc value() int { return 1 }\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "Add source")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	put(t, dir, "nested/a b.go", "worktree change")
	put(t, dir, "untracked.go", "package bad")
	names, err := r.BaseTreeFiles(context.Background(), head)
	if err != nil || !reflect.DeepEqual(names, []string{".gitignore", "file", "nested/a b.go"}) {
		t.Fatalf("tree=%v err=%v", names, err)
	}
	data, err := r.FileAt(context.Background(), head, "nested/a b.go")
	if err != nil || string(data) != "package a\nfunc value() int { return 1 }\n" {
		t.Fatalf("blob=%q err=%v", data, err)
	}
	names, err = r.BaseTreeFiles(context.Background(), base)
	if err != nil || !reflect.DeepEqual(names, []string{".gitignore", "file"}) {
		t.Fatalf("base=%v err=%v", names, err)
	}
	if _, err = r.BaseTreeFiles(context.Background(), "HEAD"); err == nil {
		t.Fatal("accepted non-object ID")
	}
}
