//theora:reads web/scripts/codegraph-ts/** web/scripts/build-codegraph-ts.mjs web/package.json web/package-lock.json
package codegraph

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func TestBuildMultiLanguageAndCache(t *testing.T) {
	t.Run("multi_language_flow_changes_assets_json_dynamic_and_resolver", testMultiLanguageFlow)
	t.Run("cache_hits_mtime_invariance_and_single_language_edit", testCacheAndPartialLanguageHit)
	t.Run("relative_root_and_cache_dir", testRelativeRootAndCacheDir)
	t.Run("ts_cache_directory_alias", testTSCacheDirectoryAlias)
	t.Run("ts_concurrent_mutation_never_poisons_cache", testTSConcurrentMutationNoCachePoisoning)
	t.Run("ts_workspace_and_non_workspace_type_and_json_deps", testTSWorkspaceAndLocalTypeDeps)
	t.Run("ts_tsconfig_extends_pkg_tsconfig_field_and_css_closure", testTSConfigExtendsAndNarrowRootsCSS)
	t.Run("ts_external_node_modules_cache_invalidation", testTSExternalNodeModulesCacheInvalidation)
	t.Run("ts_aux_collector_rejects_dir_links_and_forbidden_paths", testTSAuxCollectorLinkAndForbiddenBoundary)
	t.Run("failure_paths", testBuildFailurePaths)
}

func testMultiLanguageFlow(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	seedMultiLangFixture(t, root)

	base := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	verifyBaseStatsAndDynamicEdges(t, base)
	verifyUnresolvedResolverNarrowing(t, root, cacheDir, base)
	verifyPerLanguageChangesAndDeletion(t, root, cacheDir, base)
	verifyPureTypeEditsExcluded(t, root, cacheDir)
	verifyAssetsAndJSONChanges(t, root, cacheDir)
}

func verifyBaseStatsAndDynamicEdges(t *testing.T, g *Graph) {
	t.Helper()
	// 4 Go + 7 TS/TSX + 4 Python + 3 JSON (lang/en.json, web/package.json, web/tsconfig.json) = 18 files.
	if g.Stats.Files != 18 || g.Stats.CacheHits != 0 || g.Stats.Decls != len(g.Decls) || g.Stats.Decls == 0 || g.Stats.ResolvedEdges == 0 {
		t.Fatalf("unexpected base stats: %+v (len=%d)", g.Stats, len(g.Decls))
	}
	if g.Stats.UnresolvedSites != 1 || g.Stats.UndeclaredDynamicSites != 3 {
		t.Fatalf("UnresolvedSites=%d UndeclaredDynamicSites=%d, want 1 and 3", g.Stats.UnresolvedSites, g.Stats.UndeclaredDynamicSites)
	}

	assertEdgeKindContains(t, g, "go/api/api.go#func:CallDeclared", EdgeDynamicDeclared, "go/api/api.go#method:DynamicBox.Alpha")
	assertNoEdge(t, g, "go/api/api.go#func:CallDeclared", "go/api/api.go#method:DynamicBox.Beta")
	assertEdgeKindContains(t, g, "web/src/handlers.ts#func:runDeclaredTS", EdgeDynamicDeclared, "web/src/handlers.ts#func:dispatchPrimary")
	assertEdgeKindContains(t, g, "py/service.py#func:call_declared_py", EdgeDynamicDeclared, "py/service.py#method:Greeter.announce")
	for _, id := range []DeclID{"go/api/api.go#func:CallDeclared", "web/src/handlers.ts#func:runDeclaredTS", "py/service.py#func:call_declared_py"} {
		if g.Decls[id].UndeclaredDynamic {
			t.Fatalf("%s must not be marked UndeclaredDynamic", id)
		}
	}

	assertEdgeKindContains(t, g, "go/api/api.go#func:CallUndeclared", EdgeDynamicMinimal, "go/api/api.go#method:DynamicBox.Alpha")
	assertEdgeKindContains(t, g, "go/api/api.go#func:CallUndeclared", EdgeDynamicMinimal, "go/api/api.go#method:DynamicBox.Beta")
	assertEdgeKindContains(t, g, "web/src/handlers.ts#func:runUndeclaredTS", EdgeDynamicMinimal, "web/src/handlers.ts#method:DynamicOps.alpha")
	assertEdgeKindContains(t, g, "web/src/handlers.ts#func:runUndeclaredTS", EdgeDynamicMinimal, "web/src/handlers.ts#method:DynamicOps.beta")
	assertNoEdge(t, g, "web/src/handlers.ts#func:runUndeclaredTS", "web/src/handlers.ts#func:dispatchPrimary")
	assertEdgeKindContains(t, g, "py/service.py#func:call_undeclared_py", EdgeDynamicMinimal, "py/service.py#method:Greeter.announce")
	assertEdgeKindContains(t, g, "py/service.py#func:call_undeclared_py", EdgeDynamicMinimal, "py/service.py#method:Greeter.secret")
	assertNoEdge(t, g, "py/service.py#func:call_undeclared_py", "py/service.py#func:unrelated_py")
	if !g.Decls["go/api/api.go#func:CallUndeclared"].UndeclaredDynamic {
		t.Fatal("CallUndeclared must be marked UndeclaredDynamic")
	}
}

type captureResolver struct {
	calls int
	sites []UnresolvedSite
	pick  DeclID
}

func (r *captureResolver) Resolve(_ context.Context, sites []UnresolvedSite) (map[string][]DeclID, error) {
	r.calls++
	r.sites = append(r.sites, sites...)
	out := make(map[string][]DeclID, len(sites))
	for _, s := range sites {
		out[s.Site] = []DeclID{r.pick}
	}
	return out, nil
}

func verifyUnresolvedResolverNarrowing(t *testing.T, root, cacheDir string, base *Graph) {
	t.Helper()
	callerID := DeclID("web/src/handlers.ts#func:callUnresolved")
	alphaID := DeclID("web/src/handlers.ts#method:AlphaWorker.dispatch")
	betaID := DeclID("web/src/handlers.ts#method:BetaWorker.dispatch")
	testID := DeclID("web/src/app.test.ts#test:App suite > calls unresolved")

	assertEdgeKindContains(t, base, callerID, EdgeUnresolvedSameName, alphaID)
	assertEdgeKindContains(t, base, callerID, EdgeUnresolvedSameName, betaID)
	if !Reachable(base, []DeclID{betaID})[testID] {
		t.Fatalf("expected %s to reach %s before resolver narrowing", betaID, testID)
	}

	resolver := &captureResolver{pick: alphaID}
	resolved := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{Resolver: resolver})
	if resolver.calls != 1 || len(resolver.sites) != 1 || resolved.Stats.UnresolvedSites != 0 || resolved.Stats.ResolvedEdges != base.Stats.ResolvedEdges+1 {
		t.Fatalf("resolver stats mismatch: calls=%d sites=%d stats=%+v", resolver.calls, len(resolver.sites), resolved.Stats)
	}
	assertEdgeKindContains(t, resolved, callerID, EdgeResolved, alphaID)
	assertNoEdge(t, resolved, callerID, betaID)
	if !Reachable(resolved, []DeclID{alphaID})[testID] || Reachable(resolved, []DeclID{betaID})[testID] {
		t.Fatal("resolver narrowing did not restrict reachable test set as expected")
	}
}

