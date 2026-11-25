package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestAffectedPackages(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"AffectedMapsFilesToOwners", checkAffectedMapsFilesToOwners},
		{"AffectedAddsReverseImporters", checkAffectedAddsReverseImporters},
		{"AffectedRootOwnership", checkAffectedRootOwnership},
		{"AffectedReadDirectives", checkAffectedReadDirectives},
		{"AffectedWholeRepoTriggers", checkAffectedWholeRepoTriggers},
		{"AffectedEmptyForUnownedFiles", checkAffectedEmptyForUnownedFiles},
		{"AffectedFailures", checkAffectedFailures},
	} {
		t.Run(tc.name, tc.run)
	}
}

func fixedPackages(root string) ([]byte, error) {
	return os.ReadFile(filepath.Join(root, "packages.json"))
}

func packageRecords(root string, embeds map[string][]string) ([]byte, error) {
	imports := map[string][]string{
		"leaf": nil, "middle": {"leaf"}, "top": {"middle"},
		"testonly": {"leaf"}, "last": {"testonly"}, "internaltest": {"middle"},
		"other": nil, "pkg": nil, "pkg/nested": nil,
		"reader": nil, "consumer": {"reader"},
		"cmd/theora":         {"cmd/theora/console", "core/engine", "core/policy"},
		"cmd/theora/console": nil,
		"core/engine":        {"core/config"},
		"core/config":        {"."},
		"core/policy":        nil,
		"core/claude":        nil,
		"rootimporter":       {"."},
		"one":                nil,
	}
	if _, err := os.Stat(filepath.Join(root, "root.go")); err == nil {
		imports["."] = nil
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
		pkg := listedPackage{
			Dir:           full,
			ImportPath:    path.Join("example.org/project", dir),
			EmbedPatterns: embeds[dir],
			Module:        &struct{ Main bool }{true},
		}
		for _, dep := range deps {
			pkg.Imports = append(pkg.Imports, path.Join("example.org/project", dep))
		}
		if err := json.NewEncoder(&output).Encode(pkg); err != nil {
			return nil, err
		}
	}
	return output.Bytes(), nil
}

func newModule(t *testing.T, files map[string]string, embeds map[string][]string) string {
	root := t.TempDir()
	putFile(t, root, "go.mod", "module example.org/project\n\ngo 1.26\n")
	for name, content := range files {
		putFile(t, root, name, content)
	}
	data, err := packageRecords(root, embeds)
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
	t.Helper()
	var output bytes.Buffer
	if err := run(root, strings.NewReader(input), &output, fixedPackages); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); got != want {
		t.Fatalf("input %q: got %q; want %q", input, got, want)
	}
}

func checkAffectedMapsFilesToOwners(t *testing.T) {
	root := newModule(t, map[string]string{
		"pkg/console.go":        "package pkg\n",
		"pkg/assets/index.html": "<html></html>",
		"pkg/nested/a.go":       "package nested\n",
	}, nil)
	assertSelection(t, root, "pkg/assets/index.html\npkg/testdata/deleted.json\npkg/assets/index.html\n", "./pkg\n")
	assertSelection(t, root, "pkg/nested/testdata/old.json\n", "./pkg/nested\n")
	assertSelection(t, root, "pkg/deleted.go\n", "./pkg\n")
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
	}, nil)
	assertSelection(t, root, "leaf/testdata/input.json\n", "./internaltest\n./last\n./leaf\n./middle\n./testonly\n./top\n")
}

