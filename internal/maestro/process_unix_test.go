//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package maestro

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

func TestRealMaestroUnixGroupStopUsesBridgeControlPipe(t *testing.T) {
	bridge := buildRealBridge(t)
	maestro := buildUnixMaestro(t)
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(signal.String(), func(t *testing.T) {
			process := startUnixBinary(t, maestro, "--bridge-bin", bridge, "--data-dir", t.TempDir())
			ready := waitForGenerationEvent(t, process.log, 1, "bridge_ready")
			maestroPID := process.command.Process.Pid
			assertSeparateUnixGroups(t, maestroPID, int(ready["pid"].(float64)))
			// This private test-created group models foreground-group delivery.
			// Maestro has not been Waited/reaped, so its group ID cannot be reused.
			if err := syscall.Kill(-maestroPID, signal); err != nil {
				t.Fatal(err)
			}
			if err := process.wait(); err != nil {
				t.Fatalf("group stop: %v\n%s", err, process.log.Bytes())
			}
			assertUnixMaestroStop(t, process.log)
		})
	}
}

func assertSeparateUnixGroups(t *testing.T, maestroPID, bridgePID int) {
	t.Helper()
	testGroup, err := unix.Getpgid(0)
	if err != nil {
		t.Fatal(err)
	}
	maestroGroup, err := unix.Getpgid(maestroPID)
	if err != nil || maestroGroup != maestroPID || maestroGroup == testGroup {
		t.Fatalf("Maestro is not in its private test group: pgid %d, error %v", maestroGroup, err)
	}
	bridgeGroup, err := unix.Getpgid(bridgePID)
	if err != nil || bridgeGroup != bridgePID || bridgeGroup == maestroGroup {
		t.Fatalf("Bridge inherited operator group: pgid %d, error %v", bridgeGroup, err)
	}
}

func assertUnixMaestroStop(t *testing.T, output *safeBuffer) {
	t.Helper()
	records := decodeLogLines(t, output.Bytes())
	if len(findLogEvents(t, records, "bridge_spawned")) != 1 {
		t.Fatal("operator group stop restarted Bridge")
	}
	findLogEvent(t, records, "bridge_exited")
	findLogEvent(t, records, "maestro_stopped")
	for _, record := range records {
		if record["component"] == "bridge" && record["event"] == "bridge_stopped" && record["reason"] == "maestro_stop" {
			return
		}
	}
	t.Fatalf("Bridge did not stop through its control pipe: %s", output.Bytes())
}

func TestRealDirectBridgeUnixInterruptAndEOF(t *testing.T) {
	binary := buildRealBridge(t)
	for _, signal := range []syscall.Signal{syscall.SIGINT, 0} {
		t.Run(fmt.Sprint(signal), func(t *testing.T) {
			data := t.TempDir()
			process := startUnixBinary(t, binary, "--data-dir", data, "--spawn-id", strings.Repeat("a", 32))
			waitForLogEvent(t, process.log, "bridge_ready")
			if signal == 0 {
				if err := process.input.Close(); err != nil {
					t.Fatal(err)
				}
			} else if err := process.command.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}
			if err := process.wait(); err != nil {
				t.Fatalf("direct Bridge stop: %v\n%s", err, process.log.Bytes())
			}
			assertDirectUnixTerminal(t, process.output)
			verifyUnixLeaseReacquired(t, binary, data)
		})
	}
}

func assertDirectUnixTerminal(t *testing.T, output *safeBuffer) {
	t.Helper()
	decoder := bridgewire.NewEventDecoder(bytes.NewReader(output.Bytes()))
	var types []string
	for seq := uint64(0); ; seq++ {
		event, err := decoder.Decode()
		if err == io.EOF {
			break
		}
		if err != nil || event.Seq != seq || event.SpawnID != strings.Repeat("a", 32) {
			t.Fatalf("direct protocol: event %#v, error %v", event, err)
		}
		types = append(types, event.Type)
	}
	if len(types) < 3 || types[0] != "ready" || types[len(types)-2] != "stopping" || types[len(types)-1] != "stopped" {
		t.Fatalf("direct terminal order: %v", types)
	}
}

func verifyUnixLeaseReacquired(t *testing.T, binary, data string) {
	t.Helper()
	reopened := startUnixBinary(t, binary, "--data-dir", data, "--spawn-id", strings.Repeat("b", 32))
	waitForLogEvent(t, reopened.log, "bridge_ready")
	if err := reopened.input.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reopened.wait(); err != nil {
		t.Fatalf("reacquired Bridge stop: %v", err)
	}
}

type unixBinaryProcess struct {
	command *exec.Cmd
	input   io.WriteCloser
	log     *safeBuffer
	output  *safeBuffer
	waited  bool
}

func startUnixBinary(t *testing.T, binary string, arguments ...string) *unixBinaryProcess {
	t.Helper()
	process := &unixBinaryProcess{command: exec.Command(binary, arguments...), log: newSafeBuffer(), output: newSafeBuffer()}
	process.command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	process.command.WaitDelay = time.Second
	process.command.Stderr = NewStderrSink(process.log)
	// Expose only Write, avoiding the embedded bytes.Buffer ReaderFrom.
	process.command.Stdout = struct{ io.Writer }{process.output}
	var err error
	process.input, err = process.command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.command.Start(); err != nil {
		_ = process.input.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !process.waited {
			_ = process.command.Process.Signal(syscall.SIGTERM)
			_ = process.wait()
		}
	})
	return process
}

func (process *unixBinaryProcess) wait() error {
	process.waited = true
	// Only the exact owned process is force-stopped on test failure. Never use
	// a process-group kill for cleanup. Cmd.Wait joins its output readers.
	timer := time.AfterFunc(10*time.Second, func() { _ = process.command.Process.Kill() })
	defer timer.Stop()
	return process.command.Wait()
}

func buildUnixMaestro(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "maestro")
	command := exec.Command("go", "build", "-o", binary, "../../cmd/maestro")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build real Maestro: %v\n%s", err, output)
	}
	return binary
}
