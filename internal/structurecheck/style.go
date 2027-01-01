package structurecheck

import (
	"path"
	"regexp"
	"strings"
)

// The person chooses how large the letters are. That changes the letters of the page alone, and every other size is a share of
// them, in rem (web/console.css). One written in pixels would stay as it is, and nobody would be told.
const FailureStyle FailureKind = "style"

var (
	styleComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	// A floor such as max(16px, …) is not the size itself, and what follows a slash is the height of a line.
	fixedLetters = regexp.MustCompile(`(?:^|[^-\w])font(?:-size)?\s*:[^;}/(]*\dpx`)
)

func isStyle(name string) bool {
	return path.Dir(name) == screenRoot && path.Ext(name) == ".css"
}

func styleFailures(texts []Source) []SourceFailure {
	var failures []SourceFailure
	for _, source := range texts {
		if !isStyle(source.Path) {
			continue
		}
		text := styleComment.ReplaceAllStringFunc(string(source.Bytes), func(comment string) string {
			return strings.Repeat("\n", strings.Count(comment, "\n")) + strings.Repeat(" ", len(comment)-strings.LastIndex(comment, "\n")-1)
		})
		for _, m := range fixedLetters.FindAllStringIndex(text, -1) {
			failures = append(failures, SourceFailure{Kind: FailureStyle, Path: source.Path,
				Position: Position{Line: 1 + strings.Count(text[:m[1]], "\n"), Column: m[1] - strings.LastIndex(text[:m[1]], "\n")},
				Message:  "write the size of letters in rem (16px is 1rem), or it stays as it is when the person changes it: " + strings.TrimLeft(text[m[0]:m[1]], "{; \n")})
		}
	}
	return failures
}