func verifyPerLanguageChangesAndDeletion(t *testing.T, root, cacheDir string, base *Graph) {
	t.Helper()
	writeFile(t, filepath.Join(root, "go/impl/fmt.go"), "package impl\n\ntype FancyFormatter struct{}\n\nfunc (FancyFormatter) Format(key string) string { return \"<<\" + key + \">>\" }\n")
	candGo := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(candGo, ChangedDecls(base, candGo, []string{"go/impl/fmt.go"})),
		[]DeclID{"go/api/api_test.go#test:TestGreet"},
		[]DeclID{"go/api/api_test.go#test:TestUnrelatedGo", "web/src/app.test.ts#test:App suite > unrelated ts", "py/test_service.py#test:test_unrelated_py"},
	)

	writeFile(t, filepath.Join(root, "go/api/api.go"), multiLangGoAPI(false, false))
	candDel := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	changedDel := ChangedDecls(candGo, candDel, []string{"go/api/api.go"})
	if !slices.Contains(changedDel, "go/api/api.go#func:DeprecatedHelper") || !slices.Contains(changedDel, "go/api/caller.go#func:UseDeprecated") {
		t.Fatalf("deletion ChangedDecls = %v, want DeprecatedHelper and surviving caller UseDeprecated", changedDel)
	}
	assertReachedTests(t, Reachable(candDel, changedDel), []DeclID{"go/api/api_test.go#test:TestDeprecatedCaller"}, []DeclID{"go/api/api_test.go#test:TestUnrelatedGo"})

	writeFile(t, filepath.Join(root, "web/src/app.ts"), multiLangTSApp("ui.banner", "v2"))
	candTS := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(candTS, ChangedDecls(candDel, candTS, []string{"web/src/app.ts"})),
		[]DeclID{"web/src/app.test.ts#test:App suite > renders banner"},
		[]DeclID{"web/src/app.test.ts#test:App suite > unrelated ts", "go/api/api_test.go#test:TestGreet", "py/test_service.py#test:test_announce"},
	)

	writeFile(t, filepath.Join(root, "py/service.py"), multiLangPyService("py.notice", "v2", ""))
	candPy := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(candPy, ChangedDecls(candTS, candPy, []string{"py/service.py"})),
		[]DeclID{"py/test_service.py#test:test_announce", "py/test_service.py#test:test_declared_py"},
		[]DeclID{"py/test_service.py#test:test_unrelated_py", "go/api/api_test.go#test:TestGreet", "web/src/app.test.ts#test:App suite > unrelated ts"},
	)
}

func verifyPureTypeEditsExcluded(t *testing.T, root, cacheDir string) {
	t.Helper()
	before := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	writeFile(t, filepath.Join(root, "go/api/api.go"), multiLangGoAPI(false, true))
	writeFile(t, filepath.Join(root, "web/src/handlers.ts"), multiLangTSHandlers("  subtitle?: string;\n"))
	writeFile(t, filepath.Join(root, "py/service.py"), multiLangPyService("py.notice", "v2", "        y: str\n"))
	after := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if changed := ChangedDecls(before, after, []string{"go/api/api.go", "web/src/handlers.ts", "py/service.py"}); len(changed) != 0 {
		t.Fatalf("pure type edits produced ChangedDecls = %v, want empty", changed)
	}
}

func verifyAssetsAndJSONChanges(t *testing.T, root, cacheDir string) {
	t.Helper()
	before := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})

	writeFile(t, filepath.Join(root, "web/src/worker.txt"), "self.onmessage = () => 'v2';\n")
	candRaw := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(candRaw, ChangedDecls(before, candRaw, []string{"web/src/worker.txt"})),
		[]DeclID{"web/src/app.test.ts#test:App suite > reads worker raw"},
		[]DeclID{"web/src/app.test.ts#test:App suite > unrelated ts", "web/src/styles.test.ts#test:Theme suite > applies theme"},
	)

	writeFile(t, filepath.Join(root, "web/src/tokens.css"), ":root { --accent: green; }\n")
	candCSS := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(candCSS, ChangedDecls(candRaw, candCSS, []string{"web/src/tokens.css"})),
		[]DeclID{"web/src/styles.test.ts#test:Theme suite > applies theme"},
		[]DeclID{"web/src/app.test.ts#test:App suite > unrelated ts", "web/src/app.test.ts#test:App suite > reads worker raw"},
	)

	assertReachedTests(t, Reachable(candCSS, ChangedDecls(candCSS, candCSS, []string{"web/src/plugins/extra.tsx"})),
		[]DeclID{"web/src/app.test.ts#test:App suite > loads plugins"},
		[]DeclID{"web/src/app.test.ts#test:App suite > unrelated ts"},
	)
	if Reachable(candCSS, ChangedDecls(candCSS, candCSS, []string{"web/src/plugins/extra.test.tsx"}))["web/src/app.test.ts#test:App suite > loads plugins"] {
		t.Fatal("negated !./plugins/*.test.{ts,tsx} pattern must not trigger loads plugins test")
	}

	writeFile(t, filepath.Join(root, "lang/en.json"), `{"cli":{"greeting":"Hello v2","other":"Keep"},"ui":{"banner":"Welcome"},"py":{"notice":"Ready"}}`)
	candJSON := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(candJSON, ChangedDecls(candCSS, candJSON, []string{"lang/en.json"})),
		[]DeclID{"go/api/api_test.go#test:TestGreet"},
		[]DeclID{"go/api/api_test.go#test:TestUnrelatedGo", "web/src/app.test.ts#test:App suite > renders banner", "py/test_service.py#test:test_announce"},
	)
}

func testCacheAndPartialLanguageHit(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	seedMultiLangFixture(t, root)

	g1 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if g1.Stats.CacheHits != 0 || g1.Stats.Files == 0 {
		t.Fatalf("cold build stats = %+v", g1.Stats)
	}
	assertGlobCount(t, filepath.Join(cacheDir, "bin", "ts-analyzer-*.mjs"), 1)
	assertGlobCount(t, filepath.Join(cacheDir, "bin", "py-analyzer-*.py"), 1)
	assertGlobCount(t, filepath.Join(cacheDir, "ts", "*.json"), 1)

	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Chtimes(p, past, past)
	}); err != nil {
		t.Fatal(err)
	}

	origPath, origLocal := os.Getenv("PATH"), os.Getenv("LOCALAPPDATA")
	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)
	t.Setenv("LOCALAPPDATA", emptyBin)

	g2 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if g2.Stats.CacheHits != g2.Stats.Files {
		t.Fatalf("warm build CacheHits = %d, want Files = %d", g2.Stats.CacheHits, g2.Stats.Files)
	}
	assertGraphsEqualIgnoringCacheHits(t, g1, g2)

	writeFile(t, filepath.Join(root, "go/impl/fmt.go"), "package impl\n\ntype FancyFormatter struct{}\n\nfunc (FancyFormatter) Format(key string) string { return \"{\" + key + \"}\" }\n")
	if g3 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{}); g3.Stats.CacheHits != g3.Stats.Files-4 {
		t.Fatalf("after Go-only edit CacheHits = %d, want %d", g3.Stats.CacheHits, g3.Stats.Files-4)
	}

	t.Setenv("PATH", origPath)
	t.Setenv("LOCALAPPDATA", origLocal)
	writeFile(t, filepath.Join(root, "py/service.py"), multiLangPyService("py.notice", "v3", ""))
	if g4 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{}); g4.Stats.CacheHits != g4.Stats.Files-1 {
		t.Fatalf("after Python-only edit CacheHits = %d, want %d", g4.Stats.CacheHits, g4.Stats.Files-1)
	}

	writeFile(t, filepath.Join(root, "web/src/tokens.css"), ":root { --accent: orange; }\n")
	if g5 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{}); g5.Stats.CacheHits != g5.Stats.Files-7 {
		t.Fatalf("after CSS-only edit CacheHits = %d, want %d", g5.Stats.CacheHits, g5.Stats.Files-7)
	}

	writeFile(t, filepath.Join(root, "web/tsconfig.json"), `{"compilerOptions":{"target":"ES2023","module":"ESNext","moduleResolution":"Bundler","jsx":"react-jsx"}}`)
	if g6 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{}); g6.Stats.CacheHits != g6.Stats.Files-8 {
		t.Fatalf("after tsconfig edit CacheHits = %d, want %d", g6.Stats.CacheHits, g6.Stats.Files-8)
	}
}

type activityHookClock struct {
	calls atomic.Int32
	once  sync.Once
	onHit func()
}

func (c *activityHookClock) Now() time.Time {
	if c.calls.Add(1) == 3 && c.onHit != nil {
		c.once.Do(c.onHit)
	}
	return time.Unix(1000, 0)
}

func (*activityHookClock) WithTimeout(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}

