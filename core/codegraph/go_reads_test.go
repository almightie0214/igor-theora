package codegraph

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

func TestGoFileReadsStayInFile(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "codegraph-cache")
	writeFixtureFiles(t, root, goFileReadsFixture())

	g1, err := Build(context.Background(), root, cacheDir, SourceSpec{}, BuildOptions{})
	if err != nil {
		t.Fatalf("cold Build: %v", err)
	}
	if g1.Stats.CacheHits != 0 {
		t.Fatalf("cold CacheHits = %d, want 0", g1.Stats.CacheHits)
	}
	assertGoFileReadsGraph(t, "cold", g1)

	g2, err := Build(context.Background(), root, cacheDir, SourceSpec{}, BuildOptions{})
	if err != nil {
		t.Fatalf("warm Build: %v", err)
	}
	if g2.Stats.CacheHits != 5 {
		t.Fatalf("warm CacheHits = %d, want 5", g2.Stats.CacheHits)
	}
	assertGoFileReadsGraph(t, "warm", g2)
}

func goFileReadsFixture() map[string]string {
	return map[string]string{
		"go.mod": "module example.com/readsdemo\n\ngo 1.26\n",
		"p/helper_test.go": `//theora:reads data/x.txt
package p

import "os"

var initSide = os.Getenv("Y")
var _ = os.Getenv("Z")

func init() { _ = os.Getenv("X") }

func helperX() string { return os.Getenv("X") }
`,
		"p/uses_test.go": `package p

import "testing"

func TestUses(t *testing.T)  { _ = helperX() }
func TestOther(t *testing.T) {}
`,
		"p/y_test.go": `//theora:reads data/y.txt
package p

import "testing"

func helperY() string { return "y" }

func TestInFile(t *testing.T) {}
`,
		"p/calls_y_test.go": `package p

import "testing"

func TestCallsY(t *testing.T) { _ = helperY() }
`,
		"p/init_direct_test.go": `package p

//theora:reads data/init_direct.txt
func init() {}
`,
		"data/x.txt":           "x",
		"data/y.txt":           "y",
		"data/init_direct.txt": "init",
	}
}

func assertGoFileReadsGraph(t *testing.T, label string, g *Graph) {
	t.Helper()
	assertGoFileReadsX(t, label, g)
	assertGoFileReadsY(t, label, g)
	assertGoDirectInitReads(t, label, g)
}

func assertGoFileReadsX(t *testing.T, label string, g *Graph) {
	t.Helper()
	excluded := []DeclID{
		"p/helper_test.go#init:file",
		"p/helper_test.go#init:init",
		"p/helper_test.go#var:initSide",
		"p/helper_test.go#init:var.1",
	}
	for _, id := range excluded {
		if _, ok := g.Decls[id]; !ok {
			t.Fatalf("%s: expected init-effect decl %s to exist", label, id)
		}
	}
	changedX := ChangedDecls(g, g, []string{"data/x.txt"})
	for _, id := range excluded {
		if slices.Contains(changedX, id) {
			t.Fatalf("%s: data/x.txt ChangedDecls unexpectedly contains %s: %v", label, id, changedX)
		}
	}
	if !slices.Equal(changedX, []DeclID{"p/helper_test.go#func:helperX"}) {
		t.Fatalf("%s: data/x.txt ChangedDecls = %v, want [p/helper_test.go#func:helperX]", label, changedX)
	}
	rx := Reachable(g, changedX)
	if !rx["p/uses_test.go#test:TestUses"] {
		t.Fatalf("%s: data/x.txt did not reach TestUses: %v", label, rx)
	}
	for _, unwanted := range []DeclID{"p/uses_test.go#test:TestOther", "p/y_test.go#test:TestInFile", "p/calls_y_test.go#test:TestCallsY"} {
		if rx[unwanted] {
			t.Fatalf("%s: data/x.txt unexpectedly reached %s: %v", label, unwanted, rx)
		}
	}
}

func assertGoFileReadsY(t *testing.T, label string, g *Graph) {
	t.Helper()
	if _, ok := g.Decls["p/y_test.go#init:file"]; !ok {
		t.Fatalf("%s: expected p/y_test.go#init:file to exist", label)
	}
	changedY := ChangedDecls(g, g, []string{"data/y.txt"})
	if slices.Contains(changedY, "p/y_test.go#init:file") {
		t.Fatalf("%s: data/y.txt ChangedDecls unexpectedly contains #init:file: %v", label, changedY)
	}
	wantY := []DeclID{"p/y_test.go#func:helperY", "p/y_test.go#test:TestInFile"}
	if !slices.Equal(changedY, wantY) {
		t.Fatalf("%s: data/y.txt ChangedDecls = %v, want %v", label, changedY, wantY)
	}
	ry := Reachable(g, changedY)
	for _, want := range []DeclID{"p/y_test.go#test:TestInFile", "p/calls_y_test.go#test:TestCallsY"} {
		if !ry[want] {
			t.Fatalf("%s: data/y.txt did not reach %s: %v", label, want, ry)
		}
	}
	for _, unwanted := range []DeclID{"p/uses_test.go#test:TestUses", "p/uses_test.go#test:TestOther"} {
		if ry[unwanted] {
			t.Fatalf("%s: data/y.txt unexpectedly reached %s: %v", label, unwanted, ry)
		}
	}
}

func assertGoDirectInitReads(t *testing.T, label string, g *Graph) {
	t.Helper()
	changedInit := ChangedDecls(g, g, []string{"data/init_direct.txt"})
	if !slices.Equal(changedInit, []DeclID{"p/init_direct_test.go#init:init"}) {
		t.Fatalf("%s: data/init_direct.txt ChangedDecls = %v, want [p/init_direct_test.go#init:init]", label, changedInit)
	}
	ri := Reachable(g, changedInit)
	for _, want := range []DeclID{
		"p/uses_test.go#test:TestUses",
		"p/uses_test.go#test:TestOther",
		"p/y_test.go#test:TestInFile",
		"p/calls_y_test.go#test:TestCallsY",
	} {
		if !ri[want] {
			t.Fatalf("%s: direct init //theora:reads did not reach %s: %v", label, want, ri)
		}
	}
}
