package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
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

func caseGateJUnitCleanup(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	dir := runUpstreamRepo(t, "complete")
	repo, err := gitops.Open(ctx, dir, "main")
	designOK(t, err)
	writeTestFile(t, filepath.Join(dir, "out", "keep.txt"), "keep\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{
		"affected": ["go", "run", "./cmd/affected"],
		"commands": [
			{"argv": ["git", "status", "--porcelain", "out/junit.xml"], "junit": {"path": "out/junit.xml", "root": "out"}},
			{"argv": ["git", "config", "--file", "out/junit.xml", "junit.written", "1"], "junit": {"path": "out/junit.xml", "root": "out"}}
		]
	}`)
	originGit(t, repo, "add", "-A")
	originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "seed junit gate")
	originGit(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")

	head, err := gateGitOutput(ctx, dir, "rev-parse", "HEAD")
	designOK(t, err)
	cleanLine := "revision: " + strings.TrimSpace(head) + " clean\n"
	junitPath := filepath.Join(dir, "out", "junit.xml")

	for _, args := range [][]string{{"gate"}, {"gate", "--all"}} {
		writeTestFile(t, junitPath, "<testsuite><testcase classname=\"stale\" name=\"old\"><failure/></testcase></testsuite>\n")
		code, out, stderr := invoke(t, dir, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v with stale junit: code=%d stderr=%q out=%q", args, code, stderr, out)
		}
		if strings.Contains(out, "?? out/junit.xml") {
			t.Fatalf("%v did not remove stale junit before command: out=%q", args, out)
		}
		if _, err := os.Stat(junitPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%v left junit report behind: stat err=%v", args, err)
		}
		if !strings.HasSuffix(out, cleanLine) {
			t.Fatalf("%v final revision not clean: out=%q (want suffix %q)", args, out, cleanLine)
		}

		code, out, stderr = invoke(t, dir, args...)
		if code != 0 || stderr != "" || !strings.HasPrefix(out, cleanLine) || !strings.HasSuffix(out, cleanLine) {
			t.Fatalf("%v clean run did not stay clean: code=%d stderr=%q out=%q", args, code, stderr, out)
		}
		if _, err := os.Stat(junitPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%v clean run left junit report behind: stat err=%v", args, err)
		}
	}

	def := config.Gate{
		Affected: []string{"go", "run", "./cmd/affected"},
		Commands: []config.GateCommand{
			{Argv: []string{"cmd"}, Paths: []string{"web/**"}, JUnit: &config.GateJUnit{Path: "out/junit.xml", Root: "web"}},
		},
	}
	wantOpts := gate.Options{
		Affected: []string{"go", "run", "./cmd/affected"},
		CommandOptions: []gate.CommandOptions{
			{Paths: []string{"web/**"}, JUnit: &gate.JUnitOptions{Path: "out/junit.xml", Root: "web"}},
		},
	}
	if gotOpts := engine.GateOptions(def); !reflect.DeepEqual(gotOpts, wantOpts) {
		t.Fatalf("engine.GateOptions = %#v, want %#v", gotOpts, wantOpts)
	}
}
