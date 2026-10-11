package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// A fixture's listing is frozen before the selector runs; no Go subprocesses.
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
		"core/policy": nil, "core/store": nil, "core/config": nil,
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
		pkg := listedPackage{Dir: full, ImportPath: "example.org/project/" + dir, Module: &struct{ Main bool }{true}}
		for _, dep := range deps {
			pkg.Imports = append(pkg.Imports, "example.org/project/"+dep)
		}
		if err := json.NewEncoder(&output).Encode(pkg); err != nil {
			return nil, err
		}
	}
	return output.Bytes(), nil
}

func TestAffectedLoaderParsesGoList(t *testing.T) {
	root := newModule(t, map[string]string{"leaf/a_test.go": "package leaf\nvar name = \"roles\"\n", "top/a.go": "package top\n"})
	data := `{"Dir":` + strconv.Quote(filepath.Join(root, "leaf")) + `,"ImportPath":"example/leaf","Module":{"Main":true}}
{"Dir":` + strconv.Quote(filepath.Join(root, "top")) + `,"ImportPath":"example/top","Imports":["example/leaf"],"Module":{"Main":true}}
{"Dir":` + strconv.Quote(filepath.Join(root, "top")) + `,"ImportPath":"example/top [example/top.test]","Imports":["example/leaf"],"Module":{"Main":true}}
{"Dir":"ignored","ImportPath":"external","Module":{"Main":false}}
{"ImportPath":"fmt"}`
	packages, reverse, err := loadPackages(root, func(dir string) ([]byte, error) {
		if dir != root {
			t.Fatalf("list root = %q, want %q", dir, root)
		}
		return []byte(data), nil
	})
	if err != nil || len(packages) != 2 || !mentionsPath("roles/agent.md", packages["leaf"]) || !reflect.DeepEqual(reverse["leaf"], []string{"top", "top"}) {
		t.Fatalf("packages=%v reverse=%v error=%v", packages, reverse, err)
	}
	for _, invalid := range []string{"{", data + "\n{"} {
		if _, _, err := loadPackages(root, func(string) ([]byte, error) { return []byte(invalid), nil }); err == nil || !strings.Contains(err.Error(), "decode go list") {
			t.Fatalf("invalid JSON error = %v", err)
		}
	}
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
	// Keep fixtures offline and independent of ambient Go flags.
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

func TestAffectedMapsFilesToPackages(t *testing.T) {
	root := newModule(t, map[string]string{
		"web/console.go":        "package web\nimport _ \"embed\"\n//go:embed assets/index.html\nvar page string\n",
		"web/assets/index.html": "<html></html>",
		"web/nested/a.go":       "package nested\n",
	})
	assertSelection(t, root, "web/assets/index.html\nweb/testdata/deleted.json\nweb/assets/index.html\n", "./web\n")
	assertSelection(t, root, "web/nested/testdata/old.json\n", "./web/nested\n")
	assertSelection(t, root, "web/deleted.go\n", "./core/policy\n./web\n")
}

func TestAffectedAddsReverseImporters(t *testing.T) {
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

func TestAffectedMapsDocsByTestMentions(t *testing.T) {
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
	t.Run("repository", func(t *testing.T) {
		t.Setenv("GOPROXY", "off")
		t.Setenv("GOSUMDB", "off")
		t.Setenv("GOFLAGS", "")
		t.Setenv("GOWORK", "off")
		for changed, dir := range map[string]string{
			"docs/core/design/05-storage.md": "core/store",
			"docs/core/design/11-config.md":  "core/config",
		} {
			var output bytes.Buffer
			if err := run(filepath.Join("..", ".."), strings.NewReader(changed+"\n"), &output, packageRecords); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains("\n"+output.String(), "\n./"+dir+"\n") {
				t.Fatalf("%s missing from command output %q", dir, output.String())
			}
		}
	})
}

func TestAffectedMentionsAncestorDirectories(t *testing.T) {
	root := newModule(t, map[string]string{
		"directory/a.go":      "package directory\n",
		"directory/a_test.go": "package directory\nvar name = \"roles\"\n",
		"consumer/a.go":       "package consumer\nimport _ \"example.org/project/directory\"\n",
		"parent/a_test.go":    "package parent\nvar name = \"manual/chapters\"\n",
	})
	assertSelection(t, root, "roles/implementer/agent.md\n", "./consumer\n./directory\n")
	assertSelection(t, root, "roles/maestro/nested/input.md\n", "./consumer\n./directory\n")
	assertSelection(t, root, "manual/chapters/topic/nested/intro.md\n", "./parent\n")
	assertSelection(t, root, "other/roles/agent.md\nroles-other/agent.md\nmanual/chapters-other/intro.md\n", "")
}

func TestAffectedWholeRepoTriggers(t *testing.T) {
	root := t.TempDir() // No valid module: these inputs must bypass go list.
	for _, name := range []string{"go.mod", "go.sum", "theora.gate.json", "cmd/affected/main.go", "cmd/affected/testdata/gone.json"} {
		t.Run(name, func(t *testing.T) {
			assertSelection(t, root, "docs/unmentioned.md\n"+name+"\n", "./...\n")
		})
	}
}

func TestAffectedAddsPolicyForGoChanges(t *testing.T) {
	root := newModule(t, map[string]string{
		"one/a.go":         "package one\n",
		"core/policy/a.go": "package policy\n",
	})
	assertSelection(t, root, "one/a.go\none/deleted_test.go\n", "./core/policy\n./one\n")
	assertSelection(t, root, "removed/a.go\n", "./core/policy\n")
	assertSelection(t, root, "one/data.json\n", "./one\n")
	assertSelection(t, root, "core/policy/a.go\n", "./core/policy\n")
}

func TestAffectedEmptyForUnmentionedDocs(t *testing.T) {
	root := newModule(t, map[string]string{"one/a_test.go": "package one\nvar name = \"other.md\"\n"})
	assertSelection(t, root, "docs/unmentioned.md\ntheora.budget.json\n", "")
	assertSelection(t, root, "\n", "")
}

type failedInput struct{}

func (failedInput) Read([]byte) (int, error) { return 0, errors.New("input failed") }

type failedOutput struct{}

func (failedOutput) Write([]byte) (int, error) { return 0, errors.New("output failed") }

func TestAffectedFailures(t *testing.T) {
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
