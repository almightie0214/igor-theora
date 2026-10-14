package gitops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSubmitTreeMatchesCapture(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		change func(*testing.T, string)
		files  []string
	}{
		{"tracked", func(t *testing.T, path string) { put(t, path, "file", "changed\n") }, []string{"file"}},
		{"untracked", func(t *testing.T, path string) {
			put(t, path, "new", "new\n")
			put(t, path, "ignored", "ignored\n")
		}, []string{"new"}},
		{"deleted", func(t *testing.T, path string) {
			if err := os.Remove(filepath.Join(path, "file")); err != nil {
				t.Fatal(err)
			}
		}, []string{"file"}},
		{"renamed", func(t *testing.T, path string) {
			gitTest(t, path, "mv", "file", "renamed")
		}, []string{"file", "renamed"}},
		{"staged ignored", func(t *testing.T, path string) {
			put(t, path, "ignored", "include\n")
			gitTest(t, path, "add", "-f", "ignored")
		}, []string{"ignored"}},
		{"restaged", stageThenChangeSubmitFile, []string{"file"}},
		{"space", func(t *testing.T, path string) { put(t, path, "space name", "space\n") }, []string{"space name"}},
		// A literal newline is not a portable worktree filename. Stage its blob
		// directly, as Git trees and index entries support it on every platform.
		{"newline", func(t *testing.T, path string) {
			gitTest(t, path, "config", "core.protectNTFS", "false")
			gitTest(t, path, "update-index", "--add", "--cacheinfo", "100644", gitTest(t, path, "rev-parse", "HEAD:file"), "line\nname")
			gitTest(t, path, "update-index", "--skip-worktree", "line\nname")
		}, []string{"line\nname"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, dir, base := repository(t)
			path := taskTree(t, r, dir, base)
			tc.change(t, path)
			tree, files, err := r.SubmitTree(context.Background(), path, base)
			if err != nil || !reflect.DeepEqual(files, tc.files) {
				t.Fatalf("snapshot: %q %v, want %q", files, err, tc.files)
			}
			again, repeated, err := r.SubmitTree(context.Background(), path, base)
			if err != nil || again != tree || !reflect.DeepEqual(repeated, files) {
				t.Fatalf("unstable snapshot: %s %q %v", again, repeated, err)
			}
			candidate := capture(t, r, path, 1)
			captured, err := r.ChangedFiles(context.Background(), base, candidate)
			if err != nil || !reflect.DeepEqual(captured, files) {
				t.Fatalf("capture files: %q %v, snapshot %q", captured, err, files)
			}
			if got := gitTest(t, path, "rev-parse", candidate+"^{tree}"); got != tree {
				t.Fatalf("capture tree %s != snapshot %s", got, tree)
			}
		})
	}
}

