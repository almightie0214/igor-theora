package codegraph

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

type steppingIdleClock struct {
	calls atomic.Int32
}

func (c *steppingIdleClock) Now() time.Time {
	n := c.calls.Add(1)
	return time.Unix(0, 0).Add(time.Duration(n-1) * time.Hour)
}

func (*steppingIdleClock) WithTimeout(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 0)
}

func TestAnalyzePythonExecutionAndCache(t *testing.T) {
	t.Run("content_hash_cache_skips_python_subprocess_and_partial_hit", testPythonCacheAndPartialMiss)
	t.Run("snapshot_consistency_prevents_cache_poisoning", testPythonSnapshotConsistency)
	t.Run("nil_cache_and_target_py_scan_collision_isolation", testPythonNilCacheAndNameCollision)
	t.Run("windowsapps_stub_candidate_ordering_and_skip", testPythonWindowsAppsStubSkip)
	t.Run("missing_interpreter_returns_sentinel", testPythonInterpreterNotFound)
	t.Run("cancellation_and_idle_timeout_errors", testPythonCancelAndIdleTimeout)
	t.Run("syntax_error_file_isolated_with_raw_hash", testPythonSyntaxErrorIsolation)
}

func testPythonCacheAndPartialMiss(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	cache := newDiskCache(cacheDir)
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py": "",
		"pkg/alpha.py":    "def alpha():\n    return 'a'\n",
		"pkg/beta.py":     "from .alpha import alpha\ndef beta():\n    return alpha()\n",
	})
	files := discoverPyFiles(t, root)
	out1, err := analyzePython(context.Background(), root, files, cache, BuildOptions{})
	if err != nil {
		t.Fatalf("first analyzePython failed: %v", err)
	}
	if out1.CacheHits != 0 {
		t.Fatalf("first CacheHits = %d, want 0", out1.CacheHits)
	}
	assertGlobCount(t, filepath.Join(cacheDir, "bin", "py-analyzer-*.py"), 1)
	assertGlobCount(t, filepath.Join(cacheDir, "bin", "py-scan-*.py"), 1)
	assertGlobCount(t, filepath.Join(cacheDir, "py", "*.json"), len(files))

	// Touch mtime on every file and strip PATH/LOCALAPPDATA so any subprocess attempt would fail.
	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, f := range files {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(f.RelPath)), past, past); err != nil {
			t.Fatal(err)
		}
	}
	origPath, origLocal := os.Getenv("PATH"), os.Getenv("LOCALAPPDATA")
	emptyDir := t.TempDir()
	t.Setenv("PATH", emptyDir)
	t.Setenv("LOCALAPPDATA", emptyDir)

	out2, err := analyzePython(context.Background(), root, discoverPyFiles(t, root), cache, BuildOptions{})
	if err != nil {
		t.Fatalf("cached analyzePython failed without python on PATH: %v", err)
	}
	if out2.CacheHits != len(files) {
		t.Fatalf("second CacheHits = %d, want %d", out2.CacheHits, len(files))
	}
	if !reflect.DeepEqual(out1.Decls, out2.Decls) || !reflect.DeepEqual(out1.Edges, out2.Edges) {
		t.Fatalf("cached output diverged from cold output")
	}

	// Modify one file only and restore PATH: expect partial cache hit (N-1 hits, 1 miss).
	t.Setenv("PATH", origPath)
	t.Setenv("LOCALAPPDATA", origLocal)
	writePyFiles(t, root, map[string]string{
		"pkg/alpha.py": "def alpha():\n    return 'a-v2'\n",
	})
	out3, err := analyzePython(context.Background(), root, discoverPyFiles(t, root), cache, BuildOptions{})
	if err != nil {
		t.Fatalf("partial-hit analyzePython failed: %v", err)
	}
	if out3.CacheHits != len(files)-1 {
		t.Fatalf("partial CacheHits = %d, want %d", out3.CacheHits, len(files)-1)
	}
}

