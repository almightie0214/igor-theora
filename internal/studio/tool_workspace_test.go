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
	if _, err := workspaceTool(context.Background(), root, ToolCall{Tool: "workspace.write", Path: "link", Content: []byte("changed")}); err == nil {
		t.Fatal("hardlink overwritten")
	}
	data, err := os.ReadFile(outside)
	if err != nil || string(data) != "secret" {
		t.Fatal("outside modified", err)
	}
	if err = os.Symlink(outside, filepath.Join(root, "symlink")); err != nil {
		t.Skipf("native symlink unavailable: %v", err)
	}
	if _, err = workspaceTool(context.Background(), root, ToolCall{Tool: "workspace.read", Path: "symlink"}); err == nil {
		t.Fatal("symlink escaped")
	}
}
