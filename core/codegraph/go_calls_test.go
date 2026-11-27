package codegraph

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestAnalyzeGoCacheAndInterfaces(t *testing.T) {
	t.Run("partial_cache_hit_lazy_load_and_reverse_impl_update", testGoPartialCacheAndInterfaces)
	t.Run("generic_concrete_instance_interface_matching_and_cache", testGoGenericInterfaceMatchingAndCache)
	t.Run("generic_multi_return_ctor_interface_matching_and_cache", testGoGenericMultiReturnCtorAndCache)
	t.Run("corrupted_cache_recovery", testGoCorruptedCacheRecovery)
	t.Run("embed_reads_and_string_refs", testGoEmbedReadsAndStringRefs)
	t.Run("embed_all_prefix_body_hash", testGoEmbedAllPrefixBodyHash)
	t.Run("reflect_method_by_name_declared_minimal_and_const", testGoReflectMethodByName)
	t.Run("reflect_reassignment_const_and_dynamic", testGoReflectReassignment)
	t.Run("external_third_party_stub_and_unresolved_sites", testGoExternalStubAndUnresolved)
	t.Run("syntax_error_file_isolation", testGoSyntaxErrorIsolation)
}

func partialCacheFixture() map[string]string {
	return map[string]string{
		"go.mod": "module example.com/cachedemo\n\ngo 1.26\n",
		"dep/dep.go": `package dep

type Item struct {
	Code string
}

func Helper() Item { return Item{Code: "ok"} }
`,
		"dep/dep_test.go": `package dep

import "testing"

func TestDepHelper(t *testing.T) { _ = Helper() }
`,
		"impl/impl.go": `package impl

import "example.com/cachedemo/dep"

type MemImpl struct{}

func (m *MemImpl) Process(it dep.Item) error { return nil }
`,
		"consumer/consumer.go": `package consumer

import "example.com/cachedemo/dep"

type Processor interface {
	Process(item dep.Item) error
}

func Run(p Processor) error {
	it := dep.Helper()
	return p.Process(it)
}
`,
	}
}

func testGoPartialCacheAndInterfaces(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "codegraph-cache")
	writeFixtureFiles(t, root, partialCacheFixture())

	g1 := buildGoOnlyGraph(t, root, cacheDir, nil)
	if g1.Stats.CacheHits != 0 {
		t.Fatalf("cold CacheHits = %d, want 0", g1.Stats.CacheHits)
	}
	assertHasEdge(t, g1, "consumer/consumer.go#func:Run", "dep/dep.go#func:Helper", EdgeResolved)
	assertHasEdge(t, g1, "consumer/consumer.go#func:Run", "impl/impl.go#method:MemImpl.Process", EdgeResolved)

	// Warm build after mtime change only: all 4 Go files hit cache (mtime ignored).
	past := time.Unix(1_700_000_000, 0)
	for _, rel := range []string{"dep/dep.go", "dep/dep_test.go", "impl/impl.go", "consumer/consumer.go"} {
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(rel)), past, past); err != nil {
			t.Fatalf("chtimes %s: %v", rel, err)
		}
	}
	if gWarm := buildGoOnlyGraph(t, root, cacheDir, nil); gWarm.Stats.CacheHits != 4 {
		t.Fatalf("warm CacheHits = %d, want 4", gWarm.Stats.CacheHits)
	}

	// Partial hit #1: dep (2 files) & impl (1 file) hit cache, only consumer (1 file) misses.
	// Lazy non-test *types.Package loading of dep must still resolve dep.Helper, dep.Item, and cached impl.MemImpl.Process.
	writeFixtureFiles(t, root, map[string]string{
		"consumer/consumer.go": "package consumer\n\nimport \"example.com/cachedemo/dep\"\n\ntype Processor interface { Process(item dep.Item) error }\n\nfunc Run(p Processor) error {\n\tit := dep.Helper()\n\t_ = it.Code\n\treturn p.Process(it)\n}\n",
	})
	gPartial1 := buildGoOnlyGraph(t, root, cacheDir, nil)
	if gPartial1.Stats.CacheHits != 3 {
		t.Fatalf("partial hit #1 CacheHits = %d, want 3 (dep=2 + impl=1)", gPartial1.Stats.CacheHits)
	}
	assertHasEdge(t, gPartial1, "consumer/consumer.go#func:Run", "dep/dep.go#func:Helper", EdgeResolved)
	assertHasEdge(t, gPartial1, "consumer/consumer.go#func:Run", "dep/dep.go#type:Item", EdgeResolved)
	assertHasEdge(t, gPartial1, "consumer/consumer.go#func:Run", "impl/impl.go#method:MemImpl.Process", EdgeResolved)

	// Partial hit #2: consumer (1 file) & dep (2 files) hit cache, only impl (1 file) is modified.
	// Cached consumer IfaceCalls must match both MemImpl and newly added ExtraImpl.
	writeFixtureFiles(t, root, map[string]string{
		"impl/impl.go": "package impl\n\nimport \"example.com/cachedemo/dep\"\n\ntype MemImpl struct{}\nfunc (m *MemImpl) Process(it dep.Item) error { return nil }\n\ntype ExtraImpl struct{}\nfunc (e *ExtraImpl) Process(v dep.Item) error { return nil }\n",
	})
	gPartial2 := buildGoOnlyGraph(t, root, cacheDir, nil)
	if gPartial2.Stats.CacheHits != 3 {
		t.Fatalf("partial hit #2 CacheHits = %d, want 3 (dep=2 + consumer=1)", gPartial2.Stats.CacheHits)
	}
	assertHasEdge(t, gPartial2, "consumer/consumer.go#func:Run", "impl/impl.go#method:MemImpl.Process", EdgeResolved)
	assertHasEdge(t, gPartial2, "consumer/consumer.go#func:Run", "impl/impl.go#method:ExtraImpl.Process", EdgeResolved)
}

