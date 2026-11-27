package codegraph

import (
	"context"
	"reflect"
	"testing"
)

type stubResolver struct {
	calls int
	reply map[string][]DeclID
}

func (r *stubResolver) Resolve(_ context.Context, _ []UnresolvedSite) (map[string][]DeclID, error) {
	r.calls++
	return r.reply, nil
}

func TestGraphDiffAndReachable(t *testing.T) {
	t.Run("decl_lifecycle_pure_types_and_deleted_callers", testDeclDiffLifecycle)
	t.Run("json_string_refs_selection", testJSONStringRefs)
	t.Run("unresolved_nil_and_non_nil_resolver", testUnresolvedResolution)
	t.Run("parse_theora_calls_directives", testParseCallsDirectives)
	t.Run("dynamic_declared_and_minimal_fallback", testDynamicDeclaredAndMinimal)
	t.Run("dynamic_directive_negation_init_and_module_scope", testDynamicDirectiveBoundaries)
	t.Run("file_patterns_braces_negation_and_assets", testFilePatternsDiff)
	t.Run("reachable_nil_cycle_and_reverse_bfs", testReachableBasics)
}

func testDeclDiffLifecycle(t *testing.T) {
	baseGraph := mustAssemble(t, nil, nil, langOutput{
		Decls: []Decl{
			{ID: "pkg/a.go#func:Keep", File: "pkg/a.go", Language: "go", Kind: DeclFunc, Name: "Keep", BodyHash: "h-keep"},
			{ID: "pkg/a.go#func:Mod", File: "pkg/a.go", Language: "go", Kind: DeclFunc, Name: "Mod", BodyHash: "h-mod-1"},
			{ID: "pkg/a.go#method:S.Run", File: "pkg/a.go", Language: "go", Kind: DeclMethod, Name: "Run", Receiver: "S", BodyHash: "h-run-1"},
			{ID: "pkg/a.go#func:Deleted", File: "pkg/a.go", Language: "go", Kind: DeclFunc, Name: "Deleted", BodyHash: "h-del"},
			{ID: "pkg/a.go#init:<init>", File: "pkg/a.go", Language: "go", Kind: DeclInit, Name: "<init>", BodyHash: "h-init-1"},
			{ID: "pkg/a.go#type:PureIface", File: "pkg/a.go", Language: "go", Kind: DeclType, Name: "PureIface", BodyHash: "", SigHash: "sig-1"},
			{ID: "pkg/a.go#type:DeletedPure", File: "pkg/a.go", Language: "go", Kind: DeclType, Name: "DeletedPure", BodyHash: "", SigHash: "sig-del"},
			{ID: "pkg/a.go#type:RuntimeStruct", File: "pkg/a.go", Language: "go", Kind: DeclType, Name: "RuntimeStruct", BodyHash: "h-struct-1"},
			{ID: "pkg/caller.go#func:UsesDeleted", File: "pkg/caller.go", Language: "go", Kind: DeclFunc, Name: "UsesDeleted", BodyHash: "h-caller"},
			{ID: "pkg/a_test.go#test:TestCaller", File: "pkg/a_test.go", Language: "go", Kind: DeclTest, Name: "TestCaller", BodyHash: "h-test-1", Runner: "go", TestCase: "TestCaller"},
			{ID: "pkg/a_test.go#test:TestUnrelated", File: "pkg/a_test.go", Language: "go", Kind: DeclTest, Name: "TestUnrelated", BodyHash: "h-test-u", Runner: "go", TestCase: "TestUnrelated"},
		},
		Edges: []Edge{
			{From: "pkg/caller.go#func:UsesDeleted", To: "pkg/a.go#func:Deleted", Kind: EdgeResolved},
			{From: "pkg/a_test.go#test:TestCaller", To: "pkg/caller.go#func:UsesDeleted", Kind: EdgeResolved},
		},
	})
	candGraph := mustAssemble(t, nil, nil, langOutput{
		Decls: []Decl{
			{ID: "pkg/a.go#func:Keep", File: "pkg/a.go", Language: "go", Kind: DeclFunc, Name: "Keep", BodyHash: "h-keep"},
			{ID: "pkg/a.go#func:Mod", File: "pkg/a.go", Language: "go", Kind: DeclFunc, Name: "Mod", BodyHash: "h-mod-2"},
			{ID: "pkg/a.go#func:Added", File: "pkg/a.go", Language: "go", Kind: DeclFunc, Name: "Added", BodyHash: "h-added"},
			{ID: "pkg/a.go#method:S.Run", File: "pkg/a.go", Language: "go", Kind: DeclMethod, Name: "Run", Receiver: "S", BodyHash: "h-run-2"},
			{ID: "pkg/a.go#init:<init>", File: "pkg/a.go", Language: "go", Kind: DeclInit, Name: "<init>", BodyHash: "h-init-2"},
			{ID: "pkg/a.go#type:PureIface", File: "pkg/a.go", Language: "go", Kind: DeclType, Name: "PureIface", BodyHash: "", SigHash: "sig-2"},
			{ID: "pkg/a.go#type:AddedPure", File: "pkg/a.go", Language: "go", Kind: DeclType, Name: "AddedPure", BodyHash: "", SigHash: "sig-new"},
			{ID: "pkg/a.go#type:RuntimeStruct", File: "pkg/a.go", Language: "go", Kind: DeclType, Name: "RuntimeStruct", BodyHash: "h-struct-2"},
			{ID: "pkg/caller.go#func:UsesDeleted", File: "pkg/caller.go", Language: "go", Kind: DeclFunc, Name: "UsesDeleted", BodyHash: "h-caller"},
			{ID: "pkg/a_test.go#test:TestCaller", File: "pkg/a_test.go", Language: "go", Kind: DeclTest, Name: "TestCaller", BodyHash: "h-test-1", Runner: "go", TestCase: "TestCaller"},
			{ID: "pkg/a_test.go#test:TestNew", File: "pkg/a_test.go", Language: "go", Kind: DeclTest, Name: "TestNew", BodyHash: "h-test-new", Runner: "go", TestCase: "TestNew"},
			{ID: "pkg/a_test.go#test:TestUnrelated", File: "pkg/a_test.go", Language: "go", Kind: DeclTest, Name: "TestUnrelated", BodyHash: "h-test-u", Runner: "go", TestCase: "TestUnrelated"},
		},
		Edges: []Edge{
			{From: "pkg/a_test.go#test:TestCaller", To: "pkg/caller.go#func:UsesDeleted", Kind: EdgeResolved},
		},
	})

	got := ChangedDecls(baseGraph, candGraph, []string{"pkg/a.go", "pkg/a_test.go"})
	want := []DeclID{
		"pkg/a.go#func:Added", "pkg/a.go#func:Deleted", "pkg/a.go#func:Mod",
		"pkg/a.go#init:<init>", "pkg/a.go#method:S.Run", "pkg/a.go#type:RuntimeStruct",
		"pkg/a_test.go#test:TestNew", "pkg/caller.go#func:UsesDeleted",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ChangedDecls = %v\nwant         = %v", got, want)
	}
	reached := Reachable(candGraph, got)
	if !reached["pkg/a_test.go#test:TestCaller"] || reached["pkg/a_test.go#test:TestUnrelated"] {
		t.Fatalf("unexpected reachable set: %v", reached)
	}
}

