package studio

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceLinksAndCreateOnly(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Link(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := workspaceTool(root, ToolCall{Tool: "workspace.write", Path: "link", Content: []byte("changed")}); err == nil {
		t.Fatal("hardlink overwritten")
	}
	data, err := os.ReadFile(outside)
	if err != nil || string(data) != "secret" {
		t.Fatal("outside modified", err)
	}
	if err = os.Symlink(outside, filepath.Join(root, "symlink")); err != nil {
		t.Skipf("native symlink unavailable: %v", err)
	}
	if _, err = workspaceTool(root, ToolCall{Tool: "workspace.read", Path: "symlink"}); err == nil {
		t.Fatal("symlink escaped")
	}
}

func TestWorkspaceNestedParents(t *testing.T) {
	workspace := t.TempDir()
	if _, err := workspaceTool(workspace, ToolCall{Tool: "workspace.write", Path: "write/a/file", Content: []byte("write")}); err != nil {
		t.Fatal(err)
	}
	if _, err := patchWorkspace(context.Background(), workspace, []PatchFile{{Path: "patch/b/file", Operation: "create", Content: "patch"}}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"write/a/file": "write", "patch/b/file": "patch"} {
		got, err := os.ReadFile(filepath.Join(workspace, path))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q %v", path, got, err)
		}
	}
}