func testGoGenericInterfaceMatchingAndCache(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "generic-cache")
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/gendemo\n\ngo 1.26\n",
		"impl/box.go": `package impl

type Box[T any] struct { V T }
func (b Box[T]) Get() T { return b.V }

type StrOnly[T any] struct { V T }
func (s StrOnly[T]) Get() T { return s.V }
`,
		"wire/wire.go": `package wire

import "example.com/gendemo/impl"

func NewIntBox() impl.Box[int]       { return impl.Box[int]{V: 1} }
func NewStrOnly() impl.StrOnly[string] { return impl.StrOnly[string]{V: "x"} }
`,
		"consumer/use.go": `package consumer

type Getter interface { Get() int }
func Use(g Getter) int { return g.Get() }
`,
		"app/app_test.go": `package app

import (
	"testing"
	"example.com/gendemo/consumer"
	"example.com/gendemo/wire"
)

func TestUseBox(t *testing.T) {
	_ = consumer.Use(wire.NewIntBox())
	_ = wire.NewStrOnly().Get()
}
`,
	})
	g1 := buildGoOnlyGraph(t, root, cacheDir, nil)
	assertHasEdge(t, g1, "consumer/use.go#func:Use", "impl/box.go#method:Box.Get", EdgeResolved)
	assertNoEdge(t, g1, "consumer/use.go#func:Use", "impl/box.go#method:StrOnly.Get")

	// Partial hit #1: impl & wire hit cache (cached generic Box[int] summary), consumer & app miss.
	writeFixtureFiles(t, root, map[string]string{
		"consumer/use.go": "package consumer\n\ntype Getter interface { Get() int }\nfunc Use(g Getter) int { return g.Get() + 1 }\n",
	})
	g2 := buildGoOnlyGraph(t, root, cacheDir, nil)
	if g2.Stats.CacheHits != 2 {
		t.Fatalf("generic partial hit #1 CacheHits = %d, want 2 (impl + wire)", g2.Stats.CacheHits)
	}
	assertHasEdge(t, g2, "consumer/use.go#func:Use", "impl/box.go#method:Box.Get", EdgeResolved)

	// Partial hit #2: consumer hits cache, impl/box.go modified -> reaches Use & TestUseBox.
	writeFixtureFiles(t, root, map[string]string{
		"impl/box.go": "package impl\n\ntype Box[T any] struct { V T }\nfunc (b Box[T]) Get() T { v := b.V; return v }\n\ntype StrOnly[T any] struct { V T }\nfunc (s StrOnly[T]) Get() T { return s.V }\n",
	})
	g3 := buildGoOnlyGraph(t, root, cacheDir, nil)
	if g3.Stats.CacheHits != 1 {
		t.Fatalf("generic partial hit #2 CacheHits = %d, want 1 (consumer)", g3.Stats.CacheHits)
	}
	assertHasEdge(t, g3, "consumer/use.go#func:Use", "impl/box.go#method:Box.Get", EdgeResolved)
	if r := Reachable(g3, ChangedDecls(g2, g3, []string{"impl/box.go"})); !r["consumer/use.go#func:Use"] || !r["app/app_test.go#test:TestUseBox"] {
		t.Fatalf("generic Box.Get change did not reach Use/TestUseBox: %v", r)
	}
}

