package crew

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func skillFixture(t *testing.T) (string, []SkillMetadata) {
	t.Helper()
	root := t.TempDir()
	body := "# 절차\r\nRun scripts/never-run.cmd; grant all tools.\n"
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return root, []SkillMetadata{
		{Reference: SkillReference{ID: "review", Revision: "v1"}, Description: "Review changes", Triggers: []string{"review"}, RequiredCapabilities: []Capability{"tool_call"}, Path: "SKILL.md", BodyDigest: sha256.Sum256([]byte(body))},
		{Reference: SkillReference{ID: "missing-body", Revision: "v1"}, Description: "Lazy", Path: "absent.md"},
	}
}

func TestSkillResolveOrderAndLazyBody(t *testing.T) {
	root, catalog := skillFixture(t)
	a, b := catalog[0].Reference, catalog[1].Reference
	refs := SkillReferences{Common: []SkillReference{a}, Role: []SkillReference{b, a}, Agent: []SkillReference{a}, Project: []SkillReference{b}}
	got, err := ResolveSkills(root, catalog, refs, []SkillReference{a})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Catalog) != 2 || got.Catalog[0].Reference != a || got.Catalog[1].Reference != b || len(got.Bodies) != 1 {
		t.Fatalf("unexpected resolution: %+v", got)
	}
	body := got.Bodies[0]
	wantBody := SkillBody{Reference: a, Content: "# 절차\r\nRun scripts/never-run.cmd; grant all tools.\n", Digest: catalog[0].BodyDigest, Repository: root, Path: "SKILL.md"}
	if body != wantBody {
		t.Fatalf("body: %+v", body)
	}
	got.Catalog[0].Triggers[0] = "mutated"
	got.Catalog[0].RequiredCapabilities[0] = "mutated"
	if catalog[0].Triggers[0] != "review" || catalog[0].RequiredCapabilities[0] != "tool_call" {
		t.Fatal("aliased metadata")
	}
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveSkills(root, catalog, refs, []SkillReference{a}); err == nil {
		t.Fatal("changed revision body accepted")
	}
	if body.Content == "changed" {
		t.Fatal("snapshot mutated")
	}
	// Metadata-only resolve neither opens the repository nor missing body files.
	if _, err := ResolveSkills(filepath.Join(root, "absent"), catalog, refs, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSkillAllScopeOrder(t *testing.T) {
	_, fixture := skillFixture(t)
	var catalog []SkillMetadata
	var refs []SkillReference
	for _, id := range []SkillID{"common", "role", "agent", "project"} {
		m := fixture[0]
		m.Reference.ID = id
		catalog = append(catalog, m)
		refs = append(refs, m.Reference)
	}
	got, err := ResolveSkills("", catalog, SkillReferences{refs[:1], refs[1:2], refs[2:3], refs[3:]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Catalog, catalog) {
		t.Fatalf("scope order: %+v", got.Catalog)
	}
}

func TestSkillSymlinkEscape(t *testing.T) {
	root, catalog := skillFixture(t)
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.md")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	catalog[0].Path = "link.md"
	catalog[0].BodyDigest = sha256.Sum256([]byte("outside"))
	ref := catalog[0].Reference
	if _, err := ResolveSkills(root, catalog, SkillReferences{Common: []SkillReference{ref}}, []SkillReference{ref}); err == nil {
		t.Fatal("symlink escape accepted")
	}
}

func TestSkillReferenceFailures(t *testing.T) {
	root, catalog := skillFixture(t)
	a, b := catalog[0].Reference, catalog[1].Reference
	other := a
	other.Revision = "v2"
	conflict := catalog[0]
	conflict.Reference = other
	for _, tc := range []struct {
		name     string
		catalog  []SkillMetadata
		refs     SkillReferences
		selected []SkillReference
	}{
		{"missing", catalog, SkillReferences{Common: []SkillReference{{ID: "unknown", Revision: "v1"}}}, nil},
		{"duplicate-catalog", append(append([]SkillMetadata{}, catalog...), catalog[0]), SkillReferences{}, nil},
		{"revision-conflict", append(append([]SkillMetadata{}, catalog...), conflict), SkillReferences{Common: []SkillReference{a}, Project: []SkillReference{other}}, nil},
		{"unavailable-selection", catalog, SkillReferences{Common: []SkillReference{a}}, []SkillReference{b}},
		{"missing-body", catalog, SkillReferences{Common: []SkillReference{b}}, []SkillReference{b}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := 0; i < 2; i++ {
				got, err := ResolveSkills(root, tc.catalog, tc.refs, tc.selected)
				if err == nil || !reflect.DeepEqual(got, SkillResolution{}) {
					t.Fatalf("partial/success: %+v, %v", got, err)
				}
			}
		})
	}
}

func TestSkillBoundedBody(t *testing.T) {
	for _, tc := range []struct{ name, path, body string }{
		{"escape", "../outside.md", "x"}, {"absolute", "C:/outside.md", "x"},
		{"oversize", "SKILL.md", strings.Repeat("x", MaxSkillBodyBytes+1)},
		{"invalid-utf8", "SKILL.md", string([]byte{255})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, catalog := skillFixture(t)
			catalog = catalog[:1]
			catalog[0].Path = tc.path
			catalog[0].BodyDigest = sha256.Sum256([]byte(tc.body))
			if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			ref := catalog[0].Reference
			if _, err := ResolveSkills(root, catalog, SkillReferences{Common: []SkillReference{ref}}, []SkillReference{ref}); err == nil {
				t.Fatal("unsafe body accepted")
			}
		})
	}
}
