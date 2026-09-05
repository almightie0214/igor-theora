package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRunRejectsUnknownArgumentWithJSONDiagnostic(t *testing.T) {
	var stderr bytes.Buffer
	if exit := run([]string{"--unknown"}, &stderr); exit != 2 {
		t.Fatalf("run() exit = %d, want 2", exit)
	}
	assertLogRecord(t, stderr.Bytes(), "maestro", "maestro_invocation_failed")
}

func TestRunRejectsExplicitEmptyBridgeBinary(t *testing.T) {
	var stderr bytes.Buffer
	if exit := run([]string{"--bridge-bin", ""}, &stderr); exit != 2 {
		t.Fatalf("run() exit = %d, want 2", exit)
	}
	assertLogRecord(t, stderr.Bytes(), "maestro", "maestro_invocation_failed")
}

func TestRunRejectsExplicitEmptyDataDirectory(t *testing.T) {
	bridgePath := filepath.Join(t.TempDir(), "bridge")
	if err := os.WriteFile(bridgePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if exit := run([]string{"--bridge-bin", bridgePath, "--data-dir", ""}, &stderr); exit != 2 {
		t.Fatalf("run() exit = %d, want 2", exit)
	}
	assertLogRecord(t, stderr.Bytes(), "maestro", "maestro_invocation_failed")
}

func TestRunAcceptsConfigurationBeforeSpawnFailure(t *testing.T) {
	bridgePath := filepath.Join(t.TempDir(), "bridge")
	if err := os.WriteFile(bridgePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	exit := run([]string{"--bridge-bin", bridgePath, "--data-dir", t.TempDir()}, &stderr)
	if exit != 1 {
		t.Fatalf("run() exit = %d, want 1 for executable load failure; stderr = %s", exit, stderr.String())
	}
	assertLogRecord(t, firstLine(stderr.Bytes()), "maestro", "maestro_starting")
}

func assertLogRecord(t *testing.T, line []byte, component, event string) {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal(firstLine(line), &record); err != nil {
		t.Fatalf("stderr is not JSON: %v: %s", err, line)
	}
	for _, field := range []string{"time", "level", "pid"} {
		if _, ok := record[field]; !ok {
			t.Fatalf("record missing %q: %#v", field, record)
		}
	}
	if record["component"] != component || record["event"] != event {
		t.Fatalf("record = %#v", record)
	}
}

func firstLine(output []byte) []byte {
	if index := bytes.IndexByte(output, '\n'); index >= 0 {
		return output[:index]
	}
	return output
}
