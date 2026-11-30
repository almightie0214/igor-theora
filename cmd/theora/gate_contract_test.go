package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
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

func caseGateCommandIgnoredKeys(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{
		"unread": true,
		"commands": [{"argv": ["git", "--version"], "extra": 1}]
	}`)
	code, out, stderr := invoke(t, dir, "gate")
	revLine, rest, ok := strings.Cut(out, "\n")
	wantAfterRev := "ignored unknown key in theora.gate.json: unread\n" +
		"ignored unknown key in theora.gate.json: commands[0].extra\n" +
		"argv: [\"git\" \"--version\"]\n"
	if code != 0 || stderr != "" || !ok || !strings.HasPrefix(revLine, "revision: ") || !strings.HasPrefix(rest, wantAfterRev) {
		t.Fatalf("gate with unknown keys: code=%d stderr=%q out=%q\nwant after revision=%q", code, stderr, out, wantAfterRev)
	}

	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[["git","--version"]]}`)
	code, out, stderr = invoke(t, dir, "gate")
	revLine, rest, ok = strings.Cut(out, "\n")
	wantCleanAfterRev := "argv: [\"git\" \"--version\"]\n"
	if code != 0 || stderr != "" || !ok || !strings.HasPrefix(revLine, "revision: ") || !strings.HasPrefix(rest, wantCleanAfterRev) || strings.Contains(out, "ignored unknown key in theora.gate.json:") {
		t.Fatalf("clean gate: code=%d stderr=%q out=%q", code, stderr, out)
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
		Commands: []config.GateCommand{
			{Argv: []string{"cmd"}, Paths: []string{"web/**"}, JUnit: &config.GateJUnit{Path: "out/junit.xml", Root: "web"}},
		},
	}
	wantOpts := gate.Options{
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

func seedWorkspaceProject(t *testing.T, dir, libRet string) {
	t.Helper()
	prepScript := `import fs from 'node:fs';
import path from 'node:path';
const wd = process.cwd();
fs.mkdirSync(path.join(wd, 'node_modules', 'ext'), { recursive: true });
fs.writeFileSync(path.join(wd, 'node_modules', 'ext', 'package.json'), JSON.stringify({ name: 'ext', type: 'module', types: './index.d.ts', exports: './index.mjs', peerDependencies: { wslib: '*' } }));
fs.writeFileSync(path.join(wd, 'node_modules', 'ext', 'index.d.ts'), 'export declare function extTag(): string;\n');
fs.writeFileSync(path.join(wd, 'node_modules', 'ext', 'index.mjs'), 'import { greet } from "wslib"; export function extTag() { return "cached-ext:" + greet(); }\n');
fs.mkdirSync(path.join(wd, 'node_modules', 'unrelated'), { recursive: true });
fs.writeFileSync(path.join(wd, 'node_modules', 'unrelated', 'package.json'), JSON.stringify({ name: 'unrelated', type: 'module', types: './index.d.ts', exports: './index.mjs' }));
fs.writeFileSync(path.join(wd, 'node_modules', 'unrelated', 'index.d.ts'), 'export declare function unrelatedTag(): string;\n');
fs.writeFileSync(path.join(wd, 'node_modules', 'unrelated', 'index.mjs'), 'export function unrelatedTag() { return "linked-unrelated"; }\n');
const dst = path.join(wd, 'node_modules', 'wslib');
try {
  fs.symlinkSync(path.join('..', 'packages', 'lib'), dst, process.platform === 'win32' ? 'junction' : 'dir');
} catch {
  fs.symlinkSync(path.join(wd, 'packages', 'lib'), dst, 'junction');
}
`
	writeTestFile(t, filepath.Join(dir, "package-lock.json"), `{"lockfileVersion":3}`)
	writeTestFile(t, filepath.Join(dir, "prep.mjs"), prepScript)
	writeTestFile(t, filepath.Join(dir, "package.json"), `{"type":"module","workspaces":["packages/*"]}`)
	writeTestFile(t, filepath.Join(dir, "tsconfig.json"), `{"compilerOptions":{"module":"ESNext","moduleResolution":"Bundler","target":"ES2022","allowJs":true,"checkJs":false}}`)
	writeTestFile(t, filepath.Join(dir, "packages", "lib", "package.json"), `{"name":"wslib","type":"module","exports":"./index.mjs"}`)
	writeTestFile(t, filepath.Join(dir, "packages", "lib", "index.mjs"), "export function greet() { return '"+libRet+"'; }\n")
	writeTestFile(t, filepath.Join(dir, "packages", "app", "app.test.mjs"), `import assert from 'node:assert/strict';
import test from 'node:test';
import { greet } from 'wslib';
import { extTag } from 'ext';
import { unrelatedTag } from 'unrelated';
test('uses workspace lib', () => {
  assert.equal(greet(), '`+libRet+`');
  assert.equal(extTag(), 'cached-ext:`+libRet+`');
  assert.equal(unrelatedTag(), 'linked-unrelated');
});
test('unrelated', () => {
  assert.equal(1, 1);
});`)
}

func runWorkspacePreparedSelect(t *testing.T, ctx context.Context, dir, cacheDir, graphCache string, def config.Gate, baseGraph *codegraph.Graph, wantSkipped string) {
	t.Helper()
	res, cleanup, err := gate.Prepare(ctx, dir, engine.GateOptions(def).Prepare, gate.Options{PrepareCacheDir: cacheDir})
	designOK(t, err)
	defer func() { designOK(t, cleanup()) }()
	if len(res) != 1 || res[0].Skipped != wantSkipped {
		t.Fatalf("%s prepare = %+v; want skipped=%q", dir, res, wantSkipped)
	}
	if ok, lerr := fileio.IsDirLink(filepath.Join(dir, "node_modules", "wslib")); lerr != nil || !ok {
		t.Fatalf("%s workspace link missing: ok=%v err=%v", dir, ok, lerr)
	}
	if ok, lerr := fileio.IsDirLink(filepath.Join(dir, "node_modules", "unrelated")); lerr != nil || !ok {
		t.Fatalf("%s unrelated package must stay a dir link: ok=%v err=%v", dir, ok, lerr)
	}
	if ok, lerr := fileio.IsDirLink(filepath.Join(dir, "node_modules", "ext")); lerr != nil || ok {
		t.Fatalf("%s workspace-dependent ext must be materialized: ok=%v err=%v", dir, ok, lerr)
	}
	selected, err := engine.SelectTests(ctx, engine.TestSelection{
		Root: dir, CacheDir: graphCache, Definition: def,
		Prepared:  engine.PreparedLinks{CacheDir: cacheDir, Items: def.Prepare},
		Changes:   []string{"packages/lib/index.mjs"},
		BaseGraph: func(context.Context) (*codegraph.Graph, error) { return baseGraph, nil },
	})
	designOK(t, err)
	if len(selected) != 1 || len(selected[0].Cases) != 1 || selected[0].Cases[0].Name != "uses workspace lib" {
		t.Fatalf("%s selected tests = %+v", dir, selected)
	}
	runOpts := engine.GateOptions(def)
	runOpts.Prepared, runOpts.PreparedResults, runOpts.Tests, runOpts.TempDir = true, res, selected, t.TempDir()
	report, err := gate.Run(ctx, dir, nil, runOpts)
	if err != nil || !report.Passed {
		t.Fatalf("%s gate.Run = %+v, err=%v", dir, report, err)
	}
}

// TestGateWorkspacePrepareGraphAndRun verifies end-to-end prepare -> codegraph -> select -> node-test
// on a workspace project where worktree A builds the prepare cache and is deleted before worktree B reuses it.
func TestGateWorkspacePrepareGraphAndRun(t *testing.T) {
	ctx := contractContext(t)
	cacheDir, graphCache := filepath.Join(t.TempDir(), "prepare"), filepath.Join(t.TempDir(), "codegraph")
	def := config.Gate{
		Prepare: []config.GatePrepare{{Argv: []string{"node", "prep.mjs"}, Keys: []string{"package-lock.json"}, Outputs: []string{"node_modules"}}},
		Tests:   []config.GateTest{{Runner: "node-test", Dir: "packages/app"}},
	}
	wtA := filepath.Join(t.TempDir(), "wt-a")
	seedWorkspaceProject(t, wtA, "v1")
	resA, cleanA, err := gate.Prepare(ctx, wtA, engine.GateOptions(def).Prepare, gate.Options{PrepareCacheDir: cacheDir})
	designOK(t, err)
	if len(resA) != 1 || resA[0].Skipped != "" {
		t.Fatalf("wtA prepare = %+v", resA)
	}
	baseGraph, err := engine.BuildGraph(ctx, wtA, graphCache, def, engine.PreparedLinks{CacheDir: cacheDir, Items: def.Prepare}, codegraph.BuildOptions{})
	designOK(t, err)
	designOK(t, cleanA())
	designOK(t, os.RemoveAll(wtA))

	// Worktree B hits cache after wtA is deleted; wtC verifies standalone in-project .theora/prepare archive.
	wtB := filepath.Join(t.TempDir(), "wt-b")
	seedWorkspaceProject(t, wtB, "v2")
	runWorkspacePreparedSelect(t, ctx, wtB, cacheDir, graphCache, def, baseGraph, "prepare cache hit")

	wtC := filepath.Join(t.TempDir(), "wt-c")
	seedWorkspaceProject(t, wtC, "v3")
	runWorkspacePreparedSelect(t, ctx, wtC, filepath.Join(wtC, ".theora", "prepare"), filepath.Join(wtC, ".theora", "codegraph"), def, baseGraph, "")
}

// TestGateGoNonExecutableEndToEnd verifies codegraph -> engine.SelectTests -> real go test
// with doc-only Examples (no Output comment) and inactive build-tag tests.
func TestGateGoNonExecutableEndToEnd(t *testing.T) {
	ctx := contractContext(t)
	baseFiles := map[string]string{
		"go.mod": "module example.org/e2e\n\ngo 1.26\n",
		"a.go":   "package e2e\n\nfunc A() int { return 1 }\n",
		"a_test.go": `package e2e
import (
	"fmt"
	"testing"
)
func TestA(t *testing.T) {
	if A() != 1 { t.Fatal("A") }
}
func ExampleA_doc() {
	fmt.Println(A())
}
func ExampleA_exec() {
	fmt.Println(A())
	// Output: 1
}`,
		"ignored_test.go":   "//go:build ignore\n\npackage e2e\nimport \"testing\"\nfunc TestIgnored(t *testing.T) { _ = A() }\n",
		"not_integ_test.go": "//go:build !integration\n\npackage e2e\nimport \"testing\"\nfunc TestNotInteg(t *testing.T) { _ = A() }\n",
	}
	writeFiles := func(files map[string]string) string {
		dir := t.TempDir()
		for rel, body := range files {
			writeTestFile(t, filepath.Join(dir, filepath.FromSlash(rel)), body)
		}
		return dir
	}
	def := config.Gate{Tests: []config.GateTest{{Runner: "go"}}}
	baseDir := writeFiles(baseFiles)
	baseGraph, err := engine.BuildGraph(ctx, baseDir, "", def, engine.PreparedLinks{}, codegraph.BuildOptions{})
	designOK(t, err)

	// Editing A() under GOFLAGS=-tags=integration selects only executable TestA and ExampleA_exec
	// (excluding doc-only ExampleA_doc, //go:build ignore, and //go:build !integration), and real go test passes.
	candFiles := map[string]string{}
	for k, v := range baseFiles {
		candFiles[k] = v
	}
	candFiles["a.go"] = "package e2e\n\nfunc A() int { return 1 + 0 }\n"
	candDir := writeFiles(candFiles)
	env := map[string]string{"GOFLAGS": "-tags=integration"}
	selected, err := engine.SelectTests(ctx, engine.TestSelection{
		Root: candDir, Definition: def, Env: env, Changes: []string{"a.go"},
		BaseGraph: func(context.Context) (*codegraph.Graph, error) { return baseGraph, nil },
	})
	designOK(t, err)
	report, err := gate.Run(ctx, candDir, nil, gate.Options{TempDir: t.TempDir(), Env: env, Tests: selected})
	if err != nil || !report.Passed || len(report.Commands) != 1 || report.Commands[0].TestReport == nil || !report.Commands[0].TestReport.Completed {
		t.Fatalf("real go test after codegraph selection = %+v, err=%v", report, err)
	}
	wantPassed := []string{".::ExampleA_exec", ".::TestA"}
	if !reflect.DeepEqual(report.Commands[0].TestReport.Passed, wantPassed) {
		t.Fatalf("passed = %v; want %v", report.Commands[0].TestReport.Passed, wantPassed)
	}
	checkGoSkipAndMalformedBuildEndToEnd(t, ctx)
}

func selectAndRunGoFixture(t *testing.T, ctx context.Context, baseGraph *codegraph.Graph, def config.Gate, env map[string]string, goMod, fooBody string) ([]gate.TestOption, gate.Report, error) {
	t.Helper()
	cand := t.TempDir()
	writeTestFile(t, filepath.Join(cand, "go.mod"), goMod)
	writeTestFile(t, filepath.Join(cand, "foo_test.go"), fooBody)
	sel, err := engine.SelectTests(ctx, engine.TestSelection{
		Root: cand, Definition: def, Env: env, Changes: []string{"foo_test.go"},
		BaseGraph: func(context.Context) (*codegraph.Graph, error) { return baseGraph, nil },
	})
	designOK(t, err)
	rep, rErr := gate.Run(ctx, cand, nil, gate.Options{TempDir: t.TempDir(), Env: env, Tests: sel})
	return sel, rep, rErr
}

func checkGoSkipAndMalformedBuildEndToEnd(t *testing.T, ctx context.Context) {
	t.Helper()
	goMod := "module example.org/skipbad\n\ngo 1.26\n"
	baseDir := t.TempDir()
	writeTestFile(t, filepath.Join(baseDir, "go.mod"), goMod)
	writeTestFile(t, filepath.Join(baseDir, "foo_test.go"), "package skipbad\nimport \"testing\"\nfunc TestFoo(t *testing.T) {}\nfunc TestBar(t *testing.T) { t.Run(\"sub\", func(t *testing.T) {}) }\n")
	skipDef := config.Gate{Tests: []config.GateTest{{Runner: "go", Args: []string{"-skip", "^TestFoo$|^TestBar$/^sub$"}}}}
	baseGraph, err := engine.BuildGraph(ctx, baseDir, "", skipDef, engine.PreparedLinks{}, codegraph.BuildOptions{})
	designOK(t, err)
	checkGoSkipAlternationEndToEnd(t, ctx, baseGraph, skipDef, goMod)
	checkGoMalformedBuildEndToEnd(t, ctx, baseGraph, goMod)
	checkGoInvalidRunEndToEnd(t, ctx, baseGraph, goMod)
}

func checkGoSkipAlternationEndToEnd(t *testing.T, ctx context.Context, baseGraph *codegraph.Graph, skipDef config.Gate, goMod string) {
	t.Helper()
	// Trigger 1: mixed-depth alternation -skip excludes TestFoo while keeping top-level TestBar runnable.
	_, skipRep, err := selectAndRunGoFixture(t, ctx, baseGraph, skipDef, nil, goMod, "package skipbad\nimport \"testing\"\nfunc TestFoo(t *testing.T) { _ = 1 }\nfunc TestBar(t *testing.T) { t.Run(\"sub\", func(t *testing.T) {}) }\n")
	if err != nil || !skipRep.Passed || len(skipRep.Commands) != 1 || skipRep.Commands[0].Skipped != "no affected tests" {
		t.Fatalf("-skip excluded TestFoo run = %+v, err=%v", skipRep, err)
	}
	_, barRep, err := selectAndRunGoFixture(t, ctx, baseGraph, skipDef, nil, goMod, "package skipbad\nimport \"testing\"\nfunc TestFoo(t *testing.T) { _ = 1 }\nfunc TestBar(t *testing.T) { _ = 2; t.Run(\"sub\", func(t *testing.T) {}) }\n")
	if err != nil || !barRep.Passed || len(barRep.Commands) != 1 || barRep.Commands[0].TestReport == nil || !reflect.DeepEqual(barRep.Commands[0].TestReport.Passed, []string{".::TestBar"}) {
		t.Fatalf("-skip mixed-depth TestBar run = %+v, err=%v", barRep, err)
	}
}

func checkGoMalformedBuildEndToEnd(t *testing.T, ctx context.Context, baseGraph *codegraph.Graph, goMod string) {
	t.Helper()
	// Trigger 2: malformed //go:build in the sole test file must stay selected and fail go test.
	badSel, badRep, err := selectAndRunGoFixture(t, ctx, baseGraph, config.Gate{Tests: []config.GateTest{{Runner: "go"}}}, nil, goMod, "//go:build (\n\npackage skipbad\nimport \"testing\"\nfunc TestFoo(t *testing.T) { _ = 2 }\n")
	if len(badSel) != 1 || badSel[0].Skip != "" || len(badSel[0].Cases) != 1 {
		t.Fatalf("malformed //go:build selection = %+v; want TestFoo selected", badSel)
	}
	if err == nil || badRep.Passed || len(badRep.Commands) != 1 || badRep.Commands[0].TestReport == nil || !badRep.Commands[0].TestReport.PreTestError {
		t.Fatalf("malformed //go:build run = %+v, err=%v; want PreTestError failure", badRep, err)
	}
}

func checkGoInvalidRunEndToEnd(t *testing.T, ctx context.Context, baseGraph *codegraph.Graph, goMod string) {
	t.Helper()
	editedFoo := "package skipbad\nimport \"testing\"\nfunc TestFoo(t *testing.T) { _ = 3 }\nfunc TestBar(t *testing.T) { t.Run(\"sub\", func(t *testing.T) {}) }\n"
	for _, tc := range []struct {
		name string
		def  config.Gate
		env  map[string]string
	}{
		{"args_invalid_run", config.Gate{Tests: []config.GateTest{{Runner: "go", Args: []string{"-run", "["}}}}, nil},
		{"goflags_invalid_run", config.Gate{Tests: []config.GateTest{{Runner: "go"}}}, map[string]string{"GOFLAGS": "-run=["}},
	} {
		sel, rep, err := selectAndRunGoFixture(t, ctx, baseGraph, tc.def, tc.env, goMod, editedFoo)
		if len(sel) != 1 || sel[0].Skip != "" || len(sel[0].Cases) != 1 {
			t.Fatalf("%s selection = %+v; want TestFoo selected", tc.name, sel)
		}
		if err == nil || rep.Passed || len(rep.Commands) != 1 || rep.Commands[0].TestReport == nil || !rep.Commands[0].TestReport.PreTestError {
			t.Fatalf("%s run = %+v, err=%v; want PreTestError failure", tc.name, rep, err)
		}
	}
}
