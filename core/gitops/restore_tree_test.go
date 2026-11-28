package gitops

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRestoreTree(t *testing.T) {
	t.Parallel()
	t.Run("combined", checkRestoreCombined)
	t.Run("index-only", checkRestoreIndex)
	t.Run("committed", checkRestoreCommit)
	t.Run("boundaries", checkRestoreBoundaries)
	t.Run("shape", checkRestoreShape)
}

func checkRestoreCombined(t *testing.T) {
	r, dir, _ := repository(t)
	for _, name := range []string{"deleted", "rename"} {
		put(t, dir, name, name+"\n")
	}
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "source")
	source := gitTest(t, dir, "rev-parse", "HEAD")
	path := taskTree(t, r, dir, source)
	put(t, path, "file", "modified\n")
	if err := os.Remove(filepath.Join(path, "deleted")); err != nil {
		t.Fatal(err)
	}
	put(t, path, "sub/new", "untracked\n")
	put(t, path, "added", "staged\n")
	gitTest(t, path, "add", "added")
	gitTest(t, path, "mv", "rename", "renamed")
	put(t, path, "ignored", "keep\n")
	want := []string{"added", "deleted", "file", "rename", "renamed", "sub/new"}
	status := gitTest(t, path, "status", "--porcelain=v2", "--untracked-files=all")
	indexPath := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	before, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	checkTreeChanges(t, r, path, source, want)
	after, err := os.ReadFile(indexPath)
	if err != nil || !bytes.Equal(before, after) || gitTest(t, path, "status", "--porcelain=v2", "--untracked-files=all") != status {
		t.Fatal("TreeChanges altered index/worktree", err)
	}
	restoreAndCheck(t, r, path, source, want)
	for _, name := range []string{"added", "renamed", "sub/new"} {
		if _, err := os.Stat(filepath.Join(path, name)); !os.IsNotExist(err) {
			t.Fatal("new path remains", name, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(path, "ignored")); err != nil || string(got) != "keep\n" {
		t.Fatal("ignored file changed", string(got), err)
	}
}

func checkRestoreIndex(t *testing.T) {
	r, dir, source := repository(t)
	path := taskTree(t, r, dir, source)
	put(t, path, "file", "staged\n")
	gitTest(t, path, "add", "file")
	put(t, path, "file", "base\n")
	checkTreeChanges(t, r, path, source, []string{"file"})
	restoreAndCheck(t, r, path, source, []string{"file"})
	if diff := gitTest(t, path, "diff", "--cached", source); diff != "" {
		t.Fatal("index not restored", diff)
	}
}

func checkRestoreCommit(t *testing.T) {
	r, dir, source := repository(t)
	path := taskTree(t, r, dir, source)
	put(t, path, "file", "committed\n")
	capture(t, r, path, 1)
	checkTreeChanges(t, r, path, source, []string{"HEAD", "file"})
	restoreAndCheck(t, r, path, source, []string{"HEAD", "file"})
	if head := gitTest(t, dir, "rev-parse", "refs/heads/theora/G-1/T-1/a1"); head != source {
		t.Fatal("task branch not restored", head)
	}
	// A different commit with the same tree must still restore the branch.
	head := gitTest(t, path, "commit-tree", source+"^{tree}", "-p", source, "-m", "same tree")
	gitTest(t, path, "update-ref", "refs/heads/theora/G-1/T-1/a1", head, source)
	restoreAndCheck(t, r, path, source, []string{"HEAD"})
}

func checkRestoreBoundaries(t *testing.T) {
	r, dir, source := repository(t)
	path := taskTree(t, r, dir, source)
	checkTreeChanges(t, r, path, source, nil)
	restoreAndCheck(t, r, path, source, nil)
	detached := filepath.Join(dir, ".theora", "worktrees", "release")
	if err := r.AddWorktree(context.Background(), detached, "", source); err != nil {
		t.Fatal(err)
	}
	put(t, detached, "file", "review edit\n")
	checkTreeChanges(t, r, detached, source, []string{"file"})
	for _, denied := range []string{detached, dir} {
		if _, err := r.RestoreTree(context.Background(), denied, source); err == nil {
			t.Fatal("restored non-task worktree", denied)
		}
	}
	if got, err := os.ReadFile(filepath.Join(detached, "file")); err != nil || string(got) != "review edit\n" {
		t.Fatal("rejected restore changed worktree", string(got), err)
	}
	for _, invalid := range []string{"HEAD", "--bad", strings.Repeat("0", 40), gitTest(t, dir, "rev-parse", source+"^{tree}")} {
		if _, err := r.TreeChanges(context.Background(), path, invalid); err == nil {
			t.Fatal("TreeChanges accepted non-commit", invalid)
		}
		if _, err := r.RestoreTree(context.Background(), path, invalid); err == nil {
			t.Fatal("RestoreTree accepted non-commit", invalid)
		}
	}
	checkRestoreOwnership(t, r, dir, path, source)
}

func checkRestoreOwnership(t *testing.T, r *Repo, dir, path, source string) {
	put(t, path, "file", "keep\n")
	put(t, dir, ".theora/worktrees/G-1--T-1--a1.owner", "theora/G-1/T-2/a1")
	before := gitTest(t, path, "status", "--porcelain=v2")
	if _, err := r.RestoreTree(context.Background(), path, source); err == nil {
		t.Fatal("accepted mismatched owner")
	}
	if gitTest(t, path, "status", "--porcelain=v2") != before {
		t.Fatal("rejected ownership changed tree")
	}
}

func checkRestoreShape(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "untracked-directory", true: "committed-directory"}[committed], func(t *testing.T) {
			r, dir, source := repository(t)
			path := taskTree(t, r, dir, source)
			if err := os.Remove(filepath.Join(path, "file")); err != nil {
				t.Fatal(err)
			}
			put(t, path, "file/sub/new", "replacement\n")
			want := []string{"file", "file/sub/new"}
			if committed {
				capture(t, r, path, 1)
				want = append([]string{"HEAD"}, want...)
			}
			restoreAndCheck(t, r, path, source, want)
		})
	}
	// The reverse shape must restore the directory and its tracked children too.
	r, dir, _ := repository(t)
	put(t, dir, "folder/sub/file", "source\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "directory source")
	source := gitTest(t, dir, "rev-parse", "HEAD")
	path := taskTree(t, r, dir, source)
	if err := os.RemoveAll(filepath.Join(path, "folder")); err != nil {
		t.Fatal(err)
	}
	put(t, path, "folder", "replacement\n")
	capture(t, r, path, 1)
	restoreAndCheck(t, r, path, source, []string{"HEAD", "folder", "folder/sub/file"})
}

func checkTreeChanges(t *testing.T, r *Repo, path, source string, want []string) {
	t.Helper()
	got, err := r.TreeChanges(context.Background(), path, source)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("TreeChanges = %q, %v; want %q", got, err, want)
	}
}

func restoreAndCheck(t *testing.T, r *Repo, path, source string, want []string) {
	t.Helper()
	got, err := r.RestoreTree(context.Background(), path, source)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("RestoreTree = %q, %v; want %q", got, err, want)
	}
	checkTreeChanges(t, r, path, source, nil)
	if gitTest(t, path, "rev-parse", "HEAD") != source || gitTest(t, path, "diff", "--cached", source) != "" {
		t.Fatal("HEAD/index differs from source")
	}
	names := gitTest(t, path, "ls-files", "-z")
	if names != gitTest(t, path, "ls-tree", "-r", "--name-only", "-z", source) {
		t.Fatal("tracked paths differ from source", names)
	}
	for _, name := range strings.Split(strings.TrimSuffix(names, "\x00"), "\x00") {
		want, err := r.FileAt(context.Background(), source, name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(path, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("restored %s = %q, %v; want %q", name, got, err, want)
		}
	}
}
