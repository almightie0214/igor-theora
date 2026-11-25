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
	FailureCommand    = "command"
)

// FailureItem carries display fields and a byte-safe identity for storage.
// Compare TestKey (when present) or Key, not the display fields.
type FailureItem struct {
	Kind     string   `json:"kind"`
	Key      string   `json:"key"`
	Argv     []string `json:"argv"`
	Package  string   `json:"package,omitempty"`
	File     string   `json:"file,omitempty"`
	Test     string   `json:"test,omitempty"`
	TestKey  string   `json:"test_key,omitempty"` // Stable test/package identity for loop detection and retro.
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

func commandFailureItem(command CommandResult, defArgv []string) FailureItem {
	stdout := normalizeFailureText(string(command.Stdout))
	stderr := normalizeFailureText(string(command.Stderr))
	key := failureKey(FailureCommand, defArgv, strconv.AppendInt(nil, int64(command.ExitCode), 10), []byte(stdout), []byte(stderr))
	return FailureItem{Kind: FailureCommand, Argv: defArgv, Key: key, ExitCode: command.ExitCode}
}

var (
	reEngineTempPath = regexp.MustCompile(`(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'` + "`" + `<>|()\[\]{},;:]*[/\\])?)?\.theora[/\\]tmp[/\\]run-\d+-[^\s"'` + "`" + `<>|()\[\]{},;:]*`)
	reUICheckPath    = regexp.MustCompile(`(?:(?:[A-Za-z]:)?[/\\](?:[^\s"'` + "`" + `<>|()\[\]{},;:]*[/\\])?)?\.theora[/\\]evidence[/\\]uicheck[/\\][A-Za-z0-9_]+-\d+(?:[/\\][^\s"'` + "`" + `<>|()\[\]{},;:]*)?`)
	reRFC3339Time    = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}[Tt]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:[Zz]|[+-]\d{2}:\d{2})\b`)
	reClockTime      = regexp.MustCompile(`\b\d{2}:\d{2}:\d{2}(?:\.\d+)?\b`)
	reLoopbackPort   = regexp.MustCompile(`((?:\b(?:127\.0\.0\.1|localhost)|\[::1\])):\d+\b`)
	reElapsedTime    = regexp.MustCompile(`\b(?:\d+m\d+(?:\.\d+)?(?:ns|µs|μs|ms|s)|\d+(?:\.\d+)?(?:ns|µs|μs|ms|s|m))\b`)
)

// normalizeFailureText removes per-run volatile tokens (paths, timestamps, ports, durations)
// from a command failure excerpt before hashing its identity.
func normalizeFailureText(text string) string {
	text = reEngineTempPath.ReplaceAllString(text, "<tmp>")
	text = reUICheckPath.ReplaceAllString(text, "<uicheck>")
	text = reRFC3339Time.ReplaceAllString(text, "<time>")
	text = reClockTime.ReplaceAllString(text, "<time>")
	text = reLoopbackPort.ReplaceAllString(text, "${1}:<port>")
	text = reElapsedTime.ReplaceAllString(text, "<dur>")
	return text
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

func goFailureItems(argv []string, stdout, stderr string) []FailureItem {
	var pending []string
	byPackage := make(map[string][]string)
	pkgMarkers := make(map[string]map[string]bool)
	recordPkg := func(pkg, marker string) {
		if pkgMarkers[pkg] == nil {
			pkgMarkers[pkg] = make(map[string]bool)
		}
		pkgMarkers[pkg][marker] = true
	}
	for line := range strings.SplitSeq(stdout, "\n") {
		if pkg, marker := failedPackageLine(line); pkg != "" {
			recordPkg(pkg, marker)
			if len(pending) > 0 {
				byPackage[pkg] = append(byPackage[pkg], pending...)
				pending = pending[:0]
			}
		} else if name := failedTest(line); name != "" {
			pending = append(pending, name)
		}
	}
	for line := range strings.SplitSeq(stderr, "\n") {
		if pkg, marker := failedPackageLine(line); pkg != "" {
			recordPkg(pkg, marker)
		}
	}
	var items []FailureItem
	for _, pkg := range slices.Sorted(maps.Keys(pkgMarkers)) {
		if names := byPackage[pkg]; len(names) > 0 {
			items = append(items, leafTestFailures(argv, pkg, names)...)
			continue
		}
		for _, marker := range slices.Sorted(maps.Keys(pkgMarkers[pkg])) {
			items = append(items, FailureItem{
				Kind:    FailureGoPackage,
				Argv:    argv,
				Package: pkg,
				Test:    marker,
				Key:     failureKey(FailureGoPackage, argv, []byte(pkg), []byte(marker)),
				TestKey: failureKey(FailureGoPackage, nil, []byte(pkg), []byte(marker)),
			})
		}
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

func leafTestFailures(argv []string, pkg string, names []string) []FailureItem {
	slices.Sort(names)
	names = slices.Compact(names)
	var items []FailureItem
	for _, name := range names {
		prefix := name + "/"
		if i, _ := slices.BinarySearch(names, prefix); i < len(names) && strings.HasPrefix(names[i], prefix) {
			continue
		}
		items = append(items, FailureItem{Kind: FailureGoTest, Argv: argv, Package: pkg, Test: name,
			Key:     failureKey(FailureGoTest, argv, []byte(pkg), []byte(name)),
			TestKey: failureKey(FailureGoTest, nil, []byte(pkg), []byte(name))})
	}
	return items
}
