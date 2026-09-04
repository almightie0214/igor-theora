package structurecheck

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"sort"
	"strings"
)

// ExceptionResult preserves all measured records and findings while annotating
// valid exceptions and retaining blocking semantic validation failures.
type ExceptionResult struct {
	Files      []FileMetric
	Findings   []MetricFinding
	Exceptions []ExceptionRecord
	Failures   []SourceFailure
}

// ApplyExceptions validates manual entries against parsed source and actual
// findings, then annotates only exact valid targets. Invalid or stale entries
// remain blocking failures and never suppress a finding.
func ApplyExceptions(parsed []ParsedSource, metrics MetricResult, manifest ExceptionManifest) ExceptionResult {
	result := ExceptionResult{
		Files:    metrics.Files,
		Findings: append([]MetricFinding(nil), metrics.Findings...),
	}
	for _, source := range parsed {
		if source.AutomaticException != nil {
			result.Exceptions = append(result.Exceptions, *source.AutomaticException)
		}
		if source.Failure != nil {
			result.Failures = append(result.Failures, *source.Failure)
		}
	}
	if manifest.SchemaVersion == 0 && manifest.PolicyRevision == "" && len(manifest.Entries) == 0 {
		sortExceptionResult(&result)
		return result
	}
	if manifest.SchemaVersion != exceptionSchemaVersion {
		message := fmt.Sprintf("unsupported exception schema_version %d", manifest.SchemaVersion)
		result.addManifestFailure(message, manifest)
		sortExceptionResult(&result)
		return result
	}
	if manifest.PolicyRevision != PolicyRevision {
		message := fmt.Sprintf("exception policy_revision %q does not match %q", manifest.PolicyRevision, PolicyRevision)
		result.addManifestFailure(message, manifest)
		sortExceptionResult(&result)
		return result
	}

	context := newExceptionContext(parsed, result.Files, result.Findings)
	duplicates := duplicateTargets(manifest.Entries)
	for index, entry := range manifest.Entries {
		reference := fmt.Sprintf("%s#entries/%d", ExceptionManifestName, index)
		validated, failures := context.validateEntry(entry, reference, duplicates)
		result.Failures = append(result.Failures, failures...)
		if len(failures) != 0 {
			result.Exceptions = append(result.Exceptions, context.invalidExceptionRecords(entry, reference, failures)...)
			continue
		}
		for _, target := range validated {
			result.Findings[target.finding].Excepted = true
			result.Findings[target.finding].ExceptionReference = reference
			result.Exceptions = append(result.Exceptions, ExceptionRecord{
				Path:      entry.Path,
				Kind:      entry.Kind,
				Status:    ExceptionApplied,
				Basis:     entry.Reason,
				Reference: reference,
				Symbol:    entry.Symbol,
				Metric:    target.metric,
				Observed:  result.Findings[target.finding].Observed,
			})
		}
	}
	sortExceptionResult(&result)
	return result
}

type exceptionTarget struct {
	metric  MetricKey
	finding int
}

type exceptionContext struct {
	parsed  map[string]ParsedSource
	files   map[string]FileMetric
	finding map[string]int
}

func newExceptionContext(parsed []ParsedSource, files []FileMetric, findings []MetricFinding) exceptionContext {
	context := exceptionContext{
		parsed:  make(map[string]ParsedSource, len(parsed)),
		files:   make(map[string]FileMetric, len(files)),
		finding: make(map[string]int, len(findings)),
	}
	for _, source := range parsed {
		context.parsed[source.Source.Path] = source
	}
	for index, finding := range findings {
		context.finding[metricTarget(finding.Path, finding.Function, finding.Metric)] = index
	}
	for _, file := range files {
		context.files[file.Path] = file
	}
	return context
}

