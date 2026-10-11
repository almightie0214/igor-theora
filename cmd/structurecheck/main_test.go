package main

import (
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/internal/structurecheck"
	"go/format"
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
	writeFixture(t, cleanRoot, "nested/clean.go", "package sample\n\nfunc clean() {}\n")
	cleanFirst := runCheckerAt(t, binary, cleanRoot)
	cleanSecond := runCheckerAt(t, binary, cleanRoot)
	if cleanFirst.exit != 0 || cleanSecond.exit != 0 {
		t.Fatalf("clean exits = %d, %d; stderr = %q", cleanFirst.exit, cleanSecond.exit, cleanFirst.stderr)
	}
	if cleanFirst.stdout != cleanSecond.stdout {
		t.Fatalf("clean stdout is not deterministic:\n%s\n%s", cleanFirst.stdout, cleanSecond.stdout)
	}
	assertReport(t, cleanFirst.stdout, true, "nested/clean.go", 0)

	unformattedRoot := t.TempDir()
	writeFixture(t, unformattedRoot, "unformatted.go", "package sample\nvar value=1\n")
	unformatted := runChecker(t, binary, "-files", "-root", unformattedRoot)
	if unformatted.exit != 1 {
		t.Fatalf("unformatted exit = %d, want 1; stdout = %s", unformatted.exit, unformatted.stdout)
	}
	assertReport(t, unformatted.stdout, true, "unformatted.go", 1)
	assertSeverityCount(t, unformatted.stdout, "hard", 1)

	softRoot := t.TempDir()
	writeFixture(t, softRoot, "soft.go", formattedFixture(t, logicalLineFixture(401)))
	soft := runChecker(t, binary, "-root", softRoot)
	if soft.exit != 0 {
		t.Fatalf("soft-only exit = %d, want 0; stderr = %q\n%s", soft.exit, soft.stderr, soft.stdout)
	}
	assertSeverityCount(t, soft.stdout, "soft", 1)

	hardRoot := t.TempDir()
	writeFixture(t, hardRoot, "hard.go", formattedFixture(t, nestedIfFixture(5)))
	hard := runChecker(t, binary, "-files", "-root", hardRoot)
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

func TestBuiltBinaryReportsPhysicalPositionForLineDirectiveError(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "bad.go", "package sample\n//line C:\\outside.go:900\nfunc broken( {\n")
	writeFixture(t, root, "good.go", "package sample\n\nfunc good() {}\n")
	binary := buildChecker(t)

	first := runChecker(t, binary, "-root", root)
	second := runChecker(t, binary, "-root", root)
	if first.exit != 1 || second.exit != 1 {
		t.Fatalf("line directive exits = %d, %d, want 1; stderr = %q\n%s", first.exit, second.exit, first.stderr, first.stdout)
	}
	if first.stdout != second.stdout {
		t.Fatalf("line directive stdout is not deterministic:\n%s\n%s", first.stdout, second.stdout)
	}
	if strings.Contains(first.stdout, `C:\\outside.go`) || strings.Contains(first.stdout, "900") {
		t.Fatalf("line directive leaked virtual position into stdout: %s", first.stdout)
	}
	assertParseFindingAt(t, first.stdout, "bad.go", 3, 14)
}

func TestBuiltBinaryRejectsComplexValueSpecTypeLiteral(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "literal.go", formattedFixture(t, valueSpecTypeLiteralFixture(15)))
	assertGoFileCompiles(t, root, "literal.go")
	binary := buildChecker(t)

	first := runChecker(t, binary, "-files", "-root", root)
	second := runChecker(t, binary, "-files", "-root", root)
	if first.exit != 1 || second.exit != 1 {
		t.Fatalf("complex type literal exits = %d, %d, want 1; stderr = %q\n%s", first.exit, second.exit, first.stderr, first.stdout)
	}
	if first.stdout != second.stdout {
		t.Fatalf("complex type literal stdout is not deterministic:\n%s\n%s", first.stdout, second.stdout)
	}
	assertLiteralComplexityFinding(t, first.stdout, "hidden$func@3:27", 16)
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
	writeFixture(t, root, "a_hard.go", formattedFixture(t, nestedIfFixture(5)))
	writeFixture(t, root, "structure-exceptions.json", "{")

	result := runChecker(t, binary, "-files", "-root", root)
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

