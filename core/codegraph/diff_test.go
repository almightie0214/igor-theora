package codegraph

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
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
	t.Run("dynamic_resolved_empty_fallbacks_and_public_dir_filter", testDynamicResolvedEmptyAndPublicDir)
	t.Run("dynamic_directive_negation_init_and_module_scope", testDynamicDirectiveBoundaries)
	t.Run("file_patterns_braces_negation_and_assets", testFilePatternsDiff)
	t.Run("surviving_callers_high_fanout_diff", testSurvivingCallersHighFanout)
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

func testDynamicResolvedEmptyAndPublicDir(t *testing.T) {
	g := mustAssemble(t, nil, nil, langOutput{
		Decls: []Decl{
			{ID: "src/d.ts#func:load", File: "src/d.ts", Language: "ts", Kind: DeclFunc, Name: "load", BodyHash: "h1"},
			{ID: "src/d.ts#func:hidden", File: "src/d.ts", Language: "ts", Kind: DeclFunc, Name: "hidden", BodyHash: "h2"},
			{ID: "pkg/d.go#func:dispatch", File: "pkg/d.go", Language: "go", Kind: DeclFunc, Name: "dispatch", BodyHash: "h3"},
			{ID: "pkg/d.go#func:secret", File: "pkg/d.go", Language: "go", Kind: DeclFunc, Name: "secret", BodyHash: "h4"},
			{ID: "pkg/d.go#func:Public", File: "pkg/d.go", Language: "go", Kind: DeclFunc, Name: "Public", BodyHash: "h5"},
			{ID: "py/d.py#func:_load", File: "py/d.py", Language: "python", Kind: DeclFunc, Name: "_load", BodyHash: "h6"},
			{ID: "py/d.py#func:_hidden", File: "py/d.py", Language: "python", Kind: DeclFunc, Name: "_hidden", BodyHash: "h7"},
		},
		DynamicSites: []dynamicSite{
			{From: "src/d.ts#func:load", Site: "src/d.ts:1", Fallbacks: nil, FallbacksResolved: true},
			{From: "pkg/d.go#func:dispatch", Site: "pkg/d.go:1"},
			{From: "py/d.py#func:_load", Site: "py/d.py:1"},
		},
	})
	if g.Stats.UndeclaredDynamicSites != 3 {
		t.Fatalf("UndeclaredDynamicSites = %d, want 3", g.Stats.UndeclaredDynamicSites)
	}
	if got := g.Forward["src/d.ts#func:load"]; len(got) != 0 {
		t.Fatalf("FallbacksResolved empty set widened to %+v", got)
	}
	wantGo := []Edge{{From: "pkg/d.go#func:dispatch", To: "pkg/d.go#func:Public", Kind: EdgeDynamicMinimal, Site: "pkg/d.go:1"}}
	if !reflect.DeepEqual(g.Forward["pkg/d.go#func:dispatch"], wantGo) {
		t.Fatalf("Go default dir fallback leaked unexported: %+v", g.Forward["pkg/d.go#func:dispatch"])
	}
	if got := g.Forward["py/d.py#func:_load"]; len(got) != 0 {
		t.Fatalf("Python default dir fallback leaked _hidden: %+v", got)
	}
}

func TestBuildGoalReviewRegressions(t *testing.T) {
	t.Run("ts_and_go_runtime_import_and_reexport_changes", testBuildRuntimeImportChanges)
	t.Run("runtime_export_order_and_go_embed_all_option", testBuildRuntimeOrderAndEmbedAll)
	t.Run("ts_and_python_pure_decl_init_bind_order", testBuildPureDeclInitOrder)
	t.Run("ts_class_expr_and_go_var_init_order", testBuildTSClassExprAndGoVarInitOrder)
	t.Run("ts_destructured_getter_and_computed_key_init_order", testBuildTSDestructuredGetterInitOrder)
	t.Run("go_cross_file_and_append_init_order", testBuildGoCrossFileAndAppendInitOrder)
	t.Run("undeclared_dynamic_empty_and_private_isolation", testBuildDynamicMinimalIsolation)
	t.Run("ts_ordered_pattern_reinclusion_in_build", testBuildTSPatternReinclusion)
}

