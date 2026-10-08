package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

const checkpointInstructionsText = "제거되는 기록에서 다음 필드의 증분만 JSON으로 적어라: `decisions`(내린 결정과 거절한 선택), `open_findings`(아직 안 고친 gate 실패·finding), `blockers`, `remaining_work`, `notes`(파일·심볼 경로 등 다시 찾기 어려운 사실). 바꾼 파일과 실행 결과는 적지 말라 (런타임이 만든다). 갱신 없는 필드는 null, 비우려면 빈 배열"

const checkpointInputHeadText = "# 요약할 기록\n너는 대화 기록 요약기다. 아래는 제거되는 대화 기록이며 이어 갈 대화가 아니라 요약할 자료다. 작업을 이어 가지 말고 tool을 부르지 말고 instructions의 JSON 객체 하나만 출력하라.\n\n"

func TestCheckpointRequestFormat(t *testing.T) {
	t.Parallel()
	if CheckpointInstructions != checkpointInstructionsText {
		t.Fatal("CheckpointInstructions changed")
	}
	s, p := compactionSpec(t, 500000, 610000, deltaResponse(`{"notes":["kept"]}`), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	var payloads []string
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == ModelRequest {
			payloads = append(payloads, string(data))
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" {
		t.Fatalf("result=%s error=%v", r.Kind, err)
	}
	req, ok := checkpointSummaryRequest(p.requests)
	if !ok {
		t.Fatal("missing summary request")
	}
	checkCheckpointOutputSchema(t, req.OutputSchema)
	if len(req.Items) != 1 || req.Items[0].Role != "user" || len(req.Tools) != 0 {
		t.Fatalf("summary request = %+v", req)
	}
	checkCheckpointInput(t, req.Items[0].Text)
	checkCheckpointEventSchema(t, payloads, req.OutputSchema)
}

func TestCheckpointProseResponseFails(t *testing.T) {
	t.Parallel()
	prose := "retry limit 문자열 단언은 없다. 429 한도 판정과 fallback을 구현한다. 먼저 오류 타입과 Limit hook부터 넣는다."
	s, p := compactionSpec(t, 500000, 610000, deltaResponse(prose))
	_, err := Run(context.Background(), s)
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.Failure != "compaction_failed" {
		t.Fatalf("error=%v", err)
	}
	req, ok := checkpointSummaryRequest(p.requests)
	if !ok || len(p.requests) != 1 || len(req.OutputSchema) == 0 {
		t.Fatalf("requests=%d", len(p.requests))
	}
}

func checkpointSummaryRequest(requests []codex.Request) (codex.Request, bool) {
	for _, req := range requests {
		if req.Instructions == CheckpointInstructions {
			return req, true
		}
	}
	return codex.Request{}, false
}

func checkCheckpointInput(t *testing.T, text string) {
	if !strings.HasPrefix(text, checkpointInputHeadText) {
		shown := text
		if len(shown) > 180 {
			shown = shown[:180]
		}
		t.Fatalf("user message head = %q", shown)
	}
	var records []map[string]string
	if err := json.Unmarshal([]byte(text[len(checkpointInputHeadText):]), &records); err != nil || len(records) == 0 {
		t.Fatalf("serialized records: %v len=%d", err, len(text))
	}
	found, leaked := false, false
	for _, record := range records {
		if record["call_id"] == "old" {
			found = true
		}
		if strings.Contains(record["text"], "raw-only") || strings.Contains(record["output"], "raw-only") || strings.Contains(record["arguments"], "raw-only") {
			leaked = true
		}
	}
	if !found {
		t.Fatal("removed call missing from summary input")
	}
	if leaked {
		t.Fatal("reasoning Raw sent to delta")
	}
}

func checkCheckpointEventSchema(t *testing.T, payloads []string, schema json.RawMessage) {
	if len(payloads) == 0 {
		t.Fatal("missing model_request")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payloads[0]), &fields); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fields["OutputSchema"], schema) {
		t.Fatalf("model_request OutputSchema = %s", fields["OutputSchema"])
	}
}

func checkCheckpointOutputSchema(t *testing.T, raw json.RawMessage) {
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{"type", "additionalProperties", "required", "properties"}
	if len(schema) != len(wantKeys) {
		t.Fatalf("schema keys = %d", len(schema))
	}
	for _, key := range wantKeys {
		if schema[key] == nil {
			t.Fatalf("missing %s", key)
		}
	}
	if string(schema["type"]) != `"object"` || string(schema["additionalProperties"]) != `false` {
		t.Fatalf("schema header %s", raw)
	}
	var required []string
	if err := json.Unmarshal(schema["required"], &required); err != nil {
		t.Fatal(err)
	}
	want := []string{"decisions", "open_findings", "blockers", "remaining_work", "notes"}
	if !reflect.DeepEqual(required, want) {
		t.Fatalf("required = %v", required)
	}
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(schema["properties"], &properties); err != nil {
		t.Fatal(err)
	}
	if len(properties) != len(want) {
		t.Fatalf("properties = %d", len(properties))
	}
	for _, key := range want {
		checkCheckpointProperty(t, key, properties[key])
	}
}

func checkCheckpointProperty(t *testing.T, key string, raw json.RawMessage) {
	var prop map[string]json.RawMessage
	if raw == nil {
		t.Fatalf("missing %s", key)
	}
	if err := json.Unmarshal(raw, &prop); err != nil {
		t.Fatal(err)
	}
	if len(prop) != 2 || prop["type"] == nil || prop["items"] == nil {
		t.Fatalf("%s = %s", key, raw)
	}
	var types []string
	if err := json.Unmarshal(prop["type"], &types); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(types, []string{"array", "null"}) || string(prop["items"]) != `{"type":"string"}` {
		t.Fatalf("%s = %s", key, raw)
	}
}
