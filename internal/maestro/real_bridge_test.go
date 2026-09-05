package maestro

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// This complements the fault-injection helper with the production Bridge boot
// path, real SQLite lease, default policy, and an actual process crash.
func TestRealBridgeCrashRestartsAfterWaitAndStopsGracefully(t *testing.T) {
	binary := buildRealBridge(t)
	output := newSafeBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	children := make(chan *childRecord, 2)
	result := make(chan error, 1)
	dependencies := defaultSupervisorDependencies()
	dataDir := t.TempDir()
	var previous *childRecord
	dependencies.start = func(config Config, generation uint64, spawnID string) (*childRecord, error) {
		if previous != nil && previous.command.ProcessState == nil {
			t.Error("replacement started before previous generation Wait")
		}
		child, err := startChild(config, generation, spawnID)
		if err == nil {
			previous = child
			select {
			case children <- child:
			default:
				t.Error("unexpected extra generation")
				cancel()
			}
		}
		return child, err
	}
	go func() {
		result <- runSupervisor(ctx, Config{BridgeBin: binary, DataDir: dataDir},
			testLogger(output), NewStderrSink(output), defaultSupervisorSettings(), dependencies)
	}()
	settled := false
	t.Cleanup(func() {
		cancel()
		if !settled {
			_ = awaitRunResult(t, result)
		}
	})
	first := awaitRealChild(t, children)
	waitForGenerationEvent(t, output, 1, "bridge_heartbeat")
	if err := first.process.Kill(); err != nil {
		t.Fatalf("crash owned real Bridge: %v", err)
	}
	second := awaitRealChild(t, children)
	waitForGenerationEvent(t, output, 2, "bridge_ready")
	cancel()
	err := awaitRunResult(t, result)
	settled = true
	if err != nil {
		t.Fatalf("operator stop after real Bridge replacement: %v", err)
	}
	assertRealGenerations(t, first, second, output)
}

func buildRealBridge(t *testing.T) string {
	t.Helper()
	name := "bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	command := exec.Command("go", "build", "-o", binary, "../../cmd/bridge")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build real Bridge: %v\n%s", err, output)
	}
	return binary
}

func awaitRealChild(t *testing.T, children <-chan *childRecord) *childRecord {
	t.Helper()
	select {
	case child := <-children:
		return child
	case <-time.After(10 * time.Second):
		t.Fatal("real Bridge was not spawned")
		return nil
	}
}

func waitForGenerationEvent(t *testing.T, output *safeBuffer, generation uint64, event string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		data := output.Bytes()
		if end := bytes.LastIndexByte(data, '\n'); end >= 0 {
			for _, record := range decodeLogLines(t, data[:end+1]) {
				if record["event"] == event && record["generation"] == float64(generation) {
					return record
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("generation %d did not emit %s: %s", generation, event, output.Bytes())
	return nil
}

func assertRealGenerations(t *testing.T, first, second *childRecord, output *safeBuffer) {
	t.Helper()
	if first.spawnID == second.spawnID || first.generation != 1 || second.generation != 2 {
		t.Fatal("replacement did not receive a fresh generation and spawn identity")
	}
	if first.command.ProcessState == nil || second.command.ProcessState == nil {
		t.Fatal("real Bridge generation missing Wait receipt")
	}
	if !second.command.ProcessState.Success() {
		t.Fatalf("replacement exit: %s", second.command.ProcessState)
	}
	records := decodeLogLines(t, output.Bytes())
	restarts := findLogEvents(t, records, "bridge_restarting")
	if len(restarts) != 1 || restarts[0]["backoff"] != "250ms" {
		t.Fatalf("default first replacement backoff: %#v", restarts)
	}
	for _, record := range records {
		if record["component"] == "bridge" && record["event"] == "bridge_stopped" &&
			record["spawn_id"] == second.spawnID && record["reason"] == "maestro_stop" {
			return
		}
	}
	t.Fatal("real Bridge did not acknowledge matching Maestro shutdown")
}
