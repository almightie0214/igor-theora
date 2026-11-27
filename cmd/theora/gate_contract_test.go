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
	return strings.TrimSpace(gitText(t, ctx, dir, "hash-object", file))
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

	cleanLine := "revision: " + strings.TrimSpace(gitText(t, ctx, dir, "rev-parse", "HEAD")) + " clean\n"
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

// A repository without .gitignore keeps a clean status across gates that cache prepare outputs and graphs
// under .theora/, and a changed declaration runs only the Go test that reaches it.
func TestGateGraphSelect(t *testing.T) {
	testHome(t)
	ctx := contractContext(t)
	dir := runUpstreamRepo(t, "complete")
	repo, err := gitops.Open(ctx, dir, "main")
	designOK(t, err)
	for name, body := range map[string]string{
		"go.mod":    "module example.org/graph\n\ngo 1.21\n",
		"deps.lock": "v1\n",
		"a.go":      "package graph\n\nfunc A() int { return 1 }\n",
		"b.go":      "package graph\n\nfunc B() int { return 2 }\n",
		"a_test.go": "package graph\n\nimport \"testing\"\n\nfunc TestUsesA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal(\"A\")\n\t}\n}\n",
		"b_test.go": "package graph\n\nimport \"testing\"\n\nfunc TestUsesB(t *testing.T) {\n\tif B() != 2 {\n\t\tt.Fatal(\"B\")\n\t}\n}\n",
		"theora.gate.json": `{"prepare":[{"argv":["git","init","--quiet","deps"],"keys":["deps.lock"],"outputs":["deps"]}],
			"tests":[{"runner":"go"}]}`,
	} {
		writeTestFile(t, filepath.Join(dir, name), body)
	}
	originGit(t, repo, "add", "-A")
	originGit(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "seed graph gate")
	originGit(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	head := strings.TrimSpace(gitText(t, ctx, dir, "rev-parse", "HEAD"))
	for run := 1; run <= 2; run++ {
		checkUnchangedGraphGate(t, dir, head, run)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".gitignore")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".gitignore written: %v", err)
	}
	marker := installCheckoutHook(t, ctx, dir)
	writeTestFile(t, filepath.Join(dir, "a.go"), "package graph\n\nfunc A() int { return 1 + 0 }\n")
	code, out, stderr := invoke(t, dir, "gate")
	if code != 0 || stderr != "" || !strings.Contains(out, "TestUsesA") || strings.Contains(out, "TestUsesB") || !strings.Contains(out, "skipped: prepare cache hit\n") {
		t.Fatalf("changed declaration: code=%d stderr=%q out=%q", code, stderr, out)
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("base checkout ran a repository hook: %v", err)
	}
	if status := gitText(t, ctx, dir, "status", "--porcelain", "--untracked-files=all"); status != " M a.go\n" {
		t.Fatalf("status=%q", status)
	}
	if _, err := os.Lstat(filepath.Join(dir, "deps")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prepare link left in the checkout: %v", err)
	}
	checkCancelledGateBase(t, ctx, dir, head)
}

func gitText(t *testing.T, ctx context.Context, dir string, args ...string) string {
	t.Helper()
	git, err := openGateGit(ctx, dir)
	designOK(t, err)
	out, err := git.output(ctx, args...)
	designOK(t, err)
	return out
}

// installCheckoutHook installs a post-checkout hook and proves a plain git checkout runs it.
func installCheckoutHook(t *testing.T, ctx context.Context, dir string) string {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "hook-ran")
	hook := filepath.Join(dir, ".git", "hooks", "post-checkout")
	writeTestFile(t, hook, "#!/bin/sh\necho ran > '"+filepath.ToSlash(marker)+"'\n")
	designOK(t, os.Chmod(hook, 0755))
	control := filepath.Join(t.TempDir(), "control")
	for _, argv := range [][]string{{"git", "worktree", "add", "--detach", "--quiet", control, "HEAD"}, {"git", "worktree", "remove", "--force", control}} {
		if result, err := gate.RunCommand(ctx, dir, argv, gate.Options{}); err != nil {
			t.Fatalf("%q: %v %s", argv, err, result.Stderr)
		}
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("control checkout did not run the hook: %v", err)
	}
	designOK(t, os.Remove(marker))
	return marker
}

// A base checkout cancelled after its claim leaves neither the checkout nor its ownership record.
func checkCancelledGateBase(t *testing.T, ctx context.Context, dir, head string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "theora.gate.json"))
	designOK(t, err)
	definition, err := config.ParseGate(data)
	designOK(t, err)
	git, err := openGateGit(ctx, dir)
	designOK(t, err)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := gateBaseGraph(cancelled, git, dir, head, definition); err == nil {
		t.Fatal("cancelled base checkout succeeded")
	}
	entries, err := os.ReadDir(filepath.Join(dir, ".theora", "tmp"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), "gate-base") {
			t.Fatalf("cancelled base checkout left %s", entry.Name())
		}
	}
	if worktrees := gitText(t, ctx, dir, "worktree", "list", "--porcelain"); strings.Count(worktrees, "worktree ") != 1 {
		t.Fatalf("worktrees=%q", worktrees)
	}
}

// The first run builds the prepare cache and the second hits it; neither has a change to select tests from.
func checkUnchangedGraphGate(t *testing.T, dir, head string, run int) {
	t.Helper()
	cleanLine := "revision: " + head + " clean\n"
	prepared := "argv: [\"git\" \"init\" \"--quiet\" \"deps\"]\nexit code: 0\n"
	code, out, stderr := invoke(t, dir, "gate")
	if code != 0 || stderr != "" || !strings.HasPrefix(out, cleanLine) || !strings.HasSuffix(out, cleanLine) || !strings.Contains(out, "skipped: no affected tests\n") {
		t.Fatalf("run %d: code=%d stderr=%q out=%q", run, code, stderr, out)
	}
	if hit := strings.Contains(out, "skipped: prepare cache hit\n"); hit != (run == 2) || strings.Contains(out, prepared) != (run == 1) {
		t.Fatalf("run %d prepare: out=%q", run, out)
	}
}
