package structurecheck

import (
	"bytes"
	"go/ast"
	"go/printer"
	"go/scanner"
	"go/token"
	"sort"
	"strconv"
	"strings"
)

const PolicyRevision = "b0-structure-v1"

const (
	productionFileSoftLimit = 400
	productionFileHardLimit = 600
	testFileSoftLimit       = 600
	testFileHardLimit       = 900
	functionSoftLimit       = 60
	functionHardLimit       = 100
)

// MetricKey identifies one versioned structural measurement.
type MetricKey string

const (
	MetricFileLogicalLines     MetricKey = "file.logical_lines"
	MetricFunctionLogicalLines MetricKey = "function.logical_lines"
)

// Severity determines whether a metric finding blocks integration.
type Severity string

const (
	SeveritySoft Severity = "soft"
	SeverityHard Severity = "hard"
)

// FunctionMetric is the logical-line measurement for one named function,
// method, or function literal.
type FunctionMetric struct {
	Identity     string
	Position     Position
	LogicalLines int
	Literal      bool
}

// FileMetric contains the logical-line measurements for one parsed source.
type FileMetric struct {
	Path         string
	Position     Position
	LogicalLines int
	Test         bool
	Functions    []FunctionMetric
}

// MetricFinding records a threshold crossing without hiding the measurement.
type MetricFinding struct {
	Path           string
	Position       Position
	Function       string
	Metric         MetricKey
	Observed       int
	SoftLimit      int
	HardLimit      int
	Severity       Severity
	PolicyRevision string
}

// MetricResult is the typed output of logical-line analysis. Parse failures
// remain on ParsedSource and do not prevent analysis of other parsed files.
type MetricResult struct {
	Files    []FileMetric
	Findings []MetricFinding
}

// AnalyzeLogicalLines measures every successfully parsed source in input order.
func AnalyzeLogicalLines(sources []ParsedSource) MetricResult {
	var result MetricResult
	for _, source := range sources {
		if source.File == nil || source.Failure != nil {
			continue
		}
		file := analyzeFileLogicalLines(source)
		result.Files = append(result.Files, file)
		result.Findings = append(result.Findings, logicalLineFindings(file)...)
	}
	return result
}

func analyzeFileLogicalLines(source ParsedSource) FileMetric {
	lines := sourceLogicalLines(source.Source.Bytes)
	file := FileMetric{
		Path:         source.Source.Path,
		Position:     physicalPosition(source.FileSet, source.File.Pos()),
		LogicalLines: len(lines),
		Test:         source.Source.Test,
		Functions:    collectFunctions(source, lines),
	}
	return file
}

func sourceLogicalLines(contents []byte) []int {
	fileSet := token.NewFileSet()
	file := fileSet.AddFile("source.go", -1, len(contents))
	var lexer scanner.Scanner
	lexer.Init(file, contents, nil, 0)

	lineSet := make(map[int]struct{})
	for {
		position, kind, literal := lexer.Scan()
		if kind == token.EOF {
			break
		}
		line := file.PositionFor(position, false).Line
		lineSet[line] = struct{}{}
		if kind == token.STRING {
			for covered := 1; covered <= strings.Count(literal, "\n"); covered++ {
				lineSet[line+covered] = struct{}{}
			}
		}
	}

	lines := make([]int, 0, len(lineSet))
	for line := range lineSet {
		lines = append(lines, line)
	}
	sort.Ints(lines)
	return lines
}