func testJSONStringRefs(t *testing.T) {
	out := langOutput{
		Decls: []Decl{
			{ID: "cmd/cli.go#func:PrintUsage", File: "cmd/cli.go", Language: "go", Kind: DeclFunc, Name: "PrintUsage", BodyHash: "h1"},
			{ID: "cmd/cli.go#func:PrintStatus", File: "cmd/cli.go", Language: "go", Kind: DeclFunc, Name: "PrintStatus", BodyHash: "h2"},
			{ID: "cmd/cli.go#func:PrintLeaf", File: "cmd/cli.go", Language: "go", Kind: DeclFunc, Name: "PrintLeaf", BodyHash: "h3"},
			{ID: "cmd/cli.go#func:PrintRemoved", File: "cmd/cli.go", Language: "go", Kind: DeclFunc, Name: "PrintRemoved", BodyHash: "h4"},
		},
		StringRefs: map[string][]DeclID{
			"cli.usage": {"cmd/cli.go#func:PrintUsage"},
			"usage":     {"cmd/cli.go#func:PrintLeaf"},
			"status":    {"cmd/cli.go#func:PrintStatus"},
			"removed":   {"cmd/cli.go#func:PrintRemoved"},
		},
	}
	baseJSON := map[string]map[string]string{
		"core/lang/en/cli.json": parseJSONKeys([]byte(`{"cli":{"usage":"v1"},"status":"ok","removed":"old"}`)),
	}
	candJSON := map[string]map[string]string{
		"core/lang/en/cli.json": parseJSONKeys([]byte(`{"cli":{"usage":"v2"},"status":"ok"}`)),
	}
	baseGraph := mustAssemble(t, baseJSON, nil, out)
	candGraph := mustAssemble(t, candJSON, nil, out)

	got := ChangedDecls(baseGraph, candGraph, []string{"core/lang/en/cli.json"})
	want := []DeclID{"cmd/cli.go#func:PrintLeaf", "cmd/cli.go#func:PrintRemoved", "cmd/cli.go#func:PrintUsage"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON ChangedDecls = %v, want %v", got, want)
	}
}