func testPythonSnapshotConsistency(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	cache := newDiskCache(cacheDir)
	srcA := "def func_a():\n    return 'A'\n"
	srcB := "def func_b():\n    return 'B'\n"
	writePyFiles(t, root, map[string]string{"mod.py": srcA})
	snapFiles := discoverPyFiles(t, root)

	// Simulate concurrent edit on disk between discovery (content A) and Python execution (content B).
	writePyFiles(t, root, map[string]string{"mod.py": srcB})
	outA, err := analyzePython(context.Background(), root, snapFiles, cache, BuildOptions{})
	if err != nil {
		t.Fatalf("analyzePython on snapshot A failed: %v", err)
	}
	if !hasDeclID(outA.Decls, "mod.py#func:func_a") || hasDeclID(outA.Decls, "mod.py#func:func_b") {
		t.Fatalf("expected snapshot A declarations, got %+v", outA.Decls)
	}

	// Reverting disk to A must hit the valid cache for A, never poisoned by B.
	writePyFiles(t, root, map[string]string{"mod.py": srcA})
	outHit, err := analyzePython(context.Background(), root, discoverPyFiles(t, root), cache, BuildOptions{})
	if err != nil {
		t.Fatalf("cached analyzePython failed: %v", err)
	}
	if outHit.CacheHits != 1 || !hasDeclID(outHit.Decls, "mod.py#func:func_a") || hasDeclID(outHit.Decls, "mod.py#func:func_b") {
		t.Fatalf("expected clean cache hit for A, hits=%d decls=%+v", outHit.CacheHits, outHit.Decls)
	}

	// If a caller supplies a sourceFile without Bytes and disk content differs from Hash, cache must NOT be poisoned.
	cache2 := newDiskCache(t.TempDir())
	writePyFiles(t, root, map[string]string{"mod.py": srcB})
	staleSpec := []sourceFile{{RelPath: "mod.py", Hash: sha256Hex([]byte(srcA)), Bytes: nil}}
	if _, err := analyzePython(context.Background(), root, staleSpec, cache2, BuildOptions{}); err != nil {
		t.Fatalf("analyzePython without Bytes failed: %v", err)
	}
	writePyFiles(t, root, map[string]string{"mod.py": srcA})
	outVerify, err := analyzePython(context.Background(), root, discoverPyFiles(t, root), cache2, BuildOptions{})
	if err != nil {
		t.Fatalf("verify analyzePython failed: %v", err)
	}
	if outVerify.CacheHits != 0 || !hasDeclID(outVerify.Decls, "mod.py#func:func_a") || hasDeclID(outVerify.Decls, "mod.py#func:func_b") {
		t.Fatalf("mismatched hash must not poison cache: hits=%d decls=%+v", outVerify.CacheHits, outVerify.Decls)
	}
}

func testPythonNilCacheAndNameCollision(t *testing.T) {
	root := t.TempDir()
	// Target repo contains a file literally named py_scan.py that raises on import to prove isolation.
	writePyFiles(t, root, map[string]string{
		"py_scan.py": "raise RuntimeError('target py_scan must not be imported')\ndef target_fn():\n    return 1\n",
		"main.py":    "def entry():\n    return 2\n",
	})
	files := discoverPyFiles(t, root)
	out, err := analyzePython(context.Background(), root, files, nil, BuildOptions{})
	if err != nil {
		t.Fatalf("analyzePython with nil cache and target py_scan.py failed: %v", err)
	}
	if !hasDeclID(out.Decls, "py_scan.py#func:target_fn") || !hasDeclID(out.Decls, "main.py#func:entry") {
		t.Fatalf("expected both target decls, got %+v", out.Decls)
	}
}

