package studio

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProcessDirectoryRejectsAncestorGit(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := "checkout"
		if linked {
			name = "linked-worktree"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			metadata := filepath.Join(root, ".git")
			var err error
			if linked {
				err = os.WriteFile(metadata, []byte("gitdir: ../shared/worktrees/fixture\n"), 0600)
			} else {
				err = os.Mkdir(metadata, 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			nested := filepath.Join(root, "src", "nested")
			if err = os.MkdirAll(nested, 0700); err != nil {
				t.Fatal(err)
			}
			if err = processDirectory(nested); err == nil {
				t.Fatal("ancestor Git metadata accepted")
			}
		})
	}
}
