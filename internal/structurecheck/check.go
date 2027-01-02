package structurecheck

import (
	"bytes"
	"go/format"
	"slices"
)

type OperationalKind string

const (
	OperationalDiscovery  OperationalKind = "discovery"
	OperationalInvocation OperationalKind = "invocation"
)

// Canonical reports must not depend on host-specific absolute paths.
type OperationalFailure struct {
	Kind      OperationalKind
	Operation string
	Path      string
	Message   string
}

type Result struct {
	Files               []FileMetric
	MetricFindings      []MetricFinding
	Failures            []SourceFailure
	OperationalFailures []OperationalFailure
}

func Check(root string, paths []string) Result {
	sources, texts, discoveryErr := Discover(root, paths)
	parsed := ParseSources(sources)
	metrics := AnalyzeMetrics(parsed)
	failures := make([]SourceFailure, 0, len(parsed))
	for _, source := range parsed {
		if source.Failure != nil {
			failures = append(failures, *source.Failure)
		}
	}
	result := Result{
		Files:          metrics.Files,
		MetricFindings: metrics.Findings,
		Failures:       slices.Concat(failures, formatFailures(parsed), textFailures(parsed, texts), styleFailures(texts)),
	}
	if discoveryErr != nil {
		result.OperationalFailures = append(result.OperationalFailures, discoveryFailure(discoveryErr))
	}
	return result
}

// Metric exceptions must not excuse formatting violations.
func formatFailures(sources []ParsedSource) []SourceFailure {
	var failures []SourceFailure
	for _, source := range sources {
		if source.Failure != nil {
			continue
		}
		formatted, err := format.Source(source.Source.Bytes)
		if err != nil || bytes.Equal(formatted, source.Source.Bytes) {
			continue
		}
		failures = append(failures, SourceFailure{
			Kind:     FailureFormat,
			Path:     source.Source.Path,
			Position: Position{Line: 1, Column: 1},
			Message:  "source is not gofmt-formatted",
		})
	}
	return failures
}

func discoveryFailure(err error) OperationalFailure {
	failure := OperationalFailure{
		Kind:      OperationalDiscovery,
		Operation: "discover",
		Message:   "source discovery did not complete",
	}
	if typed, ok := err.(*DiscoveryError); ok {
		failure.Operation = typed.Op
		failure.Path = typed.Path
	}
	return failure
}

func ExitCode(result Result) int {
	if len(result.OperationalFailures) != 0 {
		return 2
	}
	if len(result.Failures) != 0 {
		return 1
	}
	for _, finding := range result.MetricFindings {
		if finding.Severity == SeverityHard {
			return 1
		}
	}
	return 0
}
