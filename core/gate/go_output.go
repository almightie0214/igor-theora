package gate

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	FailureBasePassed = "base_passed"
	FailureGoTest     = "go_test"
	FailureGoPackage  = "go_package"
	FailureJUnit      = "junit"
	FailureTest       = "test"
	FailureCommand    = "command"
)

// FailureItem carries display fields and a byte-safe identity for storage.
// Compare LoopKey (when present) or Key for loop detection, and TestKey for retro aggregation.
type FailureItem struct {
	Kind     string   `json:"kind"`
	Key      string   `json:"key"`
	LoopKey  string   `json:"loop_key,omitempty"` // Normalized case/package + failure excerpt identity for loop detection.
	Argv     []string `json:"argv"`
	Package  string   `json:"package,omitempty"`
	File     string   `json:"file,omitempty"`
	Test     string   `json:"test,omitempty"`
	TestKey  string   `json:"test_key,omitempty"` // Reason-independent test/package identity for retro.
	ExitCode int      `json:"exit_code,omitempty"`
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

func definitionArgv(command CommandResult) []string {
	if len(command.DefinitionArgv) > 0 {
		return command.DefinitionArgv
	}
	return command.Argv
}

func commandFailures(command CommandResult) []FailureItem {
	defArgv := definitionArgv(command)
	switch {
	case command.Skipped != "", command.regression == regressionFailureAccepted:
		return nil
	case command.regression == regressionBasePassed:
		return []FailureItem{{Kind: FailureBasePassed, Argv: defArgv, Key: failureKey(FailureBasePassed, defArgv)}}
	case command.Stage == "test" || command.TestReport != nil:
		return structuredTestFailures(command, defArgv)
	case command.ExitCode == 0 && !command.executionFailed:
		return nil
	}
	if command.JUnit != nil {
		if items := junitFailureItems(defArgv, command.JUnit); len(items) > 0 {
			return items
		}
		if command.StdoutTruncated || command.StderrTruncated {
			return nil
		}
		return []FailureItem{commandFailureItem(command, defArgv)}
	}
	if command.StdoutTruncated || command.StderrTruncated {
		return nil
	}
	if items := goFailureItems(defArgv, string(command.Stdout), string(command.Stderr)); len(items) > 0 {
		return items
	}
	return []FailureItem{commandFailureItem(command, defArgv)}
}

func structuredTestFailures(command CommandResult, defArgv []string) []FailureItem {
	rep := command.TestReport
	if command.ExitCode == 0 && !command.executionFailed && (rep == nil || (len(rep.Failed) == 0 && !rep.PreTestError)) {
		return nil
	}
	if rep != nil && len(rep.Failed) > 0 {
		items := make([]FailureItem, 0, len(rep.Failed))
		for _, f := range rep.Failed {
			name := f.Test
			if name == "" {
				name = f.ID
			}
			items = append(items, testFailureItem(defArgv, rep.Runner, f.Package, f.File, name, f.Excerpt))
		}
		return items
	}
	if command.StdoutTruncated || command.StderrTruncated {
		return nil
	}
	if rep == nil || rep.Runner == "go" {
		if items := goPackageFailureItems(defArgv, string(command.Stdout), string(command.Stderr)); len(items) > 0 {
			return items
		}
	}
	return []FailureItem{commandFailureItem(command, defArgv)}
}

func commandFailureItem(command CommandResult, defArgv []string) FailureItem {
	stdout := normalizeFailureText(string(command.Stdout))
	stderr := normalizeFailureText(string(command.Stderr))
	key := failureKey(FailureCommand, defArgv, strconv.AppendInt(nil, int64(command.ExitCode), 10), []byte(stdout), []byte(stderr))
	return FailureItem{Kind: FailureCommand, Argv: defArgv, Key: key, ExitCode: command.ExitCode}
}

var (
	reANSI           = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	reEngineTempPath = regexp.MustCompile(`(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'` + "`" + `<>|()\[\]{},;:]*[/\\])?)?\.theora[/\\]tmp[/\\]run-\d+-[^\s"'` + "`" + `<>|()\[\]{},;:]*`)
	reUICheckPath    = regexp.MustCompile(`(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'` + "`" + `<>|()\[\]{},;:]*[/\\])?)?\.theora[/\\]evidence[/\\]uicheck[/\\][A-Za-z0-9_]+-\d+(?:[/\\][^\s"'` + "`" + `<>|()\[\]{},;:]*)?`)
	reRFC3339Time    = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}[Tt]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:[Zz]|[+-]\d{2}:\d{2})\b`)
	reClockTime      = regexp.MustCompile(`\b\d{2}:\d{2}:\d{2}(?:\.\d+)?\b`)
	reLoopbackPort   = regexp.MustCompile(`((?:\b(?:127\.0\.0\.1|localhost)|\[::1\])):\d+\b`)
	reElapsedTime    = regexp.MustCompile(`\b(?:\d+m\d+(?:\.\d+)?(?:ns|µs|μs|ms|s)|\d+(?:\.\d+)?(?:ns|µs|μs|ms|s|m))\b`)
)

// normalizeFailureText removes per-run volatile tokens (ANSI codes, paths, timestamps, ports, durations)
// from a failure excerpt before hashing its identity.
func normalizeFailureText(text string) string {
	text = reANSI.ReplaceAllString(text, "")
	text = reEngineTempPath.ReplaceAllString(text, "<tmp>")
	text = reUICheckPath.ReplaceAllString(text, "<uicheck>")
	text = reRFC3339Time.ReplaceAllString(text, "<time>")
	text = reClockTime.ReplaceAllString(text, "<time>")
	text = reLoopbackPort.ReplaceAllString(text, "${1}:<port>")
	text = reElapsedTime.ReplaceAllString(text, "<dur>")
	return text
}

func loopFailureKey(testKey, excerpt string) string {
	return failureKey("loop", nil, []byte(testKey), []byte(normalizeFailureText(excerpt)))
}

func testFailureItem(argv []string, runner, pkg, file, test, excerpt string) FailureItem {
	target := pkg
	if target == "" {
		target = file
	}
	testKey := failureKey(FailureTest, nil, []byte(runner), []byte(target), []byte(test))
	return FailureItem{
		Kind:    FailureTest,
		Argv:    argv,
		Package: pkg,
		File:    file,
		Test:    test,
		Key:     failureKey(FailureTest, argv, []byte(runner), []byte(target), []byte(test)),
		TestKey: testKey,
		LoopKey: loopFailureKey(testKey, excerpt),
	}
}

func failureKey(kind string, argv []string, fields ...[]byte) string {
	h := sha256.New()
	// Frame the original bytes before JSON can replace invalid UTF-8. Each
	// kind has a fixed number of fields after the length-prefixed argv words.
	write := func(value []byte) {
		var size [binary.MaxVarintLen64]byte
		h.Write(binary.AppendUvarint(size[:0], uint64(len(value))))
		h.Write(value)
	}
	write([]byte(kind))
	for _, arg := range argv {
		write([]byte(arg))
	}
	for _, field := range fields {
		write(field)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type goTestEntry struct {
	name  string
	lines []string
}

type goBuildBlock struct {
	pkg   string
	lines []string
}

type goFailureScan struct {
	byPackage    map[string][]string
	testExcerpts map[string]map[string][]string
	pkgMarkers   map[string]map[string]bool
	pkgExcerpts  map[string][]string
	buildBlocks  []goBuildBlock
}

func newGoFailureScan() *goFailureScan {
	return &goFailureScan{
		byPackage:    make(map[string][]string),
		testExcerpts: make(map[string]map[string][]string),
		pkgMarkers:   make(map[string]map[string]bool),
		pkgExcerpts:  make(map[string][]string),
	}
}

func (s *goFailureScan) recordPkg(pkg, marker string) {
	if s.pkgMarkers[pkg] == nil {
		s.pkgMarkers[pkg] = make(map[string]bool)
	}
	s.pkgMarkers[pkg][marker] = true
}

func (s *goFailureScan) flushStdoutPkg(pkg, marker string, pending []goTestEntry, pkgPending []string) {
	s.recordPkg(pkg, marker)
	if len(pending) > 0 {
		for _, entry := range pending {
			s.byPackage[pkg] = append(s.byPackage[pkg], entry.name)
			if len(entry.lines) == 0 {
				continue
			}
			if s.testExcerpts[pkg] == nil {
				s.testExcerpts[pkg] = make(map[string][]string)
			}
			s.testExcerpts[pkg][entry.name] = append(s.testExcerpts[pkg][entry.name], entry.lines...)
		}
		return
	}
	if len(pkgPending) > 0 {
		s.pkgExcerpts[pkg] = append(s.pkgExcerpts[pkg], pkgPending...)
	}
}

func (s *goFailureScan) scanStdout(stdout string) {
	var pending []goTestEntry
	var pkgPending []string
	runLines := make(map[string][]string)
	activeFail, activeRun, activeBuild := -1, "", -1
	for raw := range strings.SplitSeq(stdout, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if pkg, marker := failedPackageLine(line); pkg != "" {
			s.flushStdoutPkg(pkg, marker, pending, pkgPending)
			pending, pkgPending = pending[:0], pkgPending[:0]
			clear(runLines)
			activeFail, activeRun, activeBuild = -1, "", -1
			continue
		}
		if nonFailingPackageLine(line) {
			pkgPending = pkgPending[:0]
			clear(runLines)
			activeFail, activeRun, activeBuild = -1, "", -1
			continue
		}
		if name := failedTest(line); name != "" {
			pending = append(pending, goTestEntry{name: name, lines: runLines[name]})
			delete(runLines, name)
			pkgPending = pkgPending[:0]
			activeFail, activeRun, activeBuild = len(pending)-1, "", -1
			continue
		}
		if name := runTestHeader(line); name != "" {
			activeFail, activeRun, activeBuild = -1, name, -1
			continue
		}
		if isGoTestBoundary(line) {
			if strings.TrimSpace(line) != "FAIL" {
				pkgPending = pkgPending[:0]
			}
			activeFail, activeRun, activeBuild = -1, "", -1
			continue
		}
		if pkg := buildHeaderPackage(line); pkg != "" {
			s.buildBlocks = append(s.buildBlocks, goBuildBlock{pkg: pkg})
			pkgPending = pkgPending[:0]
			activeFail, activeRun, activeBuild = -1, "", len(s.buildBlocks)-1
			continue
		}
		s.appendStdoutLine(line, pending, &pkgPending, runLines, activeFail, activeRun, activeBuild)
	}
}

func (s *goFailureScan) appendStdoutLine(line string, pending []goTestEntry, pkgPending *[]string, runLines map[string][]string, activeFail int, activeRun string, activeBuild int) {
	switch {
	case activeFail >= 0:
		pending[activeFail].lines = append(pending[activeFail].lines, line)
	case activeRun != "":
		runLines[activeRun] = append(runLines[activeRun], line)
		if line != "" {
			*pkgPending = append(*pkgPending, line)
		}
	case activeBuild >= 0:
		s.buildBlocks[activeBuild].lines = append(s.buildBlocks[activeBuild].lines, line)
	case line != "":
		*pkgPending = append(*pkgPending, line)
	}
}

func (s *goFailureScan) scanStderr(stderr string) {
	var pkgPending []string
	activeBuild := -1
	for raw := range strings.SplitSeq(stderr, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if pkg, marker := failedPackageLine(line); pkg != "" {
			s.recordPkg(pkg, marker)
			if len(pkgPending) > 0 {
				s.pkgExcerpts[pkg] = append(s.pkgExcerpts[pkg], pkgPending...)
				pkgPending = pkgPending[:0]
			}
			activeBuild = -1
			continue
		}
		if nonFailingPackageLine(line) {
			pkgPending = pkgPending[:0]
			activeBuild = -1
			continue
		}
		if pkg := buildHeaderPackage(line); pkg != "" {
			s.buildBlocks = append(s.buildBlocks, goBuildBlock{pkg: pkg})
			pkgPending = pkgPending[:0]
			activeBuild = len(s.buildBlocks) - 1
			continue
		}
		if activeBuild >= 0 {
			s.buildBlocks[activeBuild].lines = append(s.buildBlocks[activeBuild].lines, line)
		} else if line != "" {
			pkgPending = append(pkgPending, line)
		}
	}
}

func (s *goFailureScan) packageExcerpt(pkg string) string {
	var lines []string
	for _, b := range s.buildBlocks {
		if b.pkg == pkg {
			lines = append(lines, b.lines...)
		}
	}
	lines = append(lines, s.pkgExcerpts[pkg]...)
	if len(lines) == 0 {
		for _, b := range s.buildBlocks {
			if s.pkgMarkers[b.pkg] == nil {
				lines = append(lines, "# "+b.pkg)
				lines = append(lines, b.lines...)
			}
		}
	}
	return formatFailureExcerpt(lines)
}

func formatFailureExcerpt(lines []string) string {
	var trimmed []string
	for _, line := range lines {
		if s := strings.TrimSpace(line); s != "" {
			trimmed = append(trimmed, s)
		}
	}
	return strings.Join(trimmed, "\n")
}

func runTestHeader(line string) string {
	trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
	for _, prefix := range []string{"=== RUN ", "=== CONT ", "=== NAME "} {
		if rest, ok := strings.CutPrefix(trimmed, prefix); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func isGoTestBoundary(line string) bool {
	trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
	return trimmed == "FAIL" ||
		strings.HasPrefix(trimmed, "--- PASS: ") ||
		strings.HasPrefix(trimmed, "--- SKIP: ") ||
		strings.HasPrefix(trimmed, "=== PAUSE ")
}

func nonFailingPackageLine(line string) bool {
	rest, ok := strings.CutPrefix(line, "ok")
	if !ok {
		if rest, ok = strings.CutPrefix(line, "?"); !ok {
			return false
		}
	}
	rest = strings.TrimLeft(rest, " ")
	rest, ok = strings.CutPrefix(rest, "\t")
	if !ok {
		return false
	}
	pkg := rest
	if end := strings.IndexAny(rest, " \t"); end >= 0 {
		pkg = rest[:end]
	}
	return pkg != ""
}

func buildHeaderPackage(line string) string {
	rest, ok := strings.CutPrefix(line, "# ")
	if !ok {
		return ""
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func goFailureItems(argv []string, stdout, stderr string) []FailureItem {
	scan := newGoFailureScan()
	scan.scanStdout(stdout)
	scan.scanStderr(stderr)
	var items []FailureItem
	for _, pkg := range slices.Sorted(maps.Keys(scan.pkgMarkers)) {
		if names := scan.byPackage[pkg]; len(names) > 0 {
			items = append(items, leafTestFailures(argv, pkg, names, scan.testExcerpts[pkg])...)
			continue
		}
		items = append(items, packageFailureItems(argv, pkg, scan)...)
	}
	return items
}

func goPackageFailureItems(argv []string, stdout, stderr string) []FailureItem {
	scan := newGoFailureScan()
	scan.scanStdout(stdout)
	scan.scanStderr(stderr)
	var items []FailureItem
	for _, pkg := range slices.Sorted(maps.Keys(scan.pkgMarkers)) {
		items = append(items, packageFailureItems(argv, pkg, scan)...)
	}
	return items
}

func packageFailureItems(argv []string, pkg string, scan *goFailureScan) []FailureItem {
	excerpt := scan.packageExcerpt(pkg)
	var items []FailureItem
	for _, marker := range slices.Sorted(maps.Keys(scan.pkgMarkers[pkg])) {
		testKey := failureKey(FailureGoPackage, nil, []byte(pkg), []byte(marker))
		items = append(items, FailureItem{
			Kind:    FailureGoPackage,
			Argv:    argv,
			Package: pkg,
			Test:    marker,
			Key:     failureKey(FailureGoPackage, argv, []byte(pkg), []byte(marker)),
			TestKey: testKey,
			LoopKey: loopFailureKey(testKey, excerpt),
		})
	}
	return items
}

func failedTest(line string) string {
	body, ok := strings.CutPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "--- FAIL: ")
	if !ok {
		return ""
	}
	if name, _, ok := strings.Cut(body, " ("); ok {
		return name
	}
	return ""
}

func failedPackageLine(line string) (string, string) {
	body, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "FAIL\t")
	if !ok {
		return "", ""
	}
	pkg, rest := body, ""
	if end := strings.IndexAny(body, " \t"); end >= 0 {
		pkg = body[:end]
		rest = strings.TrimSpace(body[end:])
	}
	if pkg == "" {
		return "", ""
	}
	marker := ""
	if strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") {
		marker = rest
	}
	return pkg, marker
}

func failedPackage(line string) string {
	pkg, _ := failedPackageLine(line)
	return pkg
}

// FailedGoPackages returns sorted unique Go import paths reported on FAIL\t lines,
// including packages that failed without --- FAIL: test lines. Truncated or skipped
// results return nil.
func FailedGoPackages(command CommandResult) []string {
	if command.Skipped != "" || command.StdoutTruncated || command.StderrTruncated {
		return nil
	}
	seen := make(map[string]bool)
	for _, stream := range [][]byte{command.Stdout, command.Stderr} {
		for line := range strings.SplitSeq(string(stream), "\n") {
			if pkg := failedPackage(line); pkg != "" {
				seen[pkg] = true
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(seen))
}

func leafTestFailures(argv []string, pkg string, names []string, excerpts map[string][]string) []FailureItem {
	slices.Sort(names)
	names = slices.Compact(names)
	var items []FailureItem
	for _, name := range names {
		prefix := name + "/"
		if i, _ := slices.BinarySearch(names, prefix); i < len(names) && strings.HasPrefix(names[i], prefix) {
			continue
		}
		testKey := failureKey(FailureGoTest, nil, []byte(pkg), []byte(name))
		items = append(items, FailureItem{
			Kind:    FailureGoTest,
			Argv:    argv,
			Package: pkg,
			Test:    name,
			Key:     failureKey(FailureGoTest, argv, []byte(pkg), []byte(name)),
			TestKey: testKey,
			LoopKey: loopFailureKey(testKey, formatFailureExcerpt(excerpts[name])),
		})
	}
	return items
}
