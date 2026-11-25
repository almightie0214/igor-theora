package gate

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	FailureBasePassed = "base_passed"
	FailureGoTest     = "go_test"
	FailureJUnit      = "junit"
	FailureCommand    = "command"
)

// FailureItem carries display fields and a byte-safe identity for storage.
// Compare Key, not the display fields.
type FailureItem struct {
	Kind     string   `json:"kind"`
	Key      string   `json:"key"`
	Argv     []string `json:"argv"`
	Package  string   `json:"package,omitempty"`
	File     string   `json:"file,omitempty"`
	Test     string   `json:"test,omitempty"`
	TestKey  string   `json:"test_key,omitempty"` // Raw package/test identity, independent of argv.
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

func commandFailures(command CommandResult) []FailureItem {
	switch {
	case command.Skipped != "", command.regression == regressionFailureAccepted:
		return nil
	case command.regression == regressionBasePassed:
		return []FailureItem{{Kind: FailureBasePassed, Argv: command.Argv, Key: failureKey(FailureBasePassed, command.Argv)}}
	case command.ExitCode == 0 && !command.executionFailed, command.StdoutTruncated || command.StderrTruncated:
		return nil
	}
	if items := goFailureItems(command.Argv, string(command.Stdout)); len(items) > 0 {
		return items
	}
	key := failureKey(FailureCommand, command.Argv, strconv.AppendInt(nil, int64(command.ExitCode), 10), command.Stdout, command.Stderr)
	return []FailureItem{{Kind: FailureCommand, Argv: command.Argv, Key: key, ExitCode: command.ExitCode}}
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

func goFailureItems(argv []string, stdout string) []FailureItem {
	var pending []string
	byPackage := make(map[string][]string)
	for line := range strings.SplitSeq(stdout, "\n") {
		if pkg := failedPackage(line); pkg != "" && len(pending) > 0 {
			byPackage[pkg] = append(byPackage[pkg], pending...)
			pending = pending[:0]
		} else if name := failedTest(line); name != "" {
			pending = append(pending, name)
		}
	}
	var items []FailureItem
	for _, pkg := range slices.Sorted(maps.Keys(byPackage)) {
		items = append(items, leafTestFailures(argv, pkg, byPackage[pkg])...)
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

func failedPackage(line string) string {
	pkg, ok := strings.CutPrefix(line, "FAIL\t")
	if !ok {
		return ""
	}
	if end := strings.IndexAny(pkg, " \t\r"); end >= 0 {
		pkg = pkg[:end]
	}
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