func testBuildRuntimeImportChanges(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod":                  "module example.com/impchg\n\ngo 1.26\n",
		"go/a/a.go":               "package a\nfunc Run() string { return \"a\" }\n",
		"go/b/b.go":               "package b\nfunc Run() string { return \"b\" }\n",
		"go/side/side.go":         "package side\nvar InitCount = 0\nfunc init() { InitCount++ }\n",
		"go/side2/side2.go":       "package side2\nvar InitCount = 0\nfunc init() { InitCount++ }\n",
		"go/consumer/use.go":      "package consumer\nimport impl \"example.com/impchg/go/a\"\nfunc Use() string { return impl.Run() }\n",
		"go/consumer/use_test.go": "package consumer\nimport \"testing\"\nfunc TestUse(t *testing.T) { _ = Use() }\n",
		"go/app/app.go":           "package app\nfunc Work() int { return 1 }\n",
		"go/app/app_test.go":      "package app\nimport \"testing\"\nfunc TestApp(t *testing.T) { _ = Work() }\n",
		"go/other/other_test.go":  "package other\nimport \"testing\"\nfunc TestOther(t *testing.T) {}\n",
		"web/tsconfig.json":       `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"web/src/a.ts":            "export function run(): string { return 'a'; }\nexport interface S1 { x: number; }\n",
		"web/src/b.ts":            "export function run(): string { return 'b'; }\nexport interface S2 { y: string; }\n",
		"web/src/consumer.ts":     "import { run } from './a';\nexport function use(): string { return run(); }\n",
		"web/src/barrel.ts":       "export { run } from './a';\n",
		"web/src/frombarrel.ts":   "import { run } from './barrel';\nexport function useBarrel(): string { return run(); }\n",
		"web/src/def.ts":          "function a(): string { return 'a'; }\nfunction b(): string { return 'b'; }\nexport default a;\n",
		"web/src/usedef.ts":       "import fn from './def';\nexport function useDef(): string { return fn(); }\n",
		"web/src/defdecl.ts":      "export default function a(): string { return 'a'; }\nfunction b(): string { return 'b'; }\n",
		"web/src/usedefdecl.ts":   "import fn from './defdecl';\nexport function useDefDecl(): string { return fn(); }\n",
		"web/src/defcls.ts":       "export default class A { run(): string { return 'a'; } }\nclass B { run(): string { return 'b'; } }\n",
		"web/src/usedefcls.ts":    "import Cls from './defcls';\nexport function useDefCls(): string { return new Cls().run(); }\n",
		"web/src/varmod.ts":       "export const token = 'v1';\n",
		"web/src/usevar.ts":       "import { token } from './varmod';\nexport function useVar(): string { return token; }\n",
		"web/src/typeonly.ts":     "import type { S1 } from './a';\nimport { type S2 } from './b';\nexport function f(v: S1, _w?: S2): number { return v.x; }\n",
		"web/src/app.test.ts": "import { it } from 'vitest';\nimport { use } from './consumer';\nimport { useBarrel } from './frombarrel';\nimport { useDef } from './usedef';\n" +
			"import { useDefDecl } from './usedefdecl';\nimport { useDefCls } from './usedefcls';\nimport { useVar } from './usevar';\n" +
			"it('uses direct', () => { use(); });\nit('uses barrel', () => { useBarrel(); });\nit('uses def', () => { useDef(); });\n" +
			"it('uses defdecl', () => { useDefDecl(); });\nit('uses defcls', () => { useDefCls(); });\nit('uses var', () => { useVar(); });\n",
	})
	cur := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	for _, step := range []struct {
		rel, body string
		wantTest  DeclID
	}{
		{"web/src/consumer.ts", "import { run } from './b';\nexport function use(): string { return run(); }\n", "web/src/app.test.ts#test:uses direct"},
		{"web/src/barrel.ts", "export { run } from './b';\n", "web/src/app.test.ts#test:uses barrel"},
		{"web/src/def.ts", "function a(): string { return 'a'; }\nfunction b(): string { return 'b'; }\nexport default b;\n", "web/src/app.test.ts#test:uses def"},
		{"web/src/defdecl.ts", "function a(): string { return 'a'; }\nexport default function b(): string { return 'b'; }\n", "web/src/app.test.ts#test:uses defdecl"},
		{"web/src/defcls.ts", "class A { run(): string { return 'a'; } }\nexport default class B { run(): string { return 'b'; } }\n", "web/src/app.test.ts#test:uses defcls"},
		{"web/src/varmod.ts", "const token = 'v1';\n", "web/src/app.test.ts#test:uses var"},
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(step.rel)), step.body)
		next := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
		assertReachedTests(t, Reachable(next, ChangedDecls(cur, next, []string{step.rel})), []DeclID{step.wantTest}, []DeclID{"go/other/other_test.go#test:TestOther"})
		cur = next
	}

	writeFile(t, filepath.Join(root, "web/src/typeonly.ts"), "import type { S2 } from './b';\nimport { type S1 } from './a';\nexport function f(v: S1, _w?: S2): number { return v.x; }\n")
	cTSType := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if changed := ChangedDecls(cur, cTSType, []string{"web/src/typeonly.ts"}); len(changed) != 0 {
		t.Fatalf("TS type-only import edit produced ChangedDecls = %v, want empty", changed)
	}

	writeFile(t, filepath.Join(root, "go/consumer/use.go"), "package consumer\nimport impl \"example.com/impchg/go/b\"\nfunc Use() string { return impl.Run() }\n")
	cGo := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(cGo, ChangedDecls(cTSType, cGo, []string{"go/consumer/use.go"})), []DeclID{"go/consumer/use_test.go#test:TestUse"}, []DeclID{"go/other/other_test.go#test:TestOther"})
	for _, src := range []string{
		"package app\nimport _ \"example.com/impchg/go/side\"\nfunc Work() int { return 1 }\n",
		"package app\nimport _ \"example.com/impchg/go/side2\"\nfunc Work() int { return 1 }\n",
		"package app\nfunc Work() int { return 1 }\n",
	} {
		prev := cGo
		writeFile(t, filepath.Join(root, "go/app/app.go"), src)
		cGo = mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
		assertReachedTests(t, Reachable(cGo, ChangedDecls(prev, cGo, []string{"go/app/app.go"})), []DeclID{"go/app/app_test.go#test:TestApp"}, []DeclID{"go/other/other_test.go#test:TestOther"})
	}
}

func testBuildDynamicMinimalIsolation(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.com/dyniso\n\ngo 1.26\n",
		"go/privonly/p.go": "package privonly\nimport \"reflect\"\nfunc hidden() {}\n" +
			"func dispatch(x any, name string) { _ = reflect.ValueOf(x).MethodByName(name) }\n",
		"go/emptyrecv/e.go": "package emptyrecv\nimport \"reflect\"\ntype Empty struct{}\ntype Worker struct{}\nfunc (*Worker) Run() {}\nfunc UnrelatedExported() {}\n" +
			"func DispatchEmpty(e *Empty, name string) { _ = reflect.ValueOf(e).MethodByName(name) }\n" +
			"func ProbePrimitive(x int, name string) { _ = reflect.ValueOf(x).MethodByName(name) }\n" +
			"func ProbeAnonStruct(x struct{ N int }, name string) { _ = reflect.ValueOf(x).MethodByName(name) }\n" +
			"func ProbeSlice(x []string, name string) { _ = reflect.ValueOf(x).MethodByName(name) }\n" +
			"func ProbeAnonEmbedded(x struct{ *Worker }, name string) { _ = reflect.ValueOf(x).MethodByName(name) }\n" +
			"func ProbePtrAny(p *any, name string) { _ = reflect.ValueOf(p).Elem().MethodByName(name) }\n",
		"web/tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"web/src/dispatch.ts": "function hidden(): number { return 1; }\n" +
			"export function load(name: string) { return import(name); }\n",
		"web/emptyrecv/empty.ts": "export class EmptyOps { readonly label = 'x'; }\nexport function unrelatedPub(): number { return 1; }\n" +
			"export function runEmpty(ops: EmptyOps, k: string) { return ops[k](); }\n" +
			"export function loadEmptyDir(name: string) { return import(`./sub/${name}.ts`); }\n",
		"web/emptyrecv/sub/priv.ts": "function subHidden(): number { return 2; }\n",
		"py_priv/__init__.py":       "",
		"py_priv/mod.py": "def _hidden(): return 1\n" +
			"def _dispatch(obj, name): return getattr(obj, name)()\n" +
			"def _glob(name): return globals()[name]()\n",
		"py_empty/__init__.py":     "",
		"py_empty/sub/__init__.py": "",
		"py_empty/sub/a.py":        "def _secret(): return 1\n",
		"py_empty/mod.py": "import importlib\nclass EmptyBox:\n    pass\n" +
			"def unrelated_pub(): return 2\n" +
			"def call_empty(b: EmptyBox, name: str): return getattr(b, name)()\n" +
			"def load_empty_pkg(name: str): return importlib.import_module(f'py_empty.sub.{name}')\n",
	})
	g := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	gWarm := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if gWarm.Stats.CacheHits != gWarm.Stats.Files {
		t.Fatalf("warm build CacheHits=%d want=%d", gWarm.Stats.CacheHits, gWarm.Stats.Files)
	}
	assertGraphsEqualIgnoringCacheHits(t, g, gWarm)

	for _, id := range []DeclID{
		"go/privonly/p.go#func:dispatch", "go/emptyrecv/e.go#func:DispatchEmpty",
		"go/emptyrecv/e.go#func:ProbePrimitive", "go/emptyrecv/e.go#func:ProbeAnonStruct",
		"go/emptyrecv/e.go#func:ProbeSlice", "web/src/dispatch.ts#func:load",
		"web/emptyrecv/empty.ts#func:runEmpty", "web/emptyrecv/empty.ts#func:loadEmptyDir",
		"py_priv/mod.py#func:_dispatch", "py_priv/mod.py#func:_glob",
		"py_empty/mod.py#func:call_empty", "py_empty/mod.py#func:load_empty_pkg",
	} {
		if !g.Decls[id].UndeclaredDynamic {
			t.Fatalf("%s must be marked UndeclaredDynamic", id)
		}
		assertEdgeTargets(t, g, id, EdgeDynamicMinimal, nil)
	}
	assertEdgeTargets(t, g, "go/emptyrecv/e.go#func:ProbeAnonEmbedded", EdgeDynamicMinimal, []DeclID{"go/emptyrecv/e.go#method:Worker.Run"})
	assertEdgeKindContains(t, g, "go/emptyrecv/e.go#func:ProbePtrAny", EdgeDynamicMinimal, "go/emptyrecv/e.go#func:UnrelatedExported")
}

func testBuildTSPatternReinclusion(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"tsconfig.json":            `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"handlers/pub.ts":          "export function runPub(): string { return 'pub'; }\n",
		"handlers/private/sec.ts":  "export function runSec(): string { return 'sec'; }\n",
		"src/assets/pub.ts":        "export const pubAsset = 1;\n",
		"src/assets/private/ok.ts": "export const privAsset = 2;\n",
		"src/dispatch.ts": "//theora:calls handlers/** !handlers/private/** handlers/**\n" +
			"export function dispatch(m: Record<string, () => string>, k: string): string { return m[k](); }\n" +
			"export function loadInline(name: string) {\n  return import(name); //theora:calls handlers/** !handlers/private/** handlers/**\n}\n" +
			"export function loadAssets() { return import.meta.glob(['./assets/**', '!./assets/private/**', './assets/**']); }\n",
		"src/dispatch.test.ts": "import { it } from 'vitest';\nimport { dispatch, loadInline, loadAssets } from './dispatch';\n" +
			"it('dispatches', () => { dispatch({}, 'x'); loadInline('x'); });\nit('loads assets', () => { loadAssets(); });\n",
	})
	g := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})

	if g.Stats.UndeclaredDynamicSites != 0 {
		t.Fatalf("UndeclaredDynamicSites = %d, want 0", g.Stats.UndeclaredDynamicSites)
	}
	wantTargets := []string{"handlers/**", "!handlers/private/**", "handlers/**"}
	for _, fnID := range []DeclID{"src/dispatch.ts#func:dispatch", "src/dispatch.ts#func:loadInline"} {
		assertEdgeKindContains(t, g, fnID, EdgeDynamicDeclared, "handlers/pub.ts#func:runPub")
		assertEdgeKindContains(t, g, fnID, EdgeDynamicDeclared, "handlers/private/sec.ts#func:runSec")
		if g.Decls[fnID].UndeclaredDynamic || !slices.Equal(g.Decls[fnID].DynamicTargets, wantTargets) {
			t.Fatalf("%s decl = %+v, want declared targets %v", fnID, g.Decls[fnID], wantTargets)
		}
	}
	changed := ChangedDecls(g, g, []string{"src/assets/private/ok.ts"})
	if !slices.Contains(changed, "src/dispatch.ts#func:loadAssets") {
		t.Fatalf("reincluded glob ChangedDecls = %v, want src/dispatch.ts#func:loadAssets", changed)
	}
	assertReachedTests(t, Reachable(g, changed), []DeclID{"src/dispatch.test.ts#test:loads assets"}, []DeclID{"src/dispatch.test.ts#test:dispatches"})
}

