package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLatestDesignHashUsesExactSubject(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	ctx := context.Background()
	gitTest(t, dir, "commit", "--allow-empty", "-m", "Design g1\n\nDesign-Hash: original")
	gitTest(t, dir, "commit", "--allow-empty", "-m", "Task edit\n\nDesign g1\nDesign-Hash: unrelated")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	hash, err := r.LatestDesignHash(ctx, "g1", head)
	if err != nil || hash != "original" {
		t.Fatalf("subject lookup: %q %v", hash, err)
	}
	gitTest(t, dir, "commit", "--allow-empty", "-m", "Design g1\n\nNew publication without a hash")
	head = gitTest(t, dir, "rev-parse", "HEAD")
	hash, err = r.LatestDesignHash(ctx, "g1", head)
	if err != nil || hash != "" {
		t.Fatalf("used an older hash: %q %v", hash, err)
	}
	for _, pair := range [][2]string{{"bad/id", head}, {"g1", "invalid"}} {
		if _, err := r.LatestDesignHash(ctx, pair[0], pair[1]); err == nil {
			t.Fatal("accepted invalid input", pair)
		}
	}
}

func TestGoalDesignRejectsLinks(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"docs", "docs/design", "docs/design/g1.md"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, dir, _ := repository(t)
			outside := t.TempDir()
			put(t, outside, "g1.md", "outside unchanged\n")
			put(t, outside, "design/g1.md", "nested unchanged\n")
			target := outside
			if name == "docs/design/g1.md" {
				target = filepath.Join(outside, "g1.md")
			}
			// Store a real Git link without requiring OS symlink privileges.
			// core.symlinks=false also exercises checkouts that materialize links
			// as ordinary files; filesystem type checks alone miss that case.
			gitTest(t, dir, "config", "core.symlinks", "false")
			put(t, dir, name, target)
			oid, err := r.run(context.Background(), dir, strings.NewReader(target), nil, "hash-object", "-w", "--stdin")
			if err != nil {
				t.Fatal(err)
			}
			gitTest(t, dir, "update-index", "--add", "--cacheinfo", "120000", strings.TrimSpace(string(oid)), name)
			gitTest(t, dir, "commit", "-m", "linked design path")
			start := gitTest(t, dir, "rev-parse", "HEAD")
			tree, err := r.PrepareGoalDesign(context.Background(), start)
			if err != nil {
				t.Fatal(err)
			}
			if entry := gitTest(t, tree, "ls-files", "--stage", "--", name); !strings.HasPrefix(entry, "120000 ") {
				t.Fatalf("checkout lost Git link entry: %s", entry)
			}
			if _, err := r.CommitGoalDesign(context.Background(), tree, "g1", "new design"); err == nil {
				t.Fatal("accepted linked design path")
			}
			for file, want := range map[string]string{"g1.md": "outside unchanged\n", "design/g1.md": "nested unchanged\n"} {
				data, err := os.ReadFile(filepath.Join(outside, filepath.FromSlash(file)))
				if err != nil || string(data) != want {
					t.Fatalf("external target changed: %q %v", data, err)
				}
			}
			if gitTest(t, tree, "rev-parse", "HEAD") != start || gitTest(t, dir, "rev-parse", "main") != start {
				t.Fatal("rejected design changed a commit")
			}
			for _, path := range []string{dir, tree} {
				data, err := os.ReadFile(filepath.Join(path, filepath.FromSlash(name)))
				if err != nil || string(data) != target {
					t.Fatalf("link placeholder changed: %q %v", data, err)
				}
			}
		})
	}
}

func TestGoalDesignReplacesFile(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	tree, err := r.PrepareGoalDesign(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	put(t, outside, "g1.md", "outside unchanged\n")
	full := filepath.Join(tree, "docs", "design", "g1.md")
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(outside, "g1.md"), full); err != nil {
		t.Fatalf("required hard link fixture could not be created: %v", err)
	}
	head, err := r.CommitGoalDesign(ctx, tree, "g1", "new design\n")
	if err != nil || head == base {
		t.Fatalf("design commit: %s %v", head, err)
	}
	data, err := os.ReadFile(filepath.Join(outside, "g1.md"))
	if err != nil || string(data) != "outside unchanged\n" {
		t.Fatalf("existing target was truncated: %q %v", data, err)
	}
	if gitTest(t, tree, "show", "HEAD:docs/design/g1.md") != "new design" {
		t.Fatal("design not committed")
	}
	if gitTest(t, dir, "rev-parse", "main") != base {
		t.Fatal("primary branch changed")
	}
}

func TestGitCreateGoalBranch(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	head, err := r.CreateGoalBranch(ctx, "goal/g1", base)
	if err != nil || head != base {
		t.Fatalf("create: %v %s", err, head)
	}
	if got := gitTest(t, dir, "rev-parse", "refs/heads/goal/g1"); got != base {
		t.Fatalf("ref %s, want %s", got, base)
	}
	put(t, dir, "file", "next\n")
	gitTest(t, dir, "add", "file")
	gitTest(t, dir, "commit", "-m", "next")
	next := gitTest(t, dir, "rev-parse", "HEAD")
	again, err := r.CreateGoalBranch(ctx, "goal/g1", next)
	if err != nil || again != base || gitTest(t, dir, "rev-parse", "refs/heads/goal/g1") != base {
		t.Fatalf("existing branch changed: %s %v", again, err)
	}
	if _, err := r.CreateGoalBranch(ctx, "theora/g1", base); err == nil {
		t.Fatal("accepted task ref")
	}
	if got := gitTest(t, dir, "for-each-ref", "--format=%(refname)", "refs/heads/theora/g1"); got != "" {
		t.Fatalf("task ref created: %s", got)
	}
}
