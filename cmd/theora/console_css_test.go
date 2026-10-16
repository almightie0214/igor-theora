package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestConsoleCSSOneRulePerLine(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	for i, line := range strings.Split(strings.TrimSuffix(css, "\n"), "\n") {
		if !consoleCSSLine(line) {
			t.Errorf("console.css:%d: want exactly one balanced top-level rule or comment: %q", i+1, line)
		}
	}
}

// Quoted values and comments may contain braces without opening a CSS block.
func consoleCSSLine(line string) bool {
	tokens := regexp.MustCompile(`/\*.*?\*/|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[{}]`)
	depth := 0
	for _, at := range tokens.FindAllStringIndex(line, -1) {
		token := line[at[0]:at[1]]
		switch token {
		case "{":
			if depth == 0 && strings.TrimSpace(line[:at[0]]) == "" {
				return false
			}
			depth++
		case "}":
			depth--
			if depth <= 0 {
				return depth == 0 && at[1] == len(line)
			}
		default:
			if depth == 0 && strings.HasPrefix(token, "/*") {
				return at[0] == 0 && at[1] == len(line)
			}
		}
	}
	return false
}

func TestConsoleCSSLineFormat(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`.task{color:red}`,
		`@media(width < 900px){.task{color:red}.goal{color:blue}}`,
		`@container (width >= 900px){.role{display:flex}}`,
		`@keyframes pulse{from{opacity:0}to{opacity:1}}`,
		`/* Standalone { comment } */`,
		`.task::before{content:"}\\\"{";/* } */color:red}`,
	} {
		if !consoleCSSLine(line) {
			t.Errorf("rejected valid line: %q", line)
		}
	}
	for _, line := range []string{
		``, ` `, `.task`, `{color:red}`, `.task{color:red`, `.task}color:red{`,
		`.task{color:red}.goal{color:blue}`, `.task{color:red}}`,
		`@media(width < 900px){.task{color:red}`, `.task{color:red} trailing`,
		`/* comment */ /* another */`, `/* comment */ .task{color:red}`,
	} {
		if consoleCSSLine(line) {
			t.Errorf("accepted invalid line: %q", line)
		}
	}
}
