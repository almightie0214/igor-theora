package structurecheck

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReportsUnformattedGoFile(t *testing.T) {
	formatted := "package sample\n\ntype Pair struct {\n\tShort  int\n\tLonger int\n}\n"
	unformatted := "package sample\n\ntype Pair struct {\n    Short int\n    Longer int\n}\n"
	for _, tc := range []struct {
		name, path, contents string
		kind                 FailureKind
		files                int
	}{
		{"formatted", "sample.go", formatted, "", 1},
		{"alignment", "sample.go", unformatted, FailureFormat, 1},
		{"test file", "sample_test.go", unformatted, FailureFormat, 1},
		{"theora excluded", ".theora/sample.go", unformatted, "", 0},
		{"relay excluded", ".relay/sample.go", unformatted, "", 0},
		{"parse failure", "sample.go", "package sample\nfunc broken(\n", FailureParse, 0},
		{"generated", "sample.go", "// Code generated test. DO NOT EDIT.\n" + unformatted, FailureFormat, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := writeTestFile(t, root, tc.path, tc.contents)
			result := Check(root)
			assertFormatDecision(t, result, tc.path, tc.kind)
			if len(result.Files) != tc.files {
				t.Fatalf("files = %d, want %d", len(result.Files), tc.files)
			}
			contents, err := os.ReadFile(path)
			if err != nil || string(contents) != tc.contents {
				t.Fatalf("checker changed source: %q, err = %v", contents, err)
			}
		})
	}
}

func TestCheckSkipsNestedRepositories(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, ".git", "gitdir: elsewhere\n")
	unformatted := "package sample\n\nfunc bad( ) {}\n"
	for _, path := range []string{"plain/bad.go", "linked/bad.go", "repo/bad.go", "deep/a/bad.go"} {
		writeTestFile(t, root, path, unformatted)
	}
	writeTestFile(t, root, "linked/.git", "gitdir: elsewhere\n")
	writeTestFile(t, root, "repo/.git/HEAD", "ref: refs/heads/main\n")
	writeTestFile(t, root, "deep/a/.git", "gitdir: elsewhere\n")
	writeTestFile(t, root, "deep/ok.go", "package sample\n")

	assertFormatDecision(t, Check(root), "plain/bad.go", FailureFormat)
	sources, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	var got []string
	for _, source := range sources {
		got = append(got, source.Path)
	}
	want := []string{"deep/ok.go", "plain/bad.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover() paths = %v, want %v", got, want)
	}

	sources, err = Discover(filepath.Join(root, "linked"))
	if err != nil || len(sources) != 1 || sources[0].Path != "bad.go" {
		t.Fatalf("Discover(linked) = %v, %v; want bad.go", sources, err)
	}
}

func assertFormatDecision(t *testing.T, result Result, path string, kind FailureKind) {
	t.Helper()
	want := 0
	if kind != "" {
		want = 1
	}
	if ExitCode(result) != want || len(result.Failures) != want || len(result.MetricFindings) != 0 || len(result.OperationalFailures) != 0 {
		t.Fatalf("unexpected decision: exit = %d, result = %+v", ExitCode(result), result)
	}
	if want != 0 && (result.Failures[0].Kind != kind || result.Failures[0].Path != path) {
		t.Fatalf("failure = %+v, want %s for %s", result.Failures[0], kind, path)
	}
	assertFormatReport(t, result, kind, want)
}

func assertFormatReport(t *testing.T, result Result, kind FailureKind, want int) {
	t.Helper()
	report := newReport(result)
	if report.Summary.Findings != want || report.Summary.HardFindings != want || report.Summary.BlockingFindings != want || !report.Summary.Complete {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if want != 0 && (report.Findings[0].Severity != SeverityHard || report.Findings[0].Excepted || report.Findings[0].Metric != string(kind)) {
		t.Fatalf("finding = %+v, want unexcepted hard %s", report.Findings[0], kind)
	}
}
