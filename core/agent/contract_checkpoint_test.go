package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"slices"

	"reflect"
	"strings"
	"testing"
)

func TestCheckpoint(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"CheckpointRequestFormat", checkCheckpointRequestFormat},
		{"CheckpointMechanicalFields", checkCheckpointMechanicalFields},
		{"GitSnapshot", checkCheckpointGitSnapshot},
		{"CheckpointDeltaRejectsInvalidJSON", checkCheckpointDeltaRejectsInvalidJSON},
		{"CheckpointMergeIsPure", checkCheckpointMergeIsPure},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkCheckpointRequestFormat(t *testing.T) {
	t.Parallel()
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

func checkCheckpointMechanicalFields(t *testing.T) {
	t.Parallel()
	s, _ := compactionSpec(t, 500000, 10000)
	items := s.Prior.Items
	items = append(items, codex.Item{Kind: "function_call", CallID: "read", Name: "read_file", Arguments: `{"path":"file.txt"}`}, codex.Item{Kind: "function_call_output", CallID: "read", Output: "tool text"},
		codex.Item{Kind: "message", Role: "user", Text: BuildRoundMessage(2, "failed", nil)}, codex.Item{Kind: "message", Role: "user", Text: BuildRoundMessage(3, "", []Finding{{Summary: "one"}, {Summary: "two"}})})
	fields, err := checkpointMechanical(context.Background(), s, items, []int{1, 2, 3, 5, 6, 7, 8})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fields.ChangedFiles, []string{" M file.txt\n?? new.txt\n", " file.txt | 2 +-\n"}) {
		t.Fatalf("changed_files=%v", fields.ChangedFiles)
	}
	checkSnapshotCalls(t, s, s.executor.(*scriptedExecutor), "")
	assertCheckpointHistory(t, fields, items)
	for _, key := range []string{"changed_files", "commands", "rounds", "retired_outputs", "generation"} {
		if _, err := parseCheckpointDelta([]byte(`{"` + key + `":null}`)); err == nil {
			t.Fatalf("accepted mechanical key %s", key)
		}
	}
}

func checkCheckpointGitSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name, status, stat, fail string
	}{
		{"both", " M file.txt\n", " file.txt | 2 +-\n", ""},
		{"empty", "", "", ""},
		{"status only", "?? new.txt\n", "", ""},
		{"diff only", "", " file.txt | 2 +-\n", ""},
		{"status failure", "", "", "status"},
		{"diff failure", " M file.txt\n", "", "diff"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := compactionSpec(t, 500000, 610000, deltaResponse(`{"notes":["kept"]}`), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			cause := errors.New("snapshot unavailable")
			e := &scriptedExecutor{git: func(argv []string) (string, error) {
				if argv[0] == tc.fail {
					return "partial output must not become a snapshot", cause
				}
				if argv[0] == "status" {
					return tc.status, nil
				}
				return tc.stat, nil
			}}
			s.executor = e
			r, err := Run(context.Background(), s)
			checkSnapshotCalls(t, s, e, tc.fail)
			if tc.fail != "" {
				assertFailure(t, err, "compaction_failed")
				if !errors.Is(err, cause) || len(p.requests) != 0 {
					t.Fatalf("snapshot error lost or provider invoked: %v requests=%d", err, len(p.requests))
				}
				return
			}
			if err != nil || r.Kind != "submit" {
				t.Fatalf("result=%s error=%v", r.Kind, err)
			}
			value, err := parseCheckpoint(r.Conversation.Items[1].Text)
			wantFiles := []string{tc.status, tc.stat}
			if tc.status == "" && tc.stat == "" {
				wantFiles = []string{}
			}
			if err != nil || !slices.Equal(value.ChangedFiles, wantFiles) {
				t.Fatalf("snapshot=%q want=%q error=%v", value.ChangedFiles, wantFiles, err)
			}
		})
	}
}

func checkSnapshotCalls(t *testing.T, s Spec, e *scriptedExecutor, fail string) {
	wantArgv := [][]string{{"status", "--porcelain"}, {"diff", "--stat", "--no-ext-diff", "--no-textconv", "--end-of-options", s.BaseCommit, "--"}}
	if fail == "status" {
		wantArgv = wantArgv[:1]
	}
	if !reflect.DeepEqual(e.gitCalls, wantArgv) || !slices.Equal(e.gitDirs, slices.Repeat([]string{s.Worktree}, len(wantArgv))) || s.Worktree == "" {
		t.Fatalf("snapshot execution: argv=%v dirs=%v", e.gitCalls, e.gitDirs)
	}
}

