package codegraph

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

type cacheEntryFixture struct {
	Name string `json:"name"`
	Ver  int    `json:"ver"`
}

func TestDiskCacheContentHash(t *testing.T) {
	t.Run("mtime_change_hits_content_hash_and_content_change_misses", testCacheMtimeAndContentChange)
	t.Run("corrupt_cache_json_recovers_as_miss_and_replaces", testCacheCorruptRecovery)
	t.Run("concurrent_corrupt_cache_and_tool_recovery_preserves_valid_file", testConcurrentCorruptRecovery)
	t.Run("publish_tool_reuses_hash_and_recovers_corruption", testPublishTool)
	t.Run("sha256_multi_part_length_delimited", testSHA256Boundary)
	t.Run("filesystem_root_realpath_identity", func(t *testing.T) {
		if got := normalizeRealpathTarget(t.TempDir(), string(filepath.Separator)); got != "abs:/" {
			t.Fatalf("filesystem root identity = %q; want abs:/", got)
		}
	})
	t.Run("glob_braces_negation_and_prefix", testSlashGlobMatcher)
	t.Run("discover_files_filters_exclusions_symlinks_and_roots", testDiscoverFiles)
	t.Run("explicit_roots_enforce_link_forbidden_and_exclude_boundaries", testExplicitRootBoundaries)
	t.Run("invalid_root_returns_sentinel", testInvalidRoot)
	t.Run("parse_json_keys_nested_and_non_object", testParseJSONKeys)
}

func testCacheMtimeAndContentChange(t *testing.T) {
	root, cache := t.TempDir(), newDiskCache(t.TempDir())
	srcPath := filepath.Join(root, "a.go")
	writeFile(t, srcPath, "package a\nfunc F() int { return 1 }\n")

	hash1 := readHash(t, srcPath)
	mustWriteJSON(t, cache, "go", hash1, cacheEntryFixture{Name: "F", Ver: 1})

	// Changing mtime without changing contents must still produce the same content hash and hit cache.
	for _, ts := range []time.Time{
		time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
		time.Date(2025, 6, 7, 8, 9, 10, 0, time.UTC),
	} {
		if err := os.Chtimes(srcPath, ts, ts); err != nil {
			t.Fatal(err)
		}
		var got cacheEntryFixture
		if !cache.readJSON("go", readHash(t, srcPath), &got) || got.Ver != 1 {
			t.Fatalf("expected cache hit after mtime %v, got %+v", ts, got)
		}
	}

	writeFile(t, srcPath, "package a\nfunc F() int { return 2 }\n")
	hash2 := readHash(t, srcPath)
	if hash2 == hash1 {
		t.Fatal("expected new content hash after file modification")
	}
	var miss cacheEntryFixture
	if cache.readJSON("go", hash2, &miss) {
		t.Fatal("expected cache miss for modified content")
	}
	mustWriteJSON(t, cache, "go", hash2, cacheEntryFixture{Name: "F", Ver: 2})
	var got cacheEntryFixture
	if !cache.readJSON("go", hash2, &got) || got.Ver != 2 {
		t.Fatalf("expected cache hit for hash2, got %+v", got)
	}
}

func testCacheCorruptRecovery(t *testing.T) {
	cacheDir := t.TempDir()
	cache := newDiskCache(cacheDir)
	digest := sha256Hex([]byte("sample"))

	writeFile(t, filepath.Join(cacheDir, "go", digest+".json"), "{not valid json")
	var broken cacheEntryFixture
	if cache.readJSON("go", digest, &broken) {
		t.Fatal("expected cache miss on corrupted JSON")
	}
	mustWriteJSON(t, cache, "go", digest, cacheEntryFixture{Name: "Recovered", Ver: 3})
	var recovered cacheEntryFixture
	if !cache.readJSON("go", digest, &recovered) || recovered != (cacheEntryFixture{Name: "Recovered", Ver: 3}) {
		t.Fatalf("expected recovered cache entry, got %+v", recovered)
	}
}

func testConcurrentCorruptRecovery(t *testing.T) {
	t.Run("json_late_recovery_preserves_published_entry", testConcurrentJSONRecovery)
	t.Run("tool_late_recovery_preserves_published_path", testConcurrentToolRecovery)
}