func testUnresolvedResolution(t *testing.T) {
	out := langOutput{
		Decls: []Decl{
			{ID: "pkg/caller.go#func:Call", File: "pkg/caller.go", Language: "go", Kind: DeclFunc, Name: "Call", BodyHash: "h1"},
			{ID: "pkg/a.go#func:Helper", File: "pkg/a.go", Language: "go", Kind: DeclFunc, Name: "Helper", BodyHash: "h2"},
			{ID: "pkg/b.go#method:S.Helper", File: "pkg/b.go", Language: "go", Kind: DeclMethod, Name: "Helper", Receiver: "S", BodyHash: "h3"},
			{ID: "pkg/t.go#type:Helper", File: "pkg/t.go", Language: "go", Kind: DeclType, Name: "Helper", BodyHash: ""},
			{ID: "pkg/v.go#var:Helper", File: "pkg/v.go", Language: "go", Kind: DeclVar, Name: "Helper", BodyHash: "h4"},
			{ID: "web/a.ts#func:Helper", File: "web/a.ts", Language: "ts", Kind: DeclFunc, Name: "Helper", BodyHash: "h5"},
			{ID: "pkg/c.go#func:Other", File: "pkg/c.go", Language: "go", Kind: DeclFunc, Name: "Other", BodyHash: "h6"},
		},
		Unresolved: []UnresolvedSite{
			{Site: "pkg/caller.go:10", From: "pkg/caller.go#func:Call", Language: "go", Name: "Helper"},
			{Site: "pkg/caller.go:12", From: "pkg/caller.go#func:Call", Language: "go", Name: "Other"},
		},
	}

	gNil := mustAssemble(t, nil, nil, out)
	if gNil.Stats.UnresolvedSites != 2 || gNil.Stats.ResolvedEdges != 0 {
		t.Fatalf("nil resolver stats = %+v", gNil.Stats)
	}
	wantNil := []Edge{
		{From: "pkg/caller.go#func:Call", To: "pkg/a.go#func:Helper", Kind: EdgeUnresolvedSameName, Site: "pkg/caller.go:10"},
		{From: "pkg/caller.go#func:Call", To: "pkg/b.go#method:S.Helper", Kind: EdgeUnresolvedSameName, Site: "pkg/caller.go:10"},
		{From: "pkg/caller.go#func:Call", To: "pkg/c.go#func:Other", Kind: EdgeUnresolvedSameName, Site: "pkg/caller.go:12"},
	}
	if !reflect.DeepEqual(gNil.Forward["pkg/caller.go#func:Call"], wantNil) {
		t.Fatalf("nil resolver edges = %+v\nwant               = %+v", gNil.Forward["pkg/caller.go#func:Call"], wantNil)
	}

	res := &stubResolver{reply: map[string][]DeclID{"pkg/caller.go:10": {"pkg/a.go#func:Helper"}}}
	gRes := mustAssemble(t, nil, res, out)
	if res.calls != 1 || gRes.Stats.ResolvedEdges != 1 || gRes.Stats.UnresolvedSites != 1 {
		t.Fatalf("resolver calls=%d stats=%+v", res.calls, gRes.Stats)
	}
	wantRes := []Edge{
		{From: "pkg/caller.go#func:Call", To: "pkg/a.go#func:Helper", Kind: EdgeResolved, Site: "pkg/caller.go:10"},
		{From: "pkg/caller.go#func:Call", To: "pkg/c.go#func:Other", Kind: EdgeUnresolvedSameName, Site: "pkg/caller.go:12"},
	}
	if !reflect.DeepEqual(gRes.Forward["pkg/caller.go#func:Call"], wantRes) {
		t.Fatalf("resolver edges = %+v\nwant           = %+v", gRes.Forward["pkg/caller.go#func:Call"], wantRes)
	}
}

