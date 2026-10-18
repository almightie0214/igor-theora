package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPathBoundary(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, outside, filepath.Join(spec.Worktree, "outside"))
	if err := os.Mkdir(filepath.Join(spec.Worktree, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, filepath.Join(spec.Worktree, ".git"), filepath.Join(spec.Worktree, "alias"))
	for _, path := range []string{"../secret", filepath.Join(outside, "secret"), "/absolute", "C:\\absolute", "outside/secret", ".git/config", ".theora/x", ".GIT/config", ".THEORA/x", "alias/config", "nested/../file"} {
		for _, name := range []string{"read_file", "write_file", "delete_file", "edit_file", "list_dir"} {
			args := map[string]any{"path": path}
			if name == "write_file" {
				args["content"] = "bad"
			}
			if name == "edit_file" {
				args["old"] = "private"
				args["new"] = "bad"
			}
			out, denied := invokeTool(t, spec, name, args)
			if !denied {
				t.Fatalf("%s %q accepted: %s", name, path, out)
			}
		}
	}
	actual, err := os.ReadFile(filepath.Join(outside, "secret"))
	if err != nil || string(actual) != "private" {
		t.Fatalf("outside changed: %s %v", actual, err)
	}
}

func toolDirectoryLink(t *testing.T, target, link string) {
	if err := os.Symlink(target, link); err == nil {
		return
	}
	// Windows without symlink privilege still supports directory junctions.
	output, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Fatalf("create directory link: %s %v", output, err)
	}
}