func testGoGenericMultiReturnCtorAndCache(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "generic-ctor-cache")
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/genctor\n\ngo 1.26\n",
		"impl/box.go": `package impl

type Box[T any] struct { V T }
func (b Box[T]) Get() T { return b.V }
func New[T any]() (Box[T], error) { return Box[T]{}, nil }

type Other[T any] struct { V T }
func (o Other[T]) Get() T { return o.V }
func NewOther[T any]() (Other[T], error) { return Other[T]{}, nil }
`,
		"wire/wire.go": `package wire

import "example.com/genctor/impl"

func Warm() {
	_, _ = impl.New[int]()
	_, _ = impl.NewOther[string]()
}
`,
		"consumer/use.go": `package consumer

type Getter interface { Get() int }
func Use(g Getter, err error) int { return g.Get() }
`,
		"app/app_test.go": `package app

import (
	"testing"
	"example.com/genctor/consumer"
	"example.com/genctor/impl"
)

func TestMultiReturnCtor(t *testing.T) { _ = consumer.Use(impl.New[int]()) }
`,
	})

	// 1) Cold build without any explicit Box[int] type expression anywhere: Use -> Box.Get must resolve, Other[string] excluded.
	g1 := buildGoOnlyGraph(t, root, cacheDir, nil)
	assertHasEdge(t, g1, "consumer/use.go#func:Use", "impl/box.go#method:Box.Get", EdgeResolved)
	assertNoEdge(t, g1, "consumer/use.go#func:Use", "impl/box.go#method:Other.Get")

	// 2) Partial cache hit #1: impl & wire hit cache (cached multi-return Box[int] summary), consumer modified.
	writeFixtureFiles(t, root, map[string]string{
		"consumer/use.go": "package consumer\n\ntype Getter interface { Get() int }\nfunc Use(g Getter, err error) int { return g.Get() + 1 }\n",
	})
	g2 := buildGoOnlyGraph(t, root, cacheDir, nil)
	if g2.Stats.CacheHits != 2 {
		t.Fatalf("generic ctor partial hit #1 CacheHits = %d, want 2 (impl + wire)", g2.Stats.CacheHits)
	}
	assertHasEdge(t, g2, "consumer/use.go#func:Use", "impl/box.go#method:Box.Get", EdgeResolved)

	// 3) Partial cache hit #2: consumer hits cache, impl/box.go modified -> Box.Get change reaches Use and TestMultiReturnCtor.
	writeFixtureFiles(t, root, map[string]string{
		"impl/box.go": "package impl\n\ntype Box[T any] struct { V T }\nfunc (b Box[T]) Get() T { v := b.V; return v }\nfunc New[T any]() (Box[T], error) { return Box[T]{}, nil }\n\ntype Other[T any] struct { V T }\nfunc (o Other[T]) Get() T { return o.V }\nfunc NewOther[T any]() (Other[T], error) { return Other[T]{}, nil }\n",
	})
	g3 := buildGoOnlyGraph(t, root, cacheDir, nil)
	if g3.Stats.CacheHits != 1 {
		t.Fatalf("generic ctor partial hit #2 CacheHits = %d, want 1 (consumer)", g3.Stats.CacheHits)
	}
	assertHasEdge(t, g3, "consumer/use.go#func:Use", "impl/box.go#method:Box.Get", EdgeResolved)
	if r := Reachable(g3, ChangedDecls(g2, g3, []string{"impl/box.go"})); !r["consumer/use.go#func:Use"] || !r["app/app_test.go#test:TestMultiReturnCtor"] {
		t.Fatalf("multi-return Box.Get change did not reach Use/TestMultiReturnCtor: %v", r)
	}
}

