package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func TestSelectChangedFileInputs(t *testing.T) {
	t.Run("all_config_and_unresolved_units", checkAllConfigAndUnresolvedUnits)
	t.Run("ignored_tests_and_direct_e2e_specs", checkIgnoredTestsAndDirectE2ESpecs)
	t.Run("prior_candidate_and_revert_boost", checkPriorCandidateAndRevertBoost)
	t.Run("shared_sources_cache_hit_and_node_modules_link", checkSharedSourcesCacheHitAndLinkPreserved)
}

func checkAllConfigAndUnresolvedUnits(t *testing.T) {
	t.Parallel()
	f := newTestFixture(t, baseConsoleFiles())

	// --all skips graph build and returns all / run.
	allE2E := f.runSelect(t, nil, false, true)
	if allE2E.Decision.Mode != "all" || allE2E.BuiltGraph {
		t.Fatalf("--all e2e = %+v (built=%v)", allE2E.Decision, allE2E.BuiltGraph)
	}
	allUI := f.runSelect(t, nil, true, true)
	if allUI.Decision.Mode != "run" || allUI.BuiltGraph {
		t.Fatalf("--all uicheck = %+v (built=%v)", allUI.Decision, allUI.BuiltGraph)
	}

	// Config triggers return all/run without building graph.
	for _, cfg := range []string{"theora.gate.json", "theora.check.json"} {
		e2eRes := f.runSelect(t, []string{"M\t" + cfg}, false, false)
		if e2eRes.Decision.Mode != "all" || e2eRes.BuiltGraph {
			t.Fatalf("%s e2e = %+v (built=%v)", cfg, e2eRes.Decision, e2eRes.BuiltGraph)
		}
		uiRes := f.runSelect(t, []string{"M\t" + cfg}, true, false)
		if uiRes.Decision.Mode != "run" || uiRes.BuiltGraph {
			t.Fatalf("%s uicheck = %+v (built=%v)", cfg, uiRes.Decision, uiRes.BuiltGraph)
		}
	}

	// Unresolved non-spec U line returns all/run without building graph.
	uOut := f.runSelect(t, []string{"U\t(outside tests)"}, false, false)
	if uOut.Decision.Mode != "all" || uOut.BuiltGraph {
		t.Fatalf("U outside tests = %+v (built=%v)", uOut.Decision, uOut.BuiltGraph)
	}
	uOutUI := f.runSelect(t, []string{"U\t(outside tests)"}, true, false)
	if uOutUI.Decision.Mode != "run" || uOutUI.BuiltGraph {
		t.Fatalf("U outside tests uicheck = %+v (built=%v)", uOutUI.Decision, uOutUI.BuiltGraph)
	}

	// Existing spec U line forces only that spec; deleted spec U line is dropped.
	uSpec := f.runSelect(t, []string{"U\tweb/e2e/usage.spec.ts > renders table", "U\tdeleted.spec.ts"}, false, false)
	assertDecision(t, uSpec.Decision, "specs", []string{"web/e2e/usage.spec.ts"})
	if uSpec.BuiltGraph {
		t.Fatal("spec-only U line must not build graph")
	}
	uDeleted := f.runSelect(t, []string{"U\tweb/e2e/removed.spec.ts"}, false, false)
	assertDecision(t, uDeleted.Decision, "skip", nil)
}

func checkIgnoredTestsAndDirectE2ESpecs(t *testing.T) {
	t.Parallel()
	files := serverFixtureFiles()
	files["core/policy/p_test.go"] = "//theora:reads core/policy/data.txt\npackage policy\n\nfunc TestP() {}\n"
	files["core/policy/data.txt"] = "v1\n"
	f := newTestFixture(t, files)

	// Non-e2e test-only files are ignored without building graph.
	ignored := []string{
		"M\tcore/policy/p_test.go",
		"M\tweb/scripts/gate.test.mjs",
		"M\tweb/src/screens/usage/UsageScreen.test.tsx",
		"M\tweb/src/test-setup.ts",
		"M\tweb/src/screens/detail/detail-test-fixture.tsx",
		"M\tdocs/README.md",
	}
	e2eRes := f.runSelect(t, ignored, false, false)
	assertDecision(t, e2eRes.Decision, "skip", nil)
	if e2eRes.BuiltGraph {
		t.Fatal("ignored test/doc files must not build graph")
	}
	uiRes := f.runSelect(t, ignored, true, false)
	assertDecision(t, uiRes.Decision, "skip", nil)

	// File matched only by *_test.go //theora:reads stays skip after seed filtering.
	f.write(t, "core/policy/data.txt", "v2\n")
	readsRes := f.runSelect(t, []string{"M\tcore/policy/data.txt"}, false, false)
	assertDecision(t, readsRes.Decision, "skip", nil)

	// Direct e2e/*.spec.ts edit selects only that spec in e2e mode and skips in -uicheck.
	specE2E := f.runSelect(t, []string{"M\tweb/e2e/compare.spec.ts"}, false, false)
	assertDecision(t, specE2E.Decision, "specs", []string{"web/e2e/compare.spec.ts"})
	if specE2E.BuiltGraph {
		t.Fatal("direct spec edit must not build graph")
	}
	specUI := f.runSelect(t, []string{"M\tweb/e2e/compare.spec.ts"}, true, false)
	assertDecision(t, specUI.Decision, "skip", nil)
}

