package structurecheck

import (
	"go/scanner"
	"go/token"
	"path"
	"regexp"
	"unicode/utf8"
)

var generatedLine = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

func automaticException(source Source) bool {
	return utf8.Valid(source.Bytes) && (hasPathSegment(source.Path, "vendor") ||
		hasPathSegment(source.Path, "testdata") || hasGeneratedHeader(source.Bytes))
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
