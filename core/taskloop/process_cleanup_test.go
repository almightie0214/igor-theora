package taskloop_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 101: finishing a Task removes its workspace and write grants.
func TestSRTProcessTaskCleanup(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	f := newTask(t)
	f.opts.StartWorker = nil
	reviewWrite := "echo changed > document.txt"
	if runtime.GOOS == "windows" {
		py := testdir.PrivateTempCommand(t, f.opts.Profile, f.task.Repo)
		testdir.WriteJSON(t, filepath.Join(f.task.Repo, gate.Filename), gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: py}}})
		f.git("add", "private_temp.py", gate.Filename)
		f.git("commit", "-m", "Check private temp in the gate")
		f.impl = turns(respond(call("shell", "command", py+" && echo ready > document.txt"), done()))
		reviewWrite = py + " && " + reviewWrite
	}
	read := call("read", "path", "document.txt")
	write := call("shell", "command", reviewWrite)
	f.review = testdir.Steps(testdir.Fixed(respond(read, write)),
		testdir.Check(testdir.NoFindings(), func(q codex.Request) {
			if got := testdir.ToolOutput(q, read.CallID); !strings.Contains(got, "ready") {
				t.Errorf("review read: %s", got)
			}
			got := testdir.ToolOutput(q, write.CallID)
			if runtime.GOOS == "windows" && !strings.Contains(got, "private temp ready") {
				t.Errorf("review private temp: %s", got)
			}
			if !strings.Contains(got, "exit_code=") || strings.Contains(got, "exit_code=0") {
				t.Errorf("review write was not refused: %s", got)
			}
		}))
	f.finish()
	processCheckWorkspace(t, f)
	checkFinishedFiles(t, f.result().Dir)
	// Directory cleanup checks and reclaims any grants left by this run.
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
	entries, err := os.ReadDir(filepath.Join(f.opts.Home, "theora-work"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("workspace after run: %v: %v", entries, err)
	}
}
