package codegraph

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAnalyzeGo(t *testing.T) {
	t.Run("cross_package_aliases_and_consumer_interfaces", testGoAliasesAndInterfaces)
	t.Run("package_init_and_testmain_reachability", testGoInitAndTestMain)
	t.Run("struct_tags_vs_pure_interface_and_comment_invariance", testGoBodyHashRules)
	t.Run("context_canceled", testGoCanceledContext)
}

func aliasesAndInterfacesFixture() map[string]string {
	return map[string]string{
		"go.mod":        "module example.com/demo\n\ngo 1.26\n",
		"model/item.go": "package model\n\ntype Item struct { ID string `json:\"id\"` }\n\nfunc MakeItem(id string) Item { return Item{ID: id} }\n",
		"consumer/use.go": `package consumer

import (
	"context"
	m "example.com/demo/model"
)

type Store interface {
	Save(ctx context.Context, key string, item m.Item) (int, error)
	Ping() error
}

type MinimalStore interface { Save(context.Context, string, m.Item) (int, error) }
type localOnly interface { secret() error }
type LocalImpl struct{}

func (*LocalImpl) secret() error { return nil }

func UseStore(ctx context.Context, s Store) (int, error) {
	it := m.MakeItem("k1")
	return s.Save(ctx, "k1", it)
}

func UseMinimal(ctx context.Context, s MinimalStore) (int, error) {
	return s.Save(ctx, "k2", m.Item{ID: "k2"})
}

func UseLocal(l localOnly) error { return l.secret() }
`,
		"impl/mem.go": `package impl

import (
	"context"
	"example.com/demo/model"
)

type MemStore struct{}

func (s *MemStore) Save(c context.Context, k string, val model.Item) (n int, err error) {
	return len(k) + len(val.ID), nil
}
func (s *MemStore) Ping() error   { return nil }
func (s *MemStore) secret() error { return nil }
`,
		"badimpl/bad.go": `package badimpl

import (
	"context"
	"example.com/demo/model"
)

type WrongSig struct{}
func (w *WrongSig) Save(ctx context.Context, key int, item model.Item) (int, error) { return key, nil }
func (w *WrongSig) Ping() error                                                     { return nil }

type PartialStore struct{}
func (p *PartialStore) Save(ctx context.Context, key string, item model.Item) (int, error) { return 1, nil }
`,
		"consumer/use_test.go": `package consumer_test

import (
	"context"
	"testing"
	c "example.com/demo/consumer"
	"example.com/demo/impl"
)

func TestStoreFlow(t *testing.T) { _, _ = c.UseStore(context.Background(), &impl.MemStore{}) }
func Testhelper(t *testing.T)    {}
func FuzzStore(f *testing.F)     { _ = f }
func ExampleStoreFlow()          {}
`,
	}
}

func testGoAliasesAndInterfaces(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, aliasesAndInterfacesFixture())
	g := buildGoOnlyGraph(t, root, "", nil)

	assertHasEdge(t, g, "consumer/use.go#func:UseStore", "model/item.go#func:MakeItem", EdgeResolved)
	assertHasEdge(t, g, "consumer/use_test.go#test:TestStoreFlow", "consumer/use.go#func:UseStore", EdgeResolved)

	// Consumer Store -> impl.MemStore.Save (different param names match); WrongSig and PartialStore excluded.
	assertHasEdge(t, g, "consumer/use.go#func:UseStore", "impl/mem.go#method:MemStore.Save", EdgeResolved)
	assertNoEdge(t, g, "consumer/use.go#func:UseStore", "badimpl/bad.go#method:WrongSig.Save")
	assertNoEdge(t, g, "consumer/use.go#func:UseStore", "badimpl/bad.go#method:PartialStore.Save")

	// MinimalStore (unnamed params) matches MemStore and PartialStore, excludes WrongSig.
	assertHasEdge(t, g, "consumer/use.go#func:UseMinimal", "impl/mem.go#method:MemStore.Save", EdgeResolved)
	assertHasEdge(t, g, "consumer/use.go#func:UseMinimal", "badimpl/bad.go#method:PartialStore.Save", EdgeResolved)
	assertNoEdge(t, g, "consumer/use.go#func:UseMinimal", "badimpl/bad.go#method:WrongSig.Save")

	// Unexported interface method matches same-package LocalImpl only, never cross-package MemStore.
	assertHasEdge(t, g, "consumer/use.go#func:UseLocal", "consumer/use.go#method:LocalImpl.secret", EdgeResolved)
	assertNoEdge(t, g, "consumer/use.go#func:UseLocal", "impl/mem.go#method:MemStore.secret")

	for _, name := range []string{"TestStoreFlow", "FuzzStore", "ExampleStoreFlow"} {
		id := DeclID("consumer/use_test.go#test:" + name)
		d, ok := g.Decls[id]
		if !ok || d.Kind != DeclTest || d.Runner != "go" || d.TestCase != name {
			t.Fatalf("decl %s = %+v, want DeclTest runner=go", id, d)
		}
	}
	if d, ok := g.Decls["consumer/use_test.go#func:Testhelper"]; !ok || d.Kind != DeclFunc {
		t.Fatalf("lowercase Testhelper = %+v, want DeclFunc", d)
	}
}

