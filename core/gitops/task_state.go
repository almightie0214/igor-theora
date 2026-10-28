package gitops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type TaskState struct {
	Head       string
	Operations []string
}

// TaskState reads only the owned checkout's HEAD and in-progress Git operations.
func (r *Repo) TaskState(ctx context.Context, path, branch string) (TaskState, error) {
	var state TaskState
	if !strings.HasPrefix(branch, "theora/") {
		return state, errors.New("task state requires a task branch")
	}
	path, err := r.treePath(path)
	if err != nil {
		return state, err
	}
	if err := r.ownedTree(ctx, path, branch); err != nil {
		return state, err
	}
	return r.readTaskState(ctx, path)
}

func (r *Repo) TaskMoveState(ctx context.Context, path, branch string) (TaskState, error) {
	if !strings.HasPrefix(branch, "theora/") {
		return TaskState{}, errors.New("task state requires a task branch")
	}
	path, err := r.treePath(path)
	if err != nil {
		return TaskState{}, err
	}
	registered, ok, err := r.RegisteredBranch(ctx, path)
	if err != nil {
		return TaskState{}, err
	}
	if !ok || registered != branch {
		return TaskState{}, errors.New("move registration branch mismatch")
	}
	top, err := r.run(ctx, path, nil, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return TaskState{}, err
	}
	if !samePath(path, strings.TrimSpace(string(top))) {
		return TaskState{}, errors.New("move path must equal repository toplevel")
	}
	return r.readTaskState(ctx, path)
}

func (r *Repo) readTaskState(ctx context.Context, path string) (TaskState, error) {
	var state TaskState
	var err error
	state.Head, err = r.WorktreeHead(ctx, path)
	if err != nil {
		return TaskState{}, err
	}
	for _, name := range []string{"MERGE_HEAD", "BISECT_LOG", "BISECT_START", "CHERRY_PICK_HEAD", "rebase-apply", "rebase-merge", "sequencer"} {
		out, err := r.run(ctx, path, nil, nil, "rev-parse", "--path-format=absolute", "--git-path", name)
		if err != nil {
			return TaskState{}, err
		}
		value, exists, err := taskOperation(ctx, strings.TrimSpace(string(out)), name == "MERGE_HEAD")
		if err != nil {
			return TaskState{}, fmt.Errorf("read git operation %s: %w", name, err)
		}
		if exists {
			state.Operations = append(state.Operations, name+"="+value)
		}
	}
	return state, nil
}

func (r *Repo) TaskCommitTree(ctx context.Context, commit string) (string, error) {
	if err := commitID(commit); err != nil {
		return "", err
	}
	out, err := r.run(ctx, r.path, nil, nil, "rev-parse", commit+"^{tree}")
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(out))
	if err := commitID(id); err != nil {
		return "", err
	}
	return id, nil
}

func taskOperation(ctx context.Context, path string, merge bool) (string, bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if merge {
		data, err := os.ReadFile(path)
		return strings.TrimSpace(string(data)), true, err
	}
	hash := sha256.New()
	err = filepath.WalkDir(path, func(name string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(path, name)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			_, err = fmt.Fprintf(hash, "d%d:%s", len(rel), rel)
			return err
		}
		if entry.Type()&os.ModeType != 0 {
			return errors.New("git operation contains a non-regular file")
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(hash, "f%d:%s%d:", len(rel), rel, len(data))
		if err == nil {
			_, err = hash.Write(data)
		}
		return err
	})
	if err != nil {
		return "", false, err
	}
	return hex.EncodeToString(hash.Sum(nil)), true, nil
}