func testParseCallsDirectives(t *testing.T) {
	got := parseCallsDirectives([]string{
		"//theora:calls handlers/**  !handlers/private/**  handlers/**",
		"// theora:calls Server.Run",
		"#theora:calls py/mod.py#func:exec_task",
		"# theora:calls LocalHelper",
		"// normal comment mentioning theora:calls ignored",
		"//theora:calls_other ignored",
		"/*\n * theora:calls pkg/{a,b}.go\n */",
	})
	want := []string{
		"handlers/**", "!handlers/private/**", "handlers/**", "Server.Run",
		"py/mod.py#func:exec_task", "LocalHelper", "pkg/{a,b}.go",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseCallsDirectives = %v, want %v", got, want)
	}
}

func testDynamicDeclaredAndMinimal(t *testing.T) {
	g := mustAssemble(t, nil, nil, langOutput{
		Decls: []Decl{
			{ID: "app/dispatch.go#func:Declared", File: "app/dispatch.go", Language: "go", Kind: DeclFunc, Name: "Declared", BodyHash: "h1"},
			{ID: "app/dispatch.go#func:UndeclaredRecv", File: "app/dispatch.go", Language: "go", Kind: DeclFunc, Name: "UndeclaredRecv", BodyHash: "h2"},
			{ID: "app/dispatch.go#func:UndeclaredDir", File: "app/dispatch.go", Language: "go", Kind: DeclFunc, Name: "UndeclaredDir", BodyHash: "h3"},
			{ID: "app/local.go#method:Server.Run", File: "app/local.go", Language: "go", Kind: DeclMethod, Name: "Run", Receiver: "Server", BodyHash: "h4"},
			{ID: "handlers/a.go#func:Alpha", File: "handlers/a.go", Language: "go", Kind: DeclFunc, Name: "Alpha", BodyHash: "h5"},
			{ID: "handlers/b.go#func:Beta", File: "handlers/b.go", Language: "go", Kind: DeclFunc, Name: "Beta", BodyHash: "h6"},
			{ID: "handlers/c.go#func:Gamma", File: "handlers/c.go", Language: "go", Kind: DeclFunc, Name: "Gamma", BodyHash: "h7"},
		},
		DynamicSites: []dynamicSite{
			{From: "app/dispatch.go#func:Declared", Site: "app/dispatch.go:15", Declared: parseCallsDirectives([]string{"//theora:calls handlers/{a,b}.go Server.Run"})},
			{From: "app/dispatch.go#func:UndeclaredRecv", Site: "app/dispatch.go:25", Fallbacks: []DeclID{"app/local.go#method:Server.Run"}},
			{From: "app/dispatch.go#func:UndeclaredDir", Site: "app/dispatch.go:35"},
		},
	})
	if g.Stats.UndeclaredDynamicSites != 2 || g.Decls["app/dispatch.go#func:Declared"].UndeclaredDynamic {
		t.Fatalf("unexpected dynamic stats=%+v declared=%+v", g.Stats, g.Decls["app/dispatch.go#func:Declared"])
	}
	if !g.Decls["app/dispatch.go#func:UndeclaredRecv"].UndeclaredDynamic || !g.Decls["app/dispatch.go#func:UndeclaredDir"].UndeclaredDynamic {
		t.Fatal("undeclared callers must set UndeclaredDynamic")
	}
	wantDeclared := []Edge{
		{From: "app/dispatch.go#func:Declared", To: "app/local.go#method:Server.Run", Kind: EdgeDynamicDeclared, Site: "app/dispatch.go:15"},
		{From: "app/dispatch.go#func:Declared", To: "handlers/a.go#func:Alpha", Kind: EdgeDynamicDeclared, Site: "app/dispatch.go:15"},
		{From: "app/dispatch.go#func:Declared", To: "handlers/b.go#func:Beta", Kind: EdgeDynamicDeclared, Site: "app/dispatch.go:15"},
	}
	if !reflect.DeepEqual(g.Forward["app/dispatch.go#func:Declared"], wantDeclared) {
		t.Fatalf("declared edges = %+v\nwant           = %+v", g.Forward["app/dispatch.go#func:Declared"], wantDeclared)
	}
	wantMinimalRecv := []Edge{
		{From: "app/dispatch.go#func:UndeclaredRecv", To: "app/local.go#method:Server.Run", Kind: EdgeDynamicMinimal, Site: "app/dispatch.go:25"},
	}
	if !reflect.DeepEqual(g.Forward["app/dispatch.go#func:UndeclaredRecv"], wantMinimalRecv) {
		t.Fatalf("minimal recv edges = %+v, want %+v", g.Forward["app/dispatch.go#func:UndeclaredRecv"], wantMinimalRecv)
	}
	for _, e := range g.Forward["app/dispatch.go#func:UndeclaredDir"] {
		if e.Kind != EdgeDynamicMinimal || e.To == "handlers/a.go#func:Alpha" || e.To == "handlers/c.go#func:Gamma" {
			t.Fatalf("unexpected dir minimal edge: %+v", e)
		}
	}
}