func checkAffectedRootOwnership(t *testing.T) {
	root := newModule(t, map[string]string{
		"root.go":                 "package project\n",
		"rootimporter/a.go":       "package rootimporter\nimport _ \"example.org/project\"\n",
		"cmd/theora/a.go":         "package main\n",
		"cmd/theora/console/a.go": "package console\n",
		"core/engine/a.go":        "package engine\n",
		"core/config/a.go":        "package config\n",
		"core/policy/a_test.go":   "//theora:reads **/*.go AGENTS.md roles/AGENTS.md\npackage policy\n",
		"roles/AGENTS.md":         "# harness\n",
	}, map[string][]string{".": {"roles", "all:extra"}})
	putFile(t, root, "web/go.mod", "module web\n\ngo 1.26\n")
	putFile(t, root, "web/src/x.tsx", "export const value = 1;\n")
	putFile(t, root, "docs/core/DESIGN.md", "# design\n")
	putFile(t, root, "README.md", "# readme\n")

	assertSelection(t, root, "web/src/x.tsx\ndocs/core/DESIGN.md\nREADME.md\n", "")
	assertSelection(t, root, "web/a.go\n", "./core/policy\n")
	assertSelection(t, root, "root.go\n", "./.\n./cmd/theora\n./core/config\n./core/engine\n./core/policy\n./rootimporter\n")
	assertSelection(t, root, "roles/AGENTS.md\n", "./.\n./cmd/theora\n./core/config\n./core/engine\n./core/policy\n./rootimporter\n")
	assertSelection(t, root, "roles/deleted.md\n", "./.\n./cmd/theora\n./core/config\n./core/engine\n./rootimporter\n")
	assertSelection(t, root, "extra/sub/deleted.txt\n", "./.\n./cmd/theora\n./core/config\n./core/engine\n./rootimporter\n")
	assertSelection(t, root, "AGENTS.md\n", "./core/policy\n")
	assertSelection(t, root, "core/engine/a.go\n", "./cmd/theora\n./core/engine\n./core/policy\n")
}

func checkAffectedReadDirectives(t *testing.T) {
	root := newModule(t, map[string]string{
		"reader/a.go": "package reader\n",
		"reader/a_test.go": strings.Join([]string{
			"//theora:reads web/index.html web/public/** web/src/**/*.css web/src/main.tsx",
			"//theora:reads docs/brand/logo/icon-*.png",
			"//theora:reads roles/*/**",
			"package reader",
			"// String literals alone must not trigger selection.",
			`var ignored = "docs/core/DESIGN.md"`,
		}, "\n"),
		"consumer/a.go": "package consumer\nimport _ \"example.org/project/reader\"\n",
	}, nil)

	for _, tc := range []struct {
		input string
		want  string
	}{
		{"web/index.html\n", "./reader\n"},
		{"web/public/push-worker.js\n", "./reader\n"},
		{"web/public/nested/a.js\n", "./reader\n"},
		{"web/src/styles/tokens.css\n", "./reader\n"},
		{"web/src/app.css\n", "./reader\n"},
		{"web/src/main.tsx\n", "./reader\n"},
		{"web/src/screens/chat/Progress.tsx\n", ""},
		{"docs/brand/logo/icon-64.png\n", "./reader\n"},
		{"docs/core/DESIGN.md\n", ""},
		{"roles/implementer/agent.md\n", "./reader\n"},
		{"roles/implementer/skills/a.md\n", "./reader\n"},
		{"roles/AGENTS.md\n", ""},
		{"web/public\n", ""},
	} {
		assertSelection(t, root, tc.input, tc.want)
	}
}

func checkAffectedWholeRepoTriggers(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum", "theora.gate.json", "cmd/affected/main.go", "cmd/affected/testdata/gone.json"} {
		t.Run(name, func(t *testing.T) {
			assertSelection(t, root, "docs/unmentioned.md\n"+name+"\n", "./...\n")
		})
	}
}

func checkAffectedEmptyForUnownedFiles(t *testing.T) {
	root := newModule(t, map[string]string{"one/a_test.go": "package one\nvar name = \"docs/unmentioned.md\"\n"}, nil)
	assertSelection(t, root, "docs/unmentioned.md\ntheora.budget.json\n", "")
	assertSelection(t, root, "\n", "")
}

type failedInput struct{}

type failedOutput struct{}

func checkAffectedFailures(t *testing.T) {
	root := newModule(t, map[string]string{"one/a.go": "package one\n"}, nil)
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
	if err := run(root, strings.NewReader("one/data.json\n"), failedOutput{}, fixedPackages); err == nil {
		t.Fatal("ignored package output error")
	}
	for _, directive := range []string{
		"//theora:reads",
		"//theora:reads ../outside.md",
		"//theora:reads /abs.md",
		`//theora:reads docs\a.md`,
		"//theora:reads docs/[*.md",
		"//theora:reads roles/",
		"//theora:reads roles/*/",
		"//theora:reads roles/**/",
		"//theora:reads web/src/**.css",
		"//theora:reads a**b",
		"//theora:reads docs//a.md",
	} {
		bad := newModule(t, map[string]string{"one/a_test.go": directive + "\npackage one\n"}, nil)
		if err := run(bad, strings.NewReader("one/data.json\n"), &output, fixedPackages); err == nil {
			t.Fatalf("accepted invalid directive %q", directive)
		}
	}
}
