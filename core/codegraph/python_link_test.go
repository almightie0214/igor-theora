package codegraph

import (
	"context"
	"slices"
	"testing"
)

func TestAnalyzePythonLinking(t *testing.T) {
	t.Run("src_layout_reexports_mro_and_conftest_fixtures", testPythonSrcLayoutMROAndFixtures)
	t.Run("module_init_import_rebind_decorators_and_class_exec", testPythonModuleInitPropagation)
	t.Run("class_method_decorator_metaclass_and_nested_init", testPythonClassInitPropagation)
	t.Run("receiver_paths_factory_return_and_nested_attrs", testPythonReceiverPaths)
	t.Run("subclass_dispatch_and_cooperative_super_mro", testPythonSubclassAndCooperativeSuper)
	t.Run("pytest_fixture_overrides_autouse_shadow_and_super_request", testPythonFixtureScopingAndOverrides)
	t.Run("symtable_shadowing_and_type_hint_only_edit", testPythonShadowingAndTypeHintEdit)
	t.Run("untyped_param_direct_and_attr_same_line_resolver", testPythonUnresolvedAndSameLineSites)
	t.Run("dynamic_theora_calls_aliases_shadowing_and_fallbacks", testPythonDynamicCallsAndAliases)
	t.Run("scoped_bindings_unions_and_nested_base_mro", testPythonScopedBindingsUnionAndNestedBase)
	t.Run("nested_global_rebound_base_mro_and_conditional_decls", testPythonGlobalBaseMROAndConditionalDecls)
	t.Run("string_refs_and_json_key_diff", testPythonStringRefsAndJSONDiff)
}

func srcLayoutFixtureFiles() map[string]string {
	return map[string]string{
		"src/app/__init__.py":     "from .sub import run_task, ChildService\n",
		"src/app/sub/__init__.py": "from ..core import used_helper as run_task\nfrom .service import ChildService\n",
		"src/app/core.py": `
def used_helper(): return 10
def unused_helper(): return 99
class Helper:
    def ping(self): return "pong"
    def unused_ping(self): return "nope"
class BaseService:
    def __init__(self): self.helper = Helper()
    def shared(self): return self.helper.ping()
    @classmethod
    def label(cls): return "base"
    def compute(self): return self.shared()
    def unused_method(self): return 0
`,
		"src/app/sub/service.py": `
from ..core import BaseService
class ChildService(BaseService):
    def compute(self): return super().compute() + self.shared() + self.label()
`,
		"tests/conftest.py": `
import pytest
from app import ChildService
@pytest.fixture
def svc() -> ChildService: return ChildService()
@pytest.fixture
def unused_fix(): return "unused"
@pytest.fixture(autouse=True)
def auto_env(): return "env"
`,
		"tests/test_app.py": `
from app import run_task, ChildService
def test_service_flow(svc): return run_task() + len(str(svc.compute()))
def test_unrelated(): return 1
class TestWithHooks:
    def setup_method(self): self.ready = True
    def test_class_case(self): return ChildService().compute()
`,
	}
}

func testPythonSrcLayoutMROAndFixtures(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, srcLayoutFixtureFiles())
	g := buildPythonGraph(t, root, cacheDir, nil, nil)

	topTest := g.Decls["tests/test_app.py#test:test_service_flow"]
	if topTest.Runner != "pytest" || topTest.TestCase != "test_service_flow" {
		t.Fatalf("unexpected top-level test metadata: %+v", topTest)
	}
	clsTest := g.Decls["tests/test_app.py#test:TestWithHooks.test_class_case"]
	if clsTest.Runner != "pytest" || clsTest.TestCase != "TestWithHooks::test_class_case" {
		t.Fatalf("unexpected class test metadata: %+v", clsTest)
	}

	flowID := DeclID("tests/test_app.py#test:test_service_flow")
	unrelatedID := DeclID("tests/test_app.py#test:test_unrelated")
	clsID := DeclID("tests/test_app.py#test:TestWithHooks.test_class_case")
	for _, seed := range []DeclID{
		"src/app/core.py#func:used_helper", "src/app/sub/service.py#method:ChildService.compute",
		"src/app/core.py#method:BaseService.compute", "src/app/core.py#method:BaseService.shared",
		"src/app/core.py#method:BaseService.label", "src/app/core.py#method:Helper.ping",
		"tests/conftest.py#func:svc", "tests/conftest.py#func:auto_env",
	} {
		assertReachable(t, g, seed, flowID, true)
	}
	assertReachable(t, g, "tests/test_app.py#method:TestWithHooks.setup_method", clsID, true)
	assertReachable(t, g, "src/app/core.py#method:BaseService.__init__", clsID, true)
	assertReachable(t, g, "tests/conftest.py#func:auto_env", unrelatedID, true)

	for _, seed := range []DeclID{
		"src/app/core.py#func:unused_helper", "src/app/core.py#method:BaseService.unused_method",
		"src/app/core.py#method:Helper.unused_ping", "tests/conftest.py#func:unused_fix",
	} {
		assertReachable(t, g, seed, flowID, false)
		assertReachable(t, g, seed, unrelatedID, false)
		assertReachable(t, g, seed, clsID, false)
	}
	assertReachable(t, g, "src/app/core.py#func:used_helper", unrelatedID, false)
	assertReachable(t, g, "tests/conftest.py#func:svc", unrelatedID, false)
}

func testPythonModuleInitPropagation(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	decoSrc := func(regTag, unusedRet, pluginTag string) string {
		return "def register(tag):\n    def wrap(fn): return fn\n    return wrap\n" +
			"@register(" + regTag + ")\ndef handled(): return 1\n" +
			"def unused(): return " + unusedRet + "\nclass Plugin:\n    TAG = " + pluginTag + "\n"
	}
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py": "from .a import run\n",
		"pkg/a.py":        "def run(): return 'a'\n",
		"pkg/b.py":        "def run(): return 'b'\n",
		"pkg/deco.py":     decoSrc(`"v1"`, "2", `"p1"`),
		"tests/test_init.py": `
from pkg import run
from pkg.deco import handled
def test_rebind(): return run()
def test_deco(): return handled()
`,
	})
	g1 := buildPythonGraph(t, root, cacheDir, nil, nil)

	writePyFiles(t, root, map[string]string{"pkg/__init__.py": "from .b import run\n"})
	g2 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(g1, g2, []string{"pkg/__init__.py"}); !slices.Contains(changed, "pkg/__init__.py#init:<init>") || !Reachable(g2, changed)["tests/test_init.py#test:test_rebind"] {
		t.Fatalf("import rebind must change <init> and reach test_rebind, got %v", changed)
	}

	writePyFiles(t, root, map[string]string{"pkg/deco.py": decoSrc(`"v1"`, "999", `"p1"`)})
	g3 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(g2, g3, []string{"pkg/deco.py"}); !slices.Equal(changed, []DeclID{"pkg/deco.py#func:unused"}) || Reachable(g3, changed)["tests/test_init.py#test:test_deco"] {
		t.Fatalf("unused body edit ChangedDecls = %v, must not reach test_deco", changed)
	}

	writePyFiles(t, root, map[string]string{"pkg/deco.py": decoSrc(`"v2"`, "999", `"p2"`)})
	g4 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(g3, g4, []string{"pkg/deco.py"}); !slices.Contains(changed, "pkg/deco.py#init:<init>") || !Reachable(g4, changed)["tests/test_init.py#test:test_deco"] {
		t.Fatalf("decorator/class-body edit must change <init> and reach test_deco, got %v", changed)
	}
}