func testDynamicDirectiveBoundaries(t *testing.T) {
	t.Run("negation_and_reinclusion", testDynamicDirectiveNegation)
	t.Run("runtime_init_module_path_glob", testDynamicInitModuleGlob)
	t.Run("local_name_respects_python_and_ts_module_scope", testDynamicLocalModuleScope)
}

func testDynamicDirectiveNegation(t *testing.T) {
	decls := []Decl{
		{ID: "app/run.go#func:Negated", File: "app/run.go", Language: "go", Kind: DeclFunc, Name: "Negated", BodyHash: "h1"},
		{ID: "app/run.go#func:Reincluded", File: "app/run.go", Language: "go", Kind: DeclFunc, Name: "Reincluded", BodyHash: "h2"},
		{ID: "app/run.go#func:NegationOnly", File: "app/run.go", Language: "go", Kind: DeclFunc, Name: "NegationOnly", BodyHash: "h5"},
		{ID: "handlers/pub.go#func:Pub", File: "handlers/pub.go", Language: "go", Kind: DeclFunc, Name: "Pub", BodyHash: "h3"},
		{ID: "handlers/private/sec.go#func:Sec", File: "handlers/private/sec.go", Language: "go", Kind: DeclFunc, Name: "Sec", BodyHash: "h4"},
		{ID: "handlers/pure.go#type:PureIface", File: "handlers/pure.go", Language: "go", Kind: DeclType, Name: "PureIface", BodyHash: ""},
	}
	g := mustAssemble(t, nil, nil, langOutput{
		Decls: decls,
		DynamicSites: []dynamicSite{
			{From: "app/run.go#func:Negated", Site: "app/run.go:10", Declared: parseCallsDirectives([]string{"//theora:calls handlers/** !handlers/private/**"})},
			{From: "app/run.go#func:Reincluded", Site: "app/run.go:20", Declared: parseCallsDirectives([]string{"//theora:calls handlers/** !handlers/private/** handlers/**"})},
			{From: "app/run.go#func:NegationOnly", Site: "app/run.go:30", Declared: parseCallsDirectives([]string{"//theora:calls !handlers/private/** !app/**"})},
		},
	})
	wantNeg := []Edge{{From: "app/run.go#func:Negated", To: "handlers/pub.go#func:Pub", Kind: EdgeDynamicDeclared, Site: "app/run.go:10"}}
	if !reflect.DeepEqual(g.Forward["app/run.go#func:Negated"], wantNeg) {
		t.Fatalf("negated dynamic edges = %+v, want %+v", g.Forward["app/run.go#func:Negated"], wantNeg)
	}
	wantRein := []Edge{
		{From: "app/run.go#func:Reincluded", To: "handlers/private/sec.go#func:Sec", Kind: EdgeDynamicDeclared, Site: "app/run.go:20"},
		{From: "app/run.go#func:Reincluded", To: "handlers/pub.go#func:Pub", Kind: EdgeDynamicDeclared, Site: "app/run.go:20"},
	}
	if !reflect.DeepEqual(g.Forward["app/run.go#func:Reincluded"], wantRein) {
		t.Fatalf("reincluded dynamic edges = %+v, want %+v", g.Forward["app/run.go#func:Reincluded"], wantRein)
	}
	// Negation-only directive must follow shared matcher semantics (include Pub, exclude Sec and PureIface).
	wantNegOnly := []Edge{{From: "app/run.go#func:NegationOnly", To: "handlers/pub.go#func:Pub", Kind: EdgeDynamicDeclared, Site: "app/run.go:30"}}
	if !reflect.DeepEqual(g.Forward["app/run.go#func:NegationOnly"], wantNegOnly) {
		t.Fatalf("negation-only dynamic edges = %+v, want %+v", g.Forward["app/run.go#func:NegationOnly"], wantNegOnly)
	}
}

