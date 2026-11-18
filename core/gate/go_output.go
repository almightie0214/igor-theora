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
	goTestTime       = regexp.MustCompile(`^(--- (PASS|FAIL|SKIP): ([^ \t\r\n]+))(?: \((` + elapsedNumber + `)s\))?[ \t]*\r?$`)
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

func goFailureItems(command CommandResult, args []string) ([]FailureItem, string) {
	stdout := completeOutput(command.Stdout, command.StdoutTruncated)
	byPackage := make(map[string][]string)
	normalize := !command.StdoutTruncated && !command.StderrTruncated
	if !command.StdoutTruncated || command.goJSON || requestsGoJSON(args, false) {
		if tests, footers := goJSONFailures(stdout); tests != nil {
			return goItemsAndJSON(command.Argv, tests, stdout, footers, normalize)
		}
	}
	stdout = goPlainReport(byPackage, stdout, normalize)
	goPlainReport(byPackage, completeOutput(command.Stderr, command.StderrTruncated), false)
	return goItemsByPackage(command.Argv, byPackage), stdout
}

func goItemsAndJSON(argv []string, tests map[string][]string, stdout string, footers map[int]goJSONFooter, normalize bool) ([]FailureItem, string) {
	items := goItemsByPackage(argv, tests)
	if len(items) == 0 && normalize {
		stdout = normalizeGoJSONTime(stdout, footers)
	}
	return items, stdout
}

func goItemsByPackage(argv []string, byPackage map[string][]string) []FailureItem {
	var items []FailureItem
	for _, pkg := range slices.Sorted(maps.Keys(byPackage)) {
		items = append(items, leafTestFailures(argv, pkg, byPackage[pkg])...)
	}
	return items
}

func goPlainReport(byPackage map[string][]string, text string, normalize bool) string {
	lines := strings.Split(text, "\n")
	start := 0
	for i, line := range lines {
		if footer := goPackageTime.FindStringSubmatchIndex(line); footer != nil {
			results := goPlainResults(lines[start:i])
			if line[footer[4]:footer[5]] == "FAIL" {
				pkg := line[footer[6]:footer[7]]
				byPackage[pkg] = append(byPackage[pkg], goPlainFailed(results)...)
			}
			if normalize {
				stripGoPlainTimings(lines[start:i], results)
				lines[i] = line[:footer[8]] + line[footer[9]:]
			}
			start = i + 1
		} else if goPackageUntimed.MatchString(line) {
			start = i + 1
		}
	}
	if normalize {
		return strings.Join(lines, "\n")
	}
	return text
}

type goPlainResult struct {
	name, status              string
	line, indent, start, stop int
}

func plainGoResult(line string, i int) goPlainResult {
	body := strings.TrimLeft(line, " \t")
	m := goTestTime.FindStringSubmatchIndex(body)
	if m == nil {
		return goPlainResult{}
	}
	indent := len(line) - len(body)
	result := goPlainResult{name: body[m[6]:m[7]], status: body[m[4]:m[5]], line: i, indent: indent}
	if m[8] >= 0 {
		result.start, result.stop = indent+m[8], indent+m[9]
	}
	return result
}

func goPlainFailed(results []goPlainResult) []string {
	var names []string
	for _, result := range results {
		if result.status == "FAIL" {
			names = append(names, result.name)
		}
	}
	return names
}

func stripGoPlainTimings(lines []string, results []goPlainResult) {
	for _, result := range results {
		if result.stop > 0 {
			line := lines[result.line]
			lines[result.line] = line[:result.start] + line[result.stop:]
		}
	}
}

// A bare status before all announced runs have reported is test output, not
// the end of the binary's report. Confirm it within a complete package block.
func goPlainResults(lines []string) []goPlainResult {
	runs := goVerboseRuns{active: make(map[string]goPlainRun)}
	lastStatus := len(lines)
	for i, line := range lines {
		if run := goTestRun.FindStringSubmatch(line); run != nil {
			runs.start(run[1])
		} else if status := strings.TrimSuffix(line, "\r"); status == "PASS" || status == "FAIL" {
			lastStatus = i
			if runs.complete(status) {
				return runs.results()
			}
		} else if len(runs.active) > 0 {
			runs.report(plainGoResult(line, i))
		}
	}
	if len(runs.active) > 0 {
		return runs.results()
	}
	return goQuietResults(lines[:lastStatus])
}

type goPlainRun struct {
	indent int
	result goPlainResult
}

type goVerboseRuns struct {
	active          map[string]goPlainRun
	previous        []goPlainResult
	pending, failed int
}

func (r *goVerboseRuns) start(name string) {
	prior, restarting := r.active[name]
	if prior.result.status != "" {
		r.previous = append(r.previous, prior.result)
	}
	if !restarting || prior.result.status != "" {
		r.pending++
	}
	r.active[name] = goPlainRun{indent: goRunIndent(name, r.active)}
}

func goRunIndent(name string, runs map[string]goPlainRun) int {
	for i := strings.LastIndexByte(name, '/'); i >= 0; i = strings.LastIndexByte(name, '/') {
		name = name[:i]
		if parent, ok := runs[name]; ok {
			return parent.indent + 4
		}
	}
	return 0
}

func (r *goVerboseRuns) report(result goPlainResult) {
	run, ok := r.active[result.name]
	if !ok || result.indent != run.indent {
		return
	}
	if run.result.status == "" {
		r.pending--
	} else if run.result.status == "FAIL" {
		r.failed--
	}
	if result.status == "FAIL" {
		r.failed++
	}
	run.result = result
	r.active[result.name] = run
}

func (r *goVerboseRuns) complete(status string) bool {
	return len(r.active) > 0 && r.pending == 0 && (status == "FAIL" || r.failed == 0)
}

func (r *goVerboseRuns) results() []goPlainResult {
	results := r.previous
	for _, run := range r.active {
		if run.result.status != "" {
			results = append(results, run.result)
		}
	}
	return results
}

// Quiet reports omit run announcements. A nested outcome must belong to
// the preceding result tree at exactly the harness's next indentation level.
func goQuietResults(lines []string) []goPlainResult {
	var results, parents []goPlainResult
	for i, line := range lines {
		result := plainGoResult(line, i)
		if result.name == "" || result.indent%4 != 0 {
			continue
		}
		depth := result.indent / 4
		if depth > len(parents) || !goResultParent(result.name, parents[:depth]) {
			continue
		}
		parents = append(parents[:depth], result)
		results = append(results, result)
	}
	return results
}

func goResultParent(name string, parents []goPlainResult) bool {
	if len(parents) == 0 {
		return !strings.Contains(name, "/")
	}
	return strings.HasPrefix(name, parents[len(parents)-1].name+"/")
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
	if match == nil || match[0] != lineText || match[3] != name || match[4] == "" {
		return goJSONFooter{}
	}
	status := strings.ToLower(match[2])
	if status == "ok" {
		status = "pass"
	}
	prefix := match[1]
	if event.Test != "" {
		prefix += " ("
	}
	return goJSONFooter{line: line, status: status, prefix: prefix, digits: match[4]}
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