func collectFunctions(source ParsedSource, lines []int) []FunctionMetric {
	collector := &functionCollector{
		fileSet: source.FileSet,
		lines:   lines,
		path:    source.Source.Path,
	}
	ast.Walk(functionVisitor{collector: collector}, source.File)
	sort.Slice(collector.functions, func(i, j int) bool {
		left := collector.functions[i].Position
		right := collector.functions[j].Position
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
	return collector.functions
}

type functionCollector struct {
	fileSet   *token.FileSet
	lines     []int
	path      string
	functions []FunctionMetric
}

type functionVisitor struct {
	collector *functionCollector
	enclosing string
}

func (visitor functionVisitor) Visit(node ast.Node) ast.Visitor {
	if node == nil {
		return nil
	}
	switch current := node.(type) {
	case *ast.FuncDecl:
		position := physicalPosition(visitor.collector.fileSet, current.Pos())
		identity := functionIdentity(current, position)
		visitor.collector.add(identity, current.Pos(), current.End(), false)
		return functionVisitor{collector: visitor.collector, enclosing: identity}
	case *ast.FuncLit:
		position := physicalPosition(visitor.collector.fileSet, current.Pos())
		identity := literalIdentity(visitor.enclosing, visitor.collector.path, position)
		visitor.collector.add(identity, current.Pos(), current.End(), true)
		return functionVisitor{collector: visitor.collector, enclosing: identity}
	case *ast.ValueSpec:
		if visitor.enclosing != "" {
			return visitor
		}
		for index, value := range current.Values {
			ast.Walk(functionVisitor{
				collector: visitor.collector,
				enclosing: valueSpecIdentity(current, index),
			}, value)
		}
		return nil
	default:
		return visitor
	}
}

func (collector *functionCollector) add(identity string, start, end token.Pos, literal bool) {
	startPosition := physicalPosition(collector.fileSet, start)
	endPosition := physicalPosition(collector.fileSet, end)
	collector.functions = append(collector.functions, FunctionMetric{
		Identity:     identity,
		Position:     startPosition,
		LogicalLines: linesWithin(collector.lines, startPosition.Line, endPosition.Line),
		Literal:      literal,
	})
}

func functionIdentity(function *ast.FuncDecl, position Position) string {
	if function.Recv == nil || len(function.Recv.List) == 0 {
		if function.Name.Name == "init" {
			return "init@" + strconv.Itoa(position.Line) + ":" + strconv.Itoa(position.Column)
		}
		return function.Name.Name
	}
	var receiver bytes.Buffer
	_ = printer.Fprint(&receiver, token.NewFileSet(), receiverBaseType(function.Recv.List[0].Type))
	return "(" + receiver.String() + ")." + function.Name.Name
}

func receiverBaseType(expression ast.Expr) ast.Expr {
	switch receiver := expression.(type) {
	case *ast.StarExpr:
		return &ast.StarExpr{X: receiverBaseType(receiver.X)}
	case *ast.IndexExpr:
		return receiverBaseType(receiver.X)
	case *ast.IndexListExpr:
		return receiverBaseType(receiver.X)
	default:
		return expression
	}
}

func valueSpecIdentity(specification *ast.ValueSpec, valueIndex int) string {
	if len(specification.Names) == 0 {
		return "value"
	}
	if valueIndex < len(specification.Names) {
		return specification.Names[valueIndex].Name
	}
	return specification.Names[0].Name
}

func literalIdentity(enclosing, path string, position Position) string {
	if enclosing == "" {
		enclosing = path
	}
	return enclosing + "$func@" + strconv.Itoa(position.Line) + ":" + strconv.Itoa(position.Column)
}

func linesWithin(lines []int, start, end int) int {
	first := sort.SearchInts(lines, start)
	last := sort.Search(len(lines), func(index int) bool { return lines[index] > end })
	return last - first
}

func physicalPosition(fileSet *token.FileSet, position token.Pos) Position {
	resolved := fileSet.PositionFor(position, false)
	return Position{Line: resolved.Line, Column: resolved.Column}
}

func logicalLineFindings(file FileMetric) []MetricFinding {
	softLimit, hardLimit := productionFileSoftLimit, productionFileHardLimit
	if file.Test {
		softLimit, hardLimit = testFileSoftLimit, testFileHardLimit
	}
	var findings []MetricFinding
	if finding := thresholdFinding(file.Path, file.Position, "", MetricFileLogicalLines, file.LogicalLines, softLimit, hardLimit); finding != nil {
		findings = append(findings, *finding)
	}
	for _, function := range file.Functions {
		finding := thresholdFinding(
			file.Path,
			function.Position,
			function.Identity,
			MetricFunctionLogicalLines,
			function.LogicalLines,
			functionSoftLimit,
			functionHardLimit,
		)
		if finding != nil {
			findings = append(findings, *finding)
		}
	}
	return findings
}

func thresholdFinding(path string, position Position, function string, metric MetricKey, observed, softLimit, hardLimit int) *MetricFinding {
	severity := Severity("")
	if observed > hardLimit {
		severity = SeverityHard
	} else if observed > softLimit {
		severity = SeveritySoft
	}
	if severity == "" {
		return nil
	}
	return &MetricFinding{
		Path:           path,
		Position:       position,
		Function:       function,
		Metric:         metric,
		Observed:       observed,
		SoftLimit:      softLimit,
		HardLimit:      hardLimit,
		Severity:       severity,
		PolicyRevision: PolicyRevision,
	}
}