func testPythonClassInitPropagation(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	regSrc := func(decoArg, methodRet, nestedTag string) string {
		return "from pkg.meta import make_meta, register\n" +
			"class Service(metaclass=make_meta()):\n" +
			"    @register(" + decoArg + ")\n    def uncalled(self): return " + methodRet + "\n" +
			"    class Nested:\n        TAG = " + nestedTag + "\n"
	}
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py":        "",
		"pkg/meta.py":            "def make_meta(): return type\ndef register(tag):\n    def wrap(fn): return fn\n    return wrap\n",
		"pkg/reg.py":             regSrc(`"v1"`, "1", `"n1"`),
		"tests/test_cls_init.py": "import pkg.reg\ndef test_imports_reg(): return 1\n",
	})
	testID := DeclID("tests/test_cls_init.py#test:test_imports_reg")
	g1 := buildPythonGraph(t, root, cacheDir, nil, nil)
	assertReachable(t, g1, "pkg/meta.py#func:make_meta", testID, true)
	assertReachable(t, g1, "pkg/meta.py#func:register", testID, true)

	writePyFiles(t, root, map[string]string{"pkg/reg.py": regSrc(`"v1"`, "2", `"n1"`)})
	g2 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(g1, g2, []string{"pkg/reg.py"}); !slices.Equal(changed, []DeclID{"pkg/reg.py#method:Service.uncalled"}) || Reachable(g2, changed)[testID] {
		t.Fatalf("uncalled method body edit ChangedDecls = %v, must not reach %s", changed, testID)
	}

	writePyFiles(t, root, map[string]string{"pkg/reg.py": regSrc(`"v2"`, "2", `"n1"`)})
	g3 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(g2, g3, []string{"pkg/reg.py"}); !slices.Contains(changed, "pkg/reg.py#init:<init>") || !Reachable(g3, changed)[testID] {
		t.Fatalf("method decorator edit must change <init> and reach %s, got %v", testID, changed)
	}

	writePyFiles(t, root, map[string]string{"pkg/reg.py": regSrc(`"v2"`, "2", `"n2"`)})
	g4 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(g3, g4, []string{"pkg/reg.py"}); !slices.Contains(changed, "pkg/reg.py#init:<init>") || !Reachable(g4, changed)[testID] {
		t.Fatalf("nested class edit must change <init> and reach %s, got %v", testID, changed)
	}
}

func testPythonReceiverPaths(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py": "",
		"pkg/svc.py": `
class Service:
    def execute(self): return 1
class Box:
    child: Service
def make() -> Service: return Service()
def make_unknown(): return None
`,
		"tests/test_paths.py": `
from pkg.svc import Service, Box, make, make_unknown
def test_direct_ctor(): return Service().execute()
def test_factory_return(): return make().execute()
def test_nested_attr(box: Box): return box.child.execute()
def test_missing_attr_stays_unresolved(box: Box): return box.missing.execute()
def test_untyped_factory_stays_unresolved(): return make_unknown().execute()
`,
	})
	g := buildPythonGraph(t, root, cacheDir, nil, nil)
	execID := DeclID("pkg/svc.py#method:Service.execute")

	for _, testID := range []DeclID{
		"tests/test_paths.py#test:test_direct_ctor",
		"tests/test_paths.py#test:test_factory_return",
		"tests/test_paths.py#test:test_nested_attr",
	} {
		assertEdgeTargets(t, g, testID, EdgeResolved, filterContains(g.Forward[testID], EdgeResolved, execID))
		assertReachable(t, g, execID, testID, true)
	}
	assertEdgeTargets(t, g, "tests/test_paths.py#test:test_missing_attr_stays_unresolved", EdgeUnresolvedSameName, []DeclID{execID})
	assertEdgeTargets(t, g, "tests/test_paths.py#test:test_untyped_factory_stays_unresolved", EdgeUnresolvedSameName, []DeclID{execID})
	if g.Stats.UnresolvedSites != 2 {
		t.Fatalf("Stats.UnresolvedSites = %d, want 2", g.Stats.UnresolvedSites)
	}
}

func testPythonSubclassAndCooperativeSuper(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py": "",
		"pkg/hier.py": `
class AttrA:
    def work_attr(self): return "attr-a"
class AttrB:
    def work_attr(self): return "attr-b"
class FacA:
    def work_fac(self): return "fac-a"
class FacB:
    def work_fac(self): return "fac-b"
class Base:
    def __init__(self): self.child = AttrA()
    def make(self) -> FacA: return FacA()
    def run(self): return self.execute()
    def run_child_attr(self): return self.child.work_attr()
    def run_factory(self): return self.make().work_fac()
    def execute(self): return "base"
    def unused(self): return "none"
class Child(Base):
    def __init__(self): self.child = AttrB()
    def make(self) -> FacB: return FacB()
    def execute(self): return "child"
class Root:
    def chain(self): return "root"
class MixinA(Root):
    def chain(self): return "A+" + super().chain()
class MixinB(Root):
    def chain(self): return "B+" + super().chain()
class Combined(MixinA, MixinB): pass
`,
		"tests/test_hier.py": `
from pkg.hier import Child, Combined
def test_inherited_entry(): return Child().run()
def test_subclass_attr_chain(): return Child().run_child_attr()
def test_subclass_factory_chain(): return Child().run_factory()
def test_cooperative_super(): return Combined().chain()
`,
	})
	g := buildPythonGraph(t, root, cacheDir, nil, nil)

	assertReachable(t, g, "pkg/hier.py#method:Child.execute", "tests/test_hier.py#test:test_inherited_entry", true)
	assertReachable(t, g, "pkg/hier.py#method:Base.unused", "tests/test_hier.py#test:test_inherited_entry", false)
	assertReachable(t, g, "pkg/hier.py#method:AttrB.work_attr", "tests/test_hier.py#test:test_subclass_attr_chain", true)
	assertReachable(t, g, "pkg/hier.py#method:FacB.work_fac", "tests/test_hier.py#test:test_subclass_factory_chain", true)
	assertReachable(t, g, "pkg/hier.py#method:MixinB.chain", "tests/test_hier.py#test:test_cooperative_super", true)
	assertReachable(t, g, "pkg/hier.py#method:Root.chain", "tests/test_hier.py#test:test_cooperative_super", true)
}