func TestBuiltBinaryLocalDataDiscoveryBoundaries(t *testing.T) {
	binary := buildChecker(t)

	cleanRoot := t.TempDir()
	writeFixture(t, cleanRoot, "source.go", "package sample\n")
	clean := runChecker(t, binary, "-root", cleanRoot)
	evidenceRoot := t.TempDir()
	writeFixture(t, evidenceRoot, "source.go", "package sample\n")
	writeFixture(t, evidenceRoot, ".relay/broken.go", "not go")
	writeFixture(t, evidenceRoot, ".theora/broken.go", "not go")
	withEvidence := runChecker(t, binary, "-root", evidenceRoot)
	if clean.exit != 0 || withEvidence.exit != 0 || clean.stdout != withEvidence.stdout {
		t.Fatalf("local data changed report: clean=%#v evidence=%#v", clean, withEvidence)
	}

	for _, localDirectory := range []string{".relay", ".theora"} {
		t.Run(localDirectory+" alias fails closed", func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, "a.go", "package sample\n")
			target := filepath.Join(root, localDirectory, "historical.go")
			writeFixture(t, root, filepath.Join(localDirectory, "historical.go"), "package historical\n")
			if err := os.Symlink(target, filepath.Join(root, "z.go")); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("symlinks unavailable: %v", err)
				}
				t.Fatalf("Symlink() error = %v", err)
			}

			result := runChecker(t, binary, "-files", "-root", root)
			if result.exit != 2 || strings.TrimSpace(result.stderr) == "" {
				t.Fatalf("result = %#v, want exit 2 with diagnostic", result)
			}
			assertIncompleteDiscoveryReport(t, result.stdout, "a.go")
		})
	}
}

type commandResult struct {
	exit   int
	stdout string
	stderr string
}