func testBuildRuntimeOrderAndEmbedAll(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod":                  "module example.com/ordemb\n\ngo 1.26\n",
		"go/emb/data/visible.txt": "visible",
		"go/emb/data/.hidden":     "secret",
		"go/emb/emb.go":           "package emb\nimport \"embed\"\n//go:embed data\nvar Data embed.FS\nfunc Read() embed.FS { return Data }\n",
		"go/emb/emb_test.go":      "package emb\nimport \"testing\"\nfunc TestEmb(t *testing.T) { _ = Read() }\n",
		"go/other/other_test.go":  "package other\nimport \"testing\"\nfunc TestOther(t *testing.T) {}\n",
		"web/tsconfig.json":       `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"web/src/order.ts":        "let x = 1;\nexport default x;\nx = 2;\n",
		"web/src/useorder.ts":     "import val from './order';\nexport function readOrder(): number { return val; }\n",
		"web/src/order.test.ts":   "import { it } from 'vitest';\nimport { readOrder } from './useorder';\nit('uses order', () => { readOrder(); });\n",
	})
	base := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})

	writeFile(t, filepath.Join(root, "web/src/order.ts"), "let x = 1;\nx = 2;\nexport default x;\n")
	cOrder := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chgOrder := ChangedDecls(base, cOrder, []string{"web/src/order.ts"})
	if !slices.Contains(chgOrder, "web/src/order.ts#init:<init>") {
		t.Fatalf("TS export order edit ChangedDecls = %v, want web/src/order.ts#init:<init>", chgOrder)
	}
	assertReachedTests(t, Reachable(cOrder, chgOrder), []DeclID{"web/src/order.test.ts#test:uses order"}, []DeclID{"go/other/other_test.go#test:TestOther"})

	writeFile(t, filepath.Join(root, "web/src/order.ts"), "/* note */\ntype T = number;\nlet x: T = 1;\nx = 2;\nexport default x;\n")
	cOrderNoop := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(cOrder, cOrderNoop, []string{"web/src/order.ts"}); len(chg) != 0 {
		t.Fatalf("TS comment/type-only edit produced ChangedDecls = %v, want empty", chg)
	}

	writeFile(t, filepath.Join(root, "go/emb/emb.go"), "package emb\nimport \"embed\"\n//go:embed all:data\nvar Data embed.FS\nfunc Read() embed.FS { return Data }\n")
	cEmbed := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chgEmbed := ChangedDecls(cOrderNoop, cEmbed, []string{"go/emb/emb.go"})
	if !slices.Equal(chgEmbed, []DeclID{"go/emb/emb.go#var:Data"}) {
		t.Fatalf("Go embed all: toggle ChangedDecls = %v, want [go/emb/emb.go#var:Data]", chgEmbed)
	}
	assertReachedTests(t, Reachable(cEmbed, chgEmbed), []DeclID{"go/emb/emb_test.go#test:TestEmb"}, []DeclID{"go/other/other_test.go#test:TestOther"})

	writeFile(t, filepath.Join(root, "go/emb/emb.go"), "package emb\nimport \"embed\"\n//go:embed   all:data\nvar Data embed.FS\nfunc Read() embed.FS { return Data }\n")
	cEmbedNoop := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(cEmbed, cEmbedNoop, []string{"go/emb/emb.go"}); len(chg) != 0 {
		t.Fatalf("Go embed whitespace edit produced ChangedDecls = %v, want empty", chg)
	}
}

func testBuildPureDeclInitOrder(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"web/tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"web/src/dep.ts":    "export const dep = 1;\n",
		"web/src/tdz.ts":    "let x = 1;\nexport default x;\n",
		"web/src/usetdz.ts": "import val from './tdz';\nexport function readTdz(): number { return val; }\n",
		"web/src/consts.ts": "import { dep } from './dep';\nexport const A = 1;\nexport const B = 2;\nexport function useDep(): number { return dep; }\n",
		"web/src/tdz.test.ts": "import { it } from 'vitest';\nimport { readTdz } from './usetdz';\nimport { A, B } from './consts';\n" +
			"it('uses tdz', () => { readTdz(); });\nit('uses A', () => { return A; });\nit('uses B', () => { return B; });\n",
		"pypkg/__init__.py": "",
		"pypkg/source.py":   "x = 2\n",
		"pypkg/mod.py":      "from .source import x\nx = 1\nsnapshot = x\nOTHER = 10\n",
		"tests/test_py.py":  "from pypkg.mod import snapshot, OTHER\ndef test_snapshot(): return snapshot\ndef test_other(): return OTHER\n",
	})
	base := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})

	writeFile(t, filepath.Join(root, "web/src/tdz.ts"), "export default x;\nlet x = 1;\n")
	c1 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg1 := ChangedDecls(base, c1, []string{"web/src/tdz.ts"})
	if !slices.Contains(chg1, "web/src/tdz.ts#init:<init>") {
		t.Fatalf("TS TDZ reorder ChangedDecls = %v, want web/src/tdz.ts#init:<init>", chg1)
	}
	assertReachedTests(t, Reachable(c1, chg1), []DeclID{"web/src/tdz.test.ts#test:uses tdz"}, []DeclID{"tests/test_py.py#test:test_other"})

	writeFile(t, filepath.Join(root, "web/src/tdz.ts"), "declare const D: number;\nexport default x;\nlet x: number = 1;\n")
	c2 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(c1, c2, []string{"web/src/tdz.ts"}); len(chg) != 0 {
		t.Fatalf("TS ambient/type-only edit ChangedDecls = %v, want empty", chg)
	}
	writeFile(t, filepath.Join(root, "web/src/consts.ts"), "import { dep } from './dep';\nexport const A = 99;\nexport const B = 2;\nexport function useDep(): number { return dep; }\n")
	c3 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(c3, ChangedDecls(c2, c3, []string{"web/src/consts.ts"})), []DeclID{"web/src/tdz.test.ts#test:uses A"}, []DeclID{"web/src/tdz.test.ts#test:uses B"})

	writeFile(t, filepath.Join(root, "pypkg/mod.py"), "x = 1\nfrom .source import x\nsnapshot = x\nOTHER = 10\n")
	c4 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg4 := ChangedDecls(c3, c4, []string{"pypkg/mod.py"})
	if !slices.Contains(chg4, "pypkg/mod.py#init:<init>") {
		t.Fatalf("Python bind reorder ChangedDecls = %v, want pypkg/mod.py#init:<init>", chg4)
	}
	assertReachedTests(t, Reachable(c4, chg4), []DeclID{"tests/test_py.py#test:test_snapshot"}, nil)

	writeFile(t, filepath.Join(root, "pypkg/mod.py"), "x: int = 1\nfrom .source import x\nsnapshot = x\nOTHER = 10\n")
	c5 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(c4, c5, []string{"pypkg/mod.py"}); len(chg) != 0 {
		t.Fatalf("Python annotation-only edit ChangedDecls = %v, want empty", chg)
	}
	writeFile(t, filepath.Join(root, "pypkg/mod.py"), "x: int = 1\nfrom .source import x\nsnapshot = x\nOTHER = 20\n")
	c6 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg6 := ChangedDecls(c5, c6, []string{"pypkg/mod.py"})
	if slices.Contains(chg6, "pypkg/mod.py#init:<init>") {
		t.Fatalf("Python pure constant value edit bled into <init>: %v", chg6)
	}
	assertReachedTests(t, Reachable(c6, chg6), []DeclID{"tests/test_py.py#test:test_other"}, []DeclID{"tests/test_py.py#test:test_snapshot"})
}

func testBuildTSClassExprAndGoVarInitOrder(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod":                 "module example.com/initord\n\ngo 1.26\n",
		"go/p/p.go":              "package p\nvar n int\nfunc next() int { n++; return n }\nvar A = next()\nvar B = next()\nvar Pure = 1\n",
		"go/p/p_test.go":         "package p\nimport \"testing\"\nfunc TestA(t *testing.T) { _ = A }\nfunc TestPure(t *testing.T) { _ = Pure }\n",
		"go/snap/snap.go":        "package snap\nvar n int\nfunc bump() int { n++; return n }\nvar A = bump()\nvar Snapshot = n\n",
		"go/snap/snap_test.go":   "package snap\nimport \"testing\"\nfunc TestSnap(t *testing.T) { _ = Snapshot }\n",
		"go/other/other_test.go": "package other\nimport \"testing\"\nfunc TestOther(t *testing.T) {}\n",
		"web/tsconfig.json":      `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"web/src/mod.ts":         "export const B = class {};\nexport const A = class extends B {};\nexport const P = 1;\n",
		"web/src/usea.test.ts":   "import { it } from 'vitest';\nimport { A } from './mod';\nit('uses A', () => { return new A(); });\n",
		"web/src/usep.test.ts":   "import { it } from 'vitest';\nimport { P } from './mod';\nit('uses P', () => { return P; });\n",
	})
	base := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})

	writeFile(t, filepath.Join(root, "web/src/mod.ts"), "export const A = class extends B {};\nexport const B = class {};\nexport const P = 1;\n")
	c1 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg1 := ChangedDecls(base, c1, []string{"web/src/mod.ts"})
	if !slices.Contains(chg1, "web/src/mod.ts#init:<init>") {
		t.Fatalf("TS class expr reorder ChangedDecls = %v, want web/src/mod.ts#init:<init>", chg1)
	}
	assertReachedTests(t, Reachable(c1, chg1), []DeclID{"web/src/usea.test.ts#test:uses A"}, []DeclID{"go/other/other_test.go#test:TestOther"})

	writeFile(t, filepath.Join(root, "web/src/mod.ts"), "/* note */\ntype T = number;\nexport const A = class extends B {};\nexport const B = class {};\nexport const P: T = 1;\n")
	c2 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(c1, c2, []string{"web/src/mod.ts"}); len(chg) != 0 {
		t.Fatalf("TS class expr comment/type edit ChangedDecls = %v, want empty", chg)
	}
	writeFile(t, filepath.Join(root, "web/src/mod.ts"), "/* note */\ntype T = number;\nexport const A = class extends B {};\nexport const B = class {};\nexport const P: T = 2;\n")
	c3 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg3 := ChangedDecls(c2, c3, []string{"web/src/mod.ts"})
	if slices.Contains(chg3, "web/src/mod.ts#init:<init>") {
		t.Fatalf("TS pure const edit bled into <init>: %v", chg3)
	}
	assertReachedTests(t, Reachable(c3, chg3), []DeclID{"web/src/usep.test.ts#test:uses P"}, []DeclID{"web/src/usea.test.ts#test:uses A"})

	writeFile(t, filepath.Join(root, "go/p/p.go"), "package p\nvar n int\nfunc next() int { n++; return n }\nvar B = next()\nvar A = next()\nvar Pure = 1\n")
	c4 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg4 := ChangedDecls(c3, c4, []string{"go/p/p.go"})
	if !slices.Contains(chg4, "go/p/p.go#init:file") {
		t.Fatalf("Go impure var reorder ChangedDecls = %v, want go/p/p.go#init:file", chg4)
	}
	assertReachedTests(t, Reachable(c4, chg4), []DeclID{"go/p/p_test.go#test:TestA"}, []DeclID{"go/other/other_test.go#test:TestOther"})

	writeFile(t, filepath.Join(root, "go/p/p.go"), "// comment\npackage p\nvar n int\nfunc next() int { n++; return n }\nvar B = next()\nvar A = next()\nvar Pure = 1\n")
	c5 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(c4, c5, []string{"go/p/p.go"}); len(chg) != 0 {
		t.Fatalf("Go comment edit ChangedDecls = %v, want empty", chg)
	}
	writeFile(t, filepath.Join(root, "go/p/p.go"), "// comment\npackage p\nvar n int\nfunc next() int { n++; return n }\nvar B = next()\nvar A = next()\nvar Pure = 2\n")
	c6 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg6 := ChangedDecls(c5, c6, []string{"go/p/p.go"})
	if slices.Contains(chg6, "go/p/p.go#init:file") {
		t.Fatalf("Go pure var value edit bled into #init:file: %v", chg6)
	}
	assertReachedTests(t, Reachable(c6, chg6), []DeclID{"go/p/p_test.go#test:TestPure"}, []DeclID{"go/p/p_test.go#test:TestA"})

	writeFile(t, filepath.Join(root, "go/snap/snap.go"), "package snap\nvar n int\nfunc bump() int { n++; return n }\nvar Snapshot = n\nvar A = bump()\n")
	c7 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(c7, ChangedDecls(c6, c7, []string{"go/snap/snap.go"})), []DeclID{"go/snap/snap_test.go#test:TestSnap"}, []DeclID{"go/other/other_test.go#test:TestOther"})
}

