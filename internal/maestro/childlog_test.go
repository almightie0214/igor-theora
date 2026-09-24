package maestro

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestDrainChildLogsPassesValidLineByteForByte(t *testing.T) {
	child := &childRecord{pid: 42, spawnID: "0123456789abcdef0123456789abcdef"}
	line := []byte(`{"time":"2026-01-01T00:00:00Z","level":"INFO","component":"bridge","event":"bridge_ready","pid":42,"spawn_id":"0123456789abcdef0123456789abcdef","message":"literal <>&"}` + "\n")
	var passed bytes.Buffer
	var diagnostics bytes.Buffer
	if err := drainChildLogs(bytes.NewReader(line), &passed, testLogger(&diagnostics), child); err != nil {
		t.Fatalf("drainChildLogs() error = %v", err)
	}
	if !bytes.Equal(passed.Bytes(), line) {
		t.Fatalf("passed line = %q, want byte-identical %q", passed.Bytes(), line)
	}
	if diagnostics.Len() != 0 {
		t.Fatalf("unexpected diagnostic = %s", diagnostics.Bytes())
	}
}

func TestDrainChildLogsRecordsConfigurationFailureReceipt(t *testing.T) {
	child := &childRecord{pid: 42, spawnID: "0123456789abcdef0123456789abcdef"}
	line := []byte(`{"time":"2026-01-01T00:00:00Z","level":"ERROR","component":"bridge","event":"bridge_configuration_failed","pid":42,"spawn_id":"0123456789abcdef0123456789abcdef","reason":"invalid_configuration"}` + "\n")
	if err := drainChildLogs(bytes.NewReader(line), io.Discard, testLogger(io.Discard), child); err != nil {
		t.Fatal(err)
	}
	if !child.configurationFailure {
		t.Fatal("identity-validated configuration failure receipt was not recorded")
	}
}

func TestDrainChildLogsRecoversAfterOversizedLine(t *testing.T) {
	child := &childRecord{pid: 42, spawnID: "0123456789abcdef0123456789abcdef"}
	valid := `{"time":"2026-01-01T00:00:00Z","level":"INFO","component":"bridge","event":"bridge_ready","pid":42,"spawn_id":"0123456789abcdef0123456789abcdef"}` + "\n"
	input := strings.NewReader(strings.Repeat("x", maxLogLineSize+100) + "\n" + valid)
	var passed bytes.Buffer
	var diagnostics bytes.Buffer
	if err := drainChildLogs(input, &passed, testLogger(&diagnostics), child); err != nil {
		t.Fatalf("drainChildLogs() error = %v", err)
	}
	if passed.String() != valid {
		t.Fatalf("passed lines = %q, want %q", passed.String(), valid)
	}
	findLogEvent(t, decodeLogLines(t, diagnostics.Bytes()), "bridge_log_invalid")
}

func TestDrainChildLogsRejectsWrongRequiredFieldTypes(t *testing.T) {
	child := &childRecord{pid: 42, spawnID: "0123456789abcdef0123456789abcdef"}
	for _, field := range []string{
		`"time":true`,
		`"level":{}`,
		`"event":[]`,
	} {
		t.Run(field, func(t *testing.T) {
			line := `{"time":"2026-01-01T00:00:00Z","level":"INFO","component":"bridge","event":"bridge_ready","pid":42,"spawn_id":"0123456789abcdef0123456789abcdef"}` + "\n"
			line = strings.Replace(line, map[string]string{
				`"time":true`: `"time":"2026-01-01T00:00:00Z"`,
				`"level":{}`:  `"level":"INFO"`,
				`"event":[]`:  `"event":"bridge_ready"`,
			}[field], field, 1)
			var passed bytes.Buffer
			var diagnostics bytes.Buffer
			if err := drainChildLogs(strings.NewReader(line), &passed, testLogger(&diagnostics), child); err != nil {
				t.Fatalf("drainChildLogs() error = %v", err)
			}
			if passed.Len() != 0 {
				t.Fatalf("wrongly typed log was passed through: %s", passed.Bytes())
			}
			diagnostic := findLogEvent(t, decodeLogLines(t, diagnostics.Bytes()), "bridge_log_invalid")
			if diagnostic["reason"] != "invalid_required_field" {
				t.Fatalf("diagnostic = %#v", diagnostic)
			}
		})
	}
}

func TestStderrSinkCompletesShortWrites(t *testing.T) {
	writer := &limitedWriter{limit: 3}
	input := []byte("complete log line\n")
	written, err := NewStderrSink(writer).Write(input)
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if written != len(input) || !bytes.Equal(writer.Bytes(), input) {
		t.Fatalf("Write() = %d, bytes = %q", written, writer.Bytes())
	}
}

type limitedWriter struct {
	bytes.Buffer
	limit int
}

func (writer *limitedWriter) Write(data []byte) (int, error) {
	if len(data) > writer.limit {
		data = data[:writer.limit]
	}
	return writer.Buffer.Write(data)
}