func assertIncompleteDiscoveryReport(t *testing.T, output, preservedPath string) {
	t.Helper()
	var report struct {
		Summary struct {
			Complete bool `json:"complete"`
		} `json:"summary"`
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
		Errors []struct {
			Kind string `json:"kind"`
			Path string `json:"path"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, output)
	}
	if report.Summary.Complete || len(report.Files) != 1 || report.Files[0].Path != preservedPath {
		t.Fatalf("report = %#v, want incomplete report preserving %s", report, preservedPath)
	}
	if len(report.Errors) != 1 || report.Errors[0].Kind != "discovery" || report.Errors[0].Path != "z.go" {
		t.Fatalf("errors = %#v, want z.go discovery error", report.Errors)
	}
}

var checkerBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "structurecheck-tests-")
	if err != nil {
		println(err.Error())
		os.Exit(1)
	}
	checkerBinary = filepath.Join(dir, "structurecheck.exe")
	command := exec.Command("go", "build", "-o", checkerBinary, ".")
	output, err := command.CombinedOutput()
	code := 1
	if err != nil {
		println("go build: " + err.Error() + "\n" + string(output))
	} else {
		code = m.Run()
	}
	if err := os.RemoveAll(dir); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func buildChecker(t *testing.T) string {
	return checkerBinary
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller() failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func assertGoFileCompiles(t *testing.T, root, path string) {
	t.Helper()
	command := exec.Command("go", "test", path)
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("C-003 fixture does not compile: %v\n%s", err, output)
	}
}

func runChecker(t *testing.T, binary string, arguments ...string) commandResult {
	t.Helper()
	return runCommand(t, exec.Command(binary, arguments...))
}

func runCheckerAt(t *testing.T, binary, directory string) commandResult {
	t.Helper()
	command := exec.Command(binary, "-files")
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
		"policy_digest": structurecheck.CurrentPolicyDigest(),
		"entries": []map[string]any{{
			"path": path, "kind": "fixture", "metrics": []string{"file.logical_lines"},
			"reason": "fixture", "review_when": "remove",
		}},
	})
	return string(contents)
}

func formattedFixture(t *testing.T, source string) string {
	t.Helper()
	formatted, err := format.Source([]byte(source))
	if err != nil {
		t.Fatalf("format.Source() error = %v", err)
	}
	return string(formatted)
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

func valueSpecTypeLiteralFixture(branches int) string {
	return "package sample\nvar hidden [len([1]func(){func() {\n" +
		strings.Repeat("\tif true {}\n", branches) +
		"}})]int\n"
}

func assertReport(t *testing.T, output string, complete bool, path string, blocking int) {
	t.Helper()
	var report struct {
		Root    string `json:"root"`
		Summary struct {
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
	if report.Root != "." || report.Summary.Complete != complete || report.Summary.BlockingFindings != blocking {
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

type literalPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type literalReportFunction struct {
	Identity             string          `json:"identity"`
	Position             literalPosition `json:"position"`
	CyclomaticComplexity int             `json:"cyclomatic_complexity"`
	Literal              bool            `json:"literal"`
}

type literalReportFinding struct {
	Position     literalPosition `json:"position"`
	Function     string          `json:"function"`
	Metric       string          `json:"metric"`
	Observed     int             `json:"observed"`
	HardLimit    int             `json:"hard_limit"`
	Severity     string          `json:"severity"`
	PolicyDigest string          `json:"policy_digest"`
}

func assertLiteralComplexityFinding(t *testing.T, output, identity string, observed int) {
	t.Helper()
	var report struct {
		PolicyDigest string `json:"policy_digest"`
		Summary      struct {
			Functions        int  `json:"functions"`
			BlockingFindings int  `json:"blocking_findings"`
			Complete         bool `json:"complete"`
		} `json:"summary"`
		Files []struct {
			Functions []literalReportFunction `json:"functions"`
		} `json:"files"`
		Findings []literalReportFinding `json:"findings"`
		Errors   []json.RawMessage      `json:"errors"`
	}
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, output)
	}
	if report.PolicyDigest != structurecheck.CurrentPolicyDigest() {
		t.Fatalf("policy digest = %q", report.PolicyDigest)
	}
	if report.Summary.Functions != 1 {
		t.Fatalf("function count = %d, want 1", report.Summary.Functions)
	}
	if report.Summary.BlockingFindings != 1 {
		t.Fatalf("blocking finding count = %d, want 1", report.Summary.BlockingFindings)
	}
	if !report.Summary.Complete {
		t.Fatalf("literal report is incomplete: %#v", report)
	}
	if len(report.Errors) != 0 {
		t.Fatalf("literal report errors = %#v, want none", report.Errors)
	}
	if len(report.Files) != 1 {
		t.Fatalf("files = %#v, want one", report.Files)
	}
	if len(report.Files[0].Functions) != 1 {
		t.Fatalf("functions = %#v, want one", report.Files[0].Functions)
	}
	wantPosition := literalPosition{Line: 3, Column: 27}
	wantFunction := literalReportFunction{
		Identity: identity, Position: wantPosition,
		CyclomaticComplexity: observed, Literal: true,
	}
	if report.Files[0].Functions[0] != wantFunction {
		t.Fatalf("literal function = %#v, want %#v", report.Files[0].Functions[0], wantFunction)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("findings = %#v, want one", report.Findings)
	}
	wantFinding := literalReportFinding{
		Position: wantPosition, Function: identity, Metric: "function.cyclomatic_complexity",
		Observed: observed, HardLimit: 15, Severity: "hard", PolicyDigest: report.PolicyDigest,
	}
	if report.Findings[0] != wantFinding {
		t.Fatalf("literal finding = %#v, want %#v", report.Findings[0], wantFinding)
	}
}

func assertParseFinding(t *testing.T, output string) {
	t.Helper()
	assertParseFindingAt(t, output, "bad.go", 2, 0)
}

func assertParseFindingAt(t *testing.T, output, path string, line, column int) {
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
	if len(report.Findings) != 1 || report.Findings[0].Path != path || report.Findings[0].Position.Line != line || report.Findings[0].Position.Column == 0 || report.Findings[0].Metric != "parse" || report.Findings[0].Severity != "hard" {
		t.Fatalf("parse findings = %#v", report.Findings)
	}
	if column != 0 && report.Findings[0].Position.Column != column {
		t.Fatalf("parse finding column = %d, want %d", report.Findings[0].Position.Column, column)
	}
}