func testBuildTSDestructuredGetterInitOrder(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"web/tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"Bundler"}}`,
		"web/src/mod.ts": "let n = 0;\nexport const { value: A } = { get value() { return ++n; } };\n" +
			"export const { value: B } = { get value() { return ++n; } };\nexport const Pure = 1;\n",
		"web/src/lazy.ts":      "let k = 0;\nexport const Box = { get value() { return ++k; } };\nexport const Pure = 1;\n",
		"web/src/spread.ts":    "const defaults = { x: 1 };\nexport const options = { ...defaults, nested: { ...defaults } };\n",
		"web/src/usea.test.ts": "import { it } from 'vitest';\nimport { A } from './mod';\nit('checks A', () => { return A === 1; });\n",
		"web/src/usep.test.ts": "import { it } from 'vitest';\nimport { Pure } from './mod';\nit('checks Pure', () => { return Pure; });\n",
		"web/src/lazy.test.ts": "import { it } from 'vitest';\nimport { Box, Pure } from './lazy';\nimport { options } from './spread';\nit('uses Box', () => { return Box.value; });\nit('uses LazyPure', () => { return Pure; });\nit('uses Spread', () => { return options.x; });\n",
	})
	base := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if base.Decls["web/src/lazy.ts#init:<init>"].BodyHash != "" {
		t.Fatalf("plain getter object creation should stay pure, got init hash %q", base.Decls["web/src/lazy.ts#init:<init>"].BodyHash)
	}
	assertEdgeKindContains(t, base, "web/src/spread.ts#var:options", EdgeResolved, "web/src/spread.ts#var:defaults")

	// Swapping destructured getter A/B changes <init> BodyHash and reaches checks A test.
	writeFile(t, filepath.Join(root, "web/src/mod.ts"), "let n = 0;\nexport const { value: B } = { get value() { return ++n; } };\nexport const { value: A } = { get value() { return ++n; } };\nexport const Pure = 1;\n")
	c1 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg1 := ChangedDecls(base, c1, []string{"web/src/mod.ts"})
	if !slices.Contains(chg1, "web/src/mod.ts#init:<init>") {
		t.Fatalf("TS destructured getter reorder ChangedDecls = %v, want web/src/mod.ts#init:<init>", chg1)
	}
	assertReachedTests(t, Reachable(c1, chg1), []DeclID{"web/src/usea.test.ts#test:checks A"}, []DeclID{"web/src/lazy.test.ts#test:uses Box"})

	// Comment/type-only edit stays empty; pure const edit reaches only Pure test, not checks A.
	writeFile(t, filepath.Join(root, "web/src/mod.ts"), "/* note */\ntype Num = number;\nlet n: Num = 0;\nexport const { value: B } = { get value(): Num { return ++n; } };\nexport const { value: A } = { get value(): Num { return ++n; } };\nexport const Pure: Num = 1;\n")
	c2 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(c1, c2, []string{"web/src/mod.ts"}); len(chg) != 0 {
		t.Fatalf("TS destructured getter comment/type edit ChangedDecls = %v, want empty", chg)
	}
	writeFile(t, filepath.Join(root, "web/src/mod.ts"), "/* note */\ntype Num = number;\nlet n: Num = 0;\nexport const { value: B } = { get value(): Num { return ++n; } };\nexport const { value: A } = { get value(): Num { return ++n; } };\nexport const Pure: Num = 2;\n")
	c3 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg3 := ChangedDecls(c2, c3, []string{"web/src/mod.ts"})
	if slices.Contains(chg3, "web/src/mod.ts#init:<init>") {
		t.Fatalf("TS pure const edit bled into <init>: %v", chg3)
	}
	assertReachedTests(t, Reachable(c3, chg3), []DeclID{"web/src/usep.test.ts#test:checks Pure"}, []DeclID{"web/src/usea.test.ts#test:checks A"})

	// Plain object creation with getter remains isolated from pure const edit in same file.
	writeFile(t, filepath.Join(root, "web/src/lazy.ts"), "let k = 0;\nexport const Box = { get value() { return ++k; } };\nexport const Pure = 2;\n")
	c4 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(c4, ChangedDecls(c3, c4, []string{"web/src/lazy.ts"})), []DeclID{"web/src/lazy.test.ts#test:uses LazyPure"}, []DeclID{"web/src/lazy.test.ts#test:uses Box"})
}