func testRelativeRootAndCacheDir(t *testing.T) {
	workspace := t.TempDir()
	projDir := filepath.Join(workspace, "project")
	for rel, body := range map[string]string{
		"go.mod":          "module example.com/relproj\n\ngo 1.26\n",
		"pkg/a.go":        "package pkg\nfunc Hello() string { return \"hi\" }\n",
		"src/app.ts":      "export function greet(): string { return 'hi'; }\n",
		"src/app.test.ts": "import { it } from 'vitest';\nimport { greet } from './app';\nit('greets', () => { greet(); });\n",
		"py/mod.py":       "def ping():\n    return 'pong'\n",
		"py/test_mod.py":  "from py.mod import ping\ndef test_ping():\n    assert ping() == 'pong'\n",
		"lang/en.json":    `{"k": "v"}`,
	} {
		writeFile(t, filepath.Join(projDir, filepath.FromSlash(rel)), body)
	}
	t.Chdir(workspace)

	relRoot, relCache := "project", filepath.Join("project", ".theora", "codegraph")
	g1 := mustBuild(t, relRoot, relCache, SourceSpec{}, BuildOptions{})
	if g1.Stats.Files != 6 || g1.Stats.CacheHits != 0 {
		t.Fatalf("cold relative Build stats = %+v", g1.Stats)
	}
	if _, err := os.Stat(filepath.Join(projDir, "project")); !os.IsNotExist(err) {
		t.Fatalf("relative cacheDir leaked nested directory: err=%v", err)
	}

	origPath, origLocal := os.Getenv("PATH"), os.Getenv("LOCALAPPDATA")
	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)
	t.Setenv("LOCALAPPDATA", emptyBin)
	g2 := mustBuild(t, relRoot, relCache, SourceSpec{}, BuildOptions{})
	if g2.Stats.CacheHits != g2.Stats.Files {
		t.Fatalf("warm relative Build CacheHits = %d, want Files = %d", g2.Stats.CacheHits, g2.Stats.Files)
	}
	assertGraphsEqualIgnoringCacheHits(t, g1, g2)

	t.Setenv("PATH", origPath)
	t.Setenv("LOCALAPPDATA", origLocal)
	_, tsFiles, _, _, err := discoverFiles(relRoot, SourceSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := analyzeTS(context.Background(), relRoot, tsFiles, newDiskCache("rel-ts-cache"), BuildOptions{}); err != nil || !hasDeclID(out.Decls, "src/app.ts#func:greet") {
		t.Fatalf("direct analyzeTS with relative cache failed: err=%v", err)
	}
}

func testTSConcurrentMutationNoCachePoisoning(t *testing.T) {
	t.Run("source_snapshot_and_stale_hash_isolation", testTSSourceSnapshotIsolation)
	t.Run("mid_run_css_aba_mutation_and_node_modules", testTSMidRunABAMutationAndNodeModules)
}

func testTSSourceSnapshotIsolation(t *testing.T) {
	root1, cache1 := t.TempDir(), t.TempDir()
	srcA, srcB := "export function funcA(): string { return 'a'; }\n", "export function funcB(): string { return 'b'; }\n"
	writeFile(t, filepath.Join(root1, "src/app.ts"), srcA)
	_, snapA, _, _, err := discoverFiles(root1, SourceSpec{})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root1, "src/app.ts"), srcB)
	outA, err := analyzeTS(context.Background(), root1, snapA, newDiskCache(cache1), BuildOptions{})
	if err != nil || !hasDeclID(outA.Decls, "src/app.ts#func:funcA") || hasDeclID(outA.Decls, "src/app.ts#func:funcB") {
		t.Fatalf("analyzeTS leaked disk mutation B: err=%v decls=%+v", err, outA.Decls)
	}
	writeFile(t, filepath.Join(root1, "src/app.ts"), srcA)
	if gA := mustBuild(t, root1, cache1, SourceSpec{}, BuildOptions{}); gA.Stats.CacheHits != 1 || gA.Decls["src/app.ts#func:funcA"].ID == "" {
		t.Fatalf("reverted A expected clean hit for funcA, hits=%d", gA.Stats.CacheHits)
	}

	cacheStale := t.TempDir()
	writeFile(t, filepath.Join(root1, "src/app.ts"), srcB)
	if _, err := analyzeTS(context.Background(), root1, []sourceFile{{RelPath: "src/app.ts", Hash: sha256Hex([]byte(srcA))}}, newDiskCache(cacheStale), BuildOptions{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root1, "src/app.ts"), srcA)
	if gV := mustBuild(t, root1, cacheStale, SourceSpec{}, BuildOptions{}); gV.Stats.CacheHits != 0 || gV.Decls["src/app.ts#func:funcA"].ID == "" {
		t.Fatalf("stale Hash without Bytes poisoned cache A: hits=%d", gV.Stats.CacheHits)
	}
}

func testTSMidRunABAMutationAndNodeModules(t *testing.T) {
	root2, cache2 := t.TempDir(), t.TempDir()
	themeA, themeB := "@import './tokens-a.css';\n.app { color: var(--a); }\n", "@import './tokens-b.css';\n.app { color: var(--b); }\n"
	extDecl := "export declare function extPing(): void;\n"
	for rel, body := range map[string]string{
		"web/node_modules/ext-pkg/package.json": `{"name":"ext-pkg","types":"index.d.ts"}`,
		"web/node_modules/ext-pkg/index.d.ts":   extDecl,
		"web/tsconfig.json":                     `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"web/src/tokens-a.css":                  ":root { --a: red; }\n",
		"web/src/tokens-b.css":                  ":root { --b: blue; }\n",
		"web/src/theme.css":                     themeA,
		"web/src/styles.ts":                     "import './theme.css';\nimport { extPing } from 'ext-pkg';\nexport function applyTheme(): string { extPing(); return 'a'; }\n",
		"web/src/styles.test.ts":                "import { describe, it } from 'vitest';\nimport { applyTheme } from './styles';\ndescribe('Theme', () => { it('applies', () => { applyTheme(); }); });\n",
	} {
		writeFile(t, filepath.Join(root2, filepath.FromSlash(rel)), body)
	}
	var mutated atomic.Bool
	gFirst := mustBuild(t, root2, cache2, SourceSpec{}, BuildOptions{
		IdleTimeout: time.Hour,
		Clock: &activityHookClock{onHit: func() {
			writeFile(t, filepath.Join(root2, "web/src/theme.css"), themeB)
			mutated.Store(true)
		}},
	})
	if !mutated.Load() || gFirst.Stats.UnresolvedSites != 0 {
		t.Fatalf("mutated=%v UnresolvedSites=%d", mutated.Load(), gFirst.Stats.UnresolvedSites)
	}
	if got, err := os.ReadFile(filepath.Join(root2, "web/node_modules/ext-pkg/index.d.ts")); err != nil || string(got) != extDecl {
		t.Fatalf("snapshot cleanup altered node_modules target: err=%v", err)
	}
	testID := DeclID("web/src/styles.test.ts#test:Theme > applies")
	assertReachedTests(t, Reachable(gFirst, ChangedDecls(gFirst, gFirst, []string{"web/src/tokens-a.css"})), []DeclID{testID}, nil)
	assertReachedTests(t, Reachable(gFirst, ChangedDecls(gFirst, gFirst, []string{"web/src/tokens-b.css"})), nil, []DeclID{testID})

	writeFile(t, filepath.Join(root2, "web/src/theme.css"), themeA)
	gSecond := mustBuild(t, root2, cache2, SourceSpec{}, BuildOptions{})
	if gSecond.Stats.CacheHits != gSecond.Stats.Files {
		t.Fatalf("after ABA revert CacheHits = %d, want Files = %d", gSecond.Stats.CacheHits, gSecond.Stats.Files)
	}
	assertReachedTests(t, Reachable(gSecond, ChangedDecls(gSecond, gSecond, []string{"web/src/tokens-a.css"})), []DeclID{testID}, nil)
}

func testTSWorkspaceAndLocalTypeDeps(t *testing.T) {
	t.Run("nested_workspace_node_modules", testTSNestedWorkspaceNodeModules)
	t.Run("relative_outside_root_and_json_module_types", testTSRelativeOutsideRootAndJSONModuleTypes)
}

func testTSNestedWorkspaceNodeModules(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	typesA, typesB := "export interface Worker { run(): string; extra(): string; }\n", "export interface Worker { run(): string; }\n"
	for rel, body := range map[string]string{
		"tsconfig.json":                     `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"packages/types-pkg/package.json":   `{"name":"types-pkg","types":"index.ts","main":"index.ts"}`,
		"packages/types-pkg/index.ts":       typesA,
		"packages/lib/package.json":         `{"name":"lib","types":"sub/index.ts","main":"sub/index.ts"}`,
		"packages/lib/sub/index.ts":         "export type { Worker } from 'types-pkg';\nexport function helper(): string { return 'ok'; }\n",
		"node_modules/ext-pkg/package.json": `{"name":"ext-pkg","types":"index.d.ts"}`,
		"node_modules/ext-pkg/index.d.ts":   "export declare function extPing(): void;\n",
		"src/consumer.ts":                   "import { Worker, helper } from 'lib';\nimport { extPing } from 'ext-pkg';\nexport class OnlyRun { run(): string { return 'only'; } }\nexport class FullWorker { run(): string { return 'full'; } extra(): string { return 'extra'; } }\nexport function useWorker(w: Worker): string { extPing(); helper(); return w.run(); }\n",
		"src/consumer.test.ts":              "import { it } from 'vitest';\nimport { FullWorker, useWorker } from './consumer';\nit('works', () => { useWorker(new FullWorker()); });\n",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	createDirLink(t, filepath.Join(root, "packages", "lib"), filepath.Join(root, "node_modules", "lib"))
	if err := os.MkdirAll(filepath.Join(root, "packages", "lib", "sub", "node_modules"), 0700); err != nil {
		t.Fatal(err)
	}
	createDirLink(t, filepath.Join(root, "packages", "types-pkg"), filepath.Join(root, "packages", "lib", "sub", "node_modules", "types-pkg"))

	_, tsSnapA, _, _, err := discoverFiles(root, SourceSpec{})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "packages/types-pkg/index.ts"), typesB)
	outA, err := analyzeTS(context.Background(), root, tsSnapA, newDiskCache(cacheDir), BuildOptions{})
	if err != nil || len(outA.Unresolved) != 0 {
		t.Fatalf("analyzeTS workspace snapshot A failed: err=%v unresolved=%+v", err, outA.Unresolved)
	}
	gA, err := assembleGraph(context.Background(), len(tsSnapA), nil, 0, nil, outA)
	if err != nil {
		t.Fatal(err)
	}
	assertEdgeKindContains(t, gA, "src/consumer.ts#func:useWorker", EdgeResolved, "packages/lib/sub/index.ts#func:helper")
	assertEdgeKindContains(t, gA, "src/consumer.ts#func:useWorker", EdgeResolved, "src/consumer.ts#method:FullWorker.run")
	assertNoEdge(t, gA, "src/consumer.ts#func:useWorker", "src/consumer.ts#method:OnlyRun.run")

	writeFile(t, filepath.Join(root, "packages/types-pkg/index.ts"), typesA)
	narrowCache, narrowSpec := t.TempDir(), SourceSpec{Roots: []string{"src"}}
	gNarrowA := mustBuild(t, root, narrowCache, narrowSpec, BuildOptions{})
	if _, exists := gNarrowA.Decls["packages/lib/sub/index.ts#func:helper"]; exists {
		t.Fatal("narrow Roots=[src] must not emit out-of-root packages/lib decls")
	}
	assertEdgeKindContains(t, gNarrowA, "src/consumer.ts#func:useWorker", EdgeResolved, "src/consumer.ts#method:FullWorker.run")
	assertNoEdge(t, gNarrowA, "src/consumer.ts#func:useWorker", "src/consumer.ts#method:OnlyRun.run")

	writeFile(t, filepath.Join(root, "packages/types-pkg/index.ts"), typesB)
	gNarrowB := mustBuild(t, root, narrowCache, narrowSpec, BuildOptions{})
	if gNarrowB.Stats.CacheHits != 0 {
		t.Fatalf("nested workspace types-pkg edit must invalidate cache: CacheHits=%d", gNarrowB.Stats.CacheHits)
	}
	assertEdgeKindContains(t, gNarrowB, "src/consumer.ts#func:useWorker", EdgeResolved, "src/consumer.ts#method:OnlyRun.run")
}

