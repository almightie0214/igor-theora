package gate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
)

const (
	prepareLinkHelperFile      = ".prepare-helper-link.json"
	prepareWorkspaceHelperFile = ".prepare-helper-workspace.json"
)

type prepareLinkHelperSpec struct {
	Target string `json:"target"`
	Link   string `json:"link"`
	Exit   int    `json:"exit"`
}

// TestPrepareHelperWorkspace is re-invoked by TestPrepareCache to simulate npm ci creating external
// packages and workspace links (relative symlinks where supported, NTFS junctions otherwise).
func TestPrepareHelperWorkspace(t *testing.T) {
	if _, err := os.Stat(prepareWorkspaceHelperFile); errors.Is(err, os.ErrNotExist) {
		return
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for rel, body := range map[string]string{
		"node_modules/.package-lock.json":                                                `{"lockfileVersion":3}`,
		"node_modules/ext/package.json":                                                  `{"name":"ext","type":"module","exports":"./index.mjs","bin":{"ext-cli":"./cli.mjs"},"peerDependencies":{"lib":"*"}}`,
		"node_modules/ext/index.mjs":                                                     `import { val } from 'lib'; export const ext = 'shared-ext:' + val;`,
		"node_modules/ext/cli.mjs":                                                       `import { val } from 'lib'; process.stdout.write('bin-ext:' + val);`,
		"node_modules/trans-ext/package.json":                                            `{"name":"trans-ext","type":"module","exports":"./index.mjs","dependencies":{"ext":"*"}}`,
		"node_modules/trans-ext/index.mjs":                                               `import { ext } from 'ext'; export const transExt = 'trans:' + ext;`,
		"node_modules/nested-a/package.json":                                             `{"name":"nested-a","type":"module","exports":"./index.mjs","dependencies":{"nested-b":"*"}}`,
		"node_modules/nested-a/index.mjs":                                                `import { nestedB } from 'nested-b'; export const nestedA = 'a:' + nestedB;`,
		"node_modules/nested-a/node_modules/nested-b/package.json":                       `{"name":"nested-b","type":"module","exports":"./index.mjs","dependencies":{"nested-c":"*"}}`,
		"node_modules/nested-a/node_modules/nested-b/index.mjs":                          `import { nestedC } from 'nested-c'; export const nestedB = 'b:' + nestedC;`,
		"node_modules/nested-a/node_modules/nested-b/node_modules/nested-c/package.json": `{"name":"nested-c","type":"module","exports":"./index.mjs","peerDependencies":{"lib":"*"}}`,
		"node_modules/nested-a/node_modules/nested-b/node_modules/nested-c/index.mjs":    `import { val } from 'lib'; export const nestedC = 'c:' + val;`,
		"node_modules/cjs-ext/package.json":                                              `{"name":"cjs-ext","main":"./index.cjs","peerDependencies":{"lib":"*"}}`,
		"node_modules/cjs-ext/index.cjs":                                                 `const { val } = require('lib'); module.exports = { cjsExt: 'cjs-ext:' + val };`,
		"node_modules/@scope/ext/package.json":                                           `{"name":"@scope/ext","type":"module","exports":"./index.mjs","optionalDependencies":{"@scope/lib":"*"}}`,
		"node_modules/@scope/ext/index.mjs":                                              `import { val } from '@scope/lib'; export const scopedExt = 'shared-scoped:' + val;`,
		"node_modules/unrelated/package.json":                                            `{"name":"unrelated","type":"module","exports":"./index.mjs"}`,
		"node_modules/unrelated/index.mjs":                                               `export const unrelated = 'linked-unrelated';`,
		"node_modules/@scope/unrelated/package.json":                                     `{"name":"@scope/unrelated","type":"module","exports":"./index.mjs"}`,
		"node_modules/@scope/unrelated/index.mjs":                                        `export const scopedUnrelated = 'linked-scoped-unrelated';`,
		"node_modules/@scope/.keep":                                                      "ok",
	} {
		full := filepath.Join(wd, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Create node_modules/.bin/ext-cli.mjs pointing to ../ext/cli.mjs (symlink where supported, shim fallback otherwise).
	binDir := filepath.Join(wd, "node_modules", ".bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	binEntry, binTarget := filepath.Join(binDir, "ext-cli.mjs"), "../ext/cli.mjs"
	if err := os.Symlink(binTarget, binEntry); err != nil {
		if werr := os.WriteFile(binEntry, []byte("import '../ext/cli.mjs';\n"), 0600); werr != nil {
			t.Fatal(werr)
		}
	}
	for _, pair := range [][2]string{
		{"node_modules/lib", "../packages/lib"},
		{"node_modules/@scope/lib", "../../packages/lib"},
	} {
		dst := filepath.Join(wd, filepath.FromSlash(pair[0]))
		if err := os.Symlink(pair[1], dst); err != nil {
			target := filepath.Join(wd, "packages", "lib")
			if lerr := fileio.LinkDir(target, dst); lerr != nil {
				t.Fatal(lerr)
			}
		}
	}
}

// TestPrepareHelperLinkAndFail is re-invoked by TestPrepareCache as a child command that creates
// a directory link at an output path before exiting; normal test runs do nothing when the spec file is absent.
func TestPrepareHelperLinkAndFail(t *testing.T) {
	data, err := os.ReadFile(prepareLinkHelperFile)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	var spec prepareLinkHelperSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	if err := fileio.LinkDir(spec.Target, spec.Link); err != nil {
		t.Fatal(err)
	}
	os.Exit(spec.Exit)
}

func TestPrepareCache(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"cache_hit_and_command_order", checkPrepareCacheHitAndOrder},
		{"concurrent_lock_once", checkPrepareConcurrentLock},
		{"key_change_rebuilds", checkPrepareKeyChange},
		{"failures_and_incomplete_cache", checkPrepareFailuresAndIncomplete},
		{"existing_dir_backup_and_restore", checkPrepareBackupAndRestore},
		{"parent_link_boundary", checkPrepareParentBoundary},
		{"failed_command_link_cleanup", checkPrepareFailedCommandLinkCleanup},
		{"prepared_results_continuous_steps", checkPreparedResultsSteps},
		{"workspace_links_and_relocation", checkPrepareWorkspaceRelocation},
	} {
		t.Run(tc.name, tc.run)
	}
}

type prepareWaitContext struct {
	context.Context
	waiting chan struct{}
}

func (c prepareWaitContext) Done() <-chan struct{} {
	select {
	case c.waiting <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func writeKeyFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v; want %q", path, data, err, want)
	}
}

func assertPathAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s still exists: %v", path, err)
	}
}

