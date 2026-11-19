package main

import (
	bytes "bytes"
	json "encoding/json"
	errors "errors"
	os "os"
	path "path"
	filepath "path/filepath"
	strings "strings"
	testing "testing"
)

func TestAffectedPackages(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"AffectedMapsFilesToPackages", checkAffectedMapsFilesToPackages},
		{"AffectedAddsReverseImporters", checkAffectedAddsReverseImporters},
		{"AffectedMapsDocsByTestMentions", checkAffectedMapsDocsByTestMentions},
		{"AffectedFollowsConsolePackage", checkAffectedFollowsConsolePackage},
		{"AffectedFindsWebTestsOutsideGoPackages", checkAffectedFindsWebTestsOutsideGoPackages},
		{"AffectedWholeRepoTriggers", checkAffectedWholeRepoTriggers},
		{"AffectedEmptyForUnmentionedDocs", checkAffectedEmptyForUnmentionedDocs},
		{"AffectedFailures", checkAffectedFailures},
	} {
		t.Run(tc.name, tc.run)
	}
}
func fixedPackages(root string) ([]byte, error) {
	return os.ReadFile(filepath.Join(root, "packages.json"))
}

func packageRecords(root string) ([]byte, error) {
	imports := map[string][]string{
		"web": nil, "web/nested": nil, "leaf": nil,
		"middle": {"leaf"}, "top": {"middle"}, "testonly": {"leaf"},
		"last": {"testonly"}, "internaltest": {"middle"}, "other": nil,
		"exact": nil, "basename": nil, "docreader": nil, "consumer": {"docreader", "directory"},
		"badglob": nil, "glob": nil, "directory": nil, "rootglob": nil,
		"parent": nil, "wrong": nil, "split": nil, "one": nil,
		"cmd/theora": {"cmd/theora/console", "core/engine"}, "cmd/theora/console": nil,
		"core/engine": nil, "core/policy": nil, "core/store": nil, "core/config": nil,
		"cmd/theora/webcheck": nil, "rootimporter": {"."},
	}
	if _, err := os.Stat(filepath.Join(root, "root.go")); err == nil {
		imports["."] = nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	consumer, err := os.ReadFile(filepath.Join(root, "consumer", "a.go"))
	if err == nil {
		if strings.Contains(string(consumer), "example.org/project/directory") {
			imports["consumer"] = []string{"directory"}
		} else {
			imports["consumer"] = []string{"docreader"}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var output bytes.Buffer
	for dir, deps := range imports {
		full := filepath.Join(root, filepath.FromSlash(dir))
		if _, err := os.Stat(full); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		pkg := listedPackage{Dir: full, ImportPath: path.Join("example.org/project", dir), Module: &struct{ Main bool }{true}}
		for _, dep := range deps {
			pkg.Imports = append(pkg.Imports, path.Join("example.org/project", dep))
		}
		if err := json.NewEncoder(&output).Encode(pkg); err != nil {
			return nil, err
		}
	}
	return output.Bytes(), nil
}

func newModule(t *testing.T, files map[string]string) string {
	root := t.TempDir()
	putFile(t, root, "go.mod", "module example.org/project\n\ngo 1.26\n")
	for name, content := range files {
		putFile(t, root, name, content)
	}
	data, err := packageRecords(root)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, root, "packages.json", string(data))

	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	return root
}

func putFile(t *testing.T, root, name, content string) {
	full := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertSelection(t *testing.T, root, input, want string) {
	var output bytes.Buffer
	if err := run(root, strings.NewReader(input), &output, fixedPackages); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); got != want {
		t.Fatalf("input %q: got %q; want %q", input, got, want)
	}
}

func checkAffectedMapsFilesToPackages(t *testing.T) {
	root := newModule(t, map[string]string{
		"web/console.go":        "package web\nimport _ \"embed\"\n//go:embed assets/index.html\nvar page string\n",
		"web/assets/index.html": "<html></html>",
		"web/nested/a.go":       "package nested\n",
	})
	assertSelection(t, root, "web/assets/index.html\nweb/testdata/deleted.json\nweb/assets/index.html\n", "./web\n")
	assertSelection(t, root, "web/nested/testdata/old.json\n", "./web/nested\n")
	assertSelection(t, root, "web/deleted.go\n", "./core/policy\n./web\n")
}

func checkAffectedAddsReverseImporters(t *testing.T) {
	root := newModule(t, map[string]string{
		"leaf/a.go":              "package leaf\n",
		"middle/a.go":            "package middle\nimport _ \"example.org/project/leaf\"\n",
		"top/a.go":               "package top\nimport _ \"example.org/project/middle\"\n",
		"testonly/a.go":          "package testonly\n",
		"testonly/a_test.go":     "package testonly_test\nimport _ \"example.org/project/leaf\"\n",
		"last/a.go":              "package last\nimport _ \"example.org/project/testonly\"\n",
		"internaltest/a.go":      "package internaltest\n",
		"internaltest/a_test.go": "package internaltest\nimport _ \"example.org/project/middle\"\n",
		"other/a.go":             "package other\n",
	})
	assertSelection(t, root, "leaf/testdata/input.json\n", "./internaltest\n./last\n./leaf\n./middle\n./testonly\n./top\n")
}

func checkAffectedMapsDocsByTestMentions(t *testing.T) {
	t.Run("module", func(t *testing.T) {
		root := newModule(t, map[string]string{
			"exact/a_test.go":     "package exact\nvar name = \"notes/topic.md\"\n",
			"basename/a_test.go":  "package basename\nvar name = `topic.md`\n",
			"docreader/a.go":      "package docreader\n",
			"docreader/a_test.go": "package docreader\nvar name = \"notes/topic.md\"\n",
			"consumer/a.go":       "package consumer\nimport _ \"example.org/project/docreader\"\n",
			"badglob/a_test.go":   "package badglob\nvar name = \"[*.md\"\n",
			"glob/a_test.go":      "package glob\nvar names = []string{\"notes\", \"design\", \"05-*.md\"}\n",
			"directory/a_test.go": "package directory\nvar name = \"roles\"\n",
			"rootglob/a_test.go":  "package rootglob\nvar name = \"05-*.md\"\n",
			"parent/a_test.go":    "package parent\nvar name = \"manual/chapters\"\n",
			"wrong/a_test.go":     "package wrong\nvar names = []string{\"design\", \"05-*.md\", \"[*.md\"}\n",
			"split/a_test.go":     "package split\nvar names = []string{\"design\", \"05-*.md\"}\n",
			"split/b_test.go":     "package split\nvar names = []string{\"notes\"}\n",
		})
		assertSelection(t, root, "notes/topic.md\n", "./basename\n./consumer\n./docreader\n./exact\n./glob\n./split\n")
		assertSelection(t, root, "notes/design/05-storage.md\n", "./glob\n./split\n")
		assertSelection(t, root, "05-storage.md\n", "./glob\n./rootglob\n./split\n./wrong\n")
		assertSelection(t, root, "roles/agent.md\n", "./directory\n")
		assertSelection(t, root, "roles/implementer/agent.md\n", "./directory\n")
		assertSelection(t, root, "unmentioned/design/05-storage.md\n", "")
		assertSelection(t, root, "manual/chapters/intro.md\n", "./parent\n")
	})
}

func checkAffectedFollowsConsolePackage(t *testing.T) {
	root := newModule(t, map[string]string{
		"cmd/theora/a.go":              "package main\nimport (\n_ \"example.org/project/cmd/theora/console\"\n_ \"example.org/project/core/engine\"\n)\n",
		"cmd/theora/console/a.go":      "package console\n",
		"cmd/theora/console/screen.js": "export const screen = 1;\n",
		"core/engine/a.go":             "package engine\n",
	})
	// A core change reaches the command through its import, never through the screen package.
	assertSelection(t, root, "core/engine/a.go\n", "./cmd/theora\n./core/engine\n./core/policy\n")
	assertSelection(t, root, "cmd/theora/console/screen.js\n", "./cmd/theora\n./cmd/theora/console\n")
}

func checkAffectedFindsWebTestsOutsideGoPackages(t *testing.T) {
	root := newModule(t, map[string]string{
		"root.go":                         "package project\n",
		"rootimporter/a.go":               "package rootimporter\nimport _ \"example.org/project\"\n",
		"cmd/theora/webcheck/web_test.go": "package webcheck\nvar path = \"web\"\n",
		"cmd/theora/a.go":                 "package main\n",
	})
	// This nested module has no package in the root go list ./... result.
	putFile(t, root, "web/go.mod", "module web\n\ngo 1.26\n")
	putFile(t, root, "web/src/x.tsx", "export const value = 1;\n")
	assertSelection(t, root, "web/src/x.tsx\n", "./.\n./cmd/theora/webcheck\n./rootimporter\n")
	assertSelection(t, root, "cmd/theora/a.go\n", "./cmd/theora\n./core/policy\n")
	assertSelection(t, root, "web/a.go\n", "./.\n./core/policy\n./rootimporter\n")
	assertSelection(t, root, "web\n", "./.\n./rootimporter\n")
}

func checkAffectedWholeRepoTriggers(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum", "theora.gate.json", "cmd/affected/main.go", "cmd/affected/testdata/gone.json"} {
		t.Run(name, func(t *testing.T) {
			assertSelection(t, root, "docs/unmentioned.md\n"+name+"\n", "./...\n")
		})
	}
}

func checkAffectedEmptyForUnmentionedDocs(t *testing.T) {
	root := newModule(t, map[string]string{"one/a_test.go": "package one\nvar name = \"other.md\"\n"})
	assertSelection(t, root, "docs/unmentioned.md\ntheora.budget.json\n", "")
	assertSelection(t, root, "\n", "")
}

type failedInput struct{}

type failedOutput struct{}

func checkAffectedFailures(t *testing.T) {
	root := newModule(t, map[string]string{"one/a.go": "package one\nimport _ \"example.org/missing\"\n"})
	var output bytes.Buffer
	if err := run(root, strings.NewReader("one/a.go\n"), &output, func(string) ([]byte, error) { return nil, errors.New("missing package") }); err == nil || !strings.Contains(err.Error(), "go list packages") {
		t.Fatalf("got %v; want go list error", err)
	}
	if output.Len() != 0 {
		t.Fatalf("failed command emitted %q", output.String())
	}
	for _, input := range []string{"../outside.md\n", "/outside.md\n", "docs\\outside.md\n"} {
		if err := run(root, strings.NewReader(input), &output, fixedPackages); err == nil {
			t.Fatalf("accepted invalid path %q", input)
		}
	}
	if err := run(root, failedInput{}, &output, fixedPackages); err == nil || !strings.Contains(err.Error(), "input failed") {
		t.Fatalf("got %v; want input error", err)
	}
	if err := run(root, strings.NewReader("go.mod\n"), failedOutput{}, fixedPackages); err == nil {
		t.Fatal("ignored output error")
	}
	putFile(t, root, "one/a.go", "package one\n")
	if err := run(root, strings.NewReader("one/data.json\n"), failedOutput{}, fixedPackages); err == nil {
		t.Fatal("ignored package output error")
	}
}