func testConcurrentJSONRecovery(t *testing.T) {
	cacheDir := t.TempDir()
	cache := newDiskCache(cacheDir)
	digest := sha256Hex([]byte("concurrent-json"))
	target := filepath.Join(cacheDir, "go", digest+".json")
	writeFile(t, target, "{corrupted")
	corruptInfo := mustStat(t, target)

	// readJSON must report a miss without removing or replacing the shared target.
	var broken cacheEntryFixture
	if cache.readJSON("go", digest, &broken) {
		t.Fatal("expected cache miss on corrupt JSON")
	}
	if !os.SameFile(corruptInfo, mustStat(t, target)) {
		t.Fatal("readJSON removed or replaced shared target on corrupt JSON")
	}

	bReadCorrupt, aPublished := make(chan struct{}), make(chan struct{})
	var closeBRead, closeAPub sync.Once
	releaseBRead := func() { closeBRead.Do(func() { close(bReadCorrupt) }) }
	releaseAPub := func() { closeAPub.Do(func() { close(aPublished) }) }
	errCh := make(chan error, 2)
	var sentinelInfo os.FileInfo
	sentinel := filepath.Join(cacheDir, "json-sentinel")
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		defer releaseBRead()
		lateBytes := []byte(`{"name":"B","ver":1}`)
		err := publishValidContent(target, lateBytes, func(existing []byte) bool {
			if len(existing) > 0 && existing[0] == '{' && json.Valid(existing) {
				return true
			}
			releaseBRead()
			<-aPublished
			return false
		})
		if err != nil {
			errCh <- fmt.Errorf("worker B late JSON recovery: %w", err)
		}
	}()

	go func() {
		defer wg.Done()
		defer releaseAPub()
		<-bReadCorrupt
		if err := cache.writeJSON("go", digest, cacheEntryFixture{Name: "A", Ver: 1}); err != nil {
			errCh <- fmt.Errorf("worker A writeJSON: %w", err)
			return
		}
		// Pin Worker A's published file with a hard link so unlinking target cannot reuse its file ID.
		if err := os.Link(target, sentinel); err != nil {
			errCh <- fmt.Errorf("worker A pin hard link: %w", err)
			return
		}
		var err error
		if sentinelInfo, err = os.Stat(sentinel); err != nil {
			errCh <- fmt.Errorf("worker A stat sentinel: %w", err)
			return
		}
		releaseAPub()
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if !os.SameFile(sentinelInfo, mustStat(t, target)) {
		t.Fatal("late JSON recovery deleted or replaced Worker A's published file")
	}
	var final cacheEntryFixture
	if !cache.readJSON("go", digest, &final) || final != (cacheEntryFixture{Name: "A", Ver: 1}) {
		t.Fatalf("expected Worker A's entry preserved, got %+v", final)
	}
}

func testConcurrentToolRecovery(t *testing.T) {
	cacheDir := t.TempDir()
	cache := newDiskCache(cacheDir)
	payload := []byte("console.log('tool-valid');\n")
	target := filepath.Join(cacheDir, "bin", fmt.Sprintf("ts-analyzer-%s.mjs", sha256Hex(payload)[:16]))
	writeFile(t, target, "corrupted-tool")

	bReadCorrupt, aPublished := make(chan struct{}), make(chan struct{})
	var closeBRead, closeAPub sync.Once
	releaseBRead := func() { closeBRead.Do(func() { close(bReadCorrupt) }) }
	releaseAPub := func() { closeAPub.Do(func() { close(aPublished) }) }
	errCh := make(chan error, 2)
	var pathA string
	var sentinelInfo os.FileInfo
	sentinel := filepath.Join(cacheDir, "tool-sentinel")
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		defer releaseBRead()
		err := publishValidContent(target, payload, func(existing []byte) bool {
			if bytes.Equal(existing, payload) {
				return true
			}
			releaseBRead()
			<-aPublished
			return false
		})
		if err != nil {
			errCh <- fmt.Errorf("worker B late tool recovery: %w", err)
		}
	}()

	go func() {
		defer wg.Done()
		defer releaseAPub()
		<-bReadCorrupt
		p, err := cache.publishTool("ts-analyzer", ".mjs", payload)
		if err != nil {
			errCh <- fmt.Errorf("worker A publishTool: %w", err)
			return
		}
		pathA = p
		// Pin Worker A's published tool with a hard link so unlinking target cannot reuse its file ID.
		if err := os.Link(p, sentinel); err != nil {
			errCh <- fmt.Errorf("worker A pin hard link: %w", err)
			return
		}
		if sentinelInfo, err = os.Stat(sentinel); err != nil {
			errCh <- fmt.Errorf("worker A stat sentinel: %w", err)
			return
		}
		releaseAPub()
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if pathA != target {
		t.Fatalf("publishTool returned %q, want %q", pathA, target)
	}
	if !os.SameFile(sentinelInfo, mustStat(t, pathA)) {
		t.Fatal("late tool recovery deleted or replaced Worker A's published tool file")
	}
	if data, err := fileio.ReadFile(pathA); err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("tool missing or corrupted after late recovery: err=%v data=%q", err, string(data))
	}
}

