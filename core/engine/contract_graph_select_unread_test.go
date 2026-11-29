package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
)

const (
	unreadCSSV1    = ".comp { color: red; }\n"
	unreadCSSV2    = ".comp { color: blue; }\n"
	unreadCompCase = "web/src/Comp.test.tsx::renders Comp"
	unreadRawCase  = "web/src/raw.test.ts::reads raw css"
	unreadBothCase = unreadCompCase + "," + unreadRawCase
)

func unreadFixtureFiles(cssBody, compBody string) map[string]string {
	return map[string]string{
		"web/package.json":  `{"name":"unread-fixture","type":"module"}`,
		"web/tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler","jsx":"react-jsx"}}`,
		"web/src/a.css":     cssBody,
		"web/src/Comp.tsx":  "import './a.css';\nexport function Comp(): string { return '" + compBody + "'; }\n",
		"web/src/Comp.test.tsx": "import { it } from 'vitest';\n" +
			"import { Comp } from './Comp';\n" +
			"it('renders Comp', () => { Comp(); });\n",
		"web/src/raw.test.ts": "import { it } from 'vitest';\n" +
			"import rawCSS from './a.css?raw';\n" +
			"it('reads raw css', () => { void rawCSS; });\n",
	}
}

func writeUnreadFixtureDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		designOK(t, os.MkdirAll(filepath.Dir(full), 0o755))
		designOK(t, os.WriteFile(full, []byte(body), 0o600))
	}
	return dir
}

// TestGraphTestSelectUnread verifies that GateTest.Unread drops query-less asset module import seeds
// while keeping direct content reads (?raw), body changes, config full-run precedence, and per-range
// base graph / unread-set reachability sharing.
func TestGraphTestSelectUnread(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	baseDir := writeUnreadFixtureDir(t, unreadFixtureFiles(unreadCSSV1, "v1"))
	vitestInclude := []string{"src/**/*.test.ts", "src/**/*.test.tsx"}
	vitestUnread := config.GateTest{Runner: "vitest", Dir: "web", Include: vitestInclude, Unread: []string{"web/src/**/*.css"}}
	vitestPlain := config.GateTest{Runner: "vitest", Dir: "web", Include: vitestInclude}
	vitestConfigAndUnread := config.GateTest{Runner: "vitest", Dir: "web", Include: vitestInclude, Config: []string{"web/src/a.css"}, Unread: []string{"web/src/**/*.css"}}
	baseDef := config.Gate{Tests: []config.GateTest{vitestUnread, vitestPlain}}
	baseGraph, err := BuildGraph(t.Context(), baseDir, cacheDir, baseDef, PreparedLinks{}, codegraph.BuildOptions{})
	designOK(t, err)

	for _, tc := range []struct {
		name      string
		compBody  string
		changes   []string
		tests     []config.GateTest
		want      []string
		wantCalls int
	}{
		{"css_only_change", "v1", []string{"web/src/a.css"}, []config.GateTest{vitestUnread, vitestPlain}, []string{unreadRawCase, unreadBothCase}, 1},
		{"css_and_comp_body_change", "v2", []string{"web/src/a.css", "web/src/Comp.tsx"}, []config.GateTest{vitestUnread, vitestPlain}, []string{unreadBothCase, unreadBothCase}, 1},
		{"config_precedes_unread", "v1", []string{"web/src/a.css"}, []config.GateTest{vitestConfigAndUnread, vitestUnread}, []string{"all", unreadRawCase}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candDir := writeUnreadFixtureDir(t, unreadFixtureFiles(unreadCSSV2, tc.compBody))
			baseCalls := 0
			opts, err := SelectTests(t.Context(), TestSelection{
				Root:       candDir,
				CacheDir:   cacheDir,
				Definition: config.Gate{Tests: tc.tests},
				Changes:    tc.changes,
				BaseGraph: func(context.Context) (*codegraph.Graph, error) {
					baseCalls++
					return baseGraph, nil
				},
			})
			designOK(t, err)
			if got := selection(opts); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("selection = %q, want %q", got, tc.want)
			}
			if baseCalls != tc.wantCalls {
				t.Fatalf("BaseGraph calls = %d, want %d", baseCalls, tc.wantCalls)
			}
		})
	}
	t.Run("range_caches_unread_set_and_keeps_survivors", func(t *testing.T) {
		checkUnreadRangeSharing(t, cacheDir, baseDef, baseGraph)
	})
}

func checkUnreadRangeSharing(t *testing.T, cacheDir string, baseDef config.Gate, baseGraph *codegraph.Graph) {
	candDir := writeUnreadFixtureDir(t, unreadFixtureFiles(unreadCSSV2, "v1"))
	candGraph, err := BuildGraph(t.Context(), candDir, cacheDir, baseDef, PreparedLinks{}, codegraph.BuildOptions{})
	designOK(t, err)
	vitestInclude := []string{"src/**/*.test.ts", "src/**/*.test.tsx"}
	tests := []config.GateTest{
		{Runner: "vitest", Dir: "web", Include: vitestInclude, Unread: []string{"web/src/**/*.css"}},
		{Runner: "vitest", Dir: "web", Include: vitestInclude, Unread: []string{"**/*.css"}},
		{Runner: "vitest", Dir: "web", Include: vitestInclude, Unread: []string{"docs/**"}},
		{Runner: "vitest", Dir: "web", Include: vitestInclude},
	}
	def := config.Gate{Tests: tests}
	sel := &caseSelector{root: candDir, definition: def, cand: candGraph}
	baseCalls := 0
	r := &selectRange{
		changes: []string{"web/src/a.css"},
		from: func(context.Context) (*codegraph.Graph, error) {
			baseCalls++
			return baseGraph, nil
		},
	}
	opts := GateOptions(def).Tests
	for i, entry := range tests {
		var survivors []string
		if i == 1 {
			survivors = []string{unreadCompCase}
		}
		opts[i], err = sel.pick(t.Context(), opts[i], entry, r, survivors)
		designOK(t, err)
	}
	if got, want := selection(opts), []string{unreadRawCase, unreadBothCase, unreadBothCase, unreadBothCase}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selection = %q, want %q", got, want)
	}
	if baseCalls != 1 {
		t.Fatalf("base graph calls = %d, want 1", baseCalls)
	}
	if _, shared := r.reached[""]; !shared || len(r.reached) != 2 {
		t.Fatalf("range reach cache = %d keys (shared=%t), want 2 keys (shared and 1 unread set)", len(r.reached), shared)
	}
}
