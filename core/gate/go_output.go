package gate

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	goTestFailure    = regexp.MustCompile(`^[ \t]*--- FAIL: ([^ \t\r\n]+)(?: \(` + elapsedNumber + `s\))?[ \t]*\r?$`)
	goTestTime       = regexp.MustCompile(`^(--- (PASS|FAIL|SKIP): ([^ \t\r\n]+) \()(` + elapsedNumber + `)s\)\r?$`)
	goTestRun        = regexp.MustCompile(`^=== RUN[ \t]+([^ \t\r\n]+)\r?$`)
	goPackageTime    = regexp.MustCompile(`(?m)^((ok|FAIL)[ \t]+([^ \t\r\n]+)[ \t]+)(` + elapsedNumber + `)(s(?:[ \t]*\[[^\r\n]*\]|[ \t]+coverage: [^\r\n]*)?[ \t]*\r?)$`)
	goPackageUntimed = regexp.MustCompile(`^(?:ok|FAIL|\?)[ \t]+[^ \t\r\n]+[ \t]+(?:\(cached\)|\[(?:no test files|build failed|setup failed)\])[ \t]*\r?$`)
)

func commandName(executable string) string {
	base := executable[strings.LastIndexAny(executable, `/\`)+1:]
	if strings.HasSuffix(strings.ToLower(base), ".exe") {
		return strings.ToLower(base[:len(base)-4])
	}
	return base
}

func goTestArgs(argv []string) ([]string, bool) {
	args := goCommandArgs(argv)
	if len(args) == 0 || args[0] != "test" {
		return nil, false
	}
	return args[1:], true
}

func goCommandArgs(argv []string) []string {
	if len(argv) < 2 || commandName(argv[0]) != "go" {
		return nil
	}
	index := 1
	if flag, _, joined := strings.Cut(argv[index], "="); flag == "-C" || flag == "--C" {
		index++
		if !joined {
			index++
		}
	}
	return argv[min(index, len(argv)):]
}

type goArgPosition uint8

const (
	beforePackages goArgPosition = iota
	inPackages
	afterPackages
	possibleTestFlagValue
)

// cmd/go keeps parsing flags after a custom test flag. That flag closes the
// package list, and only its unjoined form may have a following positional
// value. Other positional arguments past the package list end Go parsing.
func requestsGoJSON(args []string, enabled bool) bool {
	var position goArgPosition
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "--", "-args", "--args":
			return enabled
		}
		name, value, joined := goFlag(arg)
		if name == "" {
			if position == afterPackages {
				return enabled
			}
			position = positionalGoArg(position)
			continue
		}
		if position != beforePackages {
			position = afterPackages
		}
		switch goTestFlagArity(name) {
		case goJSONSwitch:
			enabled = goJSONFlag(value, joined)
		case goValue:
			if !joined && len(args) > 0 {
				args = args[1:]
			}
		case goUnknown:
			position = afterPackages
			if !joined {
				position = possibleTestFlagValue
			}
		}
	}
	return enabled
}

func positionalGoArg(position goArgPosition) goArgPosition {
	if position == possibleTestFlagValue {
		return afterPackages
	}
	return inPackages
}

type goFlagArity uint8

const (
	goUnknown goFlagArity = iota
	goSwitch
	goValue
	goJSONSwitch
)

// Arity follows cmd/go's test flags (and their test.* aliases) and the
// build flags accepted by go test.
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
	flag, ok := strings.CutPrefix(arg, "-")
	flag = strings.TrimPrefix(flag, "-")
	if !ok || strings.HasPrefix(flag, "-") {
		return "", "", false
	}
	return strings.Cut(flag, "=")
}

func goJSONFlag(value string, joined bool) bool {
	on, _ := strconv.ParseBool(value)
	return !joined || on
}

func goJSONEnvironment(env []string) bool {
	for _, entry := range env {
		if flags, ok := strings.CutPrefix(entry, "GOFLAGS="); ok {
			return goJSONFlags(flags)
		}
	}
	return false
}

// GOFLAGS is a list of complete flags. cmd/go allows quotes around a whole
// token, not shell-style concatenation or unescaping within tokens.
func goJSONFlags(flags string) bool {
	enabled := false
	for {
		flags = strings.TrimLeft(flags, " \t\r\n")
		if flags == "" {
			return enabled
		}
		var token string
		if flags[0] == '\'' || flags[0] == '"' {
			var ok bool
			token, flags, ok = strings.Cut(flags[1:], flags[:1])
			if !ok {
				return false
			}
		} else {
			end := strings.IndexAny(flags, " \t\r\n")
			if end < 0 {
				end = len(flags)
			}
			token, flags = flags[:end], flags[end:]
		}
		name, value, joined := goFlag(token)
		if name == "json" {
			enabled = goJSONFlag(value, joined)
		}
	}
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
	if !command.StdoutTruncated || command.goJSON || requestsGoJSON(args, false) {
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
	ended := false
	// The package footer names the block, but the test binary can already
	// have finished its report: TestMain may print more before cmd/go exits.
	for line := range strings.SplitSeq(text, "\n") {
		if footer := goPackageTime.FindStringSubmatch(line); footer != nil {
			if footer[2] == "FAIL" && len(names) > 0 {
				pkg := footer[3]
				byPackage[pkg] = append(byPackage[pkg], names...)
			}
			names, ended = names[:0], false
		} else if goPackageUntimed.MatchString(line) {
			names, ended = names[:0], false
		} else if goTestBinaryEnded(line) {
			ended = true
		} else if !ended {
			if match := goTestFailure.FindStringSubmatch(line); match != nil {
				names = append(names, match[1])
			}
		}
	}
}

func goTestBinaryEnded(line string) bool {
	line = strings.TrimSuffix(line, "\r")
	return line == "PASS" || line == "FAIL"
}

// In verbose plain output, the harness announces a run before its result.
// Keep the last matching result for that execution, not test-shaped logs
// printed while it ran. A new run of the same name or the end of the test
// binary's report closes it, before TestMain's cleanup diagnostics.
func normalizeGoTextTime(text string) string {
	lines := strings.SplitAfter(text, "\n")
	started := make(map[string]goTextTiming)
	ended := false
	for i, raw := range lines {
		line := strings.TrimSuffix(raw, "\n")
		if footer := goPackageTime.FindStringSubmatchIndex(line); footer != nil {
			lines[i] = raw[:footer[8]] + raw[footer[9]:]
			finishGoTextTimings(lines, started)
			ended = false
		} else if goPackageUntimed.MatchString(line) {
			finishGoTextTimings(lines, started)
			ended = false
		} else if goTestBinaryEnded(line) {
			finishGoTextTimings(lines, started)
			ended = true
		} else if !ended {
			recordGoTextTiming(lines, started, line, i)
		}
	}
	return strings.Join(lines, "")
}

type goTextTiming struct{ line, indent, start, stop int }

func (v goTextTiming) strip(lines []string) {
	if v.stop > 0 {
		raw := lines[v.line]
		lines[v.line] = raw[:v.start] + raw[v.stop:]
	}
}

func recordGoTextTiming(lines []string, started map[string]goTextTiming, line string, i int) {
	if run := goTestRun.FindStringSubmatch(line); run != nil {
		started[run[1]].strip(lines)
		started[run[1]] = goTextTiming{}
		return
	}
	withoutIndent := strings.TrimLeft(line, " \t")
	if result := goTestTime.FindStringSubmatchIndex(withoutIndent); result != nil {
		name := withoutIndent[result[6]:result[7]]
		previous, ok := started[name]
		indent := len(line) - len(withoutIndent)
		// Buffered diagnostics are more deeply indented than the result.
		if ok && (previous.stop == 0 || indent <= previous.indent) {
			started[name] = goTextTiming{i, indent, indent + result[8], indent + result[9]}
		}
	}
}

func finishGoTextTimings(lines []string, started map[string]goTextTiming) {
	for _, timing := range started {
		timing.strip(lines)
	}
	clear(started)
}

type goTestEvent struct {
	Action, Package, Test, Output string
	Elapsed                       *float64
}

type goTestPackages struct {
	started, failed map[string][]string
	sawStart        bool
}

// Callers require independent evidence of JSON mode for a clipped stream;
// its missing tail cannot otherwise distinguish it from plain diagnostics.
func goJSONFailures(stdout string) (map[string][]string, map[int]goJSONFooter) {
	packages := goTestPackages{started: make(map[string][]string), failed: make(map[string][]string)}
	footers := goJSONFooters{pending: make(map[[2]string][]goJSONFooter), complete: make(map[int]goJSONFooter)}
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
	pending  map[[2]string][]goJSONFooter
	complete map[int]goJSONFooter
}

// A timing line must match the terminal event for the same package or test.
// A package footer is last. For a test, testing emits an unindented header
// before buffered logs; the terminal event repeats the header's elapsed value.
func (f goJSONFooters) record(event goTestEvent, lineNo int) {
	if event.Package == "" {
		return
	}
	key := [2]string{event.Package, event.Test}
	previous := f.pending[key]
	if event.Action == "output" {
		if event.Test == "" {
			previous = previous[:0]
		}
		if footer := goOutputFooter(event, lineNo); footer.status != "" {
			previous = append(previous, footer)
		}
		f.pending[key] = previous
		return
	}
	delete(f.pending, key)
	for _, footer := range slices.Backward(previous) {
		if footer.matches(event) {
			f.complete[footer.line] = footer
			return
		}
	}
}

func (f goJSONFooter) matches(event goTestEvent) bool {
	if f.status != event.Action {
		return false
	}
	if event.Test == "" {
		return true
	}
	elapsed, err := strconv.ParseFloat(f.digits, 64)
	return event.Elapsed != nil && err == nil && elapsed == *event.Elapsed
}

func goOutputFooter(event goTestEvent, line int) goJSONFooter {
	pattern, name := goPackageTime, event.Package
	if event.Test != "" {
		pattern, name = goTestTime, event.Test
	}
	lineText := strings.TrimSuffix(event.Output, "\n")
	match := pattern.FindStringSubmatch(lineText)
	if match == nil || match[0] != lineText || match[3] != name {
		return goJSONFooter{}
	}
	status := strings.ToLower(match[2])
	if status == "ok" {
		status = "pass"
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