func testPythonFixtureScopingAndOverrides(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, map[string]string{
		"tests/conftest.py": `
import pytest
@pytest.fixture
def db(): return "top-db"
@pytest.fixture
def service(db): return db
@pytest.fixture(autouse=True)
def env(): return "top-env"
`,
		"tests/test_override.py": `
import pytest
@pytest.fixture
def db(): return "local-db"
@pytest.fixture
def env(): return "local-env"
def test_uses_overridden_db(service): return service
def test_plain_autouse_shadow(): return 1
`,
		"tests/test_super_fix.py": `
import pytest
@pytest.fixture
def db(db): return db + "+wrapped"
def test_uses_wrapped(db): return db
`,
		"tests/test_default.py": "def test_uses_top(service): return service\n",
	})
	g := buildPythonGraph(t, root, cacheDir, nil, nil)

	assertReachable(t, g, "tests/test_override.py#func:db", "tests/test_override.py#test:test_uses_overridden_db", true)
	assertReachable(t, g, "tests/conftest.py#func:db", "tests/test_override.py#test:test_uses_overridden_db", false)
	assertReachable(t, g, "tests/test_override.py#func:env", "tests/test_override.py#test:test_plain_autouse_shadow", true)
	assertReachable(t, g, "tests/conftest.py#func:env", "tests/test_override.py#test:test_plain_autouse_shadow", false)
	assertReachable(t, g, "tests/test_super_fix.py#func:db", "tests/test_super_fix.py#test:test_uses_wrapped", true)
	assertReachable(t, g, "tests/conftest.py#func:db", "tests/test_super_fix.py#test:test_uses_wrapped", true)
	assertReachable(t, g, "tests/conftest.py#func:db", "tests/test_default.py#test:test_uses_top", true)
	assertReachable(t, g, "tests/conftest.py#func:env", "tests/test_default.py#test:test_uses_top", true)
}

func testPythonShadowingAndTypeHintEdit(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	opsSrc := func(typ, body, clsBody string) string {
		return "from typing import TYPE_CHECKING\nif TYPE_CHECKING:\n    class TypeOnlyHint:\n        " + clsBody + "\n" +
			"def target(x: " + typ + ") -> " + typ + ":\n    n: " + typ + "\n    return " + body + "\n"
	}
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py": "",
		"pkg/ops.py":      opsSrc("int", "x + 1", "pass"),
		"tests/test_shadow.py": `
from pkg.ops import target
def test_calls_target(): return target(1)
def test_local_var_shadow():
    target = lambda v: v * 2
    return target(3)
def test_param_shadow(target): return target
`,
	})
	baseGraph := buildPythonGraph(t, root, cacheDir, nil, nil)
	assertReachable(t, baseGraph, "pkg/ops.py#func:target", "tests/test_shadow.py#test:test_calls_target", true)
	assertReachable(t, baseGraph, "pkg/ops.py#func:target", "tests/test_shadow.py#test:test_local_var_shadow", false)
	assertReachable(t, baseGraph, "pkg/ops.py#func:target", "tests/test_shadow.py#test:test_param_shadow", false)
	if baseGraph.Decls["pkg/ops.py#type:TypeOnlyHint"].BodyHash != "" {
		t.Fatalf("TYPE_CHECKING class must have empty BodyHash, got %q", baseGraph.Decls["pkg/ops.py#type:TypeOnlyHint"].BodyHash)
	}

	writePyFiles(t, root, map[string]string{"pkg/ops.py": opsSrc("float", "x + 1", "value: str")})
	hintGraph := buildPythonGraph(t, root, cacheDir, nil, nil)
	if baseGraph.Decls["pkg/ops.py#func:target"].BodyHash != hintGraph.Decls["pkg/ops.py#func:target"].BodyHash {
		t.Fatal("type-hint-only edit must not change BodyHash")
	}
	if baseGraph.Decls["pkg/ops.py#func:target"].SigHash == hintGraph.Decls["pkg/ops.py#func:target"].SigHash {
		t.Fatal("type-hint edit should update SigHash")
	}
	if changed := ChangedDecls(baseGraph, hintGraph, []string{"pkg/ops.py"}); len(changed) != 0 {
		t.Fatalf("type-hint-only edit must not trigger ChangedDecls, got %v", changed)
	}

	writePyFiles(t, root, map[string]string{"pkg/ops.py": opsSrc("float", "x + 2", "value: str")})
	bodyGraph := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(hintGraph, bodyGraph, []string{"pkg/ops.py"}); !slices.Equal(changed, []DeclID{"pkg/ops.py#func:target"}) {
		t.Fatalf("runtime body edit ChangedDecls = %v, want [pkg/ops.py#func:target]", changed)
	}
}