func testDynamicInitModuleGlob(t *testing.T) {
	makeOut := func(initHash string) langOutput {
		return langOutput{
			Decls: []Decl{
				{ID: "app/loader.py#func:load", File: "app/loader.py", Language: "python", Kind: DeclFunc, Name: "load", BodyHash: "h-load"},
				{ID: "app/test_loader.py#test:test_load", File: "app/test_loader.py", Language: "python", Kind: DeclTest, Name: "test_load", BodyHash: "h-t", Runner: "pytest", TestCase: "test_load"},
				{ID: "plugins/config.py#init:<init>", File: "plugins/config.py", Language: "python", Kind: DeclInit, Name: "<init>", BodyHash: initHash},
				{ID: "plugins/config.py#var:SETTINGS", File: "plugins/config.py", Language: "python", Kind: DeclVar, Name: "SETTINGS", BodyHash: "h-var"},
				{ID: "plugins/config.py#type:Plugin", File: "plugins/config.py", Language: "python", Kind: DeclType, Name: "Plugin", BodyHash: "h-cls"},
				{ID: "plugins/types.ts#type:Pure", File: "plugins/types.ts", Language: "ts", Kind: DeclType, Name: "Pure", BodyHash: ""},
				{ID: "plugins/test_cfg.py#test:test_cfg", File: "plugins/test_cfg.py", Language: "python", Kind: DeclTest, Name: "test_cfg", BodyHash: "h-pt", Runner: "pytest", TestCase: "test_cfg"},
			},
			Edges: []Edge{{From: "app/test_loader.py#test:test_load", To: "app/loader.py#func:load", Kind: EdgeResolved}},
			DynamicSites: []dynamicSite{
				{From: "app/loader.py#func:load", Site: "app/loader.py:8", Declared: parseCallsDirectives([]string{"# theora:calls plugins/**"})},
			},
		}
	}
	baseGraph := mustAssemble(t, nil, nil, makeOut("h-init-1"))
	candGraph := mustAssemble(t, nil, nil, makeOut("h-init-2"))

	wantTargets := []Edge{
		{From: "app/loader.py#func:load", To: "plugins/config.py#init:<init>", Kind: EdgeDynamicDeclared, Site: "app/loader.py:8"},
		{From: "app/loader.py#func:load", To: "plugins/config.py#type:Plugin", Kind: EdgeDynamicDeclared, Site: "app/loader.py:8"},
		{From: "app/loader.py#func:load", To: "plugins/config.py#var:SETTINGS", Kind: EdgeDynamicDeclared, Site: "app/loader.py:8"},
	}
	if !reflect.DeepEqual(candGraph.Forward["app/loader.py#func:load"], wantTargets) {
		t.Fatalf("plugins/** dynamic edges = %+v\nwant                     = %+v", candGraph.Forward["app/loader.py#func:load"], wantTargets)
	}
	changed := ChangedDecls(baseGraph, candGraph, []string{"plugins/config.py"})
	reached := Reachable(candGraph, changed)
	if !reached["app/loader.py#func:load"] || !reached["app/test_loader.py#test:test_load"] {
		t.Fatalf("init change did not reach dynamic caller/test: changed=%v reached=%v", changed, reached)
	}
}

