package taskloop_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 101: finishing a Task removes its workspace and write grants, and reports a failed grant cleanup separately from landing.
func TestSRTProcessTaskCleanup(t *testing.T) {
	t.Run("workspace and grants", func(t *testing.T) {
		f := newTask(t)
		testdir.SRT(t)
		f.opts.StartWorker = nil
		f.finish()
		processCheckWorkspace(t, f)
		// testdir.SRT checks and reclaims any grants left by this run.
	})
	processGrantFailureCase(t)
}

func processCheckWorkspace(t *testing.T, f *taskFixture) {
	t.Helper()
	for line := range strings.SplitSeq(f.log.String(), "\n") {
		if path, ok := strings.CutPrefix(line, "workspace "); ok && filepath.IsAbs(path) {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("workspace after run: %s: %v", path, err)
			}
			return
		}
	}
	t.Fatal("run did not announce its workspace")
}
