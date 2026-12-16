package main_test

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

// The test job outside this one remains responsible for all descendants.
func consoleJobObject(t *testing.T, flags uint32) (windows.Handle, string) {
	t.Helper()
	name := "Local\\theora-console-test-" + rand.Text()
	job, err := windows.CreateJobObject(nil, windows.StringToUTF16Ptr(name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(job); err != nil {
			t.Error(err)
		}
	})
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = flags
	limits.BasicLimitInformation.ActiveProcessLimit = 1
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		t.Fatal(err)
	}
	return job, "THEORA_TEST_CONSOLE_JOB=" + name
}

func TestConsoleWithoutChildren(t *testing.T) {
	t.Parallel()
	_, env := consoleJobObject(t, windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS)
	home, profile := testdir.Home(t)
	left := filepath.Join(home, "mcp-test", "interrupted")
	testdir.Write(t, left, "old")
	lines := make(chan string, 16)
	c := launchConsole(t, home, profile, testdir.ModelServer(t, testdir.Fixed(testdir.Text("OK"))), lines, env)
	c.waitCleanup()
	var status struct {
		OK    bool
		Error string `json:"cleanup_error"`
	}
	c.get("/api/health", &status)
	if !status.OK || status.Error != "" || c.guard != nil {
		t.Fatalf("no watcher: %+v", status)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("console did not clean", err)
	}
	watcherDiagnostic(t, c, lines, "정리 프로세스 사용 불가")
}

func TestSRTConsoleJobExit(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	job, env := consoleJobObject(t, windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	c, _, box, worker := processSessionFolders(t, home, profile, repo, nil, env)
	testdir.CheckKeptRepo(t, repo)
	c.terminate = func() error { return windows.TerminateJobObject(job, 1) }
	c.stop()
	checkSessionCleanup(t, home, repo, worker, box)
}