func testTSRelativeOutsideRootAndJSONModuleTypes(t *testing.T) {
	// 1) Narrow Roots=["src"] importing regular non-workspace ../shared/types.ts.
	root1, cache1 := t.TempDir(), t.TempDir()
	for rel, body := range map[string]string{
		"tsconfig.json":   `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"shared/types.ts": "export interface Worker { run(): string; extra(): string; }\n",
		"src/consumer.ts": "import type { Worker } from '../shared/types';\nexport class OnlyRun { run(): string { return 'a'; } }\nexport class FullWorker { run(): string { return 'b'; } extra(): string { return 'e'; } }\nexport function useWorker(w: Worker): string { return w.run(); }\n",
	} {
		writeFile(t, filepath.Join(root1, filepath.FromSlash(rel)), body)
	}
	spec := SourceSpec{Roots: []string{"src"}}
	g1 := mustBuild(t, root1, cache1, spec, BuildOptions{})
	if g1.Stats.UnresolvedSites != 0 {
		t.Fatalf("relative outside-root type import became unresolved: %+v", g1.Stats)
	}
	assertEdgeKindContains(t, g1, "src/consumer.ts#func:useWorker", EdgeResolved, "src/consumer.ts#method:FullWorker.run")
	assertNoEdge(t, g1, "src/consumer.ts#func:useWorker", "src/consumer.ts#method:OnlyRun.run")

	writeFile(t, filepath.Join(root1, "shared/types.ts"), "export interface Worker { run(): string; }\n")
	g2 := mustBuild(t, root1, cache1, spec, BuildOptions{})
	if g2.Stats.CacheHits != 0 {
		t.Fatalf("editing outside-root ../shared/types.ts must invalidate cache: hits=%d", g2.Stats.CacheHits)
	}
	assertEdgeKindContains(t, g2, "src/consumer.ts#func:useWorker", EdgeResolved, "src/consumer.ts#method:OnlyRun.run")

	// 2) Default Roots importing regular JSON module (resolveJsonModule) to refine receiver type.
	root2, cache2 := t.TempDir(), t.TempDir()
	for rel, body := range map[string]string{
		"tsconfig.json":   `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler","resolveJsonModule":true}}`,
		"src/shape.json":  `{"flag":true}`,
		"src/consumer.ts": "import shape from './shape.json';\ntype Worker = typeof shape & { run(): string };\nexport class Plain { run(): string { return 'p'; } }\nexport class Flagged { flag = true; run(): string { return 'f'; } }\nexport function useWorker(w: Worker): string { return w.run(); }\n",
	} {
		writeFile(t, filepath.Join(root2, filepath.FromSlash(rel)), body)
	}
	gj1 := mustBuild(t, root2, cache2, SourceSpec{}, BuildOptions{})
	assertEdgeKindContains(t, gj1, "src/consumer.ts#func:useWorker", EdgeResolved, "src/consumer.ts#method:Flagged.run")
	assertNoEdge(t, gj1, "src/consumer.ts#func:useWorker", "src/consumer.ts#method:Plain.run")

	writeFile(t, filepath.Join(root2, "src/shape.json"), `{}`)
	gj2 := mustBuild(t, root2, cache2, SourceSpec{}, BuildOptions{})
	if gj2.Stats.CacheHits != 1 { // only tsconfig.json hits JSON cache; src/shape.json and TS miss
		t.Fatalf("editing src/shape.json must invalidate TS cache: hits=%d files=%d", gj2.Stats.CacheHits, gj2.Stats.Files)
	}
	assertEdgeKindContains(t, gj2, "src/consumer.ts#func:useWorker", EdgeResolved, "src/consumer.ts#method:Plain.run")
}

