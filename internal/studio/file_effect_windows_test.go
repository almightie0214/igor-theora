package studio

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFileCreateJunctionParentDenied(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	output, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", filepath.Join(root, "linked"), outside).CombinedOutput()
	if err != nil {
		t.Fatalf("create junction fixture: %s %v", output, err)
	}
	assertFileLinkedParentDenied(t, root, outside)
}
