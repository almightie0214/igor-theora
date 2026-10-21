package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

const toolOutputLimit = 64 << 10

type binaryTextError struct{}

func (binaryTextError) Error() string { return "binary files are denied" }

type toolEdit struct {
	Path string `json:"path"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

type toolArguments struct {
	Edits   []toolEdit `json:"edits"`
	Reason  string     `json:"reason"`
	Ref     string     `json:"ref"`
	From    string     `json:"from"`
	To      string     `json:"to"`
	Text    string     `json:"text"`
	Goal    string     `json:"goal"`
	CallID  string     `json:"call_id"`
	Path    string     `json:"path"`
	Paths   []string   `json:"paths"`
	Lanes   []Lane     `json:"lanes"`
	Offset  int        `json:"offset"`
	Limit   int        `json:"limit"`
	Pattern string     `json:"pattern"`
	Glob    string     `json:"glob"`
	Max     int        `json:"max"`
	Content string     `json:"content"`
	Old     string     `json:"old"`
	New     string     `json:"new"`
	Argv    []string   `json:"argv"`
	Cwd     string     `json:"cwd"`
	Outside bool       `json:"outside"`
}

func executeTool(ctx context.Context, spec Spec, call codex.Item) (string, bool) {
	return executeToolObserved(ctx, spec, call, nil)
}

func executeToolObserved(ctx context.Context, spec Spec, call codex.Item, rules *ruleState) (string, bool) {
	if !toolAvailable(spec.Role, call.Name) {
		return "unknown tool: " + call.Name, false
	}
	args, err := parseToolArguments(spec.Role, call)
	if err != nil {
		return clipOutput("tool_error: "+err.Error(), toolOutputLimit), false
	}
	if args.Paths != nil || args.Edits != nil {
		var items []toolArguments
		for _, path := range args.Paths {
			items = append(items, toolArguments{Path: path})
		}
		for _, edit := range args.Edits {
			items = append(items, toolArguments{Path: cmp.Or(edit.Path, args.Path), Old: edit.Old, New: edit.New})
		}
		return fileBatch(spec, call.Name, items, rules)
	}
	var output string
	switch call.Name {
	case "run":
		return runTool(ctx, spec, args.Argv, call.CallID)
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
		return toolFailure(call.Name, err)
	}
	if call.Name == "diff" {
		return clipOutput(output, 512<<10), false
	}
	if call.Name == "search" {
		return clipHeadTailOutput(output, toolOutputLimit, false), false
	}
	return clipOutput(output, toolOutputLimit), false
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

func parseToolArguments(role string, call codex.Item) (toolArguments, error) {
	var args toolArguments
	var values map[string]json.RawMessage
	if err := decodeArguments(call.Arguments, &values); err != nil {
		return args, err
	}
	var schema struct {
		Properties map[string]json.RawMessage
		Required   []string
	}
	for _, tool := range toolSpecs(role) {
		if tool.Name == call.Name {
			if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
				return args, err
			}
			break
		}
	}
	for name, raw := range values {
		if _, ok := schema.Properties[name]; !ok {
			return args, fmt.Errorf("unknown argument %q", name)
		}
		if string(raw) == "null" {
			return args, fmt.Errorf("argument %q must not be null", name)
		}
	}
	for _, name := range schema.Required {
		if _, ok := values[name]; !ok {
			return args, fmt.Errorf("missing argument %q", name)
		}
	}
	if err := decodeArguments(call.Arguments, &args); err != nil {
		return args, err
	}
	if call.Name == "read_file" && role != "designer" {
		return args, readFileArguments(values, args.Paths)
	}
	if call.Name == "edit_file" && role != "designer" {
		return args, editFileArguments(values)
	}
	return args, nil
}

func toolAvailable(role, name string) bool {
	switch name {
	case "read_file", "list_dir", "search":
		return writerRole(role) || role == "reviewer" || role == "maestro" || role == "designer" || role == "retro"
	case "read_output":
		return writerRole(role) || role == "reviewer"
	case "write_file", "edit_file", "delete_file", "run":
		return writerRole(role)
	case "diff":
		return role == "reviewer"
	}
	return false
}

func fileTool(spec Spec, args toolArguments, name string, rules *ruleState, budget int) (string, error) {
	base := spec.Worktree
	temporary := isTempPath(args.Path)
	if temporary {
		var err error
		base, err = runTempBase(spec)
		if err != nil {
			return "", err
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
		return "", err
	}
	defer root.Close()
	if !temporary && isWrite(name) && spec.Locked != nil && spec.Locked(filepath.ToSlash(path)) {
		if spec.Lane {
			return "", pathDenial(path + " is outside this lane's paths")
		}
		return "", pathDenial(path + " is owned by an open lane")
	}
	switch name {
	case "read_file":
		output, err := readTool(root, path, args.Offset, args.Limit, budget)
		if err == nil && output != "" {
			rules.readFile(spec, path)
		}
		return output, err
	case "list_dir":
		return listTool(root, path)
	}
	before := rules.before(spec, root, path, name)
	output, err := writeTool(root, path, args, name, budget)
	if err != nil {
		return "", err
	}
	rules.after(spec, root, path, name, before)
	return output, nil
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

func fileBatch(spec Spec, name string, items []toolArguments, rules *ruleState) (string, bool) {
	// Reserve a status line for every later item before spending on this item.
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
	return out.String(), denied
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

func listTool(root *os.Root, path string) (string, error) {
	dir, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, entry := range entries {
		name := entry.Name()
		if pathSyntax(name) != nil {
			continue
		}
		if entry.IsDir() {
			name += "/"
		}
		lines = append(lines, name)
	}
	return strings.Join(lines, "\n"), nil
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
	return truncatedOutput(text, limit, false)
}

func truncatedOutput(text string, limit int, atLeast bool) string {
	prefix := ""
	if atLeast {
		prefix = "at least "
	}
	kept := min(len(text), limit)
	for {
		kept = outputBoundary(text, kept)
		count := len(text) - kept
		if atLeast {
			count++
		}
		marker := fmt.Sprintf("\n[truncated %s%d bytes]", prefix, count)
		next := max(0, limit-len(marker))
		if next >= kept {
			return text[:kept] + marker
		}
		kept = next
	}
}

// clipHeadTailOutput reserves the marker before dividing the retained bytes
// between the head (one quarter) and tail (three quarters).
func clipHeadTailOutput(text string, limit int, atLeast bool) string {
	return clipHeadTailNotice(text, limit, atLeast, "")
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
