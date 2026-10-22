package agent

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

const toolOutputLimit = 64 << 10

// batchStats counts one batch call's items and those that ended in an error.
type batchStats struct{ items, failed int }

type binaryTextError struct{}

func (binaryTextError) Error() string { return "binary files are denied" }

type toolEdit struct {
	Path string `json:"path"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

func executeTool(ctx context.Context, spec Spec, call codex.Item) (string, bool) {
	out, denied, _ := executeToolObserved(ctx, spec, call, nil)
	return out, denied
}

func executeToolObserved(ctx context.Context, spec Spec, call codex.Item, rules *ruleState) (string, bool, batchStats) {
	if !toolAvailable(spec.Role, call.Name) {
		return "unknown tool: " + call.Name, false, batchStats{}
	}
	args, err := parseToolArguments(spec.Role, call)
	if err != nil {
		return clipOutput("tool_error: "+err.Error(), toolOutputLimit), false, batchStats{}
	}
	if args.Paths != nil || args.Edits != nil {
		var items []toolArguments
		for _, path := range args.Paths {
			items = append(items, toolArguments{Path: path, Offset: args.Offset, Limit: args.Limit})
		}
		for _, edit := range args.Edits {
			items = append(items, toolArguments{Path: cmp.Or(edit.Path, args.Path), Old: edit.Old, New: edit.New})
		}
		return fileBatch(spec, call.Name, items, rules)
	}
	var output string
	var denied bool
	switch call.Name {
	case "run":
		output, denied = runTool(ctx, spec, args.Argv, call.CallID)
	case "diff":
		output, err = diffTool(ctx, spec, args)
	case "search":
		output, err = searchTool(ctx, spec, args)
	case "read_output":
		output, err = readOutputTool(spec, args)
	default:
		output, err = fileTool(spec, args, call.Name, rules, toolOutputLimit)
	}
	if err != nil {
		output, denied = toolFailure(call.Name, err)
	}
	switch call.Name {
	case "run":
		// runCommandTool already holds the 64 KiB budget and reserves the exit
		// line, so clipping again could cut that trailer.
		return output, denied, batchStats{}
	case "diff":
		return clipOutput(output, 512<<10), denied, batchStats{}
	case "search":
		return clipHeadTailOutput(output, toolOutputLimit), denied, batchStats{}
	}
	return clipOutput(output, toolOutputLimit), denied, batchStats{}
}

func toolFailure(name string, err error) (string, bool) {
	var boundary pathDenial
	denied := errors.As(err, &boundary)
	prefix := "tool_error: "
	if denied {
		prefix = "tool_denied: "
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = fmt.Errorf("%s failed: %w", name, pathErr.Err)
	}
	return clipOutput(prefix+err.Error(), toolOutputLimit), denied
}

func fileTool(spec Spec, args toolArguments, name string, rules *ruleState, budget int) (string, error) {
	requested := args.Path
	output, rel, err := fileToolPath(spec, args, name, rules, budget)
	if errors.Is(err, fs.ErrNotExist) {
		return "", missingPath(spec, requested, rel)
	}
	return output, err
}

// missingPath names the requested path and its nearest existing parent
// directory, so the next call can correct the name instead of guessing. The
// names are the list_dir names of that directory; a directory that cannot be
// read only leaves the path.
func missingPath(spec Spec, requested, rel string) error {
	text := "not found: " + jsonString(strings.ToValidUTF8(requested, "\uFFFD"))
	base, prefix := spec.Worktree, ""
	if isTempPath(requested) {
		var err error
		if base, err = runTempBase(spec); err == nil {
			prefix = "{tmp}/"
		}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return errors.New(text)
	}
	defer root.Close()
	for dir := filepath.Dir(rel); ; {
		if info, err := root.Stat(dir); err == nil && info.IsDir() {
			names, err := dirNames(root, dir)
			if err != nil {
				break
			}
			return errors.New(text + "; " + jsonString(dirText(prefix, dir)) + " has " + jsonNames(names))
		}
		if parent := filepath.Dir(dir); parent != dir {
			dir = parent
			continue
		}
		break
	}
	return errors.New(text)
}

// dirText writes a directory as the worktree-relative prefix it is reported
// under, ending with a slash. The root is ./ and the run temp root is {tmp}/.
func dirText(prefix, dir string) string {
	if slash := filepath.ToSlash(dir); slash != "." {
		return prefix + slash + "/"
	}
	return cmp.Or(prefix, "./")
}

// jsonNames writes at most 100 names as a JSON array and counts the rest.
func jsonNames(names []string) string {
	extra := max(0, len(names)-100)
	quoted := make([]string, len(names)-extra)
	for i := range quoted {
		quoted[i] = jsonString(names[i])
	}
	text := "[" + strings.Join(quoted, ",") + "]"
	if extra > 0 {
		text += fmt.Sprintf(" and %d more", extra)
	}
	return text
}

func fileToolPath(spec Spec, args toolArguments, name string, rules *ruleState, budget int) (string, string, error) {
	base := spec.Worktree
	temporary := isTempPath(args.Path)
	if temporary {
		var err error
		base, err = runTempBase(spec)
		if err != nil {
			return "", "", err
		}
		args.Path = strings.TrimPrefix(strings.TrimPrefix(args.Path, "{tmp}"), "/")
		if args.Path == "" {
			args.Path = "."
		}
		// Temp writes do not observe or consume worktree direction checks.
		rules = nil
	}
	root, path, err := checkedPath(base, args.Path)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	if !temporary && isWrite(name) && spec.Locked != nil && spec.Locked(filepath.ToSlash(path)) {
		if spec.Lane {
			return "", path, pathDenial(path + " is outside this lane's paths")
		}
		return "", path, pathDenial(path + " is owned by an open lane")
	}
	switch name {
	case "read_file":
		output, err := readTool(root, path, args.Offset, args.Limit, budget)
		if err == nil && output != "" {
			rules.readFile(spec, path)
		}
		return output, path, err
	case "list_dir":
		output, err := listTool(root, path)
		return output, path, err
	}
	before := rules.before(spec, root, path, name)
	output, err := writeTool(root, path, args, name, budget)
	if err != nil {
		return "", path, err
	}
	rules.after(spec, root, path, name, before)
	return output, path, nil
}

func writeTool(root *os.Root, path string, args toolArguments, name string, budget int) (string, error) {
	output := "ok"
	var err error
	switch name {
	case "write_file":
		if err = root.MkdirAll(filepath.Dir(path), 0755); err == nil {
			err = root.WriteFile(path, []byte(args.Content), 0644)
		}
	case "edit_file":
		output, err = editTool(root, path, args.Old, args.New, budget)
	case "delete_file":
		var info os.FileInfo
		info, err = root.Stat(path)
		if err == nil && !info.Mode().IsRegular() {
			return "", fmt.Errorf("delete_file requires a regular file")
		}
		if err == nil {
			err = root.Remove(path)
		}
	}
	return output, err
}

func fileBatch(spec Spec, name string, items []toolArguments, rules *ruleState) (string, bool, batchStats) {
	// Reserve a status line for every later item before spending on this item.
	stats := batchStats{items: len(items)}
	markers := make([]string, len(items))
	reserved := 2 * (len(items) - 1)
	suffix := ": not read (64 KiB reached)"
	if name == "edit_file" {
		suffix = ": applied, result omitted (64 KiB reached)"
	}
	for i, item := range items {
		markers[i] = clipOutput(strings.ToValidUTF8(item.Path, "\uFFFD")+suffix, toolOutputLimit/len(items)-2)
		reserved += len(markers[i])
	}
	var out strings.Builder
	denied, exhausted, stopped := false, false, false
	for i, item := range items {
		reserved -= len(markers[i])
		if i > 0 {
			out.WriteString("\n\n")
			reserved -= 2
		}
		if stopped {
			text := strings.ToValidUTF8(item.Path, "\uFFFD") + ": not applied"
			out.WriteString(text[:outputBoundary(text, min(len(text), len(markers[i])))])
			continue
		}
		if exhausted && name == "read_file" {
			out.WriteString(markers[i])
			continue
		}
		budget := toolOutputLimit - out.Len() - reserved
		text, err := fileTool(spec, item, name, rules, budget)
		if err != nil {
			var blocked bool
			text, blocked = toolFailure(name, err)
			denied = denied || blocked
			stats.failed++
			stopped = name == "edit_file"
			text = strings.ReplaceAll(text, "\n", " ")
			text = text[:outputBoundary(text, min(len(text), budget))]
		}
		text = strings.TrimSuffix(text, "\n")
		if text == "" {
			text = markers[i]
			exhausted = true
		}
		out.WriteString(text)
	}
	return out.String(), denied, stats
}

func readTool(root *os.Root, path string, offset, limit, budget int) (string, error) {
	data, err := readText(root, path)
	if err != nil {
		return "", err
	}
	return numberedOutput(filepath.ToSlash(path), string(data), offset, limit, budget)
}

func readOutputTool(spec Spec, args toolArguments) (string, error) {
	if args.CallID == "" {
		return "", fmt.Errorf("call_id must not be empty")
	}
	gateID := regexp.MustCompile(`^gate-[0-9]+-[0-9]+$`).MatchString(args.CallID)
	if spec.OutputDir != "" && !gateID {
		name, err := outputFilename(args.CallID)
		if err != nil {
			return "", err
		}
		output, err := readFullOutput(spec.OutputDir, name)
		if err == nil {
			return numberedOutput(args.CallID, output, args.Offset, args.Limit, toolOutputLimit)
		}
		if !os.IsNotExist(err) {
			return "", err
		}
	}
	if spec.ReadOutput == nil {
		return "", fmt.Errorf("stored tool output is unavailable")
	}
	output, err := spec.ReadOutput(args.CallID)
	if err != nil {
		return "", err
	}
	return numberedOutput(args.CallID, output, args.Offset, args.Limit, toolOutputLimit)
}

// Output pages never cut a numbered line at the final tool output cap. A long
// source line becomes multiple numbered chunks so every byte remains reachable.
func numberedOutput(source, text string, offset, limit, budget int) (string, error) {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if offset < 0 || limit < 0 || limit > 2000 {
		return "", fmt.Errorf("offset must be nonnegative; limit must be 1 through 2000")
	}
	lines, err := outputLines(source, text)
	if err != nil {
		return "", err
	}
	if limit == 0 {
		limit = 2000
	}
	start := min(max(offset, 1)-1, len(lines))
	end := start
	// Reserve a header using the largest possible line numbers for this output.
	header := fmt.Sprintf("%s: %d lines, showing %d-%d\n", source, len(lines), len(lines), len(lines))
	var body strings.Builder
	for end < len(lines) && end-start < limit {
		line := fmt.Sprintf("%d: %s\n", end+1, lines[end])
		if len(header)+body.Len()+len(line) > budget {
			break
		}
		body.WriteString(line)
		end++
	}
	if len(header) > budget || start < len(lines) && start == end {
		return "", nil // A batch substitutes its reserved not-read status line.
	}
	first, last := start+1, end
	if start == end {
		first, last = 0, 0
	}
	return fmt.Sprintf("%s: %d lines, showing %d-%d\n", source, len(lines), first, last) + body.String(), nil
}

func outputLines(source, text string) ([]string, error) {
	room := toolOutputLimit - len(source) - 128
	if room < utf8.UTFMax {
		return nil, fmt.Errorf("output id is too long")
	}
	var lines []string
	if text != "" {
		for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
			for len(line) > room {
				end := room
				for !utf8.RuneStart(line[end]) {
					end--
				}
				lines = append(lines, line[:end])
				line = line[end:]
			}
			lines = append(lines, line)
		}
	}
	return lines, nil
}

func readText(root *os.Root, path string) ([]byte, error) {
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("path must name a regular file")
	}
	data, err := root.ReadFile(path)
	if err == nil && bytes.IndexByte(data, 0) >= 0 {
		return nil, binaryTextError{}
	}
	return data, err
}

// dirNames lists one directory level as list_dir shows it: byte order, names
// with a path syntax problem left out, and directories marked with a slash.
func dirNames(root *os.Root, path string) ([]string, error) {
	dir, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if pathSyntax(name) != nil {
			continue
		}
		if entry.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// listTool writes one name per line. A name with a control character is a JSON
// string, so no name can split the list into extra lines.
func listTool(root *os.Root, path string) (string, error) {
	names, err := dirNames(root, path)
	if err != nil {
		return "", err
	}
	for i, name := range names {
		names[i] = listName(name)
	}
	return strings.Join(names, "\n"), nil
}

// listName is one list_dir line.
func listName(name string) string {
	if strings.ContainsFunc(name, unicode.IsControl) {
		return jsonString(name)
	}
	return name
}

func editTool(root *os.Root, path, old, replacement string, budget int) (string, error) {
	if old == "" {
		return "", fmt.Errorf("old must not be empty")
	}
	data, err := readText(root, path)
	if err != nil {
		return "", err
	}
	count := strings.Count(string(data), old)
	if count != 1 {
		return "", fmt.Errorf("old must match exactly once; found %d matches", count)
	}
	text := string(data)
	first := strings.Count(text[:strings.Index(text, old)], "\n") + 1
	last := first + strings.Count(strings.TrimSuffix(replacement, "\n"), "\n")
	text = strings.Replace(text, old, replacement, 1)
	if err = root.WriteFile(path, []byte(text), 0644); err != nil {
		return "", err
	}
	return editOutput(filepath.ToSlash(path), text, first, last, budget)
}

func editOutput(source, text string, first, last, budget int) (string, error) {
	// Choose physical context first, then translate its bounds to numbered chunks.
	lines := strings.Split(strings.TrimSuffix(strings.ToValidUTF8(text, "\uFFFD"), "\n"), "\n")
	start, end := max(0, first-6), min(len(lines), last+5)
	prefix := ""
	if start > 0 {
		prefix = strings.Join(lines[:start], "\n") + "\n"
	}
	before, err := outputLines(source, prefix)
	if err != nil {
		return "", err
	}
	context, err := outputLines(source, strings.Join(lines[start:end], "\n")+"\n")
	if err != nil {
		return "", err
	}
	return numberedOutput(source, text, len(before)+1, min(2000, len(context)), budget)
}

func runTool(ctx context.Context, spec Spec, argv []string, callID string) (string, bool) {
	if !argvAllowed(argv, spec.RunAllow) {
		return "tool_denied: argv does not match run_allow", true
	}
	argv, err := expandTempArgs(spec, argv)
	if err != nil {
		return toolFailure("run", err)
	}
	timeout := spec.Limits.RunTimeout
	if timeout == 0 {
		timeout = 15 * time.Minute
	}
	opts := gate.Options{Timeout: timeout, OutputLimit: 1 << 20}
	if spec.TempDir != "" {
		opts.Env = map[string]string{"TMP": spec.TempDir, "TEMP": spec.TempDir, "TMPDIR": spec.TempDir}
	}
	return runCommandTool(ctx, spec, argv, callID, opts)
}

func runCommandTool(ctx context.Context, spec Spec, argv []string, callID string, opts gate.Options) (string, bool) {
	result, err := spec.commands().RunCommand(ctx, spec.Worktree, argv, opts)
	// The exit line (and error line) is reserved first; only the output
	// before it is cut, so a long run never loses its exit status.
	tail := fmt.Sprintf("\n[exit %d]", result.ExitCode)
	if err != nil {
		tail += "\n" + err.Error()
	}
	raw := string(result.Stdout) + string(result.Stderr)
	notice := ""
	if spec.OutputDir != "" {
		if err := writeFullOutput(spec.OutputDir, callID, raw); err != nil {
			logger := spec.Logger
			if logger == nil {
				logger = slog.Default().With("run", spec.RunID)
			}
			logger.Warn("full run output unavailable", "call_id", callID, "error", err)
		} else {
			notice = fmt.Sprintf("; full output: read_output %q", callID)
		}
	}
	output := strings.ToValidUTF8(raw, "\uFFFD")
	limit := max(0, toolOutputLimit-len(tail))
	return clipHeadTailNotice(output, limit, result.StdoutTruncated || result.StderrTruncated, notice) + tail, false
}

// Output files use provider call IDs, never tool-supplied paths. Root operations
// also prevent an existing link from reaching outside the attempt directory.
func outputFilename(callID string) (string, error) {
	if callID == "" || callID == "." || callID == ".." || len(callID) > 200 ||
		strings.ContainsAny(callID, "/\\:*?\"<>|\x00\r\n") {
		return "", fmt.Errorf("call_id cannot name an output file")
	}
	return callID + ".txt", nil
}

func writeFullOutput(dir, callID, output string) error {
	name, err := outputFilename(callID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.WriteFile(name, []byte(output), 0600)
}

func readFullOutput(dir, name string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		// A non-directory OutputDir or ancestor cannot contain an output file.
		// Other errors may conceal an existing file and must remain errors.
		if info, statErr := os.Stat(dir); errors.Is(err, syscall.ENOTDIR) || statErr == nil && !info.IsDir() {
			return "", os.ErrNotExist
		}
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("output must name a regular file")
	}
	data, err := root.ReadFile(name)
	return string(data), err
}

func argvAllowed(argv []string, allowed [][]string) bool {
	for _, prefix := range allowed {
		if len(prefix) == 0 || len(argv) < len(prefix) {
			continue
		}
		if slices.Equal(argv[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}

func clipOutput(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return truncatedOutput(text, limit)
}

func truncatedOutput(text string, limit int) string {
	kept := min(len(text), limit)
	for {
		kept = outputBoundary(text, kept)
		marker := fmt.Sprintf("\n[truncated %d bytes]", len(text)-kept)
		next := max(0, limit-len(marker))
		if next >= kept {
			return text[:kept] + marker
		}
		kept = next
	}
}

// clipHeadTailOutput reserves the marker before dividing the retained bytes
// between the head (one quarter) and tail (three quarters).
func clipHeadTailOutput(text string, limit int) string {
	return clipHeadTailNotice(text, limit, false, "")
}

func clipHeadTailNotice(text string, limit int, atLeast bool, notice string) string {
	if len(text) <= limit && !atLeast {
		return text
	}
	prefix := ""
	if atLeast {
		prefix = "at least "
	}
	kept := min(len(text), limit)
	for {
		head := outputBoundary(text, kept/4)
		start := len(text) - (kept - kept/4)
		for start < len(text) && !utf8.RuneStart(text[start]) {
			start++
		}
		count := len(text) - head - (len(text) - start)
		if atLeast {
			count++
		}
		marker := fmt.Sprintf("\n[truncated %s%d bytes%s]\n", prefix, count, notice)
		next := max(0, limit-len(marker))
		if next >= kept {
			return text[:head] + marker + text[start:]
		}
		kept = next
	}
}

func outputBoundary(text string, kept int) int {
	for kept > 0 {
		_, size := utf8.DecodeLastRuneInString(text[:kept])
		if size > 1 || text[kept-1] < utf8.RuneSelf {
			break
		}
		kept--
	}
	return kept
}