func testTSConfigExtendsAndNarrowRootsCSS(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	for rel, body := range map[string]string{
		"packages/config/package.json":       `{"name":"@repo/config","tsconfig":"base.json"}`,
		"packages/config/base.json":          "{\n  // package.json tsconfig entry extending shared config\n  \"extends\": \"../../configs/shared.json\",\n}\n",
		"packages/exp-cfg/package.json":      `{"name":"@repo/exp-cfg","exports":{"./extra":"./nested/extra.json"}}`,
		"packages/exp-cfg/nested/extra.json": `{"extends":"@repo/config"}`,
		"configs/shared.json":                `{"compilerOptions":{"paths":{"@svc":["./web/src/service.ts"],"@exp-svc":["./web/src/ws_service.ts"]}}}`,
		"configs/tsconfig.json":              `{"extends":"@repo/exp-cfg/extra"}`,
		"tsconfig.json":                      `{"extends":"./configs/tsconfig.json","compilerOptions":{"baseUrl":"."}}`,
		"web/vite.config.ts":                 "export default {};\n",
		"web/styles/tokens.css":              ":root { --fg: black; }\n",
		"web/styles/tokens2.css":             ":root { --fg: white; }\n",
		"web/styles/theme.css":               "@import './tokens.css';\nbody { color: var(--fg); }\n",
		"web/styles/extra-tokens.css":        ":root { --extra: green; }\n",
		"web/styles/extra.css":               "@import './extra-tokens.css';\n",
		"web/styles/root-tokens.css":         ":root { --root: navy; }\n",
		"web/styles/root-theme.css":          "@import './root-tokens.css';\n",
		"web/scoped/package.json":            `{"name":"scoped-styles"}`,
		"web/scoped/scoped-tokens.css":       ":root { --scoped: teal; }\n",
		"web/scoped/scoped.css":              "@import '/scoped-tokens.css';\n",
		"web/src/service.ts":                 "export function work(): string { return 'svc'; }\n",
		"web/src/ws_service.ts":              "export function wsWork(): string { return 'ws'; }\n",
		"web/src/app.ts": "const tag = 'x';\nconst label = `hello ${tag.replace(/\\{/g, '')} ${{ k: '}' }.k}`;\n" +
			"import { default as theme } from '../styles/theme.css';\nimport '/styles/root-theme.css';\nimport '../scoped/scoped.css';\n" +
			"import { work } from '@svc';\nimport { wsWork } from '@exp-svc';\n" +
			"export function runApp(): unknown { void label; void theme; void import(`../styles/extra.css`); return work() + wsWork(); }\n",
		"web/src/app.test.ts": "import { it } from 'vitest';\nimport { runApp } from './app';\nit('runs', () => { runApp(); });\n",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	for _, dir := range []string{filepath.Join(root, "configs", "node_modules", "@repo"), filepath.Join(root, "node_modules", "@repo")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	createDirLink(t, filepath.Join(root, "packages", "config"), filepath.Join(root, "node_modules", "@repo", "config"))
	createDirLink(t, filepath.Join(root, "packages", "exp-cfg"), filepath.Join(root, "configs", "node_modules", "@repo", "exp-cfg"))

	spec := SourceSpec{Roots: []string{"web/src"}}
	g1 := mustBuild(t, root, cacheDir, spec, BuildOptions{})
	assertEdgeKindContains(t, g1, "web/src/app.ts#func:runApp", EdgeResolved, "web/src/service.ts#func:work")
	assertEdgeKindContains(t, g1, "web/src/app.ts#func:runApp", EdgeResolved, "web/src/ws_service.ts#func:wsWork")
	testID := DeclID("web/src/app.test.ts#test:runs")
	for _, cssFile := range []string{"web/styles/tokens.css", "web/styles/extra-tokens.css", "web/styles/root-tokens.css", "web/scoped/scoped-tokens.css"} {
		assertReachedTests(t, Reachable(g1, ChangedDecls(g1, g1, []string{cssFile})), []DeclID{testID}, nil)
	}
	assertReachedTests(t, Reachable(g1, ChangedDecls(g1, g1, []string{"web/styles/tokens2.css"})), nil, []DeclID{testID})
	if gWarm := mustBuild(t, root, cacheDir, spec, BuildOptions{}); gWarm.Stats.CacheHits != gWarm.Stats.Files {
		t.Fatalf("narrow Roots warm CacheHits = %d, want Files = %d", gWarm.Stats.CacheHits, gWarm.Stats.Files)
	}

	writeFile(t, filepath.Join(root, "web/styles/theme.css"), "@import './tokens2.css';\nbody { color: var(--fg); }\n")
	g2 := mustBuild(t, root, cacheDir, spec, BuildOptions{})
	if g2.Stats.CacheHits != 0 {
		t.Fatalf("after theme.css edit CacheHits = %d, want 0", g2.Stats.CacheHits)
	}
	assertReachedTests(t, Reachable(g2, ChangedDecls(g2, g2, []string{"web/styles/tokens2.css"})), []DeclID{testID}, nil)
	assertReachedTests(t, Reachable(g2, ChangedDecls(g2, g2, []string{"web/styles/tokens.css"})), nil, []DeclID{testID})

	writeFile(t, filepath.Join(root, "configs/shared.json"), `{"compilerOptions":{"paths":{"@svc":["./web/src/service.ts"],"@exp-svc":["./web/src/ws_service.ts"],"@extra":["./web/src/app.ts"]}}}`)
	if g3 := mustBuild(t, root, cacheDir, spec, BuildOptions{}); g3.Stats.CacheHits != 0 {
		t.Fatalf("after transitive shared.json edit CacheHits = %d, want 0", g3.Stats.CacheHits)
	}
}

func testTSExternalNodeModulesCacheInvalidation(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	for rel, body := range map[string]string{
		"package.json":  `{"name":"app","dependencies":{"types-pkg":"^1.0.0"}}`,
		"tsconfig.json": `{"extends":"ext-cfg/base.json","compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler","baseUrl":"."}}`,
		"src/a.ts":      "export function target(): string { return 'a'; }\n",
		"src/b.ts":      "export function target(): string { return 'b'; }\n",
		"src/app.ts":    "import type { Worker } from 'types-pkg';\nimport { target } from '@ext';\nexport class OnlyRun { run(): string { return 'o'; } }\nexport class FullWorker { run(): string { return 'f'; } extra(): string { return 'e'; } }\nexport function useAll(w: Worker): string { return target() + w.run(); }\n",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	// 1) Initial build BEFORE node_modules packages are installed.
	gMissing := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if gMissing.Stats.UnresolvedSites == 0 {
		t.Fatalf("expected unresolved call when types-pkg is not installed yet")
	}

	// 2) Install node_modules/types-pkg (v1: run+extra) and node_modules/ext-cfg (@ext -> src/a.ts): must invalidate cache!
	writeFile(t, filepath.Join(root, "node_modules/types-pkg/package.json"), `{"name":"types-pkg","types":"index.d.ts"}`)
	writeFile(t, filepath.Join(root, "node_modules/types-pkg/index.d.ts"), "export interface Worker { run(): string; extra(): string; }\n")
	writeFile(t, filepath.Join(root, "node_modules/ext-cfg/package.json"), `{"name":"ext-cfg"}`)
	writeFile(t, filepath.Join(root, "node_modules/ext-cfg/base.json"), `{"compilerOptions":{"paths":{"@ext":["./src/a.ts"]}}}`)

	gV1 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if gV1.Stats.CacheHits != 2 { // only package.json + tsconfig.json JSON cache hit; 3 TS files must re-run
		t.Fatalf("installing node_modules must invalidate TS cache: hits=%d files=%d", gV1.Stats.CacheHits, gV1.Stats.Files)
	}
	assertEdgeKindContains(t, gV1, "src/app.ts#func:useAll", EdgeResolved, "src/a.ts#func:target")
	assertEdgeKindContains(t, gV1, "src/app.ts#func:useAll", EdgeResolved, "src/app.ts#method:FullWorker.run")
	assertNoEdge(t, gV1, "src/app.ts#func:useAll", "src/app.ts#method:OnlyRun.run")

	// Warm hit with node_modules intact and PATH cleared (no node spawned).
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	gV1Warm := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if gV1Warm.Stats.CacheHits != gV1Warm.Stats.Files {
		t.Fatalf("warm build with node_modules CacheHits=%d, want Files=%d", gV1Warm.Stats.CacheHits, gV1Warm.Stats.Files)
	}
	assertGraphsEqualIgnoringCacheHits(t, gV1, gV1Warm)
	t.Setenv("PATH", origPath)

	// 3) Reinstall/edit node_modules/types-pkg/index.d.ts (drop extra()) and node_modules/ext-cfg/base.json (@ext -> src/b.ts)
	//    without touching root package.json or src/: same cacheDir result must equal fresh cache result!
	writeFile(t, filepath.Join(root, "node_modules/types-pkg/index.d.ts"), "export interface Worker { run(): string; }\n")
	writeFile(t, filepath.Join(root, "node_modules/ext-cfg/base.json"), `{"compilerOptions":{"paths":{"@ext":["./src/b.ts"]}}}`)
	gV2Cached := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	gV2Fresh := mustBuild(t, root, t.TempDir(), SourceSpec{}, BuildOptions{})
	if gV2Cached.Stats.CacheHits != 2 {
		t.Fatalf("editing node_modules .d.ts/config must invalidate TS cache: hits=%d", gV2Cached.Stats.CacheHits)
	}
	assertGraphsEqualIgnoringCacheHits(t, gV2Fresh, gV2Cached)
	assertEdgeKindContains(t, gV2Cached, "src/app.ts#func:useAll", EdgeResolved, "src/b.ts#func:target")
	assertEdgeKindContains(t, gV2Cached, "src/app.ts#func:useAll", EdgeResolved, "src/app.ts#method:OnlyRun.run")

	// 4) Deleting node_modules/types-pkg must invalidate cache and match fresh build.
	if err := os.RemoveAll(filepath.Join(root, "node_modules/types-pkg")); err != nil {
		t.Fatal(err)
	}
	gDelCached := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	gDelFresh := mustBuild(t, root, t.TempDir(), SourceSpec{}, BuildOptions{})
	assertGraphsEqualIgnoringCacheHits(t, gDelFresh, gDelCached)

	// 5) Mixed workspace + installed wrapper under <project>/.theora/codegraph cache:
	//    installing missing peer package expands ExternalSrc/allowed_ext and must invalidate cache.
	t.Run("mixed_workspace_in_project_cache_installs_peer", testTSMixedWorkspacePeerInstallInProjectCache)
}

func testTSMixedWorkspacePeerInstallInProjectCache(t *testing.T) {
	root := t.TempDir()
	inProjCache := filepath.Join(root, ".theora", "codegraph")
	for rel, body := range map[string]string{
		"tsconfig.json":                     `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"packages/ws-lib/package.json":      `{"name":"ws-lib","types":"index.ts","main":"index.ts"}`,
		"packages/ws-lib/index.ts":          "export function wsHelper(): string { return 'ws'; }\n",
		"node_modules/wrapper/package.json": `{"name":"wrapper","types":"index.d.ts"}`,
		"node_modules/wrapper/index.d.ts":   "export type { Worker } from 'peer';\n",
		"src/app.ts":                        "import type { Worker } from 'wrapper';\nimport { wsHelper } from 'ws-lib';\nexport class OnlyRun { run(): string { return 'o'; } }\nexport class FullWorker { run(): string { return 'f'; } extra(): string { return 'e'; } }\nexport function useWorker(w: Worker): string { wsHelper(); return w.run(); }\n",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	createDirLink(t, filepath.Join(root, "packages", "ws-lib"), filepath.Join(root, "node_modules", "ws-lib"))

	spec := SourceSpec{Roots: []string{"src"}}
	gBefore := mustBuild(t, root, inProjCache, spec, BuildOptions{})
	if gBefore.Stats.UnresolvedSites == 0 {
		t.Fatalf("expected unresolved call before peer is installed: %+v", gBefore.Stats)
	}

	writeFile(t, filepath.Join(root, "node_modules/peer/package.json"), `{"name":"peer","types":"index.d.ts"}`)
	writeFile(t, filepath.Join(root, "node_modules/peer/index.d.ts"), "export interface Worker { run(): string; extra(): string; }\n")
	gAfterCached := mustBuild(t, root, inProjCache, spec, BuildOptions{})
	gAfterFresh := mustBuild(t, root, t.TempDir(), spec, BuildOptions{})
	if gAfterCached.Stats.CacheHits != 0 {
		t.Fatalf("installing peer in mixed workspace node_modules must invalidate cache: hits=%d", gAfterCached.Stats.CacheHits)
	}
	assertGraphsEqualIgnoringCacheHits(t, gAfterFresh, gAfterCached)
	assertEdgeKindContains(t, gAfterCached, "src/app.ts#func:useWorker", EdgeResolved, "src/app.ts#method:FullWorker.run")
	assertNoEdge(t, gAfterCached, "src/app.ts#func:useWorker", "src/app.ts#method:OnlyRun.run")

	t.Setenv("PATH", t.TempDir())
	if gWarm := mustBuild(t, root, inProjCache, spec, BuildOptions{}); gWarm.Stats.CacheHits != gWarm.Stats.Files {
		t.Fatalf("warm build after peer install CacheHits=%d, want Files=%d", gWarm.Stats.CacheHits, gWarm.Stats.Files)
	}
}

func testTSAuxCollectorLinkAndForbiddenBoundary(t *testing.T) {
	for _, tc := range []struct {
		name       string
		makeTarget func(t *testing.T, root string) string
	}{
		{"web_link_outside_root", func(t *testing.T, _ string) string { return t.TempDir() }},
		{"web_link_into_theora", func(t *testing.T, root string) string { return filepath.Join(root, ".theora", "private") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, cacheDir := t.TempDir(), t.TempDir()
			target := tc.makeTarget(t, root)
			writeFile(t, filepath.Join(target, "package.json"), `{"name":"leaked-v1"}`)
			writeFile(t, filepath.Join(target, "tsconfig.json"), `{"compilerOptions":{"paths":{"@leaked":["./src/secret.ts"]}}}`)
			writeFile(t, filepath.Join(target, "leak.css"), "body { color: red; }\n")
			writeFile(t, filepath.Join(root, "tsconfig.json"), `{"extends":["./web/tsconfig.json","./.theora/private/tsconfig.json"]}`)
			writeFile(t, filepath.Join(root, "src/secret.ts"), "export function secret(): string { return 's'; }\n")
			writeFile(t, filepath.Join(root, "src/app.ts"), "export function ok(): string { return 'ok'; }\n")
			createDirLink(t, target, filepath.Join(root, "web"))
			if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0700); err != nil {
				t.Fatal(err)
			}
			createDirLink(t, filepath.Join(root, ".theora", "private"), filepath.Join(root, "node_modules", "theora-leak"))

			spec := SourceSpec{Roots: []string{"src"}}
			absRoot, realRoot, err := validateRootDir(root)
			if err != nil {
				t.Fatal(err)
			}
			_, tsFiles, _, _, err := discoverFiles(root, spec)
			if err != nil {
				t.Fatal(err)
			}
			ctxFiles, links, _, err := collectTSProjectInputs(context.Background(), absRoot, depBoundary{realRoot: realRoot}, spec, tsFiles)
			if err != nil {
				t.Fatalf("collectTSProjectInputs: %v", err)
			}
			for _, f := range ctxFiles {
				if strings.HasPrefix(f.RelPath, "web/") || strings.HasPrefix(f.RelPath, ".theora/") {
					t.Fatalf("auxiliary collector leaked excluded/linked file %q", f.RelPath)
				}
			}
			for _, l := range links {
				if strings.HasPrefix(l.DstRel, "web/") || strings.Contains(l.DstRel, "theora-leak") {
					t.Fatalf("auxiliary collector leaked excluded/linked node_modules entry %+v", l)
				}
			}

			g1 := mustBuild(t, root, cacheDir, spec, BuildOptions{})
			writeFile(t, filepath.Join(target, "package.json"), `{"name":"leaked-v2"}`)
			writeFile(t, filepath.Join(target, "tsconfig.json"), `{"compilerOptions":{"paths":{"@leaked":["./src/app.ts"]}}}`)
			writeFile(t, filepath.Join(target, "leak.css"), "body { color: blue; }\n")
			if g2 := mustBuild(t, root, cacheDir, spec, BuildOptions{}); g2.Stats.CacheHits != g1.Stats.Files {
				t.Fatalf("mutating excluded link target invalidated TS cache: hits=%d want=%d", g2.Stats.CacheHits, g1.Stats.Files)
			}
		})
	}

	root, cacheDir := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(root, "web/base.json"), `{"compilerOptions":{"paths":{"@real":["./src/real.ts"]}}}`)
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{"extends":"./web/base.json","compilerOptions":{"baseUrl":"."}}`)
	writeFile(t, filepath.Join(root, "src/real.ts"), "export function realFn(): string { return 'real'; }\n")
	writeFile(t, filepath.Join(root, "src/app.ts"), "import { realFn } from '@real';\nexport function run(): string { return realFn(); }\n")
	spec := SourceSpec{Roots: []string{"src"}}
	g1 := mustBuild(t, root, cacheDir, spec, BuildOptions{})
	assertEdgeKindContains(t, g1, "src/app.ts#func:run", EdgeResolved, "src/real.ts#func:realFn")
	writeFile(t, filepath.Join(root, "web/base.json"), `{"compilerOptions":{"paths":{"@real":["./src/real.ts"],"@extra":["./src/app.ts"]}}}`)
	if g2 := mustBuild(t, root, cacheDir, spec, BuildOptions{}); g2.Stats.CacheHits != 0 {
		t.Fatalf("positive control: editing real web/base.json must invalidate cache, got hits=%d", g2.Stats.CacheHits)
	}
	t.Run("package_internal_links_to_forbidden_dirs", testTSPackageInternalForbiddenLinks)
}

func testTSPackageInternalForbiddenLinks(t *testing.T) {
	for _, tc := range []struct {
		name, forbSub string
		outsidePkg    bool
	}{
		{"installed_pkg_to_theora", ".theora/private", false},
		{"installed_pkg_to_git", ".git/private", false},
		{"outside_pkg_to_theora", ".theora/private", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, cacheDir := t.TempDir(), t.TempDir()
			forbDir := filepath.Join(root, filepath.FromSlash(tc.forbSub))
			writeFile(t, filepath.Join(forbDir, "types.d.ts"), "export interface Worker { run(): string; extra(): string; }\n")
			pkgDir := filepath.Join(root, "node_modules", "types-pkg")
			if tc.outsidePkg {
				pkgDir = filepath.Join(t.TempDir(), "ext-types-pkg")
				if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0700); err != nil {
					t.Fatal(err)
				}
				createDirLink(t, pkgDir, filepath.Join(root, "node_modules", "types-pkg"))
			}
			writeFile(t, filepath.Join(pkgDir, "package.json"), `{"name":"types-pkg","types":"index.d.ts"}`)
			writeFile(t, filepath.Join(pkgDir, "index.d.ts"), "export type { Worker } from './hidden/types';\n")
			createDirLink(t, forbDir, filepath.Join(pkgDir, "hidden"))
			writeFile(t, filepath.Join(root, "tsconfig.json"), `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`)
			writeFile(t, filepath.Join(root, "src/consumer.ts"), "import type { Worker } from 'types-pkg';\nexport class OnlyRun { run(): string { return 'o'; } }\nexport class FullWorker { run(): string { return 'f'; } extra(): string { return 'e'; } }\nexport function useWorker(w: Worker): string { return w.run(); }\n")

			g1 := mustBuild(t, root, cacheDir, SourceSpec{Roots: []string{"src"}}, BuildOptions{})
			if g1.Stats.UnresolvedSites == 0 {
				t.Fatalf("package internal link to %s leaked forbidden types into TypeChecker", tc.forbSub)
			}
			// Mutating forbidden target must not invalidate TS cache, and direct AbsPath/RelPath probe eval must refuse reading it.
			writeFile(t, filepath.Join(forbDir, "types.d.ts"), "export interface Worker { run(): string; }\n")
			if g2 := mustBuild(t, root, cacheDir, SourceSpec{Roots: []string{"src"}}, BuildOptions{}); g2.Stats.CacheHits != g1.Stats.Files {
				t.Fatalf("mutating forbidden %s invalidated cache: hits=%d want=%d", tc.forbSub, g2.Stats.CacheHits, g1.Stats.Files)
			}
			absRoot, realRoot, err := validateRootDir(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, pr := range []tsDepProbe{
				{RelPath: "node_modules/types-pkg/hidden/types.d.ts", Op: "file"},
				{AbsPath: filepath.Join(pkgDir, "hidden", "types.d.ts"), Op: "file"},
			} {
				if got := evalSingleExtProbe(absRoot, depBoundary{realRoot: realRoot}, pr); got != "" {
					t.Fatalf("evalSingleExtProbe(%+v) read forbidden target: %q", pr, got)
				}
			}
		})
	}
}

func testBuildFailurePaths(t *testing.T) {
	t.Run("canceled_context", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "a.go"), "package a\nfunc F() {}\n")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := Build(ctx, root, t.TempDir(), SourceSpec{}, BuildOptions{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Build err = %v, want context.Canceled", err)
		}
	})

	t.Run("idle_timeout_fake_clock", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "index.ts"), "export function f() { return 1; }\n")
		silentFS := fstest.MapFS{"dist/ts_analyzer.mjs": &fstest.MapFile{Data: []byte("setInterval(() => {}, 60000);\n")}}
		clk := &steppingIdleClock{}
		_, err := buildWithDist(context.Background(), root, t.TempDir(), SourceSpec{}, BuildOptions{IdleTimeout: time.Second, Clock: clk}, silentFS)
		if !errors.Is(err, context.DeadlineExceeded) || clk.calls.Load() < 2 {
			t.Fatalf("IdleTimeout Build err = %v (calls=%d), want context.DeadlineExceeded", err, clk.calls.Load())
		}
	})

	t.Run("empty_dist_bundle_fs", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "index.ts"), "export const x = 1;\n")
		emptyDist := fstest.MapFS{"dist/.keep": &fstest.MapFile{Data: nil}}
		if _, err := buildWithDist(context.Background(), root, t.TempDir(), SourceSpec{}, BuildOptions{}, emptyDist); !errors.Is(err, ErrNoTSAnalyzerBuild) {
			t.Fatalf("empty dist Build err = %v, want ErrNoTSAnalyzerBuild", err)
		}
		goRoot := t.TempDir()
		writeFile(t, filepath.Join(goRoot, "go.mod"), "module example.com/onlygo\n\ngo 1.26\n")
		writeFile(t, filepath.Join(goRoot, "a.go"), "package onlygo\nfunc F() int { return 1 }\n")
		if _, err := buildWithDist(context.Background(), goRoot, t.TempDir(), SourceSpec{}, BuildOptions{}, emptyDist); err != nil {
			t.Fatalf("Go-only build with empty TS dist failed: %v", err)
		}
	})

	t.Run("missing_interpreters", func(t *testing.T) {
		emptyBin := t.TempDir()
		t.Setenv("PATH", emptyBin)
		t.Setenv("LOCALAPPDATA", emptyBin)
		tsRoot, pyRoot := t.TempDir(), t.TempDir()
		writeFile(t, filepath.Join(tsRoot, "index.ts"), "export const x = 1;\n")
		if _, err := Build(context.Background(), tsRoot, t.TempDir(), SourceSpec{}, BuildOptions{}); !errors.Is(err, ErrInterpreterNotFound) {
			t.Fatalf("missing node Build err = %v, want ErrInterpreterNotFound", err)
		}
		writeFile(t, filepath.Join(pyRoot, "mod.py"), "def f():\n    return 1\n")
		if _, err := Build(context.Background(), pyRoot, t.TempDir(), SourceSpec{}, BuildOptions{}); !errors.Is(err, ErrInterpreterNotFound) {
			t.Fatalf("missing python Build err = %v, want ErrInterpreterNotFound", err)
		}
	})

	t.Run("invalid_root", func(t *testing.T) {
		regular := filepath.Join(t.TempDir(), "file.txt")
		writeFile(t, regular, "hi")
		validRoot := t.TempDir()
		for _, tc := range []struct {
			name, root string
			spec       SourceSpec
		}{
			{"empty", "", SourceSpec{}},
			{"missing", filepath.Join(t.TempDir(), "nope"), SourceSpec{}},
			{"regular_file", regular, SourceSpec{}},
			{"escaping_spec_root", validRoot, SourceSpec{Roots: []string{"../escape"}}},
		} {
			if _, err := Build(context.Background(), tc.root, t.TempDir(), tc.spec, BuildOptions{}); !errors.Is(err, ErrInvalidRoot) {
				t.Fatalf("Build(%s) err = %v, want ErrInvalidRoot", tc.name, err)
			}
		}
	})
}