func testBuildGoCrossFileAndAppendInitOrder(t *testing.T) {
	root, cacheDir := t.TempDir(), t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod":                 "module example.com/goxinit\n\ngo 1.26\n",
		"go/xfile/0.go":          "package xfile\nvar n int\nvar M = bump(Ready)\nfunc bump(_ int) int { n++; return n }\n",
		"go/xfile/a.go":          "package xfile\nvar Snapshot = n\nvar Ready = 1\nvar Unused = 10\n",
		"go/xfile/a_test.go":     "package xfile\nimport \"testing\"\nfunc TestSnap(t *testing.T) { _ = Snapshot }\nfunc TestUnused(t *testing.T) { _ = Unused }\n",
		"go/appinit/app.go":      "package appinit\nvar backing = [1]int{}\nvar A = append(backing[:0], 1)\nvar B = append(backing[:0], 2)\n",
		"go/appinit/app_test.go": "package appinit\nimport \"testing\"\nfunc TestBacking(t *testing.T) { _ = backing[0] }\n",
		"go/other/other_test.go": "package other\nimport \"testing\"\nfunc TestOther(t *testing.T) {}\n",
	})
	base := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})

	writeFile(t, filepath.Join(root, "go/xfile/a.go"), "package xfile\nvar Ready = 1\nvar Snapshot = n\nvar Unused = 10\n")
	c1 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg1 := ChangedDecls(base, c1, []string{"go/xfile/a.go"})
	if !slices.Contains(chg1, "go/xfile/a.go#init:file") {
		t.Fatalf("cross-file Go var reorder ChangedDecls = %v, want go/xfile/a.go#init:file", chg1)
	}
	assertReachedTests(t, Reachable(c1, chg1), []DeclID{"go/xfile/a_test.go#test:TestSnap"}, []DeclID{"go/other/other_test.go#test:TestOther"})

	writeFile(t, filepath.Join(root, "go/xfile/a.go"), "// note\npackage xfile\nvar Ready = 1\nvar Snapshot = n\nvar Unused = 10\n")
	c2 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	if chg := ChangedDecls(c1, c2, []string{"go/xfile/a.go"}); len(chg) != 0 {
		t.Fatalf("cross-file comment edit ChangedDecls = %v, want empty", chg)
	}
	writeFile(t, filepath.Join(root, "go/xfile/a.go"), "// note\npackage xfile\nvar Ready = 1\nvar Snapshot = n\nvar Unused = 20\n")
	c3 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg3 := ChangedDecls(c2, c3, []string{"go/xfile/a.go"})
	if slices.Contains(chg3, "go/xfile/a.go#init:file") {
		t.Fatalf("pure Unused value edit bled into #init:file: %v", chg3)
	}
	assertReachedTests(t, Reachable(c3, chg3), []DeclID{"go/xfile/a_test.go#test:TestUnused"}, []DeclID{"go/xfile/a_test.go#test:TestSnap"})

	writeFile(t, filepath.Join(root, "go/appinit/app.go"), "package appinit\nvar backing = [1]int{}\nvar B = append(backing[:0], 2)\nvar A = append(backing[:0], 1)\n")
	c4 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	chg4 := ChangedDecls(c3, c4, []string{"go/appinit/app.go"})
	if !slices.Contains(chg4, "go/appinit/app.go#init:file") {
		t.Fatalf("Go append var reorder ChangedDecls = %v, want go/appinit/app.go#init:file", chg4)
	}
	assertReachedTests(t, Reachable(c4, chg4), []DeclID{"go/appinit/app_test.go#test:TestBacking"}, []DeclID{"go/other/other_test.go#test:TestOther"})

	writeFile(t, filepath.Join(root, "go/appinit/app.go"), "package appinit\nvar backing = [1]int{}\nvar B = append(backing[:0], 2)\nvar A = append(backing[:0], 9)\n")
	c5 := mustBuild(t, root, cacheDir, SourceSpec{}, BuildOptions{})
	assertReachedTests(t, Reachable(c5, ChangedDecls(c4, c5, []string{"go/appinit/app.go"})), []DeclID{"go/appinit/app_test.go#test:TestBacking"}, []DeclID{"go/other/other_test.go#test:TestOther"})
}

