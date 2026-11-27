package gate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
)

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
		{"prepared_results_continuous_steps", checkPreparedResultsSteps},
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
	hash, err := prepareItemHash(dir, norm[0])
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
