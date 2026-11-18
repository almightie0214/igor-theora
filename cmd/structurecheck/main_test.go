package main

import (
	"bytes"
	"encoding/json"
	"go/format"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func TestStructureReport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	hardSource := "package sample\nfunc f(){" + strings.Repeat("if true {", 5) + strings.Repeat("}", 5) + "}\n"
	for _, tc := range []struct {
		name, source string
		exit         int
		flags        []string
	}{
		{name: "clean", source: "package sample\nfunc f() {}\n"},
		{name: "soft", source: "package sample\n" + strings.Repeat("var _ = 1\n", 401)},
		{name: "hard", source: hardSource, exit: 1},
		{name: "syntax", source: "package sample\nfunc broken( {", exit: 1},
		{name: "unknown flag", flags: []string{"-unknown"}, exit: 2},
		{name: "invalid files flag", flags: []string{"-files=invalid"}, exit: 2},
		{name: "positional", flags: []string{"unexpected"}, exit: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			initFixture(t, root)
			if tc.source != "" {
				writeFixture(t, root, "sample.go", tc.source)
			}
			if tc.name == "clean" {
				writeFixture(t, root, ".gitignore", "/node_modules/\n")
				writeFixture(t, root, "node_modules/dependency.go", hardSource)
			}
			args := append([]string{"-root", root}, tc.flags...)
			var plain, diag bytes.Buffer
			code := run(args, &plain, &diag)
			if code != tc.exit {
				t.Fatalf("exit=%d want=%d stderr=%s stdout=%s", code, tc.exit, &diag, &plain)
			}
			var again, againDiag bytes.Buffer
			if run(args, &again, &againDiag) != code || again.String() != plain.String() || againDiag.String() != diag.String() {
				t.Fatal("report is not deterministic")
			}
			var report map[string]json.RawMessage
			if err := json.Unmarshal(plain.Bytes(), &report); err != nil {
				t.Fatal(err, plain.String())
			}
			if _, ok := report["files"]; ok {
				t.Fatal("default report exposes file inventory")
			}
			if len(plain.Bytes()) >= 16<<10 || !bytes.HasSuffix(plain.Bytes(), []byte("\n")) {
				t.Fatal("unbounded or unterminated output")
			}
			for _, key := range []string{"root", "summary", "findings", "errors"} {
				if report[key] == nil {
					t.Fatal("missing", key)
				}
			}
			if tc.flags != nil {
				return
			}
			checkInventory(t, args, code, report, diag.String())
		})
	}
	t.Run("physical source position", func(t *testing.T) {
		root := t.TempDir()
		initFixture(t, root)
		writeFixture(t, root, "sample.go", "package sample\n//line virtual.go:999\nfunc broken( {\n")
		var output, diag bytes.Buffer
		if run([]string{"-root", root}, &output, &diag) != 1 {
			t.Fatal(output.String(), diag.String())
		}
		if !bytes.Contains(output.Bytes(), []byte(`"line":3`)) || bytes.Contains(output.Bytes(), []byte("virtual.go")) {
			t.Fatalf("wrong source position: %s", &output)
		}
	})
	t.Run("bare repository is not a worktree", func(t *testing.T) {
		root := t.TempDir()
		initFixture(t, root, "--bare")
		checkDiscoveryFailure(t, root)
	})
	checkDiscoveryFailure(t, filepath.Join(t.TempDir(), "missing"))
	var diag bytes.Buffer
	root := t.TempDir()
	initFixture(t, root)
	if run([]string{"-root", root}, brokenWriter{}, &diag) != 2 {
		t.Fatal("write error ignored")
	}
}

func checkDiscoveryFailure(t *testing.T, root string) {
	t.Helper()
	var output, diag bytes.Buffer
	if run([]string{"-root", root}, &output, &diag) != 2 {
		t.Fatalf("not a Git worktree: want exit 2, got stdout=%s stderr=%s", &output, &diag)
	}
	var report struct {
		Summary struct{ Complete bool }
		Errors  []struct{ Kind string }
	}
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatal(err, output.String())
	}
	if report.Summary.Complete || len(report.Errors) != 1 || report.Errors[0].Kind != "discovery" {
		t.Fatalf("want incomplete discovery report, got %s", &output)
	}
}

func checkInventory(t *testing.T, args []string, code int, report map[string]json.RawMessage, diag string) {
	t.Helper()
	var summary struct {
		Files int `json:"files"`
		Soft  int `json:"soft_warnings"`
	}
	if err := json.Unmarshal(report["summary"], &summary); err != nil {
		t.Fatal(err)
	}
	if code == 0 && summary.Files != 1 {
		t.Fatalf("successful report measured %d files, want 1", summary.Files)
	}
	if summary.Soft > 0 && !bytes.Contains(report["findings"], []byte(`"soft"`)) {
		t.Fatal("summary lost soft findings")
	}
	var full, fullDiag bytes.Buffer
	if run(append([]string{"-files"}, args...), &full, &fullDiag) != code || fullDiag.String() != diag {
		t.Fatal("files flag changed decision")
	}
	var inventory map[string]json.RawMessage
	if err := json.Unmarshal(full.Bytes(), &inventory); err != nil {
		t.Fatal(err)
	}
	if inventory["files"] == nil {
		t.Fatal("files flag omitted inventory")
	}
	delete(inventory, "files")
	if !reflect.DeepEqual(inventory, report) {
		t.Fatal("files flag changed other fields")
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, os.ErrPermission }

func initFixture(t *testing.T, root string, options ...string) {
	t.Helper()
	repo, err := gitops.CloneBoundary(root)
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"init", "-b", "main", "--template="}, options...)
	if _, err := repo.Local(t.Context(), root, args...); err != nil {
		t.Fatal(err)
	}
}

func writeFixture(t *testing.T, root, name, source string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data := []byte(source)
	if strings.HasSuffix(name, ".go") {
		if formatted, err := format.Source(data); err == nil {
			data = formatted
		}
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
