package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWikiCommit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"commit-and-empty", checkWikiCommit},
		{"existing-ignore", checkWikiIgnore},
		{"checkout-line-endings", checkWikiCheckoutBytes},
		{"excluded-files", checkWikiExcludedFiles},
		{"excluded-ignore", checkWikiExcludedIgnore},
		{"committed-symlink-kind", checkWikiTreeKind},
		{"committed-other-kind", checkWikiOtherKind},
		{"retained-commit", checkWikiRetained},
		{"pin-failure", checkWikiPinFailure},
		{"symlink-kinds", checkWikiLinks},
		{"moved-head", checkWikiMovedHead},
		{"conflict", checkWikiConflict},
		{"renamed-page", checkWikiRenamedPage},
		{"reachable-history", checkWikiHistory},
		{"invalid-input", checkWikiInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.run(t)
		})
	}
}

func newWikiTree(t *testing.T) (*Repo, string, string, string) {
	r, dir, base := repository(t)
	path, err := r.treePath(filepath.Join(dir, ".theora", "worktrees", "wiki"))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.createTree(context.Background(), path, "", "worktree", "add", "--detach", path, base); err != nil {
		t.Fatal(err)
	}
	return r, dir, base, path
}

func wikiCommit(t *testing.T, r *Repo, path, base string, run int64, goals ...string) string {
	commit, err := r.CommitWiki(context.Background(), path, base, run, goals)
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

// committedWiki reads the committed wiki blobs; worktree kinds stay with WikiWorktree.
func committedWiki(t *testing.T, r *Repo, commit string) map[string][]byte {
	ctx := context.Background()
	names, err := r.BaseTreeFiles(ctx, commit)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, name := range names {
		if !strings.HasPrefix(name, "docs/wiki/") {
			continue
		}
		data, err := r.FileAt(ctx, commit, name)
		if err != nil {
			t.Fatal(name, err)
		}
		files[name] = data
	}
	return files
}

func checkWikiCommit(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	ctx := context.Background()
	if files := committedWiki(t, r, base); len(files) != 0 {
		t.Fatal("absent committed wiki", files)
	}
	if files, err := r.WikiWorktree(ctx, path); err != nil || len(files) != 0 {
		t.Fatal("absent worktree wiki", files, err)
	}
	put(t, path, "docs/wiki/index.md", "index\x00\r\n")
	put(t, path, "docs/wiki/nested/[page].md", "page\n")
	put(t, path, "docs/wiki/.obsidian/config", "do not track\n")
	put(t, path, "file", "unrelated staged change\n")
	gitTest(t, path, "add", "file")
	first := wikiCommit(t, r, path, base, 11, "G-1", "G-2")
	if got := gitTest(t, path, "show", "-s", "--format=%B", first); got != "Wiki 11\n\nWiki-Base: "+base+"\nWiki-Goals: G-1 G-2" {
		t.Fatal("message", got)
	}
	files := committedWiki(t, r, first)
	want := map[string][]byte{
		"docs/wiki/index.md":         []byte("index\x00\r\n"),
		"docs/wiki/nested/[page].md": []byte("page\n"),
		"docs/wiki/.gitignore":       []byte(".obsidian/\n"),
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatal("committed map", files)
	}
	if data, err := r.FileAt(ctx, first, "file"); err != nil || string(data) != "base\n" {
		t.Fatal("unrelated staged content committed", string(data), err)
	}
	if got := gitTest(t, path, "diff", "--cached", "--name-only"); got != "file" {
		t.Fatal("unrelated staged content lost", got)
	}
	if gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("user main moved")
	}
	second := wikiCommit(t, r, path, base, 12, "G-3")
	if first == second || gitTest(t, path, "rev-parse", second+"^") != first || gitTest(t, path, "diff", "--name-only", first, second) != "" {
		t.Fatal("missing empty child commit")
	}
}

