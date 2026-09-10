//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/studio"
	"os"
	"path/filepath"
	"testing"
)

func readDevelopmentWorkspace(t *testing.T, root string) studio.WorktreeReceipt {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, "studio-worktree-*", "receipt.json"))
	if err != nil || len(matches) != 1 {
		t.Fatal(matches, err)
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	var workspace studio.WorktreeReceipt
	if err = json.Unmarshal(raw, &workspace); err != nil {
		t.Fatal(err)
	}
	return workspace
}
func makeDevelopmentScratch(t *testing.T, root string) string {
	t.Helper()
	path, err := os.MkdirTemp(root, "gate-scratch-")
	if err != nil {
		t.Fatal(err)
	}
	return path
}
