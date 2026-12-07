package taskloop

import (
	"context"
	"os"
)

type workspaceState struct{}

func createWorkspaceDirectory(dir string, _ bool) error { return os.Mkdir(dir, 0700) }

func (r *run) driveWorkspace(_ string) (string, error) { return r.drive() }

func (r *run) cleanupWorkspace(_ context.Context, workspace string) error {
	return os.RemoveAll(workspace)
}

func (r *run) observeWorker(w Worker) Worker { return w }
