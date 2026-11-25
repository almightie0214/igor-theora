package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var ErrNothingToCommit = errors.New("empty_candidate")

type Message struct {
	Summary, Task  string
	Attempt, Round int
}

func (m Message) text() (string, error) {
	summary, _, _ := strings.Cut(m.Summary, "\n")
	summary = strings.TrimSpace(summary)
	if summary == "" || strings.ContainsAny(m.Task, "\r\n") || m.Task == "" || m.Attempt < 1 || m.Round < 1 {
		return "", errors.New("candidate message needs a summary, task, positive attempt and round")
	}
	runes := []rune(summary)
	if len(runes) > 72 {
		summary = string(runes[:71]) + "…"
	}
	return fmt.Sprintf("%s\n\nTask: %s\nAttempt: %d\nRound: %d\n", summary, m.Task, m.Attempt, m.Round), nil
}

func (r *Repo) Capture(ctx context.Context, worktree string, message Message) (string, error) {
	text, err := message.text()
	if err != nil {
		return "", err
	}
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return "", err
	}
	if _, err := r.run(ctx, path, nil, nil, "add", "-A"); err != nil {
		return "", err
	}
	status, err := r.run(ctx, path, nil, nil, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if len(status) == 0 && !r.PendingMerge(ctx, path) {
		return "", ErrNothingToCommit
	}
	if _, err := r.run(ctx, path, strings.NewReader(text), nil, "-c", "user.name=Theora Implementer", "-c", "user.email=theora@local", "commit", "-q", "-F", "-"); err != nil {
		return "", err
	}
	out, err := r.run(ctx, path, nil, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) Salvage(ctx context.Context, worktree, base, patchPath string) (n int, err error) {
	if err := commitID(base); err != nil {
		return 0, err
	}
	path, err := r.taskTree(ctx, worktree)
	if err != nil {
		return 0, err
	}
	dir, err := os.MkdirTemp(filepath.Join(r.path, ".theora"), "index-")
	if err != nil {
		return 0, fmt.Errorf("temporary index directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	if _, err := r.run(ctx, path, nil, env, "read-tree", "HEAD"); err != nil {
		return 0, err
	}
	if _, err := r.run(ctx, path, nil, env, "add", "-A"); err != nil {
		return 0, err
	}
	patchPath, err = filepath.Abs(patchPath)
	if err != nil {
		return 0, fmt.Errorf("salvage path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(patchPath), 0700); err != nil {
		return 0, fmt.Errorf("salvage directory: %w", err)
	}
	if err := os.WriteFile(patchPath, nil, 0600); err != nil {
		return 0, fmt.Errorf("write salvage patch: %w", err)
	}
	if _, err := r.run(ctx, path, nil, env, "diff", "--cached", "--binary", "--no-ext-diff", "--no-textconv", "--output="+patchPath, base, "--"); err != nil {
		return 0, err
	}
	info, err := os.Stat(patchPath)
	if err != nil {
		return 0, fmt.Errorf("salvage patch size: %w", err)
	}
	return int(info.Size()), nil
}

func diffRange(base, head string) (string, error) {
	if err := commitID(base); err != nil {
		return "", err
	}
	if err := commitID(head); err != nil {
		return "", err
	}
	return base + ".." + head, nil
}

type FileChange struct {
	Status string
	Path   string
}

func (r *Repo) ChangedFiles(ctx context.Context, base, head string) ([]string, error) {
	revisions, err := diffRange(base, head)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "diff", "--name-only", "--no-renames", "-z", revisions, "--")
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

func (r *Repo) ChangedFileStatus(ctx context.Context, base, head string) ([]FileChange, error) {
	revisions, err := diffRange(base, head)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "diff", "--name-status", "--no-renames", "-z", revisions, "--")
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return nil, fmt.Errorf("unexpected git diff --name-status output")
	}
	changes := make([]FileChange, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		status := "M"
		if fields[i] == "D" {
			status = "D"
		}
		changes = append(changes, FileChange{Status: status, Path: fields[i+1]})
	}
	slices.SortFunc(changes, func(a, b FileChange) int { return strings.Compare(a.Path, b.Path) })
	return changes, nil
}

func (r *Repo) Diff(ctx context.Context, base, head string, limit int) ([]byte, bool, error) {
	if limit < 1 || limit > outputLimit/2 {
		return nil, false, errors.New("diff limit must be 1..524288 bytes")
	}
	revisions, err := diffRange(base, head)
	if err != nil {
		return nil, false, err
	}
	return r.execute(ctx, r.path, nil, nil, limit, "diff", "--no-ext-diff", "--no-textconv", revisions, "--")
}

func (r *Repo) DiffStat(ctx context.Context, base, head string) ([]byte, error) {
	revisions, err := diffRange(base, head)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "diff", "--stat", "--no-ext-diff", "--no-textconv", revisions, "--")
	return bytes.TrimSpace(out), err
}
