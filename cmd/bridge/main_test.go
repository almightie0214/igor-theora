package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRunRejectsMissingArgumentsWithJSONDiagnostic(t *testing.T) {
	var stderr bytes.Buffer
	if exit := run(nil, &stderr); exit != 2 {
		t.Fatalf("run() exit = %d, want 2", exit)
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &record); err != nil {
		t.Fatalf("stderr is not JSON: %v: %s", err, stderr.String())
	}
	for _, field := range []string{"time", "level", "component", "event", "pid", "error", "operation", "reason"} {
		if _, ok := record[field]; !ok {
			t.Fatalf("record missing %q: %#v", field, record)
		}
	}
	if record["component"] != "bridge" || record["event"] != "bridge_invocation_failed" {
		t.Fatalf("record = %#v", record)
	}
}

func TestRunDoesNotLogUnvalidatedSpawnIdentity(t *testing.T) {
	invalidSpawnID := "not-a-valid-spawn-identity"
	var stderr bytes.Buffer
	if exit := run([]string{"--data-dir", t.TempDir(), "--spawn-id", invalidSpawnID}, &stderr); exit != 2 {
		t.Fatalf("run() exit = %d, want 2", exit)
	}
	if bytes.Contains(stderr.Bytes(), []byte(invalidSpawnID)) {
		t.Fatalf("stderr includes unvalidated spawn identity: %s", stderr.String())
	}
}

func TestRunReportsResourceInitializationFailure(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dataDir, "bridge.sqlite3"), 0o700); err != nil {
		t.Fatalf("create invalid database path: %v", err)
	}
	var stderr bytes.Buffer
	exit := run([]string{"--data-dir", dataDir, "--spawn-id", "0123456789abcdef0123456789abcdef"}, &stderr)
	if exit != 1 {
		t.Fatalf("run() exit = %d, want 1; stderr = %s", exit, stderr.String())
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &record); err != nil {
		t.Fatalf("stderr is not JSON: %v: %s", err, stderr.String())
	}
	if record["event"] != "bridge_failed" || record["reason"] != "runtime_failure" {
		t.Fatalf("record = %#v", record)
	}
}

func TestRunAcceptsRequiredArguments(t *testing.T) {
	var stderr bytes.Buffer
	exit := run([]string{"--data-dir", t.TempDir(), "--spawn-id", "0123456789abcdef0123456789abcdef"}, &stderr)
	if exit != 0 {
		t.Fatalf("run() exit = %d, want 0; stderr = %s", exit, stderr.String())
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &record); err != nil {
		t.Fatalf("stderr is not JSON: %v: %s", err, stderr.String())
	}
	for _, field := range []string{"time", "level", "component", "event", "pid", "spawn_id"} {
		if _, ok := record[field]; !ok {
			t.Fatalf("record missing %q: %#v", field, record)
		}
	}
	if record["component"] != "bridge" || record["event"] != "bridge_stopped" {
		t.Fatalf("record = %#v", record)
	}
}