func checkWikiIgnore(t *testing.T) {
	r, _, base, path := newWikiTree(t)
	put(t, path, "docs/wiki/.gitignore", "custom\n")
	put(t, path, "docs/wiki/index.md", "index\n")
	commit := wikiCommit(t, r, path, base, 1, "G-1")
	committed := committedWiki(t, r, commit)
	if string(committed["docs/wiki/.gitignore"]) != "custom\n" {
		t.Fatal("existing ignore changed", committed)
	}
	after, err := r.WikiWorktree(context.Background(), path)
	if err != nil || len(committed) != len(after) {
		t.Fatal("commit/worktree maps differ", committed, after, err)
	}
	for name, data := range committed {
		if file, ok := after[name]; !ok || string(file.Data) != string(data) {
			t.Fatal("commit/worktree maps differ", committed, after)
		}
	}
	if err := os.Remove(filepath.Join(path, "docs/wiki/index.md")); err != nil {
		t.Fatal(err)
	}
	deleted := wikiCommit(t, r, path, base, 2, "G-1")
	if files := committedWiki(t, r, deleted); len(files) != 1 {
		t.Fatal("deletion not committed", files)
	}
}

func checkWikiExcludedFiles(t *testing.T) {
	for _, tc := range []struct {
		name, page string
		link       bool
	}{
		{"page-only", "new.md", false},
		{"index-link", "new.md", true},
		{"obsidian-page", ".obsidian/new.md", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _, base, path := newWikiTree(t)
			const ignore = "new.md\n.obsidian/\n"
			const index = "---\ndescription: Index\n---\n"
			put(t, path, "docs/wiki/.gitignore", ignore)
			put(t, path, "docs/wiki/index.md", index)
			put(t, path, "docs/wiki/.obsidian/config", "local\n")
			head := wikiCommit(t, r, path, base, 1, "G-1")
			put(t, path, "docs/wiki/"+tc.page, "---\ndescription: New page\n---\n")
			if tc.link {
				put(t, path, "docs/wiki/index.md", index+"[[new]]\n")
			}
			if commit, err := r.CommitWiki(context.Background(), path, head, 2, []string{"G-2"}); err == nil || commit != "" {
				t.Fatal("excluded page reported as committed", commit, err)
			}
			if got := gitTest(t, path, "rev-parse", "HEAD"); got != head {
				t.Fatal("excluded page produced processing commit", got)
			}
			if data, err := os.ReadFile(filepath.Join(path, "docs/wiki/.gitignore")); err != nil || string(data) != ignore {
				t.Fatal("ignore rules changed", string(data), err)
			}
		})
	}
}

func checkWikiExcludedIgnore(t *testing.T) {
	r, _, _, path := newWikiTree(t)
	put(t, path, ".gitignore", ".theora/\ndocs/wiki/.gitignore\n")
	gitTest(t, path, "add", ".gitignore")
	gitTest(t, path, "commit", "-qm", "ignore fixture")
	head := gitTest(t, path, "rev-parse", "HEAD")
	put(t, path, "docs/wiki/index.md", "---\ndescription: Index\n---\n")
	if commit, err := r.CommitWiki(context.Background(), path, head, 1, []string{"G-2"}); err == nil || commit != "" {
		t.Fatal("excluded ignore file reported as committed", commit, err)
	}
	if got := gitTest(t, path, "rev-parse", "HEAD"); got != head {
		t.Fatal("excluded ignore file produced processing commit", got)
	}
}

func checkWikiTreeKind(t *testing.T) {
	for _, mode := range []string{"untouched", "modified", "deleted"} {
		t.Run(mode, func(t *testing.T) {
			r, _, _, path := newWikiTree(t)
			ctx := context.Background()
			gitTest(t, path, "config", "core.symlinks", "false")
			put(t, path, "docs/wiki/link.md", "index.md")
			blob := gitTest(t, path, "hash-object", "-w", "docs/wiki/link.md")
			gitTest(t, path, "update-index", "--add", "--cacheinfo", "120000,"+blob+",docs/wiki/link.md")
			gitTest(t, path, "commit", "-qm", "link mode fixture")
			head := gitTest(t, path, "rev-parse", "HEAD")
			if err := os.Remove(filepath.Join(path, "docs/wiki/link.md")); err != nil {
				t.Fatal(err)
			}
			gitTest(t, path, "checkout-index", "-a")
			info, err := os.Lstat(filepath.Join(path, "docs/wiki/link.md"))
			if err != nil || !info.Mode().IsRegular() {
				t.Fatal("fixture is not a regular checkout file", info, err)
			}
			want := map[string]WikiFile{"docs/wiki/link.md": {Kind: "symlink", Data: []byte("index.md")}}
			if files, err := r.WikiWorktree(ctx, path); err != nil || !reflect.DeepEqual(files, want) {
				t.Fatal("Git symlink kind lost", files, err)
			}
			checkWikiLinkChange(t, r, path, head, mode)
		})
	}
}

