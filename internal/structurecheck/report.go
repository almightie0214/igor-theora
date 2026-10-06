package structurecheck

import (
	"bytes"
	"encoding/json"
	"sort"
)

type reportDocument struct {
	PolicyDigest string            `json:"policy_digest"`
	Root         string            `json:"root"`
	Summary      reportSummary     `json:"summary"`
	Files        *[]reportFile     `json:"files,omitempty"`
	Findings     []reportFinding   `json:"findings"`
	Exceptions   []reportException `json:"exceptions"`
	Errors       []reportError     `json:"errors"`
}

type reportSummary struct {
	Files            int  `json:"files"`
	Functions        int  `json:"functions"`
	Findings         int  `json:"findings"`
	SoftWarnings     int  `json:"soft_warnings"`
	HardFindings     int  `json:"hard_findings"`
	BlockingFindings int  `json:"blocking_findings"`
	Exceptions       int  `json:"exceptions"`
	Complete         bool `json:"complete"`
}

type reportFile struct {
	Path         string           `json:"path"`
	Position     reportPosition   `json:"position"`
	LogicalLines int              `json:"logical_lines"`
	Test         bool             `json:"test"`
	Functions    []reportFunction `json:"functions"`
}

type reportPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type reportFunction struct {
	Identity             string         `json:"identity"`
	Position             reportPosition `json:"position"`
	LogicalLines         int            `json:"logical_lines"`
	CyclomaticComplexity int            `json:"cyclomatic_complexity"`
	NestingDepth         int            `json:"nesting_depth"`
	Literal              bool           `json:"literal"`
}

type reportFinding struct {
	Path               string         `json:"path"`
	Position           reportPosition `json:"position"`
	Function           string         `json:"function,omitempty"`
	Metric             string         `json:"metric"`
	Observed           int            `json:"observed"`
	SoftLimit          int            `json:"soft_limit,omitempty"`
	HardLimit          int            `json:"hard_limit,omitempty"`
	Severity           Severity       `json:"severity"`
	Excepted           bool           `json:"excepted"`
	ExceptionReference string         `json:"exception_reference,omitempty"`
	PolicyDigest       string         `json:"policy_digest"`
	Message            string         `json:"message,omitempty"`
}

type reportException struct {
	Path      string          `json:"path"`
	Kind      ExceptionKind   `json:"kind"`
	Status    ExceptionStatus `json:"status"`
	Basis     string          `json:"basis"`
	Reference string          `json:"reference,omitempty"`
	Symbol    string          `json:"symbol,omitempty"`
	Metric    MetricKey       `json:"metric,omitempty"`
	Observed  int             `json:"observed,omitempty"`
}

type reportError struct {
	Kind      OperationalKind `json:"kind"`
	Operation string          `json:"operation"`
	Path      string          `json:"path,omitempty"`
	Message   string          `json:"message"`
}

