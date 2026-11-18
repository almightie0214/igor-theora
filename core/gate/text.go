package gate

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const excerptLimit = 16 << 10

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

const (
	FailureBasePassed = "base_passed"
	FailureGoTest     = "go_test"
	FailureCommand    = "command"
)

// FailureItem carries display fields and a byte-safe identity for storage.
// Compare Key, not the display fields: Go test identity is package and test,
// independent of the command's (possibly different) affected package list.
type FailureItem struct {
	Kind    string   `json:"kind"`
	Key     string   `json:"key"`
	Argv    []string `json:"argv"`
	Package string   `json:"package,omitempty"`
	Test    string   `json:"test,omitempty"`
}

// FailureItems identifies comparable failures from the original command results.
func FailureItems(report Report) []FailureItem {
	var items []FailureItem
	seen := make(map[string]bool)
	for _, command := range report.Commands {
		for _, item := range commandFailures(command) {
			if !seen[item.Key] {
				items = append(items, item)
				seen[item.Key] = true
			}
		}
	}
	return items
}

func commandFailures(command CommandResult) []FailureItem {
	switch {
	case command.Skipped != "", command.regression == regressionFailureAccepted, !command.ExpectFailure && command.ExitCode == 0:
		return nil
	case command.regression == regressionBasePassed:
		return []FailureItem{{Kind: FailureBasePassed, Argv: command.Argv, Key: failureKey(FailureBasePassed, command.Argv)}}
	}
	args, goTest := goTestArgs(command.Argv)
	var footers map[int]goJSONFooter
	if goTest {
		var items []FailureItem
		items, footers = goFailureItems(command, args)
		if len(items) > 0 {
			return items
		}
	}
	if command.StdoutTruncated || command.StderrTruncated {
		return nil
	}
	stdout := string(command.Stdout)
	if footers != nil {
		stdout = normalizeGoJSONTime(stdout, footers)
	} else if goTest {
		stdout = normalizeGoTextTime(stdout)
	} else {
		stdout = normalizeTerminalTime(stdout, command.Argv)
	}
	key := failureKey(FailureCommand, command.Argv, stdout, string(command.Stderr))
	return []FailureItem{{Kind: FailureCommand, Argv: command.Argv, Key: key}}
}

func failureKey(kind string, argv []string, fields ...string) string {
	h := sha256.New()
	// Length-prefix raw bytes so neither argv words nor output streams can
	// merge across boundaries. JSON string encoding could lose non-UTF-8 bytes.
	write := func(value string) {
		var size [binary.MaxVarintLen64]byte
		h.Write(binary.AppendUvarint(size[:0], uint64(len(value))))
		io.WriteString(h, value)
	}
	write(kind)
	for _, arg := range argv {
		write(arg)
	}
	for _, field := range fields {
		write(field)
	}
	return hex.EncodeToString(h.Sum(nil))
}

const elapsedNumber = `[0-9]+(?:\.[0-9]+)?`
const pytestDurationRow = `([ \t]*)` + elapsedNumber + `(s[ \t]+(?:setup|call|teardown)[ \t]+\S[^\n]*)`
const pytestShortResult = `(?:FAILED|ERROR|SKIPPED|XFAIL|XPASS|PASSED|RERUN)[ \t]+`

var (
	pytestTime         = regexp.MustCompile(`(?m)^[= \t]*((?:[0-9]+ (?:failed|passed|skipped|deselected|xfailed|xpassed|warnings?|errors?)(?:, )?)+ in )` + elapsedNumber + `(s)(?: \([0-9]+:[0-9]{2}:[0-9]{2}\))?[= \t]*(\r?(?:\n[ \t\r\n]*)?)\z`)
	pytestDuration     = regexp.MustCompile(`(?m)^` + pytestDurationRow + `$`)
	pytestDurationTail = regexp.MustCompile(`(?m)^[= \t]*slowest (?:[0-9]+ )?durations[= \t]*\r?\n((?:` + pytestDurationRow + `\n)*)(?:[ \t\r\n]*\([0-9]+ durations < ` + elapsedNumber + `s hidden\.[^\r\n]*\)\r?\n)?[ \t\r\n]*(?:=+[ \t]+short test summary info[ \t]+=+[ \t]*\r?\n(?:` + pytestShortResult + `[^\n]*\n)+[ \t\r\n]*)?\z`)
	uicheckTime        = regexp.MustCompile(`(?m)^(uicheck: [0-9]+ screens, [0-9]+ questions, )` + elapsedNumber + `(s, [0-9]+ tokens[ \t]*\r?\nscreen[ \t]+question[ \t]+noul[ \t]*\r?)$`)
	pythonCommand      = regexp.MustCompile(`^python(?:[0-9]+(?:\.[0-9]+)?)?$`)
)

func normalizeTerminalTime(stdout string, argv []string) string {
	switch {
	case isPytestCommand(argv):
		if requestsPytestDurations(argv) {
			stdout = normalizePytestDurations(stdout)
		}
		return pytestTime.ReplaceAllString(stdout, "${1}${2}${3}")
	case isUICheckCommand(argv):
		return uicheckTime.ReplaceAllString(stdout, "${1}${2}")
	default:
		return stdout
	}
}

func isPytestCommand(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	name := commandName(argv[0])
	return name == "pytest" || (len(argv) >= 3 && (pythonCommand.MatchString(name) || name == "py") && argv[1] == "-m" && argv[2] == "pytest")
}

func isUICheckCommand(argv []string) bool {
	if len(argv) >= 2 && commandName(argv[0]) == "theora" {
		return argv[1] == "uicheck"
	}
	args := goCommandArgs(argv)
	if len(args) < 3 || args[0] != "run" || args[2] != "uicheck" {
		return false
	}
	pkg := strings.TrimPrefix(strings.ReplaceAll(args[1], `\`, "/"), "./")
	return pkg == "cmd/theora" || strings.HasSuffix(pkg, "/cmd/theora")
}

func requestsPytestDurations(argv []string) bool {
	if len(argv) < 2 {
		return false
	}
	requested := false
	for _, arg := range argv[1:] {
		if arg == "--" {
			break
		}
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--no-summary":
			return false
		case "--durations":
			requested = true
		}
	}
	return requested
}

// Recognize a duration block only as part of the terminal suffix ending at
// the final totals. A captured short-summary heading is not a boundary:
// everything between the table and totals must match the report suffix.
func normalizePytestDurations(text string) string {
	final := pytestTime.FindStringIndex(text)
	if final == nil {
		return text
	}
	match := pytestDurationTail.FindStringSubmatchIndex(text[:final[0]])
	if match == nil || match[2] == match[3] {
		return text
	}
	start, stop := match[2], match[3]
	return text[:start] + pytestDuration.ReplaceAllString(text[start:stop], "${1}${2}") + text[stop:]
}