func mustBuild(t *testing.T, root, cacheDir string, spec SourceSpec, opts BuildOptions) *Graph {
	t.Helper()
	g, err := Build(context.Background(), root, cacheDir, spec, opts)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	return g
}

func assertGraphsEqualIgnoringCacheHits(t *testing.T, a, b *Graph) {
	t.Helper()
	if !reflect.DeepEqual(a.Decls, b.Decls) || !reflect.DeepEqual(a.Forward, b.Forward) || !reflect.DeepEqual(a.Reverse, b.Reverse) || !reflect.DeepEqual(a.FileDecls, b.FileDecls) || !reflect.DeepEqual(a.StringRefs, b.StringRefs) {
		t.Fatal("cached graph diverged from fresh build")
	}
	sa, sb := a.Stats, b.Stats
	sa.CacheHits, sb.CacheHits = 0, 0
	if sa != sb {
		t.Fatalf("cached Stats (excluding CacheHits) = %+v, want %+v", sb, sa)
	}
}

func assertEdgeKindContains(t *testing.T, g *Graph, from DeclID, kind EdgeKind, to DeclID) {
	t.Helper()
	for _, e := range g.Forward[from] {
		if e.Kind == kind && e.To == to {
			return
		}
	}
	t.Fatalf("missing %s edge %s -> %s (have: %+v)", kind, from, to, g.Forward[from])
}

