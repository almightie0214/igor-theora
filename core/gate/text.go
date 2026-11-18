package gate

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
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
	goTest := isGoTest(command.Argv)
	if goTest {
		if items := goFailureItems(command); len(items) > 0 {
			return items
		}
	}
	if command.StdoutTruncated || command.StderrTruncated {
		return nil
	}
	key := failureKey(FailureCommand, command.Argv,
		normalizeFailureTime(string(command.Stdout), goTest), normalizeFailureTime(string(command.Stderr), goTest))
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

var (
	goTestFailure    = regexp.MustCompile(`^[ \t]*--- FAIL: ([^ \t\r\n]+)(?: \(` + elapsedNumber + `s\))?[ \t]*\r?$`)
	goPackageTime    = regexp.MustCompile(`(?m)^((ok|FAIL)[ \t]+([^ \t\r\n]+)[ \t]+)` + elapsedNumber + `(s(?:[ \t]*\[[^\r\n]*\]|[ \t]+coverage: [^\r\n]*)?[ \t]*\r?)$`)
	goPackageUntimed = regexp.MustCompile(`^(?:ok|FAIL|\?)[ \t]+[^ \t\r\n]+[ \t]+(?:\(cached\)|\[(?:no test files|build failed|setup failed)\])[ \t]*\r?$`)
	pytestTime       = regexp.MustCompile(`(?m)^[= \t]*((?:[0-9]+ (?:failed|passed|skipped|deselected|xfailed|xpassed|warnings?|errors?)(?:, )?)+ in )` + elapsedNumber + `(s)(?: \([0-9]+:[0-9]{2}:[0-9]{2}\))?[= \t]*(\r?)$`)
	pytestDurations  = regexp.MustCompile(`(?m)^[= \t]*slowest (?:[0-9]+ )?durations[= \t]*\r?$`)
	pytestDuration   = regexp.MustCompile(`^([ \t]*)` + elapsedNumber + `(s[ \t]+(?:setup|call|teardown)[ \t]+\S[^\n]*)$`)
	uicheckTime      = regexp.MustCompile(`(?m)^(uicheck: [0-9]+ screens, [0-9]+ questions, )` + elapsedNumber + `(s, [0-9]+ tokens[ \t]*\r?)$`)
)

func isGoTest(argv []string) bool {
	if len(argv) < 2 {
		return false
	}
	name := argv[0][strings.LastIndexAny(argv[0], `/\`)+1:]
	if name != "go" && !strings.EqualFold(name, "go.exe") {
		return false
	}
	index := 1
	if flag, _, joined := strings.Cut(argv[index], "="); flag == "-C" || flag == "--C" {
		index++
		if !joined {
			index++
		}
	}
	return index < len(argv) && argv[index] == "test"
}

func completeOutput(data []byte, truncated bool) string {
	text := string(data)
	if truncated {
		return text[:strings.LastIndexByte(text, '\n')+1]
	}
	return text
}

func goFailureItems(command CommandResult) []FailureItem {
	byPackage := goJSONFailures(command.Stdout, command.StdoutTruncated)
	if byPackage == nil {
		byPackage = make(map[string][]string)
		collectGoTextFailures(byPackage, completeOutput(command.Stdout, command.StdoutTruncated))
		collectGoTextFailures(byPackage, completeOutput(command.Stderr, command.StderrTruncated))
	}
	var items []FailureItem
	for _, pkg := range slices.Sorted(maps.Keys(byPackage)) {
		items = append(items, leafTestFailures(command.Argv, pkg, byPackage[pkg])...)
	}
	return items
}

func collectGoTextFailures(byPackage map[string][]string, text string) {
	var names []string
	// Each package's buffered output ends with its own package status line.
	// An incomplete block cannot provide package-qualified test identities.
	for line := range strings.SplitSeq(text, "\n") {
		if match := goTestFailure.FindStringSubmatch(line); match != nil {
			names = append(names, match[1])
		} else if footer := goPackageTime.FindStringSubmatch(line); footer != nil {
			if footer[2] == "FAIL" && len(names) > 0 {
				pkg := footer[3]
				byPackage[pkg] = append(byPackage[pkg], names...)
			}
			names = names[:0]
		} else if goPackageUntimed.MatchString(line) {
			names = names[:0]
		}
	}
}

// Go writes an event stream on stdout, including one start per test package.
// GOFLAGS may enable -json, so infer the format from the complete stream.
// A truncated prefix, even of complete records, could be plain diagnostics
// whose package footer was lost. It cannot establish JSON provenance.
func goJSONFailures(stdout []byte, truncated bool) map[string][]string {
	if truncated {
		return nil
	}
	byPackage := make(map[string][]string)
	for line := range strings.SplitSeq(string(stdout), "\n") {
		if line == "" {
			continue
		}
		var event struct{ Action, Package, Test string }
		if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &event) != nil || event.Action == "" {
			return nil
		}
		if event.Package == "" {
			continue // Build events use ImportPath instead of Package.
		}
		names, started := byPackage[event.Package]
		switch {
		case event.Action == "start" && event.Test == "" && !started:
			byPackage[event.Package] = nil
		case event.Action == "fail" && event.Test != "" && started:
			byPackage[event.Package] = append(names, event.Test)
		}
	}
	if len(byPackage) == 0 {
		return nil
	}
	return byPackage
}

func leafTestFailures(argv []string, pkg string, names []string) []FailureItem {
	slices.Sort(names)
	var items []FailureItem
	for _, name := range names {
		prefix := name + "/"
		if i, _ := slices.BinarySearch(names, prefix); i < len(names) && strings.HasPrefix(names[i], prefix) {
			continue
		}
		items = append(items, FailureItem{Kind: FailureGoTest, Argv: argv, Package: pkg, Test: name,
			Key: failureKey(FailureGoTest, nil, pkg, name)})
	}
	return items
}

func normalizeFailureTime(text string, goTest bool) string {
	if goTest {
		text = goPackageTime.ReplaceAllString(text, "${1}${4}")
	}
	// Pytest centers its summary, so the padding also depends on the time's width.
	text = pytestTime.ReplaceAllString(text, "${1}${2}${3}")
	return uicheckTime.ReplaceAllString(normalizePytestDurations(text), "${1}${2}")
}

func normalizePytestDurations(text string) string {
	if !pytestDurations.MatchString(text) {
		return text
	}
	var out strings.Builder
	inTable := false
	for line := range strings.SplitAfterSeq(text, "\n") {
		row := strings.TrimSuffix(line, "\n")
		if inTable && pytestDuration.MatchString(row) {
			out.WriteString(pytestDuration.ReplaceAllString(row, "${1}${2}"))
			out.WriteString(line[len(row):])
			continue
		}
		inTable = pytestDurations.MatchString(row)
		out.WriteString(line)
	}
	return out.String()
}
