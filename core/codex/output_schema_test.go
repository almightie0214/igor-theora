package codex

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestResponsesBodyOutputSchema(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["notes"],"properties":{"notes":{"type":["array","null"],"items":{"type":"string"}}}}`)
	var wantSchema any
	if err := json.Unmarshal(schema, &wantSchema); err != nil {
		t.Fatal(err)
	}
	encodes := []struct {
		name string
		fn   func(Request) ([]byte, error)
	}{
		{"codex", requestBody},
		{"xai", XAIOptions().Encode},
	}
	for _, enc := range encodes {
		t.Run(enc.name, func(t *testing.T) {
			base := Request{Model: "m", Effort: "high", Instructions: "rules", RunID: "run",
				Tools: []ToolSpec{{Name: "read", Parameters: json.RawMessage(`{"type":"object"}`)}}}
			assertResponsesBodyOmitsText(t, enc.fn, base)
			empty := base
			empty.OutputSchema = json.RawMessage{}
			assertResponsesBodyOmitsText(t, enc.fn, empty)
			with := base
			with.OutputSchema = schema
			assertResponsesBodyTextFormat(t, enc.fn, with, wantSchema)
			assertResponsesBodyTextFormat(t, enc.fn, Request{Model: "m", OutputSchema: schema}, wantSchema)
		})
	}
}

func assertResponsesBodyOmitsText(t *testing.T, encode func(Request) ([]byte, error), req Request) {
	raw, err := encode(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["text"]; ok {
		t.Fatalf("text key present: %s", raw)
	}
}

func assertResponsesBodyTextFormat(t *testing.T, encode func(Request) ([]byte, error), with Request, wantSchema any) {
	raw, err := encode(with)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	text, _ := got["text"].(map[string]any)
	format, _ := text["format"].(map[string]any)
	if len(text) != 1 || len(format) != 4 || format["type"] != "json_schema" || format["name"] != "output" || format["strict"] != true || !reflect.DeepEqual(format["schema"], wantSchema) {
		t.Fatalf("text.format = %#v", text)
	}
	delete(got, "text")
	without := with
	without.OutputSchema = nil
	bare, err := encode(without)
	if err != nil {
		t.Fatal(err)
	}
	var absent map[string]any
	if err := json.Unmarshal(bare, &absent); err != nil {
		t.Fatal(err)
	}
	if _, ok := absent["text"]; ok || !reflect.DeepEqual(got, absent) {
		t.Fatalf("schema changed the rest of the body: %s", raw)
	}
}