func assertReachedTests(t *testing.T, reached map[DeclID]bool, wantYes, wantNo []DeclID) {
	t.Helper()
	for _, id := range wantYes {
		if !reached[id] {
			t.Fatalf("expected reachable to include %s (got: %v)", id, reached)
		}
	}
	for _, id := range wantNo {
		if reached[id] {
			t.Fatalf("expected reachable to exclude %s (got: %v)", id, reached)
		}
	}
}

func seedMultiLangFixture(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		"go.mod":                        "module example.com/polyglot\n\ngo 1.26\n",
		"go/api/api.go":                 multiLangGoAPI(true, false),
		"go/api/caller.go":              "package api\n\nfunc UseDeprecated() string { return DeprecatedHelper() }\n",
		"go/impl/fmt.go":                "package impl\n\ntype FancyFormatter struct{}\n\nfunc (FancyFormatter) Format(key string) string { return \"[\" + key + \"]\" }\n",
		"go/api/api_test.go":            multiLangGoAPITest(),
		"web/package.json":              `{"name":"polyglot-web","type":"module"}`,
		"web/tsconfig.json":             `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler","jsx":"react-jsx"}}`,
		"web/src/tokens.css":            ":root { --accent: blue; }\n",
		"web/src/theme.css":             "@import './tokens.css';\n.app { color: var(--accent); }\n",
		"web/src/worker.txt":            "self.onmessage = () => 'v1';\n",
		"web/src/styles.ts":             "import './theme.css';\nexport function applyTheme(): string { return 'themed'; }\n",
		"web/src/styles.test.ts":        "import { describe, it } from 'vitest';\nimport { applyTheme } from './styles';\ndescribe('Theme suite', () => { it('applies theme', () => { applyTheme(); }); });\n",
		"web/src/plugins/home.tsx":      "export function HomePlugin() { return 'home'; }\n",
		"web/src/plugins/home.test.tsx": "export const skip = true;\n",
		"web/src/handlers.ts":           multiLangTSHandlers(""),
		"web/src/app.ts":                multiLangTSApp("ui.banner", "v1"),
		"web/src/app.test.ts":           multiLangTSTest(),
		"py/__init__.py":                "",
		"py/service.py":                 multiLangPyService("py.notice", "v1", ""),
		"py/conftest.py":                "import pytest\nfrom py.service import Greeter\n\n@pytest.fixture\ndef greeter():\n    return Greeter()\n",
		"py/test_service.py":            multiLangPyTest(),
		"lang/en.json":                  `{"cli":{"greeting":"Hello","other":"Keep"},"ui":{"banner":"Welcome"},"py":{"notice":"Ready"}}`,
	}
	for rel, content := range files {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), content)
	}
}

