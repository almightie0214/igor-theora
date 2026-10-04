package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// TaskPaths is a private physical allocation domain for one Task WorkflowRun. Every
// Run keeps its own allocation below it; continuing a work session keeps the
// original receipt and files. Planning creates nothing and grants no authority.
type TaskPaths struct {
	Worktrees string
	Scratch   string
}

func PlanTaskPaths(worktrees, scratch, project, goal, task, workflow string) (TaskPaths, error) {
	if !filepath.IsAbs(worktrees) || !filepath.IsAbs(scratch) || !validKey(project) || !validKey(goal) || !validKey(task) {
		return TaskPaths{}, ErrConflict
	}
	identity, _ := json.Marshal([]string{project, goal, task, workflow})
	digest := sha256.Sum256(identity)
	// A compact allocation container leaves room for Git's own Windows paths.
	// A prefix collision only shares an exclusive domain; worktree receipts still
	// authenticate the complete Task/Run identity and never adopt another work.
	directory := fmt.Sprintf("task-%x", digest[:12])
	return TaskPaths{Worktrees: filepath.Join(worktrees, directory), Scratch: filepath.Join(scratch, directory)}, nil
}

// AllocateTaskPaths validates the exact Flow reservation before either mkdir.
// Existing containers are accepted only at their original physical locations;
// no child, receipt, dirty checkout or incomplete allocation is changed.
func AllocateTaskPaths(ctx context.Context, paths TaskPaths, authorize func(context.Context, string) error) error {
	if authorize == nil {
		return ErrConflict
	}
	for _, path := range []string{paths.Worktrees, paths.Scratch} {
		if err := authorize(ctx, path); err != nil {
			return err
		}
		if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		actual, err := physicalDirectory(path)
		if err != nil || actual != path {
			return errors.Join(ErrConflict, err)
		}
	}
	return nil
}
