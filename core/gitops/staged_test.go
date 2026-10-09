package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStagedDataDoesNotFollowLinks(t *testing.T) {
	ctx := context.Background()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	outside := filepath.Join(t.TempDir(), "outside.md")
	put(t, filepath.Dir(outside), filepath.Base(outside), "<<<<<<< a\none\n=======\ntwo\n>>>>>>> b\n")
	gitTest(t, path, "config", "core.symlinks", "false")
	for name, target := range map[string]string{"dangling": "missing-target", "external": outside} {
		link := filepath.Join(path, name)
		if err := os.Symlink(target, link); err != nil {
			put(t, path, name, target)
		}
		oid, err := r.run(ctx, path, strings.NewReader(target), nil, "hash-object", "-w", "--stdin")
		if err != nil {
			t.Fatal(err)
		}
		gitTest(t, path, "update-index", "--add", "--cacheinfo", "120000", strings.TrimSpace(string(oid)), name)
		data, err := r.StagedData(ctx, path, name)
		if err != nil || string(data) != target {
			t.Fatalf("%s: %q %v", name, data, err)
		}
	}
	gitTest(t, path, "update-index", "--add", "--cacheinfo", "160000", base, "nested")
	if data, err := r.StagedData(ctx, path, "nested"); err != nil || len(data) != 0 {
		t.Fatalf("gitlink: %s %v", data, err)
	}
	if _, err := r.StagedData(ctx, path, "absent"); err == nil {
		t.Fatal("missing index entry accepted")
	}
	if _, err := r.StagedData(ctx, dir, "file"); err == nil {
		t.Fatal("unowned tree accepted")
	}
	put(t, path, "regular", "staged content\n")
	gitTest(t, path, "add", "regular")
	put(t, path, "regular", "different worktree content\n")
	data, err := r.StagedData(ctx, path, "regular")
	if err != nil || string(data) != "staged content\n" {
		t.Fatalf("staged data: %q %v", data, err)
	}
	large := strings.Repeat("line\n", 140000)
	put(t, path, "large", large)
	gitTest(t, path, "add", "large")
	data, err = r.StagedData(ctx, path, "large")
	if err != nil || string(data) != large {
		t.Fatalf("large blob: %d %v", len(data), err)
	}
}

func TestDropStagedFileRestoresOnlySelectedPaths(t *testing.T) {
	ctx := context.Background()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "markers\n")
	put(t, path, "new", "markers\n")
	put(t, path, "keep", "keep\n")
	if _, err := r.StageFiles(ctx, path); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"file", "new"} {
		if err := r.DropStagedFile(ctx, path, file); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(path, "file"))
	if err != nil || string(data) != "base\n" {
		t.Fatalf("tracked file: %s %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(path, "new")); !os.IsNotExist(err) {
		t.Fatalf("new file: %v", err)
	}
	if got := gitTest(t, path, "diff", "--cached", "--name-only"); got != "keep" {
		t.Fatal(got)
	}
	if err := r.DropStagedFile(ctx, dir, "file"); err == nil {
		t.Fatal("unowned tree accepted")
	}
}
