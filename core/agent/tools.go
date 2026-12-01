package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

const toolOutputLimit = 64 << 10

type batchStats struct {
	items, failed int
	look          *codex.Item
	run           *RunCheck
	goalChatInput int64
}

type binaryTextError struct{}

func (binaryTextError) Error() string { return "binary files are denied" }

type toolEdit struct {
	Path string `json:"path"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

func executeTextTool(ctx context.Context, spec Spec, call codex.Item, rules *ruleState) (string, bool, batchStats) {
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
	if call.Name == "run" {
		return observedRunTool(ctx, spec, args.Argv, call.CallID)
	}
	var output string
	var denied bool
	switch call.Name {
	case "diff":
		output, err = diffTool(ctx, spec, args)
	case "search":
		output, err = searchTool(ctx, spec, args)
	case "read_output":
		output, err = readOutputTool(spec, args)
	default:
		output, err = fileTool(spec, args, call.Name, rules, toolOutputLimit)
	}
	stats := batchStats{}
	if err != nil {
		output, denied = toolFailure(call.Name, err)
		stats.failed = 1
	}
	switch call.Name {
	case "diff":
		return clipOutput(output, 512<<10), denied, batchStats{}
	case "search":
		return clipHeadTailOutput(output, toolOutputLimit), denied, batchStats{}
	}
	return clipOutput(output, toolOutputLimit), denied, stats
}

func toolFailure(name string, err error) (string, bool) {
	var boundary pathDenial
	denied := errors.As(err, &boundary)
	prefix := "tool_error: "
	if denied {
		prefix = "tool_denied: "
	}
	// An OS path may be absolute; the wrapping text names the file to fix.
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		reason := pathErr.Err.Error()
		if err.Error() == pathErr.Error() {
			reason = name + " failed: " + reason
		} else {
			reason = strings.ReplaceAll(err.Error(), pathErr.Error(), reason)
		}
		err = errors.New(reason)
	}
	return clipOutput(prefix+err.Error(), toolOutputLimit), denied
}

func fileTool(spec Spec, args toolArguments, name string, rules *ruleState, budget int) (string, error) {
	if spec.Role == "designer" && (filepath.IsAbs(args.Path) || isTempPath(args.Path)) {
		return "", pathDenial("designer paths must stay inside the project checkout")
	}
	requested := args.Path
	output, rel, err := fileToolPath(spec, args, name, rules, budget)
	if errors.Is(err, fs.ErrNotExist) {
		return "", missingPath(spec, requested, rel)
	}
	return output, err
}

func dirText(prefix, dir string) string {
	if slash := filepath.ToSlash(dir); slash != "." {
		return prefix + slash + "/"
	}
	return cmp.Or(prefix, "./")
}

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
	if outsideRead(name, args.Path) {
		return outsideFileTool(spec, args, name, budget)
	}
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
		// Temporary files are outside the Task's worktree scope checks.
		rules = nil
	}
	root, path, err := checkedPath(base, args.Path)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	if !temporary {
		if err := checkFileWrite(spec, path, name); err != nil {
			return "", path, err
		}
	}
	switch name {
	case "read_file":
		output, err := readTool(root, path, filepath.ToSlash(path), args.Offset, args.Limit, budget)
		if err == nil && output != "" {
			rules.readFile(spec, path)
		}
		return output, path, err
	case "list_dir":
		output, err := listTool(root, path, true)
		return output, path, err
	}
	output, err := writeTool(root, path, args, name, budget)
	if err != nil {
		return "", path, err
	}
	rules.after(spec, path, name)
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
	// Every later item needs a status even if this item exhausts the output budget.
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

func readTool(root *os.Root, path, source string, offset, limit, budget int) (string, error) {
	data, err := readText(root, path)
	if err != nil {
		return "", err
	}
	return numberedOutput(source, string(data), offset, limit, budget)
}

func readOutputTool(spec Spec, args toolArguments) (string, error) {
	if args.CallID == "" {
		return "", fmt.Errorf("call_id must not be empty")
	}
	if strings.HasPrefix(args.CallID, outputFilePrefix) {
		output, err := readOutputFileReference(spec.OutputDir, args.CallID)
		if err != nil {
			return "", err
		}
		return numberedOutput(outputLabel(args.CallID), output, args.Offset, args.Limit, toolOutputLimit)
	}
	callID, literal, err := ParseOutputReference(args.CallID)
	if err != nil {
		return "", err
	}
	_, _, executionErr := ParseRunReference(args.CallID)
	if spec.OutputDir != "" && executionErr != nil && (literal || !gateOutputID(args.CallID)) {
		output, err := ReadToolOutput(spec.OutputDir, callID)
		if err == nil {
			return numberedOutput(outputLabel(args.CallID), output, args.Offset, args.Limit, toolOutputLimit)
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
	return numberedOutput(outputLabel(args.CallID), output, args.Offset, args.Limit, toolOutputLimit)
}

// Number long-line chunks separately so every byte remains reachable across output pages.
func numberedOutput(source, text string, offset, limit, budget int, splitBudget ...int) (string, error) {
	return measuredNumberedOutput(source, text, offset, limit, budget, func(s string) int { return len(s) }, splitBudget...)
}

// Measure the final representation before admitting whole numbered chunks to a page.
func measuredNumberedOutput(source, text string, offset, limit, budget int, size func(string) int, splitBudget ...int) (string, error) {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if offset < 0 || limit < 0 || limit > 2000 {
		return "", fmt.Errorf("offset must be nonnegative; limit must be 1 through 2000")
	}
	lines, err := outputLines(source, text, splitBudget...)
	if err != nil {
		return "", err
	}
	if limit == 0 {
		limit = 2000
	}
	start := min(max(offset, 1)-1, len(lines))
	end := start
	// Reserve the widest header so line numbers cannot push the output over budget.
	header := fmt.Sprintf("%s: %d lines, showing %d-%d\n", source, len(lines), len(lines), len(lines))
	headerSize, bodySize := size(header), 0
	var body strings.Builder
	for end < len(lines) && end-start < limit {
		line := fmt.Sprintf("%d: %s\n", end+1, lines[end])
		lineSize := size(line)
		if headerSize+bodySize+lineSize > budget {
			break
		}
		body.WriteString(line)
		bodySize += lineSize
		end++
	}
	if headerSize > budget || start < len(lines) && start == end {
		return "", nil // The batch still has room for its reserved not-read status.
	}
	first, last := start+1, end
	if start == end {
		first, last = 0, 0
	}
	return fmt.Sprintf("%s: %d lines, showing %d-%d\n", source, len(lines), first, last) + body.String(), nil
}

func outputLines(source, text string, splitBudget ...int) ([]string, error) {
	room := toolOutputLimit
	if len(splitBudget) > 0 {
		room = min(room, splitBudget[0])
	}
	room -= len(source) + 128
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

func dirNames(root *os.Root, path string, filter bool) ([]string, error) {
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
		if filter && pathSyntax(name) != nil {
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

// Control characters in names must not create extra list entries.
func listTool(root *os.Root, path string, filter bool) (string, error) {
	names, err := dirNames(root, path, filter)
	if err != nil {
		return "", err
	}
	for i, name := range names {
		names[i] = listName(name)
	}
	return strings.Join(names, "\n"), nil
}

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
	// Numbered chunks differ from physical lines when earlier lines exceed the byte cap.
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

func runCommandTool(ctx context.Context, spec Spec, argv []string, callID string, opts gate.Options) (string, bool) {
	var finish func(context.Context) RunCheck
	var executionID string
	if spec.Role == "implementer" && spec.ObserveRun != nil {
		var err error
		executionID, err = newRunCallID()
		if err != nil {
			return "tool_error: " + err.Error(), false
		}
		finish = spec.ObserveRun(ctx)
	}
	result, err := spec.commands().RunCommand(ctx, spec.Worktree, argv, opts)
	if finish != nil {
		check := finish(ctx)
		check.CallID, check.Argv, check.ExitCode = executionID, spec.runArgv, result.ExitCode
		if spec.runCheck != nil {
			*spec.runCheck = check
		}
	}
	// Reserve the status and issued reference once, before budgeting any body or error.
	status, reference := fmt.Sprintf("\n[exit %d]", result.ExitCode), ""
	outputID, fileID := "", callID
	if finish != nil {
		outputID, fileID = RunReference(spec.RunID, executionID), executionID
		reference = "\n" + outputID
	} else {
		outputID = OutputReference(callID)
	}
	tail := status + reference
	raw := string(result.Stdout) + string(result.Stderr)
	if err != nil {
		raw += "\n" + err.Error()
	}
	notice := ""
	if spec.OutputDir != "" {
		write := WriteToolOutput
		if finish != nil {
			write = WriteRunOutput
		}
		if err := write(spec.OutputDir, fileID, raw); err != nil {
			logger := spec.Logger
			if logger == nil {
				logger = slog.Default().With("run", spec.RunID)
			}
			logger.Warn("full run output unavailable", "call_id", callID, "error", err)
		} else if finish == nil {
			notice = fmt.Sprintf("; full output: read_output %q", fullOutputReference(callID))
		}
	}
	output := strings.ToValidUTF8(raw, "\uFFFD")
	limit := max(0, toolOutputLimit-len(tail))
	return clipHeadTailNotice(output, limit, result.StdoutTruncated || result.StderrTruncated, notice) + tail, false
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
	if limit <= 0 {
		return ""
	}
	if len(text) <= limit {
		return text
	}
	return truncatedOutput(text, limit)
}

func truncatedOutput(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	kept := min(len(text), limit)
	for {
		kept = outputBoundary(text, kept)
		marker := fmt.Sprintf("\n[truncated %d bytes]", len(text)-kept)
		if len(marker) > limit {
			return ""
		}
		next := max(0, limit-len(marker))
		if next >= kept {
			return text[:kept] + marker
		}
		kept = next
	}
}

func clipHeadTailOutput(text string, limit int) string {
	return clipHeadTailNotice(text, limit, false, "")
}

func clipHeadTailNotice(text string, limit int, atLeast bool, notice string) string {
	if limit <= 0 {
		return ""
	}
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
		if len(marker) > limit {
			if notice == "" {
				return ""
			}
			notice = ""
			continue
		}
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

func jsonString(text string) string {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return `""`
	}
	return strings.TrimSuffix(encoded.String(), "\n")
}
