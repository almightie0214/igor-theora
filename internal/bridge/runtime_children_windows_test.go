//go:build windows

package bridge

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"golang.org/x/sys/windows"
)

func TestBridgeNativeChildHelper(t *testing.T) {
	if os.Getenv("THEORA_BRIDGE_CHILD_HELPER") != "1" {
		return
	}
	for {
		time.Sleep(time.Hour)
	}
}

func TestRuntimeCloseJoinsChildrenBeforeReleasingLease(t *testing.T) {
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	child := nativeprocess.Command(os.Args[0], "-test.run=^TestBridgeNativeChildHelper$")
	child.Env = append(os.Environ(), "THEORA_BRIDGE_CHILD_HELPER=1")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(child.Process.Pid))
	if err != nil {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Fatal(err)
	}
	defer windows.CloseHandle(process)
	waited := false
	defer func() {
		_ = windows.TerminateProcess(process, 1)
		if !waited {
			_ = child.Wait()
		}
	}()
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	state, err := windows.WaitForSingleObject(process, 0)
	if err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatal("runtime returned before native child exit", state, err)
	}
	waitErr := child.Wait()
	waited = true
	if err := waitErr; errors.Is(err, nativeprocess.ErrCleanupIncomplete) {
		t.Fatal(err)
	}
	reopened, err := openRuntime(t.Context(), config)
	if err != nil {
		t.Fatal("normal shutdown did not release the lease", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}
