package structurecheck

import (
	"fmt"
	"strings"
	"testing"
)

func TestCyclomaticComplexityCountsSpecifiedBranches(t *testing.T) {
	contents := `package sample
func target(items []int, ch chan int, value any) {
	if len(items) > 0 && (items[0] > 0 || items[0] < -1) {}
	for index := 0; index < 1; index++ {}
	for range items {}
	switch items[0] {
	case 1, 2:
	case 3:
	default:
	}
	switch value.(type) {
	case int:
	default:
	}
	select {
	case ch <- 1:
	case <-ch:
	default:
	}
	callback := func() {
		if true || false {}
	}
	_ = callback
}
type worker struct{}
func (*worker) run() {}
`

	result := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	assertFunctionMetrics(t, result, "target", 11, 1)
	assertFunctionMetrics(t, result, "target$func@20:14", 3, 1)
	assertFunctionMetrics(t, result, "(*worker).run", 1, 0)
}

func TestCyclomaticComplexityRulesAreIndependent(t *testing.T) {
	tests := []struct {
		name       string
		statements string
		want       int
	}{
		{name: "base", want: 1},
		{name: "if", statements: "if true {}", want: 2},
		{name: "for", statements: "for {}", want: 2},
		{name: "range", statements: "for range []int{} {}", want: 2},
		{name: "expression switch", statements: "switch 1 { case 1:; default: }", want: 2},
		{name: "type switch", statements: "switch any(1).(type) { case int:; default: }", want: 2},
		{name: "select", statements: "select { case <-make(chan int):; default: }", want: 2},
		{name: "logical operators", statements: "if true && false || true {}", want: 4},
		{name: "else", statements: "if true {} else {}", want: 2},
		{name: "default switch only", statements: "switch 1 { default: }", want: 1},
		{name: "default select only", statements: "select { default: }", want: 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			contents := "package sample\nfunc target() { " + test.statements + " }\n"
			result := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
			function := functionForIdentity(t, result, "target")
			if function.CyclomaticComplexity != test.want {
				t.Fatalf("complexity = %d, want %d", function.CyclomaticComplexity, test.want)
			}
		})
	}
}

func TestNestingTreatsElseIfAsSameLevel(t *testing.T) {
	contents := `package sample
func target(first, second bool) {
	if first {
	} else if second {
	} else {
	}
}
`

	result := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	assertFunctionMetrics(t, result, "target", 3, 1)
}

func TestNestingCountsElseTypeSwitchAndIgnoresLexicalBlocks(t *testing.T) {
	contents := `package sample
func target(value any) {
	if false {
	} else {
		{
			switch value.(type) {
			case int:
				for {}
			default:
			}
		}
	}
}
`

	result := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	assertFunctionMetrics(t, result, "target", 4, 3)
}

func TestNestingCountsClausesLoopsAndLiteralWithoutItsInternals(t *testing.T) {
	contents := `package sample
func target(items []int, ch chan int) {
	if len(items) > 0 {
		for range items {
			switch items[0] {
			case 1:
				select {
				case <-ch:
					callback := func() {
						if true {
							for {}
						}
					}
					_ = callback
				}
			}
		}
	}
}
`

	result := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	assertFunctionMetrics(t, result, "target", 5, 5)
	assertFunctionMetrics(t, result, "target$func@9:18", 3, 2)
}

func TestComplexityAndNestingHardBoundaries(t *testing.T) {
	tests := []struct {
		name        string
		contents    string
		metric      MetricKey
		observed    int
		wantFinding bool
	}{
		{name: "complexity hard limit", contents: sequentialIfs(14), metric: MetricFunctionCyclomaticComplexity, observed: 15},
		{name: "complexity hard limit plus one", contents: sequentialIfs(15), metric: MetricFunctionCyclomaticComplexity, observed: 16, wantFinding: true},
		{name: "nesting hard limit", contents: nestedIfs(4), metric: MetricFunctionNestingDepth, observed: 4},
		{name: "nesting hard limit plus one", contents: nestedIfs(5), metric: MetricFunctionNestingDepth, observed: 5, wantFinding: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "source.go", test.contents)})
			assertFunctionHardBoundary(t, result, test.metric, test.observed, test.wantFinding)
		})
	}
}