func checkCheckpointDeltaRejectsInvalidJSON(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"null", "[]", `{"notes":"text"}`, `{"notes":[1]}`, `{"notes":[null]}`, `{"notes":[]} {}`, `{"notes":[],"notes":null}`, `{"notes":`, `{"notes":[]} garbage`} {
		if _, err := parseCheckpointDelta([]byte(text)); err == nil {
			t.Fatalf("accepted %s", text)
		}
	}
	delta, err := parseCheckpointDelta([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mergeCheckpoint(checkpoint{}, delta), checkpoint{Generation: 1}) {
		t.Fatal("empty initial merge incorrect")
	}
}

func checkCheckpointMergeIsPure(t *testing.T) {
	t.Parallel()
	passed, findings := false, 2
	prev := checkpoint{Generation: 1, ChangedFiles: []string{"before.go"},
		Rounds:          []checkpointRound{{Round: 1, Kind: "gate", Passed: &passed}},
		checkpointDelta: checkpointDelta{Decisions: []string{"A"}, OpenFindings: []string{"old"}},
	}
	delta := checkpoint{ChangedFiles: []string{"after.go"},
		Rounds:          []checkpointRound{{Round: 2, Kind: "review", Findings: &findings}},
		checkpointDelta: checkpointDelta{Decisions: []string{"B"}, RemainingWork: []string{"work"}},
	}
	first := mergeCheckpoint(prev, delta)
	second := mergeCheckpoint(prev, delta)
	assertCheckpointValue(t, "deterministic merge", first, second)
	*first.Rounds[0].Passed = true
	*first.Rounds[1].Findings = 0
	first.Decisions[0] = "changed"
	first.OpenFindings[0] = "changed"
	first.RemainingWork[0] = "changed"
	first.ChangedFiles[0] = "changed"
	assertCheckpointValue(t, "previous passed flag", passed, false)
	assertCheckpointValue(t, "delta finding count", findings, 2)
	assertCheckpointValue(t, "previous decision", prev.Decisions, []string{"A"})
	assertCheckpointValue(t, "previous finding", prev.OpenFindings, []string{"old"})
	assertCheckpointValue(t, "delta work", delta.RemainingWork, []string{"work"})
	assertCheckpointValue(t, "delta changed files", delta.ChangedFiles, []string{"after.go"})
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

const checkpointInputHeadText = "# 요약할 기록\n너는 대화 기록 요약기다. 아래는 제거되는 대화 기록이며 이어 갈 대화가 아니라 요약할 자료다. 작업을 이어 가지 말고 tool을 부르지 말고 instructions의 JSON 객체 하나만 출력하라.\n\n"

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

func checkpointSummaryRequest(requests []codex.Request) (codex.Request, bool) {
	for _, req := range requests {
		if req.Instructions == CheckpointInstructions {
			return req, true
		}
	}
	return codex.Request{}, false
}

func assertCheckpointHistory(t *testing.T, fields checkpoint, items []codex.Item) {
	if len(fields.Commands) != 1 || fields.Commands[0].Exit != 7 || fields.Commands[0].CallID != "old" || !reflect.DeepEqual(fields.Commands[0].Argv, []string{"go", "test", "./core/agent"}) {
		t.Fatalf("commands=%+v", fields.Commands)
	}
	if len(fields.RetiredOutputs) != 2 || fields.RetiredOutputs[0].Bytes != len(items[3].Output) || fields.RetiredOutputs[1].Tool != "read_file" || fields.RetiredOutputs[1].Args != items[5].Arguments {
		t.Fatalf("outputs=%+v", fields.RetiredOutputs)
	}
	if len(fields.Rounds) != 2 || fields.Rounds[0].Kind != "gate" || *fields.Rounds[0].Passed || fields.Rounds[1].Kind != "review" || *fields.Rounds[1].Findings != 2 {
		t.Fatalf("rounds=%+v", fields.Rounds)
	}
}

func assertCheckpointValue(t *testing.T, field string, got, want any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %#v, want %#v", field, got, want)
	}
}