func (context exceptionContext) validateEntry(entry ExceptionEntry, reference string, duplicates map[string]bool) ([]exceptionTarget, []SourceFailure) {
	source, failures := context.validateEntrySource(entry, reference)
	failures = append(failures, validateEntryMetadata(entry, reference)...)
	if entry.Kind == ExceptionProduction && source.Source.Test {
		failures = append(failures, entryFailure(entry, reference, "production kind cannot target test source"))
	}
	if entry.Kind == ExceptionStaticData && source.File != nil && !isStaticData(source.File) {
		failures = append(failures, entryFailure(entry, reference, "static_data source contains a function or control-flow branch"))
	}
	if len(entry.Metrics) == 0 {
		failures = append(failures, entryFailure(entry, reference, "metrics must contain at least one exact metric key"))
	}

	seenMetrics := make(map[MetricKey]bool)
	var targets []exceptionTarget
	for _, metric := range entry.Metrics {
		if seenMetrics[metric] {
			failures = append(failures, entryFailure(entry, reference, fmt.Sprintf("metric %q is duplicated in the entry", metric)))
			continue
		}
		seenMetrics[metric] = true
		target, failure := context.validateMetricTarget(entry, metric, reference, duplicates)
		if failure != nil {
			failures = append(failures, *failure)
			continue
		}
		targets = append(targets, target)
	}
	if len(failures) != 0 {
		return nil, failures
	}
	return targets, nil
}

func (context exceptionContext) validateEntrySource(entry ExceptionEntry, reference string) (ParsedSource, []SourceFailure) {
	if !validManifestPath(entry.Path) {
		return ParsedSource{}, []SourceFailure{entryFailure(entry, reference, "path must be an exact slash-normalized root-relative Go file")}
	}
	source, exists := context.parsed[entry.Path]
	if !exists {
		return ParsedSource{}, []SourceFailure{entryFailure(entry, reference, "path does not exist in discovered Go source")}
	}
	var failures []SourceFailure
	if source.AutomaticException != nil {
		failures = append(failures, entryFailure(entry, reference, "automatic exceptions must not be declared in the manifest"))
	}
	if source.Failure != nil || source.File == nil {
		failures = append(failures, entryFailure(entry, reference, "path must parse successfully before a manual exception can apply"))
	}
	return source, failures
}

func (context exceptionContext) validateMetricTarget(entry ExceptionEntry, metric MetricKey, reference string, duplicates map[string]bool) (exceptionTarget, *SourceFailure) {
	invalid := func(message string) (exceptionTarget, *SourceFailure) {
		failure := entryFailure(entry, reference, message)
		return exceptionTarget{}, &failure
	}
	if !knownMetric(metric) {
		return invalid(fmt.Sprintf("unknown metric %q", metric))
	}
	if !validMetricScope(metric, entry.Symbol) {
		return invalid(fmt.Sprintf("metric %q does not match symbol scope", metric))
	}
	if entry.Symbol != "" {
		function, found := findFunction(context.files[entry.Path], entry.Symbol)
		if !found {
			return invalid(fmt.Sprintf("symbol %q is not an exact named function or method", entry.Symbol))
		}
		if function.Literal {
			return invalid("function literal identities cannot be manual exception targets")
		}
	}
	key := metricTarget(entry.Path, entry.Symbol, metric)
	if duplicates[key] {
		return invalid(fmt.Sprintf("duplicate exception target for metric %q", metric))
	}
	finding, found := context.finding[key]
	if !found {
		return invalid(fmt.Sprintf("stale exception has no corresponding finding for metric %q", metric))
	}
	return exceptionTarget{metric: metric, finding: finding}, nil
}

func (context exceptionContext) invalidExceptionRecords(entry ExceptionEntry, reference string, failures []SourceFailure) []ExceptionRecord {
	messages := make([]string, 0, len(failures))
	for _, failure := range failures {
		messages = append(messages, strings.TrimPrefix(failure.Message, reference+": "))
	}
	metrics := entry.Metrics
	if len(metrics) == 0 {
		metrics = []MetricKey{""}
	}
	records := make([]ExceptionRecord, 0, len(metrics))
	for _, metric := range metrics {
		record := ExceptionRecord{
			Path:      entry.Path,
			Kind:      entry.Kind,
			Status:    ExceptionInvalid,
			Basis:     strings.Join(messages, "; "),
			Reference: reference,
			Symbol:    entry.Symbol,
			Metric:    metric,
		}
		record.Observed = observedMetric(context.files[entry.Path], entry.Symbol, metric)
		records = append(records, record)
	}
	return records
}

func observedMetric(file FileMetric, symbol string, metric MetricKey) int {
	if metric == MetricFileLogicalLines {
		return file.LogicalLines
	}
	function, found := findFunction(file, symbol)
	if !found {
		return 0
	}
	switch metric {
	case MetricFunctionLogicalLines:
		return function.LogicalLines
	case MetricFunctionCyclomaticComplexity:
		return function.CyclomaticComplexity
	case MetricFunctionNestingDepth:
		return function.NestingDepth
	default:
		return 0
	}
}

