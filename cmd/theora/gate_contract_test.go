package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func caseGateCommandWithoutFile(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	code, out, stderr := invoke(t, dir, "gate")
	if code != 0 || out != "theora.gate.json 없음: 검사 없음\n" || stderr != "" {
		t.Fatalf("absent gate: %d %q %q", code, out, stderr)
	}
	for _, data := range []string{`{`, `{"commands":[]}`} {
		writeTestFile(t, filepath.Join(dir, "theora.gate.json"), data)
		code, out, stderr = invoke(t, dir, "gate")
		if code != 2 || out != "" || !strings.Contains(stderr, "parse theora.gate.json") {
			t.Fatalf("invalid gate: %d %q %q", code, out, stderr)
		}
	}
}

func caseGateChangedAndAll(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	dir := runUpstreamRepo(t, "complete")
	repo, err := gitops.Open(ctx, dir, "main")
	designOK(t, err)
	writeTestFile(t, filepath.Join(dir, "keep.txt"), "base\n")
	writeTestFile(t, filepath.Join(dir, "removed.txt"), "gone\n")
	writeTestFile(t, filepath.Join(dir, "docs", "note.md"), "doc\n")
	originGit(t, repo, "add", "-A")
	originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "seed")
	originGit(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")

	// Modify keep.txt, delete removed.txt, add untracked web/app.ts.
	writeTestFile(t, filepath.Join(dir, "keep.txt"), "edited\n")
	if err := os.Remove(filepath.Join(dir, "removed.txt")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "web", "app.ts"), "export const x = 1;\n")

	changed, err := gateChangedFiles(ctx, dir)
	wantChanged := []gate.FileChange{
		{Status: "M", Path: "keep.txt"},
		{Status: "D", Path: "removed.txt"},
		{Status: "M", Path: "web/app.ts"},
	}
	if err != nil || !reflect.DeepEqual(changed, wantChanged) {
		t.Fatalf("gateChangedFiles = %#v, %v; want %#v", changed, err, wantChanged)
	}

	tracked, err := gateTrackedFiles(ctx, dir)
	wantTracked := []gate.FileChange{
		{Status: "M", Path: "docs/note.md"},
		{Status: "M", Path: "keep.txt"},
		{Status: "M", Path: "removed.txt"},
	}
	if err != nil || !reflect.DeepEqual(tracked, wantTracked) {
		t.Fatalf("gateTrackedFiles = %#v, %v; want %#v", tracked, err, wantTracked)
	}

	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{
		"commands": [
			{"argv": ["git", "rev-parse", "--is-inside-work-tree"], "paths": ["docs/**"]},
			{"argv": ["git", "hash-object", "{changed-file}"], "paths": ["web/**"]}
		]
	}`)
	code, out, stderr := invoke(t, dir, "gate")
	wantChangedBlob := gitBlobHash(t, ctx, dir, "M\tweb/app.ts\n")
	if code != 0 || stderr != "" || !strings.Contains(out, "skipped: no matching changes\n") || !strings.Contains(out, wantChangedBlob) {
		t.Fatalf("theora gate: code=%d stderr=%q out=%q (want blob %s)", code, stderr, out, wantChangedBlob)
	}
	code, out, stderr = invoke(t, dir, "gate", "--all")
	wantAllBlob := gitBlobHash(t, ctx, dir, "M\tdocs/note.md\nM\tkeep.txt\nM\tremoved.txt\n")
	if code != 0 || stderr != "" || strings.Contains(out, "skipped: no matching changes") || !strings.Contains(out, wantAllBlob) {
		t.Fatalf("theora gate --all: code=%d stderr=%q out=%q (want blob %s)", code, stderr, out, wantAllBlob)
	}
}

func gitBlobHash(t *testing.T, ctx context.Context, dir, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "blob.txt")
	writeTestFile(t, file, content)
	out, err := gateGitOutput(ctx, dir, "hash-object", file)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}