func prepareHashDirs(t *testing.T, cacheRoot string) []string {
	t.Helper()
	entries, err := os.ReadDir(cacheRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), "bak-") {
			dirs = append(dirs, entry.Name())
		}
	}
	return dirs
}

func checkNoBackups(t *testing.T, cacheRoot string) {
	t.Helper()
	entries, err := os.ReadDir(cacheRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "bak-") {
			t.Fatalf("leftover prepare backup dir: %s", entry.Name())
		}
	}
}

func assertRunReadPrepare(t *testing.T, dir, cacheRoot string, item PrepareOption, wantSkipped, wantBody string) {
	t.Helper()
	commands := [][]string{childArgs("read-file", "web/deps/marker.txt")}
	report, err := Run(context.Background(), dir, commands, Options{
		Prepare:         []PrepareOption{item},
		PrepareCacheDir: cacheRoot,
	})
	if err != nil || !report.Passed || len(report.Commands) != 2 {
		t.Fatalf("run: report=%+v err=%v", report, err)
	}
	prep := report.Commands[0]
	if prep.Stage != "prepare" || prep.Skipped != wantSkipped || prep.ExitCode != 0 {
		t.Fatalf("prepare result=%+v; want stage=prepare skipped=%q", prep, wantSkipped)
	}
	_, body := splitReadFileOutput(t, report.Commands[1].Stdout)
	if body != wantBody {
		t.Fatalf("command read %q; want %q", body, wantBody)
	}
	assertPathAbsent(t, filepath.Join(dir, "web", "deps"))
}

func checkPrepareCacheHitAndOrder(t *testing.T) {
	cacheRoot := filepath.Join(t.TempDir(), "prepare-cache")
	item := PrepareOption{
		Argv:    childArgs("write-file", "web/deps/marker.txt", "built-v1", "0"),
		Keys:    []string{"web/lock.json"},
		Outputs: []string{"web/deps"},
	}
	dir1 := t.TempDir()
	writeKeyFile(t, dir1, "web/lock.json", `{"v":1}`)
	assertRunReadPrepare(t, dir1, cacheRoot, item, "", "built-v1")

	hashes := prepareHashDirs(t, cacheRoot)
	if len(hashes) != 1 {
		t.Fatalf("hash dirs = %v; want 1", hashes)
	}
	if _, err := os.Stat(filepath.Join(cacheRoot, hashes[0], ".complete")); err != nil {
		t.Fatalf("missing .complete marker: %v", err)
	}
	// Mutate the cached file so a cache hit is distinguishable from re-running the prepare command.
	cachedMarker := filepath.Join(cacheRoot, hashes[0], "out", "web", "deps", "marker.txt")
	if err := os.WriteFile(cachedMarker, []byte("from-cache"), 0600); err != nil {
		t.Fatal(err)
	}
	dir2 := t.TempDir()
	writeKeyFile(t, dir2, "web/lock.json", `{"v":1}`)
	assertRunReadPrepare(t, dir2, cacheRoot, item, "prepare cache hit", "from-cache")
}

func checkPrepareConcurrentLock(t *testing.T) {
	ctx, cancel := processContext(t)
	defer cancel()
	cacheRoot := filepath.Join(t.TempDir(), "prepare-cache")
	dirA, dirB := t.TempDir(), t.TempDir()
	writeKeyFile(t, dirA, "lock.txt", "same-lock")
	writeKeyFile(t, dirB, "lock.txt", "same-lock")
	item := PrepareOption{
		Argv:    childArgs("write-file", "deps/built.txt", "once", "0"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"deps"},
	}
	winnerLocked, releaseWinner := make(chan struct{}), make(chan struct{})
	var closeOnce sync.Once
	type outcome struct {
		results []CommandResult
		cleanup func() error
		err     error
	}
	resA, resB := make(chan outcome, 1), make(chan outcome, 1)
	go func() {
		results, cleanup, err := Prepare(ctx, dirA, []PrepareOption{item}, Options{
			PrepareCacheDir: cacheRoot,
			Observe: func(p Progress) {
				if p.Result == nil {
					closeOnce.Do(func() {
						close(winnerLocked)
						select {
						case <-releaseWinner:
						case <-ctx.Done():
						}
					})
				}
			},
		})
		resA <- outcome{results, cleanup, err}
	}()
	awaitSignal(t, ctx, winnerLocked, "winner to acquire prepare lock")
	loserWaiting := make(chan struct{}, 1)
	go func() {
		results, cleanup, err := Prepare(prepareWaitContext{ctx, loserWaiting}, dirB, []PrepareOption{item}, Options{
			PrepareCacheDir: cacheRoot,
		})
		resB <- outcome{results, cleanup, err}
	}()
	awaitSignal(t, ctx, loserWaiting, "loser to block on prepare lock")
	close(releaseWinner)
	outA := awaitSignal(t, ctx, resA, "winner prepare")
	outB := awaitSignal(t, ctx, resB, "loser prepare")
	defer func() { _ = errors.Join(outA.cleanup(), outB.cleanup()) }()
	if outA.err != nil || outB.err != nil || len(outA.results) != 1 || len(outB.results) != 1 {
		t.Fatalf("concurrent prepare failed: A=(%+v,%v) B=(%+v,%v)", outA.results, outA.err, outB.results, outB.err)
	}
	if outA.results[0].Skipped != "" || outB.results[0].Skipped != "prepare cache hit" {
		t.Fatalf("want winner run and loser cache hit; got A=%q B=%q", outA.results[0].Skipped, outB.results[0].Skipped)
	}
	assertSharedPreparedFile(t, dirA, dirB)
	if err := errors.Join(outA.cleanup(), outB.cleanup()); err != nil {
		t.Fatal(err)
	}
	assertPathAbsent(t, filepath.Join(dirA, "deps"))
	assertPathAbsent(t, filepath.Join(dirB, "deps"))
}