func checkWikiOtherKind(t *testing.T) {
	r, _, base, path := newWikiTree(t)
	put(t, path, "docs/wiki/module.md/inside.md", "must not read submodule contents\n")
	gitTest(t, path, "update-index", "--add", "--cacheinfo", "160000,"+base+",docs/wiki/module.md")
	gitTest(t, path, "commit", "-qm", "gitlink fixture")
	want := map[string]WikiFile{"docs/wiki/module.md": {Kind: "other"}}
	if files, err := r.WikiWorktree(context.Background(), path); err != nil || !reflect.DeepEqual(files, want) {
		t.Fatal("Git non-file kind lost or directory traversed", files, err)
	}
}

func checkWikiLinkChange(t *testing.T, r *Repo, path, head, mode string) {
	ctx := context.Background()
	if mode == "modified" {
		put(t, path, "docs/wiki/link.md", "changed.md")
		files, err := r.WikiWorktree(ctx, path)
		want := WikiFile{Kind: "symlink", Data: []byte("changed.md")}
		if err != nil || !reflect.DeepEqual(files["docs/wiki/link.md"], want) {
			t.Fatal("modified checkout link kind or bytes lost", files, err)
		}
	} else if mode == "deleted" {
		if err := os.Remove(filepath.Join(path, "docs/wiki/link.md")); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := r.CommitWiki(ctx, path, head, 1, []string{"G-1"})
	if (err == nil) != (mode == "untouched") {
		t.Fatal("wiki symlink change policy", mode, commit, err)
	}
	if err != nil {
		if commit != "" || gitTest(t, path, "rev-parse", "HEAD") != head {
			t.Fatal("changed Git symlink committed", commit, err)
		}
		return
	}
	if files := committedWiki(t, r, commit); string(files["docs/wiki/link.md"]) != "index.md" {
		t.Fatal("commit changed link bytes", files)
	}
	if entry := gitTest(t, path, "ls-tree", commit, "--", "docs/wiki/link.md"); !strings.HasPrefix(entry, "120000 blob ") {
		t.Fatal("commit changed link kind", entry)
	}
}

func checkWikiRetained(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	ctx := context.Background()
	gitTest(t, dir, "symbolic-ref", "refs/theora-wiki/11", "refs/heads/main")
	put(t, path, "docs/wiki/index.md", "retained wiki\n")
	first := wikiCommit(t, r, path, base, 11, "G-1")
	second := wikiCommit(t, r, path, base, 12, "G-2")
	if gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("wiki pin followed symbolic ref")
	}
	if err := r.RemoveWorktree(ctx, path, ""); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "reflog", "expire", "--expire=now", "--all")
	gitTest(t, dir, "gc", "--prune=now")
	for ref, commit := range map[string]string{"refs/theora-wiki/11": first, "refs/theora-wiki/12": second} {
		if got := gitTest(t, dir, "rev-parse", "--verify", ref); got != commit {
			t.Fatal("wiki pin missing", ref, got)
		}
		if files := committedWiki(t, r, commit); string(files["docs/wiki/index.md"]) != "retained wiki\n" {
			t.Fatal("pending wiki lost after gc", files)
		}
	}
	if err := r.ReleaseWiki(ctx, 12); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "gc", "--prune=now")
	if ok, err := r.CommitExists(ctx, second); err != nil || ok {
		t.Fatal("released wiki remains pinned", ok, err)
	}
	if got := gitTest(t, dir, "rev-parse", "--verify", "refs/theora-wiki/11"); got != first {
		t.Fatal("release removed a different run pin", got)
	}
	for range 2 {
		if err := r.ReleaseWiki(ctx, 11); err != nil {
			t.Fatal("release not idempotent", err)
		}
	}
	gitTest(t, dir, "gc", "--prune=now")
	if ok, err := r.CommitExists(ctx, first); err != nil || ok {
		t.Fatal("released first wiki remains pinned", ok, err)
	}
	if gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("wiki release moved user branch")
	}
}

