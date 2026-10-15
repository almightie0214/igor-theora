package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func configProject(t *testing.T, dir string) {
	if err := initialize(arguments{project: dir, branch: "main"}, dir); err != nil {
		t.Fatal(err)
	}
	if err := draftGate(dir, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func outsideRepoDir(t *testing.T) string {
	// Use the original user cache, not the isolated HOME inside the gate TMP.
	dir, err := os.MkdirTemp(startCache, "theora-project-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func TestProjectFixturesWithoutGit(t *testing.T) {
	t.Run("no-git", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if path, err := exec.LookPath("git"); err == nil {
			t.Fatalf("git is still available: %s", path)
		}
		t.Run("store", func(t *testing.T) {
			dir, _ := projectStore(t)
			if _, err := os.Stat(filepath.Join(dir, ".theora", "config", "theora.json")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
				t.Fatalf("configuration created a repository: %v", err)
			}
			_, registry, err := projectRegistryRead()
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range registry.Projects {
				if entry.Path == dir {
					t.Fatal("configuration registered the fixture", entry)
				}
			}
		})
		t.Run("gate-draft", func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.org/test\n")
			configProject(t, dir)
			if _, err := os.Stat(filepath.Join(dir, "theora.gate.json")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
				t.Fatalf("gate draft created a repository: %v", err)
			}
		})
	})
	t.Run("git", func(t *testing.T) {
		dir := gitProject(t)
		if count := projectGitText(t, dir, "rev-list", "--count", "HEAD"); count != "2" {
			t.Fatalf("commit count=%s, want 2", count)
		}
		if subjects := projectGitText(t, dir, "log", "--format=%s"); strings.Contains(subjects, "Theora project add") {
			t.Fatal("fixture invoked project add", subjects)
		}
	})
	t.Run("outside", func(t *testing.T) {
		dir := outsideRepoDir(t)
		cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("outside directory inherited a repository: %s", output)
		} else if _, ok := err.(*exec.ExitError); !ok {
			t.Fatal(err)
		}
	})
}

func TestTestTempIsInherited(t *testing.T) {
	dir := os.TempDir()
	if dir != startTemp {
		t.Fatalf("test TMP=%q, started with %q", dir, startTemp)
	}
	if rel, err := filepath.Rel(startCache, dir); err == nil && strings.HasPrefix(rel, "theora-tests-") {
		t.Fatalf("test TMP is under the user cache: %s", dir)
	}
	t.Logf("inherited TMP: %s", dir)
}
