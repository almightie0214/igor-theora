package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrNothingToCommit = errors.New("empty_candidate")

// Message supplies the task identity and submission summary for a candidate commit.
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

// Salvage records all non-ignored changes without using the worktree's index.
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

// Diff returns at most limit bytes (1..512 KiB), explicitly reporting truncation.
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

// SyncDiff shows both parent-relative changes, including a resolution that
// exactly selects one side (which a combined diff would omit).
func (r *Repo) SyncDiff(ctx context.Context, goal, main, candidate string, files []string) (string, error) {
	if _, err := diffRange(goal, candidate); err != nil {
		return "", err
	}
	if err := commitID(main); err != nil {
		return "", err
	}
	var b strings.Builder
	selected := map[string]bool{}
	for _, file := range files {
		selected[file] = true
		for _, parent := range []string{goal, main} {
			fmt.Fprintf(&b, "\n## Conflict file %s: %s..%s\n", file, parent, candidate)
			if err := r.syncFileDiff(ctx, &b, parent, candidate, []string{file}); err != nil {
				return "", err
			}
		}
	}
	changed, err := r.ChangedFiles(ctx, goal, candidate)
	if err != nil {
		return "", err
	}
	var outside []string
	for _, file := range changed {
		if !selected[file] {
			outside = append(outside, file)
		}
	}
	b.WriteString("\n## Changes outside conflict files\n" + strings.Join(outside, "\n") + "\n")
	if len(outside) > 0 {
		if err := r.syncFileDiff(ctx, &b, goal, candidate, outside); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func (r *Repo) syncFileDiff(ctx context.Context, b *strings.Builder, parent, candidate string, files []string) error {
	const limit = 512 * 1024
	remaining := limit - b.Len()
	if remaining < 1 {
		b.WriteString("\n[diff truncated]\n")
		return nil
	}
	args := append([]string{"--literal-pathspecs", "diff", "--no-renames", "--no-ext-diff", "--no-textconv", parent, candidate, "--"}, files...)
	out, truncated, err := r.execute(ctx, r.path, nil, nil, remaining, args...)
	if err != nil {
		return err
	}
	b.Write(out)
	if truncated {
		b.WriteString("\n[diff truncated]\n")
	}
	return nil
}

func (r *Repo) DiffStat(ctx context.Context, base, head string) ([]byte, error) {
	revisions, err := diffRange(base, head)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, r.path, nil, nil, "diff", "--stat", "--no-ext-diff", "--no-textconv", revisions, "--")
	return bytes.TrimSpace(out), err
}