func mustStat(t *testing.T, p string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat %s: %v", p, err)
	}
	return info
}

func testPublishTool(t *testing.T) {
	cache := newDiskCache(t.TempDir())
	payload := []byte("console.log('analyzer');\n")
	p1, err := cache.publishTool("ts-analyzer", ".mjs", payload)
	if err != nil {
		t.Fatalf("publishTool first: %v", err)
	}
	wantBase := "ts-analyzer-" + sha256Hex(payload)[:16] + ".mjs"
	if filepath.Base(p1) != wantBase {
		t.Fatalf("published base = %q, want %q", filepath.Base(p1), wantBase)
	}
	if p2, err := cache.publishTool("ts-analyzer", ".mjs", payload); err != nil || p2 != p1 {
		t.Fatalf("publishTool reuse = (%q, %v), want (%q, nil)", p2, err, p1)
	}
	writeFile(t, p1, "corrupted")
	p3, err := cache.publishTool("ts-analyzer", ".mjs", payload)
	if err != nil || p3 != p1 {
		t.Fatalf("publishTool recover = (%q, %v)", p3, err)
	}
	if data, err := os.ReadFile(p3); err != nil || string(data) != string(payload) {
		t.Fatalf("recovered tool content = %q, %v", string(data), err)
	}
}

func testSHA256Boundary(t *testing.T) {
	if h1, h2 := sha256Hex([]byte("ab"), []byte("c")), sha256Hex([]byte("a"), []byte("bc")); h1 == h2 {
		t.Fatalf("expected length-delimited hashes to differ: %s", h1)
	}
}

func testSlashGlobMatcher(t *testing.T) {
	for _, tc := range []struct {
		name     string
		patterns []string
		file     string
		want     bool
	}{
		{"empty_patterns", nil, "src/a.ts", false},
		{"brace_match_ts", []string{"web/src/**/*.{ts,tsx}"}, "web/src/screens/board.ts", true},
		{"brace_match_tsx", []string{"web/src/**/*.{ts,tsx}"}, "web/src/screens/board.tsx", true},
		{"brace_miss_css", []string{"web/src/**/*.{ts,tsx}"}, "web/src/screens/board.css", false},
		{"nested_braces", []string{"a/{b,c/{d,e}}.go"}, "a/c/e.go", true},
		{"nested_braces_miss", []string{"a/{b,c/{d,e}}.go"}, "a/c/f.go", false},
		{"negation_excludes", []string{"web/src/**/*.{ts,tsx}", "!web/src/**/*.test.{ts,tsx}"}, "web/src/a.test.ts", false},
		{"negation_keeps_non_test", []string{"web/src/**/*.{ts,tsx}", "!web/src/**/*.test.{ts,tsx}"}, "web/src/a.tsx", true},
		{"reinclude_after_negation", []string{"gen/**", "!gen/**/*.go", "gen/keep.go"}, "gen/keep.go", true},
		{"dir_prefix_match", []string{"generated/"}, "generated/sub/a.go", true},
		{"dir_prefix_boundary", []string{"generated/"}, "generated2/a.go", false},
		{"trailing_doublestar_requires_child", []string{"pkg/**"}, "pkg", false},
		{"trailing_doublestar_matches_child", []string{"pkg/**"}, "pkg/a.go", true},
		{"backslash_normalized", []string{`web\src\*.{ts,tsx}`}, `web\src\app.tsx`, true},
		{"negation_only_matches_other", []string{"!vendor/**"}, "core/a.go", true},
		{"negation_only_excludes_hit", []string{"!vendor/**"}, "vendor/a.go", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchSlashGlobList(tc.patterns, tc.file); got != tc.want {
				t.Fatalf("matchSlashGlobList(%v, %q) = %v, want %v", tc.patterns, tc.file, got, tc.want)
			}
		})
	}
}