// RenderJSON renders one deterministic, LF-terminated canonical JSON document.
// includeFiles controls only the file inventory, not the summary or verdict.
func RenderJSON(result Result, includeFiles bool) ([]byte, error) {
	report := newReport(result)
	if !includeFiles {
		report.Files = nil
	}
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(report); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func newReport(result Result) reportDocument {
	files := make([]reportFile, 0, len(result.Files))
	report := reportDocument{
		PolicyDigest: CurrentPolicyDigest(),
		Root:         ".",
		Files:        &files,
		Findings:     make([]reportFinding, 0, len(result.MetricFindings)+len(result.Failures)),
		Exceptions:   make([]reportException, 0, len(result.Exceptions)),
		Errors:       make([]reportError, 0, len(result.OperationalFailures)),
	}
	for _, file := range result.Files {
		functions := append([]FunctionMetric(nil), file.Functions...)
		sortFunctions(functions)
		reportFunctions := make([]reportFunction, 0, len(functions))
		for _, function := range functions {
			reportFunctions = append(reportFunctions, reportFunction{
				Identity: function.Identity, Position: reportSourcePosition(function.Position),
				LogicalLines: function.LogicalLines, CyclomaticComplexity: function.CyclomaticComplexity,
				NestingDepth: function.NestingDepth, Literal: function.Literal,
			})
		}
		files = append(files, reportFile{
			Path: file.Path, Position: reportSourcePosition(file.Position), LogicalLines: file.LogicalLines,
			Test: file.Test, Functions: reportFunctions,
		})
	}
	for _, finding := range result.MetricFindings {
		report.Findings = append(report.Findings, metricReportFinding(finding))
	}
	for _, failure := range result.Failures {
		report.Findings = append(report.Findings, failureReportFinding(failure))
	}
	for _, exception := range result.Exceptions {
		report.Exceptions = append(report.Exceptions, reportExceptionRecord(exception))
	}
	for _, failure := range result.OperationalFailures {
		report.Errors = append(report.Errors, reportError(failure))
	}
	sortReport(&report)
	report.Summary = summarize(report)
	return report
}

func metricReportFinding(finding MetricFinding) reportFinding {
	return reportFinding{
		Path: finding.Path, Position: reportSourcePosition(finding.Position), Function: finding.Function,
		Metric: string(finding.Metric), Observed: finding.Observed,
		SoftLimit: finding.SoftLimit, HardLimit: finding.HardLimit,
		Severity: finding.Severity, Excepted: finding.Excepted,
		ExceptionReference: finding.ExceptionReference, PolicyDigest: finding.PolicyDigest,
	}
}

func failureReportFinding(failure SourceFailure) reportFinding {
	return reportFinding{
		Path: canonicalFailurePath(failure), Position: reportSourcePosition(failure.Position), Metric: string(failure.Kind),
		Severity: SeverityHard, PolicyDigest: CurrentPolicyDigest(), Message: failure.Message,
	}
}

func canonicalFailurePath(failure SourceFailure) string {
	if failure.Kind == FailureException && !validManifestPath(failure.Path) {
		return ExceptionManifestName
	}
	return failure.Path
}

func reportExceptionRecord(exception ExceptionRecord) reportException {
	path := exception.Path
	if exception.Status == ExceptionInvalid && !validManifestPath(path) {
		path = ExceptionManifestName
	}
	return reportException{
		Path: path, Kind: exception.Kind, Status: exception.Status, Basis: exception.Basis,
		Reference: exception.Reference, Symbol: exception.Symbol, Metric: exception.Metric, Observed: exception.Observed,
	}
}

func reportSourcePosition(position Position) reportPosition {
	return reportPosition{Line: position.Line, Column: position.Column}
}

func sortReport(report *reportDocument) {
	files := *report.Files
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	sort.Slice(report.Findings, func(i, j int) bool {
		left, right := report.Findings[i], report.Findings[j]
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		if left.Position.Line != right.Position.Line {
			return left.Position.Line < right.Position.Line
		}
		if left.Position.Column != right.Position.Column {
			return left.Position.Column < right.Position.Column
		}
		if left.Metric != right.Metric {
			return left.Metric < right.Metric
		}
		return left.Function < right.Function
	})
	sort.Slice(report.Exceptions, func(i, j int) bool {
		left, right := report.Exceptions[i], report.Exceptions[j]
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		if left.Kind != right.Kind {
			return left.Kind < right.Kind
		}
		if left.Symbol != right.Symbol {
			return left.Symbol < right.Symbol
		}
		if left.Metric != right.Metric {
			return left.Metric < right.Metric
		}
		return left.Reference < right.Reference
	})
	sort.Slice(report.Errors, func(i, j int) bool {
		left, right := report.Errors[i], report.Errors[j]
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		if left.Kind != right.Kind {
			return left.Kind < right.Kind
		}
		return left.Operation < right.Operation
	})
}

func sortFunctions(functions []FunctionMetric) {
	sort.Slice(functions, func(i, j int) bool {
		left, right := functions[i], functions[j]
		if left.Position.Line != right.Position.Line {
			return left.Position.Line < right.Position.Line
		}
		if left.Position.Column != right.Position.Column {
			return left.Position.Column < right.Position.Column
		}
		return left.Identity < right.Identity
	})
}

func summarize(report reportDocument) reportSummary {
	summary := reportSummary{
		Files: len(*report.Files), Findings: len(report.Findings),
		Exceptions: len(report.Exceptions), Complete: len(report.Errors) == 0,
	}
	for _, file := range *report.Files {
		summary.Functions += len(file.Functions)
	}
	for _, finding := range report.Findings {
		if finding.Severity == SeveritySoft {
			summary.SoftWarnings++
			continue
		}
		summary.HardFindings++
		if !finding.Excepted {
			summary.BlockingFindings++
		}
	}
	return summary
}
