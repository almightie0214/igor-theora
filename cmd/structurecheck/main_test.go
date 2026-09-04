package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuiltBinaryExitContractAndDeterministicReport(t *testing.T) {
	binary := buildChecker(t)

	cleanRoot := t.TempDir()
	writeFixture(t, cleanRoot, "nested/clean.go", "package sample\nfunc clean() {}\n")
	cleanFirst := runCheckerAt(t, binary, cleanRoot)
	cleanSecond := runCheckerAt(t, binary, cleanRoot)
	if cleanFirst.exit != 0 || cleanSecond.exit != 0 {
		t.Fatalf("clean exits = %d, %d; stderr = %q", cleanFirst.exit, cleanSecond.exit, cleanFirst.stderr)
	}
	if cleanFirst.stdout != cleanSecond.stdout {
		t.Fatalf("clean stdout is not deterministic:\n%s\n%s", cleanFirst.stdout, cleanSecond.stdout)
	}
	assertReport(t, cleanFirst.stdout, true, "nested/clean.go", 0)

	softRoot := t.TempDir()
	writeFixture(t, softRoot, "soft.go", logicalLineFixture(401))
	soft := runChecker(t, binary, "-root", softRoot)
	if soft.exit != 0 {
		t.Fatalf("soft-only exit = %d, want 0; stderr = %q\n%s", soft.exit, soft.stderr, soft.stdout)
	}
	assertSeverityCount(t, soft.stdout, "soft", 1)

	hardRoot := t.TempDir()
	writeFixture(t, hardRoot, "hard.go", nestedIfFixture(5))
	hard := runChecker(t, binary, "-root", hardRoot)
	if hard.exit != 1 {
		t.Fatalf("hard exit = %d, want 1; stderr = %q\n%s", hard.exit, hard.stderr, hard.stdout)
	}
	assertReport(t, hard.stdout, true, "hard.go", 1)

	parseRoot := t.TempDir()
	writeFixture(t, parseRoot, "bad.go", "package sample\nfunc broken( {\n")
	parsed := runChecker(t, binary, "-root", parseRoot)
	if parsed.exit != 1 {
		t.Fatalf("parse exit = %d, want 1; stderr = %q\n%s", parsed.exit, parsed.stderr, parsed.stdout)
	}
	assertParseFinding(t, parsed.stdout)

	invalid := runChecker(t, binary, "-unknown")
	if invalid.exit != 2 || strings.TrimSpace(invalid.stderr) == "" {
		t.Fatalf("invalid invocation = exit %d stderr %q, want exit 2 diagnostic", invalid.exit, invalid.stderr)
	}
	assertReport(t, invalid.stdout, false, "", 0)
}

func TestBuiltBinarySanitizesInvalidManifestPaths(t *testing.T) {
	binary := buildChecker(t)
	invalidPaths := []string{"../outside.go", `C:\outside.go`, `internal\file.go`, ""}
	for _, invalidPath := range invalidPaths {
		t.Run(invalidPath, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, "clean.go", "package sample\n")
			writeFixture(t, root, "structure-exceptions.json", manifestWithPath(invalidPath))

			result := runChecker(t, binary, "-root", root)
			if result.exit != 1 {
				t.Fatalf("exit = %d, want 1; stderr = %q\n%s", result.exit, result.stderr, result.stdout)
			}
			assertCanonicalManifestPaths(t, result.stdout)
		})
	}
}

func TestBuiltBinaryOperationalFailureOverridesHardFinding(t *testing.T) {
	binary := buildChecker(t)
	root := t.TempDir()
	writeFixture(t, root, "a_hard.go", nestedIfFixture(5))
	writeFixture(t, root, "structure-exceptions.json", "{")

	result := runChecker(t, binary, "-root", root)
	if result.exit != 2 {
		t.Fatalf("exit = %d, want 2; stderr = %q\n%s", result.exit, result.stderr, result.stdout)
	}
	var report struct {
		Summary struct {
			BlockingFindings int  `json:"blocking_findings"`
			Complete         bool `json:"complete"`
		} `json:"summary"`
		Files  []json.RawMessage `json:"files"`
		Errors []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal([]byte(result.stdout), &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, result.stdout)
	}
	if report.Summary.Complete || report.Summary.BlockingFindings == 0 || len(report.Files) != 1 || len(report.Errors) != 1 {
		t.Fatalf("combined report = %#v, want preserved hard finding plus operational error", report)
	}
}

type commandResult struct {
	exit   int
	stdout string
	stderr string
}

