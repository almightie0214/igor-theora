package gitops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ResolveBudgetConflict stages only a valid root budget conflict in an owned
// Task worktree. Other conflicts and the pending merge remain for the caller.
func (r *Repo) ResolveBudgetConflict(ctx context.Context, worktree string) (bool, error) {
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return false, err
	}
	note, err := r.resolveBudgetConflict(ctx, path)
	return note != "", err
}

// A nonempty note means the budget was resolved and records both stage values.
func (r *Repo) resolveBudgetConflict(ctx context.Context, path string) (string, error) {
	files, err := r.run(ctx, path, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return "", err
	}
	if !containsBudget(nulNames(files)) {
		return "", nil
	}
	ours, err := r.budgetStage(ctx, path, "2")
	if err != nil || len(ours) == 0 {
		return "", err
	}
	theirs, err := r.budgetStage(ctx, path, "3")
	if err != nil || len(theirs) == 0 {
		return "", err
	}
	keys, left, err := parseMergeBudget(ours)
	if err != nil {
		return "", nil
	}
	_, right, err := parseMergeBudget(theirs)
	if err != nil {
		return "", nil
	}
	var data, note strings.Builder
	data.WriteString("{\n")
	for i, key := range keys {
		fmt.Fprintf(&data, "  %q: %d", key, max(left[key], right[key]))
		if i+1 != len(keys) {
			data.WriteByte(',')
		}
		data.WriteByte('\n')
		fmt.Fprintf(&note, "budget: max(%s %d, %d)\n", key, left[key], right[key])
	}
	data.WriteString("}\n")
	if err := r.writeMergeBudget(ctx, path, []byte(data.String())); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "--", "theora.budget.json"); err != nil {
		return "", err
	}
	return note.String(), nil
}

func containsBudget(files []string) bool {
	for _, file := range files {
		if file == "theora.budget.json" {
			return true
		}
	}
	return false
}

func (r *Repo) budgetStage(ctx context.Context, path, stage string) ([]byte, error) {
	data, err := r.run(ctx, path, nil, nil, "show", ":"+stage+":theora.budget.json")
	var exit *exec.ExitError
	// A deleted side has no blob; leave that conflict to the implementer.
	if ctx.Err() == nil && errors.As(err, &exit) {
		return nil, nil
	}
	return data, err
}

// Match policy.ReadBudget without introducing a gitops -> policy dependency.
// Token decoding also retains ours' key order and rejects duplicate keys.
func parseMergeBudget(data []byte) ([]string, map[string]int, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, nil, errors.New("budget must be an object")
	}
	remaining := map[string]bool{"core_lines": true, "core_package_lines": true,
		"cmd_theora_lines": true, "core_packages": true, "sqlite_tables": true}
	values := make(map[string]int)
	var keys []string
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, nil, err
		}
		name, _ := key.(string)
		if !remaining[name] {
			return nil, nil, errors.New("unknown or duplicate budget key")
		}
		var value int
		if err := decoder.Decode(&value); err != nil {
			return nil, nil, err
		}
		if value <= 0 {
			return nil, nil, errors.New("budget value must be a positive integer")
		}
		keys = append(keys, name)
		values[name] = value
		delete(remaining, name)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, nil, err
	}
	if len(remaining) != 0 {
		return nil, nil, errors.New("missing budget keys")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, nil, errors.New("budget must contain one object")
	}
	return keys, values, nil
}

// The caller has already validated the owned worktree. Its Git directory is
// outside the candidate tree, so even an interrupted write cannot be captured.
func (r *Repo) newMergeBudgetFile(ctx context.Context, path string) (*os.File, error) {
	dir, err := r.run(ctx, path, nil, nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	return os.CreateTemp(strings.TrimSpace(string(dir)), ".budget-*")
}

func (r *Repo) writeMergeBudget(ctx context.Context, path string, data []byte) error {
	// Replace the directory entry rather than following a possible file link.
	target := filepath.Join(path, "theora.budget.json")
	file, err := r.newMergeBudgetFile(ctx, path)
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), target)
}

func (r *Repo) mergeBudgetNote(ctx context.Context, path string, cause error) (string, error) {
	note, err := r.resolveBudgetConflict(ctx, path)
	if err != nil {
		return "", r.abortMerge(ctx, path, errors.Join(cause, err))
	}
	if note == "" {
		return "", r.abortMerge(ctx, path, cause)
	}
	files, err := r.run(ctx, path, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil || len(files) != 0 {
		return "", r.abortMerge(ctx, path, errors.Join(cause, err))
	}
	return note, nil
}