func assertSharedPreparedFile(t *testing.T, dirA, dirB string) {
	t.Helper()
	statA, err := os.Stat(filepath.Join(dirA, "deps", "built.txt"))
	if err != nil {
		t.Fatal(err)
	}
	statB, err := os.Stat(filepath.Join(dirB, "deps", "built.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(statA, statB) {
		t.Fatal("worktrees do not share the same cached directory")
	}
}

func checkPrepareKeyChange(t *testing.T) {
	cacheRoot := filepath.Join(t.TempDir(), "prepare-cache")
	dir := t.TempDir()
	item := PrepareOption{
		Argv:    childArgs("write-file", "deps/version.txt", "built", "0"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"deps"},
	}
	for _, key := range []string{"v1", "v2"} {
		writeKeyFile(t, dir, "lock.txt", key)
		res, cleanup, err := Prepare(context.Background(), dir, []PrepareOption{item}, Options{PrepareCacheDir: cacheRoot})
		if err != nil || len(res) != 1 || res[0].Skipped != "" {
			t.Fatalf("prepare key=%s: res=%+v err=%v", key, res, err)
		}
		if err := cleanup(); err != nil {
			t.Fatal(err)
		}
	}
	if hashes := prepareHashDirs(t, cacheRoot); len(hashes) != 2 {
		t.Fatalf("expected 2 cache hashes after key change, got %v", hashes)
	}
}

func checkPrepareFailuresAndIncomplete(t *testing.T) {
	t.Run("missing_key", checkPrepareMissingKey)
	t.Run("dir_key", checkPrepareDirKey)
	t.Run("command_failure_no_complete", checkPrepareCommandFailure)
	t.Run("missing_output_dir", checkPrepareMissingOutputDir)
	t.Run("incomplete_cache_rebuilt_not_hit", checkPrepareIncompleteCache)
	t.Run("overlapping_outputs", checkPrepareOverlappingOutputs)
}

func assertNoCompleteMarker(t *testing.T, cacheRoot string) {
	t.Helper()
	for _, h := range prepareHashDirs(t, cacheRoot) {
		assertPathAbsent(t, filepath.Join(cacheRoot, h, ".complete"))
	}
}

func checkPrepareMissingKey(t *testing.T) {
	cacheRoot, dir := filepath.Join(t.TempDir(), "cache"), t.TempDir()
	trace := filepath.Join(dir, "ran")
	report, err := Run(context.Background(), dir, [][]string{childArgs("mark", trace, "cmd", "0")}, Options{
		Prepare:         []PrepareOption{{Argv: childArgs("args", "ok"), Keys: []string{"missing.lock"}, Outputs: []string{"deps"}}},
		PrepareCacheDir: cacheRoot,
	})
	if err == nil || report.Passed || len(report.Commands) != 1 || report.Commands[0].Stage != "prepare" {
		t.Fatalf("missing key: report=%+v err=%v", report, err)
	}
	assertPathAbsent(t, trace)
	if hashes := prepareHashDirs(t, cacheRoot); len(hashes) != 0 {
		t.Fatalf("unexpected cache dir on missing key: %v", hashes)
	}
}

func checkPrepareDirKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "keydir"), 0755); err != nil {
		t.Fatal(err)
	}
	_, cleanup, err := Prepare(context.Background(), dir, []PrepareOption{{
		Argv: childArgs("args", "ok"), Keys: []string{"keydir"}, Outputs: []string{"deps"},
	}}, Options{PrepareCacheDir: filepath.Join(t.TempDir(), "cache")})
	_ = cleanup()
	if err == nil || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("directory key err=%v", err)
	}
}

func checkPrepareCommandFailure(t *testing.T) {
	cacheRoot, dir := filepath.Join(t.TempDir(), "cache"), t.TempDir()
	writeKeyFile(t, dir, "lock.txt", "v1")
	trace := filepath.Join(dir, "ran")
	report, err := Run(context.Background(), dir, [][]string{childArgs("mark", trace, "cmd", "0")}, Options{
		Prepare: []PrepareOption{{
			Argv: childArgs("write-file", "deps/partial.txt", "broken", "7"), Keys: []string{"lock.txt"}, Outputs: []string{"deps"},
		}},
		PrepareCacheDir: cacheRoot,
	})
	if err == nil || report.Passed || len(report.Commands) != 1 || report.Commands[0].ExitCode != 7 {
		t.Fatalf("command failure: report=%+v err=%v", report, err)
	}
	assertPathAbsent(t, trace)
	assertPathAbsent(t, filepath.Join(dir, "deps"))
	assertNoCompleteMarker(t, cacheRoot)
}