func testPythonWindowsAppsStubSkip(t *testing.T) {
	// 1) Pure candidate ordering test (cross-platform): venv -> non-stub PATH -> LOCALAPPDATA -> deferred WindowsApps 0-byte stub.
	tmp := t.TempDir()
	projRoot := filepath.Join(tmp, "proj")
	winAppsDir := filepath.Join(tmp, "Microsoft", "WindowsApps")
	realDir := filepath.Join(tmp, "realbin")
	localApp := filepath.Join(tmp, "localapp")

	venvPy := filepath.Join(projRoot, ".venv", "Scripts", "python.exe")
	stubPy := filepath.Join(winAppsDir, "python.exe")
	realPy := filepath.Join(realDir, "python.exe")
	localPy := filepath.Join(localApp, "Python", "bin", "python.exe")

	writeFile(t, venvPy, "venv-bin")
	writeFile(t, stubPy, "")
	writeFile(t, realPy, "real-bin")
	writeFile(t, localPy, "local-bin")

	pathEnv := strings.Join([]string{winAppsDir, realDir}, string(os.PathListSeparator))
	got := collectPythonCandidates(projRoot, pathEnv, localApp, "windows")
	want := []string{venvPy, realPy, localPy, stubPy}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("collectPythonCandidates =\n%v\nwant =\n%v", got, want)
	}

	// 2) End-to-end execution with a 0-byte WindowsApps stub prepended to real PATH.
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, map[string]string{"mod.py": "def ok():\n    return 1\n"})
	fakeApps := filepath.Join(t.TempDir(), "WindowsApps")
	for _, name := range []string{"python.exe", "python3.exe", "python", "python3"} {
		writeFile(t, filepath.Join(fakeApps, name), "")
	}
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeApps+string(os.PathListSeparator)+origPath)
	out, err := analyzePython(context.Background(), root, discoverPyFiles(t, root), newDiskCache(cacheDir), BuildOptions{})
	if err != nil {
		t.Fatalf("analyzePython with prepended WindowsApps 0-byte stub failed: %v", err)
	}
	if !hasDeclID(out.Decls, "mod.py#func:ok") {
		t.Fatalf("expected mod.py#func:ok, got %+v", out.Decls)
	}

	// 3) When ONLY the 0-byte WindowsApps stub is present, it is skipped as unusable and returns ErrInterpreterNotFound.
	t.Setenv("PATH", fakeApps)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	_, err = analyzePython(context.Background(), root, discoverPyFiles(t, root), newDiskCache(t.TempDir()), BuildOptions{})
	if !errors.Is(err, ErrInterpreterNotFound) {
		t.Fatalf("expected ErrInterpreterNotFound for stub-only PATH, got %v", err)
	}
}

func testPythonInterpreterNotFound(t *testing.T) {
	root := t.TempDir()
	writePyFiles(t, root, map[string]string{"app.py": "def hello():\n    return 1\n"})
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	t.Setenv("LOCALAPPDATA", empty)

	_, err := analyzePython(context.Background(), root, discoverPyFiles(t, root), newDiskCache(t.TempDir()), BuildOptions{})
	if !errors.Is(err, ErrInterpreterNotFound) {
		t.Fatalf("expected ErrInterpreterNotFound, got %v", err)
	}
	if !isUnusablePythonCandidate(gate.CommandResult{ExitCode: 9009}) {
		t.Fatal("expected exit code 9009 to be classified as unusable stub on all platforms")
	}
}