func testDiscoverFiles(t *testing.T) {
	root, outside := seedDiscoveryFixture(t)
	createDirLink(t, outside, filepath.Join(root, "linked_outside_dir"))
	createDirLink(t, filepath.Join(root, "core"), filepath.Join(root, "linked_inside_dir"))
	hasFileLinks := createFileLinksIfAllowed(t, root, outside)

	spec := SourceSpec{
		Exclude: []string{
			"core/*.gen.{go,ts}",
			"web/src/**/*.test.{ts,tsx}",
			"!web/src/keep.test.ts",
			"generated/",
			"!generated/keep.go",
		},
	}
	goFiles, tsFiles, pyFiles, jsonFiles, err := discoverFiles(root, spec)
	if err != nil {
		t.Fatalf("discoverFiles: %v", err)
	}
	wantGo := []string{"core/a.go", "generated/keep.go"}
	if hasFileLinks {
		wantGo = []string{"core/a.go", "core/alias.go", "generated/keep.go"}
	}
	assertRelPaths(t, "goFiles", goFiles, wantGo)
	assertRelPaths(t, "tsFiles", tsFiles, []string{"web/src/app.tsx", "web/src/keep.test.ts"})
	assertRelPaths(t, "pyFiles", pyFiles, []string{"py/mod.py"})
	assertRelPaths(t, "jsonFiles", jsonFiles, []string{"core/lang/en/cli.json"})

	// Explicit root pointing at a directory link outside root must not be traversed.
	linkedGo, _, _, _, err := discoverFiles(root, SourceSpec{Roots: []string{"linked_outside_dir"}})
	if err != nil || len(linkedGo) != 0 {
		t.Fatalf("linked_outside_dir root = (%v, %v), want empty", linkedGo, err)
	}
	// Resolved target containment must reject outside files and .git/.theora targets.
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if isAllowedResolvedPath(realRoot, filepath.Join(outside, "secret.go")) {
		t.Fatal("outside link target must be rejected")
	}
	if isAllowedResolvedPath(realRoot, filepath.Join(realRoot, ".git", "hooks.go")) {
		t.Fatal(".git link target must be rejected")
	}
	if !isAllowedResolvedPath(realRoot, filepath.Join(realRoot, "core", "a.go")) {
		t.Fatal("in-root link target must be accepted")
	}

	vendorGo, _, _, _, err := discoverFiles(root, SourceSpec{Roots: []string{"vendor/pkg"}})
	if err != nil {
		t.Fatalf("discoverFiles explicit vendor root: %v", err)
	}
	assertRelPaths(t, "vendorGo", vendorGo, []string{"vendor/pkg/included_later.go"})
}

