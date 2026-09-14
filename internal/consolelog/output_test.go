package consolelog

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestConsoleRecordsPreserveDiagnosticsAndEscapeControls(t *testing.T) {
	var output bytes.Buffer
	w := &consoleWriter{destination: &output, color: true}
	record := []byte(`{"time":"2026-09-15T12:34:56Z","level":"ERROR","component":"bridge","msg":"failed\n\u001b[2J","event":"bridge_failed","pid":42,"error":"connection lost","count":9007199254740993}`)
	n, err := w.Write(record)
	if err != nil || n != len(record) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	text := output.String()
	for _, want := range []string{"\x1b[31mERROR\x1b[0m", "[bridge]", `failed\n\x1b[2J`, `error="connection lost"`, "count=9007199254740993", "event=bridge_failed", "pid=42"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	if strings.Count(text, "\n") != 1 || strings.Contains(text, "\x1b[2J") {
		t.Fatalf("unsafe console record: %q", text)
	}
}

func TestOutputSelectionAndHeartbeat(t *testing.T) {
	record := []byte(`{"level":"INFO","event":"bridge_heartbeat","msg":"Bridge heartbeat"}` + "\n")
	for _, format := range []string{"", "json", "text"} {
		t.Run(format, func(t *testing.T) {
			t.Setenv("THEORA_LOG_FORMAT", format)
			var output bytes.Buffer
			w := Output(&output)
			if n, err := w.Write(record); err != nil || n != len(record) {
				t.Fatalf("Write = %d, %v", n, err)
			}
			if format == "text" {
				if output.Len() != 0 {
					t.Fatal("heartbeat appeared in console")
				}
				_, _ = w.Write([]byte(`{"level":"WARN","event":"bridge_heartbeat","msg":"late"}`))
				if !strings.Contains(output.String(), "WARN") || strings.Contains(output.String(), "\x1b") {
					t.Fatalf("warning lost or redirected ANSI: %q", output.String())
				}
			} else if !bytes.Equal(output.Bytes(), record) {
				t.Fatal("redirected JSON changed")
			}
		})
	}
}

type shortWriter struct{ buffer bytes.Buffer }

func (w *shortWriter) Write(p []byte) (int, error) { return w.buffer.Write(p[:1]) }

type zeroWriter struct{}

func (zeroWriter) Write([]byte) (int, error) { return 0, nil }

func TestConsoleShortWrites(t *testing.T) {
	record := []byte(`{"level":"INFO","component":"maestro","msg":"ready"}`)
	var output shortWriter
	w := &consoleWriter{destination: &output}
	if n, err := w.Write(record); err != nil || n != len(record) || !strings.HasSuffix(output.buffer.String(), "ready\n") {
		t.Fatalf("short writes: %d, %v, %q", n, err, output.buffer.String())
	}
	w.destination = zeroWriter{}
	if _, err := w.Write(record); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("zero write: %v", err)
	}
}