func testPythonCancelAndIdleTimeout(t *testing.T) {
	root := t.TempDir()
	writePyFiles(t, root, map[string]string{"app.py": "def f():\n    return 1\n"})
	files := discoverPyFiles(t, root)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := analyzePython(ctx, root, files, newDiskCache(t.TempDir()), BuildOptions{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Verify IdleTimeout + Clock are forwarded to gate.RunCommand without wallclock sleeps.
	clk := &steppingIdleClock{}
	_, err = analyzePython(context.Background(), root, files, newDiskCache(t.TempDir()), BuildOptions{
		IdleTimeout: time.Second,
		Clock:       clk,
	})
	if clk.calls.Load() == 0 {
		t.Fatal("expected IdleTimeout/Clock to be forwarded to gate.RunCommand")
	}
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected nil or context.DeadlineExceeded with stepping idle clock, got %v", err)
	}
}

func testPythonSyntaxErrorIsolation(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	brokenV1 := "def broken(:\n    pass\n"
	writePyFiles(t, root, map[string]string{
		"good.py":   "def healthy():\n    return 42\n",
		"broken.py": brokenV1,
	})
	files1 := discoverPyFiles(t, root)
	out1, err := analyzePython(context.Background(), root, files1, newDiskCache(cacheDir), BuildOptions{})
	if err != nil {
		t.Fatalf("syntax error file must not fail analyzePython: %v", err)
	}
	if !hasDeclID(out1.Decls, "good.py#func:healthy") {
		t.Fatalf("good.py decl missing when broken.py exists: %+v", out1.Decls)
	}
	brokenInit1 := mustFindDecl(t, out1.Decls, "broken.py#init:<init>")
	if brokenInit1.BodyHash != sha256Hex([]byte(brokenV1)) {
		t.Fatalf("broken init BodyHash = %q, want raw sha256 %q", brokenInit1.BodyHash, sha256Hex([]byte(brokenV1)))
	}

	// Editing broken.py changes its raw BodyHash so ChangedDecls picks it up.
	g1, err := assembleGraph(context.Background(), len(files1), nil, 0, nil, out1)
	if err != nil {
		t.Fatal(err)
	}
	writePyFiles(t, root, map[string]string{"broken.py": "def broken(:\n    return 1\n"})
	files2 := discoverPyFiles(t, root)
	out2, err := analyzePython(context.Background(), root, files2, newDiskCache(cacheDir), BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	g2, err := assembleGraph(context.Background(), len(files2), nil, 0, nil, out2)
	if err != nil {
		t.Fatal(err)
	}
	changed := ChangedDecls(g1, g2, []string{"broken.py"})
	if !slices.Equal(changed, []DeclID{"broken.py#init:<init>"}) {
		t.Fatalf("ChangedDecls for broken.py = %v, want [broken.py#init:<init>]", changed)
	}
}

func writePyFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
}

func discoverPyFiles(t *testing.T, root string) []sourceFile {
	t.Helper()
	_, _, pyFiles, _, err := discoverFiles(root, SourceSpec{})
	if err != nil {
		t.Fatalf("discoverFiles: %v", err)
	}
	return pyFiles
}

func hasDeclID(decls []Decl, id DeclID) bool {
	return slices.ContainsFunc(decls, func(d Decl) bool { return d.ID == id })
}

func mustFindDecl(t *testing.T, decls []Decl, id DeclID) Decl {
	t.Helper()
	for _, d := range decls {
		if d.ID == id {
			return d
		}
	}
	t.Fatalf("decl %q not found in %d decls", id, len(decls))
	return Decl{}
}

func assertGlobCount(t *testing.T, pattern string, want int) {
	t.Helper()
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) != want {
		t.Fatalf("glob %q matched %d (%v), want %d (err=%v)", pattern, len(matches), matches, want, err)
	}
}

func assertEdgeTargets(t *testing.T, g *Graph, from DeclID, kind EdgeKind, want []DeclID) {
	t.Helper()
	var got []DeclID
	for _, e := range g.Forward[from] {
		if e.Kind == kind {
			got = append(got, e.To)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s (%s) targets = %v, want %v", from, kind, got, want)
	}
}

func filterContains(edges []Edge, kind EdgeKind, want DeclID) []DeclID {
	var out []DeclID
	for _, e := range edges {
		if e.Kind == kind {
			out = append(out, e.To)
		}
	}
	if !slices.Contains(out, want) {
		return []DeclID{want}
	}
	return out
}