func checkPriorCandidateAndRevertBoost(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"lf", "autocrlf", "cross_eol_crlf_candidate"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			files := baseConsoleFiles()
			f := newTestFixture(t, files)
			if mode == "autocrlf" {
				mustGit(t, f.repo, f.root, "config", "core.autocrlf", "true")
				f.remove(t, "web/src/screens/usage/UsageScreen.tsx")
				mustGit(t, f.repo, f.root, "checkout", "--", "web/src/screens/usage/UsageScreen.tsx")
			}
			if mode == "cross_eol_crlf_candidate" {
				// Simulate LF archive snapshot vs CRLF reverted candidate worktree file.
				crlf := strings.ReplaceAll(files["web/src/screens/usage/UsageScreen.tsx"], "\n", "\r\n")
				f.write(t, "web/src/screens/usage/UsageScreen.tsx", crlf)
			}
			// Round 1 modified compare; round 2 leaves compare modified (already passed in round 1)
			// and reverts usage back to base commit content. prior..candidate lists ONLY usage.
			f.write(t, "web/src/screens/compare/CompareScreen.tsx", "import { readCompareMetric } from '../../data';\nexport function CompareScreen() { return readCompareMetric() + 'round1'; }\n")
			res := f.runSelect(t, []string{"M\tweb/src/screens/usage/UsageScreen.tsx"}, false, false)
			assertDecision(t, res.Decision, "specs", []string{"web/e2e/usage.spec.ts"})
		})
	}
}

func checkSharedSourcesCacheHitAndLinkPreserved(t *testing.T) {
	files := baseConsoleFiles()
	files[".gitattributes"] = "*.ts text eol=crlf\n*.tsx text eol=crlf\n"
	f := newTestFixture(t, files)
	mustGit(t, f.repo, f.root, "config", "core.autocrlf", "true")
	f.remove(t, "web/src/data/a.ts")
	mustGit(t, f.repo, f.root, "checkout", "--", "web/src/data/a.ts")
	f.write(t, "web/src/data/a.ts", "export function readUsageMetric() { return 'usage-v2'; }\r\n")

	// Create a shared node_modules archive outside the repo and link it into candidate web/node_modules.
	sharedNM := filepath.Join(t.TempDir(), "shared-nm")
	sentinel := filepath.Join(sharedNM, "sentinel-pkg", "index.d.ts")
	writeFiles(t, sharedNM, map[string]string{"sentinel-pkg/index.d.ts": "export const ok = 1;\n"})
	candNM := filepath.Join(f.root, "web", "node_modules")
	if err := fileio.LinkDir(sharedNM, candNM); err != nil {
		t.Fatalf("LinkDir: %v", err)
	}
	t.Cleanup(func() { _ = fileio.UnlinkDir(candNM) })

	// Pre-populate .theora/codegraph cache via real detached AddWorktree checkout
	// (mirroring core/engine/gate_select.go:checkoutGraph) under autocrlf + .gitattributes.
	ctx := context.Background()
	cacheDir := filepath.Join(f.root, ".theora", "codegraph")
	spec, err := loadSourceSpec(f.root)
	if err != nil {
		t.Fatal(err)
	}
	candPrepared, err := preparedDirsForRoot(f.root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codegraph.Build(ctx, f.root, cacheDir, spec, codegraph.BuildOptions{Prepared: candPrepared}); err != nil {
		t.Fatalf("pre-build candidate graph: %v", err)
	}
	repo, _, baseCommit, err := resolveBaseCommit(ctx, f.root)
	if err != nil {
		t.Fatal(err)
	}
	prewarmBaseWithWorktree(t, ctx, repo, f.root, baseCommit, cacheDir, sharedNM, spec)

	// Run selectChanges with PATH containing only Git's directory (no node) to prove 0 node spawns.
	gitExe, err := gitops.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(gitExe))
	res := f.runSelect(t, []string{"M\tweb/src/data/a.ts"}, false, false)
	assertDecision(t, res.Decision, "specs", []string{"web/e2e/usage.spec.ts"})
	if res.CandStats.Files == 0 || res.CandStats.CacheHits != res.CandStats.Files {
		t.Fatalf("CandStats = %+v; want 100%% CacheHits == Files", res.CandStats)
	}
	if res.BaseStats.Files == 0 || res.BaseStats.CacheHits != res.BaseStats.Files {
		t.Fatalf("BaseStats = %+v; want 100%% CacheHits == Files", res.BaseStats)
	}

	// Verify shared node_modules archive sentinel is completely intact after base link/unlink cleanup.
	data, err := os.ReadFile(sentinel)
	if err != nil || string(data) != "export const ok = 1;\n" {
		t.Fatalf("shared node_modules sentinel damaged: %q, %v", data, err)
	}
}

func prewarmBaseWithWorktree(t *testing.T, ctx context.Context, repo *gitops.Repo, mainRoot, baseCommit, cacheDir, sharedNM string, spec codegraph.SourceSpec) {
	t.Helper()
	wtBase := filepath.Join(mainRoot, ".theora", "tmp", "run-1-gate-base")
	if err := repo.AddWorktree(ctx, wtBase, "", baseCommit); err != nil {
		t.Fatalf("AddWorktree(base): %v", err)
	}
	wtNM := filepath.Join(wtBase, "web", "node_modules")
	if err := fileio.LinkDir(sharedNM, wtNM); err != nil {
		_ = repo.RemoveWorktree(ctx, wtBase, "")
		t.Fatalf("LinkDir(wtBase): %v", err)
	}
	wtPrepared, err := preparedDirsForRoot(wtBase)
	if err != nil {
		_ = fileio.UnlinkDir(wtNM)
		_ = repo.RemoveWorktree(ctx, wtBase, "")
		t.Fatal(err)
	}
	_, buildErr := codegraph.Build(ctx, wtBase, cacheDir, spec, codegraph.BuildOptions{Prepared: wtPrepared})
	_ = fileio.UnlinkDir(wtNM)
	_ = repo.RemoveWorktree(ctx, wtBase, "")
	if buildErr != nil {
		t.Fatalf("pre-build base worktree graph: %v", buildErr)
	}
}