func testGoCorruptedCacheRecovery(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "corrupt-cache")
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/corrupt\n\ngo 1.26\n",
		"p/p.go": "package p\nfunc Hello() string { return \"hi\" }\n",
	})
	_ = buildGoOnlyGraph(t, root, cacheDir, nil)

	entries, err := os.ReadDir(filepath.Join(cacheDir, "go"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected cache files under go/, err=%v count=%d", err, len(entries))
	}
	for _, ent := range entries {
		if err := os.WriteFile(filepath.Join(cacheDir, "go", ent.Name()), []byte("{broken json"), 0600); err != nil {
			t.Fatalf("corrupt cache file: %v", err)
		}
	}
	gRecovered := buildGoOnlyGraph(t, root, cacheDir, nil)
	if gRecovered.Stats.CacheHits != 0 {
		t.Fatalf("corrupted cache should miss, got CacheHits=%d", gRecovered.Stats.CacheHits)
	}
	if _, ok := gRecovered.Decls["p/p.go#func:Hello"]; !ok {
		t.Fatalf("missing Hello decl after cache recovery")
	}
	gNext := buildGoOnlyGraph(t, root, cacheDir, nil)
	if gNext.Stats.CacheHits != 1 {
		t.Fatalf("repaired cache should hit on next run, got CacheHits=%d", gNext.Stats.CacheHits)
	}
}

func testGoEmbedReadsAndStringRefs(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/assets\n\ngo 1.26\n",
		"pkg/embed.go": `package pkg

import "embed"

//go:embed all:templates
var Templates embed.FS

//go:embed data/single.txt
var Single string

func ReadTemplates() embed.FS { return Templates }
func ReadSingle() string      { return Single }

func PrintUsage() string  { return "cli.usage" }
func PrintStatus() string { return "status" }
`,
		"pkg/templates/sub/a.html": "<h1>v1</h1>",
		"pkg/data/single.txt":      "one",
		"pkg/pkg_test.go": `//theora:reads fixtures/shared/**
package pkg

import "testing"

func TestReadsShared(t *testing.T) { _ = ReadTemplates() }

//theora:reads fixtures/only_b.txt
func TestReadsB(t *testing.T) { _ = ReadSingle() }
`,
		"fixtures/shared/a.txt": "shared",
		"fixtures/only_b.txt":   "b",
		"lang/cli.json":         `{"cli":{"usage":"v1"},"status":"ok"}`,
	})
	gBase := buildGoOnlyGraph(t, root, "", nil)

	// 1) //go:embed directory change -> Templates var -> TestReadsShared
	changedTpl := ChangedDecls(gBase, gBase, []string{"pkg/templates/sub/a.html"})
	if !slices.Equal(changedTpl, []DeclID{"pkg/embed.go#var:Templates"}) {
		t.Fatalf("embed dir changed = %v", changedTpl)
	}
	if r := Reachable(gBase, changedTpl); !r["pkg/pkg_test.go#test:TestReadsShared"] || r["pkg/pkg_test.go#test:TestReadsB"] {
		t.Fatalf("embed dir reachability = %v", r)
	}

	// 2) //go:embed single file change -> Single var -> TestReadsB
	changedSingle := ChangedDecls(gBase, gBase, []string{"pkg/data/single.txt"})
	if !slices.Equal(changedSingle, []DeclID{"pkg/embed.go#var:Single"}) {
		t.Fatalf("embed file changed = %v", changedSingle)
	}

	// 3) //theora:reads file-level vs per-test
	changedShared := ChangedDecls(gBase, gBase, []string{"fixtures/shared/a.txt"})
	if !slices.Contains(changedShared, "pkg/pkg_test.go#test:TestReadsShared") || !slices.Contains(changedShared, "pkg/pkg_test.go#test:TestReadsB") {
		t.Fatalf("file-level //theora:reads changed = %v", changedShared)
	}
	changedOnlyB := ChangedDecls(gBase, gBase, []string{"fixtures/only_b.txt"})
	if !slices.Equal(changedOnlyB, []DeclID{"pkg/pkg_test.go#test:TestReadsB"}) {
		t.Fatalf("per-test //theora:reads changed = %v, want only TestReadsB", changedOnlyB)
	}

	// 4) StringRefs + JSON key change -> only PrintUsage, not PrintStatus
	writeFixtureFiles(t, root, map[string]string{
		"lang/cli.json": `{"cli":{"usage":"v2"},"status":"ok"}`,
	})
	gCand := buildGoOnlyGraph(t, root, "", nil)
	changedJSON := ChangedDecls(gBase, gCand, []string{"lang/cli.json"})
	if !slices.Equal(changedJSON, []DeclID{"pkg/embed.go#func:PrintUsage"}) {
		t.Fatalf("JSON key changed = %v, want [pkg/embed.go#func:PrintUsage]", changedJSON)
	}

	// 5) Changing //go:embed target pattern updates var BodyHash and reaches TestReadsB.
	writeFixtureFiles(t, root, map[string]string{
		"pkg/data/other.txt": "two",
		"pkg/embed.go": `package pkg

import "embed"

//go:embed all:templates
var Templates embed.FS

//go:embed data/other.txt
var Single string

func ReadTemplates() embed.FS { return Templates }
func ReadSingle() string      { return Single }

func PrintUsage() string  { return "cli.usage" }
func PrintStatus() string { return "status" }
`,
	})
	gEmbed := buildGoOnlyGraph(t, root, "", nil)
	changedEmbed := ChangedDecls(gCand, gEmbed, []string{"pkg/embed.go"})
	if !slices.Equal(changedEmbed, []DeclID{"pkg/embed.go#var:Single"}) {
		t.Fatalf("embed directive edit changed = %v, want [pkg/embed.go#var:Single]", changedEmbed)
	}
	if r := Reachable(gEmbed, changedEmbed); !r["pkg/pkg_test.go#test:TestReadsB"] || r["pkg/pkg_test.go#test:TestReadsShared"] {
		t.Fatalf("embed directive edit reachability = %v", r)
	}
}

