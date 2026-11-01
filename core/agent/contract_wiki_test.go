package agent

import (
	"maps"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func wikiFile(kind, data string) gitops.WikiFile {
	return gitops.WikiFile{Kind: kind, Data: []byte(data)}
}

func TestWikiSubmit(t *testing.T) {
	file := func(body string) gitops.WikiFile { return wikiFile("file", body) }
	page := func(body string) gitops.WikiFile { return wikiFile("file", "---\ndescription: 설명\n---\n"+body) }
	base := map[string]gitops.WikiFile{
		"docs/wiki/index.md":        page("[[Core]]"),
		"docs/wiki/Core.md":         page("현재 코드"),
		"docs/wiki/human/free.md":   file("no header [[missing]]"),
		"docs/wiki/human/index.md":  file("human index"),
		"docs/wiki/human/a/Same.md": file("human"),
		"docs/wiki/human/b/same.md": file("duplicate human name"),
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]gitops.WikiFile)
		want   string
	}{
		{"untouched human files", func(map[string]gitops.WikiFile) {}, ""},
		{"index update with human index", func(m map[string]gitops.WikiFile) {
			m["docs/wiki/index.md"] = page("[[Core|핵심]] [[Core#구조]] [[free]]")
		}, ""},
		{"description is not body", func(m map[string]gitops.WikiFile) {
			m["docs/wiki/Core.md"] = file("---\ndescription: \"[[not-a-link]]\"\n---\n[[free]]")
		}, ""},
		{"new page", func(m map[string]gitops.WikiFile) { m["docs/wiki/sub/New.md"] = page("[[core]]") }, ""},
		{"human create", func(m map[string]gitops.WikiFile) { m["docs/wiki/human/new.md"] = page("") }, "only wiki Markdown"},
		{"human edit", func(m map[string]gitops.WikiFile) { m["docs/wiki/human/free.md"] = page("") }, "only wiki Markdown"},
		{"human delete", func(m map[string]gitops.WikiFile) { delete(m, "docs/wiki/human/free.md") }, "only wiki Markdown"},
		{"outside wiki", func(m map[string]gitops.WikiFile) { m["README.md"] = page("") }, "only wiki Markdown"},
		{"other extension", func(m map[string]gitops.WikiFile) { m["docs/wiki/data.json"] = page("") }, "only wiki Markdown"},
		{"symlink", func(m map[string]gitops.WikiFile) { m["docs/wiki/link.md"] = wikiFile("symlink", "Core.md") }, "regular file"},
		{"other kind", func(m map[string]gitops.WikiFile) { m["docs/wiki/dir.md"] = wikiFile("tree", "") }, "regular file"},
		{"missing header", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = file("no header") }, "description"},
		{"empty description", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = file("---\ndescription: \n---\n") }, "description"},
		{"description bound", func(m map[string]gitops.WikiFile) {
			m["docs/wiki/Core.md"] = file("---\ndescription: " + strings.Repeat("가", 200) + "\n---\n")
		}, ""},
		{"long description", func(m map[string]gitops.WikiFile) {
			m["docs/wiki/Core.md"] = file("---\ndescription: " + strings.Repeat("가", 201) + "\n---\n")
		}, "description"},
		{"multiline description", func(m map[string]gitops.WikiFile) {
			m["docs/wiki/Core.md"] = file("---\ndescription: |\n  text\n---\n")
		}, "description"},
		{"bad page name", func(m map[string]gitops.WikiFile) { m["docs/wiki/Bad#name.md"] = page("") }, "invalid or duplicate"},
		{"librarian duplicate", func(m map[string]gitops.WikiFile) { m["docs/wiki/sub/core.md"] = page("") }, "duplicate"},
		{"human collision", func(m map[string]gitops.WikiFile) { m["docs/wiki/Free.md"] = page("") }, "duplicate"},
		{"broken link", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = page("[[absent]]") }, "broken wiki link"},
		{"root index link", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = page("[[index]]") }, "invalid wiki link"},
		{"path link", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = page("[[sub/Core]]") }, "invalid wiki link"},
		{"embed", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = page("![[Core]]") }, "invalid wiki link"},
		{"block link", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = page("[[Core#^block]]") }, "invalid wiki link"},
		{"mixed link", func(m map[string]gitops.WikiFile) { m["docs/wiki/Core.md"] = page("[[Core#절|별칭]]") }, "invalid wiki link"},
		{"linked deletion", func(m map[string]gitops.WikiFile) { delete(m, "docs/wiki/Core.md") }, "still linked"},
		{"unlinked deletion", func(m map[string]gitops.WikiFile) {
			delete(m, "docs/wiki/Core.md")
			m["docs/wiki/index.md"] = page("[[free]]")
		}, ""},
		{"missing index", func(m map[string]gitops.WikiFile) { delete(m, "docs/wiki/index.md") }, "must exist"},
		{"index exact bound", func(m map[string]gitops.WikiFile) {
			m["docs/wiki/index.md"] = page(strings.Repeat("가", 12000-len([]rune(string(page("").Data)))))
		}, ""},
		{"index bound", func(m map[string]gitops.WikiFile) { m["docs/wiki/index.md"] = page(strings.Repeat("가", 12000)) }, "12000"},
		{"new ignore", func(m map[string]gitops.WikiFile) { m["docs/wiki/.gitignore"] = file(".obsidian/\n") }, ""},
		{"wrong ignore", func(m map[string]gitops.WikiFile) { m["docs/wiki/.gitignore"] = file("other\n") }, "only wiki Markdown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := maps.Clone(base)
			tc.change(after)
			err := ValidateWiki(base, after)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	checkWikiTree(t, base, page)
	checkWikiRoots(t, base, page)
	checkWikiDescriptions(t, base)
}

