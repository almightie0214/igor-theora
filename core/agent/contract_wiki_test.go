package agent

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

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
			err := ValidateWiki(base, after, fstest.MapFS{})
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	checkWikiTree(t, base, page)
	checkWikiRoots(t, base, page)
	checkWikiDescriptions(t, base)
	checkWikiRepository(t, base, page)
}

func checkWikiRepository(t *testing.T, base map[string]gitops.WikiFile, page func(string) gitops.WikiFile) {
	repo := fstest.MapFS{
		"core/agent/wiki.go": &fstest.MapFile{},
		"core/gate/file.go":  &fstest.MapFile{},
		"docs/current.md":    &fstest.MapFile{},
		"README.md":          &fstest.MapFile{},
	}
	for _, tc := range []struct{ name, body, missing string }{
		{"file", "`core/agent/wiki.go`", ""},
		{"folder", "`core/agent/`", ""},
		{"line", "`core/agent/wiki.go:42`", ""},
		{"section", "`docs/current.md#절`", ""},
		{"identifier", "`core/gate.Summary`", ""},
		{"identifier with digit", "`core/gate.Summary2`", ""},
		{"missing file", "`core/agent/gone.go`", "core/agent/gone.go"},
		{"missing line", "`core/gone.go:42#절`", "core/gone.go"},
		{"missing identifier", "`core/absent.Summary`", "core/absent"},
		{"not identifier", "`core/gate.Summary-more`", "core/gate.Summary-more"},
		{"lowercase extension", "`core/gate.go`", "core/gate.go"},
		{"missing placeholder folder", "`docs/design/<goal>.md`", "docs/design"},
		{"placeholder file", "`docs/<goal>.md`", ""},
		{"placeholder directory", "`core/{package}/file.go`", ""},
		{"placeholder glob", "`core/agent/*.go`", ""},
		{"closing placeholder", "`docs/goal>.md` `docs/goal}.md`", ""},
		{"short relative path", "`console.js.d/absent.js`", ""},
		{"non-root identifier", "`pkg/Name` `MissingIdentifier`", ""},
		{"wiki path", "`docs/wiki/gone.md`", ""},
		{"not inline code", "core/absent.go", ""},
		{"whitespace", "`core/absent file.go` `core/absent\tfile` `core/absent\u2003file`", ""},
		{"fenced code", "```\ncore/gone.go\n```", ""},
	} {
		t.Run("repository paths/"+tc.name, func(t *testing.T) {
			for _, name := range []string{"docs/wiki/Core.md", "docs/wiki/New.md", "docs/wiki/index.md"} {
				after := maps.Clone(base)
				after[name] = page(tc.body)
				err := ValidateWiki(base, after, repo)
				want := ""
				if tc.missing != "" {
					want = name + ": missing repository path \"" + tc.missing + "\""
				}
				if want == "" && err != nil || want != "" && (err == nil || err.Error() != want) {
					t.Errorf("%s: want %q, got %v", name, want, err)
				}
				issues := strings.Join(WikiIssues(after, repo), "\n")
				if want == "" && issues != "" || want != "" && issues != want {
					t.Errorf("%s: cleanup want %q, got %q", name, want, issues)
				}
			}
		})
	}
	t.Run("repository paths/description is not body", func(t *testing.T) {
		after := maps.Clone(base)
		after["docs/wiki/Core.md"] = wikiFile("file", "---\ndescription: '`core/gone.go`'\n---\nbody")
		if err := ValidateWiki(base, after, repo); err != nil {
			t.Fatal(err)
		}
		if issues := WikiIssues(after, repo); len(issues) != 0 {
			t.Fatal(issues)
		}
	})
	checkWikiRepositoryCleanup(t, base, page, repo)
}

type wikiTestRepository struct {
	fstest.MapFS
	stats map[string]int
}

func (r wikiTestRepository) Stat(name string) (fs.FileInfo, error) {
	r.stats[name]++
	if name == "core/denied.go" {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrPermission}
	}
	return r.MapFS.Stat(name)
}

