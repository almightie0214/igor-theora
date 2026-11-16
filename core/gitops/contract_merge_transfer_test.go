package gitops

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func checkStageFilesFrom(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	ctx := context.Background()
	put(t, dir, "modified", "original\n")
	put(t, dir, "deleted", "original\n")
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "stage comparison base")
	from := gitTest(t, dir, "rev-parse", "HEAD")
	path := taskTree(t, r, dir, from)
	put(t, path, "committed", "committed change\n")
	capture(t, r, path, 1)
	put(t, path, "modified", "uncommitted change\n")
	put(t, path, "untracked", "untracked change\n")
	if err := os.Remove(filepath.Join(path, "deleted")); err != nil {
		t.Fatal(err)
	}
	files, err := r.StageFiles(ctx, path, from)
	if err != nil || !reflect.DeepEqual(files, []string{"committed", "modified", "untracked"}) {
		t.Fatal("files changed since base", files, err)
	}
	for name, want := range map[string]string{"committed": "committed change\n", "modified": "uncommitted change\n", "untracked": "untracked change\n"} {
		data, err := r.StagedData(ctx, path, name)
		if err != nil || string(data) != want {
			t.Fatal("staged worktree content", name, string(data), err)
		}
	}
	for _, invalid := range []string{"", "HEAD", "--bad", strings.Repeat("0", len(from))} {
		if files, err := r.StageFiles(ctx, path, invalid); err == nil || files != nil {
			t.Fatal("invalid comparison commit accepted", invalid, files, err)
		}
	}
}

func checkMergeBoundaries(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "candidate\n")
	candidate := capture(t, r, path, 1)
	integration, err := r.PrepareGoalDesign(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := r.Merge(ctx, integration, candidate, candidate); err != nil || same != candidate {
		t.Fatal("same head merge", same, err)
	}
	if _, err := r.Merge(ctx, integration, candidate, base); err == nil {
		t.Fatal("older candidate accepted")
	}
	if gitTest(t, integration, "rev-parse", "HEAD") != candidate || gitTest(t, integration, "status", "--porcelain") != "" {
		t.Fatal("same or older candidate changed integration")
	}
	put(t, dir, "file", "upstream\n")
	gitTest(t, dir, "commit", "-qam", "upstream")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	_, err = r.Merge(ctx, integration, head, candidate)
	var conflict *ErrMergeConflict
	if !errors.As(err, &conflict) || !reflect.DeepEqual(conflict.Files, []string{"file"}) {
		t.Fatal("merge conflict not distinguished", err)
	}
	if gitTest(t, integration, "rev-parse", "HEAD") != head || gitTest(t, integration, "status", "--porcelain") != "" || gitTest(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("conflicting merge not aborted or user head changed")
	}
}

func checkMixedConflictCapture(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	ctx := context.Background()
	put(t, dir, "shared.txt", "old\n")
	gitTest(t, dir, "add", ".")
	gitTest(t, dir, "commit", "-qm", "shared base")
	base := gitTest(t, dir, "rev-parse", "HEAD")
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "candidate\n")
	candidate := capture(t, r, path, 1)
	put(t, dir, "file", "upstream\n")
	put(t, dir, "shared.txt", "changed\n")
	put(t, dir, "added.txt", "added\n")
	gitTest(t, dir, "add", ".")
	gitTest(t, dir, "commit", "-qm", "mixed upstream")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	for range 2 {
		files, err := r.MergeHead(ctx, path, head)
		if err != nil || !reflect.DeepEqual(files, []string{"file"}) || !r.PendingMerge(ctx, path) {
			t.Fatal("pending conflict", files, err)
		}
	}
	for name, want := range map[string]string{"shared.txt": "changed\n", "added.txt": "added\n"} {
		if data, err := os.ReadFile(filepath.Join(path, name)); err != nil || string(data) != want {
			t.Fatal("nonconflicting edit lost", name, string(data), err)
		}
	}
	data, err := os.ReadFile(filepath.Join(path, "file"))
	want := "<<<<<<< HEAD\ncandidate\n=======\nupstream\n>>>>>>> " + head + "\n"
	if err != nil || string(data) != want {
		t.Fatal("conflict marker sides", string(data), err)
	}
	if files, err := r.ConflictFiles(ctx, path); err != nil || !reflect.DeepEqual(files, []string{"file"}) {
		t.Fatal("conflict files", files, err)
	}
	checkMixedCaptureResult(t, r, path, base, candidate, head)
}

