package structurecheck

import (
	"fmt"
	"strings"
	"testing"
)

func TestLogicalLineFileThresholdBoundaries(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		lines    int
		severity Severity
	}{
		{name: "production soft limit", path: "source.go", lines: 400},
		{name: "production soft limit plus one", path: "source.go", lines: 401, severity: SeveritySoft},
		{name: "production hard limit", path: "source.go", lines: 600, severity: SeveritySoft},
		{name: "production hard limit plus one", path: "source.go", lines: 601, severity: SeverityHard},
		{name: "test soft limit", path: "source_test.go", lines: 600},
		{name: "test soft limit plus one", path: "source_test.go", lines: 601, severity: SeveritySoft},
		{name: "test hard limit", path: "source_test.go", lines: 900, severity: SeveritySoft},
		{name: "test hard limit plus one", path: "source_test.go", lines: 901, severity: SeverityHard},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parsed := parseMetricFixture(t, test.path, fileWithLogicalLines(test.lines))
			result := AnalyzeLogicalLines([]ParsedSource{parsed})
			if len(result.Files) != 1 || result.Files[0].LogicalLines != test.lines {
				t.Fatalf("file metrics = %#v, want %d logical lines", result.Files, test.lines)
			}
			finding := findingForMetric(result.Findings, MetricFileLogicalLines)
			if test.severity == "" {
				if len(result.Findings) != 0 {
					t.Fatalf("findings = %#v, want none", result.Findings)
				}
				return
			}
			if len(result.Findings) != 1 {
				t.Fatalf("findings = %#v, want exactly one", result.Findings)
			}
			if finding == nil || finding.Severity != test.severity || finding.Observed != test.lines {
				t.Fatalf("finding = %#v, want %s finding with observed %d", finding, test.severity, test.lines)
			}
			softLimit, hardLimit := productionFileSoftLimit, productionFileHardLimit
			if parsed.Source.Test {
				softLimit, hardLimit = testFileSoftLimit, testFileHardLimit
			}
			if finding.Path != test.path || finding.Position != (Position{Line: 1, Column: 1}) || finding.Function != "" {
				t.Fatalf("file finding identity = %#v", finding)
			}
			if finding.SoftLimit != softLimit || finding.HardLimit != hardLimit || finding.PolicyRevision != PolicyRevision {
				t.Fatalf("finding contract = %#v, want limits %d/%d and revision %q", finding, softLimit, hardLimit, PolicyRevision)
			}
		})
	}
}

func TestLogicalLineFunctionThresholdBoundaries(t *testing.T) {
	tests := []struct {
		lines    int
		severity Severity
	}{
		{lines: 60},
		{lines: 61, severity: SeveritySoft},
		{lines: 100, severity: SeveritySoft},
		{lines: 101, severity: SeverityHard},
	}

	for _, test := range tests {
		t.Run(fmt.Sprintf("%d lines", test.lines), func(t *testing.T) {
			parsed := parseMetricFixture(t, "source.go", functionWithLogicalLines(test.lines))
			result := AnalyzeLogicalLines([]ParsedSource{parsed})
			if len(result.Files) != 1 || len(result.Files[0].Functions) != 1 {
				t.Fatalf("file metrics = %#v, want one function", result.Files)
			}
			function := result.Files[0].Functions[0]
			if function.Identity != "target" || function.LogicalLines != test.lines {
				t.Fatalf("function metrics = %#v, want target with %d logical lines", function, test.lines)
			}
			finding := findingForMetric(result.Findings, MetricFunctionLogicalLines)
			if test.severity == "" {
				if len(result.Findings) != 0 {
					t.Fatalf("findings = %#v, want none", result.Findings)
				}
				return
			}
			if len(result.Findings) != 1 {
				t.Fatalf("findings = %#v, want exactly one", result.Findings)
			}
			if finding == nil || finding.Severity != test.severity || finding.Function != "target" || finding.Observed != test.lines {
				t.Fatalf("finding = %#v, want %s target finding with observed %d", finding, test.severity, test.lines)
			}
			if finding.Path != "source.go" || finding.Position != (Position{Line: 2, Column: 1}) || finding.SoftLimit != functionSoftLimit || finding.HardLimit != functionHardLimit || finding.PolicyRevision != PolicyRevision {
				t.Fatalf("function finding contract = %#v", finding)
			}
		})
	}
}