func checkWikiRepositoryCleanup(t *testing.T, base map[string]gitops.WikiFile, page func(string) gitops.WikiFile, files fstest.MapFS) {
	t.Run("repository paths/unchanged and shared references", func(t *testing.T) {
		before := maps.Clone(base)
		before["docs/wiki/Core.md"] = page("`core/gone.go` `core/gone.go:42` `core/denied.go`")
		before["docs/wiki/human/free.md"] = page("`core/human-missing.go`")
		after := maps.Clone(before)
		after["docs/wiki/New.md"] = page("new page without paths")
		repo := wikiTestRepository{MapFS: files, stats: map[string]int{}}
		if err := ValidateWiki(before, after, repo); err != nil {
			t.Fatal("untouched repository references blocked submission:", err)
		}
		if len(repo.stats) != 0 {
			t.Fatal("untouched paths were checked:", repo.stats)
		}
		after["docs/wiki/New.md"] = page("`core/gone.go#section` `core/agent/wiki.go` `core/agent/wiki.go:1`")
		issues := WikiIssues(after, repo)
		want := []string{
			`docs/wiki/Core.md: missing repository path "core/denied.go"`,
			`docs/wiki/Core.md: missing repository path "core/gone.go"`,
			`docs/wiki/New.md: missing repository path "core/gone.go"`,
		}
		if !slices.Equal(issues, want) {
			t.Fatalf("cleanup: want %v, got %v", want, issues)
		}
		if len(repo.stats) != 3 {
			t.Fatal("unexpected stat paths:", repo.stats)
		}
		for name, calls := range repo.stats {
			if calls != 1 {
				t.Errorf("%s: stat called %d times", name, calls)
			}
		}
		// A later submission must observe changed repository state, not an earlier cache.
		repo.MapFS = maps.Clone(files)
		repo.MapFS["core/gone.go"] = &fstest.MapFile{}
		if err := ValidateWiki(before, after, repo); err != nil {
			t.Fatal("submission reused stale missing result:", err)
		}
		repo.stats = map[string]int{}
		after["docs/wiki/Core.md"] = page("`core/agent/wiki.go:2`")
		after["docs/wiki/New.md"] = page("`core/agent/wiki.go` `core/agent/wiki.go:1`")
		if err := ValidateWiki(before, after, repo); err != nil {
			t.Fatal(err)
		}
		if len(repo.stats) != 1 || repo.stats["core/agent/wiki.go"] != 1 {
			t.Fatal("submission repeated stat:", repo.stats)
		}
		after["docs/wiki/New.md"] = page("`core/denied.go`")
		if err := ValidateWiki(before, after, repo); err == nil || err.Error() != `docs/wiki/New.md: missing repository path "core/denied.go"` {
			t.Fatal("stat error was not rejected:", err)
		}
	})
}

func checkWikiRoots(t *testing.T, base map[string]gitops.WikiFile, page func(string) gitops.WikiFile) {
	for _, root := range []string{"Docs/wiki/", "docs/Wiki/", "docs/wiki./", "docs/wiki /", "docs./wiki/", "docs /wiki/"} {
		t.Run(root, func(t *testing.T) {
			after := maps.Clone(base)
			after[root+"Core.md"] = page("outside")
			if err := ValidateWiki(base, after, fstest.MapFS{}); err == nil {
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
			if err := ValidateWiki(base, after, fstest.MapFS{}); (err == nil) != tc.valid {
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
			if err := ValidateWiki(base, after, fstest.MapFS{}); (err == nil) != tc.valid {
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
		if err := ValidateWiki(before, base, fstest.MapFS{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("unchanged index size and existing ignore", func(t *testing.T) {
		before := maps.Clone(base)
		before["docs/wiki/index.md"] = page(strings.Repeat("가", 12000))
		before["docs/wiki/.gitignore"] = wikiFile("file", "personal\n")
		after := maps.Clone(before)
		after["docs/wiki/Core.md"] = page("updated")
		if err := ValidateWiki(before, after, fstest.MapFS{}); err != nil {
			t.Fatal(err)
		}
		after["docs/wiki/.gitignore"] = wikiFile("file", ".obsidian/\n")
		if err := ValidateWiki(before, after, fstest.MapFS{}); err == nil {
			t.Fatal("existing ignore changed")
		}
	})
	t.Run("untouched collision remains cleanup work", func(t *testing.T) {
		before := maps.Clone(base)
		before["docs/wiki/human/Core.md"] = wikiFile("file", "human")
		after := maps.Clone(before)
		after["docs/wiki/index.md"] = page("[[Core]] [[free]]")
		if err := ValidateWiki(before, after, fstest.MapFS{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("deletion scans past old invalid links", func(t *testing.T) {
		before := maps.Clone(base)
		before["docs/wiki/index.md"] = page("![[free]] [[Core]]")
		after := maps.Clone(before)
		delete(after, "docs/wiki/Core.md")
		if err := ValidateWiki(before, after, fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "still linked") {
			t.Fatalf("missed deletion reference: %v", err)
		}
	})
	t.Run("cleanup", func(t *testing.T) {
		tree := maps.Clone(base)
		tree["docs/wiki/Free.md"] = page("[[gone]] [[another]]")
		tree["docs/wiki/sub/core.md"] = page("[[other]]")
		issues := strings.Join(WikiIssues(tree, fstest.MapFS{}), "\n")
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
