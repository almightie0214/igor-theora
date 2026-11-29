package codegraph

import (
	"path"
	"strings"
)

func (b *graphBuilder) indexGoTestHub(d Decl) {
	if !isGoTestHub(d) {
		return
	}
	if prev, exists := b.goTestHubs[d.File]; !exists || d.ID < prev {
		b.goTestHubs[d.File] = d.ID
	}
}

func (b *graphBuilder) normalizeEdgeForVisibility(e Edge) (Edge, bool) {
	if e.From == "" || e.To == "" || e.From == e.To {
		return Edge{}, false
	}
	fromDecl, okFrom := b.graph.Decls[e.From]
	toDecl, okTo := b.graph.Decls[e.To]
	if !okFrom || !okTo {
		return Edge{}, false
	}
	return b.applyGoTestVisibility(fromDecl, toDecl, e)
}

func (b *graphBuilder) applyGoTestVisibility(fromDecl, toDecl Decl, e Edge) (Edge, bool) {
	toDir, toInTest := goTestContextDir(toDecl)
	if !toInTest {
		return e, true
	}
	if fromDecl.Language != "go" {
		return Edge{}, false
	}
	if fromDir, fromInTest := goTestContextDir(fromDecl); fromInTest {
		return e, fromDir == toDir
	}
	hubID := b.goTestHubs[toDir]
	if hubID == "" || hubID == e.To {
		return Edge{}, false
	}
	e.From = hubID
	return e, true
}

func isGoTestHub(d Decl) bool {
	return d.Language == "go" && d.Kind == DeclInit && d.File != "" && !strings.HasSuffix(d.File, ".go") && strings.HasSuffix(d.Name, "_test")
}

func goTestContextDir(d Decl) (string, bool) {
	if d.Language != "go" {
		return "", false
	}
	if strings.HasSuffix(d.File, "_test.go") {
		return path.Dir(d.File), true
	}
	if isGoTestHub(d) {
		return d.File, true
	}
	return "", false
}