func initAndTestMainFixture() map[string]string {
	return map[string]string{
		"go.mod": "module example.com/initdemo\n\ngo 1.26\n",
		"sub/init.go": `package sub

var Ready bool

func init() { Ready = true }
func Ping() bool { return Ready }
`,
		"app/app.go": `package app

import _ "example.com/initdemo/sub"

func Work() int { return 1 }
`,
		"app/app_test.go": `package app

import "testing"

func TestMain(m *testing.M)       { _ = m.Run() }
func TestInternalApp(t *testing.T) { _ = Work() }
`,
		"app/ext_test.go": `package app_test

import (
	"testing"
	"example.com/initdemo/app"
)

func TestExternalApp(t *testing.T) { _ = app.Work() }
`,
		"other/other_test.go": `package other

import "testing"

func TestUnrelated(t *testing.T) {}
`,
	}
}

func testGoInitAndTestMain(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, initAndTestMainFixture())
	baseGraph := buildGoOnlyGraph(t, root, "", nil)

	if d, ok := baseGraph.Decls["app/app_test.go#func:TestMain"]; !ok || d.Kind != DeclFunc {
		t.Fatalf("TestMain decl = %+v, want DeclFunc", d)
	}
	assertHasEdge(t, baseGraph, "app/app_test.go#test:TestInternalApp", "app/app_test.go#func:TestMain", EdgeResolved)
	assertHasEdge(t, baseGraph, "app/ext_test.go#test:TestExternalApp", "app/app_test.go#func:TestMain", EdgeResolved)
	assertNoEdge(t, baseGraph, "other/other_test.go#test:TestUnrelated", "app/app_test.go#func:TestMain")

	// 1) Modify sub/init.go func init() -> reaches both internal and external tests in importing app/, not other/.
	writeFixtureFiles(t, root, map[string]string{
		"sub/init.go": "package sub\n\nvar Ready bool\n\nfunc init() { Ready = false }\nfunc Ping() bool { return Ready }\n",
	})
	initCand := buildGoOnlyGraph(t, root, "", nil)
	changedInit := ChangedDecls(baseGraph, initCand, []string{"sub/init.go"})
	if !slices.Contains(changedInit, "sub/init.go#init:init") {
		t.Fatalf("changedInit = %v, want sub/init.go#init:init", changedInit)
	}
	reachedInit := Reachable(initCand, changedInit)
	if !reachedInit["app/app_test.go#test:TestInternalApp"] || !reachedInit["app/ext_test.go#test:TestExternalApp"] {
		t.Fatalf("init change did not reach importing tests: %v", reachedInit)
	}
	if reachedInit["other/other_test.go#test:TestUnrelated"] {
		t.Fatalf("init change unexpectedly reached unrelated test: %v", reachedInit)
	}

	// 2) Modify TestMain -> reaches same-package tests only.
	writeFixtureFiles(t, root, map[string]string{
		"app/app_test.go": "package app\n\nimport \"testing\"\n\nfunc TestMain(m *testing.M) { code := m.Run(); _ = code }\nfunc TestInternalApp(t *testing.T) { _ = Work() }\n",
	})
	mainCand := buildGoOnlyGraph(t, root, "", nil)
	changedMain := ChangedDecls(initCand, mainCand, []string{"app/app_test.go"})
	if !slices.Contains(changedMain, "app/app_test.go#func:TestMain") {
		t.Fatalf("changedMain = %v, want app/app_test.go#func:TestMain", changedMain)
	}
	reachedMain := Reachable(mainCand, changedMain)
	if !reachedMain["app/app_test.go#test:TestInternalApp"] || !reachedMain["app/ext_test.go#test:TestExternalApp"] {
		t.Fatalf("TestMain change did not reach package tests: %v", reachedMain)
	}
	if reachedMain["other/other_test.go#test:TestUnrelated"] {
		t.Fatalf("TestMain change reached unrelated test")
	}
}

func bodyHashFixtureFiles(userSrc string) map[string]string {
	return map[string]string{
		"go.mod":         "module example.com/hashdemo\n\ngo 1.26\n",
		"schema/user.go": userSrc,
		"schema/user_test.go": `package schema

import "testing"

func TestFormatUser(t *testing.T) { _ = FormatUser(User{Name: "a"}) }
`,
	}
}