func checkWikiPinFailure(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	put(t, path, "docs/wiki/index.md", "wiki\n")
	gitTest(t, dir, "update-ref", "refs/theora-wiki/11/child", base)
	commit, err := r.CommitWiki(context.Background(), path, base, 11, []string{"G-1"})
	if err == nil || commit != "" {
		t.Fatal("unretained commit reported as success", commit, err)
	}
	if got := gitTest(t, dir, "rev-parse", "refs/theora-wiki/11/child"); got != base {
		t.Fatal("pin failure changed other ref", got)
	}
}

func checkWikiLinks(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	put(t, path, "docs/wiki/index.md", "index\n")
	link := filepath.Join(path, "docs/wiki/link.md")
	if err := os.Symlink("index.md", link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	files, err := r.WikiWorktree(context.Background(), path)
	if err != nil || files["docs/wiki/link.md"].Kind != "symlink" || string(files["docs/wiki/link.md"].Data) != "index.md" {
		t.Fatal("worktree followed link", files, err)
	}
	if commit, err := r.CommitWiki(context.Background(), path, base, 1, []string{"G-1"}); err == nil || commit != "" {
		t.Fatal("new symlink committed", commit, err)
	}
	// 비정상 tree도 읽기 API가 종류를 보존해야 제출 검사가 거부할 수 있다.
	gitTest(t, path, "add", "docs/wiki")
	gitTest(t, path, "commit", "-qm", "link fixture")
	commit := gitTest(t, path, "rev-parse", "HEAD")
	if files, err := r.WikiWorktree(context.Background(), path); err != nil || files["docs/wiki/link.md"].Kind != "symlink" {
		t.Fatal("git tree followed link", files, err)
	}
	// 커밋된 blob은 링크 대상이고 대상 파일 내용이 아니다.
	if at := committedWiki(t, r, commit); string(at["docs/wiki/link.md"]) != "index.md" {
		t.Fatal("commit followed link", at)
	}
	checkWikiRootLink(t, r, path, base)
	if gitTest(t, dir, "rev-parse", "HEAD") != base {
		t.Fatal("main moved")
	}
}

func checkWikiRootLink(t *testing.T, r *Repo, path, base string) {
	if err := os.RemoveAll(filepath.Join(path, "docs/wiki")); err != nil {
		t.Fatal(err)
	}
	put(t, path, "target/index.md", "outside wiki\n")
	target := "../target"
	if err := os.Symlink(target, filepath.Join(path, "docs/wiki")); err != nil {
		t.Fatal(err)
	}
	files, err := r.WikiWorktree(context.Background(), path)
	if err != nil || len(files) != 1 || files["docs/wiki"].Kind != "symlink" {
		t.Fatal("wiki root link followed", files, err)
	}
	if _, err := r.CommitWiki(context.Background(), path, base, 1, []string{"G-1"}); err == nil {
		t.Fatal("commit wrote through directory link")
	}
}

func checkWikiMovedHead(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	put(t, path, "docs/wiki/index.md", "wiki\n")
	commit := wikiCommit(t, r, path, base, 1, "G-1")
	put(t, dir, "later", "main change\n")
	gitTest(t, dir, "add", "later")
	gitTest(t, dir, "commit", "-qm", "later")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	picked, err := r.CherryPickWiki(context.Background(), head, commit)
	if err != nil || gitTest(t, dir, "rev-parse", picked+"^") != head {
		t.Fatal("cherry-pick parent", picked, err)
	}
	for name, want := range map[string]string{"later": "main change\n", "docs/wiki/index.md": "wiki\n"} {
		if data, err := r.FileAt(context.Background(), picked, name); err != nil || string(data) != want {
			t.Fatal(name, string(data), err)
		}
	}
	goals, readBase, err := r.WikiHistory(context.Background(), picked)
	if err != nil || !goals["G-1"] || readBase != base || gitTest(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("picked history or user head", goals, readBase, err)
	}
	empty := wikiCommit(t, r, path, base, 2, "G-2")
	picked, err = r.CherryPickWiki(context.Background(), picked, empty)
	if err != nil {
		t.Fatal("empty cherry-pick", err)
	}
	goals, _, err = r.WikiHistory(context.Background(), picked)
	if err != nil || !goals["G-2"] {
		t.Fatal("empty processing marker lost", goals, err)
	}
}

func checkWikiConflict(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	put(t, path, "docs/wiki/index.md", "librarian\n")
	commit := wikiCommit(t, r, path, base, 1, "G-1")
	put(t, dir, "docs/wiki/index.md", "human\n")
	gitTest(t, dir, "add", "docs/wiki/index.md")
	gitTest(t, dir, "commit", "-qm", "human")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	picked, err := r.CherryPickWiki(context.Background(), head, commit)
	var conflict *ErrMergeConflict
	if picked != "" || !errors.As(err, &conflict) || !reflect.DeepEqual(conflict.Files, []string{"docs/wiki/index.md"}) {
		t.Fatal("conflict not distinguished", picked, err)
	}
	integration := filepath.Join(dir, ".theora", "worktrees", "integration")
	if gitTest(t, integration, "rev-parse", "HEAD") != head || gitTest(t, integration, "status", "--porcelain") != "" {
		t.Fatal("conflict not aborted")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "docs/wiki/index.md")); err != nil || string(data) != "human\n" {
		t.Fatal("human line changed", string(data), err)
	}
}