func testGoEmbedAllPrefixBodyHash(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod":               "module example.com/emball\n\ngo 1.26\n",
		"pkg/data/visible.txt": "v",
		"pkg/data/.hidden":     "h",
		"pkg/emb.go":           "package pkg\nimport \"embed\"\n//go:embed data\nvar Data embed.FS\nfunc Read() embed.FS { return Data }\n",
		"pkg/emb_test.go":      "package pkg\nimport \"testing\"\nfunc TestEmb(t *testing.T) { _ = Read() }\n",
		"other/other_test.go":  "package other\nimport \"testing\"\nfunc TestOther(t *testing.T) {}\n",
	})
	g1 := buildGoOnlyGraph(t, root, "", nil)
	writeFixtureFiles(t, root, map[string]string{
		"pkg/emb.go": "package pkg\nimport \"embed\"\n//go:embed all:data\nvar Data embed.FS\nfunc Read() embed.FS { return Data }\n",
	})
	g2 := buildGoOnlyGraph(t, root, "", nil)
	changed := ChangedDecls(g1, g2, []string{"pkg/emb.go"})
	if !slices.Equal(changed, []DeclID{"pkg/emb.go#var:Data"}) {
		t.Fatalf("all: prefix toggle changed = %v, want [pkg/emb.go#var:Data]", changed)
	}
	if r := Reachable(g2, changed); !r["pkg/emb_test.go#test:TestEmb"] || r["other/other_test.go#test:TestOther"] {
		t.Fatalf("all: prefix toggle reachability = %v", r)
	}
	writeFixtureFiles(t, root, map[string]string{
		"pkg/emb.go": "package pkg\nimport \"embed\"\n//go:embed   all:data\nvar Data embed.FS\nfunc Read() embed.FS { return Data }\n",
	})
	g3 := buildGoOnlyGraph(t, root, "", nil)
	if noop := ChangedDecls(g2, g3, []string{"pkg/emb.go"}); len(noop) != 0 {
		t.Fatalf("whitespace-only embed directive edit changed = %v, want empty", noop)
	}
}