func testGoBodyHashRules(t *testing.T) {
	root := t.TempDir()
	baseSrc := "package schema\n\ntype Runner interface {\n\tRun(id string) error\n}\n\ntype User struct {\n\tName string `json:\"name\"`\n}\n\nfunc FormatUser(u User) string { return u.Name }\n"
	writeFixtureFiles(t, root, bodyHashFixtureFiles(baseSrc))
	gBase := buildGoOnlyGraph(t, root, "", nil)

	if d := gBase.Decls["schema/user.go#type:Runner"]; d.BodyHash != "" || d.SigHash == "" {
		t.Fatalf("interface Runner = %+v, want empty BodyHash and non-empty SigHash", d)
	}
	if d := gBase.Decls["schema/user.go#type:User"]; d.BodyHash == "" {
		t.Fatalf("struct User BodyHash is empty")
	}

	// 1) Comment + whitespace edits only -> identical BodyHash, zero ChangedDecls.
	commentSrc := "// Package comment.\npackage schema\n\n// Runner doc.\ntype Runner interface {\n\t// method doc\n\tRun(id string) error\n}\n\n/* User comment */\ntype User struct {\n\t// field doc\n\tName   string   `json:\"name\"` // inline\n}\n\n// FormatUser doc.\nfunc FormatUser(u User) string {\n\n\t// body comment\n\treturn   u.Name /* trailing */\n}\n"
	writeFixtureFiles(t, root, map[string]string{"schema/user.go": commentSrc})
	gComments := buildGoOnlyGraph(t, root, "", nil)
	if changed := ChangedDecls(gBase, gComments, []string{"schema/user.go"}); len(changed) != 0 {
		t.Fatalf("comment/whitespace edit changed decls: %v", changed)
	}

	// 2) Pure interface edit -> BodyHash remains "" -> excluded from ChangedDecls, SigHash changes.
	ifaceSrc := "package schema\n\ntype Runner interface {\n\tRun(id string) error\n\tStop() error\n}\n\ntype User struct {\n\tName string `json:\"name\"`\n}\n\nfunc FormatUser(u User) string { return u.Name }\n"
	writeFixtureFiles(t, root, map[string]string{"schema/user.go": ifaceSrc})
	gIface := buildGoOnlyGraph(t, root, "", nil)
	if changed := ChangedDecls(gBase, gIface, []string{"schema/user.go"}); len(changed) != 0 {
		t.Fatalf("pure interface edit unexpectedly changed decls: %v", changed)
	}
	if gBase.Decls["schema/user.go#type:Runner"].SigHash == gIface.Decls["schema/user.go#type:Runner"].SigHash {
		t.Fatalf("interface SigHash did not change on method addition")
	}

	// 3) Struct tag edit -> changes BodyHash and reaches TestFormatUser.
	tagSrc := "package schema\n\ntype Runner interface {\n\tRun(id string) error\n}\n\ntype User struct {\n\tName string `json:\"full_name\"`\n}\n\nfunc FormatUser(u User) string { return u.Name }\n"
	writeFixtureFiles(t, root, map[string]string{"schema/user.go": tagSrc})
	gTag := buildGoOnlyGraph(t, root, "", nil)
	changedTag := ChangedDecls(gBase, gTag, []string{"schema/user.go"})
	if !slices.Equal(changedTag, []DeclID{"schema/user.go#type:User"}) {
		t.Fatalf("struct tag edit changed = %v, want [schema/user.go#type:User]", changedTag)
	}
	if reached := Reachable(gTag, changedTag); !reached["schema/user_test.go#test:TestFormatUser"] {
		t.Fatalf("struct tag edit did not reach TestFormatUser: %v", reached)
	}
}

func testGoCanceledContext(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod":  "module example.com/cancel\n\ngo 1.26\n",
		"main.go": "package main\nfunc main() {}\n",
	})
	goFiles, _, _, _, err := discoverFiles(root, SourceSpec{})
	if err != nil {
		t.Fatalf("discoverFiles: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := analyzeGo(ctx, root, goFiles, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("analyzeGo(canceled) err = %v, want context.Canceled", err)
	}
}

func writeFixtureFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0600); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
}

func buildGoOnlyGraph(t *testing.T, root, cacheDir string, resolver UnresolvedResolver) *Graph {
	t.Helper()
	goFiles, _, _, jsonFiles, err := discoverFiles(root, SourceSpec{})
	if err != nil {
		t.Fatalf("discoverFiles: %v", err)
	}
	var cache *diskCache
	if cacheDir != "" {
		cache = newDiskCache(cacheDir)
	}
	out, err := analyzeGo(context.Background(), root, goFiles, cache)
	if err != nil {
		t.Fatalf("analyzeGo: %v", err)
	}
	jsonKeys := make(map[string]map[string]string, len(jsonFiles))
	for _, jf := range jsonFiles {
		if keys := parseJSONKeys(jf.Bytes); len(keys) > 0 {
			jsonKeys[jf.RelPath] = keys
		}
	}
	g, err := assembleGraph(context.Background(), len(goFiles)+len(jsonFiles), jsonKeys, 0, resolver, out)
	if err != nil {
		t.Fatalf("assembleGraph: %v", err)
	}
	return g
}

func assertHasEdge(t *testing.T, g *Graph, from, to DeclID, kind EdgeKind) {
	t.Helper()
	for _, e := range g.Forward[from] {
		if e.To == to && e.Kind == kind {
			return
		}
	}
	t.Fatalf("missing edge %s -[%s]-> %s; forward=%+v", from, kind, to, g.Forward[from])
}

func assertNoEdge(t *testing.T, g *Graph, from, to DeclID) {
	t.Helper()
	for _, e := range g.Forward[from] {
		if e.To == to {
			t.Fatalf("unexpected edge %s -[%s]-> %s", from, e.Kind, to)
		}
	}
}
