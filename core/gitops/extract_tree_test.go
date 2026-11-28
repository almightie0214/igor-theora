package gitops

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractTreeAndWorktreeBase(t *testing.T) {
	t.Parallel()
	t.Run("archive_class", checkArchiveClass)
	t.Run("main_and_linked_worktree", checkOpenWorktreeAndMergeBase)
	t.Run("open_worktree_errors", checkOpenWorktreeErrors)
	t.Run("extract_tree_readonly", checkExtractTreeReadonly)
	t.Run("checkout_eol_parity", checkExtractTreeCheckoutEOLParity)
}

func checkArchiveClass(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		args  []string
		class gitClass
	}{
		{"tar_read", []string{"archive", "--format=tar", "HEAD"}, gitRead},
		{"tar_split_flag", []string{"archive", "--format", "tar", "HEAD"}, gitRead},
		{"remote_eq", []string{"archive", "--format=tar", "--remote=https://host/r.git", "HEAD"}, gitNetwork},
		{"remote_arg", []string{"archive", "--remote", "https://host/r.git", "HEAD"}, gitNetwork},
		{"remote_over_output", []string{"archive", "--output=out.tar", "--remote=https://host/r.git", "HEAD"}, gitNetwork},
		{"output_long_eq", []string{"archive", "--format=tar", "--output=out.tar", "HEAD"}, gitWrite},
		{"output_long", []string{"archive", "--format=tar", "--output", "out.tar", "HEAD"}, gitWrite},
		{"output_short", []string{"archive", "--format=tar", "-o", "out.tar", "HEAD"}, gitWrite},
		{"output_short_attached", []string{"archive", "--format=tar", "-oout.tar", "HEAD"}, gitWrite},
		{"exec_eq", []string{"archive", "--format=tar", "--exec=git-upload-archive", "HEAD"}, gitWrite},
		{"exec_arg", []string{"archive", "--format=tar", "--exec", "git-upload-archive", "HEAD"}, gitWrite},
		{"unknown_flag", []string{"archive", "--worktree-attributes", "HEAD"}, gitWrite},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyGit(tc.args); got != tc.class {
				t.Fatalf("classifyGit(%q) = %v; want %v", tc.args, got, tc.class)
			}
		})
	}
}

func checkOpenWorktreeAndMergeBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, dir, base := repository(t)
	mainPhys, err := PhysicalPath(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Main checkout without upstream falls back to local refs/heads/main.
	gotRepo, gotMain, err := OpenWorktree(ctx, dir, "main")
	if err != nil || gotMain != mainPhys {
		t.Fatalf("OpenWorktree(main) = %q, %v; want %q", gotMain, err, mainPhys)
	}
	mb, err := gotRepo.MergeBase(ctx, dir)
	if err != nil || mb != base {
		t.Fatalf("MergeBase(main) = %q, %v; want %q", mb, err, base)
	}

	// Linked worktree with a new commit still resolves to main checkout and base commit.
	wt := taskTree(t, r, dir, base)
	put(t, wt, "sub/added.txt", "task edit\n")
	gitTest(t, wt, "add", "-A")
	gitTest(t, wt, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "task commit")

	wtRepo, wtMain, err := OpenWorktree(ctx, wt, "main")
	if err != nil || wtMain != mainPhys {
		t.Fatalf("OpenWorktree(linked) = %q, %v; want %q", wtMain, err, mainPhys)
	}
	wtBase, err := wtRepo.MergeBase(ctx, wt)
	if err != nil || wtBase != base {
		t.Fatalf("MergeBase(linked, local) = %q, %v; want %q", wtBase, err, base)
	}

	// When upstream exists and is behind local main, MergeBase prefers upstream.
	put(t, dir, "local-main.txt", "ahead of upstream\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "local main advance")
	gitTest(t, dir, "config", "remote.origin.url", "https://example.invalid/repo.git")
	gitTest(t, dir, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	gitTest(t, dir, "config", "branch.main.remote", "origin")
	gitTest(t, dir, "config", "branch.main.merge", "refs/heads/main")
	gitTest(t, dir, "update-ref", "refs/remotes/origin/main", base)

	upstreamMB, err := wtRepo.MergeBase(ctx, dir)
	if err != nil || upstreamMB != base {
		t.Fatalf("MergeBase(upstream) = %q, %v; want upstream %q", upstreamMB, err, base)
	}

	// Subdirectory inside linked worktree also resolves to main checkout.
	assertWorktreeBase(t, ctx, filepath.Join(wt, "sub"), mainPhys, base)
}

func assertWorktreeBase(t *testing.T, ctx context.Context, dir, wantMain, wantBase string) {
	t.Helper()
	repo, gotMain, err := OpenWorktree(ctx, dir, "main")
	if err != nil || gotMain != wantMain {
		t.Fatalf("OpenWorktree(%q) = %q, %v; want %q", dir, gotMain, err, wantMain)
	}
	mb, err := repo.MergeBase(ctx, dir)
	if err != nil || mb != wantBase {
		t.Fatalf("MergeBase(%q) = %q, %v; want %q", dir, mb, err, wantBase)
	}
}

func checkOpenWorktreeErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, dir, _ := repository(t)
	outside, err := os.MkdirTemp(testRootDir, "outside-worktree-")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenWorktree(ctx, outside, "main"); err == nil {
		t.Fatal("OpenWorktree accepted non-git directory")
	}
	gitTest(t, outside, "init", "--bare")
	if _, _, err := OpenWorktree(ctx, outside, "main"); err == nil {
		t.Fatal("OpenWorktree accepted bare repository")
	}
	if _, _, err := OpenWorktree(ctx, dir, "--bad"); err == nil {
		t.Fatal("OpenWorktree accepted invalid branch flag")
	}
}

func checkExtractTreeReadonly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, dir, base := repository(t)
	put(t, dir, "nested/dir/hello.txt", "from base2\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "second")
	second := gitTest(t, dir, "rev-parse", "HEAD")

	// Add uncommitted edits in working tree so we can verify ExtractTree leaves index/refs/worktree untouched.
	put(t, dir, "nested/dir/hello.txt", "dirty worktree\n")
	put(t, dir, "untracked.txt", "untracked\n")
	indexBefore, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	refsBefore := gitTest(t, dir, "for-each-ref")
	worktreesBefore := gitTest(t, dir, "worktree", "list", "--porcelain")

	dest := filepath.Join(t.TempDir(), "snap")
	if err := r.ExtractTree(ctx, second, dest); err != nil {
		t.Fatalf("ExtractTree(second): %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "nested", "dir", "hello.txt"))
	if err != nil || string(got) != "from base2\n" {
		t.Fatalf("extracted hello.txt = %q, %v; want %q", got, err, "from base2\n")
	}
	if _, err := os.Stat(filepath.Join(dest, "untracked.txt")); !os.IsNotExist(err) {
		t.Fatalf("untracked file leaked into extracted tree: %v", err)
	}

	// Extract older commit into a second destination and confirm it has base state, not second.
	destBase := filepath.Join(t.TempDir(), "snap-base")
	if err := r.ExtractTree(ctx, base, destBase); err != nil {
		t.Fatalf("ExtractTree(base): %v", err)
	}
	if _, err := os.Stat(filepath.Join(destBase, "nested", "dir", "hello.txt")); !os.IsNotExist(err) {
		t.Fatalf("newer commit file leaked into base extraction: %v", err)
	}

	// Verify Git index, refs, and worktree registration did not change.
	indexAfter, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil || !bytes.Equal(indexBefore, indexAfter) {
		t.Fatalf("ExtractTree mutated .git/index: %v", err)
	}
	if refsAfter := gitTest(t, dir, "for-each-ref"); refsAfter != refsBefore {
		t.Fatalf("ExtractTree mutated refs:\nbefore:\n%s\nafter:\n%s", refsBefore, refsAfter)
	}
	if worktreesAfter := gitTest(t, dir, "worktree", "list", "--porcelain"); worktreesAfter != worktreesBefore {
		t.Fatalf("ExtractTree registered a worktree:\nbefore:\n%s\nafter:\n%s", worktreesBefore, worktreesAfter)
	}

	// Invalid commit ID is rejected before running git.
	if err := r.ExtractTree(ctx, "HEAD", filepath.Join(t.TempDir(), "bad")); err == nil {
		t.Fatal("ExtractTree accepted non-hash commit")
	}
}

func checkExtractTreeCheckoutEOLParity(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"autocrlf", "attributes"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, dir, _ := repository(t)
			if mode == "attributes" {
				put(t, dir, ".gitattributes", "*.txt text eol=crlf\n")
			}
			put(t, dir, "notes.txt", "line1\nline2\n")
			put(t, dir, "raw.bin", "bin\x00\ndata\n")
			gitTest(t, dir, "add", "-A")
			gitTest(t, dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "eol fixture")
			commit := gitTest(t, dir, "rev-parse", "HEAD")
			if mode == "autocrlf" {
				gitTest(t, dir, "config", "core.autocrlf", "true")
			}

			extracted := filepath.Join(t.TempDir(), "extracted")
			if err := r.ExtractTree(ctx, commit, extracted); err != nil {
				t.Fatalf("ExtractTree: %v", err)
			}
			wtDir := filepath.Join(dir, ".theora", "worktrees", "check")
			if err := r.AddWorktree(ctx, wtDir, "", commit); err != nil {
				t.Fatalf("AddWorktree: %v", err)
			}
			t.Cleanup(func() { _ = r.RemoveWorktree(ctx, wtDir, "") })

			for _, rel := range []string{"notes.txt", "raw.bin"} {
				gotExt, err := os.ReadFile(filepath.Join(extracted, rel))
				if err != nil {
					t.Fatal(err)
				}
				gotWT, err := os.ReadFile(filepath.Join(wtDir, rel))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(gotExt, gotWT) {
					t.Fatalf("%s mismatch: ExtractTree=%q vs AddWorktree=%q", rel, gotExt, gotWT)
				}
			}
			wantCRLF := "line1\r\nline2\r\n"
			gotTxt, _ := os.ReadFile(filepath.Join(extracted, "notes.txt"))
			if string(gotTxt) != wantCRLF {
				t.Fatalf("notes.txt = %q; want CRLF %q", gotTxt, wantCRLF)
			}
		})
	}
}
