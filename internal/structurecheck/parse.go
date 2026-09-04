package structurecheck

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
)

// FailureKind describes a source-policy failure found while analysis can
// continue for other files.
type FailureKind string

const (
	FailureParse     FailureKind = "parse"
	FailureException FailureKind = "exception"
)

// Position is a stable, root-relative source location.
type Position struct {
	Line   int
	Column int
}

// SourceFailure is a typed source-policy failure. Message is diagnostic text;
// consumers should make decisions from Kind, Path, and Position.
type SourceFailure struct {
	Kind     FailureKind
	Path     string
	Position Position
	Message  string
}

// ParsedSource keeps either a parsed file or a typed failure for one source.
// Results retain discovery order so later analysis stages remain deterministic.
type ParsedSource struct {
	Source             Source
	FileSet            *token.FileSet
	File               *ast.File
	Failure            *SourceFailure
	AutomaticException *ExceptionRecord
}

// ParseSources parses every discovered source and preserves failures without
// stopping analysis of subsequent files.
func ParseSources(sources []Source) []ParsedSource {
	results := make([]ParsedSource, 0, len(sources))
	for _, source := range sources {
		if exception := automaticException(source); exception != nil {
			results = append(results, ParsedSource{Source: source, AutomaticException: exception})
			continue
		}
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, source.Path, source.Bytes, parser.SkipObjectResolution)
		if err != nil {
			results = append(results, ParsedSource{
				Source:  source,
				FileSet: fileSet,
				Failure: parseFailure(source.Path, err),
			})
			continue
		}
		results = append(results, ParsedSource{
			Source:  source,
			FileSet: fileSet,
			File:    file,
		})
	}
	return results
}

func parseFailure(path string, err error) *SourceFailure {
	position := Position{}
	if errors, ok := err.(scanner.ErrorList); ok && len(errors) > 0 {
		position.Line = errors[0].Pos.Line
		position.Column = errors[0].Pos.Column
	}
	return &SourceFailure{
		Kind:     FailureParse,
		Path:     path,
		Position: position,
		Message:  err.Error(),
	}
}
