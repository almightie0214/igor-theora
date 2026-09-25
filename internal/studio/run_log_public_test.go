package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func TestCodexPublicProjectionReleasesNarrationAfterValidatedCall(t *testing.T) {
	frames := strings.Split(strings.ReplaceAll(codecStream(), "the answer", "공개 응답"), "\n\n")
	var observed []RunLogPublicObservation
	parser := startPublicParser(t, codecRequest(), func(batch []RunLogPublicObservation) error {
		observed = append(observed, batch...)
		return nil
	})
	feedPublicBytes(t, parser, strings.Join(frames[:4], "\n\n")+"\n\n")
	if len(observed) != 0 {
		t.Fatal("Role text escaped before a validated native call", observed)
	}
	if err := parser.Feed([]byte(strings.Join(frames[4:8], "\n\n") + "\n\n")); err != nil {
		t.Fatal(err)
	}
	assertPublicCallProjection(t, observed)
	raw, err := json.Marshal(observed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"path"`) || strings.Contains(string(raw), `"arguments"`) {
		t.Fatal("Tool arguments escaped the public DTO", string(raw))
	}
	if err := parser.Feed([]byte(strings.Join(frames[8:], "\n\n"))); err != nil {
		t.Fatal(err)
	}
	if len(observed) != 4 || observed[3].Kind != "terminal" {
		t.Fatal("terminal frame was not projected before EOF", observed)
	}
	if _, err := parser.Finish(); err != nil {
		t.Fatal(err)
	}
}

func startPublicParser(t *testing.T, request InvocationRequest, sink RunLogPublicSink) *CodexSSEParser {
	t.Helper()
	parser := new(CodexSSEParser)
	if err := parser.Start(request, sink); err != nil {
		t.Fatal(err)
	}
	return parser
}

func feedPublicBytes(t *testing.T, parser *CodexSSEParser, raw string) {
	t.Helper()
	for _, b := range []byte(raw) {
		if err := parser.Feed([]byte{b}); err != nil {
			t.Fatal(err)
		}
	}
}

func assertPublicCallProjection(t *testing.T, observed []RunLogPublicObservation) {
	t.Helper()
	if len(observed) != 3 || observed[0].Kind != "text_append" || observed[0].Text != "공개 응답" {
		t.Fatal("validated call did not release narration", observed)
	}
	if observed[1].Kind != "item_complete" || observed[2].Kind != "call" || observed[2].Name != "workspace.read" {
		t.Fatal("validated call projection changed", observed)
	}
}

func TestCodexPublicProjectionRetainsOnlyEarlierValidatedFrames(t *testing.T) {
	const secret = "invalid-frame-sentinel"
	frames := strings.Split(codecStream(), "\n\n")
	var observed []RunLogPublicObservation
	var parser CodexSSEParser
	if err := parser.Start(codecRequest(), func(batch []RunLogPublicObservation) error {
		observed = append(observed, batch...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := parser.Feed([]byte(strings.Join(frames[:8], "\n\n") + "\n\n")); err != nil {
		t.Fatal(err)
	}
	before := append([]RunLogPublicObservation(nil), observed...)
	if err := parser.Feed([]byte(`data: {"type":"response.unrecognized","text":"` + secret + `"}` + "\n\n")); err == nil {
		t.Fatal("invalid frame accepted")
	}
	encoded, _ := json.Marshal(observed)
	if string(encoded) != mustPublicJSON(t, before) || strings.Contains(string(encoded), secret) {
		t.Fatal("invalid frame changed the committed public prefix", string(encoded))
	}
}

func mustPublicJSON(t *testing.T, observations []RunLogPublicObservation) string {
	t.Helper()
	raw, err := json.Marshal(observations)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCodexPublicProjectionKeepsNoCallRoleTextPrivate(t *testing.T) {
	const secret = "role-json-sentinel"
	raw := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"r","status":"in_progress"}}`,
		`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"m","type":"message"}}`,
		`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m","delta":"` + secret + `"}`,
		`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"m","type":"message","status":"completed","content":[{"type":"output_text","text":"` + secret + `"}]}}`,
		`data: {"type":"response.completed","response":{"id":"r","status":"completed","output":[{"id":"m","type":"message","status":"completed","content":[{"type":"output_text","text":"` + secret + `"}]}]}}`,
		"",
	}, "\n\n")
	for _, contract := range []string{"implementation_result", "findings_and_verdict", "revised_artifact", "repair_proposal", "token_assessment"} {
		t.Run(contract, func(t *testing.T) {
			r := codecRequest()
			r.OutputContract = contract
			var observed []RunLogPublicObservation
			var parser CodexSSEParser
			if err := parser.Start(r, func(batch []RunLogPublicObservation) error {
				observed = append(observed, batch...)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := parser.Feed([]byte(raw)); err != nil {
				t.Fatal(err)
			}
			if _, err := parser.Finish(); err != nil {
				t.Fatal(err)
			}
			encoded, _ := json.Marshal(observed)
			if strings.Contains(string(encoded), secret) {
				t.Fatal("no-call Role text escaped", string(encoded))
			}
		})
	}
}

func TestCodexPublicProjectionRequiresValidatedNativeCall(t *testing.T) {
	for name, raw := range map[string]string{
		"empty native call": strings.ReplaceAll(codecStream(), `"call_id":"c1"`, `"call_id":""`),
		"unknown Tool":      strings.ReplaceAll(codecStream(), "workspace_read", "unknown_tool"),
	} {
		t.Run(name, func(t *testing.T) {
			var observed []RunLogPublicObservation
			var parser CodexSSEParser
			if err := parser.Start(codecRequest(), func(batch []RunLogPublicObservation) error {
				observed = append(observed, batch...)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := parser.Feed([]byte(raw)); err != nil {
				t.Fatal(err)
			}
			if _, err := parser.Finish(); err != nil {
				t.Fatal(err)
			}
			encoded := mustPublicJSON(t, observed)
			if strings.Contains(encoded, "the answer") || strings.Contains(encoded, `"kind":"call"`) {
				t.Fatal("unvalidated call released Role text", encoded)
			}
		})
	}
}

type closeTrackingReader struct {
	io.Reader
	closed bool
}

func (r *closeTrackingReader) Close() error {
	r.closed = true
	return nil
}

func TestCodexPublicProjectionFailureClosesReader(t *testing.T) {
	body := &closeTrackingReader{Reader: strings.NewReader(codecStream())}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, err := readCodexStream(ctx, cancel, body, codecRequest(), time.Second, func([]RunLogPublicObservation) error {
		return ErrUnavailable
	})
	if err == nil || !body.closed {
		t.Fatal("public observation failure did not close the provider reader", err)
	}
	if out.StreamFailure == nil || out.StreamFailure.Phase != "public_observation" || len(out.Events) != 0 || out.Result.Terminal.Effect != "" {
		t.Fatal("public observation failure became canonical success", out)
	}
}

func TestCodexTenThousandDeltaRetentionBounds(t *testing.T) {
	const invocations, deltasPerInvocation = 5, 2000
	const delta = "12345678901234567890123456789012"
	maxRawFrameBytes, maxProjectionBytes, publicDeltas := 0, 0, 0
	for invocation := range invocations {
		parser, deltas := codexDeltaBurst(t, invocation, deltasPerInvocation, delta, &maxRawFrameBytes, &maxProjectionBytes)
		publicDeltas += deltas
		if parser.frameCount > MaxCodexEvents {
			t.Fatal("invocation exceeded event bound", parser.frameCount)
		}
	}
	batchStagingBytes := measureDeltaBatchStaging(t, invocations, deltasPerInvocation, delta)
	queueBytes := measureDeltaQueueRetention(t, invocations*deltasPerInvocation)
	if publicDeltas != invocations*deltasPerInvocation || maxRawFrameBytes != 0 || maxProjectionBytes > MaxCodexFrameBytes || batchStagingBytes > runLogDeltaBatchBytes || queueBytes > 64<<10 {
		t.Fatal(publicDeltas, maxRawFrameBytes, maxProjectionBytes, batchStagingBytes, queueBytes)
	}
	t.Logf("deltas=%d invocations=%d max_events_per_invocation=%d raw_frame_retained_bytes=%d projection_staging_bytes=%d batch_staging_bytes=%d queue_high_water_bytes=%d", publicDeltas, invocations, deltasPerInvocation+6, maxRawFrameBytes, maxProjectionBytes, batchStagingBytes, queueBytes)
}

func codexDeltaBurst(t *testing.T, invocation, count int, delta string, maxRawFrameBytes, maxProjectionBytes *int) (*CodexSSEParser, int) {
	t.Helper()
	r := codecRequest()
	r.ID = fmt.Sprintf("burst-invocation-%d", invocation)
	publicDeltas := 0
	parser := startPublicParser(t, r, func(batch []RunLogPublicObservation) error {
		for _, observation := range batch {
			if observation.Kind == "text_append" {
				publicDeltas++
			}
		}
		return nil
	})
	feedBurstFrame(t, parser, `{"type":"response.created","response":{"id":"r","status":"in_progress"}}`, maxRawFrameBytes, maxProjectionBytes)
	feedBurstFrame(t, parser, `{"type":"response.output_item.added","output_index":0,"item":{"id":"m","type":"message"}}`, maxRawFrameBytes, maxProjectionBytes)
	for range count {
		feedBurstFrame(t, parser, fmt.Sprintf(`{"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m","delta":%q}`, delta), maxRawFrameBytes, maxProjectionBytes)
	}
	text := strings.Repeat(delta, count)
	feedBurstFrame(t, parser, fmt.Sprintf(`{"type":"response.output_item.done","output_index":0,"item":{"id":"m","type":"message","status":"completed","content":[{"type":"output_text","text":%q}]}}`, text), maxRawFrameBytes, maxProjectionBytes)
	feedBurstFrame(t, parser, `{"type":"response.output_item.added","output_index":1,"item":{"id":"f","type":"function_call","call_id":"c","name":"workspace_read","arguments":""}}`, maxRawFrameBytes, maxProjectionBytes)
	feedBurstFrame(t, parser, `{"type":"response.output_item.done","output_index":1,"item":{"id":"f","type":"function_call","status":"completed","call_id":"c","name":"workspace_read","arguments":"{\"path\":\"x\"}"}}`, maxRawFrameBytes, maxProjectionBytes)
	feedBurstFrame(t, parser, `{"type":"response.completed","response":{"id":"r","status":"completed"}}`, maxRawFrameBytes, maxProjectionBytes)
	if _, err := parser.Finish(); err != nil {
		t.Fatal(err)
	}
	return parser, publicDeltas
}

func feedBurstFrame(t *testing.T, parser *CodexSSEParser, frame string, maxRawFrameBytes, maxProjectionBytes *int) {
	t.Helper()
	if err := parser.Feed([]byte("data: " + frame + "\n\n")); err != nil {
		t.Fatal(err)
	}
	*maxRawFrameBytes = max(*maxRawFrameBytes, len(parser.pending))
	*maxProjectionBytes = max(*maxProjectionBytes, parser.public.stagedBytes)
}

func measureDeltaBatchStaging(t *testing.T, invocations, count int, delta string) int {
	t.Helper()
	high := 0
	for invocation := range invocations {
		state := newRunLogBatchState(func([]RunLogPublicObservation) error { return nil }, nil)
		for sequence := range count {
			observation := publicTextObservation(InvocationEvent{ID: fmt.Sprintf("batch-%d-%d", invocation, sequence), Invocation: fmt.Sprintf("invocation-%d", invocation), Sequence: uint64(sequence), Item: "item"}, delta)
			if err := state.add([]RunLogPublicObservation{observation}); err != nil {
				t.Fatal(err)
			}
			high = max(high, state.pendingBytes)
		}
		state.stopTimer()
		if err := state.flush(); err != nil {
			t.Fatal(err)
		}
	}
	return high
}

func measureDeltaQueueRetention(t *testing.T, count int) int {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	subscription := &RunLogSubscription{ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), limit: 64 << 10}
	batch := RunLogBatch{Run: "run", Dispatch: "dispatch", Target: "item", TargetID: "item", bytes: 32}
	for sequence := 1; sequence <= count; sequence++ {
		batch.Sequence = int64(sequence)
		subscription.enqueue(batch)
	}
	if !subscription.overflow {
		t.Fatal("ten-thousand delta fixture did not exercise queue overflow")
	}
	return subscription.MaxRetainedBytes()
}