func checkWikiHistory(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	first := wikiCommit(t, r, path, base, 1, "G-1", "G-3")
	second := wikiCommit(t, r, path, first, 2, "G-2", "G-3")
	for _, tc := range []struct {
		head, base string
		goals      map[string]bool
	}{
		{base, "", map[string]bool{}},
		{first, base, map[string]bool{"G-1": true, "G-3": true}},
		{second, first, map[string]bool{"G-1": true, "G-2": true, "G-3": true}},
	} {
		goals, gotBase, err := r.WikiHistory(context.Background(), tc.head)
		if err != nil || gotBase != tc.base || !reflect.DeepEqual(goals, tc.goals) {
			t.Fatal("history", goals, gotBase, err)
		}
	}
	gitTest(t, dir, "commit", "--allow-empty", "-qm", "Not Wiki\n\nWiki-Goals: not-processed\nWiki-Base: not-a-base")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	goals, gotBase, err := r.WikiHistory(context.Background(), head)
	if err != nil || len(goals) != 0 || gotBase != "" {
		t.Fatal("unreachable/non-wiki trailers counted", goals, gotBase, err)
	}
	merged := gitTest(t, dir, "commit-tree", head+"^{tree}", "-p", head, "-p", second, "-m", "Merge wiki PR")
	goals, gotBase, err = r.WikiHistory(context.Background(), merged)
	if err != nil || gotBase != first || !reflect.DeepEqual(goals, map[string]bool{"G-1": true, "G-2": true, "G-3": true}) {
		t.Fatal("wiki on second parent not counted", goals, gotBase, err)
	}
}

func checkWikiInput(t *testing.T) {
	r, dir, base, path := newWikiTree(t)
	ctx := context.Background()
	for _, id := range []string{"HEAD", "--bad", strings.Repeat("0", 40)} {
		if _, _, err := r.WikiHistory(ctx, id); err == nil {
			t.Fatal("invalid history accepted", id)
		}
		if _, err := r.CherryPickWiki(ctx, base, id); err == nil {
			t.Fatal("invalid cherry-pick accepted", id)
		}
	}
	for _, tc := range []struct {
		path, base string
		run        int64
		goals      []string
	}{
		{path, "HEAD", 1, []string{"G-1"}},
		{dir, base, 1, []string{"G-1"}},
		{path, base, 0, []string{"G-1"}},
		{path, base, -1, []string{"G-1"}},
		{path, base, 1, nil},
		{path, base, 1, []string{"slug"}},
		{path, base, 1, []string{"G-1\nWiki-Goals: G-2"}},
	} {
		if _, err := r.CommitWiki(ctx, tc.path, tc.base, tc.run, tc.goals); err == nil {
			t.Fatal("invalid commit accepted", tc)
		}
	}
	for _, run := range []int64{0, -1} {
		if err := r.ReleaseWiki(ctx, run); err == nil {
			t.Fatal("invalid release accepted", run)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.ReleaseWiki(canceled, 1); !errors.Is(err, context.Canceled) {
		t.Fatal("release cancellation", err)
	}
	if _, err := r.CommitWiki(canceled, path, base, 1, []string{"G-1"}); !errors.Is(err, context.Canceled) {
		t.Fatal("commit cancellation", err)
	}
}
