package codegraph

import (
	"path"
	"strings"
	"testing"
)

func TestGoTestFileVisibility(t *testing.T) {
	t.Run("go_interface_and_test_context_isolation", testGoTestFileVisibilityGraph)
	t.Run("all_edge_kinds_and_cross_dir_test_context", testGoTestVisibilityAllEdgeKinds)
}

func goVisibilityFixture() map[string]string {
	return map[string]string{
		"go.mod": "module example.com/vis\n\ngo 1.26\n",
		"a/a.go": `package a

type Clock interface {
	Now() int
}

func Read(c Clock) int {
	return c.Now()
}
`,
		"a/a_test.go": `package a

import "testing"

type fakeClock struct{}

func (fakeClock) Now() int { return 10 }

func ExportedHelper() int { return 42 }

func TestMain(m *testing.M) { _ = m.Run() }

func TestReadFake(t *testing.T) {
	if Read(fakeClock{}) != 10 {
		t.Fatal("unexpected")
	}
}

func TestPlain(t *testing.T) {}
`,
		"a/ext_test.go": `package a_test

import (
	"testing"
	"example.com/vis/a"
)

func TestExtHelper(t *testing.T) {
	if a.ExportedHelper() != 42 {
		t.Fatal("unexpected")
	}
}
`,
		"b/b_test.go": `package b

import (
	"testing"
	"example.com/vis/a"
)

type bClock struct{}

func (bClock) Now() int { return 1 }

func TestRead(t *testing.T) {
	if a.Read(bClock{}) != 1 {
		t.Fatal("unexpected")
	}
}
`,
	}
}

func testGoTestFileVisibilityGraph(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, goVisibilityFixture())
	base := buildGoOnlyGraph(t, root, "", nil)

	const (
		readFn       = DeclID("a/a.go#func:Read")
		aTestHub     = DeclID("a#init:a_test")
		bTestHub     = DeclID("b#init:b_test")
		fakeClockNow = DeclID("a/a_test.go#method:fakeClock.Now")
		bClockNow    = DeclID("b/b_test.go#method:bClock.Now")
		testReadFake = DeclID("a/a_test.go#test:TestReadFake")
		testPlain    = DeclID("a/a_test.go#test:TestPlain")
		testExt      = DeclID("a/ext_test.go#test:TestExtHelper")
		testMain     = DeclID("a/a_test.go#func:TestMain")
		helperA      = DeclID("a/a_test.go#func:ExportedHelper")
		testReadB    = DeclID("b/b_test.go#test:TestRead")
	)

	// 1) Invariant across all edges + rewritten hub edges + absence of non-test -> _test.go edges.
	assertGoTestContextInvariant(t, base)
	assertNoEdge(t, base, readFn, fakeClockNow)
	assertNoEdge(t, base, readFn, bClockNow)
	assertHasEdge(t, base, aTestHub, fakeClockNow, EdgeResolved)
	assertHasEdge(t, base, bTestHub, bClockNow, EdgeResolved)

	// 7) Same-package external test -> internal test helper and TestMain edges remain.
	assertHasAnyEdge(t, base, testExt, helperA)
	assertHasEdge(t, base, testReadFake, testMain, EdgeResolved)
	assertHasEdge(t, base, testPlain, testMain, EdgeResolved)
	assertHasEdge(t, base, testExt, testMain, EdgeResolved)

	// 2) Modifying fakeClock.Now body only -> reaches a's TestReadFake, never b's TestRead.
	assertVisibilityEditReach(t, base, map[string]string{
		"a/a_test.go": replaceGoFixture(t, goVisibilityFixture()["a/a_test.go"], "return 10", "return 11"),
	}, []string{"a/a_test.go"}, []DeclID{testReadFake}, []DeclID{testReadB})

	// 3) Deleting fakeClock.Now (surviving caller path) -> reaches a's TestReadFake, never b's TestRead.
	assertVisibilityEditReach(t, base, map[string]string{
		"a/a_test.go": replaceGoFixture(t, goVisibilityFixture()["a/a_test.go"], "func (fakeClock) Now() int { return 10 }\n", ""),
	}, []string{"a/a_test.go"}, []DeclID{testReadFake}, []DeclID{testReadB})

	// 4) Modifying bClock.Now body only -> reaches b's TestRead, never a's tests.
	assertVisibilityEditReach(t, base, map[string]string{
		"b/b_test.go": replaceGoFixture(t, goVisibilityFixture()["b/b_test.go"], "return 1", "return 2"),
	}, []string{"b/b_test.go"}, []DeclID{testReadB}, []DeclID{testReadFake, testPlain, testExt})

	// 5) Deleting bClock.Now (surviving caller path) -> reaches b's TestRead, never a's tests.
	assertVisibilityEditReach(t, base, map[string]string{
		"b/b_test.go": replaceGoFixture(t, goVisibilityFixture()["b/b_test.go"], "func (bClock) Now() int { return 1 }\n", ""),
	}, []string{"b/b_test.go"}, []DeclID{testReadB}, []DeclID{testReadFake, testPlain, testExt})

	// 6) Positive: modifying a/a.go Read body -> reaches both a's TestReadFake and b's TestRead.
	assertVisibilityEditReach(t, base, map[string]string{
		"a/a.go": replaceGoFixture(t, goVisibilityFixture()["a/a.go"], "return c.Now()", "return c.Now() + 1"),
	}, []string{"a/a.go"}, []DeclID{testReadFake, testReadB}, nil)
}