func testPythonUnresolvedAndSameLineSites(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py": "",
		"pkg/workers.py": `
class Alpha:
    def execute(self): return 1
class Beta:
    def execute(self): return 2
class Gamma:
    def other(self): return 3
def execute(): return 4
def dispatch_param(execute): return execute()
def dispatch_reassigned(handler):
    execute = None
    execute = handler
    return execute()
def dispatch_branch_reassigned(handler, flag):
    if flag: execute = handler
    else: execute = lambda: 0
    return execute()
def dispatch_nested_param(x):
    execute = lambda: 1
    def inner(execute): return execute()
    return inner(x)
def call_same_line(a, b): return a.execute() + b.execute()
`,
	})
	g := buildPythonGraph(t, root, cacheDir, nil, nil)
	if g.Stats.UnresolvedSites != 6 {
		t.Fatalf("Stats.UnresolvedSites = %d, want 6", g.Stats.UnresolvedSites)
	}
	wantCands := []DeclID{
		"pkg/workers.py#func:execute",
		"pkg/workers.py#method:Alpha.execute",
		"pkg/workers.py#method:Beta.execute",
	}
	for _, fnID := range []DeclID{
		"pkg/workers.py#func:dispatch_param",
		"pkg/workers.py#func:dispatch_reassigned",
		"pkg/workers.py#func:dispatch_branch_reassigned",
		"pkg/workers.py#func:dispatch_nested_param",
	} {
		assertEdgeTargets(t, g, fnID, EdgeUnresolvedSameName, wantCands)
	}
	assertEdgeTargets(t, g, "pkg/workers.py#func:dispatch_param", EdgeResolved, []DeclID{"pkg/workers.py#init:<init>"})

	files := discoverPyFiles(t, root)
	out, err := analyzePython(context.Background(), root, files, newDiskCache(cacheDir), BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var lineSites []string
	for _, u := range out.Unresolved {
		if u.From == "pkg/workers.py#func:call_same_line" {
			lineSites = append(lineSites, u.Site)
		}
	}
	if len(lineSites) != 2 || lineSites[0] == lineSites[1] {
		t.Fatalf("expected 2 distinct sites for same-line calls, got %v", lineSites)
	}
	res := &stubResolver{reply: map[string][]DeclID{lineSites[0]: {"pkg/workers.py#method:Alpha.execute"}}}
	g2 := buildPythonGraph(t, root, cacheDir, nil, res)
	if g2.Stats.UnresolvedSites != 5 {
		t.Fatalf("Stats.UnresolvedSites after resolving 1 of 6 = %d, want 5", g2.Stats.UnresolvedSites)
	}
	assertEdgeTargets(t, g2, "pkg/workers.py#func:call_same_line", EdgeResolved, []DeclID{
		"pkg/workers.py#init:<init>", "pkg/workers.py#method:Alpha.execute",
	})
	assertEdgeTargets(t, g2, "pkg/workers.py#func:call_same_line", EdgeUnresolvedSameName, wantCands)
}

func testPythonDynamicCallsAndAliases(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, map[string]string{
		"pkg/__init__.py":         "",
		"pkg/plugins/__init__.py": "",
		"pkg/plugins/a.py":        "def handle_a(): return 'a'\n",
		"pkg/plugins/b.py":        "def handle_b(): return 'b'\n",
		"pkg/other/__init__.py":   "",
		"pkg/other/z.py":          "def handle_z(): return 'z'\n",
		"pkg/dispatch.py": `
import importlib as il
from importlib import import_module as load
class Router:
    def route_a(self): return 1
    def route_b(self): return 2
#theora:calls pkg/dispatch.py:Router.route_a
def declared_getattr(r: Router, name: str): return getattr(r, name)()
def undeclared_getattr(r: Router, name: str): return getattr(r, name)()
#theora:calls pkg/plugins/a.py:handle_a
def declared_import(name: str): return il.import_module(f"pkg.plugins.{name}")
def undeclared_alias_import(name: str): return il.import_module(f"pkg.plugins.{name}")
def undeclared_from_alias(name: str): return load(f"pkg.plugins.{name}")
def const_alias_import():
    m = load("pkg.plugins.a")
    return m.handle_a()
def const_getattr(r: Router): return getattr(r, "route_a")()
`,
		"pkg/user_names.py": `
def getattr(obj, name): return name
def import_module(name): return name
def calls_user_defs(x, n): return getattr(x, n) + import_module(n)
`,
		"pkg/shadow_imports.py": `
from importlib import import_module
import importlib as il
def import_module(name): return name
class CustomLoader:
    def import_module(self, name): return name
il = CustomLoader()
def calls_shadowed_imports(n): return import_module(n) + il.import_module(n)
`,
		"pkg/service.py": "class Service:\n    def execute(self): return 1\n",
		"pkg/holder.py":  "from .service import Service\nclass Holder:\n    def __init__(self): self.worker = Service()\n",
		"tests/test_dispatch.py": "from pkg.holder import Holder\ndef test_dispatch():\n    h = Holder()\n    name = 'execute'\n    return getattr(h.worker, name)()\n" +
			"def test_vars():\n    h = Holder()\n    return vars(h.worker)['execute']()\n",
	})
	g := buildPythonGraph(t, root, cacheDir, nil, nil)
	if g.Stats.UndeclaredDynamicSites != 5 {
		t.Fatalf("UndeclaredDynamicSites = %d, want 5", g.Stats.UndeclaredDynamicSites)
	}
	// Attribute receivers reuse the general receiver path: only the attribute's class methods (defined in another module).
	for _, fn := range []DeclID{"tests/test_dispatch.py#test:test_dispatch", "tests/test_dispatch.py#test:test_vars"} {
		assertEdgeTargets(t, g, fn, EdgeDynamicMinimal, []DeclID{"pkg/service.py#method:Service.execute"})
	}
	writePyFiles(t, root, map[string]string{"pkg/service.py": "class Service:\n    def execute(self): return 2\n"})
	g2 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if reach := Reachable(g2, ChangedDecls(g, g2, []string{"pkg/service.py"})); !reach["tests/test_dispatch.py#test:test_dispatch"] || !reach["tests/test_dispatch.py#test:test_vars"] {
		t.Fatalf("Service.execute edit must reach dynamic attribute-receiver tests: %v", reach)
	}
	assertEdgeTargets(t, g, "pkg/dispatch.py#func:declared_getattr", EdgeDynamicDeclared, []DeclID{"pkg/dispatch.py#method:Router.route_a"})
	assertEdgeTargets(t, g, "pkg/dispatch.py#func:undeclared_getattr", EdgeDynamicMinimal, []DeclID{"pkg/dispatch.py#method:Router.route_a", "pkg/dispatch.py#method:Router.route_b"})
	assertEdgeTargets(t, g, "pkg/dispatch.py#func:declared_import", EdgeDynamicDeclared, []DeclID{"pkg/plugins/a.py#func:handle_a"})
	assertEdgeTargets(t, g, "pkg/dispatch.py#func:undeclared_alias_import", EdgeDynamicMinimal, []DeclID{"pkg/plugins/a.py#func:handle_a", "pkg/plugins/b.py#func:handle_b"})
	assertEdgeTargets(t, g, "pkg/dispatch.py#func:undeclared_from_alias", EdgeDynamicMinimal, []DeclID{"pkg/plugins/a.py#func:handle_a", "pkg/plugins/b.py#func:handle_b"})
	assertReachable(t, g, "pkg/plugins/a.py#func:handle_a", "pkg/dispatch.py#func:const_alias_import", true)
	assertReachable(t, g, "pkg/dispatch.py#method:Router.route_a", "pkg/dispatch.py#func:const_getattr", true)

	if g.Decls["pkg/user_names.py#func:calls_user_defs"].UndeclaredDynamic || g.Decls["pkg/shadow_imports.py#func:calls_shadowed_imports"].UndeclaredDynamic {
		t.Fatal("user-defined or shadowed import_module/getattr must not trigger UndeclaredDynamic")
	}
	assertReachable(t, g, "pkg/user_names.py#func:getattr", "pkg/user_names.py#func:calls_user_defs", true)
	assertReachable(t, g, "pkg/user_names.py#func:import_module", "pkg/user_names.py#func:calls_user_defs", true)
	assertReachable(t, g, "pkg/shadow_imports.py#func:import_module", "pkg/shadow_imports.py#func:calls_shadowed_imports", true)
	assertReachable(t, g, "pkg/shadow_imports.py#method:CustomLoader.import_module", "pkg/shadow_imports.py#func:calls_shadowed_imports", true)
}

