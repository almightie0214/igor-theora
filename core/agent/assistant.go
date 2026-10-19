package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Assistant is the engine's starting snapshot for one PC conversation turn.
type Assistant struct {
	Policy                         AssistantPolicy
	MemoryDir, UndoDir             string
	ProjectDir, TmpDir, Executable string
	Ask                            func(context.Context, AssistantAsk) string
	// Review judges one prepared action by the current request and its inputs.
	Review func(context.Context, AssistantAsk) (map[string]float64, error)
	Active func(context.Context) bool
	// Tainted starts the turn as exposed to external text.
	Tainted bool
}

type assistantFile struct {
	Path    string `json:"path"`
	Root    string `json:"root"`
	Existed bool   `json:"existed"`
	File    string `json:"file"`
	After   string `json:"after"`
}

func prepareAssistant(a *Assistant) error {
	var folders []string
	for _, name := range a.Policy.Folders {
		real, err := resolveExisting(name, 0)
		if err != nil {
			return err
		}
		info, err := os.Stat(real)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("assistant folder is not a directory: %s", name)
		}
		folders = append(folders, real)
	}
	a.Policy.Folders = folders
	return nil
}

func assistantSchemas() []codex.ToolSpec {
	return []codex.ToolSpec{
		toolSchema("read_file", "Read numbered text lines at an absolute path; offset is one based, limit defaults to 200 (maximum 2000).", "path", map[string]any{"path": field("string"), "offset": field("integer"), "limit": field("integer")}),
		toolSchema("list_dir", "List one directory level at an absolute path.", "path", map[string]any{"path": field("string")}),
		toolSchema("search", "Search a directory, including non-Git files, with a Go regexp. Absolute path required; max defaults to 200.", "pattern path", map[string]any{"pattern": field("string"), "path": field("string"), "glob": field("string"), "max": field("integer")}),
		toolSchema("write_file", "Create or overwrite a text file at an absolute path, subject to engine policy.", "path content", map[string]any{"path": field("string"), "content": field("string"), "reason": field("string")}),
		toolSchema("edit_file", "Replace old text exactly once at an absolute path, subject to engine policy.", "path old new", map[string]any{"path": field("string"), "old": field("string"), "new": field("string"), "reason": field("string")}),
		toolSchema("delete_file", "Delete a regular file, never a directory, subject to engine policy.", "path", map[string]any{"path": field("string"), "reason": field("string")}),
		toolSchema("run", "Execute argv without a shell, subject to approval. Never recommend always allowing commands that fetch web content.", "argv", map[string]any{"argv": map[string]any{"type": "array", "items": field("string"), "minItems": 1}, "cwd": field("string"), "outside": field("boolean"), "reason": field("string")}),
		toolSchema("reply", "Reply to the person and end this turn.", "text", map[string]any{"text": field("string")}),
	}
}