func assertVisibilityEditReach(t *testing.T, base *Graph, edits map[string]string, changedFiles []string, wantReached, wantExcluded []DeclID) {
	t.Helper()
	candRoot := t.TempDir()
	files := goVisibilityFixture()
	for k, v := range edits {
		files[k] = v
	}
	writeFixtureFiles(t, candRoot, files)
	cand := buildGoOnlyGraph(t, candRoot, "", nil)
	assertGoTestContextInvariant(t, cand)

	changed := ChangedDecls(base, cand, changedFiles)
	reached := Reachable(cand, changed)
	for _, id := range wantReached {
		if !reached[id] {
			t.Fatalf("changed=%v did not reach %s; reached=%v", changed, id, reached)
		}
	}
	for _, id := range wantExcluded {
		if reached[id] {
			t.Fatalf("changed=%v unexpectedly reached %s; reached=%v", changed, id, reached)
		}
	}
}

func testGoTestVisibilityAllEdgeKinds(t *testing.T) {
	g := mustAssemble(t, nil, nil, langOutput{
		Decls: []Decl{
			{ID: "a#init:a_test", File: "a", Language: "go", Kind: DeclInit, Name: "a_test"},
			{ID: "b#init:b_test", File: "b", Language: "go", Kind: DeclInit, Name: "b_test"},
			{ID: ".#init:root_test", File: ".", Language: "go", Kind: DeclInit, Name: "root_test"},
			{ID: "a/a.go#func:ProdUnresolved", File: "a/a.go", Language: "go", Kind: DeclFunc, Name: "ProdUnresolved", BodyHash: "h1"},
			{ID: "a/a.go#func:ProdDeclared", File: "a/a.go", Language: "go", Kind: DeclFunc, Name: "ProdDeclared", BodyHash: "h1d"},
			{ID: "a/a.go#func:ProdMinimal", File: "a/a.go", Language: "go", Kind: DeclFunc, Name: "ProdMinimal", BodyHash: "h1m"},
			{ID: "a/a_test.go#func:SharedName", File: "a/a_test.go", Language: "go", Kind: DeclFunc, Name: "SharedName", BodyHash: "h2"},
			{ID: "b/b_test.go#test:TestB", File: "b/b_test.go", Language: "go", Kind: DeclTest, Name: "TestB", BodyHash: "h3", Runner: "go", TestCase: "TestB"},
			{ID: "b/b_test.go#test:TestBDeclared", File: "b/b_test.go", Language: "go", Kind: DeclTest, Name: "TestBDeclared", BodyHash: "h3d", Runner: "go", TestCase: "TestBDeclared"},
			{ID: "b/b_test.go#test:TestBMinimal", File: "b/b_test.go", Language: "go", Kind: DeclTest, Name: "TestBMinimal", BodyHash: "h3m", Runner: "go", TestCase: "TestBMinimal"},
			{ID: "root.go#func:RootProd", File: "root.go", Language: "go", Kind: DeclFunc, Name: "RootProd", BodyHash: "h4"},
			{ID: "root_test.go#func:RootFake", File: "root_test.go", Language: "go", Kind: DeclFunc, Name: "RootFake", BodyHash: "h5"},
			{ID: "web/a.ts#func:callGo", File: "web/a.ts", Language: "ts", Kind: DeclFunc, Name: "callGo", BodyHash: "h6"},
		},
		Edges: []Edge{
			{From: "b/b_test.go#test:TestB", To: "a/a_test.go#func:SharedName", Kind: EdgeResolved},
			{From: "b#init:b_test", To: "a#init:a_test", Kind: EdgeResolved},
			{From: "a/a.go#func:ProdUnresolved", To: "a#init:a_test", Kind: EdgeResolved},
			{From: "root.go#func:RootProd", To: "root_test.go#func:RootFake", Kind: EdgeResolved},
			{From: "web/a.ts#func:callGo", To: "a/a_test.go#func:SharedName", Kind: EdgeDynamicDeclared},
		},
		Unresolved: []UnresolvedSite{
			{Site: "a/a.go:10", From: "a/a.go#func:ProdUnresolved", Language: "go", Name: "SharedName"},
			{Site: "b/b_test.go:10", From: "b/b_test.go#test:TestB", Language: "go", Name: "SharedName"},
		},
		DynamicSites: []dynamicSite{
			{From: "a/a.go#func:ProdDeclared", Site: "a/a.go:20", Declared: []string{"a/a_test.go#func:SharedName"}},
			{From: "b/b_test.go#test:TestBDeclared", Site: "b/b_test.go:20", Declared: []string{"a/a_test.go#func:SharedName"}},
			{From: "a/a.go#func:ProdMinimal", Site: "a/a.go:30", Fallbacks: []DeclID{"a/a_test.go#func:SharedName"}, FallbacksResolved: true},
			{From: "b/b_test.go#test:TestBMinimal", Site: "b/b_test.go:30", Fallbacks: []DeclID{"a/a_test.go#func:SharedName"}, FallbacksResolved: true},
		},
	})

	assertGoTestContextInvariant(t, g)
	assertHasEdge(t, g, "a#init:a_test", "a/a_test.go#func:SharedName", EdgeUnresolvedSameName)
	assertHasEdge(t, g, "a#init:a_test", "a/a_test.go#func:SharedName", EdgeDynamicDeclared)
	assertHasEdge(t, g, "a#init:a_test", "a/a_test.go#func:SharedName", EdgeDynamicMinimal)
	assertHasEdge(t, g, ".#init:root_test", "root_test.go#func:RootFake", EdgeResolved)

	for _, from := range []DeclID{
		"a/a.go#func:ProdUnresolved",
		"a/a.go#func:ProdDeclared",
		"a/a.go#func:ProdMinimal",
		"b/b_test.go#test:TestB",
		"b/b_test.go#test:TestBDeclared",
		"b/b_test.go#test:TestBMinimal",
		"web/a.ts#func:callGo",
	} {
		assertNoEdge(t, g, from, "a/a_test.go#func:SharedName")
	}
	assertNoEdge(t, g, "a/a.go#func:ProdUnresolved", "a#init:a_test")
	assertNoEdge(t, g, "a#init:a_test", "a#init:a_test")
	assertNoEdge(t, g, "b#init:b_test", "a#init:a_test")
	assertNoEdge(t, g, "root.go#func:RootProd", "root_test.go#func:RootFake")
}

