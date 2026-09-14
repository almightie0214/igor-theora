package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestProcessExecutableNameAndReplay(t *testing.T) {
	s, c := processFixture(t)
	executable := c.Executable
	t.Setenv("PATH", filepath.Dir(executable))
	c.Executable = filepath.Base(executable)
	raw, _ := json.Marshal(c)
	check := func(context.Context, ProcessApproval) error { return nil }
	r, err := s.spawnProcess(context.Background(), c, check)
	if err != nil || !r.Activated || !r.Exited || r.ExitCode != 0 {
		t.Fatalf("named process: %+v, %v", r, err)
	}
	if runtime.GOOS == "windows" && r.Status != ToolSucceeded {
		t.Fatalf("unsettled Windows process: %+v", r)
	}
	if r.Executable != executable || r.ExecutableDigest == ([32]byte{}) || r.RequestDigest != sha256.Sum256(raw) {
		t.Fatalf("lost executable or request identity: %+v", r)
	}
	t.Setenv("PATH", t.TempDir())
	again, err := s.spawnProcess(context.Background(), c, check)
	if err != nil || !reflect.DeepEqual(r, again) {
		t.Fatalf("PATH change altered replay: %+v, %v", again, err)
	}
}

func TestProcessExecutableInput(t *testing.T) {
	for _, name := range []string{"git", "go", "git.exe"} {
		raw, _ := json.Marshal(map[string]any{"executable": name, "args": []string{"status", "--short"}})
		_, err := decodeNativeTool(InvocationToolCall{ID: "call", Invocation: "inv", Name: "process.run", Arguments: raw})
		if err != nil {
			t.Fatalf("name %q rejected before dispatch: %v", name, err)
		}
	}
	for _, name := range []string{"", ".", "..", "./git", `bin\git.exe`, `C:git.exe`, "bad\x00name"} {
		if validProcessExecutable(name) {
			t.Errorf("accepted relative or invalid executable %q", name)
		}
	}
}

func TestProcessMissingExecutableSettlesFailure(t *testing.T) {
	s, c := processFixture(t)
	t.Setenv("PATH", t.TempDir())
	c.Executable = "theora-nonexistent-executable"
	r, err := s.spawnProcess(context.Background(), c, func(context.Context, ProcessApproval) error { return nil })
	if err != nil || r.Status != ToolFailed || r.PID != 0 || r.Error != "executable identity unavailable" {
		t.Fatalf("missing executable must be a pre-activation Tool failure: %+v, %v", r, err)
	}
}

func TestProcessRelativePATHNotExecuted(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Even a deliberately enabled exec.ErrDot override must not admit a relative
	// resolution. No current-directory executable is launched by this check.
	t.Setenv("PATH", ".")
	t.Setenv("GODEBUG", "execerrdot=0")
	name := "theora-path-canary"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	t.Chdir(t.TempDir())
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveProcessExecutable(name); err == nil {
		t.Fatal("accepted current-directory PATH result")
	}
}