func checkPrepareMissingOutputDir(t *testing.T) {
	cacheRoot, dir := filepath.Join(t.TempDir(), "cache"), t.TempDir()
	writeKeyFile(t, dir, "lock.txt", "v1")
	res, cleanup, err := Prepare(context.Background(), dir, []PrepareOption{{
		Argv: childArgs("args", "no-output"), Keys: []string{"lock.txt"}, Outputs: []string{"deps"},
	}}, Options{PrepareCacheDir: cacheRoot})
	_ = cleanup()
	if err == nil || len(res) != 1 {
		t.Fatalf("missing output dir: res=%+v err=%v", res, err)
	}
	assertNoCompleteMarker(t, cacheRoot)
}

func checkPrepareIncompleteCache(t *testing.T) {
	cacheRoot, dir := filepath.Join(t.TempDir(), "cache"), t.TempDir()
	writeKeyFile(t, dir, "lock.txt", "v1")
	failItem := PrepareOption{Argv: childArgs("fail"), Keys: []string{"lock.txt"}, Outputs: []string{"deps"}}
	norm, err := normalizePrepareItems([]PrepareOption{failItem})
	if err != nil {
		t.Fatal(err)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := prepareItemHash(absDir, norm[0])
	if err != nil {
		t.Fatal(err)
	}
	// Seed a broken cache dir: .complete exists without out/deps.
	brokenDir := filepath.Join(cacheRoot, hash)
	if err := os.MkdirAll(brokenDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, ".complete"), []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	_, cleanup, err := Prepare(context.Background(), dir, []PrepareOption{failItem}, Options{PrepareCacheDir: cacheRoot})
	_ = cleanup()
	if err == nil {
		t.Fatal("broken cache treated as cache hit")
	}
	assertPathAbsent(t, filepath.Join(brokenDir, ".complete"))
}

func checkPrepareOverlappingOutputs(t *testing.T) {
	dir := t.TempDir()
	writeKeyFile(t, dir, "lock.txt", "v1")
	_, cleanup, err := Prepare(context.Background(), dir, []PrepareOption{
		{Argv: childArgs("args", "1"), Keys: []string{"lock.txt"}, Outputs: []string{"web/deps"}},
		{Argv: childArgs("args", "2"), Keys: []string{"lock.txt"}, Outputs: []string{"web/deps/sub"}},
	}, Options{PrepareCacheDir: filepath.Join(t.TempDir(), "cache")})
	_ = cleanup()
	if err == nil || !strings.Contains(err.Error(), "overlapping") {
		t.Fatalf("want overlapping error, got %v", err)
	}
}

func checkPrepareBackupAndRestore(t *testing.T) {
	cacheRoot, seedDir := filepath.Join(t.TempDir(), "prepare-cache"), t.TempDir()
	writeKeyFile(t, seedDir, "lock.txt", "v1")
	item := PrepareOption{
		Argv:    childArgs("write-file", "deps/built.txt", "cached", "0"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"deps"},
	}
	_, seedCleanup, err := Prepare(context.Background(), seedDir, []PrepareOption{item}, Options{PrepareCacheDir: cacheRoot})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedCleanup(); err != nil {
		t.Fatal(err)
	}
	t.Run("real_dir_hit_and_failed_miss", func(t *testing.T) { checkRealDirBackup(t, cacheRoot, item) })
	t.Run("stale_link_replaced_cleanly", func(t *testing.T) { checkStaleLinkCleanup(t, cacheRoot, item) })
}

func checkRealDirBackup(t *testing.T, cacheRoot string, item PrepareOption) {
	workDir := t.TempDir()
	writeKeyFile(t, workDir, "lock.txt", "v1")
	origFile := filepath.Join(workDir, "deps", "original.txt")
	writeKeyFile(t, workDir, "deps/original.txt", "user-owned")
	res, cleanup, err := Prepare(context.Background(), workDir, []PrepareOption{item}, Options{PrepareCacheDir: cacheRoot})
	if err != nil || len(res) != 1 || res[0].Skipped != "prepare cache hit" {
		t.Fatalf("backup prepare: res=%+v err=%v", res, err)
	}
	if ok, err := fileio.IsDirLink(filepath.Join(workDir, "deps")); err != nil || !ok {
		t.Fatalf("during prepare, deps must be a link: ok=%v err=%v", ok, err)
	}
	assertFileContent(t, filepath.Join(workDir, "deps", "built.txt"), "cached")
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
	if ok, err := fileio.IsDirLink(filepath.Join(workDir, "deps")); err != nil || ok {
		t.Fatalf("after cleanup, deps must be real dir again: ok=%v err=%v", ok, err)
	}
	assertFileContent(t, origFile, "user-owned")
	checkNoBackups(t, cacheRoot)
	// Failed cache-miss prepare that writes partial files must still restore the user's original directory.
	failItem := PrepareOption{
		Argv:    childArgs("write-file", "deps/partial.txt", "partial", "7"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"deps"},
	}
	_, failCleanup, err := Prepare(context.Background(), workDir, []PrepareOption{failItem}, Options{PrepareCacheDir: cacheRoot})
	_ = failCleanup()
	if err == nil {
		t.Fatal("expected prepare command failure")
	}
	assertFileContent(t, origFile, "user-owned")
	assertPathAbsent(t, filepath.Join(workDir, "deps", "partial.txt"))
	checkNoBackups(t, cacheRoot)
}

func checkStaleLinkCleanup(t *testing.T, cacheRoot string, item PrepareOption) {
	staleTarget := t.TempDir()
	staleFile := filepath.Join(staleTarget, "keep.txt")
	if err := os.WriteFile(staleFile, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	staleWork := t.TempDir()
	writeKeyFile(t, staleWork, "lock.txt", "v1")
	if err := fileio.LinkDir(staleTarget, filepath.Join(staleWork, "deps")); err != nil {
		t.Fatal(err)
	}
	_, staleCleanup, err := Prepare(context.Background(), staleWork, []PrepareOption{item}, Options{PrepareCacheDir: cacheRoot})
	if err != nil {
		t.Fatal(err)
	}
	if err := staleCleanup(); err != nil {
		t.Fatal(err)
	}
	assertPathAbsent(t, filepath.Join(staleWork, "deps"))
	assertFileContent(t, staleFile, "keep")
}

func checkPreparedResultsSteps(t *testing.T) {
	cacheRoot, dir := filepath.Join(t.TempDir(), "prepare-cache"), t.TempDir()
	writeKeyFile(t, dir, "lock.txt", "v1")
	item := PrepareOption{
		Argv:    childArgs("write-file", "deps/built.txt", "pre-linked", "0"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"deps"},
	}
	prepResults, cleanup, err := Prepare(context.Background(), dir, []PrepareOption{item}, Options{PrepareCacheDir: cacheRoot})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	var gotDone []struct{ step, steps int }
	var observed []CommandResult
	commands := [][]string{childArgs("args", "{affected}"), childArgs("read-file", "deps/built.txt")}
	report, err := Run(context.Background(), dir, commands, Options{
		Affected:        childArgs("select", filepath.Join(dir, "selected"), "./pkg\n"),
		Changes:         []FileChange{{Status: "M", Path: "a.go"}},
		Prepare:         []PrepareOption{{Argv: childArgs("fail"), Keys: []string{"lock.txt"}, Outputs: []string{"deps"}}},
		Prepared:        true,
		PreparedResults: prepResults,
		Observe: func(p Progress) {
			if p.Steps != 4 {
				t.Errorf("progress Steps=%d; want 4", p.Steps)
			}
			if p.Result != nil {
				gotDone = append(gotDone, struct{ step, steps int }{p.Step, p.Steps})
				observed = append(observed, *p.Result)
			}
		},
	})
	if err != nil || !report.Passed || len(report.Commands) != 4 {
		t.Fatalf("prepared Run: report=%+v err=%v", report, err)
	}
	wantDone := []struct{ step, steps int }{{1, 4}, {2, 4}, {3, 4}, {4, 4}}
	if !reflect.DeepEqual(gotDone, wantDone) || !reflect.DeepEqual(observed, report.Commands) {
		t.Fatalf("steps=%+v observed=%d commands=%d", gotDone, len(observed), len(report.Commands))
	}
	if report.Commands[0].Stage != "prepare" || !report.Commands[1].Selector {
		t.Fatalf("unexpected stages: %+v", report.Commands)
	}
	checkFailedPreparedResults(t, dir)
}

func checkFailedPreparedResults(t *testing.T, dir string) {
	trace := filepath.Join(dir, "never-run")
	failedPrep := []CommandResult{{
		Argv:            []string{"npm", "ci"},
		DefinitionArgv:  []string{"npm", "ci"},
		ExitCode:        1,
		Stderr:          []byte("install failed\n"),
		Stage:           "prepare",
		executionFailed: true,
	}}
	var failObserved []CommandResult
	failReport, failErr := Run(context.Background(), dir, [][]string{childArgs("mark", trace, "x", "0")}, Options{
		Prepared:        true,
		PreparedResults: failedPrep,
		Observe: func(p Progress) {
			if p.Result != nil {
				failObserved = append(failObserved, *p.Result)
			}
		},
	})
	if failErr == nil || failReport.Passed || len(failReport.Commands) != 1 || len(failObserved) != 1 {
		t.Fatalf("failed PreparedResults: report=%+v observed=%+v err=%v", failReport, failObserved, failErr)
	}
	assertPathAbsent(t, trace)
}

func checkPrepareParentBoundary(t *testing.T) {
	t.Run("outside_parent_miss_and_hit", checkPrepareOutsideParentLink)
	t.Run("protected_internal_parent", checkPrepareProtectedParentLink)
	t.Run("outside_key_parent", checkPrepareOutsideKeyParentLink)
}

func checkPrepareOutsideParentLink(t *testing.T) {
	cacheRoot := filepath.Join(t.TempDir(), "prepare-cache")
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "node_modules", "keep.txt")
	writeKeyFile(t, outside, "node_modules/keep.txt", "external-data")
	workDir := t.TempDir()
	writeKeyFile(t, workDir, "lock.txt", "v1")
	if err := fileio.LinkDir(outside, filepath.Join(workDir, "web")); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(workDir, "ran")
	missItem := PrepareOption{
		Argv:    childArgs("mark", trace, "ran", "0"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"web/node_modules"},
	}
	if _, cleanup, err := Prepare(context.Background(), workDir, []PrepareOption{missItem}, Options{PrepareCacheDir: cacheRoot}); err == nil || !strings.Contains(err.Error(), "link parent") {
		if cleanup != nil {
			_ = cleanup()
		}
		t.Fatalf("cache miss parent link err=%v; want link parent error", err)
	}
	assertFileContent(t, outsideFile, "external-data")
	assertPathAbsent(t, trace)
	checkNoBackups(t, cacheRoot)
	// Seed a real cache entry for the same output path, then verify cache hit also rejects the escaping parent.
	hitItem := PrepareOption{
		Argv:    childArgs("write-file", "web/node_modules/cached.txt", "cached", "0"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"web/node_modules"},
	}
	seedDir := t.TempDir()
	writeKeyFile(t, seedDir, "lock.txt", "v1")
	_, seedCleanup, err := Prepare(context.Background(), seedDir, []PrepareOption{hitItem}, Options{PrepareCacheDir: cacheRoot})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedCleanup(); err != nil {
		t.Fatal(err)
	}
	if _, cleanup, err := Prepare(context.Background(), workDir, []PrepareOption{hitItem}, Options{PrepareCacheDir: cacheRoot}); err == nil || !strings.Contains(err.Error(), "link parent") {
		if cleanup != nil {
			_ = cleanup()
		}
		t.Fatalf("cache hit parent link err=%v; want link parent error", err)
	}
	assertFileContent(t, outsideFile, "external-data")
	if ok, err := fileio.IsDirLink(filepath.Join(outside, "node_modules")); err != nil || ok {
		t.Fatalf("external directory replaced with link: ok=%v err=%v", ok, err)
	}
	checkNoBackups(t, cacheRoot)
}

func checkPrepareProtectedParentLink(t *testing.T) {
	workDir := t.TempDir()
	writeKeyFile(t, workDir, "lock.txt", "v1")
	hookFile := filepath.Join(workDir, ".git", "hooks", "keep.txt")
	writeKeyFile(t, workDir, ".git/hooks/keep.txt", "git-hook")
	if err := fileio.LinkDir(filepath.Join(workDir, ".git"), filepath.Join(workDir, "web")); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(workDir, "ran")
	item := PrepareOption{
		Argv:    childArgs("mark", trace, "ran", "0"),
		Keys:    []string{"lock.txt"},
		Outputs: []string{"web/hooks"},
	}
	if _, cleanup, err := Prepare(context.Background(), workDir, []PrepareOption{item}, Options{PrepareCacheDir: filepath.Join(t.TempDir(), "cache")}); err == nil || !strings.Contains(err.Error(), "link parent") {
		if cleanup != nil {
			_ = cleanup()
		}
		t.Fatalf("protected parent link err=%v; want link parent error", err)
	}
	assertPathAbsent(t, trace)
	assertFileContent(t, hookFile, "git-hook")
}

func checkPrepareOutsideKeyParentLink(t *testing.T) {
	outside := t.TempDir()
	writeKeyFile(t, outside, "lock.txt", "external-lock")
	workDir := t.TempDir()
	if err := fileio.LinkDir(outside, filepath.Join(workDir, "web")); err != nil {
		t.Fatal(err)
	}
	item := PrepareOption{
		Argv:    childArgs("args", "ok"),
		Keys:    []string{"web/lock.txt"},
		Outputs: []string{"deps"},
	}
	if _, cleanup, err := Prepare(context.Background(), workDir, []PrepareOption{item}, Options{PrepareCacheDir: filepath.Join(t.TempDir(), "cache")}); err == nil || !strings.Contains(err.Error(), "link parent") {
		if cleanup != nil {
			_ = cleanup()
		}
		t.Fatalf("key parent link err=%v; want link parent error", err)
	}
}

func checkPrepareFailedCommandLinkCleanup(t *testing.T) {
	t.Run("with_backup_and_exit_fail", func(t *testing.T) { checkFailedLinkOutput(t, true, 7) })
	t.Run("without_backup_and_exit_fail", func(t *testing.T) { checkFailedLinkOutput(t, false, 7) })
	t.Run("link_output_on_exit_zero", func(t *testing.T) { checkFailedLinkOutput(t, true, 0) })
	t.Run("retry_after_cleanup_error", checkPrepareCleanupRetry)
}

func checkFailedLinkOutput(t *testing.T, withBackup bool, exitCode int) {
	cacheRoot, workDir, targetDir := filepath.Join(t.TempDir(), "cache"), t.TempDir(), t.TempDir()
	writeKeyFile(t, workDir, "lock.txt", "v1")
	targetFile := filepath.Join(targetDir, "target.txt")
	writeKeyFile(t, targetDir, "target.txt", "external-target")
	origFile := filepath.Join(workDir, "deps", "original.txt")
	if withBackup {
		writeKeyFile(t, workDir, "deps/original.txt", "user-owned")
	}
	spec, err := json.Marshal(prepareLinkHelperSpec{Target: targetDir, Link: "deps", Exit: exitCode})
	if err != nil {
		t.Fatal(err)
	}
	writeKeyFile(t, workDir, prepareLinkHelperFile, string(spec))
	item := PrepareOption{
		Argv:    []string{os.Args[0], "-test.run=^TestPrepareHelperLinkAndFail$"},
		Keys:    []string{"lock.txt"},
		Outputs: []string{"deps"},
	}
	_, cleanup, err := Prepare(context.Background(), workDir, []PrepareOption{item}, Options{PrepareCacheDir: cacheRoot})
	if err == nil {
		_ = cleanup()
		t.Fatal("expected prepare failure when command creates a link output")
	}
	assertFileContent(t, targetFile, "external-target")
	assertNoCompleteMarker(t, cacheRoot)
	checkNoBackups(t, cacheRoot)
	if withBackup {
		if ok, linkErr := fileio.IsDirLink(filepath.Join(workDir, "deps")); linkErr != nil || ok {
			t.Fatalf("backup not restored as real dir: ok=%v err=%v", ok, linkErr)
		}
		assertFileContent(t, origFile, "user-owned")
		return
	}
	assertPathAbsent(t, filepath.Join(workDir, "deps"))
}

func checkPrepareCleanupRetry(t *testing.T) {
	workDir, cacheRoot := t.TempDir(), filepath.Join(t.TempDir(), "cache")
	absDir, err := filepath.Abs(workDir)
	if err != nil {
		t.Fatal(err)
	}
	origFile := filepath.Join(workDir, "deps", "original.txt")
	writeKeyFile(t, workDir, "deps/original.txt", "user-owned")
	state := &prepareState{absDir: absDir}
	if err := backupWorktreeOutput(cacheRoot, "deps", filepath.Join(absDir, "deps"), state); err != nil {
		t.Fatal(err)
	}
	// Occupy dst with a non-empty directory so the first restore fails; state must retain the backup for retry.
	writeKeyFile(t, workDir, "deps/blocker.txt", "block")
	if err := state.cleanup(); err == nil {
		t.Fatal("cleanup succeeded despite obstructed restore target")
	}
	if err := os.RemoveAll(filepath.Join(workDir, "deps")); err != nil {
		t.Fatal(err)
	}
	if err := state.cleanup(); err != nil {
		t.Fatalf("retry cleanup failed: %v", err)
	}
	assertFileContent(t, origFile, "user-owned")
	checkNoBackups(t, cacheRoot)
	if err := state.cleanup(); err != nil {
		t.Fatalf("idempotent cleanup failed: %v", err)
	}
}

func seedPrepareWorkspaceDir(t *testing.T, dir, libVal string) {
	t.Helper()
	writeKeyFile(t, dir, "package-lock.json", `{"lockfileVersion":3,"v":1}`)
	writeKeyFile(t, dir, prepareWorkspaceHelperFile, "{}")
	writeKeyFile(t, dir, "package.json", `{"type":"module","workspaces":["packages/*"]}`)
	writeKeyFile(t, dir, "packages/lib/package.json", `{"name":"lib","type":"module","exports":{"import":"./index.mjs","require":"./index.cjs"}}`)
	writeKeyFile(t, dir, "packages/lib/index.mjs", "export const val = '"+libVal+"';\n")
	writeKeyFile(t, dir, "packages/lib/index.cjs", "module.exports = { val: '"+libVal+"' };\n")
	writeKeyFile(t, dir, "packages/app/app.test.mjs", `import assert from 'node:assert/strict';
import test from 'node:test';
import { execFileSync } from 'node:child_process';
import path from 'node:path';
import { val as libVal } from 'lib';
import { val as scopedVal } from '@scope/lib';
import { ext } from 'ext';
import { transExt } from 'trans-ext';
import { nestedA } from 'nested-a';
import cjsExtPkg from 'cjs-ext';
import { scopedExt } from '@scope/ext';
import { unrelated } from 'unrelated';
import { scopedUnrelated } from '@scope/unrelated';
test('imports workspace and cached deps', () => {
  assert.equal(libVal, '`+libVal+`');
  assert.equal(scopedVal, '`+libVal+`');
  assert.equal(ext, 'shared-ext:`+libVal+`');
  assert.equal(transExt, 'trans:shared-ext:`+libVal+`');
  assert.equal(nestedA, 'a:b:c:`+libVal+`');
  assert.equal(cjsExtPkg.cjsExt, 'cjs-ext:`+libVal+`');
  assert.equal(scopedExt, 'shared-scoped:`+libVal+`');
  assert.equal(unrelated, 'linked-unrelated');
  assert.equal(scopedUnrelated, 'linked-scoped-unrelated');
  const binOut = execFileSync(process.execPath, [path.resolve('node_modules/.bin/ext-cli.mjs')], { encoding: 'utf8' });
  assert.equal(binOut, 'bin-ext:`+libVal+`');
});`)
}

func assertWorkspaceOverlayLayout(t *testing.T, cacheRoot, workDir string) {
	t.Helper()
	// Unrelated installed packages stay directory-linked into the shared cache; workspace-dependent
	// reverse-closure packages (including multi-level nested node_modules) and .bin are materialized.
	for _, rel := range []string{"node_modules/unrelated", "node_modules/@scope/unrelated", "node_modules/lib", "node_modules/@scope/lib"} {
		if ok, err := fileio.IsDirLink(filepath.Join(workDir, filepath.FromSlash(rel))); err != nil || !ok {
			t.Fatalf("%s must be a directory link: ok=%v err=%v", rel, ok, err)
		}
	}
	for _, rel := range []string{"node_modules/ext", "node_modules/trans-ext", "node_modules/nested-a", "node_modules/cjs-ext", "node_modules/@scope/ext", "node_modules/.bin"} {
		if ok, err := fileio.IsDirLink(filepath.Join(workDir, filepath.FromSlash(rel))); err != nil || ok {
			t.Fatalf("%s must be materialized (not dir link): ok=%v err=%v", rel, ok, err)
		}
	}
	hashes := prepareHashDirs(t, cacheRoot)
	if len(hashes) != 1 {
		t.Fatalf("workspace cache hash dirs = %v; want 1", hashes)
	}
	for _, rel := range []string{"node_modules/ext/index.mjs", "node_modules/trans-ext/index.mjs", "node_modules/nested-a/node_modules/nested-b/node_modules/nested-c/index.mjs"} {
		cachedInfo, err := os.Stat(filepath.Join(cacheRoot, hashes[0], "out", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		mountedInfo, err := os.Stat(filepath.Join(workDir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(cachedInfo, mountedInfo) {
			t.Fatalf("workspace overlay %s is not hardlinked to cached file", rel)
		}
	}
	// Internal links pointing into materialized packages expand their parent dir; unrelated links do not.
	gotExpand := computeOverlayExpandDirs(t.TempDir(), []internalOutputLink{
		{linkRel: "custom/bin/ext", targetInsideRel: "ext/cli.mjs"},
		{linkRel: "other/bin/u", targetInsideRel: "unrelated/cli.mjs"},
	}, []string{"ext"})
	if !reflect.DeepEqual(gotExpand, []string{"custom/bin"}) {
		t.Fatalf("computeOverlayExpandDirs = %v; want [custom/bin]", gotExpand)
	}
	// When no installed package declares a workspace dependency, the materialized set is empty (pure dir links).
	pureDir := t.TempDir()
	writeKeyFile(t, pureDir, "packages/lib/package.json", `{"name":"lib"}`)
	writeKeyFile(t, pureDir, "node_modules/plain/package.json", `{"name":"plain"}`)
	if got := computeMaterializedPackages(pureDir, filepath.Join(pureDir, "node_modules"), []prepareWorkspaceLink{{LinkRel: "lib", TargetRel: "packages/lib", IsDir: true}}); len(got) != 0 {
		t.Fatalf("empty reverse closure = %v; want nil/empty", got)
	}
}

func checkPrepareWorkspaceRelocation(t *testing.T) {
	ctx, cancel := processContext(t)
	defer cancel()
	// Place cache inside a parent directory that also has a decoy node_modules/lib so peer resolution
	// from installed packages would fail loudly if it resolved from cache instead of the checkout.
	cacheHost := t.TempDir()
	writeKeyFile(t, cacheHost, "node_modules/lib/package.json", `{"name":"lib","type":"module","exports":{"import":"./index.mjs","require":"./index.cjs"}}`)
	writeKeyFile(t, cacheHost, "node_modules/lib/index.mjs", "export const val = 'WRONG-PARENT-CHECKOUT';\n")
	writeKeyFile(t, cacheHost, "node_modules/lib/index.cjs", "module.exports = { val: 'WRONG-PARENT-CHECKOUT' };\n")
	cacheRoot := filepath.Join(cacheHost, ".theora", "prepare")
	item := PrepareOption{
		Argv:    []string{os.Args[0], "-test.run=^TestPrepareHelperWorkspace$"},
		Keys:    []string{"package-lock.json"},
		Outputs: []string{"node_modules"},
	}

	// Worktree A populates the cache (miss), runs node-test importing workspace + cached packages, then is deleted.
	wtA := filepath.Join(t.TempDir(), "wt-a")
	seedPrepareWorkspaceDir(t, wtA, "from-wt-A")
	testOpt := TestOption{Runner: "node-test", Cases: []TestCase{{ID: "packages/app/app.test.mjs::imports workspace and cached deps", File: "packages/app/app.test.mjs", Name: "imports workspace and cached deps"}}}
	repA, err := Run(ctx, wtA, nil, Options{TempDir: t.TempDir(), PrepareCacheDir: cacheRoot, Prepare: []PrepareOption{item}, Tests: []TestOption{testOpt}})
	if err != nil || !repA.Passed || len(repA.Commands) != 2 || repA.Commands[0].Skipped != "" {
		t.Fatalf("worktree A workspace prepare+test: report=%+v err=%v", repA, err)
	}
	assertPathAbsent(t, filepath.Join(wtA, "node_modules"))
	assertFileContent(t, filepath.Join(wtA, "packages", "lib", "index.mjs"), "export const val = 'from-wt-A';\n")
	if err := os.RemoveAll(wtA); err != nil {
		t.Fatal(err)
	}

	// Worktree B hits cache after worktree A is deleted, resolving workspace packages to worktree B itself.
	wtB := filepath.Join(t.TempDir(), "wt-b")
	seedPrepareWorkspaceDir(t, wtB, "from-wt-B")
	repB, err := Run(ctx, wtB, nil, Options{TempDir: t.TempDir(), PrepareCacheDir: cacheRoot, Prepare: []PrepareOption{item}, Tests: []TestOption{testOpt}})
	if err != nil || !repB.Passed || len(repB.Commands) != 2 || repB.Commands[0].Skipped != "prepare cache hit" {
		t.Fatalf("worktree B workspace cache hit: report=%+v err=%v", repB, err)
	}
	assertPathAbsent(t, filepath.Join(wtB, "node_modules"))
	assertFileContent(t, filepath.Join(wtB, "packages", "lib", "index.mjs"), "export const val = 'from-wt-B';\n")

	// Existing user node_modules is backed up during workspace overlay mount and restored cleanly on cleanup.
	wtC := filepath.Join(t.TempDir(), "wt-c")
	seedPrepareWorkspaceDir(t, wtC, "from-wt-C")
	writeKeyFile(t, wtC, "node_modules/user-keep.txt", "keep-me")
	resC, cleanupC, err := Prepare(ctx, wtC, []PrepareOption{item}, Options{PrepareCacheDir: cacheRoot})
	if err != nil || len(resC) != 1 || resC[0].Skipped != "prepare cache hit" {
		t.Fatalf("worktree C backup overlay: res=%+v err=%v", resC, err)
	}
	assertFileContent(t, filepath.Join(wtC, "node_modules", "lib", "index.mjs"), "export const val = 'from-wt-C';\n")
	assertWorkspaceOverlayLayout(t, cacheRoot, wtC)
	if err := cleanupC(); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(wtC, "node_modules", "user-keep.txt"), "keep-me")
	assertFileContent(t, filepath.Join(wtC, "packages", "lib", "index.mjs"), "export const val = 'from-wt-C';\n")
	checkNoBackups(t, cacheRoot)
}