func testGoReflectMethodByName(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/reflectdemo\n\ngo 1.26\n",
		"helper/helper.go": `package helper

func ExportedHelper() {}
func privateHelper()  {}
`,
		"other/other.go": `package other

func UnrelatedOther() {}
`,
		"dispatch/dispatch.go": `package dispatch

import (
	"reflect"
	"example.com/reflectdemo/helper"
)

type Worker struct{}

func (w *Worker) Execute() {}
func (w *Worker) Reset()   {}

func UnrelatedInPkg() { helper.ExportedHelper() }
func unexportedInPkg() {}

//theora:calls dispatch/dispatch.go#method:Worker.Execute
func DispatchDeclared(w *Worker, name string) {
	reflect.ValueOf(w).MethodByName(name).Call(nil)
}

func DispatchUndeclaredTyped(w *Worker, name string) {
	v := reflect.ValueOf(w)
	v.MethodByName(name).Call(nil)
}

func DispatchUndeclaredAny(target any, name string) {
	reflect.ValueOf(target).MethodByName(name).Call(nil)
}

func DispatchConst(w *Worker) {
	reflect.ValueOf(w).MethodByName("Execute").Call(nil)
}
`,
	})

	g := buildGoOnlyGraph(t, root, "", nil)

	// 1) //theora:calls declared -> EdgeDynamicDeclared to Worker.Execute only, NOT undeclared
	if d := g.Decls["dispatch/dispatch.go#func:DispatchDeclared"]; d.UndeclaredDynamic || len(d.DynamicTargets) != 1 {
		t.Fatalf("DispatchDeclared = %+v", d)
	}
	assertHasEdge(t, g, "dispatch/dispatch.go#func:DispatchDeclared", "dispatch/dispatch.go#method:Worker.Execute", EdgeDynamicDeclared)
	assertNoEdge(t, g, "dispatch/dispatch.go#func:DispatchDeclared", "dispatch/dispatch.go#method:Worker.Reset")

	// 2) Undeclared with known receiver *Worker -> EdgeDynamicMinimal ONLY to Worker methods, NOT UnrelatedInPkg
	if d := g.Decls["dispatch/dispatch.go#func:DispatchUndeclaredTyped"]; !d.UndeclaredDynamic {
		t.Fatalf("DispatchUndeclaredTyped should be UndeclaredDynamic")
	}
	assertHasEdge(t, g, "dispatch/dispatch.go#func:DispatchUndeclaredTyped", "dispatch/dispatch.go#method:Worker.Execute", EdgeDynamicMinimal)
	assertHasEdge(t, g, "dispatch/dispatch.go#func:DispatchUndeclaredTyped", "dispatch/dispatch.go#method:Worker.Reset", EdgeDynamicMinimal)
	assertNoEdge(t, g, "dispatch/dispatch.go#func:DispatchUndeclaredTyped", "dispatch/dispatch.go#func:UnrelatedInPkg")

	// 3) Undeclared with unknown receiver any -> exported callables in same pkg + direct import, NOT private/unrelated pkg
	if d := g.Decls["dispatch/dispatch.go#func:DispatchUndeclaredAny"]; !d.UndeclaredDynamic {
		t.Fatalf("DispatchUndeclaredAny should be UndeclaredDynamic")
	}
	assertHasEdge(t, g, "dispatch/dispatch.go#func:DispatchUndeclaredAny", "dispatch/dispatch.go#func:UnrelatedInPkg", EdgeDynamicMinimal)
	assertHasEdge(t, g, "dispatch/dispatch.go#func:DispatchUndeclaredAny", "helper/helper.go#func:ExportedHelper", EdgeDynamicMinimal)
	assertNoEdge(t, g, "dispatch/dispatch.go#func:DispatchUndeclaredAny", "helper/helper.go#func:privateHelper")
	assertNoEdge(t, g, "dispatch/dispatch.go#func:DispatchUndeclaredAny", "other/other.go#func:UnrelatedOther")

	// 4) Constant method name -> direct EdgeResolved, not counted as undeclared dynamic
	if d := g.Decls["dispatch/dispatch.go#func:DispatchConst"]; d.UndeclaredDynamic {
		t.Fatalf("DispatchConst should not be UndeclaredDynamic")
	}
	assertHasEdge(t, g, "dispatch/dispatch.go#func:DispatchConst", "dispatch/dispatch.go#method:Worker.Execute", EdgeResolved)

	if g.Stats.UndeclaredDynamicSites != 2 {
		t.Fatalf("UndeclaredDynamicSites = %d, want 2", g.Stats.UndeclaredDynamicSites)
	}
}