func buildChecker(t *testing.T) string {
	t.Helper()
	root := repositoryRoot(t)
	name := "structurecheck"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	command := exec.Command("go", "build", "-o", binary, "./cmd/structurecheck")
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("go build error = %v\n%s", err, output)
	}
	return binary
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller() failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func runChecker(t *testing.T, binary string, arguments ...string) commandResult {
	t.Helper()
	return runCommand(t, exec.Command(binary, arguments...))
}

func runCheckerAt(t *testing.T, binary, directory string) commandResult {
	t.Helper()
	command := exec.Command(binary)
	command.Dir = directory
	return runCommand(t, command)
}

func runCommand(t *testing.T, command *exec.Cmd) commandResult {
	t.Helper()
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	exit := 0
	if err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) {
			t.Fatalf("run checker error = %v", err)
		}
		exit = exitError.ExitCode()
	}
	return commandResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

func writeFixture(t *testing.T, root, relative, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func manifestWithPath(path string) string {
	contents, _ := json.Marshal(map[string]any{
		"schema_version": 1, "policy_revision": "b0-structure-v1",
		"entries": []map[string]any{{
			"path": path, "kind": "fixture", "metrics": []string{"file.logical_lines"},
			"reason": "fixture", "review_when": "remove",
		}},
	})
	return string(contents)
}

func logicalLineFixture(lines int) string {
	var source strings.Builder
	source.WriteString("package sample\n")
	for index := 1; index < lines; index++ {
		source.WriteString("var value")
		source.WriteString(strings.Repeat("x", index))
		source.WriteString(" = 1\n")
	}
	return source.String()
}

func nestedIfFixture(depth int) string {
	var source strings.Builder
	source.WriteString("package sample\nfunc target() {\n")
	for range depth {
		source.WriteString("if true {\n")
	}
	for range depth {
		source.WriteString("}\n")
	}
	source.WriteString("}\n")
	return source.String()
}

func assertReport(t *testing.T, output string, complete bool, path string, blocking int) {
	t.Helper()
	var report struct {
		SchemaVersion int    `json:"schema_version"`
		Root          string `json:"root"`
		Summary       struct {
			BlockingFindings int  `json:"blocking_findings"`
			Complete         bool `json:"complete"`
		} `json:"summary"`
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, output)
	}
	if report.SchemaVersion != 1 || report.Root != "." || report.Summary.Complete != complete || report.Summary.BlockingFindings != blocking {
		t.Fatalf("report = %#v", report)
	}
	if path != "" && (len(report.Files) != 1 || report.Files[0].Path != path || strings.Contains(report.Files[0].Path, "\\")) {
		t.Fatalf("files = %#v, want slash-normalized %q", report.Files, path)
	}
}

func assertSeverityCount(t *testing.T, output, severity string, want int) {
	t.Helper()
	var report struct {
		Findings []struct {
			Severity string `json:"severity"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, output)
	}
	count := 0
	for _, finding := range report.Findings {
		if finding.Severity == severity {
			count++
		}
	}
	if count != want {
		t.Fatalf("%s finding count = %d, want %d", severity, count, want)
	}
}

func assertCanonicalManifestPaths(t *testing.T, output string) {
	t.Helper()
	var report struct {
		Findings []struct {
			Path string `json:"path"`
		} `json:"findings"`
		Exceptions []struct {
			Path string `json:"path"`
		} `json:"exceptions"`
	}
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, output)
	}
	if len(report.Findings) == 0 || len(report.Exceptions) == 0 {
		t.Fatalf("manifest diagnostics missing: %#v", report)
	}
	for _, finding := range report.Findings {
		if finding.Path != "structure-exceptions.json" {
			t.Fatalf("finding path = %q, want manifest path", finding.Path)
		}
	}
	for _, exception := range report.Exceptions {
		if exception.Path != "structure-exceptions.json" {
			t.Fatalf("exception path = %q, want manifest path", exception.Path)
		}
	}
}

func assertParseFinding(t *testing.T, output string) {
	t.Helper()
	var report struct {
		Findings []struct {
			Path     string `json:"path"`
			Position struct {
				Line   int `json:"line"`
				Column int `json:"column"`
			} `json:"position"`
			Metric   string `json:"metric"`
			Severity string `json:"severity"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, output)
	}
	if len(report.Findings) != 1 || report.Findings[0].Path != "bad.go" || report.Findings[0].Position.Line != 2 || report.Findings[0].Position.Column == 0 || report.Findings[0].Metric != "parse" || report.Findings[0].Severity != "hard" {
		t.Fatalf("parse findings = %#v", report.Findings)
	}
}