func multiLangGoAPI(withDep, withExtraPure bool) string {
	extra, dep := "", ""
	if withExtraPure {
		extra = "\tExtraPure()\n"
	}
	if withDep {
		dep = "func DeprecatedHelper() string { return \"old\" }\n"
	}
	return "package api\n\nimport \"reflect\"\n\ntype Formatter interface {\n\tFormat(name string) string\n}\n\ntype PureMarker interface {\n\tMark()\n" + extra + "}\n\n" +
		"func Greet(f Formatter) string { return f.Format(\"cli.greeting\") }\n" + dep +
		"type DynamicBox struct{}\n\nfunc (DynamicBox) Alpha() string { return \"a\" }\nfunc (DynamicBox) Beta() string  { return \"b\" }\n\n" +
		"//theora:calls DynamicBox.Alpha\nfunc CallDeclared(b DynamicBox, name string) { _ = reflect.ValueOf(b).MethodByName(name) }\n" +
		"func CallUndeclared(b DynamicBox, name string) { _ = reflect.ValueOf(b).MethodByName(name) }\n" +
		"func UnrelatedGo() string { return \"cli.other\" }\n"
}

func multiLangGoAPITest() string {
	return "package api_test\nimport (\n\t\"testing\"\n\t\"example.com/polyglot/go/api\"\n\t\"example.com/polyglot/go/impl\"\n)\n" +
		"func TestGreet(t *testing.T) { _ = api.Greet(impl.FancyFormatter{}) }\nfunc TestDeprecatedCaller(t *testing.T) { _ = api.UseDeprecated() }\n" +
		"func TestDeclaredDynamic(t *testing.T) { api.CallDeclared(api.DynamicBox{}, \"Alpha\") }\nfunc TestUndeclaredDynamic(t *testing.T) { api.CallUndeclared(api.DynamicBox{}, \"Beta\") }\n" +
		"func TestUnrelatedGo(t *testing.T) { _ = api.UnrelatedGo() }\n"
}

func multiLangTSHandlers(extraField string) string {
	return "export interface PureViewModel {\n  title: string;\n" + extraField + "}\n" +
		"export function dispatchPrimary(): string { return 'primary'; }\nexport class AlphaWorker { dispatch(): string { return 'alpha'; } }\n" +
		"export class BetaWorker { dispatch(): string { return 'beta'; } }\nexport class DynamicOps { alpha(): string { return 'a'; } beta(): number { return 2; } }\n" +
		"export function callUnresolved(worker: any): string { return worker.dispatch(); }\n//theora:calls web/src/handlers.ts:dispatchPrimary\n" +
		"export function runDeclaredTS(obj: Record<string, () => string>, key: string): string { return obj[key](); }\nexport function runUndeclaredTS(ops: DynamicOps, key: string): string | number { return ops[key](); }\n"
}

func multiLangTSApp(key, tag string) string {
	return "import workerRaw from './worker.txt?raw';\nexport function loadPlugins() { return import.meta.glob(['./plugins/*.{ts,tsx}', '!./plugins/*.test.{ts,tsx}']); }\n" +
		"export function getWorkerSource(): string { return workerRaw; }\nexport function renderBanner(): string { return '" + key + "' + '" + tag + "'; }\nexport function unrelatedTS(): string { return 'unrelated'; }\n"
}

func multiLangTSTest() string {
	return "import { describe, it } from 'vitest';\nimport { loadPlugins, getWorkerSource, renderBanner, unrelatedTS } from './app';\n" +
		"import { callUnresolved, runDeclaredTS, runUndeclaredTS, DynamicOps } from './handlers';\ndescribe('App suite', () => {\n" +
		"  it('loads plugins', () => { loadPlugins(); });\n  it('reads worker raw', () => { getWorkerSource(); });\n  it('renders banner', () => { renderBanner(); });\n" +
		"  it('calls unresolved', () => { callUnresolved({}); });\n  it('runs declared dynamic', () => { runDeclaredTS({}, 'x'); });\n" +
		"  it('runs undeclared dynamic', () => { runUndeclaredTS(new DynamicOps(), 'alpha'); });\n  it('unrelated ts', () => { unrelatedTS(); });\n});\n"
}

func multiLangPyService(key, tag, extraHint string) string {
	return "from typing import TYPE_CHECKING\nif TYPE_CHECKING:\n    class PureHint:\n        x: int\n" + extraHint +
		"\nclass Greeter:\n    def announce(self) -> str:\n        return \"" + key + "\" + \"" + tag + "\"\n    def secret(self) -> str:\n        return \"secret\"\n" +
		"#theora:calls py/service.py:Greeter.announce\ndef call_declared_py(g: Greeter, name: str) -> str:\n    return getattr(g, name)()\n" +
		"def call_undeclared_py(g: Greeter, name: str) -> str:\n    return getattr(g, name)()\ndef unrelated_py() -> str:\n    return \"ok\"\n"
}

func multiLangPyTest() string {
	return "from py.service import call_declared_py, call_undeclared_py, unrelated_py\ndef test_announce(greeter):\n    assert greeter.announce() == \"py.notice\"\n" +
		"def test_declared_py(greeter):\n    call_declared_py(greeter, \"announce\")\ndef test_undeclared_py(greeter):\n    call_undeclared_py(greeter, \"secret\")\n" +
		"def test_unrelated_py():\n    assert unrelated_py() == \"ok\"\n"
}