func testExplicitRootBoundaries(t *testing.T) {
	root, outside := seedDiscoveryFixture(t)
	writeFile(t, filepath.Join(outside, "subdir", "nested.go"), "package outside\n")
	writeFile(t, filepath.Join(outside, "a.py"), "def leak(): pass\n")
	writeFile(t, filepath.Join(root, ".theora", "worktrees", "w.go"), "package w\n")
	writeFile(t, filepath.Join(root, ".git", "hooks", "a.py"), "def hook(): pass\n")
	writeFile(t, filepath.Join(root, "generated", "subdir", "a.go"), "package gen\n")
	createDirLink(t, outside, filepath.Join(root, "link"))
	hasFileLinks := createFileLinksIfAllowed(t, root, outside)

	// Positive control: without Exclude, generated/subdir is discovered.
	ctrlGo, _, _, _, err := discoverFiles(root, SourceSpec{Roots: []string{"generated/subdir"}})
	if err != nil {
		t.Fatalf("positive control discoverFiles: %v", err)
	}
	assertRelPaths(t, "ctrlGo", ctrlGo, []string{"generated/subdir/a.go"})

	for _, tc := range []struct {
		name string
		spec SourceSpec
	}{
		{"dir_link_subdir", SourceSpec{Roots: []string{"link/subdir"}}},
		{"dir_link_file", SourceSpec{Roots: []string{"link/a.py"}}},
		{"theora_subdir", SourceSpec{Roots: []string{".theora/worktrees"}}},
		{"git_file", SourceSpec{Roots: []string{".git/hooks/a.py"}}},
		{"excluded_regular_file", SourceSpec{Roots: []string{"core/a.go"}, Exclude: []string{"core/a.go"}}},
		{"excluded_ancestor_dir", SourceSpec{Roots: []string{"generated/subdir"}, Exclude: []string{"generated"}}},
		{"excluded_ancestor_file", SourceSpec{Roots: []string{"generated/subdir/a.go"}, Exclude: []string{"generated"}}},
		{"excluded_exact_dir_root", SourceSpec{Roots: []string{"generated"}, Exclude: []string{"generated"}}},
		{"excluded_ancestor_with_negation_drop_file", SourceSpec{Roots: []string{"generated/drop.go"}, Exclude: []string{"generated", "!generated/keep.go"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			goF, tsF, pyF, jsF, err := discoverFiles(root, tc.spec)
			if err != nil || len(goF)+len(tsF)+len(pyF)+len(jsF) != 0 {
				t.Fatalf("discoverFiles(%+v) = (%d,%d,%d,%d, %v), want 0 files", tc.spec, len(goF), len(tsF), len(pyF), len(jsF), err)
			}
		})
	}
	// Bare ancestor Exclude + !negation must exclude drop.go and keep.go consistently for
	// default walk, explicit dir root, and explicit file root.
	negExclude := []string{"generated", "!generated/keep.go"}
	for _, tc := range []struct {
		name string
		spec SourceSpec
		want []string
	}{
		{"neg_ancestor_dir_root", SourceSpec{Roots: []string{"generated"}, Exclude: negExclude}, []string{"generated/keep.go"}},
		{"neg_ancestor_file_root", SourceSpec{Roots: []string{"generated/keep.go"}, Exclude: negExclude}, []string{"generated/keep.go"}},
		{"neg_ancestor_default_walk", SourceSpec{Exclude: negExclude}, []string{"core/a.go", "core/skip.gen.go", "generated/keep.go"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			goF, _, _, _, err := discoverFiles(root, tc.spec)
			if err != nil {
				t.Fatalf("discoverFiles(%+v): %v", tc.spec, err)
			}
			want := tc.want
			if hasFileLinks && tc.name == "neg_ancestor_default_walk" {
				want = []string{"core/a.go", "core/alias.go", "core/skip.gen.go", "generated/keep.go"}
			}
			assertRelPaths(t, tc.name, goF, want)
		})
	}
	if hasFileLinks {
		if err := os.Symlink(filepath.Join(root, "core", "a.go"), filepath.Join(root, "generated", "subdir", "alias.go")); err != nil {
			t.Fatalf("create excluded ancestor file link: %v", err)
		}
		for _, spec := range []SourceSpec{
			{Roots: []string{"core/alias.go"}, Exclude: []string{"core/alias.go"}},
			{Roots: []string{"generated/subdir/alias.go"}, Exclude: []string{"generated"}},
		} {
			goF, _, _, _, err := discoverFiles(root, spec)
			if err != nil || len(goF) != 0 {
				t.Fatalf("excluded direct file link (%+v) = (%v, %v), want empty", spec, goF, err)
			}
		}
		dupGo, _, _, _, err := discoverFiles(root, SourceSpec{Roots: []string{"core/alias.go", "core/alias.go"}})
		if err != nil {
			t.Fatalf("duplicate direct file link: %v", err)
		}
		assertRelPaths(t, "dupGo", dupGo, []string{"core/alias.go"})
	}
}

func createDirLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	}
	if runtime.GOOS != "windows" {
		t.Fatalf("create directory symlink %s -> %s failed", link, target)
	}
	res, err := gate.RunCommand(t.Context(), filepath.Dir(link), []string{"cmd", "/c", "mklink", "/J", link, target}, gate.Options{})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("create Windows junction %s -> %s: err=%v exit=%d out=%s", link, target, err, res.ExitCode, res.Stderr)
	}
}

func createFileLinksIfAllowed(t *testing.T, root, outside string) bool {
	t.Helper()
	err := os.Symlink(filepath.Join(outside, "secret.go"), filepath.Join(root, "core", "escape.go"))
	if err != nil {
		if runtime.GOOS == "windows" {
			return false
		}
		t.Fatalf("create outside file symlink: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "core", "a.go"), filepath.Join(root, "core", "alias.go")); err != nil {
		t.Fatalf("create inside file symlink: %v", err)
	}
	return true
}

func seedDiscoveryFixture(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root, outside = filepath.Join(base, "repo"), filepath.Join(base, "outside")
	writeFile(t, filepath.Join(outside, "secret.go"), "package secret\n")
	files := map[string]string{
		"core/a.go":                    "package core\n",
		"core/skip.gen.go":             "package core\n",
		".git/hooks.go":                "package git\n",
		".theora/cache.go":             "package theora\n",
		"node_modules/pkg/index.ts":    "export const x = 1\n",
		"dist/bundle.js":               "console.log(1)\n",
		"web/src/app.tsx":              "export const App = () => null\n",
		"web/src/app.test.ts":          "test('x', () => {})\n",
		"web/src/keep.test.ts":         "test('k', () => {})\n",
		"py/mod.py":                    "def f(): return 1\n",
		"core/lang/en/cli.json":        `{"k": "v"}`,
		"web/package-lock.json":        `{"lockfileVersion": 3}`,
		"generated/drop.go":            "package gen\n",
		"generated/keep.go":            "package gen\n",
		"vendor/pkg/included_later.go": "package pkg\n",
	}
	for rel, content := range files {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), content)
	}
	return root, outside
}

