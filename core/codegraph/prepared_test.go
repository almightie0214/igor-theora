package codegraph

import (
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// A prepare step links its archived node_modules into the root; only a verified mapping lets the analysis read
// the dependency types behind the link, wherever the archive lives.
func TestPreparedDependencies(t *testing.T) {
	for _, tc := range []struct {
		name, rel string
		inProject bool
	}{
		{"root_link_to_outside_archive", "node_modules", false},
		{"nested_link_to_project_archive", "web/node_modules", true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPreparedTypes(t, tc.rel, tc.inProject) })
	}
	t.Run("boundary", checkPreparedBoundary)
	t.Run("escape_from_archive", checkPreparedEscape)
}

const (
	preparedWorkerV1 = "export interface Worker { run(): string; extra(): string; }\n"
	preparedWorkerV2 = "export interface Worker { run(): string; }\n"
	preparedConsumer = "import type { Worker } from 'types-pkg';\nexport class OnlyRun { run(): string { return 'o'; } }\nexport class FullWorker { run(): string { return 'f'; } extra(): string { return 'e'; } }\nexport function useWorker(w: Worker): string { return w.run(); }\n"
)

// preparedProject writes a consumer under dir/src and links rel to a types-pkg archive, returning the archive.
func preparedProject(t *testing.T, root, rel, archiveBase string) string {
	t.Helper()
	archive := filepath.Join(archiveBase, filepath.FromSlash(rel))
	writeFile(t, filepath.Join(archive, "types-pkg", "package.json"), `{"name":"types-pkg","types":"index.d.ts"}`)
	writeFile(t, filepath.Join(archive, "types-pkg", "index.d.ts"), preparedWorkerV1)
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`)
	writeFile(t, filepath.Join(root, filepath.FromSlash(path.Join(path.Dir(rel), "src", "consumer.ts"))), preparedConsumer)
	// The same directory link gate.Prepare mounts: a junction on Windows, a symlink elsewhere.
	if err := fileio.LinkDir(archive, filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
	return archive
}

func checkPreparedTypes(t *testing.T, rel string, inProject bool) {
	root, cacheDir, archiveBase := t.TempDir(), t.TempDir(), t.TempDir()
	if inProject {
		// The CLI keeps archives and graph caches under the project's .theora directory.
		archiveBase, cacheDir = filepath.Join(root, ".theora", "prepare", "h1", "out"), filepath.Join(root, ".theora", "codegraph")
	}
	archive := preparedProject(t, root, rel, archiveBase)
	src := path.Join(path.Dir(rel), "src")
	spec := SourceSpec{Roots: []string{src}}
	from := DeclID(src + "/consumer.ts#func:useWorker")
	full, only := DeclID(src+"/consumer.ts#method:FullWorker.run"), DeclID(src+"/consumer.ts#method:OnlyRun.run")

	if g := mustBuild(t, root, t.TempDir(), spec, BuildOptions{}); g.Stats.UnresolvedSites == 0 {
		t.Fatal("an unregistered link reached the analysis")
	}
	opts := BuildOptions{Prepared: []PreparedDir{{Rel: rel, Target: archive}}}
	g1 := mustBuild(t, root, cacheDir, spec, opts)
	assertEdgeKindContains(t, g1, from, EdgeResolved, full)
	assertNoEdge(t, g1, from, only)

	origPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	warm := mustBuild(t, root, cacheDir, spec, opts)
	if warm.Stats.CacheHits != warm.Stats.Files {
		t.Fatalf("same prepared input missed the cache: hits=%d files=%d", warm.Stats.CacheHits, warm.Stats.Files)
	}
	assertGraphsEqualIgnoringCacheHits(t, g1, warm)
	t.Setenv("PATH", origPath)

	writeFile(t, filepath.Join(archive, "types-pkg", "index.d.ts"), preparedWorkerV2)
	cached := mustBuild(t, root, cacheDir, spec, opts)
	if cached.Stats.CacheHits == cached.Stats.Files {
		t.Fatal("a changed prepared dependency kept the cached analysis")
	}
	assertGraphsEqualIgnoringCacheHits(t, mustBuild(t, root, t.TempDir(), spec, opts), cached)
	assertEdgeKindContains(t, cached, from, EdgeResolved, only)
}

// Only a declared link that resolves to its target is kept, and containment is by path segment.
func checkPreparedBoundary(t *testing.T) {
	root, archiveBase := t.TempDir(), t.TempDir()
	archive := preparedProject(t, root, "node_modules", archiveBase)
	other := filepath.Join(t.TempDir(), "node_modules")
	writeFile(t, filepath.Join(other, "types-pkg", "index.d.ts"), preparedWorkerV1)
	writeFile(t, filepath.Join(root, "web", "node_modules", "real", "index.d.ts"), preparedWorkerV1)
	absRoot, realRoot, err := validateRootDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		dir  PreparedDir
		kept bool
	}{
		{"verified", PreparedDir{Rel: "node_modules", Target: archive}, true},
		{"target_mismatch", PreparedDir{Rel: "node_modules", Target: other}, false},
		{"real_directory", PreparedDir{Rel: "web/node_modules", Target: filepath.Join(root, "web", "node_modules")}, false},
		{"missing_link", PreparedDir{Rel: "app/node_modules", Target: archive}, false},
		{"forbidden_rel", PreparedDir{Rel: ".theora/node_modules", Target: archive}, false},
	} {
		if got := len(newDepBoundary(absRoot, realRoot, []PreparedDir{tc.dir}).prepared) == 1; got != tc.kept {
			t.Errorf("%s: kept = %t", tc.name, got)
		}
	}
	if withinDir(archive, archive+"-sibling") || !withinDir(archive, filepath.Join(archive, "types-pkg")) {
		t.Fatal("prepared containment is not by path segment")
	}
	spec := SourceSpec{Roots: []string{"src"}}
	mismatch := BuildOptions{Prepared: []PreparedDir{{Rel: "node_modules", Target: other}}}
	if g := mustBuild(t, root, t.TempDir(), spec, mismatch); g.Stats.UnresolvedSites == 0 {
		t.Fatal("a link whose target differs from the mapping reached the analysis")
	}
}

// A link inside a project archive that leaves it falls back to the project boundary.
func checkPreparedEscape(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	archive := preparedProject(t, root, "node_modules", filepath.Join(root, ".theora", "prepare", "h1", "out"))
	private := filepath.Join(root, ".theora", "private")
	writeFile(t, filepath.Join(private, "types.d.ts"), preparedWorkerV1)
	writeFile(t, filepath.Join(archive, "types-pkg", "index.d.ts"), "export type { Worker } from './hidden/types';\n")
	createDirLink(t, private, filepath.Join(archive, "types-pkg", "hidden"))
	opts := BuildOptions{Prepared: []PreparedDir{{Rel: "node_modules", Target: archive}}}
	spec := SourceSpec{Roots: []string{"src"}}
	g1 := mustBuild(t, root, cacheDir, spec, opts)
	if g1.Stats.UnresolvedSites == 0 {
		t.Fatal("a link leaving the archive leaked forbidden types")
	}
	writeFile(t, filepath.Join(private, "types.d.ts"), preparedWorkerV2)
	if g2 := mustBuild(t, root, cacheDir, spec, opts); g2.Stats.CacheHits != g1.Stats.Files {
		t.Fatalf("mutating the forbidden target invalidated the cache: hits=%d want=%d", g2.Stats.CacheHits, g1.Stats.Files)
	}
	absRoot, realRoot, err := validateRootDir(root)
	if err != nil {
		t.Fatal(err)
	}
	bound := newDepBoundary(absRoot, realRoot, opts.Prepared)
	for _, tc := range []struct {
		probe tsDepProbe
		read  bool
	}{
		{tsDepProbe{RelPath: "node_modules/types-pkg/index.d.ts", Op: "file"}, true},
		{tsDepProbe{AbsPath: filepath.Join(archive, "types-pkg", "index.d.ts"), Op: "file"}, true},
		{tsDepProbe{RelPath: "node_modules/types-pkg/hidden/types.d.ts", Op: "file"}, false},
		{tsDepProbe{AbsPath: filepath.Join(private, "types.d.ts"), Op: "file"}, false},
	} {
		if got := evalSingleExtProbe(absRoot, bound, tc.probe) != ""; got != tc.read {
			t.Errorf("evalSingleExtProbe(%+v) read = %t", tc.probe, got)
		}
	}
}