func scopedBindingsFixtureFiles(nestedRet string) map[string]string {
	out := scopedBindingsCoreFixtures()
	for k, v := range scopedBindingsDynFixtures(nestedRet) {
		out[k] = v
	}
	return out
}

func scopedBindingsCoreFixtures() map[string]string {
	return map[string]string{
		"pkg/__init__.py": "",
		"pkg/worker.py":   "def execute(): return 'worker'\nVAL = 1\n",
		"pkg/reexport.py": "from builtins import print as execute\nfrom .worker import execute\nfrom builtins import len as VAL\nfrom .worker import VAL\n",
		"pkg/r3.py": `
from typing import Union
class A:
    def execute(self): return "a"
class B:
    def execute(self): return "b"
def execute(): return "top"
obj = A()
def dispatch_import_rebind(handler):
    from builtins import print as execute
    execute = handler
    return execute()
def dispatch_match_rebind(handler):
    from builtins import print as execute
    match handler:
        case execute: return execute()
def dispatch_import_nested_def():
    from builtins import print as execute
    def execute(): return 1
    return execute()
def dispatch_seq_reimport():
    from builtins import print as execute
    from .worker import execute
    return execute()
def dispatch_cond_reimport(flag):
    from builtins import print as execute
    if flag: from .worker import execute
    return execute()
def dispatch_reimport_ref():
    from builtins import len as VAL
    from .worker import VAL
    return VAL
def dispatch_reexported_ref():
    from .reexport import execute, VAL
    return (execute(), VAL)
def dispatch_branch(flag):
    obj = A()
    if flag: obj = B()
    return obj.execute()
def dispatch_param_branch(obj, flag):
    if flag: obj = A()
    return obj.execute()
def dispatch_param_shadows_mod(obj): return obj.execute()
def dispatch_union_pipe(obj: A | B): return obj.execute()
def dispatch_union_typing(obj: Union[A, B]): return obj.execute()
def dispatch_nested_shadow():
    obj = A()
    def inner(obj): return obj.execute()
    return inner(B())
def dispatch_local_factory(A):
    obj = A()
    return obj.execute()
def make_from_factory(A): return A()
def test_factory_return(): return make_from_factory(B).execute()
def dispatch_factory_getattr(A, name): return getattr(A(), name)()
class FactoryHolder:
    def __init__(self, A): self.worker = A()
    def run(self): return self.worker.execute()
class Holder:
    def __init__(self, handler, flag):
        self.worker = handler
        if flag: self.worker = A()
    def run(self): return self.worker.execute()
`,
	}
}

func scopedBindingsDynFixtures(nestedRet string) map[string]string {
	return map[string]string{
		"pkg/plugins/__init__.py": "",
		"pkg/plugins/a.py":        "def handle_a(): return 'a'\n",
		"pkg/plugins/b.py":        "def handle_b(): return 'b'\n",
		"pkg/dyn_order.py": `
import importlib as il
from importlib import import_module as load
class CustomLoader:
    def import_module(self, name): return name
name = "a"
selected = il.import_module(f"pkg.plugins.{name}")
il = CustomLoader()
def after_rebind(n): return il.import_module(n)
def self_rebind_rhs(name):
    from importlib import import_module as load
    load = load(f"pkg.plugins.{name}")
    return load
def lambda_shadow(custom, expr): return (lambda load: load(expr))(custom)
def comp_shadow(items, expr): return [load(expr) for load in items]
def multi_gen_comp(loaders, expr): return [x for load in loaders for x in load(expr)]
`,
		"pkg/dyn_cond.py": `
import importlib as il
class CustomLoader:
    def import_module(self, name): return name
use_custom = True
if use_custom:
    il = CustomLoader()
def dispatch_cond_rebind(name): return il.import_module(f"pkg.plugins.{name}")
`,
		"pkg/dyn_unpack.py": `
import importlib as il
class CustomLoader:
    def import_module(self, name): return name
il, _ = CustomLoader(), None
def dispatch_unpack_rebind(name): return il.import_module(f"pkg.plugins.{name}")
`,
		"pkg/dyn_try.py": `
import importlib as il
class CustomLoader:
    def import_module(self, name): return name
try:
    il = CustomLoader()
except Exception:
    pass
def dispatch_try_rebind(name): return il.import_module(f"pkg.plugins.{name}")
def make_local_worker():
    from .r3 import B
    return B()
def test_local_import_return(): return make_local_worker().execute()
`,
		"tests/test_nested_base.py": "from typing import Any\nimport pytest\nfrom pkg.r3 import A\n" +
			"def make_base(): return object\nclass Outer:\n    class Base:\n        def execute(self): return " + nestedRet + "\n" +
			"class Child(Outer.Base): pass\nclass UnknownChild(make_base()): pass\n" +
			"@pytest.fixture\ndef mix_svc(request) -> A | Any: return A() if request.param else request.getfixturevalue('svc')\n" +
			"def test_child(): return Child().execute()\n" +
			"def test_unknown_base(): return UnknownChild().execute()\n" +
			"def test_fixture_any(mix_svc): return mix_svc.execute()\n",
	}
}

