package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

// Task workers run file operations in the same sandbox as shell commands.
type TaskExecutor interface {
	Executor
	Search(path, pattern, glob string) (string, error)
	ReadLines(path string, first, last int) (string, error)
	EditMany(path string, edits []sandbox.Edit) error
}

var (
	sourceRead   = tool{"read", "Read text or an image. For numbered lines use inclusive start_line and/or end_line (1-based, up to 200 lines).", []string{"path"}, []string{"start_line", "end_line"}}
	searchSource = tool{"search", "Find a Go regular expression in workspace text files. Optional relative path and filename glob (e.g. *.go). Returns path:line:text, up to 200 matches.", []string{"pattern"}, []string{"path", "glob"}}
	sourceEdit   = tool{"edit", "Replace unique text. Supply old and new, or an ordered edits array of {old,new}. All matches must succeed before the file changes.", []string{"path"}, []string{"old", "new", "edits"}}
	editSchema   = reportSchema[sandbox.Edit]()
)

func (a *arguments) sourceOption(key string, data json.RawMessage) error {
	if key == "edits" {
		var rows any
		if json.Unmarshal(data, &rows) != nil || editSchema.Validate(rows) != nil || json.Unmarshal(data, &a.edits) != nil || len(a.edits) == 0 {
			return errors.New("edits must be a nonempty array of old/new string pairs")
		}
		return nil
	}
	var n int
	if json.Unmarshal(data, &n) != nil || n <= 0 {
		return fmt.Errorf("%s must be a positive integer", key)
	}
	if key == "start_line" {
		a.first = n
	} else {
		a.last = n
	}
	return nil
}

func (s *conversation) workerTool(ctx context.Context, e Executor, name string, a arguments) (string, error) {
	path := a.text["path"]
	switch name {
	case "shell":
		return s.shell(ctx, e, a), nil
	case "write":
		return "ok", e.WriteFile(path, []byte(a.text["content"]))
	case "read":
		if a.first == 0 && a.last == 0 {
			text, _ := s.read(e, path)
			return text, nil
		}
	case "edit":
		old, hasOld := a.text["old"]
		replacement, hasNew := a.text["new"]
		if hasOld && hasNew && len(a.edits) == 0 {
			return "ok", e.Edit(path, old, replacement)
		}
		if hasOld || hasNew || len(a.edits) == 0 {
			return "", errors.New("provide either old and new or edits")
		}
	}
	worker, ok := e.(TaskExecutor)
	if !ok {
		return "", errors.New("requires a Task worker")
	}
	return s.taskFile(worker, name, a)
}

func (s *conversation) taskFile(worker TaskExecutor, name string, a arguments) (string, error) {
	path := a.text["path"]
	switch name {
	case "edit":
		return "ok", worker.EditMany(path, a.edits)
	case "search":
		return worker.Search(path, a.text["pattern"], a.text["glob"])
	case "read":
		if a.last > 0 && a.last < a.first {
			return "", errors.New("end_line precedes start_line")
		}
		text, err := worker.ReadLines(path, max(1, a.first), a.last)
		if err == nil && text != "" {
			lines := strings.Count(text, "\n")
			if strings.HasSuffix(text, "[output limit reached; narrow the query]\n") {
				lines--
			}
			first := max(1, a.first)
			if lines > 0 {
				s.work = &WorkFact{Action: "read", Path: path, FirstLine: first, LastLine: first + lines - 1}
			}
		}
		return text, err
	}
	return "", fmt.Errorf("unknown worker tool %q", name)
}