func testDynamicLocalModuleScope(t *testing.T) {
	g := mustAssemble(t, nil, nil, langOutput{
		Decls: []Decl{
			{ID: "pkg/a.py#func:call", File: "pkg/a.py", Language: "python", Kind: DeclFunc, Name: "call", BodyHash: "h1"},
			{ID: "pkg/a.py#func:helper", File: "pkg/a.py", Language: "python", Kind: DeclFunc, Name: "helper", BodyHash: "h2"},
			{ID: "pkg/b.py#func:helper", File: "pkg/b.py", Language: "python", Kind: DeclFunc, Name: "helper", BodyHash: "h3"},
			{ID: "web/a.ts#func:call", File: "web/a.ts", Language: "ts", Kind: DeclFunc, Name: "call", BodyHash: "h4"},
			{ID: "web/a.ts#func:helper", File: "web/a.ts", Language: "ts", Kind: DeclFunc, Name: "helper", BodyHash: "h5"},
			{ID: "web/b.ts#func:helper", File: "web/b.ts", Language: "ts", Kind: DeclFunc, Name: "helper", BodyHash: "h6"},
		},
		DynamicSites: []dynamicSite{
			{From: "pkg/a.py#func:call", Site: "pkg/a.py:5", Declared: parseCallsDirectives([]string{"# theora:calls helper"})},
			{From: "web/a.ts#func:call", Site: "web/a.ts:5", Declared: parseCallsDirectives([]string{"// theora:calls helper"})},
		},
	})
	wantPy := []Edge{{From: "pkg/a.py#func:call", To: "pkg/a.py#func:helper", Kind: EdgeDynamicDeclared, Site: "pkg/a.py:5"}}
	if !reflect.DeepEqual(g.Forward["pkg/a.py#func:call"], wantPy) {
		t.Fatalf("python local directive leaked to sibling module: %+v", g.Forward["pkg/a.py#func:call"])
	}
	wantTS := []Edge{{From: "web/a.ts#func:call", To: "web/a.ts#func:helper", Kind: EdgeDynamicDeclared, Site: "web/a.ts:5"}}
	if !reflect.DeepEqual(g.Forward["web/a.ts#func:call"], wantTS) {
		t.Fatalf("ts local directive leaked to sibling module: %+v", g.Forward["web/a.ts#func:call"])
	}
}