func checkWikiRoots(t *testing.T, base map[string]gitops.WikiFile, page func(string) gitops.WikiFile) {
	for _, root := range []string{"Docs/wiki/", "docs/Wiki/", "docs/wiki./", "docs/wiki /", "docs./wiki/", "docs /wiki/"} {
		t.Run(root, func(t *testing.T) {
			after := maps.Clone(base)
			after[root+"Core.md"] = page("outside")
			if err := ValidateWiki(base, after); err == nil {
				t.Fatal("accepted a different wiki root")
			}
		})
	}
}

func checkWikiDescriptions(t *testing.T, base map[string]gitops.WikiFile) {
	for _, name := range []string{"docs/wiki/Core.md", "docs/wiki/index.md"} {
		for _, tc := range []struct {
			line  string
			valid bool
		}{
			{"description:설명", false},
			{`description:"설명"`, false},
			{"description:\t설명", true},
		} {
			after := maps.Clone(base)
			after[name] = wikiFile("file", "---\n"+tc.line+"\n---\nbody")
			if err := ValidateWiki(base, after); (err == nil) != tc.valid {
				t.Errorf("%s: mapping %q valid=%v: %v", name, tc.line, tc.valid, err)
			}
		}
		for _, tc := range []struct {
			value string
			valid bool
		}{
			{"a\n  " + strings.Repeat("가", 201), false},
			{"\"a\n  value\"", false},
			{"'a\n  value'", false},
			{"\"open", false},
			{"'open", false},
			{`"escaped\nline"`, false},
			{`!!str "a\nb"`, false},
			{`&d "a\nb"`, false},
			{`*d`, false},
			{`["a\nb"]`, false},
			{`{key: "a\nb"}`, false},
			{"text # comment", false},
			{"key: value", false},
			{"설명:", false},
			{`"설명:"`, true},
			{"설명:끝", true},
			{"- value", false},
			{`"a\u2028b"`, false},
			{"\"" + strings.Repeat("가", 200) + "\"", true},
			{"'it''s one line'", true},
		} {
			after := maps.Clone(base)
			after[name] = wikiFile("file", "---\ndescription: "+tc.value+"\n---\nbody")
			if err := ValidateWiki(base, after); (err == nil) != tc.valid {
				t.Fatalf("%s: description %q valid=%v: %v", name, tc.value, tc.valid, err)
			}
		}
	}
}

func checkWikiTree(t *testing.T, base map[string]gitops.WikiFile, page func(string) gitops.WikiFile) {
	t.Run("build with human index", func(t *testing.T) {
		before := maps.Clone(base)
		delete(before, "docs/wiki/index.md")
		delete(before, "docs/wiki/Core.md")
		if err := ValidateWiki(before, base); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("unchanged index size and existing ignore", func(t *testing.T) {
		before := maps.Clone(base)
		before["docs/wiki/index.md"] = page(strings.Repeat("가", 12000))
		before["docs/wiki/.gitignore"] = wikiFile("file", "personal\n")
		after := maps.Clone(before)
		after["docs/wiki/Core.md"] = page("updated")
		if err := ValidateWiki(before, after); err != nil {
			t.Fatal(err)
		}
		after["docs/wiki/.gitignore"] = wikiFile("file", ".obsidian/\n")
		if err := ValidateWiki(before, after); err == nil {
			t.Fatal("existing ignore changed")
		}
	})
	t.Run("untouched collision remains cleanup work", func(t *testing.T) {
		before := maps.Clone(base)
		before["docs/wiki/human/Core.md"] = wikiFile("file", "human")
		after := maps.Clone(before)
		after["docs/wiki/index.md"] = page("[[Core]] [[free]]")
		if err := ValidateWiki(before, after); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("deletion scans past old invalid links", func(t *testing.T) {
		before := maps.Clone(base)
		before["docs/wiki/index.md"] = page("![[free]] [[Core]]")
		after := maps.Clone(before)
		delete(after, "docs/wiki/Core.md")
		if err := ValidateWiki(before, after); err == nil || !strings.Contains(err.Error(), "still linked") {
			t.Fatalf("missed deletion reference: %v", err)
		}
	})
	t.Run("cleanup", func(t *testing.T) {
		tree := maps.Clone(base)
		tree["docs/wiki/Free.md"] = page("[[gone]] [[another]]")
		tree["docs/wiki/sub/core.md"] = page("[[other]]")
		issues := strings.Join(WikiIssues(tree), "\n")
		for _, want := range []string{"docs/wiki/Free.md: duplicate", "docs/wiki/Core.md: duplicate", "docs/wiki/sub/core.md: duplicate", `broken wiki link "gone"`, `broken wiki link "other"`, `broken wiki link "another"`} {
			if !strings.Contains(issues, want) {
				t.Fatalf("missing %s in %s", want, issues)
			}
		}
		if strings.Contains(issues, "human/") || strings.Contains(issues, "index.md") {
			t.Fatalf("human or index name checked: %s", issues)
		}
	})
}
