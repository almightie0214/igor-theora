package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

const commandTestSpawnID = "0123456789abcdef0123456789abcdef"

func TestRunRejectsMissingArgumentsWithJSONDiagnostic(t *testing.T) {
	var stderr bytes.Buffer
	if exit := run(nil, emptyInput(), io.Discard, &stderr); exit != 2 {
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
	if exit := run([]string{"--data-dir", t.TempDir(), "--spawn-id", invalidSpawnID}, emptyInput(), io.Discard, &stderr); exit != 2 {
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
	input, keepOpen := io.Pipe()
	defer keepOpen.Close()
	var stderr bytes.Buffer
	exit := run([]string{"--data-dir", dataDir, "--spawn-id", commandTestSpawnID}, input, io.Discard, &stderr)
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

func TestRunClassifiesTrustedAPIConfigurationFailure(t *testing.T) {
	apiPath := filepath.Join(t.TempDir(), "api.json")
	if err := os.WriteFile(apiPath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	input, keepOpen := io.Pipe()
	defer keepOpen.Close()
	var stderr bytes.Buffer
	exit := run([]string{
		"--data-dir", t.TempDir(), "--spawn-id", commandTestSpawnID,
		"--api-config", apiPath, "--local-no-auth",
	}, input, io.Discard, &stderr)
	if exit != 2 {
		t.Fatalf("run() exit = %d, want permanent configuration exit 2; stderr = %s", exit, stderr.String())
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &record); err != nil {
		t.Fatalf("stderr is not JSON: %v: %s", err, stderr.String())
	}
	if record["event"] != "bridge_configuration_failed" || record["reason"] != "invalid_configuration" ||
		record["configuration_owner"] != "bridge_configuration" ||
		record["reevaluate_after"] != "configuration_change_and_maestro_restart" {
		t.Fatalf("record = %#v", record)
	}
}

func TestRunRejectsRemovedCapacityFlag(t *testing.T) {
	var stderr bytes.Buffer
	exit := run([]string{"--capacity", "1"}, emptyInput(), io.Discard, &stderr)
	if exit != 2 || !strings.Contains(stderr.String(), "flag provided but not defined: -capacity") {
		t.Fatalf("removed capacity flag was not rejected: exit=%d stderr=%s", exit, stderr.String())
	}
}

func TestRunAcceptsRequiredArguments(t *testing.T) {
	command := `{"v":1,"type":"shutdown","spawn_id":"` + commandTestSpawnID + `","reason":"maestro_stop"}` + "\n"
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exit := run(
		[]string{"--data-dir", t.TempDir(), "--spawn-id", commandTestSpawnID},
		io.NopCloser(strings.NewReader(command)),
		&stdout,
		&stderr,
	)
	if exit != 0 {
		t.Fatalf("run() exit = %d, want 0; stderr = %s", exit, stderr.String())
	}
	assertLogEvents(t, stderr.Bytes(), "bridge_stopping", "bridge_stopped")
	decoder := bridgewire.NewEventDecoder(&stdout)
	for index, eventType := range []string{bridgewire.EventStopping, bridgewire.EventStopped} {
		event, err := decoder.Decode()
		if err != nil {
			t.Fatalf("Decode() error = %v", err)
		}
		if event.Type != eventType || event.Seq != uint64(index) {
			t.Fatalf("event = %#v, want type %q seq %d", event, eventType, index)
		}
	}
}

func emptyInput() io.ReadCloser {
	return io.NopCloser(bytes.NewReader(nil))
}

func assertLogEvents(t *testing.T, output []byte, want ...string) {
	t.Helper()
	lines := bytes.Split(bytes.TrimSpace(output), []byte("\n"))
	if len(lines) != len(want) {
		t.Fatalf("log line count = %d, want %d: %s", len(lines), len(want), output)
	}
	for index, line := range lines {
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("stderr line %d is not JSON: %v: %s", index, err, line)
		}
		for _, field := range []string{"time", "level", "component", "event", "pid", "spawn_id"} {
			if _, ok := record[field]; !ok {
				t.Fatalf("record missing %q: %#v", field, record)
			}
		}
		if record["component"] != "bridge" || record["event"] != want[index] {
			t.Fatalf("record = %#v", record)
		}
	}
}