func TestLogicalLinesIgnoreWhitespaceAndCommentsButCountCodeAndRawStrings(t *testing.T) {
	contents := "package sample\n" +
		"\n" +
		"// comment only\n" +
		"/* block comment\n" +
		"still only comment */\n" +
		"var value = 1 // code and comment\n" +
		"var text = `first\n" +
		"\n" +
		"// still string data\n" +
		"last`\n" +
		"func packed() { first := 1; _ = first } // several statements\n"

	result := AnalyzeLogicalLines([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	if len(result.Files) != 1 {
		t.Fatalf("files = %#v, want one", result.Files)
	}
	if got := result.Files[0].LogicalLines; got != 7 {
		t.Fatalf("file logical lines = %d, want 7", got)
	}
	if got := result.Files[0].Functions[0].LogicalLines; got != 1 {
		t.Fatalf("packed logical lines = %d, want 1", got)
	}
}

func TestLogicalLinesCountMultilineStringInsideFunction(t *testing.T) {
	contents := "package sample\n" +
		"func target() {\n" +
		"\t// comment only\n" +
		"\tvalue := `first\n" +
		"\n" +
		"// string data\n" +
		"last`\n" +
		"\t_ = value; _ = 2\n" +
		"}\n"

	result := AnalyzeLogicalLines([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	function := result.Files[0].Functions[0]
	if function.LogicalLines != 7 {
		t.Fatalf("target logical lines = %d, want 7", function.LogicalLines)
	}
}

func TestLogicalLineFunctionRecordsIncludeMethodsAndLiterals(t *testing.T) {
	contents := "package sample\n" +
		"type worker struct{}\n" +
		"func (w *worker) run() {\n" +
		"\tcallback := func() {}\n" +
		"\t_ = callback\n" +
		"}\n"

	result := AnalyzeLogicalLines([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	functions := result.Files[0].Functions
	if len(functions) != 2 {
		t.Fatalf("functions = %#v, want method and literal", functions)
	}
	if functions[0].Identity != "(*worker).run" || functions[0].Literal {
		t.Fatalf("method = %#v", functions[0])
	}
	if functions[1].Identity != "(*worker).run$func@4:14" || !functions[1].Literal {
		t.Fatalf("literal = %#v", functions[1])
	}
}

func TestLogicalLineIdentityDistinguishesMultipleInitFunctions(t *testing.T) {
	contents := "package sample\n" +
		"func init() {}\n" +
		"func init() {}\n"

	result := AnalyzeLogicalLines([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	functions := result.Files[0].Functions
	if len(functions) != 2 {
		t.Fatalf("functions = %#v, want two init functions", functions)
	}
	if functions[0].Identity != "init@2:1" || functions[1].Identity != "init@3:1" {
		t.Fatalf("init identities = %#v, want position-qualified identities", functions)
	}
}

func TestLogicalLineMethodIdentityNormalizesGenericReceiverParameters(t *testing.T) {
	contents := "package sample\n" +
		"type pair[A, B any] struct{}\n" +
		"func (p *pair[Left, Right]) run() {}\n"

	result := AnalyzeLogicalLines([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	function := result.Files[0].Functions[0]
	if function.Identity != "(*pair).run" {
		t.Fatalf("method identity = %q, want (*pair).run", function.Identity)
	}
}

func TestLogicalLineLiteralIdentityUsesNearestEnclosingFunction(t *testing.T) {
	contents := "package sample\n" +
		"var handler, fallback = func() {}, func() {}\n" +
		"func outer() {\n" +
		"\t_ = func() {\n" +
		"\t\t_ = func() {}\n" +
		"\t}\n" +
		"}\n"

	result := AnalyzeLogicalLines([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	functions := result.Files[0].Functions
	if len(functions) != 5 {
		t.Fatalf("functions = %#v, want package literals, outer, and two nested literals", functions)
	}
	want := []string{
		"handler$func@2:25",
		"fallback$func@2:36",
		"outer",
		"outer$func@4:6",
		"outer$func@4:6$func@5:7",
	}
	for index, identity := range want {
		if functions[index].Identity != identity {
			t.Fatalf("functions[%d].Identity = %q, want %q", index, functions[index].Identity, identity)
		}
	}
}

func TestLogicalLineLiteralReceivesFunctionThresholdFinding(t *testing.T) {
	var contents strings.Builder
	contents.WriteString("package sample\nvar handler = func() {\n")
	for line := 2; line < 101; line++ {
		fmt.Fprintf(&contents, "\tvalue%d := %d\n", line, line)
	}
	contents.WriteString("}\n")

	result := AnalyzeLogicalLines([]ParsedSource{parseMetricFixture(t, "source.go", contents.String())})
	finding := findingForMetric(result.Findings, MetricFunctionLogicalLines)
	if finding == nil || finding.Severity != SeverityHard || finding.Function != "handler$func@2:15" || finding.Observed != 101 {
		t.Fatalf("literal finding = %#v, want hard finding at 101 lines", finding)
	}
}

func TestLogicalLineAnalysisSkipsParseFailures(t *testing.T) {
	parsed := ParseSources([]Source{
		{Path: "bad.go", Bytes: []byte("package sample\nfunc broken( {\n")},
		{Path: "good.go", Bytes: []byte("package sample\n")},
	})
	result := AnalyzeLogicalLines(parsed)
	if len(result.Files) != 1 || result.Files[0].Path != "good.go" {
		t.Fatalf("files = %#v, want only good.go", result.Files)
	}
}

func parseMetricFixture(t *testing.T, path, contents string) ParsedSource {
	t.Helper()
	results := ParseSources([]Source{{
		Path:  path,
		Test:  strings.HasSuffix(path, "_test.go"),
		Bytes: []byte(contents),
	}})
	if len(results) != 1 || results[0].Failure != nil {
		t.Fatalf("ParseSources() = %#v, want one parsed source", results)
	}
	return results[0]
}

func fileWithLogicalLines(lines int) string {
	var contents strings.Builder
	contents.WriteString("package sample\n")
	for line := 1; line < lines; line++ {
		fmt.Fprintf(&contents, "var value%d = %d\n", line, line)
	}
	return contents.String()
}

func functionWithLogicalLines(lines int) string {
	var contents strings.Builder
	contents.WriteString("package sample\nfunc target() {\n")
	for line := 2; line < lines; line++ {
		fmt.Fprintf(&contents, "\tvalue%d := %d\n", line, line)
	}
	contents.WriteString("}\n")
	return contents.String()
}

func findingForMetric(findings []MetricFinding, metric MetricKey) *MetricFinding {
	for index := range findings {
		if findings[index].Metric == metric {
			return &findings[index]
		}
	}
	return nil
}
