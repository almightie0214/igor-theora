package gate

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const excerptLimit = 16 << 10

func IgnoredKeysText(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	var out strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&out, "ignored unknown key in theora.gate.json: %s\n", key)
	}
	return out.String()
}

// The numbered references address tool_result events in this gate run.
func Summary(report Report, runID int64, skipped string, runErr error) string {
	var out strings.Builder
	out.WriteString(skipped)
	if runErr != nil {
		out.WriteString(runErr.Error() + "\n")
	}
	for i, command := range report.Commands {
		id := fmt.Sprintf("gate-%d-%d", runID, i+1)
		if command.Label != "" {
			out.WriteString(command.Label + " ")
		}
		expected := ""
		if command.ExpectFailure {
			expected = "; expected nonzero exit"
		}
		fmt.Fprintf(&out, "%q: exit %d%s; stdout %d bytes; stderr %d bytes; read_output %q\n", command.Argv, command.ExitCode, expected, len(command.Stdout), len(command.Stderr), id)
		if len(command.Units) > 0 {
			fmt.Fprintf(&out, "cut before finishing; unfinished units: %s\n", strings.Join(command.Units, ", "))
		}
		if command.Skipped != "" {
			out.WriteString(command.Skipped + "\n")
		} else if command.ExitCode != 0 || command.ExpectFailure {
			text := string(command.Stdout) + "\n" + string(command.Stderr)
			var lines []string
			if len(command.Argv) >= 2 && command.Argv[0] == "go" && command.Argv[1] == "test" {
				lines = testFailureLines(text)
			}
			if len(lines) > 0 {
				out.WriteString(lineExcerpt(lines, id))
			} else {
				out.WriteString(tailExcerpt(text, id))
			}
		}
	}
	return out.String()
}

func testFailureLines(text string) []string {
	compileLine := regexp.MustCompile(`^.+\.go:[0-9]+:(?:[0-9]+:)?`)
	var selected []string
	assertion, panicBlock, blanks := false, false, 0
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "panic:") {
			panicBlock, blanks = true, 0
		}
		if panicBlock && strings.TrimSpace(line) == "" {
			blanks++
			panicBlock = blanks < 2
		}
		fail := strings.HasPrefix(strings.TrimLeft(line, " \t"), "--- FAIL:")
		indented := assertion && strings.HasPrefix(line, "    ")
		assertion = fail || indented
		if panicBlock || assertion || line == "FAIL" || strings.HasPrefix(line, "FAIL ") || strings.HasPrefix(line, "FAIL\t") || strings.HasPrefix(line, "# ") || compileLine.MatchString(line) || strings.Contains(line, "[build failed]") {
			selected = append(selected, line)
		}
	}
	return selected
}

func lineExcerpt(lines []string, id string) string {
	full := strings.Join(lines, "\n") + "\n"
	if len(full) <= excerptLimit {
		return full
	}
	var out strings.Builder
	for i, line := range lines {
		marker := fmt.Sprintf("[%d more lines; read_output %q]\n", len(lines)-i-1, id)
		if out.Len()+len(line)+1+len(marker) > excerptLimit {
			fmt.Fprintf(&out, "[%d more lines; read_output %q]\n", len(lines)-i, id)
			break
		}
		out.WriteString(line + "\n")
	}
	return out.String()
}

func tailExcerpt(text, id string) string {
	if len(text)+1 <= excerptLimit {
		return text + "\n"
	}
	// Start with the largest marker; a shorter byte count may free more room.
	start := len(text)
	for {
		marker := fmt.Sprintf("[first %d bytes omitted; read_output %q]\n", start, id)
		next := len(text) - (excerptLimit - len(marker) - 1)
		for next < len(text) && !utf8.RuneStart(text[next]) {
			next++
		}
		if next == start {
			break
		}
		start = next
	}
	return fmt.Sprintf("[first %d bytes omitted; read_output %q]\n%s\n", start, id, text[start:])
}
