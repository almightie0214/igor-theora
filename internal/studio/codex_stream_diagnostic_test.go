package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestCodexStreamFailureRetainsSafeStage(t *testing.T) {
	raw := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r\",\"status\":\"in_progress\"}}\n\n" + "data: {\"type\":\"secret-event-name\",\"text\":\"private-reasoning-sentinel\"}\n\n"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, err := readCodexStream(ctx, cancel, io.NopCloser(strings.NewReader(raw)), codecRequest(), time.Second, nil)
	if err == nil {
		t.Fatal("unknown event accepted")
	}
	encoded, _ := json.Marshal(out)
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields["StreamFailure"]) == 0 {
		t.Fatal("HTTP200 stream failure lost all phase evidence")
	}
	if strings.Contains(string(encoded), "private-reasoning-sentinel") || strings.Contains(string(encoded), "secret-event-name") {
		t.Fatal("raw private stream leaked")
	}
	if out.Result.Terminal.Effect != "" || len(out.Events) != 0 {
		t.Fatal("diagnostic promoted incomplete stream")
	}
}

func TestCodexStreamDiagnosticStageAndFingerprint(t *testing.T) {
	created := `data: {"type":"response.created","response":{"id":"r","status":"in_progress"}}` + "\n\n"
	for _, tc := range []struct {
		name, raw, phase, reason string
		index                    int
	}{
		{"field", "secret-field: private\n\n", "frame_parse", "sse_unsupported_field", 0},
		{"json", "data: {private\n\n", "frame_parse", "sse_invalid_json", 0},
		{"unknown", created + "data: {\"type\":\"response.unrecognized_secret\"}\n\n", "event_apply", "unsupported", 1},
		{"no-terminal", created, "missing_terminal", "invalid", 1},
		{"partial", "data: {", "unfinished_frame", "invalid", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := DecodeCodexInvocation(codecRequest(), []byte(tc.raw))
			if err == nil || out.StreamFailure == nil {
				t.Fatal("failure missing")
			}
			d := out.StreamFailure
			if d.Phase != tc.phase || d.Reason != tc.reason || d.FrameIndex != tc.index {
				t.Fatal("wrong stage", d)
			}
			if d.BytesRead != uint64(len(tc.raw)) || d.PrefixSHA256 != sha256.Sum256([]byte(tc.raw)) || !d.EOF {
				t.Fatal("wrong observed prefix", d)
			}
		})
	}
}

func TestCodexStreamDiagnosticTransportAndCapture(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	body := io.NopCloser(io.MultiReader(strings.NewReader(`data: {"type":"response.created","response":{"id":"r","status":"in_progress"}}`+"\n\n"), iotest.ErrReader(errors.New("private-transport-sentinel"))))
	out, err := readCodexStream(ctx, cancel, body, codecRequest(), time.Second, nil)
	if err == nil || out.StreamFailure == nil || out.StreamFailure.Phase != "transport_read" || out.StreamFailure.EOF {
		t.Fatal("transport diagnostic", err)
	}
	if strings.Contains(err.Error(), "private-transport-sentinel") {
		t.Fatal("raw transport error leaked")
	}
	valid, err := readCodexStream(ctx, cancel, io.NopCloser(strings.NewReader(codecStream())), codecRequest(), time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := codexCaptureDiagnostic(valid, ErrUnavailable)
	if d.Phase != "capture_response" || d.Category != "unsupported" || !d.EOF || d.PrefixSHA256 != sha256.Sum256([]byte(codecStream())) {
		t.Fatal("capture diagnostic reused success category", d)
	}
}

func TestCodexStreamDiagnosticBoundAndCancellation(t *testing.T) {
	raw := []byte(strings.Repeat("x", MaxCodexWireBytes+16))
	out, err := DecodeCodexInvocation(codecRequest(), raw)
	if err == nil || out.StreamFailure.PrefixBytes != MaxCodexWireBytes+1 || out.StreamFailure.PrefixSHA256 != sha256.Sum256(raw[:MaxCodexWireBytes+1]) {
		t.Fatal("unbounded fingerprint")
	}
	ctx, cancel := context.WithCancel(context.Background())
	reader, writer := io.Pipe()
	defer writer.Close()
	cancel()
	out, err = readCodexStream(ctx, cancel, reader, codecRequest(), time.Second, nil)
	if err == nil || out.StreamFailure == nil || out.StreamFailure.Category != "cancelled" || out.StreamFailure.EOF {
		t.Fatal("cancel/join diagnostic", err)
	}
}

func TestCodexSSEMetadataFieldsKeepDataContract(t *testing.T) {
	raw := "id: opaque-event\nretry: 1000\n\n" + strings.ReplaceAll(codecStream(), "data:", "id: opaque-event\nretry: 1000\ndata:")
	out, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
	if err != nil || out.Result.Terminal.Effect != "ended" {
		t.Fatal("standard metadata rejected", err)
	}
}

func TestCodexKnownTelemetryDoesNotGrantLifecycle(t *testing.T) {
	r, _ := capacityFixture()
	metadata := `data: {"type":"codex.response.metadata","metadata":{"ignored":"private-telemetry"}}` + "\n\n"
	out, err := DecodeCodexInvocation(r, []byte(metadata+codecStream()))
	if err != nil || out.Result.Terminal.Effect != "ended" {
		t.Fatal("known telemetry", err)
	}
	public, _ := json.Marshal(out.Events)
	if strings.Contains(string(public), "private-telemetry") {
		t.Fatal("telemetry became public output")
	}
	for _, bad := range []string{metadata, codecStream() + metadata, strings.Replace(metadata, "codex.response.metadata", "codex.response.unrecognized", 1) + codecStream()} {
		if _, err := DecodeCodexInvocation(r, []byte(bad)); err == nil {
			t.Fatal("telemetry minted or extended lifecycle")
		}
	}
}

type dataAndEOFReader struct{ data []byte }

func (r *dataAndEOFReader) Read(p []byte) (int, error) {
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, io.EOF
}

func TestCodexFramingErrorPreservesSimultaneousEOF(t *testing.T) {
	raw := []byte("data: {invalid\n\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, err := readCodexStream(ctx, cancel, io.NopCloser(&dataAndEOFReader{data: raw}), codecRequest(), time.Second, nil)
	if err == nil || out.StreamFailure == nil {
		t.Fatal("expected framing failure")
	}
	d := out.StreamFailure
	if !d.EOF || d.Phase != "frame_parse" || d.Reason != "sse_invalid_json" || d.PrefixSHA256 != sha256.Sum256(raw) {
		t.Fatal("read EOF observation lost", d)
	}
	if len(out.Events) != 0 || out.Result.Terminal.Effect != "" {
		t.Fatal("EOF promoted invalid data")
	}
}