func entryFailure(entry ExceptionEntry, reference, message string) SourceFailure {
	return SourceFailure{Kind: FailureException, Path: entry.Path, Message: reference + ": " + message}
}

func validateEntryMetadata(entry ExceptionEntry, reference string) []SourceFailure {
	failure := func(message string) SourceFailure {
		return entryFailure(entry, reference, message)
	}
	var failures []SourceFailure
	required := func(value, field string) {
		if strings.TrimSpace(value) == "" {
			failures = append(failures, failure(field+" is required"))
		}
	}
	switch entry.Kind {
	case ExceptionFixture, ExceptionStaticData:
		required(entry.Reason, "reason")
		required(entry.ReviewWhen, "review_when")
	case ExceptionProduction:
		required(entry.Issue, "issue")
		required(entry.Reason, "reason")
		required(entry.Alternatives, "alternatives")
		required(entry.ReviewWhen, "review_when")
	default:
		failures = append(failures, failure(fmt.Sprintf("kind %q is not a manual exception kind", entry.Kind)))
	}
	return failures
}

func validManifestPath(entryPath string) bool {
	firstSegment, _, _ := strings.Cut(entryPath, "/")
	return entryPath != "" &&
		entryPath != ".." &&
		!strings.HasPrefix(entryPath, "../") &&
		!strings.Contains(firstSegment, ":") &&
		!strings.ContainsAny(entryPath, "\\*?[") &&
		!strings.Contains(entryPath, "//") &&
		!strings.HasPrefix(entryPath, "/") &&
		path.Clean(entryPath) == entryPath &&
		path.Ext(entryPath) == ".go"
}

func knownMetric(metric MetricKey) bool {
	switch metric {
	case MetricFileLogicalLines, MetricFunctionLogicalLines, MetricFunctionCyclomaticComplexity, MetricFunctionNestingDepth:
		return true
	default:
		return false
	}
}

func validMetricScope(metric MetricKey, symbol string) bool {
	if metric == MetricFileLogicalLines {
		return symbol == ""
	}
	return symbol != ""
}

func findFunction(file FileMetric, identity string) (FunctionMetric, bool) {
	for _, function := range file.Functions {
		if function.Identity == identity {
			return function, true
		}
	}
	return FunctionMetric{}, false
}

func isStaticData(file *ast.File) bool {
	static := true
	ast.Inspect(file, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.FuncDecl, *ast.FuncLit, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt,
			*ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.BranchStmt:
			static = false
			return false
		case *ast.BinaryExpr:
			if current.Op == token.LAND || current.Op == token.LOR {
				static = false
				return false
			}
		}
		return static
	})
	return static
}

func duplicateTargets(entries []ExceptionEntry) map[string]bool {
	counts := make(map[string]int)
	for _, entry := range entries {
		for _, metric := range entry.Metrics {
			counts[metricTarget(entry.Path, entry.Symbol, metric)]++
		}
	}
	duplicates := make(map[string]bool)
	for target, count := range counts {
		if count > 1 {
			duplicates[target] = true
		}
	}
	return duplicates
}

func metricTarget(path, symbol string, metric MetricKey) string {
	return path + "\x00" + symbol + "\x00" + string(metric)
}

func (result *ExceptionResult) addManifestFailure(message string, manifest ExceptionManifest) {
	result.Failures = append(result.Failures, SourceFailure{Kind: FailureException, Message: message})
	for index, entry := range manifest.Entries {
		result.Exceptions = append(result.Exceptions, ExceptionRecord{
			Path:      entry.Path,
			Kind:      entry.Kind,
			Status:    ExceptionInvalid,
			Basis:     message,
			Reference: fmt.Sprintf("%s#entries/%d", ExceptionManifestName, index),
			Symbol:    entry.Symbol,
		})
	}
}

func sortExceptionResult(result *ExceptionResult) {
	sort.Slice(result.Exceptions, func(i, j int) bool {
		left, right := result.Exceptions[i], result.Exceptions[j]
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
	sort.Slice(result.Failures, func(i, j int) bool {
		left, right := result.Failures[i], result.Failures[j]
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		if left.Position.Line != right.Position.Line {
			return left.Position.Line < right.Position.Line
		}
		if left.Position.Column != right.Position.Column {
			return left.Position.Column < right.Position.Column
		}
		return left.Message < right.Message
	})
}