func testInvalidRoot(t *testing.T) {
	fileRoot := filepath.Join(t.TempDir(), "notadir.txt")
	writeFile(t, fileRoot, "x")
	missingRoot := filepath.Join(t.TempDir(), "does-not-exist")
	validRoot := t.TempDir()

	for _, tc := range []struct {
		name string
		root string
		spec SourceSpec
	}{
		{"empty", "", SourceSpec{}},
		{"missing", missingRoot, SourceSpec{}},
		{"regular_file", fileRoot, SourceSpec{}},
		{"escaping_spec_root", validRoot, SourceSpec{Roots: []string{"../escape"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, _, err := discoverFiles(tc.root, tc.spec); !errors.Is(err, ErrInvalidRoot) {
				t.Fatalf("discoverFiles(%q) err = %v, want ErrInvalidRoot", tc.root, err)
			}
		})
	}
}

func testParseJSONKeys(t *testing.T) {
	a := parseJSONKeys([]byte(`{"plain":"v1","cli":{"usage":"Show","nested":{"title":"Hi"}}}`))
	b := parseJSONKeys([]byte(`{  "cli" : { "nested": { "title": "Hi" }, "usage": "Show" }, "plain": "v1" }`))
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("normalized JSON hashes differ: %v vs %v", a, b)
	}
	for _, key := range []string{"plain", "cli.usage", "usage", "cli.nested.title", "title"} {
		if a[key] == "" {
			t.Fatalf("missing expected key %q in %v", key, a)
		}
	}
	c := parseJSONKeys([]byte(`{"plain":"v1","cli":{"usage":"Changed","nested":{"title":"Hi"}}}`))
	if c["cli.usage"] == a["cli.usage"] || c["usage"] == a["usage"] {
		t.Fatal("expected cli.usage and leaf usage hashes to change")
	}
	if c["plain"] != a["plain"] || c["cli.nested.title"] != a["cli.nested.title"] {
		t.Fatal("unchanged keys should preserve hashes")
	}
	for _, raw := range []string{`[1,2,3]`, `"scalar"`, `42`, `null`, `{invalid`} {
		if got := parseJSONKeys([]byte(raw)); got != nil {
			t.Fatalf("parseJSONKeys(%s) = %v, want nil", raw, got)
		}
	}
}

func mustWriteJSON(t *testing.T, cache *diskCache, bucket, digest string, v any) {
	t.Helper()
	if err := cache.writeJSON(bucket, digest, v); err != nil {
		t.Fatalf("writeJSON(%s, %s): %v", bucket, digest, err)
	}
}

func writeFile(t *testing.T, full, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func readHash(t *testing.T, full string) string {
	t.Helper()
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	return sha256Hex(data)
}

func assertRelPaths(t *testing.T, label string, files []sourceFile, want []string) {
	t.Helper()
	got := make([]string, len(files))
	for i, f := range files {
		got[i] = f.RelPath
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
}

func testTSCacheDirectoryAlias(t *testing.T) {
	root, storage := t.TempDir(), t.TempDir()
	alias := filepath.Join(t.TempDir(), "cache-link")
	createDirLink(t, storage, alias)
	writeFile(t, filepath.Join(root, "src", "view.tsx"), "export const view = <div />;\n")
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{"compilerOptions":{"jsx":"react-jsx","module":"ESNext","moduleResolution":"Bundler"}}`)
	cold := mustBuild(t, root, alias, SourceSpec{}, BuildOptions{})
	t.Setenv("PATH", t.TempDir())
	warm := mustBuild(t, root, alias, SourceSpec{}, BuildOptions{})
	if warm.Stats.Files == 0 || warm.Stats.CacheHits != warm.Stats.Files {
		t.Fatalf("aliased cache: hits=%d files=%d", warm.Stats.CacheHits, warm.Stats.Files)
	}
	assertGraphsEqualIgnoringCacheHits(t, cold, warm)
}