func assertGoTestContextInvariant(t *testing.T, g *Graph) {
	t.Helper()
	testCtxDir := func(d Decl) (string, bool) {
		if d.Language != "go" {
			return "", false
		}
		if strings.HasSuffix(d.File, "_test.go") {
			return path.Dir(d.File), true
		}
		if d.Kind == DeclInit && d.File != "" && !strings.HasSuffix(d.File, ".go") && strings.HasSuffix(d.Name, "_test") {
			return d.File, true
		}
		return "", false
	}
	for _, edges := range g.Forward {
		for _, e := range edges {
			toDecl, okTo := g.Decls[e.To]
			fromDecl, okFrom := g.Decls[e.From]
			if !okFrom || !okTo {
				t.Fatalf("edge references missing decl: %+v", e)
			}
			toDir, toInTest := testCtxDir(toDecl)
			if !toInTest {
				continue
			}
			fromDir, fromInTest := testCtxDir(fromDecl)
			if !fromInTest || fromDir != toDir {
				t.Fatalf("R1 violation: edge %+v targets Go test context %q from %+v", e, toDir, fromDecl)
			}
		}
	}
}

func assertHasAnyEdge(t *testing.T, g *Graph, from, to DeclID) {
	t.Helper()
	for _, e := range g.Forward[from] {
		if e.To == to {
			return
		}
	}
	t.Fatalf("missing edge %s -> %s; forward=%+v", from, to, g.Forward[from])
}

func replaceGoFixture(t *testing.T, src, oldStr, newStr string) string {
	t.Helper()
	out := strings.Replace(src, oldStr, newStr, 1)
	if out == src {
		t.Fatalf("fixture replacement %q not found", oldStr)
	}
	return out
}
