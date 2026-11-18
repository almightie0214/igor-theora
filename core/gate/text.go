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
	"strconv"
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
	} else {
		stdout = normalizeFailureTime(stdout, goTest, true)
	}
	key := failureKey(FailureCommand, command.Argv, stdout, normalizeFailureTime(string(command.Stderr), goTest, false))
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
	goPackageTime    = regexp.MustCompile(`(?m)^((ok|FAIL)[ \t]+([^ \t\r\n]+)[ \t]+)(` + elapsedNumber + `)(s(?:[ \t]*\[[^\r\n]*\]|[ \t]+coverage: [^\r\n]*)?[ \t]*\r?)$`)
	goPackageUntimed = regexp.MustCompile(`^(?:ok|FAIL|\?)[ \t]+[^ \t\r\n]+[ \t]+(?:\(cached\)|\[(?:no test files|build failed|setup failed)\])[ \t]*\r?$`)
	pytestTime       = regexp.MustCompile(`(?m)^[= \t]*((?:[0-9]+ (?:failed|passed|skipped|deselected|xfailed|xpassed|warnings?|errors?)(?:, )?)+ in )` + elapsedNumber + `(s)(?: \([0-9]+:[0-9]{2}:[0-9]{2}\))?[= \t]*(\r?(?:\n[ \t\r\n]*)?)\z`)
	pytestDurations  = regexp.MustCompile(`(?m)^[= \t]*slowest (?:[0-9]+ )?durations[= \t]*\r?$`)
	pytestDuration   = regexp.MustCompile(`^([ \t]*)` + elapsedNumber + `(s[ \t]+(?:setup|call|teardown)[ \t]+\S[^\n]*)$`)
	uicheckTime      = regexp.MustCompile(`(?m)^(uicheck: [0-9]+ screens, [0-9]+ questions, )` + elapsedNumber + `(s, [0-9]+ tokens[ \t]*\r?)$`)
)

