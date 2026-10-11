package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReportOmitsFilesByDefault(t *testing.T) {
	binary := buildChecker(t)
	root := t.TempDir()
	writeFixture(t, root, "a.go", "package sample\n\nfunc first() {}\n")
	writeFixture(t, root, "nested/b.go", "package sample\n\nfunc second() {}\n")
	writeFixture(t, root, "soft.go", formattedFixture(t, logicalLineFixture(401)))
	result := runChecker(t, binary, "-root", root)
	assertSeverityCount(t, result.stdout, "soft", 1)
	if result.exit != 0 {
		t.Fatalf("fixture exit = %d; stderr = %q\n%s", result.exit, result.stderr, result.stdout)
	}
	report := assertReportShape(t, result.stdout, false)
	if len(result.stdout) >= 16*1024 {
		t.Fatalf("default report is %d bytes, want less than 16 KiB", len(result.stdout))
	}
	var summary struct {
		Files     int `json:"files"`
		Functions int `json:"functions"`
	}
	if err := json.Unmarshal(report["summary"], &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Files != 3 || summary.Functions != 2 {
		t.Fatalf("file inventory was lost from summary: %+v", summary)
	}
	t.Logf("default fixture report: %d bytes", len(result.stdout))
}

func TestReportIncludesFilesWithFlag(t *testing.T) {
	binary := buildChecker(t)
	root := t.TempDir()
	writeFixture(t, root, "nested/clean.go", "package sample\n\nfunc clean() {}\n")
	result := runChecker(t, binary, "-root", root, "-files")
	if result.exit != 0 {
		t.Fatalf("exit = %d; stderr = %q\n%s", result.exit, result.stderr, result.stdout)
	}
	assertReportShape(t, result.stdout, true)
	assertReport(t, result.stdout, true, "nested/clean.go", 0)
	var report struct {
		Files []struct {
			LogicalLines int `json:"logical_lines"`
			Functions    []struct {
				Identity string `json:"identity"`
			} `json:"functions"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(result.stdout), &report); err != nil {
		t.Fatal(err)
	}
	file := report.Files[0]
	if file.LogicalLines != 2 || len(file.Functions) != 1 || file.Functions[0].Identity != "clean" {
		t.Fatalf("per-file measurements = %+v", file)
	}
}

func TestFilesFlagDoesNotChangeDecisionOrOtherFields(t *testing.T) {
	binary := buildChecker(t)
	clean := t.TempDir()
	writeFixture(t, clean, "clean.go", "package sample\n")
	hard := t.TempDir()
	writeFixture(t, hard, "hard.go", formattedFixture(t, nestedIfFixture(5)))
	parsed := t.TempDir()
	writeFixture(t, parsed, "bad.go", "package sample\nfunc broken( {\n")
	operational := t.TempDir()
	writeFixture(t, operational, "hard.go", formattedFixture(t, nestedIfFixture(5)))
	writeFixture(t, operational, "structure-exceptions.json", "{")
	tests := []struct {
		name string
		args []string
		exit int
	}{
		{"clean", []string{"-root", clean}, 0},
		{"empty", []string{"-root", t.TempDir()}, 0},
		{"hard", []string{"-root", hard}, 1},
		{"parse", []string{"-root", parsed}, 1},
		{"operational and hard", []string{"-root", operational}, 2},
		{"missing root", []string{"-root", filepath.Join(t.TempDir(), "missing")}, 2},
		{"unknown flag", []string{"-unknown"}, 2},
		{"positional argument", []string{"unexpected"}, 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plain := runChecker(t, binary, test.args...)
			full := runChecker(t, binary, append([]string{"-files"}, test.args...)...)
			if plain.exit != test.exit || full.exit != test.exit || plain.stderr != full.stderr {
				t.Fatalf("flag changed decision/diagnostics: plain=%+v full=%+v", plain, full)
			}
			plainReport := assertReportShape(t, plain.stdout, false)
			fullReport := assertReportShape(t, full.stdout, true)
			delete(fullReport, "files")
			if !reflect.DeepEqual(plainReport, fullReport) {
				t.Fatalf("flag changed other fields:\n%s\n%s", plain.stdout, full.stdout)
			}
			explicitFalse := runChecker(t, binary, append([]string{"-files=false"}, test.args...)...)
			if explicitFalse != plain {
				t.Fatalf("-files=false differs from default: %+v", explicitFalse)
			}
		})
	}
}

func TestReportRejectsInvalidFilesFlag(t *testing.T) {
	var stdout, stderr strings.Builder
	exit := run([]string{"-files=invalid"}, &stdout, &stderr)
	if exit != 2 || stderr.Len() == 0 {
		t.Fatalf("invalid boolean: exit=%d stderr=%q", exit, stderr.String())
	}
	report := assertReportShape(t, stdout.String(), false)
	if bytes.Equal(report["errors"], []byte("[]")) {
		t.Fatal("invalid boolean must produce an invocation error")
	}
}

func assertReportShape(t *testing.T, output string, includeFiles bool) map[string]json.RawMessage {
	t.Helper()
	var report map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, output)
	}
	keys := []string{"policy_digest", "root", "summary", "findings", "exceptions", "errors"}
	if includeFiles {
		keys = []string{"policy_digest", "root", "summary", "files", "findings", "exceptions", "errors"}
	}
	if len(report) != len(keys) {
		t.Fatalf("unexpected top-level keys: %v", report)
	}
	previous := -1
	for _, key := range keys {
		if _, ok := report[key]; !ok {
			t.Fatalf("missing %q", key)
		}
		position := strings.Index(output, `"`+key+`":`)
		// Summary has similarly named counters, so locate arrays explicitly.
		if key == "files" || key == "findings" || key == "exceptions" || key == "errors" {
			position = strings.Index(output, `"`+key+`":[`)
		}
		if position <= previous {
			t.Fatalf("key %q out of order or collection is not an array: %s", key, output)
		}
		previous = position
	}
	if !bytes.HasSuffix([]byte(output), []byte("\n")) {
		t.Fatal("report is not LF-terminated")
	}
	return report
}