func (l *loop) assistantCall(ctx context.Context, call codex.Item) (bool, string, error) {
	l.memorySearch = false
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if call.Name == "reply" {
		var args struct {
			Text string `json:"text"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		if strings.TrimSpace(args.Text) == "" {
			return false, "tool_error: text must be nonempty", nil
		}
		l.result.Kind, l.result.Maestro = "reply", &MaestroResult{Action: "reply", Text: args.Text}
		return true, "ok", nil
	}
	if strings.HasPrefix(call.Name, "mcp__") {
		out, err := l.assistantMCP(ctx, call)
		if err != nil {
			out, _ = toolFailure(call.Name, err)
		}
		out, err = l.assistantOutput(ctx, call, out)
		return false, out, err
	}
	args, err := parseToolArguments("assistant", call)
	if err != nil {
		out, detectErr := l.assistantOutput(ctx, call, "tool_error: "+err.Error())
		return false, out, detectErr
	}
	var out string
	if call.Name == "run" {
		out, err = l.assistantRun(ctx, args, call.CallID)
	} else {
		out, err = l.assistantFileTool(ctx, args, call.Name)
	}
	if err != nil {
		out, _ = toolFailure(call.Name, err)
	}
	out, err = l.assistantOutput(ctx, call, out)
	return false, clipOutput(out, toolOutputLimit), err
}

func assistantVolume(path string) string {
	return filepath.VolumeName(path) + string(filepath.Separator)
}

func (l *loop) assistantFileTool(ctx context.Context, args toolArguments, name string) (string, error) {
	a := l.spec.Assistant
	if a == nil {
		return "", errors.New("assistant policy unavailable")
	}
	if !filepath.IsAbs(args.Path) {
		return "", errors.New("assistant path must be absolute")
	}
	real, err := resolveExisting(filepath.Clean(args.Path), 0)
	if err != nil {
		return "", err
	}
	if isWrite(name) {
		return l.assistantWrite(ctx, args, name, real)
	}
	if name != "read_file" && name != "list_dir" && name != "search" {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	if !InFolder(a.Policy, real) {
		l.tainted = true
	}
	if name == "search" {
		return l.assistantSearch(ctx, real, args)
	}
	root, err := os.OpenRoot(assistantVolume(real))
	if err != nil {
		return "", err
	}
	defer root.Close()
	path, err := filepath.Rel(root.Name(), real)
	if err != nil {
		return "", err
	}
	if name == "list_dir" {
		return listTool(root, path)
	}
	return readTool(root, path, args.Offset, args.Limit)
}

func (l *loop) assistantSearch(ctx context.Context, dir string, args toolArguments) (string, error) {
	pattern, err := regexp.Compile(args.Pattern)
	if err != nil {
		return "", err
	}
	if _, err := filepath.Match(args.Glob, ""); err != nil {
		return "", err
	}
	if args.Max < 0 {
		return "", errors.New("max must be positive")
	}
	if args.Max == 0 {
		args.Max = 200
	}
	var out strings.Builder
	count := 0
	memory, memErr := resolveExisting(l.spec.Assistant.MemoryDir, 0)
	l.memorySearch = memErr == nil && filepath.IsAbs(memory) && InFolder(AssistantPolicy{Folders: []string{memory}}, dir)
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if count >= args.Max {
			return fs.SkipAll
		}
		if walkErr != nil || entry.IsDir() || !searchName(path, args.Glob) {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil
		}
		real, err := resolveExisting(path, 0)
		if err != nil {
			return nil
		}
		data, err := os.ReadFile(real)
		if err != nil || strings.ContainsRune(string(data), 0) {
			return nil
		}
		if !InFolder(AssistantPolicy{Folders: []string{memory}}, real) {
			l.memorySearch = false
		}
		if !InFolder(l.spec.Assistant.Policy, real) {
			l.tainted = true
		}
		lines := searchLines(path, pattern, string(data), args.Max-count)
		count += len(lines)
		for _, line := range lines {
			out.WriteString(line)
		}
		return nil
	})
	return out.String(), err
}

func (l *loop) assistantWrite(ctx context.Context, args toolArguments, name, real string) (string, error) {
	ask, err := l.assistantWriteApproval(ctx, args, name, real)
	if err != nil {
		return "", err
	}
	root, path, err := l.assistantWriteRoot(real)
	if err != nil {
		return "", err
	}
	defer root.Close()
	before, err := root.ReadFile(path)
	existed := err == nil
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	file := assistantFile{Path: real, Root: root.Name(), Existed: existed}
	if existed {
		file.After = assistantHash(before)
	}
	if existed != ask.Exists || file.After != ask.Hash {
		return "", pathDenial(assistantChanged)
	}
	content, err := assistantContent(args, name, before, existed)
	if err != nil {
		return "", err
	}
	after := ""
	if name != "delete_file" {
		after = assistantHash(content)
	}
	if err := saveAssistantFile(l.spec.Assistant.UndoDir, file, before); err != nil {
		return "", err
	}
	if name == "delete_file" {
		err = root.Remove(path)
	} else {
		if !ask.Outside {
			err = root.MkdirAll(filepath.Dir(path), 0755)
		}
		if err == nil {
			err = assistantPut(root, path, content, existed)
		}
	}
	if err != nil {
		return "", err
	}
	file.After = after
	return "ok", saveAssistantFile(l.spec.Assistant.UndoDir, file, before)
}

func (l *loop) assistantWriteRoot(real string) (*os.Root, string, error) {
	a := l.spec.Assistant
	info, err := os.Stat(real)
	if err != nil && !os.IsNotExist(err) {
		return nil, "", err
	}
	if info != nil && !info.Mode().IsRegular() {
		return nil, "", errors.New("write requires a regular file")
	}
	base := assistantVolume(real)
	if a.Policy.Mode != "unrestricted" {
		base = filepath.Dir(real)
		for _, folder := range a.Policy.Folders {
			if InFolder(AssistantPolicy{Folders: []string{folder}}, real) {
				base = folder
				break
			}
		}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, "", err
	}
	path, err := filepath.Rel(base, real)
	if err != nil {
		return nil, "", errors.Join(err, root.Close())
	}
	return root, path, nil
}

func assistantContent(args toolArguments, name string, before []byte, existed bool) ([]byte, error) {
	switch name {
	case "write_file":
		return []byte(args.Content), nil
	case "delete_file":
		if !existed {
			return nil, os.ErrNotExist
		}
		return nil, nil
	case "edit_file":
		if !existed {
			return nil, os.ErrNotExist
		}
		if args.Old == "" || strings.Count(string(before), args.Old) != 1 {
			return nil, errors.New("old text must occur exactly once")
		}
		return []byte(strings.Replace(string(before), args.Old, args.New, 1)), nil
	}
	return nil, fmt.Errorf("unknown write tool: %s", name)
}

func assistantHash(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func assistantIndex(dir string) ([]assistantFile, error) {
	data, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []assistantFile
	err = json.Unmarshal(data, &files)
	return files, err
}

// Save the original once before mutation, then update its hash after each write.
func saveAssistantFile(dir string, file assistantFile, before []byte) error {
	if dir == "" {
		return errors.New("assistant undo directory unavailable")
	}
	files, err := assistantIndex(dir)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	index := -1
	for i, old := range files {
		if old.Path == file.Path {
			index = i
			break
		}
	}
	if index < 0 {
		file.File = fmt.Sprintf("%d", len(files))
		if file.Existed {
			if err := os.WriteFile(filepath.Join(dir, file.File), before, 0600); err != nil {
				return err
			}
		}
		files = append(files, file)
	} else {
		files[index].After = file.After
	}
	data, err := json.Marshal(files)
	if err != nil {
		return err
	}
	// Rename avoids leaving an incomplete index if the engine stops mid-write.
	tmp := filepath.Join(dir, "index.tmp")
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "index.json"))
}

// RestoreAssistantTurn skips paths edited later or redirected through links.
func RestoreAssistantTurn(undoDir string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(undoDir, "index.json")); err != nil {
		return nil, err
	}
	files, err := assistantIndex(undoDir)
	if err != nil {
		return nil, err
	}
	skipped := []string{}
	for i := len(files) - 1; i >= 0; i-- {
		restored, err := restoreAssistantFile(undoDir, files[i])
		if err != nil {
			return skipped, err
		}
		if !restored {
			skipped = append(skipped, files[i].Path)
		}
	}
	return skipped, os.RemoveAll(undoDir)
}

func restoreAssistantFile(dir string, file assistantFile) (bool, error) {
	real, err := resolveExisting(file.Path, 0)
	if err != nil {
		return false, err
	}
	base, err := resolveExisting(file.Root, 0)
	if err != nil {
		return false, err
	}
	if real != file.Path || base != file.Root || !InFolder(AssistantPolicy{Folders: []string{base}}, real) {
		return false, nil
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return false, err
	}
	defer root.Close()
	path, err := filepath.Rel(base, real)
	if err != nil {
		return false, err
	}
	current, err := root.ReadFile(path)
	if !assistantAfter(current, err, file.After) {
		return false, nil
	}
	return true, restoreAssistantContent(root, path, dir, file, os.IsNotExist(err))
}

func assistantAfter(current []byte, err error, after string) bool {
	if after == "" {
		return os.IsNotExist(err)
	}
	return err == nil && assistantHash(current) == after
}

func restoreAssistantContent(root *os.Root, path, dir string, file assistantFile, absent bool) error {
	if !file.Existed {
		if absent {
			return nil
		}
		return root.Remove(path)
	}
	// Backup filenames are local names, never paths supplied by the model.
	if filepath.Base(file.File) != file.File || file.File == "." || file.File == ".." {
		return errors.New("invalid assistant backup name")
	}
	data, err := os.ReadFile(filepath.Join(dir, file.File))
	if err != nil {
		return err
	}
	if err := root.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return root.WriteFile(path, data, 0644)
}