func checkMixedCaptureResult(t *testing.T, r *Repo, path, base, candidate, head string) {
	ctx := context.Background()
	put(t, path, "file", "resolved\n")
	merged := capture(t, r, path, 2)
	if parents, err := r.CommitParents(ctx, merged); err != nil || !reflect.DeepEqual(parents, []string{candidate, head}) || r.PendingMerge(ctx, path) {
		t.Fatal("mixed merge parents or pending state", parents, err)
	}
	if names, err := r.ChangedFiles(ctx, base, merged); err != nil || !reflect.DeepEqual(names, []string{"added.txt", "file", "shared.txt"}) {
		t.Fatal("mixed capture files", names, err)
	}
	for name, want := range map[string]string{"file": "resolved\n", "shared.txt": "changed\n", "added.txt": "added\n"} {
		if data, err := r.FileAt(ctx, merged, name); err != nil || string(data) != want {
			t.Fatal("mixed capture blob", name, string(data), err)
		}
	}
}

func checkMergedTree(t *testing.T, r *Repo, path, commit string) {
	for name, want := range map[string]string{"file": "base\n", "candidate": "candidate\n", "main-file": "main\n"} {
		if data, err := r.FileAt(context.Background(), commit, name); err != nil || string(data) != want {
			t.Fatal("merged blob", name, string(data), err)
		}
		if data, err := os.ReadFile(filepath.Join(path, name)); err != nil || string(data) != want {
			t.Fatal("merged checkout", name, string(data), err)
		}
	}
}

func checkCleanHeadResult(t *testing.T, r *Repo, path, base, head string) {
	ctx := context.Background()
	merged, err := r.WorktreeHead(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if parents, err := r.CommitParents(ctx, merged); err != nil || !reflect.DeepEqual(parents, []string{base, head}) {
		t.Fatal("clean task merge parents", parents, err)
	}
	if files, err := r.MergeHead(ctx, path, head); err != nil || files != nil {
		t.Fatal("repeated clean merge", files, err)
	}
	if again, err := r.WorktreeHead(ctx, path); err != nil || again != merged {
		t.Fatal("repeat made another merge", again, err)
	}
	if dirty, err := r.Dirty(ctx, path); err != nil || dirty {
		t.Fatal("clean merge dirty", dirty, err)
	}
}

func datedCommit(t *testing.T, r *Repo, tree, message string, order int, parents ...string) string {
	date := fmt.Sprintf("%d +0000", 1000000000+order)
	args := []string{"-c", "user.name=Test", "-c", "user.email=test@local", "commit-tree", tree, "-m", message}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	out, err := r.run(context.Background(), r.path, nil, []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func checkUpstreamLogGraphAndLimit(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	tree := gitTest(t, dir, "rev-parse", base+"^{tree}")
	left := datedCommit(t, r, tree, "Left change\n\nignored summary line", 1, base)
	right := datedCommit(t, r, tree, "Right change", 2, base)
	merged := datedCommit(t, r, tree, "Merge task candidate", 3, left, right)
	for _, tc := range []struct {
		from string
		want []string
	}{
		{base, []string{"Merge task candidate", "Right change", "Left change"}},
		{left, []string{"Merge task candidate", "Right change"}},
		{merged, nil},
	} {
		lines, err := r.UpstreamLog(ctx, tc.from, merged)
		if err != nil {
			t.Fatal(err)
		}
		var messages []string
		for _, line := range lines {
			id, message, ok := strings.Cut(line, " ")
			if _, err := hex.DecodeString(id); err != nil || !ok || len(id) != 12 {
				t.Fatal("log object prefix", line, err)
			}
			messages = append(messages, message)
		}
		if !reflect.DeepEqual(messages, tc.want) {
			t.Fatal("graph log", messages, tc.want)
		}
	}
	head := base
	for i := 0; i < 51; i++ {
		head = datedCommit(t, r, tree, fmt.Sprintf("History %02d", i), i+1, head)
	}
	lines, err := r.UpstreamLog(ctx, base, head)
	if err != nil || len(lines) != 50 || !strings.HasSuffix(lines[0], " History 50") || !strings.HasSuffix(lines[49], " History 01") {
		t.Fatal("log bound", lines, err)
	}
}
