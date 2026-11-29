package codegraph

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestChangedDeclsUnread(t *testing.T) {
	t.Run("cases", testChangedDeclsUnreadCases)
	t.Run("changed_decls_equals_unread_nil", testChangedDeclsEqualsUnreadNil)
	t.Run("lang_output_json_roundtrip", testLangOutputJSONRoundtripAssetImports)
}

func testChangedDeclsUnreadCases(t *testing.T) {
	base, cand := assetImportsFixtureGraphs(t)
	cases := []struct {
		name              string
		base, cand        *Graph
		changed, unread   []string
		want              []DeclID
		useChangedDeclsFn bool
	}{
		{
			name: "changed_decls_includes_module_import_and_raw", base: base, cand: cand,
			changed: []string{"web/src/a.css"}, useChangedDeclsFn: true,
			want: []DeclID{
				"web/src/both.ts#init:<init>", "web/src/old_a.ts#init:<init>",
				"web/src/raw.ts#var:rawA", "web/src/style_a.ts#init:<init>",
			},
		},
		{
			name: "unread_skips_module_import_keeps_raw", base: base, cand: cand,
			changed: []string{"web/src/a.css"}, unread: []string{"web/src/a.css"},
			want: []DeclID{"web/src/raw.ts#var:rawA"},
		},
		{
			name: "unread_normalizes_separators", base: base, cand: cand,
			changed: []string{"web/src/a.css"}, unread: []string{`./web\src\a.css`},
			want: []DeclID{"web/src/raw.ts#var:rawA"},
		},
		{
			name: "unread_subset_keeps_other_changed_asset", base: base, cand: cand,
			changed: []string{"web/src/a.css", "web/src/b.css"}, unread: []string{"web/src/a.css"},
			want: []DeclID{
				"web/src/both.ts#init:<init>", "web/src/old_b.ts#init:<init>",
				"web/src/raw.ts#var:rawA", "web/src/style_b.ts#init:<init>",
			},
		},
		{
			name: "body_change_in_unread_file_stays_seeded", base: base, cand: cand,
			changed: []string{"web/src/mod.ts"}, unread: []string{"web/src/mod.ts"},
			want: []DeclID{"web/src/mod.ts#func:Run"},
		},
		{
			name: "empty_changed_full_diff_respects_unread", base: base, cand: cand,
			changed: nil, unread: []string{"web/src/mod.ts"},
			want: []DeclID{"web/src/mod.ts#func:Run"},
		},
		{
			name: "empty_changed_without_unread_includes_asset_owner", base: base, cand: cand,
			changed: nil, unread: nil,
			want: []DeclID{"web/src/mod.ts#func:Run", "web/src/mod_asset.ts#init:<init>"},
		},
		{
			name: "literal_bracket_asset_path_exact_match", base: base, cand: cand,
			changed: []string{"web/src/[id]/page.css"}, unread: nil,
			want: []DeclID{"web/src/bracket.ts#init:<init>"},
		},
		{
			name: "literal_bracket_asset_path_skipped_when_unread", base: base, cand: cand,
			changed: []string{"web/src/[id]/page.css"}, unread: []string{"web/src/[id]/page.css"},
			want: []DeclID{},
		},
		{
			name: "nil_graphs_return_nil", base: nil, cand: nil,
			changed: []string{"web/src/a.css"}, unread: []string{"web/src/a.css"},
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []DeclID
			if tc.useChangedDeclsFn {
				got = ChangedDecls(tc.base, tc.cand, tc.changed)
			} else {
				got = ChangedDeclsUnread(tc.base, tc.cand, tc.changed, tc.unread)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got = %v\nwant = %v", got, tc.want)
			}
		})
	}
}

func testChangedDeclsEqualsUnreadNil(t *testing.T) {
	base, cand := assetImportsFixtureGraphs(t)
	for _, ch := range [][]string{{"web/src/a.css"}, {"web/src/a.css", "web/src/b.css"}, nil} {
		gotA := ChangedDecls(base, cand, ch)
		gotB := ChangedDeclsUnread(base, cand, ch, nil)
		if !reflect.DeepEqual(gotA, gotB) {
			t.Fatalf("ChangedDecls(%v) = %v, ChangedDeclsUnread(..., nil) = %v", ch, gotA, gotB)
		}
	}
}

