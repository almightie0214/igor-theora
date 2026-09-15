package studio

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestProcessRepositoryScratchWithSeparateWorkspace(t *testing.T) {
	repository := t.TempDir()
	if err := os.Mkdir(filepath.Join(repository, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	scratch := filepath.Join(repository, ".theora", "scratch", "run")
	if err := os.MkdirAll(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	scope := ExecutionScope{Workspace: t.TempDir(), Scratch: scratch}
	if err := validateProcessDirectories(context.Background(), scope, nil); err != nil {
		t.Fatalf("approved repository-local scratch rejected: %v", err)
	}
	scope.Workspace = repository
	if err := validateProcessDirectories(context.Background(), scope, nil); err == nil {
		t.Fatal("unowned Git workspace accepted")
	}
}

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
			if err = processDirectory(nested, true); err == nil {
				t.Fatal("ancestor Git metadata accepted")
			}
			if err = processDirectory(nested, false); err != nil {
				t.Fatalf("repository-local scratch rejected: %v", err)
			}
		})
	}
}

func TestProcessScratchDirectoryValidation(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"relative", filepath.Join(root, "missing"), file} {
		if err := processDirectory(path, false); err == nil {
			t.Errorf("invalid scratch accepted: %q", path)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := processDirectory(link, false); err == nil {
		t.Fatal("scratch symlink accepted")
	}
}
