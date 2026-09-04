package structurecheck

import (
	"go/scanner"
	"go/token"
	"path"
	"regexp"
	"unicode/utf8"
)

// ExceptionKind identifies why source is outside the ordinary metric policy or
// why a specific measured finding has an approved manual exception.
type ExceptionKind string

const (
	ExceptionGenerated  ExceptionKind = "generated"
	ExceptionVendor     ExceptionKind = "vendor"
	ExceptionFixture    ExceptionKind = "fixture"
	ExceptionStaticData ExceptionKind = "static_data"
	ExceptionProduction ExceptionKind = "production"
)

// ExceptionRecord is an auditable automatic classification or one applied
// manual metric exception. Manual records retain the original observed value.
type ExceptionStatus string

const (
	ExceptionAutomatic ExceptionStatus = "automatic"
	ExceptionApplied   ExceptionStatus = "applied"
	ExceptionInvalid   ExceptionStatus = "invalid"
)

type ExceptionRecord struct {
	Path      string
	Kind      ExceptionKind
	Status    ExceptionStatus
	Basis     string
	Reference string
	Symbol    string
	Metric    MetricKey
	Observed  int
}

var generatedLine = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

func automaticException(source Source) *ExceptionRecord {
	if !utf8.Valid(source.Bytes) {
		return nil
	}
	if hasPathSegment(source.Path, "vendor") {
		return &ExceptionRecord{Path: source.Path, Kind: ExceptionVendor, Status: ExceptionAutomatic, Basis: "path segment vendor"}
	}
	if hasPathSegment(source.Path, "testdata") {
		return &ExceptionRecord{Path: source.Path, Kind: ExceptionFixture, Status: ExceptionAutomatic, Basis: "path segment testdata"}
	}
	if hasGeneratedHeader(source.Bytes) {
		return &ExceptionRecord{Path: source.Path, Kind: ExceptionGenerated, Status: ExceptionAutomatic, Basis: "standard generated-code header before package declaration"}
	}
	return nil
}

func hasPathSegment(sourcePath, segment string) bool {
	for current := sourcePath; current != "." && current != "/"; current = path.Dir(current) {
		if path.Base(current) == segment {
			return true
		}
	}
	return false
}

func hasGeneratedHeader(contents []byte) bool {
	fileSet := token.NewFileSet()
	file := fileSet.AddFile("source.go", -1, len(contents))
	var lexer scanner.Scanner
	lexer.Init(file, contents, nil, scanner.ScanComments)
	for {
		_, kind, literal := lexer.Scan()
		switch kind {
		case token.COMMENT:
			if generatedLine.MatchString(literal) {
				return true
			}
		case token.PACKAGE, token.EOF:
			return false
		default:
			return false
		}
	}
}