func assertFunctionHardBoundary(t *testing.T, result MetricResult, metric MetricKey, observed int, wantFinding bool) {
	t.Helper()
	function := functionForIdentity(t, result, "target")
	got, hardLimit := function.CyclomaticComplexity, cyclomaticComplexityHardLimit
	if metric == MetricFunctionNestingDepth {
		got, hardLimit = function.NestingDepth, nestingDepthHardLimit
	}
	if got != observed {
		t.Fatalf("%s = %d, want %d", metric, got, observed)
	}

	var wantFindings []MetricFinding
	if wantFinding {
		wantFindings = []MetricFinding{{
			Path: "source.go", Position: Position{Line: 2, Column: 1}, Function: "target", Metric: metric,
			Observed: observed, HardLimit: hardLimit, Severity: SeverityHard, PolicyDigest: CurrentPolicyDigest(),
		}}
	}
	assertMetricFindings(t, result.Findings, wantFindings)
}

func TestMethodAndLiteralReceiveComplexityFindings(t *testing.T) {
	var method strings.Builder
	method.WriteString("package sample\ntype worker struct{}\nfunc (*worker) run() {\n")
	for index := 0; index < 15; index++ {
		method.WriteString("\tif true {}\n")
	}
	method.WriteString("}\n")

	methodResult := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "method.go", method.String())})
	assertHardMetricFinding(t, methodResult, MetricFunctionCyclomaticComplexity, "(*worker).run", Position{Line: 3, Column: 1}, 16)

	literal := strings.Replace(nestedIfs(5), "func target()", "var handler = func()", 1)
	literalResult := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "literal.go", literal)})
	assertHardMetricFinding(t, literalResult, MetricFunctionNestingDepth, "handler$func@2:15", Position{Line: 2, Column: 15}, 5)
}

func TestValueSpecTypeLiteralReceivesComplexityFinding(t *testing.T) {
	contents := "package sample\nvar hidden [len([1]func(){func() {\n" +
		strings.Repeat("\tif true {}\n", 15) +
		"}})]int\n"

	result := AnalyzeMetrics([]ParsedSource{parseMetricFixture(t, "source.go", contents)})
	assertHardMetricFinding(t, result, MetricFunctionCyclomaticComplexity, "hidden$func@2:27", Position{Line: 2, Column: 27}, 16)
}

func assertHardMetricFinding(t *testing.T, result MetricResult, metric MetricKey, identity string, position Position, observed int) {
	t.Helper()
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %#v, want exactly one", result.Findings)
	}
	finding := result.Findings[0]
	if finding.Metric != metric || finding.Function != identity || finding.Position != position || finding.Observed != observed || finding.Severity != SeverityHard {
		t.Fatalf("finding = %#v, want %s hard finding for %s at %#v with observed %d", finding, metric, identity, position, observed)
	}
}

func assertFunctionMetrics(t *testing.T, result MetricResult, identity string, complexity, nesting int) {
	t.Helper()
	function := functionForIdentity(t, result, identity)
	if function.CyclomaticComplexity != complexity || function.NestingDepth != nesting {
		t.Fatalf("%s metrics = complexity %d, nesting %d; want %d, %d", identity, function.CyclomaticComplexity, function.NestingDepth, complexity, nesting)
	}
}

func functionForIdentity(t *testing.T, result MetricResult, identity string) FunctionMetric {
	t.Helper()
	for _, file := range result.Files {
		for _, function := range file.Functions {
			if function.Identity == identity {
				return function
			}
		}
	}
	t.Fatalf("function %q not found in %#v", identity, result.Files)
	return FunctionMetric{}
}

func sequentialIfs(count int) string {
	var contents strings.Builder
	contents.WriteString("package sample\nfunc target() {\n")
	for index := 0; index < count; index++ {
		contents.WriteString("\tif true {}\n")
	}
	contents.WriteString("}\n")
	return contents.String()
}

func nestedIfs(depth int) string {
	var contents strings.Builder
	contents.WriteString("package sample\nfunc target() {\n")
	for level := 0; level < depth; level++ {
		fmt.Fprintf(&contents, "%sif true {\n", strings.Repeat("\t", level+1))
	}
	for level := depth - 1; level >= 0; level-- {
		fmt.Fprintf(&contents, "%s}\n", strings.Repeat("\t", level+1))
	}
	contents.WriteString("}\n")
	return contents.String()
}
