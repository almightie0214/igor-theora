package structurecheck

import (
	"bytes"
	"go/format"
)

// OperationalKind identifies a failure that prevents a complete policy
// decision, as opposed to a source-policy finding.
type OperationalKind string

const (
	OperationalDiscovery  OperationalKind = "discovery"
	OperationalManifest   OperationalKind = "manifest"
	OperationalInvocation OperationalKind = "invocation"
	OperationalInternal   OperationalKind = "internal"
)

// OperationalFailure is safe for the canonical report: it identifies the
// failed boundary without embedding host-specific absolute paths.
type OperationalFailure struct {
	Kind      OperationalKind
	Operation string
	Path      string
	Message   string
}

// Result is the complete typed decision before presentation and OS exit
// mapping. OperationalFailures make the decision incomplete but do not discard
// records collected before the failure.
type Result struct {
	Files               []FileMetric
	MetricFindings      []MetricFinding
	Failures            []SourceFailure
	Exceptions          []ExceptionRecord
	OperationalFailures []OperationalFailure
}

// Check runs the read-only structure policy pipeline for root.
func Check(root string) Result {
	sources, discoveryErr := Discover(root)
	parsed := ParseSources(sources)
	metrics := AnalyzeMetrics(parsed)
	if discoveryErr != nil {
		result := resultWithExceptions(parsed, metrics, ExceptionManifest{})
		result.OperationalFailures = append(result.OperationalFailures, discoveryFailure(discoveryErr))
		return result
	}

	manifest, manifestErr := ReadExceptionManifest(root)
	result := resultWithExceptions(parsed, metrics, manifest)
	if manifestErr != nil {
		result.OperationalFailures = append(result.OperationalFailures, manifestFailure(manifestErr))
	}
	return result
}

func resultWithExceptions(parsed []ParsedSource, metrics MetricResult, manifest ExceptionManifest) Result {
	exceptions := ApplyExceptions(parsed, metrics, manifest)
	return Result{
		Files:          exceptions.Files,
		MetricFindings: exceptions.Findings,
		Failures:       append(exceptions.Failures, formatFailures(parsed)...),
		Exceptions:     exceptions.Exceptions,
	}
}

// Formatting is independent of metric exceptions and retains metrics for
// unformatted files. Invalid syntax keeps its existing parse-failure handling.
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

func manifestFailure(err error) OperationalFailure {
	failure := OperationalFailure{
		Kind:      OperationalManifest,
		Operation: "read",
		Path:      ExceptionManifestName,
		Message:   "exception manifest could not be read",
	}
	if typed, ok := err.(*ManifestError); ok {
		failure.Operation = typed.Op
	}
	return failure
}

// ExitCode maps a typed decision to the stable direct-binary exit contract.
func ExitCode(result Result) int {
	if len(result.OperationalFailures) != 0 {
		return 2
	}
	if len(result.Failures) != 0 {
		return 1
	}
	for _, finding := range result.MetricFindings {
		if finding.Severity == SeverityHard && !finding.Excepted {
			return 1
		}
	}
	return 0
}
