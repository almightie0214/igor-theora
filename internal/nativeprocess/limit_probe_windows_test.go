package nativeprocess

import (
	"golang.org/x/sys/windows"
	"os"
	"testing"
	"unsafe"
)

func TestTerminatingPIDListProbe(t *testing.T) {
	command := Command(os.Args[0], "-test.run=^TestChildHelper$")
	command.Env = helperEnv("grandchild", t.TempDir())
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(command.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err = windows.TerminateJobObject(command.platform.job, 1); err != nil {
		t.Fatal(err)
	}
	if err = waitJobEmpty(command.platform.job); err != nil {
		t.Fatal(err)
	}
	ids, err := jobProcessIDs(command.platform.job)
	state, waitErr := windows.WaitForSingleObject(h, 0)
	var code uint32
	_ = windows.GetExitCodeProcess(h, &code)
	t.Log("exit code", code, "after Active0", "pids", ids, "query", err, "process state", state, "wait", waitErr)
	_ = command.Wait()
}

func TestZeroActiveProcessLimitProbe(t *testing.T) {
	host, err := OpenHost(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = host.Close(); hostMu.Lock(); currentHost = nil; hostMu.Unlock() }()
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	limits.BasicLimitInformation.ActiveProcessLimit = 0
	_, err = windows.SetInformationJobObject(host.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	t.Log("limit zero", err)
	if err != nil {
		return
	}
	err = Command("cmd.exe", "/d", "/c", "exit 0").Run()
	t.Log("launch with active limit zero", err)
	if err == nil {
		t.Fatal("zero limit did not block new child")
	}
}
