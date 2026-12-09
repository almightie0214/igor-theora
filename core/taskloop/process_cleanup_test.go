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
		checkFinishedFiles(t, f.result().Dir)
		// testdir.SRT checks and reclaims any grants left by this run.
	})
	processGrantFailureCase(t)
}

func checkFinishedFiles(t *testing.T, dir string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var transcripts int
	for _, file := range files {
		name := file.Name()
		if strings.HasPrefix(name, "transcript-") && strings.HasSuffix(name, ".jsonl") {
			transcripts++
			continue
		}
		if name != "result.json" && !strings.HasSuffix(name, ".history.md") {
			t.Errorf("execution file left after Task finished: %s", filepath.Join(dir, name))
		}
	}
	if transcripts == 0 {
		t.Error("finished Task lost its session transcripts")
	}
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