func testFilePatternsDiff(t *testing.T) {
	decls := []Decl{
		{ID: "web/src/routes.ts#var:Screens", File: "web/src/routes.ts", Language: "ts", Kind: DeclVar, Name: "Screens", BodyHash: "h1"},
		{ID: "web/src/theme.ts#init:<init>", File: "web/src/theme.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h2"},
		{ID: "web/src/worker.ts#var:WorkerRaw", File: "web/src/worker.ts", Language: "ts", Kind: DeclVar, Name: "WorkerRaw", BodyHash: "h3"},
		{ID: "web/src/old.ts#var:OldReader", File: "web/src/old.ts", Language: "ts", Kind: DeclVar, Name: "OldReader", BodyHash: "h4"},
		{ID: "web/src/reinclude.ts#var:Reincluded", File: "web/src/reinclude.ts", Language: "ts", Kind: DeclVar, Name: "Reincluded", BodyHash: "h5"},
	}
	baseGraph := mustAssemble(t, nil, nil, langOutput{
		Decls: decls,
		FilePatterns: map[DeclID][]string{
			"web/src/routes.ts#var:Screens":       {"web/src/screens/**/*.{ts,tsx}", "!web/src/screens/**/*.test.{ts,tsx}"},
			"web/src/theme.ts#init:<init>":        {"web/src/theme.css", "web/src/tokens.css"},
			"web/src/worker.ts#var:WorkerRaw":     {"public/push-worker.js"},
			"web/src/old.ts#var:OldReader":        {"assets/legacy.txt"},
			"web/src/reinclude.ts#var:Reincluded": {"assets/**", "!assets/private/**", "assets/**"},
		},
	})
	candGraph := mustAssemble(t, nil, nil, langOutput{
		Decls: decls,
		FilePatterns: map[DeclID][]string{
			"web/src/routes.ts#var:Screens":       {"web/src/screens/**/*.{ts,tsx}", "!web/src/screens/**/*.test.{ts,tsx}"},
			"web/src/theme.ts#init:<init>":        {"web/src/theme.css", "web/src/tokens.css"},
			"web/src/worker.ts#var:WorkerRaw":     {"public/push-worker.js"},
			"web/src/reinclude.ts#var:Reincluded": {"assets/**", "!assets/private/**", "assets/**"},
		},
	})

	if got := ChangedDecls(baseGraph, candGraph, []string{"web/src/screens/board.test.tsx"}); len(got) != 0 {
		t.Fatalf("negated glob matched unexpectedly: %v", got)
	}
	// Re-inclusion pattern ["assets/**", "!assets/private/**", "assets/**"] must survive assembleGraph.
	if got := ChangedDecls(baseGraph, candGraph, []string{"assets/private/a.txt"}); !reflect.DeepEqual(got, []DeclID{"web/src/reinclude.ts#var:Reincluded"}) {
		t.Fatalf("reincluded filePatterns ChangedDecls = %v, want [web/src/reinclude.ts#var:Reincluded]", got)
	}
	got := ChangedDecls(baseGraph, candGraph, []string{
		"web/src/screens/board.tsx", "web/src/tokens.css", "public/push-worker.js", "assets/legacy.txt",
	})
	want := []DeclID{
		"web/src/old.ts#var:OldReader", "web/src/reinclude.ts#var:Reincluded",
		"web/src/routes.ts#var:Screens", "web/src/theme.ts#init:<init>", "web/src/worker.ts#var:WorkerRaw",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filePatterns ChangedDecls = %v, want %v", got, want)
	}
}

func testReachableBasics(t *testing.T) {
	if got := Reachable(nil, []DeclID{"a"}); len(got) != 0 {
		t.Fatalf("Reachable(nil) = %v, want empty", got)
	}
	g := mustAssemble(t, nil, nil, langOutput{
		Decls: []Decl{
			{ID: "a#func:A", File: "a", Language: "go", Kind: DeclFunc, Name: "A", BodyHash: "1"},
			{ID: "b#func:B", File: "b", Language: "go", Kind: DeclFunc, Name: "B", BodyHash: "2"},
			{ID: "c#test:C", File: "c", Language: "go", Kind: DeclTest, Name: "C", BodyHash: "3"},
			{ID: "d#test:D", File: "d", Language: "go", Kind: DeclTest, Name: "D", BodyHash: "4"},
		},
		Edges: []Edge{
			{From: "b#func:B", To: "a#func:A", Kind: EdgeResolved},
			{From: "a#func:A", To: "b#func:B", Kind: EdgeResolved},
			{From: "c#test:C", To: "b#func:B", Kind: EdgeResolved},
		},
	})
	want := map[DeclID]bool{"a#func:A": true, "b#func:B": true, "c#test:C": true}
	if got := Reachable(g, []DeclID{"a#func:A"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("Reachable = %v, want %v", got, want)
	}
}

func mustAssemble(t *testing.T, jsonKeys map[string]map[string]string, resolver UnresolvedResolver, outs ...langOutput) *Graph {
	t.Helper()
	g, err := assembleGraph(context.Background(), 4, jsonKeys, 0, resolver, outs...)
	if err != nil {
		t.Fatalf("assembleGraph: %v", err)
	}
	return g
}
