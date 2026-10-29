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

func checkWikiCheckoutBytes(t *testing.T) {
	for _, mode := range []string{"attributes", "autocrlf"} {
		t.Run(mode, func(t *testing.T) {
			r, _, _, path := newWikiTree(t)
			ctx := context.Background()
			if mode == "attributes" {
				put(t, path, ".gitattributes", "docs/wiki/** text eol=crlf\n")
			}
			protected := map[string]string{"docs/wiki/human/note.md": "Human notes\n", "docs/wiki/.gitignore": ".obsidian/\n"}
			for name, data := range protected {
				put(t, path, name, data)
			}
			put(t, path, "docs/wiki/index.md", "Index\n")
			gitTest(t, path, "add", ".")
			gitTest(t, path, "commit", "-qm", "LF wiki blobs")
			base := gitTest(t, path, "rev-parse", "HEAD")
			if mode == "autocrlf" {
				gitTest(t, path, "config", "core.autocrlf", "true")
			}
			if err := os.RemoveAll(filepath.Join(path, "docs/wiki")); err != nil {
				t.Fatal(err)
			}
			gitTest(t, path, "checkout-index", "-a")
			at, err := r.WikiAt(ctx, base)
			if err != nil {
				t.Fatal(err)
			}
			work, err := r.WikiWorktree(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			for name, want := range protected {
				if string(at[name].Data) != want || string(work[name].Data) != strings.ReplaceAll(want, "\n", "\r\n") {
					t.Fatal("blob and checkout bytes conflated", name, at[name], work[name])
				}
			}
			put(t, path, "docs/wiki/index.md", "Index\nUpdated\n")
			commit := wikiCommit(t, r, path, base, 1, "g")
			after, err := r.WikiAt(ctx, commit)
			if err != nil {
				t.Fatal(err)
			}
			for name := range protected {
				if !reflect.DeepEqual(after[name], at[name]) {
					t.Fatal("untouched checkout changed protected blob", name, after[name])
				}
			}
		})
	}
}

func checkWikiRenameConflict(t *testing.T, dir, head, picked, target string, err error) {
	var merge *ErrMergeConflict
	if picked != "" || !errors.As(err, &merge) || !reflect.DeepEqual(merge.Files, []string{target}) {
		t.Fatal("rename conflict", picked, err)
	}
	integration := filepath.Join(dir, ".theora", "worktrees", "integration")
	if gitTest(t, integration, "rev-parse", "HEAD") != head || gitTest(t, integration, "status", "--porcelain") != "" {
		t.Fatal("rename conflict not aborted")
	}
}

func checkWikiRenamedPage(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		name := "clean"
		if conflict {
			name = "conflict"
		}
		t.Run(name, func(t *testing.T) {
			r, dir, _, path := newWikiTree(t)
			ctx := context.Background()
			var body strings.Builder
			for i := range 20 {
				body.WriteString("Knowledge line " + string(rune('A'+i)) + ".\n")
			}
			original := body.String()
			const source, target = "docs/wiki/topic.md", "docs/wiki/human/topic.md"
			put(t, dir, source, original)
			gitTest(t, dir, "add", ".")
			gitTest(t, dir, "commit", "-qm", "topic")
			base := gitTest(t, dir, "rev-parse", "HEAD")
			gitTest(t, path, "checkout", "--detach", base)
			librarian := strings.Replace(original, "Knowledge line A.", "Librarian changed.", 1)
			put(t, path, source, librarian)
			commit := wikiCommit(t, r, path, base, 1, "g")
			line := "Knowledge line P."
			if conflict {
				line = "Knowledge line A."
			}
			human := strings.Replace(original, line, "Human changed.", 1)
			if err := os.Remove(filepath.Join(dir, source)); err != nil {
				t.Fatal(err)
			}
			put(t, dir, target, human)
			gitTest(t, dir, "add", "-A")
			gitTest(t, dir, "commit", "-qm", "human rename and edit")
			head := gitTest(t, dir, "rev-parse", "HEAD")
			picked, err := r.CherryPickWiki(ctx, head, commit)
			if conflict {
				checkWikiRenameConflict(t, dir, head, picked, target, err)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Replace(librarian, "Knowledge line P.", "Human changed.", 1)
			if data, err := r.FileAt(ctx, picked, target); err != nil || string(data) != want {
				t.Fatal("rename lost nonoverlapping edits", string(data), err)
			}
			if _, err := r.FileAt(ctx, picked, source); !errors.Is(err, ErrFileNotFound) {
				t.Fatal("renamed source returned", err)
			}
			if parents, err := r.CommitParents(ctx, picked); err != nil || !reflect.DeepEqual(parents, []string{head}) {
				t.Fatal("rename pick parent", parents, err)
			}
		})
	}
}
