package taskloop

import (
	"context"
	"github.com/almightie0214/igor-theora/core/fileio"
	"os"
)

type workspaceState struct{}

func createWorkspaceDirectory(dir string, _ bool) error { return os.Mkdir(dir, 0700) }

func (r *run) driveWorkspace(_ string) (string, error) { return r.drive() }

func (r *run) cleanupWorkspace(_ context.Context, workspace string) error {
	return fileio.RemoveAll(workspace)
}

func (r *run) observeWorker(w Worker) Worker { return w }
