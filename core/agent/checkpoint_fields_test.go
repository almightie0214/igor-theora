package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCheckpointChangedFilesEmpty(t *testing.T) {
	t.Parallel()
	s, _ := compactionSpec(t, 500000, 100)
	clean, err := checkpointMechanical(context.Background(), s, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if clean.ChangedFiles == nil || len(clean.ChangedFiles) != 0 {
		t.Fatalf("clean changed_files=%#v", clean.ChangedFiles)
	}
	encoded, err := json.Marshal(struct {
		ChangedFiles []string `json:"changed_files"`
	}{clean.ChangedFiles})
	if err != nil || string(encoded) != `{"changed_files":[]}` {
		t.Fatalf("encoded=%s err=%v", encoded, err)
	}
	if err := os.WriteFile(filepath.Join(s.Worktree, "file.txt"), []byte("ahead\n"), 0600); err != nil {
		t.Fatal(err)
	}
	toolGit(t, s.Worktree, "add", "file.txt")
	toolGit(t, s.Worktree, "commit", "-qm", "ahead")
	var stat strings.Builder
	if err := readGit(context.Background(), s.Worktree, &stat, "diff", "--stat", "--no-ext-diff", "--no-textconv", "--end-of-options", s.BaseCommit, "--"); err != nil {
		t.Fatal(err)
	}
	if stat.Len() == 0 || !strings.Contains(stat.String(), "file.txt") {
		t.Fatalf("stat=%q", stat.String())
	}
	committed, err := checkpointMechanical(context.Background(), s, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(committed.ChangedFiles, []string{"", stat.String()}) {
		t.Fatalf("committed changed_files=%#v", committed.ChangedFiles)
	}
}
