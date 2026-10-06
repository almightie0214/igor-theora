package structurecheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"strings"
)

// FailureKind describes a source-policy failure found while analysis can
// continue for other files.
type FailureKind string

const (
	FailureParse     FailureKind = "parse"
	FailureFormat    FailureKind = "gofmt"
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
				Failure: parseFailure(source.Path, fileSet, err),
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

func parseFailure(path string, fileSet *token.FileSet, err error) *SourceFailure {
	position := Position{}
	message := err.Error()
	if errors, ok := err.(scanner.ErrorList); ok && len(errors) > 0 {
		positions := make([]Position, len(errors))
		messages := make([]string, len(errors))
		for index, parseError := range errors {
			positions[index] = physicalPositionAtOffset(fileSet, parseError.Pos.Offset)
			messages[index] = formatParseDiagnostic(path, positions[index], parseError.Msg)
		}
		position = positions[0]
		message = strings.Join(messages, "\n")
	}
	return &SourceFailure{
		Kind:     FailureParse,
		Path:     path,
		Position: position,
		Message:  message,
	}
}

func physicalPositionAtOffset(fileSet *token.FileSet, offset int) Position {
	position := Position{}
	fileSet.Iterate(func(file *token.File) bool {
		if offset < 0 || offset > file.Size() {
			return true
		}
		position = physicalPosition(fileSet, file.Pos(offset))
		return false
	})
	return position
}

func formatParseDiagnostic(path string, position Position, message string) string {
	if position.Line == 0 {
		return message
	}
	return fmt.Sprintf("%s:%d:%d: %s", path, position.Line, position.Column, message)
}