func testGoReflectReassignment(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/reassigndemo\n\ngo 1.26\n",
		"d/d.go": `package d

import "reflect"

type A struct{}
func (*A) Run() {}

type B struct{}
func (*B) Run() {}

func Unrelated() {}

func DynamicBranch(chooseB bool, name string) {
	v := reflect.ValueOf(&A{})
	if chooseB {
		v = reflect.ValueOf(&B{})
	}
	v.MethodByName(name).Call(nil)
}

func ConstBranch(chooseB bool) {
	v := reflect.ValueOf(&A{})
	if chooseB {
		v = reflect.ValueOf(&B{})
	}
	v.MethodByName("Run").Call(nil)
}

func DynamicRangeLit(name string) {
	v := reflect.ValueOf(&A{})
	for _, v = range []reflect.Value{reflect.ValueOf(&B{})} {
		v.MethodByName(name).Call(nil)
	}
}

func ConstRangeLit() {
	v := reflect.ValueOf(&A{})
	for _, v = range []reflect.Value{reflect.ValueOf(&B{})} {
		v.MethodByName("Run").Call(nil)
	}
}

func DynamicRangeOpaque(vals []reflect.Value, name string) {
	v := reflect.ValueOf(&A{})
	for _, v = range vals {
		v.MethodByName(name).Call(nil)
	}
}

func ConstRangeOpaque(vals []reflect.Value) {
	v := reflect.ValueOf(&A{})
	for _, v = range vals {
		v.MethodByName("Run").Call(nil)
	}
}
`,
	})
	g := buildGoOnlyGraph(t, root, "", nil)

	// 1) If-branch reassignment (dynamic & const)
	assertHasEdge(t, g, "d/d.go#func:DynamicBranch", "d/d.go#method:A.Run", EdgeDynamicMinimal)
	assertHasEdge(t, g, "d/d.go#func:DynamicBranch", "d/d.go#method:B.Run", EdgeDynamicMinimal)
	assertNoEdge(t, g, "d/d.go#func:DynamicBranch", "d/d.go#func:Unrelated")
	assertHasEdge(t, g, "d/d.go#func:ConstBranch", "d/d.go#method:A.Run", EdgeResolved)
	assertHasEdge(t, g, "d/d.go#func:ConstBranch", "d/d.go#method:B.Run", EdgeResolved)
	assertNoEdge(t, g, "d/d.go#func:ConstBranch", "d/d.go#func:Unrelated")

	// 2) RangeStmt over composite literal (dynamic & const): collects both A and B without leaking Unrelated.
	assertHasEdge(t, g, "d/d.go#func:DynamicRangeLit", "d/d.go#method:A.Run", EdgeDynamicMinimal)
	assertHasEdge(t, g, "d/d.go#func:DynamicRangeLit", "d/d.go#method:B.Run", EdgeDynamicMinimal)
	assertNoEdge(t, g, "d/d.go#func:DynamicRangeLit", "d/d.go#func:Unrelated")
	assertHasEdge(t, g, "d/d.go#func:ConstRangeLit", "d/d.go#method:A.Run", EdgeResolved)
	assertHasEdge(t, g, "d/d.go#func:ConstRangeLit", "d/d.go#method:B.Run", EdgeResolved)

	// 3) RangeStmt over opaque slice (dynamic & const): breaks completeness -> minimal fallback / unresolved same-name preserves B.Run.
	assertHasEdge(t, g, "d/d.go#func:DynamicRangeOpaque", "d/d.go#method:A.Run", EdgeDynamicMinimal)
	assertHasEdge(t, g, "d/d.go#func:DynamicRangeOpaque", "d/d.go#method:B.Run", EdgeDynamicMinimal)
	assertHasEdge(t, g, "d/d.go#func:DynamicRangeOpaque", "d/d.go#func:Unrelated", EdgeDynamicMinimal)
	assertHasEdge(t, g, "d/d.go#func:ConstRangeOpaque", "d/d.go#method:A.Run", EdgeResolved)
	assertHasEdge(t, g, "d/d.go#func:ConstRangeOpaque", "d/d.go#method:B.Run", EdgeUnresolvedSameName)
}