func testPythonScopedBindingsUnionAndNestedBase(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, scopedBindingsFixtureFiles("1"))
	g := buildPythonGraph(t, root, cacheDir, nil, nil)

	execCands := []DeclID{
		"pkg/r3.py#func:execute", "pkg/r3.py#method:A.execute", "pkg/r3.py#method:B.execute",
		"pkg/worker.py#func:execute", "tests/test_nested_base.py#method:Outer.Base.execute",
	}
	assertEdgeTargets(t, g, "pkg/r3.py#func:dispatch_import_rebind", EdgeUnresolvedSameName, execCands)
	assertEdgeTargets(t, g, "pkg/r3.py#func:dispatch_match_rebind", EdgeUnresolvedSameName, execCands)
	assertEdgeTargets(t, g, "pkg/r3.py#func:dispatch_import_nested_def", EdgeUnresolvedSameName, nil)

	// Sequential & conditional local re-import and module re-export override prior builtins binding.
	for _, fn := range []DeclID{"pkg/r3.py#func:dispatch_seq_reimport", "pkg/r3.py#func:dispatch_cond_reimport", "pkg/r3.py#func:dispatch_reexported_ref"} {
		assertReachable(t, g, "pkg/worker.py#func:execute", fn, true)
	}
	assertReachable(t, g, "pkg/worker.py#var:VAL", "pkg/r3.py#func:dispatch_reimport_ref", true)
	assertReachable(t, g, "pkg/worker.py#var:VAL", "pkg/r3.py#func:dispatch_reexported_ref", true)

	// Dynamic ordering + conditional compound-statement rebind + destructuring rebind.
	wantPlugins := []DeclID{"pkg/plugins/a.py#func:handle_a", "pkg/plugins/b.py#func:handle_b"}
	assertEdgeTargets(t, g, "pkg/dyn_order.py#var:selected", EdgeDynamicMinimal, wantPlugins)
	assertEdgeTargets(t, g, "pkg/dyn_order.py#func:self_rebind_rhs", EdgeDynamicMinimal, wantPlugins)
	assertReachable(t, g, "pkg/dyn_order.py#method:CustomLoader.import_module", "pkg/dyn_order.py#func:after_rebind", true)
	assertReachable(t, g, "pkg/dyn_cond.py#method:CustomLoader.import_module", "pkg/dyn_cond.py#func:dispatch_cond_rebind", true)
	assertReachable(t, g, "pkg/plugins/a.py#func:handle_a", "pkg/dyn_cond.py#func:dispatch_cond_rebind", true)
	assertReachable(t, g, "pkg/dyn_unpack.py#method:CustomLoader.import_module", "pkg/dyn_unpack.py#func:dispatch_unpack_rebind", true)
	assertReachable(t, g, "pkg/dyn_try.py#method:CustomLoader.import_module", "pkg/dyn_try.py#func:dispatch_try_rebind", true)
	assertReachable(t, g, "pkg/r3.py#method:B.execute", "pkg/dyn_try.py#func:test_local_import_return", true)
	for _, fn := range []DeclID{
		"pkg/dyn_order.py#func:after_rebind", "pkg/dyn_order.py#func:lambda_shadow",
		"pkg/dyn_order.py#func:comp_shadow", "pkg/dyn_order.py#func:multi_gen_comp",
		"pkg/dyn_unpack.py#func:dispatch_unpack_rebind",
	} {
		if g.Decls[fn].UndeclaredDynamic {
			t.Fatalf("%s must not be marked UndeclaredDynamic", fn)
		}
	}

	// Local factory shadowing module class A must NOT falsely narrow to A.execute; B.execute must stay reachable.
	for _, fn := range []DeclID{
		"pkg/r3.py#func:dispatch_local_factory",
		"pkg/r3.py#func:test_factory_return",
		"pkg/r3.py#method:FactoryHolder.run",
	} {
		assertEdgeTargets(t, g, fn, EdgeUnresolvedSameName, execCands)
		assertReachable(t, g, "pkg/r3.py#method:B.execute", fn, true)
	}
	assertReachable(t, g, "pkg/r3.py#method:B.execute", "pkg/r3.py#func:dispatch_factory_getattr", true)

	// Unions, branch reassignment, partial-unknown param/self-attr/fixture & nested/mod shadow.
	for _, fn := range []DeclID{"pkg/r3.py#func:dispatch_branch", "pkg/r3.py#func:dispatch_union_pipe", "pkg/r3.py#func:dispatch_union_typing"} {
		assertReachable(t, g, "pkg/r3.py#method:A.execute", fn, true)
		assertReachable(t, g, "pkg/r3.py#method:B.execute", fn, true)
	}
	for _, fn := range []DeclID{"pkg/r3.py#func:dispatch_param_branch", "pkg/r3.py#method:Holder.run", "tests/test_nested_base.py#test:test_fixture_any"} {
		assertReachable(t, g, "pkg/r3.py#method:A.execute", fn, true)
		assertEdgeTargets(t, g, fn, EdgeUnresolvedSameName, execCands)
	}
	assertEdgeTargets(t, g, "pkg/r3.py#func:dispatch_param_shadows_mod", EdgeUnresolvedSameName, execCands)
	assertEdgeTargets(t, g, "pkg/r3.py#func:dispatch_nested_shadow", EdgeUnresolvedSameName, execCands)

	// Nested base class Child(Outer.Base) resolves MRO and propagates edits; unresolved local base stays unresolved.
	assertReachable(t, g, "tests/test_nested_base.py#method:Outer.Base.execute", "tests/test_nested_base.py#test:test_child", true)
	assertEdgeTargets(t, g, "tests/test_nested_base.py#test:test_unknown_base", EdgeUnresolvedSameName, execCands)
	writePyFiles(t, root, map[string]string{"tests/test_nested_base.py": scopedBindingsFixtureFiles("2")["tests/test_nested_base.py"]})
	g2 := buildPythonGraph(t, root, cacheDir, nil, nil)
	if changed := ChangedDecls(g, g2, []string{"tests/test_nested_base.py"}); !Reachable(g2, changed)["tests/test_nested_base.py#test:test_child"] {
		t.Fatalf("Outer.Base.execute edit must reach test_child, changed=%v", changed)
	}
}