func testLangOutputJSONRoundtripAssetImports(t *testing.T) {
	raw := `{"decls":[{"id":"web/src/a.ts#init:<init>","file":"web/src/a.ts","language":"ts","kind":"init","name":"<init>","body_hash":"h1","sig_hash":"s1"}],"edges":[],"file_patterns":{},"asset_imports":{"web/src/a.ts#init:<init>":["web/src/a.css","web/src/tokens.css"]}}`
	var out langOutput
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("unmarshal langOutput: %v", err)
	}
	g := mustAssemble(t, nil, nil, out)
	if got := ChangedDecls(g, g, []string{"web/src/tokens.css"}); !reflect.DeepEqual(got, []DeclID{"web/src/a.ts#init:<init>"}) {
		t.Fatalf("ChangedDecls after JSON unmarshal = %v, want [web/src/a.ts#init:<init>]", got)
	}
	if got := ChangedDeclsUnread(g, g, []string{"web/src/tokens.css"}, []string{"web/src/tokens.css"}); len(got) != 0 {
		t.Fatalf("ChangedDeclsUnread after JSON unmarshal = %v, want empty", got)
	}
}

func assetImportsFixtureGraphs(t *testing.T) (*Graph, *Graph) {
	t.Helper()
	makeDecls := func(modHash string) []Decl {
		return []Decl{
			{ID: "web/src/style_a.ts#init:<init>", File: "web/src/style_a.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h-sa"},
			{ID: "web/src/style_b.ts#init:<init>", File: "web/src/style_b.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h-sb"},
			{ID: "web/src/both.ts#init:<init>", File: "web/src/both.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h-both"},
			{ID: "web/src/old_a.ts#init:<init>", File: "web/src/old_a.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h-oa"},
			{ID: "web/src/old_b.ts#init:<init>", File: "web/src/old_b.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h-ob"},
			{ID: "web/src/raw.ts#var:rawA", File: "web/src/raw.ts", Language: "ts", Kind: DeclVar, Name: "rawA", BodyHash: "h-raw"},
			{ID: "web/src/mod.ts#func:Run", File: "web/src/mod.ts", Language: "ts", Kind: DeclFunc, Name: "Run", BodyHash: modHash},
			{ID: "web/src/mod_asset.ts#init:<init>", File: "web/src/mod_asset.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h-ma"},
			{ID: "web/src/bracket.ts#init:<init>", File: "web/src/bracket.ts", Language: "ts", Kind: DeclInit, Name: "<init>", BodyHash: "h-br"},
		}
	}
	base := mustAssemble(t, nil, nil, langOutput{
		Decls:        makeDecls("h-mod-1"),
		FilePatterns: map[DeclID][]string{"web/src/raw.ts#var:rawA": {"web/src/a.css"}},
		AssetImports: map[DeclID][]string{
			"web/src/style_a.ts#init:<init>":   {"web/src/a.css"},
			"web/src/style_b.ts#init:<init>":   {"web/src/b.css"},
			"web/src/both.ts#init:<init>":      {"web/src/a.css", "web/src/b.css"},
			"web/src/old_a.ts#init:<init>":     {"web/src/a.css"},
			"web/src/old_b.ts#init:<init>":     {"web/src/b.css"},
			"web/src/mod_asset.ts#init:<init>": {"web/src/mod.ts"},
			"web/src/bracket.ts#init:<init>":   {"web/src/[id]/page.css"},
		},
	})
	cand := mustAssemble(t, nil, nil, langOutput{
		Decls:        makeDecls("h-mod-2"),
		FilePatterns: map[DeclID][]string{"web/src/raw.ts#var:rawA": {"web/src/a.css"}},
		AssetImports: map[DeclID][]string{
			"web/src/style_a.ts#init:<init>":   {"web/src/a.css"},
			"web/src/style_b.ts#init:<init>":   {"web/src/b.css"},
			"web/src/both.ts#init:<init>":      {"web/src/a.css", "web/src/b.css"},
			"web/src/mod_asset.ts#init:<init>": {"web/src/mod.ts"},
			"web/src/bracket.ts#init:<init>":   {"web/src/[id]/page.css"},
		},
	})
	return base, cand
}