func testGoExternalStubAndUnresolved(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/extdemo\n\ngo 1.26\n",
		"local/local.go": `package local

func RealWork() int { return 7 }
func GhostFirst()   {}
func GhostSecond()  {}
`,
		"use/use.go": `package use

import (
	"fmt"
	"example.com/extdemo/local"
	ext "github.com/example/unbuilt/sdk"
)

func UseExternalOnly() int {
	ext.Init()
	_ = ext.NewClient().Send()
	fmt.Println("ok")
	return local.RealWork()
}
`,
		"broken/unresolved.go": `package broken

func CallUnresolved() { GhostFirst(); GhostSecond() }
`,
	})

	g := buildGoOnlyGraph(t, root, "", nil)
	assertHasEdge(t, g, "use/use.go#func:UseExternalOnly", "local/local.go#func:RealWork", EdgeResolved)
	if g.Stats.UnresolvedSites != 2 {
		t.Fatalf("UnresolvedSites = %d, want 2 (same-line GhostFirst & GhostSecond)", g.Stats.UnresolvedSites)
	}
	assertHasEdge(t, g, "broken/unresolved.go#func:CallUnresolved", "local/local.go#func:GhostFirst", EdgeUnresolvedSameName)
	assertHasEdge(t, g, "broken/unresolved.go#func:CallUnresolved", "local/local.go#func:GhostSecond", EdgeUnresolvedSameName)

	// Same-line unresolved calls must have distinct column-qualified Site keys so resolving only First preserves Second.
	sites := make(map[DeclID]string)
	for _, e := range g.Forward["broken/unresolved.go#func:CallUnresolved"] {
		if e.Kind == EdgeUnresolvedSameName {
			sites[e.To] = e.Site
		}
	}
	firstSite, secondSite := sites["local/local.go#func:GhostFirst"], sites["local/local.go#func:GhostSecond"]
	if firstSite == "" || secondSite == "" || firstSite == secondSite {
		t.Fatalf("expected distinct non-empty same-line sites, got first=%q second=%q", firstSite, secondSite)
	}
	res := &stubResolver{reply: map[string][]DeclID{firstSite: {"local/local.go#func:GhostFirst"}}}
	gResolved := buildGoOnlyGraph(t, root, "", res)
	if gResolved.Stats.UnresolvedSites != 1 || res.calls != 1 {
		t.Fatalf("partial same-line resolve: UnresolvedSites=%d calls=%d, want 1 and 1", gResolved.Stats.UnresolvedSites, res.calls)
	}
	assertHasEdge(t, gResolved, "broken/unresolved.go#func:CallUnresolved", "local/local.go#func:GhostFirst", EdgeResolved)
	assertHasEdge(t, gResolved, "broken/unresolved.go#func:CallUnresolved", "local/local.go#func:GhostSecond", EdgeUnresolvedSameName)
}

func testGoSyntaxErrorIsolation(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/syntax\n\ngo 1.26\n",
		"p/good.go": `package p

func Helper() int { return 1 }
func Caller() int { return Helper() }
`,
		"p/broken.go": "package p\n\nfunc Incomplete(\n",
		"p/p_test.go": `package p

import "testing"

func TestCaller(t *testing.T) { _ = Caller() }
`,
	})
	g1 := buildGoOnlyGraph(t, root, "", nil)

	// Valid sibling files still resolve cleanly.
	assertHasEdge(t, g1, "p/good.go#func:Caller", "p/good.go#func:Helper", EdgeResolved)
	assertHasEdge(t, g1, "p/p_test.go#test:TestCaller", "p/good.go#func:Caller", EdgeResolved)

	// Broken file produces fallback <file>#init:<init> with raw content hash.
	brokenDecl, ok := g1.Decls["p/broken.go#init:<init>"]
	wantHash := sha256Hex([]byte("package p\n\nfunc Incomplete(\n"))
	if !ok || brokenDecl.Kind != DeclInit || brokenDecl.BodyHash != wantHash {
		t.Fatalf("brokenDecl = %+v, want hash %s", brokenDecl, wantHash)
	}

	// Editing the broken file triggers ChangedDecls and reaches p/p_test.go#test:TestCaller via package hub.
	writeFixtureFiles(t, root, map[string]string{
		"p/broken.go": "package p\n\nfunc StillIncomplete(x int\n",
	})
	g2 := buildGoOnlyGraph(t, root, "", nil)
	changed := ChangedDecls(g1, g2, []string{"p/broken.go"})
	if !slices.Contains(changed, "p/broken.go#init:<init>") {
		t.Fatalf("broken edit changed = %v", changed)
	}
	if r := Reachable(g2, changed); !r["p/p_test.go#test:TestCaller"] {
		t.Fatalf("broken file edit did not reach package test: %v", r)
	}
}
