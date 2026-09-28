package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunRejectsUnknownArgumentWithJSONDiagnostic(t *testing.T) {
	var stderr bytes.Buffer
	if exit := run([]string{"--unknown"}, &stderr); exit != 2 {
		t.Fatalf("run() exit = %d, want 2", exit)
	}
	assertLogRecord(t, stderr.Bytes(), "maestro", "maestro_invocation_failed")
}

func TestRunRejectsRemovedCapacityArgument(t *testing.T) {
	var stderr bytes.Buffer
	if exit := run([]string{"--capacity", "1"}, &stderr); exit != 2 {
		t.Fatalf("run() exit = %d, want 2", exit)
	}
	if !bytes.Contains(stderr.Bytes(), []byte("flag provided but not defined: -capacity")) {
		t.Fatalf("removed capacity argument was not rejected: %s", stderr.String())
	}
}

func TestRunRejectsInvalidPeerRequestTimeout(t *testing.T) {
	for _, value := range []string{"0s", "-1s", "invalid"} {
		var stderr bytes.Buffer
		if exit := run([]string{"--peer-request-timeout", value}, &stderr); exit != 2 {
			t.Fatalf("timeout %s: exit = %d", value, exit)
		}
		if !bytes.Contains(stderr.Bytes(), []byte("timeout")) {
			t.Fatalf("missing timeout diagnostic: %s", stderr.String())
		}
	}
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
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	exit := runWithContext(ctx, []string{"--bridge-bin", bridgePath, "--data-dir", t.TempDir()}, &stderr)
	if exit != 0 {
		t.Fatalf("runWithContext() exit = %d, want 0 after exhausted operator stop; stderr = %s", exit, stderr.String())
	}
	assertLogRecord(t, firstLine(stderr.Bytes()), "maestro", "maestro_starting")
	if !bytes.Contains(stderr.Bytes(), []byte(`"event":"bridge_restart_exhausted"`)) {
		t.Fatalf("stderr lacks exhausted event after bounded start failures: %s", stderr.String())
	}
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