func testSurvivingCallersHighFanout(t *testing.T) {
	const fanout = 500
	callerID := DeclID("pkg/caller.go#func:Dispatch")
	baseDecls := []Decl{{ID: callerID, File: "pkg/caller.go", Language: "go", Kind: DeclFunc, Name: "Dispatch", BodyHash: "h-caller"}}
	candKeepDecls := append([]Decl(nil), baseDecls...)
	candDelDecls := append([]Decl(nil), baseDecls...)
	var baseEdges, keepEdges, lostEdges, delEdges []Edge
	for i := range fanout {
		id := DeclID("pkg/impl.go#method:S" + strconv.Itoa(i) + ".Run")
		baseDecls = append(baseDecls, Decl{ID: id, File: "pkg/impl.go", Language: "go", Kind: DeclMethod, Name: "Run", Receiver: "S" + strconv.Itoa(i), BodyHash: "v1"})
		candKeepDecls = append(candKeepDecls, Decl{ID: id, File: "pkg/impl.go", Language: "go", Kind: DeclMethod, Name: "Run", Receiver: "S" + strconv.Itoa(i), BodyHash: "v2"})
		edge := Edge{From: callerID, To: id, Kind: EdgeResolved}
		baseEdges, keepEdges = append(baseEdges, edge), append(keepEdges, edge)
		if i != 0 {
			lostEdges = append(lostEdges, edge)
		}
		if i < fanout-1 {
			candDelDecls = append(candDelDecls, Decl{ID: id, File: "pkg/impl.go", Language: "go", Kind: DeclMethod, Name: "Run", Receiver: "S" + strconv.Itoa(i), BodyHash: "v2"})
			delEdges = append(delEdges, edge)
		}
	}
	base := mustAssemble(t, nil, nil, langOutput{Decls: baseDecls, Edges: baseEdges})
	candKeep := mustAssemble(t, nil, nil, langOutput{Decls: candKeepDecls, Edges: keepEdges})
	candLost := mustAssemble(t, nil, nil, langOutput{Decls: candKeepDecls, Edges: lostEdges})
	candDel := mustAssemble(t, nil, nil, langOutput{Decls: candDelDecls, Edges: delEdges})

	if got := ChangedDecls(base, candKeep, []string{"pkg/impl.go"}); len(got) != fanout || slices.Contains(got, callerID) {
		t.Fatalf("kept high-fanout ChangedDecls len=%d containsCaller=%v, want %d and false", len(got), slices.Contains(got, callerID), fanout)
	}
	if got := ChangedDecls(base, candLost, []string{"pkg/impl.go"}); len(got) != fanout+1 || !slices.Contains(got, callerID) {
		t.Fatalf("lost-edge high-fanout ChangedDecls len=%d containsCaller=%v, want %d and true", len(got), slices.Contains(got, callerID), fanout+1)
	}
	if got := ChangedDecls(base, candDel, []string{"pkg/impl.go"}); len(got) != fanout+1 || !slices.Contains(got, callerID) {
		t.Fatalf("deleted-target high-fanout ChangedDecls len=%d containsCaller=%v, want %d and true", len(got), slices.Contains(got, callerID), fanout+1)
	}
}