func goTestArgs(argv []string) ([]string, bool) {
	if len(argv) < 2 {
		return nil, false
	}
	name := argv[0][strings.LastIndexAny(argv[0], `/\`)+1:]
	if name != "go" && !strings.EqualFold(name, "go.exe") {
		return nil, false
	}
	index := 1
	if flag, _, joined := strings.Cut(argv[index], "="); flag == "-C" || flag == "--C" {
		index++
		if !joined {
			index++
		}
	}
	if index >= len(argv) || argv[index] != "test" {
		return nil, false
	}
	return argv[index+1:], true
}

// Only use argv as proof of JSON when -json is a Go flag, not a value or
// an argument forwarded to the test binary. Stop inferring at unknown flags.
func requestsGoJSON(args []string) bool {
	var enabled, packages, afterPackages bool
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			if afterPackages {
				break // Go forwards the second group of positional arguments.
			}
			packages = true
			continue
		}
		afterPackages = packages
		if arg == "--" || arg == "-args" || arg == "--args" {
			break
		}
		name, value, joined := goFlag(arg)
		arity := goTestFlagArity(name)
		switch arity {
		case goJSONSwitch:
			enabled = !joined || goBool(value)
		case goSwitch, goValue:
			if arity == goValue && !joined && len(args) > 0 {
				args = args[1:]
			}
		default:
			// A previously parsed -json remains proof only if no later token could turn it off.
			return enabled && !slices.ContainsFunc(args, disablesGoJSON)
		}
	}
	return enabled
}

type goFlagArity uint8

const (
	goUnknown goFlagArity = iota
	goSwitch
	goValue
	goJSONSwitch
)

// Arity follows cmd/go's test flags (and their test.* aliases) and the
// build flags accepted by go test. Unknown flags may be forwarded to the
// test binary, so they cannot establish a later -json as a Go option.
func goTestFlagArity(name string) goFlagArity {
	switch strings.TrimPrefix(name, "test.") {
	case "artifacts", "benchmem", "failfast", "fullpath", "short", "v":
		return goSwitch
	case "bench", "benchtime", "blockprofile", "blockprofilerate", "count", "coverprofile", "cpu", "cpuprofile", "fuzz", "fuzzminimizetime", "fuzztime", "list", "memprofile", "memprofilerate", "mutexprofile", "mutexprofilefraction", "outputdir", "parallel", "run", "shuffle", "skip", "timeout", "trace":
		return goValue
	}
	switch name {
	case "json":
		return goJSONSwitch
	case "a", "asan", "buildvcs", "c", "cover", "linkshared", "modcacherw", "msan", "n", "race", "trimpath", "work", "x":
		return goSwitch
	case "C", "asmflags", "buildmode", "compiler", "covermode", "coverpkg", "debug-actiongraph", "debug-runtime-trace", "debug-trace", "exec", "gccgoflags", "gcflags", "installsuffix", "ldflags", "mod", "modfile", "o", "overlay", "p", "pgo", "pkgdir", "tags", "toolexec", "vet":
		return goValue
	default:
		return goUnknown
	}
}

func goFlag(arg string) (name, value string, joined bool) {
	return strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
}

func goBool(value string) bool {
	enabled, _ := strconv.ParseBool(value)
	return enabled
}

func disablesGoJSON(arg string) bool {
	name, value, joined := goFlag(arg)
	return name == "json" && joined && !goBool(value)
}

func completeOutput(data []byte, truncated bool) string {
	text := string(data)
	if truncated {
		return text[:strings.LastIndexByte(text, '\n')+1]
	}
	return text
}

func goFailureItems(command CommandResult, args []string) ([]FailureItem, map[int]goJSONFooter) {
	stdout := completeOutput(command.Stdout, command.StdoutTruncated)
	var byPackage map[string][]string
	var footers map[int]goJSONFooter
	if !command.StdoutTruncated || requestsGoJSON(args) {
		byPackage, footers = goJSONFailures(stdout)
	}
	if byPackage == nil {
		byPackage = make(map[string][]string)
		collectGoTextFailures(byPackage, stdout)
		collectGoTextFailures(byPackage, completeOutput(command.Stderr, command.StderrTruncated))
	}
	var items []FailureItem
	for _, pkg := range slices.Sorted(maps.Keys(byPackage)) {
		items = append(items, leafTestFailures(command.Argv, pkg, byPackage[pkg])...)
	}
	return items, footers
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

type goTestEvent struct{ Action, Package, Test, Output string }

type goTestPackages struct {
	started, failed map[string][]string
	sawStart        bool
}

// A complete event stream may come from GOFLAGS. A clipped stream needs
// independent format evidence from argv before its records can be trusted.
func goJSONFailures(stdout string) (map[string][]string, map[int]goJSONFooter) {
	packages := goTestPackages{started: make(map[string][]string), failed: make(map[string][]string)}
	footers := goJSONFooters{pending: make(map[string]goJSONFooter), complete: make(map[int]goJSONFooter)}
	lineNo := 0
	for line := range strings.SplitSeq(stdout, "\n") {
		lineNo++
		if line == "" {
			continue
		}
		var event goTestEvent
		if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &event) != nil || event.Action == "" {
			return nil, nil
		}
		packages.record(event)
		footers.record(event, lineNo)
	}
	if !packages.sawStart {
		return nil, nil
	}
	return packages.failed, footers.complete
}

// A package is comparable only after its terminal fail; a clipped package
// can still have an unreported failing descendant.
func (p *goTestPackages) record(event goTestEvent) {
	pkg := event.Package
	if pkg == "" {
		return // Build events use ImportPath instead of Package.
	}
	if event.Action == "start" && event.Test == "" {
		p.sawStart = true
		p.started[pkg] = nil
		return
	}
	names, inProgress := p.started[pkg]
	if !inProgress {
		return
	}
	if event.Test != "" {
		if event.Action == "fail" {
			p.started[pkg] = append(names, event.Test)
		}
		return
	}
	switch event.Action {
	case "fail":
		p.failed[pkg] = append(p.failed[pkg], names...)
		delete(p.started, pkg)
	case "pass", "skip":
		delete(p.started, pkg)
	}
}

func normalizeGoJSONTime(text string, footers map[int]goJSONFooter) string {
	var out strings.Builder
	lineNo := 0
	for line := range strings.SplitAfterSeq(text, "\n") {
		lineNo++
		out.WriteString(normalizeGoEventTime(line, footers[lineNo]))
	}
	return out.String()
}

type goJSONFooter struct {
	line                   int
	status, prefix, digits string
}

type goJSONFooters struct {
	pending  map[string]goJSONFooter
	complete map[int]goJSONFooter
}

// Test output is diagnostic except for the package timing footer immediately
// preceding that package's terminal event. Other packages may interleave.
func (f goJSONFooters) record(event goTestEvent, lineNo int) {
	if event.Package == "" {
		return
	}
	previous := f.pending[event.Package]
	delete(f.pending, event.Package)
	if event.Test != "" {
		return
	}
	if previous.status != "" && previous.status == event.Action {
		f.complete[previous.line] = previous
	}
	if footer := goOutputFooter(event, lineNo); footer.status != "" {
		f.pending[event.Package] = footer
	}
}

func goOutputFooter(event goTestEvent, line int) goJSONFooter {
	if event.Action != "output" {
		return goJSONFooter{}
	}
	lineText := strings.TrimSuffix(event.Output, "\n")
	match := goPackageTime.FindStringSubmatch(lineText)
	if match == nil || match[0] != lineText || match[3] != event.Package {
		return goJSONFooter{}
	}
	status := "pass"
	if match[2] == "FAIL" {
		status = "fail"
	}
	return goJSONFooter{line: line, status: status, prefix: match[1], digits: match[4]}
}

// Locate timing values in the original bytes instead of marshaling the
// event again: non-timing values and string escapes are part of identity.
func normalizeGoEventTime(line string, footer goJSONFooter) string {
	decoder := json.NewDecoder(strings.NewReader(line))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return line
	}
	var out strings.Builder
	last := 0
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return line
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return line
		}
		replacement, changed := goEventTimingValue(key, string(raw), footer)
		if !changed {
			continue
		}
		end := int(decoder.InputOffset())
		out.WriteString(line[last : end-len(raw)])
		out.WriteString(replacement)
		last = end
	}
	if last == 0 {
		return line
	}
	out.WriteString(line[last:])
	return out.String()
}

func goEventTimingValue(key json.Token, raw string, footer goJSONFooter) (string, bool) {
	switch key {
	case "Time":
		return `""`, true
	case "Elapsed":
		return "0", true
	case "Output":
		if footer.status != "" {
			encoded, _ := json.Marshal(footer.prefix)
			prefix := string(encoded[:len(encoded)-1])
			if suffix, ok := strings.CutPrefix(raw, prefix+footer.digits); ok {
				return prefix + "0" + suffix, true
			}
		}
	}
	return raw, false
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

func normalizeFailureTime(text string, goTest, stdout bool) string {
	if goTest {
		text = goPackageTime.ReplaceAllString(text, "${1}${5}")
	}
	if stdout {
		// Pytest's terminal report is on stdout; stderr may be uncaptured
		// test diagnostics, even if its last line looks like a summary.
		text = pytestTime.ReplaceAllString(text, "${1}${2}${3}")
		text = normalizePytestDurations(text)
	}
	return uicheckTime.ReplaceAllString(text, "${1}${2}")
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
