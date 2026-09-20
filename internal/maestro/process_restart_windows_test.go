package maestro

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"golang.org/x/sys/windows"
)

// The actual Maestro and Bridge binaries share one data directory across an
// abrupt parent exit and a failed replacement startup. Only owner HTTP commands
// create the retained Task and approval; no fixture writes their database rows.
func TestRealMaestroProcessRestartPreservesPendingWork(t *testing.T) {
	bridgeBinary := buildRealBridge(t)
	maestroBinary := filepath.Join(t.TempDir(), "maestro.exe")
	if output, err := exec.Command("go", "build", "-o", maestroBinary, "../../cmd/maestro").CombinedOutput(); err != nil {
		t.Fatalf("build real Maestro: %v\n%s", err, output)
	}
	api := supervisedProjectFixture(t)
	apiPath := filepath.Join(t.TempDir(), "api.json")
	raw, err := json.Marshal(api)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apiPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()

	first := startProcessMaestro(t, maestroBinary, bridgeBinary, dataDir, apiPath)
	initial := first.session(t)
	registerSupervisedTask(t, initial)
	before := querySupervisedTasks(t, initial)
	var approved flow.ExecutionScopeReceipt
	postAPI(t, initial, "/api/flow/scope/query", map[string]any{"Project": "project"}, &approved, 200)
	originalError := awaitProcessAdmissionError(t, initial)
	first.killAndWait(t)

	// A broken trusted config is an operational startup failure, not evidence
	// that the retained Task may be cleared or reported as completed.
	if err := os.WriteFile(apiPath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	failed := startProcessMaestro(t, maestroBinary, bridgeBinary, dataDir, apiPath)
	waitForGenerationEvent(t, failed.output, 4, "bridge_restart_exhausted")
	if strings.Contains(string(failed.output.Bytes()), `"event":"bridge_ready"`) {
		t.Fatal("broken config reported ready")
	}
	failed.killAndWait(t)
	if err := os.WriteFile(apiPath, raw, 0600); err != nil {
		t.Fatal(err)
	}

	resumed := startProcessMaestro(t, maestroBinary, bridgeBinary, dataDir, apiPath)
	current := resumed.session(t)
	after := querySupervisedTasks(t, current)
	if len(before.Goals) != 1 || len(after.Goals) != 1 || !reflect.DeepEqual(before.Goals[0].Bundle, after.Goals[0].Bundle) {
		t.Fatal("parent restart replaced or duplicated original Task", before, after)
	}
	var scope flow.ExecutionScopeReceipt
	postAPI(t, current, "/api/flow/scope/query", map[string]any{"Project": "project"}, &scope, 200)
	if scope.Revision != approved.Revision || scope.Revision != 1 {
		t.Fatal("original execution approval changed", approved, scope)
	}
	if currentError := awaitProcessAdmissionError(t, current); currentError != originalError {
		t.Fatal("unsupported model admission changed its next-action evidence", originalError, currentError)
	}
	resumed.killAndWait(t)
}

func awaitProcessAdmissionError(t *testing.T, session apiSession) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var observation struct{ AdmissionError string }
		postAPI(t, session, "/api/development/query", map[string]any{"Project": "project"}, &observation, 200)
		if observation.AdmissionError != "" {
			return observation.AdmissionError
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("fixture did not reach the model admission boundary")
	return ""
}

type processMaestroFixture struct {
	command *exec.Cmd
	result  chan error
	output  *safeBuffer
	child   windows.Handle
}

func startProcessMaestro(t *testing.T, binary, bridge, dataDir, apiPath string) *processMaestroFixture {
	t.Helper()
	f := &processMaestroFixture{output: newSafeBuffer(), result: make(chan error, 1)}
	f.command = exec.Command(binary, "--bridge-bin", bridge, "--data-dir", dataDir,
		"--api-config", apiPath, "--capacity", "2", "--port", "0", "--local-no-auth")
	f.command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	f.command.Stderr = NewStderrSink(f.output)
	if err := f.command.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { defer close(f.result); f.result <- f.command.Wait() }()
	t.Cleanup(func() {
		_ = f.command.Process.Kill()
		<-f.result
		if f.child != 0 {
			settleConsoleTestChild(t, f.child)
		}
	})
	return f
}

func (f *processMaestroFixture) session(t *testing.T) apiSession {
	t.Helper()
	spawn := waitForGenerationEvent(t, f.output, 1, "bridge_spawned")
	child, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(spawn["pid"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	f.child = child
	record := waitForBridgeEvent(t, f.output, spawn["spawn_id"], "bridge_api_listening")
	waitForGenerationEvent(t, f.output, 1, "bridge_ready")
	origin, ok := record["origin"].(string)
	if !ok || origin == "" {
		t.Fatal("real Bridge did not report an API origin", record)
	}
	return apiSession{Origin: origin, Project: "project"}
}

func waitForBridgeEvent(t *testing.T, output *safeBuffer, spawnID any, event string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		data := output.Bytes()
		if end := bytes.LastIndexByte(data, '\n'); end >= 0 {
			for _, record := range decodeLogLines(t, data[:end+1]) {
				if record["component"] == "bridge" && record["spawn_id"] == spawnID && record["event"] == event {
					return record
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("owned Bridge did not emit %s: %s", event, output.Bytes())
	return nil
}

func (f *processMaestroFixture) killAndWait(t *testing.T) {
	t.Helper()
	if err := f.command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	err := <-f.result
	if err == nil {
		t.Fatal("abrupt Maestro exit was reported clean")
	}
	if f.child != 0 {
		settleConsoleTestChild(t, f.child)
		f.child = 0
	}
}
