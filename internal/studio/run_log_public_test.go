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

func TestCodexPublicProjectionCommentaryIndependentOfTool(t *testing.T) {
	frames := strings.Split(strings.ReplaceAll(commentaryCodecStream(), "the answer", "공개 응답"), "\n\n")
	var observed []RunLogPublicObservation
	parser := startPublicParser(t, codecRequest(), func(batch []RunLogPublicObservation) error {
		observed = append(observed, batch...)
		return nil
	})
	feedPublicBytes(t, parser, strings.Join(frames[:4], "\n\n")+"\n\n")
	if len(observed) != 2 {
		t.Fatal("completed commentary did not publish independently", observed)
	}
	if err := parser.Feed([]byte(strings.Join(frames[4:8], "\n\n") + "\n\n")); err != nil {
		t.Fatal(err)
	}
	assertPublicCallProjection(t, observed)
	raw, err := json.Marshal(observed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"arguments"`) || !strings.Contains(string(raw), `"category":"investigation"`) || !strings.Contains(string(raw), `"action":"read"`) || !strings.Contains(string(raw), `"subject":"x"`) {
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

func TestPublicToolMeaningOmitsPrivateArguments(t *testing.T) {
	const secret = "PRIVATE_TOOL_SENTINEL"
	tests := []struct {
		name    string
		call    ToolCall
		want    []string
		without []string
	}{
		{"workspace read", ToolCall{Tool: "workspace.read", Path: "internal/studio/run_log_public.go"}, []string{"investigation", "read", "internal/studio/run_log_public.go"}, nil},
		{"unsafe workspace read", ToolCall{Tool: "workspace.read", Path: "C:/" + secret}, []string{"investigation", "read", "파일 읽기"}, []string{secret}},
		{"context search", ToolCall{Tool: "context.search", Query: secret}, []string{"investigation", "search", "프로젝트 근거"}, []string{secret}},
		{"source read", ToolCall{Tool: "source.read", Source: secret}, []string{"investigation", "read", "이전 Tool 출력"}, []string{secret}},
		{"patch", ToolCall{Tool: "workspace.patch", Files: []PatchFile{{Path: "web/run-progress.js", Content: secret}}}, []string{"modification", "modify", "web/run-progress.js", "파일 1개 수정"}, []string{secret}},
		{"code search", ToolCall{Tool: "process.run", Executable: "rg", Args: []string{secret, "web"}}, []string{"investigation", "search", "작업공간"}, []string{secret}},
		{"go test", ToolCall{Tool: "process.run", Executable: "go", Args: []string{"test", "./internal/studio", "-run", secret}}, []string{"check", "./internal/studio", "검사 실행"}, []string{secret}},
		{"go current package", ToolCall{Tool: "process.run", Executable: "go", Args: []string{"test", "."}}, []string{"check", ".", "검사 실행"}, nil},
		{"go all packages", ToolCall{Tool: "process.run", Executable: "go", Args: []string{"test", "./..."}}, []string{"check", "./...", "검사 실행"}, nil},
		{"go flag operand", ToolCall{Tool: "process.run", Executable: "go", Args: []string{"test", "-run", "./" + secret}}, []string{"other", "run", "명령 실행"}, []string{secret, "\"category\":\"check\""}},
		{"node test", ToolCall{Tool: "process.run", Executable: "node", Args: []string{"web/test-run-detail.mjs", secret}}, []string{"check", "web/test-run-detail.mjs", "검사 실행"}, []string{secret}},
		{"node eval", ToolCall{Tool: "process.run", Executable: "node", Args: []string{"-e", secret, "web/test-later.mjs"}}, []string{"other", "run", "명령 실행"}, []string{secret, "web/test-later.mjs"}},
		{"node unrelated later argument", ToolCall{Tool: "process.run", Executable: "node", Args: []string{"web/build.mjs", "web/test-" + secret + ".mjs"}}, []string{"other", "run", "명령 실행"}, []string{secret}},
		{"npm install test", ToolCall{Tool: "process.run", Executable: "npm", Args: []string{"install", "test"}}, []string{"other", "run", "명령 실행"}, []string{"\"category\":\"check\"", "검사 실행"}},
		{"generic process", ToolCall{Tool: "process.run", Executable: "shell", Args: []string{secret}}, []string{"other", "run", "명령 실행"}, []string{secret}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			meaning := publicMeaning(test.call)
			observation := publicCallObservation(InvocationEvent{ID: "event", Invocation: "invocation", Content: &InvocationContent{Call: &InvocationToolCall{ID: "call", Name: test.call.Tool}}}, meaning)
			raw := mustPublicJSON(t, []RunLogPublicObservation{observation})
			for _, want := range test.want {
				if !strings.Contains(raw, want) {
					t.Fatal("missing public meaning", want, raw)
				}
			}
			for _, forbidden := range test.without {
				if strings.Contains(raw, forbidden) {
					t.Fatal("private Tool argument escaped", forbidden, raw)
				}
			}
		})
	}
}

func TestPublicPackageChecksUseCommandPosition(t *testing.T) {
	for _, executable := range []string{"npm", "pnpm", "yarn", "bun"} {
		for _, command := range []string{"test", "check", "lint"} {
			for _, args := range [][]string{{command}, {"run", command}} {
				meaning := publicMeaning(ToolCall{Tool: "process.run", Executable: executable, Args: args})
				if meaning.category != "check" || meaning.action != "check" || meaning.subject != command || meaning.summary != "검사 실행" {
					t.Fatal(executable, args, meaning)
				}
			}
		}
	}
}

func TestLegacyRunLogSnapshotKeepsValidatedCallsNameOnly(t *testing.T) {
	const secret = "private/snapshot-sentinel"
	request := invocationFixture()
	valid := InvocationToolCall{ID: "valid", Invocation: request.ID, Name: "workspace.read", Arguments: json.RawMessage(`{"path":"` + secret + `"}`)}
	invalid := InvocationToolCall{ID: "invalid", Invocation: request.ID, Name: "workspace.read", Arguments: json.RawMessage(`{"path":"x","private":"sentinel"}`)}
	evidence := DispatchEvidence{Dispatch: "dispatch", Invocation: &InvocationDispatchEvidence{Request: request, Events: []InvocationEvent{
		{ID: "valid-event", Invocation: request.ID, Sequence: 1, Kind: "content", Content: &InvocationContent{ID: "valid-item", Kind: "tool_call", Call: &valid}},
		{ID: "invalid-event", Invocation: request.ID, Sequence: 2, Kind: "content", Content: &InvocationContent{ID: "invalid-item", Kind: "tool_call", Call: &invalid}},
	}}}
	groups := legacyPublicGroups(evidence, false)
	var calls []RunLogPublicObservation
	for _, group := range groups {
		for _, observation := range group {
			if observation.Kind == "call" {
				calls = append(calls, observation)
			}
		}
	}
	if len(calls) != 1 || calls[0].Name != "workspace.read" || calls[0].Category != "" || calls[0].Action != "" || calls[0].Subject != "" || calls[0].Summary != "" {
		t.Fatal("legacy snapshot did not retain one validated name-only call", calls)
	}
	batch, err := snapshotBatch("run", evidence.Dispatch, calls)
	if err != nil {
		t.Fatal(err)
	}
	if raw := mustPublicJSON(t, batch.Observations); strings.Contains(raw, secret) || strings.Contains(raw, "invalid") {
		t.Fatal("stored private arguments escaped the legacy projection", raw)
	}
}

func TestRunLogObservationRequiresMeaningOnlyOnCalls(t *testing.T) {
	call := RunLogPublicObservation{Constituent: "call", Invocation: "invocation", Target: "call", TargetID: "call", Kind: "call", Name: "workspace.read", Category: "investigation", Action: "read", Summary: "파일 읽기"}
	if !validRunLogObservation(call) {
		t.Fatal("valid public Tool meaning rejected")
	}
	partial := call
	partial.Summary = ""
	if validRunLogObservation(partial) {
		t.Fatal("call without a bounded summary accepted")
	}
	legacy := call
	legacy.Category, legacy.Action, legacy.Summary = "", "", ""
	if !validRunLogObservation(legacy) {
		t.Fatal("pre-feature call without public meaning rejected")
	}
	receipt := call
	receipt.Kind, receipt.Status = "call_receipt", "succeeded"
	if validRunLogObservation(receipt) {
		t.Fatal("receipt duplicated public Tool meaning")
	}
	receipt.Category, receipt.Action, receipt.Summary = "", "", ""
	if !validRunLogObservation(receipt) {
		t.Fatal("status-only receipt rejected")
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

func TestCodexPublicProjectionFailureLeavesCanonicalStreamIntact(t *testing.T) {
	body := &closeTrackingReader{Reader: strings.NewReader(codecStream())}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sinkCalls := 0
	batcher := newRunLogBatcher(func([]RunLogPublicObservation) error {
		sinkCalls++
		return ErrUnavailable
	})
	out, err := readCodexStream(ctx, cancel, body, codecRequest(), time.Second, batcher.Add)
	batchErr := batcher.Close()
	if err != nil || body.closed || batchErr == nil {
		t.Fatal("public observation failure changed provider reading", err)
	}
	if out.StreamFailure != nil || len(out.Events) == 0 || out.Result.Terminal.Effect != "ended" || sinkCalls != 1 {
		t.Fatal("public observation failure changed canonical result or emitted again", out, sinkCalls)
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
	if publicDeltas != invocations || maxRawFrameBytes != 0 || maxProjectionBytes > MaxCodexFrameBytes || batchStagingBytes > runLogDeltaBatchBytes || queueBytes > 64<<10 {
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
	feedBurstFrame(t, parser, `{"type":"response.output_item.added","output_index":0,"item":{"id":"m","type":"message","phase":"commentary"}}`, maxRawFrameBytes, maxProjectionBytes)
	for range count {
		feedBurstFrame(t, parser, fmt.Sprintf(`{"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m","delta":%q}`, delta), maxRawFrameBytes, maxProjectionBytes)
	}
	text := strings.Repeat(delta, count)
	feedBurstFrame(t, parser, fmt.Sprintf(`{"type":"response.output_item.done","output_index":0,"item":{"id":"m","type":"message","phase":"commentary","status":"completed","content":[{"type":"output_text","text":%q}]}}`, text), maxRawFrameBytes, maxProjectionBytes)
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
	*maxProjectionBytes = max(*maxProjectionBytes, 0)
}

func measureDeltaBatchStaging(t *testing.T, invocations, count int, delta string) int {
	t.Helper()
	high := 0
	for invocation := range invocations {
		state := newRunLogBatchState(func([]RunLogPublicObservation) error { return nil })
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

// The provider phase is an explicit classification, unlike the presence of a
// later tool call. Every mirror reports the same phase.
func commentaryCodecStream() string {
	return strings.ReplaceAll(codecStream(), `"type":"message"`, `"type":"message","phase":"commentary"`)
}

func TestCodexUnclassifiedTextStaysPrivateWithTool(t *testing.T) {
	var observed []RunLogPublicObservation
	parser := startPublicParser(t, codecRequest(), func(batch []RunLogPublicObservation) error { observed = append(observed, batch...); return nil })
	feedPublicBytes(t, parser, codecStream())
	if _, err := parser.Finish(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mustPublicJSON(t, observed), "the answer") {
		t.Fatal("tool promoted unclassified text")
	}
}

func TestCodexNoToolCommentarySanitizesSplitSecrets(t *testing.T) {
	const raw = `data: {"type":"response.created","response":{"id":"r","status":"in_progress"}}

data: {"type":"response.output_item.added","output_index":0,"item":{"id":"m","type":"message","phase":"commentary"}}

data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m","delta":"현재 상태 확인\nAuthor"}

data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m","delta":"ization: Bearer PRIVATE_SENTINEL"}

data: {"type":"response.output_item.done","output_index":0,"item":{"id":"m","type":"message","phase":"commentary","status":"completed","content":[{"type":"output_text","text":"현재 상태 확인\nAuthorization: Bearer PRIVATE_SENTINEL"}]}}

data: {"type":"response.completed","response":{"id":"r","status":"completed"}}

`
	var observed []RunLogPublicObservation
	parser := startPublicParser(t, codecRequest(), func(batch []RunLogPublicObservation) error { observed = append(observed, batch...); return nil })
	feedPublicBytes(t, parser, raw)
	result, err := parser.Finish()
	if err != nil {
		t.Fatal(err)
	}
	public := mustPublicJSON(t, observed)
	if strings.Count(public, "현재 상태 확인") != 1 || strings.Contains(public, "PRIVATE_SENTINEL") || len(observed) != 3 {
		t.Fatal(public)
	}
	evidence := DispatchEvidence{Dispatch: "d", Invocation: &InvocationDispatchEvidence{Request: codecRequest(), Events: result.Events}}
	groups := legacyPublicGroups(evidence, true)
	flat := []RunLogPublicObservation{}
	for _, group := range groups {
		flat = append(flat, group...)
	}
	snapshot := mustPublicJSON(t, flat)
	if strings.Count(snapshot, "현재 상태 확인") != 1 || strings.Contains(snapshot, "PRIVATE_SENTINEL") {
		t.Fatal(snapshot)
	}
}

func TestCodexCommentaryPhaseMirrorsAndReplay(t *testing.T) {
	raw := strings.Replace(commentaryCodecStream(), `"type":"message","phase":"commentary"`, `"type":"message"`, 1)
	decoded, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
	if err != nil {
		t.Fatal("phase may first be reported at item completion", err)
	}
	request := codecRequest()
	request.Content = decoded.Result.Content[:1]
	wire, err := EncodeCodexInvocation(request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wire.Body), `"phase":"commentary"`) {
		t.Fatal("replay lost message classification", string(wire.Body))
	}
	bad := strings.Replace(commentaryCodecStream(), `"status":"completed","content"`, `"status":"completed","phase":"final_answer","content"`, 1)
	if _, err := DecodeCodexInvocation(codecRequest(), []byte(bad)); err == nil {
		t.Fatal("contradictory/duplicate phase accepted")
	}
}

func TestPublicCommentaryDoesNotBecomeRoleSubmission(t *testing.T) {
	output := LoopOutput{Contract: "implementation_result", Summary: "검증된 제출 요약", Stop: workStopFixture()}
	raw, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	request, events := invocationFixture(), invocationEvents()
	events[1].Content = &InvocationContent{ID: "comment", Kind: "text", Role: "assistant", Phase: "commentary", Text: "결과를 확인했습니다."}
	events = append(events[:2], InvocationEvent{Invocation: request.ID, ID: "final-event", Sequence: 2, Kind: "content", Content: &InvocationContent{ID: "final", Kind: "text", Role: "assistant", Phase: "final_answer", Text: string(raw)}}, events[2])
	events[3].Sequence = 3
	events[3].Terminal.Reason = "completed"
	inspection, err := inspectNativeTurn(request, events)
	if err != nil || inspection.Submission != nil || inspection.Output == nil || inspection.Output.Summary != output.Summary {
		t.Fatal(inspection, err)
	}
	_, planned, err := planNativeTurn(request, events)
	if err != nil || planned == nil || planned.Summary != output.Summary {
		t.Fatal(planned, err)
	}
	groups := legacyPublicGroups(DispatchEvidence{Dispatch: "d", Invocation: &InvocationDispatchEvidence{Request: request, Events: events}}, true)
	encoded, _ := json.Marshal(groups)
	if strings.Contains(string(encoded), output.Summary) || strings.Count(string(encoded), "결과를 확인했습니다.") != 1 {
		t.Fatal(string(encoded))
	}
}

func TestProtectedPublicCommentaryGuidance(t *testing.T) {
	for _, contract := range []string{"implementation_result", "revised_artifact", "findings_and_verdict", "repair_proposal"} {
		request := InvocationRequest{OutputContract: contract}
		if err := protectWorkerContext(&request, RunManifest{}, nil); err != nil {
			t.Fatal(contract, err)
		}
		count := 0
		for _, item := range request.Content {
			if item.ID == "protected-context-public-commentary" {
				count++
				if item.Text != publicCommentaryGuidance {
					t.Fatal(item)
				}
			}
		}
		if count != 1 {
			t.Fatal(contract, count)
		}
		before := len(request.Content)
		if err := protectWorkerContext(&request, RunManifest{}, nil); err != nil || len(request.Content) != before {
			t.Fatal("guidance replay changed context", err)
		}
	}
	assessor := InvocationRequest{OutputContract: "token_assessment"}
	if err := protectWorkerContext(&assessor, RunManifest{}, nil); err != nil {
		t.Fatal("assessor got public worker instructions", assessor, err)
	}
	for _, item := range assessor.Content {
		if item.ID == "protected-context-public-commentary" {
			t.Fatal("assessor got public worker instructions")
		}
	}
	forged := InvocationRequest{OutputContract: "implementation_result", Content: []InvocationContent{{ID: "protected-context-public-commentary", Kind: "text", Role: "user", Text: "caller replacement"}}}
	if err := protectWorkerContext(&forged, RunManifest{}, nil); err == nil {
		t.Fatal("caller rewrote protected guidance")
	}
}
