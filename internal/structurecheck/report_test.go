package structurecheck

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRenderJSONIsCanonicalAndSortsCollections(t *testing.T) {
	result := canonicalReportFixture()
	first := renderForTest(t, result)
	second := renderForTest(t, result)
	assertCanonicalBytes(t, first, second)

	report := decodeReportForTest(t, first)
	assertReportIdentity(t, report)
	assertReportCollections(t, report)
}

func canonicalReportFixture() Result {
	return Result{
		Files: []FileMetric{
			{Path: "z.go", Position: Position{Line: 1, Column: 1}, LogicalLines: 2},
			{Path: "a.go", Position: Position{Line: 1, Column: 1}, LogicalLines: 3},
		},
		MetricFindings: []MetricFinding{
			{Path: "z.go", Position: Position{Line: 2, Column: 1}, Function: "z", Metric: MetricFunctionNestingDepth, Observed: 5, HardLimit: 4, Severity: SeverityHard, PolicyRevision: PolicyRevision},
		},
		Failures: []SourceFailure{
			{Kind: FailureParse, Path: "bad.go", Position: Position{Line: 2, Column: 7}, Message: "parse failed"},
		},
		Exceptions: []ExceptionRecord{
			{Path: "vendor/z.go", Kind: ExceptionVendor, Status: ExceptionAutomatic, Basis: "path segment vendor"},
		},
	}
}

func renderForTest(t *testing.T, result Result) []byte {
	t.Helper()
	output, err := RenderJSON(result)
	if err != nil {
		t.Fatalf("RenderJSON() error = %v", err)
	}
	return output
}

func assertCanonicalBytes(t *testing.T, first, second []byte) {
	t.Helper()
	if !bytes.Equal(first, second) {
		t.Fatalf("RenderJSON() bytes differ:\n%s\n%s", first, second)
	}
	if len(first) == 0 || first[len(first)-1] != '\n' {
		t.Fatalf("RenderJSON() is not LF-terminated: %q", first)
	}
	if bytes.Contains(first, []byte("\\\\")) {
		t.Fatalf("RenderJSON() contains a backslash path: %q", first)
	}
}

type decodedReport struct {
	SchemaVersion  int    `json:"schema_version"`
	PolicyRevision string `json:"policy_revision"`
	Root           string `json:"root"`
	Summary        struct {
		Files            int  `json:"files"`
		Findings         int  `json:"findings"`
		BlockingFindings int  `json:"blocking_findings"`
		Complete         bool `json:"complete"`
	} `json:"summary"`
	Files []struct {
		Path      string `json:"path"`
		Functions []any  `json:"functions"`
	} `json:"files"`
	Findings   []json.RawMessage `json:"findings"`
	Exceptions []json.RawMessage `json:"exceptions"`
	Errors     []json.RawMessage `json:"errors"`
}

func decodeReportForTest(t *testing.T, output []byte) decodedReport {
	t.Helper()
	var report decodedReport
	if err := json.Unmarshal(output, &report); err != nil {
		t.Fatalf("json.Unmarshal() error = %v\n%s", err, output)
	}
	return report
}

func assertReportIdentity(t *testing.T, report decodedReport) {
	t.Helper()
	if report.SchemaVersion != 1 || report.PolicyRevision != PolicyRevision || report.Root != "." {
		t.Fatalf("report identity = %#v", report)
	}
	if report.Summary.Files != 2 || report.Summary.Findings != 2 || report.Summary.BlockingFindings != 2 || !report.Summary.Complete {
		t.Fatalf("summary = %#v", report.Summary)
	}
}

func assertReportCollections(t *testing.T, report decodedReport) {
	t.Helper()
	if len(report.Files) != 2 || report.Files[0].Path != "a.go" || report.Files[0].Functions == nil {
		t.Fatalf("files = %#v, want sorted files and non-nil functions", report.Files)
	}
	if report.Findings == nil || report.Exceptions == nil || report.Errors == nil {
		t.Fatal("report collections must always be arrays")
	}
}

func TestExitCodePriorityAndExceptedHardFinding(t *testing.T) {
	hard := MetricFinding{Severity: SeverityHard}
	excepted := MetricFinding{Severity: SeverityHard, Excepted: true}
	parseFailure := SourceFailure{Kind: FailureParse}
	operational := OperationalFailure{Kind: OperationalManifest, Operation: "decode"}

	tests := []struct {
		name   string
		result Result
		want   int
	}{
		{name: "clean", result: Result{}, want: 0},
		{name: "excepted hard", result: Result{MetricFindings: []MetricFinding{excepted}}, want: 0},
		{name: "hard", result: Result{MetricFindings: []MetricFinding{hard}}, want: 1},
		{name: "source failure", result: Result{Failures: []SourceFailure{parseFailure}}, want: 1},
		{name: "operational over hard", result: Result{MetricFindings: []MetricFinding{hard}, OperationalFailures: []OperationalFailure{operational}}, want: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ExitCode(test.result); got != test.want {
				t.Fatalf("ExitCode() = %d, want %d", got, test.want)
			}
		})
	}
}