func globalBaseAndCondFixtures(bodyRet, methodRet string) map[string]string {
	feat := "from pkg.worker import execute\nENABLED = True\nif ENABLED:\n" +
		"    def test_feature():\n        return execute() + " + bodyRet + "\n" +
		"def test_unrelated():\n    return 1\n" +
		"class TestCond:\n    if ENABLED:\n        def test_method(self):\n            return execute() + " + methodRet + "\n" +
		"    def test_plain(self):\n        return 2\n"
	return map[string]string{
		"pkg/__init__.py": "",
		"pkg/worker.py":   "def execute(): return 1\n",
		"pkg/a.py":        "class Base:\n    def execute(self): return 'a'\n",
		"pkg/b.py":        "class Base:\n    def execute(self): return 'b'\n",
		"pkg/child.py": "from .a import Base\nclass Child(Base): pass\nclass OuterA:\n    class Nested(Base): pass\n" +
			"from .b import Base\nclass ChildB(Base): pass\nclass OuterB:\n    class Nested(Base): pass\n" +
			"class OuterSibling:\n    class InnerBase:\n        def execute(self): return 'sib'\n" +
			"    Alias = InnerBase\n    class InnerSub(InnerBase): pass\n    class InnerAliasSub(Alias): pass\n    Alias = Base\n",
		"pkg/alias_base.py": "from . import a as mod_a, b as mod_b\nfrom .a import Base as A\nfrom .b import Base as B\n" +
			"Base = A\nclass ChildAlias(Base): pass\nBase = B\n" +
			"AttrBase = mod_a.Base\nclass ChildAttrAlias(AttrBase): pass\nAttrBase = mod_b.Base\n" +
			"AnnBare: type = A\nclass ChildAnnBare(AnnBare): pass\nAnnBare = B\n" +
			"AnnSub: type[B] = A\nclass ChildAnnSub(AnnSub): pass\nExportedAnn: type = A\n" +
			"FLAG = True\nif FLAG:\n    CondAnn: type = A\nclass ChildCondAnn(CondAnn): pass\n" +
			"class LocalBase:\n    def execute(self): return 'local'\nclass ChildLocal(LocalBase): pass\nLocalBase = B\n" +
			"class OuterAlias:\n    Alias = A\n    class Nested(Alias): pass\n    Alias = B\n" +
			"    AnnAlias: type = A\n    class NestedAnn(AnnAlias): pass\n    AnnAlias = B\n    AttrAnn: type = A\n" +
			"class ChildOuterAttrAnn(OuterAlias.AttrAnn): pass\n" +
			"class Registry:\n    def __init__(self):\n        self.base: type[object] = A\nregistry = Registry()\nclass ChildRegistry(registry.base): pass\n" +
			"def get_base() -> type[object]:\n    return A\nclass ChildFactory(get_base()): pass\n" +
			"def opaque_base() -> type[object]:\n    return make_base()\nclass ChildOpaque(opaque_base()): pass\n",
		"pkg/global_scope.py": "class A:\n    def execute(self): return 'a'\nclass B:\n    def execute(self): return 'b'\nobj = B()\n" +
			"def dispatch_global():\n    obj = A()\n    def inner():\n        global obj\n        return obj.execute()\n    return inner()\n" +
			"def dispatch_deep_global():\n    obj = A()\n    def mid():\n        global obj\n        def deep(): return obj.execute()\n        return deep()\n    return mid()\n" +
			"def dispatch_closure():\n    obj = A()\n    def inner(): return obj.execute()\n    return inner()\n" +
			"try:\n    from .worker import execute as opt_work\nexcept ImportError:\n    def opt_work(): return 2\ndef call_opt(): return opt_work()\n",
		"tests/test_feature.py": feat,
		"tests/test_child.py": "from pkg.child import Child, ChildB, OuterA, OuterB, OuterSibling\n" +
			"from pkg.alias_base import ChildAlias, ChildAttrAlias, ChildAnnBare, ChildAnnSub, ChildCondAnn, ChildLocal, OuterAlias, ChildOuterAttrAnn, ExportedAnn\n" +
			"from pkg.alias_base import ChildRegistry, ChildFactory, ChildOpaque\nimport pytest\n@pytest.fixture\ndef svc() -> object:\n    return Child()\n" +
			"def test_registry_attr(): return ChildRegistry().execute()\ndef test_factory_ret(): return ChildFactory().execute()\n" +
			"def test_fixture_val(svc): return svc.execute()\ndef test_opaque(): return ChildOpaque().execute()\n" +
			"class ChildImportedAnn(ExportedAnn): pass\n" +
			"def test_a(): return Child().execute()\ndef test_b(): return ChildB().execute()\n" +
			"def test_na(): return OuterA.Nested().execute()\ndef test_nb(): return OuterB.Nested().execute()\n" +
			"def test_sib(): return OuterSibling.InnerSub().execute()\ndef test_sib_alias(): return OuterSibling.InnerAliasSub().execute()\n" +
			"def test_var_alias(): return ChildAlias().execute()\ndef test_attr_alias(): return ChildAttrAlias().execute()\n" +
			"def test_ann_bare(): return ChildAnnBare().execute()\ndef test_ann_sub(): return ChildAnnSub().execute()\n" +
			"def test_cond_ann(): return ChildCondAnn().execute()\ndef test_nested_ann(): return OuterAlias.NestedAnn().execute()\n" +
			"def test_outer_attr_ann(): return ChildOuterAttrAnn().execute()\ndef test_imported_ann(): return ChildImportedAnn().execute()\n" +
			"def test_local_rebound(): return ChildLocal().execute()\ndef test_nested_alias(): return OuterAlias.Nested().execute()\n",
	}
}