// Force a racy-stat entry: same-size edits with the cached timestamp must be
// rehashed because that timestamp is also the real index's write timestamp.
func stageThenChangeSubmitFile(t *testing.T, path string) {
	gitTest(t, path, "config", "core.trustctime", "false")
	gitTest(t, path, "config", "core.checkStat", "minimal")
	stamp := time.Unix(1600000000, 0)
	file := filepath.Join(path, "file")
	put(t, path, "file", "staged\n")
	if err := os.Chtimes(file, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	gitTest(t, path, "add", "file")
	put(t, path, "file", "latest\n")
	if err := os.Chtimes(file, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	index := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err := os.Chtimes(index, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

// This context cancels at the Git admission boundary after the temporary index
// exists, so cancellation exercises cleanup rather than just input validation.
type submitCancelContext struct {
	context.Context
	cancel context.CancelFunc
	dir    string
	seen   chan struct{}
}

func (c submitCancelContext) Value(key any) any {
	matches, _ := filepath.Glob(filepath.Join(c.dir, "index-*", "index"))
	if len(matches) != 0 {
		select {
		case c.seen <- struct{}{}:
		default:
		}
		c.cancel()
	}
	return c.Context.Value(key)
}

func TestSubmitTreeLeavesIndexUntouched(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		fails bool
	}{
		{"success", false}, {"git error", true}, {"index read error", true},
		{"corrupt index", true}, {"cancel", true}, {"no index", false},
		{"empty", false}, {"split index", false}, {"pending merge", false},
	} {
		mode := tc.name
		t.Run(mode, func(t *testing.T) {
			r, dir, base := repository(t)
			path := taskTree(t, r, dir, base)
			put(t, path, "file", "staged\n")
			gitTest(t, path, "add", "file")
			put(t, path, "file", "working\n")
			put(t, path, "new", "untracked\n")
			index := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var callContext context.Context = ctx
			seen := make(chan struct{}, 1)
			configureSubmitCase(t, path, index, mode)
			if mode == "git error" {
				base = strings.Repeat("0", 40)
			}
			if mode == "cancel" {
				callContext = submitCancelContext{ctx, cancel, filepath.Join(dir, ".theora"), seen}
			}
			before := submitDiskState(t, path, index)
			tree, files, err := r.SubmitTree(callContext, path, base)
			if (err != nil) != tc.fails {
				t.Fatalf("snapshot error: %v", err)
			}
			if mode == "cancel" {
				if !errors.Is(err, context.Canceled) || len(seen) == 0 {
					t.Fatalf("did not cancel after index copy: %v", err)
				}
			}
			if mode == "empty" && (len(files) != 0 || tree != gitTest(t, path, "rev-parse", "HEAD^{tree}")) {
				t.Fatalf("empty snapshot: %s %q", tree, files)
			}
			if after := submitDiskState(t, path, index); !reflect.DeepEqual(before, after) {
				t.Fatalf("index, HEAD, branch, MERGE_HEAD or working files changed:\nbefore %q\nafter %q", before, after)
			}
			matches, err := filepath.Glob(filepath.Join(dir, ".theora", "index-*"))
			if err != nil || len(matches) != 0 {
				t.Fatalf("temporary indices remain: %q %v", matches, err)
			}
		})
	}
}

func configureSubmitCase(t *testing.T, path, index, mode string) {
	switch mode {
	case "index read error", "no index":
		if err := os.Remove(index); err != nil {
			t.Fatal(err)
		}
		if mode == "index read error" {
			if err := os.Mkdir(index, 0700); err != nil {
				t.Fatal(err)
			}
		}
	case "corrupt index":
		if err := os.WriteFile(index, []byte("invalid index"), 0600); err != nil {
			t.Fatal(err)
		}
	case "empty":
		put(t, path, "file", "base\n")
		if err := os.Remove(filepath.Join(path, "new")); err != nil {
			t.Fatal(err)
		}
		gitTest(t, path, "add", "-A")
	case "split index":
		gitTest(t, path, "update-index", "--split-index")
	case "pending merge":
		merge := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "MERGE_HEAD")
		if err := os.WriteFile(merge, []byte(gitTest(t, path, "rev-parse", "HEAD")+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// Record index failures as well as bytes; a directory must not become an index
// and an absent index must stay absent. Work files may only be absent or readable.
func submitDiskState(t *testing.T, path, index string) map[string]string {
	state := map[string]string{
		"HEAD":   gitTest(t, path, "rev-parse", "HEAD"),
		"branch": gitTest(t, path, "symbolic-ref", "HEAD"),
	}
	data, err := os.ReadFile(index)
	state["index"] = string(data)
	if err != nil {
		state["index error"] = err.Error()
	}
	merge := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "MERGE_HEAD")
	for _, file := range []string{filepath.Join(path, "file"), filepath.Join(path, "new"), filepath.Join(path, ".gitignore"), merge} {
		data, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		state[file] = string(data)
	}
	return state
}

func TestSubmitTreeRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	for _, tc := range []struct{ path, base string }{
		{path, "HEAD"}, {path, "--all"}, {path, strings.Repeat("g", 40)},
		{path, strings.Repeat("0", 40)}, {dir, base}, {t.TempDir(), base},
	} {
		if _, _, err := r.SubmitTree(context.Background(), tc.path, tc.base); err == nil {
			t.Fatalf("accepted path %s base %s", tc.path, tc.base)
		}
	}
	if err := os.WriteFile(path+".owner", []byte("theora/wrong/t/a1"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.SubmitTree(context.Background(), path, base); err == nil {
		t.Fatal("accepted mismatched ownership")
	}
}

func TestSubmitTreeSeparateWorktrees(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	paths := []string{taskTree(t, r, dir, base), filepath.Join(dir, ".theora", "worktrees", "g--other--a1")}
	if err := r.AddWorktree(context.Background(), paths[1], "theora/g/other/a1", base); err != nil {
		t.Fatal(err)
	}
	indices := make([]string, 2)
	before := make([][]byte, 2)
	for i, path := range paths {
		put(t, path, "file", "staged\n")
		gitTest(t, path, "add", "file")
		put(t, path, "file", strings.Repeat("different\n", i+1))
		indices[i] = gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
		var err error
		before[i], err = os.ReadFile(indices[i])
		if err != nil {
			t.Fatal(err)
		}
	}
	trees := make([]string, 2)
	start := make(chan struct{})
	for i, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			<-start
			tree, files, err := r.SubmitTree(context.Background(), path, base)
			if err != nil || !reflect.DeepEqual(files, []string{"file"}) {
				t.Fatalf("snapshot: %q %v", files, err)
			}
			trees[i] = tree
			if got := gitTest(t, path, "show", tree+":file"); got != strings.TrimSpace(strings.Repeat("different\n", i+1)) {
				t.Fatalf("mixed contents: %q", got)
			}
			after, err := os.ReadFile(indices[i])
			if err != nil || !bytes.Equal(before[i], after) {
				t.Fatalf("index changed: %v", err)
			}
			if got := gitTest(t, path, "rev-parse", "HEAD"); got != base {
				t.Fatal("HEAD changed")
			}
		})
	}
	close(start)
	t.Cleanup(func() {
		if trees[0] == "" || trees[0] == trees[1] {
			t.Errorf("mixed trees: %q", trees)
		}
	})
}