func testPythonGlobalBaseMROAndConditionalDecls(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, globalBaseAndCondFixtures("0", "0"))
	g := buildPythonGraph(t, root, cacheDir, nil, nil)

	// 1) Nested global skips outer local A() and links global B.execute; closure still links A.execute.
	assertReachable(t, g, "pkg/global_scope.py#method:B.execute", "pkg/global_scope.py#func:dispatch_global", true)
	assertReachable(t, g, "pkg/global_scope.py#method:A.execute", "pkg/global_scope.py#func:dispatch_global", false)
	assertReachable(t, g, "pkg/global_scope.py#method:B.execute", "pkg/global_scope.py#func:dispatch_deep_global", true)
	assertReachable(t, g, "pkg/global_scope.py#method:A.execute", "pkg/global_scope.py#func:dispatch_deep_global", false)
	assertReachable(t, g, "pkg/global_scope.py#method:A.execute", "pkg/global_scope.py#func:dispatch_closure", true)

	// 2) Class bases preserve definition-time bindings across re-imports, var aliases, class rebinds, and nested aliases.
	for _, tc := range []struct {
		want, unwant, test DeclID
	}{
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_a"},
		{"pkg/b.py#method:Base.execute", "pkg/a.py#method:Base.execute", "tests/test_child.py#test:test_b"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_na"},
		{"pkg/b.py#method:Base.execute", "pkg/a.py#method:Base.execute", "tests/test_child.py#test:test_nb"},
		{"pkg/child.py#method:OuterSibling.InnerBase.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_sib"},
		{"pkg/child.py#method:OuterSibling.InnerBase.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_sib_alias"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_var_alias"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_attr_alias"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_ann_bare"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_ann_sub"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_cond_ann"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_nested_ann"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_outer_attr_ann"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_imported_ann"},
		{"pkg/alias_base.py#method:LocalBase.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_local_rebound"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_nested_alias"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_registry_attr"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_factory_ret"},
		{"pkg/a.py#method:Base.execute", "pkg/b.py#method:Base.execute", "tests/test_child.py#test:test_fixture_val"},
	} {
		assertReachable(t, g, tc.want, tc.test, true)
		assertReachable(t, g, tc.unwant, tc.test, false)
	}
	// A base whose runtime value is unknown and annotated type[object] stays unresolved (same-name fallback), not external.
	if got := filterContains(g.Forward["tests/test_child.py#test:test_opaque"], EdgeUnresolvedSameName, "pkg/a.py#method:Base.execute"); len(got) < 2 {
		t.Fatalf("test_opaque must keep same-name fallback to every execute, got %v", got)
	}
	annTests := []DeclID{
		"tests/test_child.py#test:test_ann_bare", "tests/test_child.py#test:test_ann_sub",
		"tests/test_child.py#test:test_cond_ann", "tests/test_child.py#test:test_nested_ann",
		"tests/test_child.py#test:test_outer_attr_ann", "tests/test_child.py#test:test_imported_ann",
		"tests/test_child.py#test:test_registry_attr", "tests/test_child.py#test:test_factory_ret", "tests/test_child.py#test:test_fixture_val",
	}
	for _, fn := range annTests {
		assertEdgeTargets(t, g, fn, EdgeUnresolvedSameName, nil)
	}

	// 3) Conditional & try/except defs/methods/tests extract as DeclTest/DeclFunc without leaking into <init>.
	ft := g.Decls["tests/test_feature.py#test:test_feature"]
	mt := g.Decls["tests/test_feature.py#test:TestCond.test_method"]
	if ft.Kind != DeclTest || ft.Runner != "pytest" || ft.TestCase != "test_feature" {
		t.Fatalf("unexpected conditional test decl: %+v", ft)
	}
	if mt.Kind != DeclTest || mt.Runner != "pytest" || mt.TestCase != "TestCond::test_method" {
		t.Fatalf("unexpected conditional class test decl: %+v", mt)
	}
	assertReachable(t, g, "pkg/worker.py#func:execute", ft.ID, true)
	assertReachable(t, g, "pkg/worker.py#func:execute", mt.ID, true)
	assertReachable(t, g, "pkg/worker.py#func:execute", "tests/test_feature.py#test:test_unrelated", false)
	assertReachable(t, g, "pkg/worker.py#func:execute", "tests/test_feature.py#test:TestCond.test_plain", false)
	assertReachable(t, g, "pkg/global_scope.py#func:opt_work", "pkg/global_scope.py#func:call_opt", true)
	assertReachable(t, g, "pkg/worker.py#func:execute", "pkg/global_scope.py#func:call_opt", true)

	// Editing conditional test/method body must NOT change <init> or pull unrelated tests; editing a.Base.execute reaches annotated aliases.
	writePyFiles(t, root, map[string]string{
		"tests/test_feature.py": globalBaseAndCondFixtures("1", "2")["tests/test_feature.py"],
		"pkg/a.py":              "class Base:\n    def execute(self): return 'a2'\n",
	})
	g2 := buildPythonGraph(t, root, cacheDir, nil, nil)
	changed := ChangedDecls(g, g2, []string{"tests/test_feature.py"})
	if slices.Contains(changed, "tests/test_feature.py#init:<init>") || Reachable(g2, changed)["tests/test_feature.py#test:test_unrelated"] {
		t.Fatalf("conditional body edit leaked to <init>/test_unrelated: changed=%v", changed)
	}
	aReach := Reachable(g2, ChangedDecls(g, g2, []string{"pkg/a.py"}))
	for _, fn := range annTests {
		if !aReach[fn] {
			t.Fatalf("a.Base.execute edit did not reach %s: %v", fn, aReach)
		}
	}
}

func testPythonStringRefsAndJSONDiff(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writePyFiles(t, root, map[string]string{
		"pkg/i18n.py": "def show_usage(t): return t('cli.usage')\ndef show_status(t): return t('cli.status')\n",
	})
	baseJSON := map[string]map[string]string{"lang/en.json": parseJSONKeys([]byte(`{"cli":{"usage":"v1","status":"ok"}}`))}
	candJSON := map[string]map[string]string{"lang/en.json": parseJSONKeys([]byte(`{"cli":{"usage":"v2","status":"ok"}}`))}
	g1 := buildPythonGraph(t, root, cacheDir, baseJSON, nil)
	g2 := buildPythonGraph(t, root, cacheDir, candJSON, nil)

	if !slices.Equal(g1.StringRefs["cli.usage"], []DeclID{"pkg/i18n.py#func:show_usage"}) {
		t.Fatalf("StringRefs[cli.usage] = %v, want [pkg/i18n.py#func:show_usage]", g1.StringRefs["cli.usage"])
	}
	if changed := ChangedDecls(g1, g2, []string{"lang/en.json"}); !slices.Equal(changed, []DeclID{"pkg/i18n.py#func:show_usage"}) {
		t.Fatalf("JSON key ChangedDecls = %v, want [pkg/i18n.py#func:show_usage]", changed)
	}
}

func buildPythonGraph(t *testing.T, root, cacheDir string, jsonKeys map[string]map[string]string, resolver UnresolvedResolver) *Graph {
	t.Helper()
	files := discoverPyFiles(t, root)
	out, err := analyzePython(context.Background(), root, files, newDiskCache(cacheDir), BuildOptions{Resolver: resolver})
	if err != nil {
		t.Fatalf("analyzePython: %v", err)
	}
	g, err := assembleGraph(context.Background(), len(files), jsonKeys, 0, resolver, out)
	if err != nil {
		t.Fatalf("assembleGraph: %v", err)
	}
	return g
}

func assertReachable(t *testing.T, g *Graph, seed, target DeclID, want bool) {
	t.Helper()
	if got := Reachable(g, []DeclID{seed})[target]; got != want {
		t.Fatalf("Reachable(%s)[%s] = %v, want %v", seed, target, got, want)
	}
}
