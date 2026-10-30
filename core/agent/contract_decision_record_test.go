package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDecisionRecord(t *testing.T) {
	for _, lane := range []bool{false, true} {
		t.Run(map[bool]string{false: "parent", true: "lane"}[lane], func(t *testing.T) {
			checkDecisionTurn(t, lane)
			t.Run("reference rejection", func(t *testing.T) { checkDecisionInputRejection(t, lane) })
		})
	}
	t.Run("references", checkDecisionReferences)
	t.Run("invalid inputs", checkDecisionInputs)
	t.Run("record failure", checkDecisionFailure)
	t.Run("visibility", checkDecisionVisibility)
}

func checkDecisionTurn(t *testing.T, lane bool) {
	item := call("record_decision", `{"situation":"Situation","choice":"Choice","reason":"Reason","paths":["core/a.go"]}`)
	item.CallID = "call-42"
	s, p := testSpec(t, response(item), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.Lane = lane
	var got Decision
	var id string
	s.RecordDecision = func(ctx context.Context, callID string, value Decision) (string, error) {
		if ctx.Err() != nil {
			t.Error(ctx.Err())
			return "", ctx.Err()
		}
		id, got = callID, value
		return "D42", nil
	}
	result, err := Run(t.Context(), s)
	want := Decision{Situation: "Situation", Choice: "Choice", Reason: "Reason", Paths: []string{"core/a.go"}}
	if err != nil || result.Kind != "submit" || id != "call-42" || !reflect.DeepEqual(got, want) || len(p.requests) != 2 {
		t.Fatalf("result=%+v id=%s decision=%+v requests=%d err=%v", result, id, got, len(p.requests), err)
	}
	if out := skillOutput(t, p.requests[1].Items, "call-42"); out != "D42" {
		t.Fatalf("decision result in next turn: %q", out)
	}
}

func checkDecisionInputs(t *testing.T) {
	invalid := []string{
		`{"situation":" ","choice":"c","reason":"r"}`,
		`{"situation":"s","choice":"","reason":"r"}`,
		`{"situation":"s","choice":"c","reason":"\t"}`,
		`{"situation":"s","choice":"c","reason":"r","paths":["../outside"]}`,
		`{"situation":"s","choice":"c","reason":"r","paths":["/absolute"]}`,
		`{"situation":"s","choice":"c","reason":"r","paths":["src/.GIT/config"]}`,
		`{"situation":"s","choice":"c","reason":"r","paths":[".theora/state"]}`,
		`{"situation":"s","choice":"c","reason":"r","paths":["{tmp}/x"]}`,
		`{"situation":"s","choice":"c","reason":"r","paths":[null]}`,
		`{"situation":"s","choice":"c","reason":"r","paths":null}`,
		`{"situation":"s","choice":"c","reason":"r","extra":true}`,
	}
	for _, name := range []string{"source_decision", "source_input"} {
		for _, raw := range []string{`""`, `null`, `1`, `"-1"`, `"0"`, `"01"`, `"+1"`, `" 1"`, `"1.0"`, `"9223372036854775808"`} {
			prefix := `{"situation":"s","choice":"c","reason":"r",`
			if name == "source_input" {
				prefix += `"source_decision":"1",`
			}
			invalid = append(invalid, prefix+`"`+name+`":`+raw+`}`)
		}
	}
	invalid = append(invalid,
		`{"situation":"s","choice":"c","reason":"r","source_input":"1"}`,
		`{"situation":"s","choice":"c","reason":"r","SOURCE_DECISION":""}`,
		`{"situation":"s","choice":"c","reason":"r","source_decision":"1","SOURCE_INPUT":""}`,
		`{"situation":"s","choice":"c","reason":"r","\u017fource_deci\u017fion":""}`,
		`{"situation":"s","choice":"c","reason":"r","\u017fource_deci\u017fion":"-1"}`,
		`{"situation":"s","choice":"c","reason":"r","source_decision":"1","\u017fource_input":""}`,
		`{"situation":"s","choice":"c","reason":"r","source_decision":"1","\u017fource_input":"-1"}`)

	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			s, p := testSpec(t, response(call("record_decision", raw)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			s.RecordDecision = func(context.Context, string, Decision) (string, error) {
				t.Error("invalid decision reached storage")
				return "", errors.New("invalid decision reached storage")
			}
			result, err := Run(t.Context(), s)
			if err != nil || result.Kind != "submit" || !strings.HasPrefix(skillOutput(t, p.requests[1].Items, "record_decision"), "tool_error:") {
				t.Fatalf("invalid=%s result=%s err=%v", raw, result.Kind, err)
			}
		})
	}
}

func checkDecisionFailure(t *testing.T) {
	storage := errors.New("storage failed")
	input := &InputError{Reason: "source input is not delivered"}
	for _, tc := range []struct {
		name   string
		err    error
		cancel bool
	}{
		{"storage", storage, false},
		{"joined storage", errors.Join(input, storage), false},
		{"joined input", errors.Join(input), false},
		{"cancellation", context.Canceled, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s, p := testSpec(t, response(call("record_decision", `{"situation":"s","choice":"c","reason":"r"}`), call("submit", `{"summary":"done","tests_run":[]}`)))
			s.RecordDecision = func(context.Context, string, Decision) (string, error) {
				if tc.cancel {
					cancel()
				}
				return "", tc.err
			}
			result, err := Run(ctx, s)
			if !errors.Is(err, tc.err) || result.Kind != "" || len(p.requests) != 1 {
				t.Fatalf("callback failure lost: result=%+v err=%v", result, err)
			}
			want := "internal_error"
			if tc.cancel {
				want = "interrupted"
			}
			assertFailure(t, err, want)
		})
	}
}

func checkDecisionInputRejection(t *testing.T, lane bool) {
	bad := call("record_decision", `{"situation":"s","choice":"c","reason":"r","source_decision":"1","source_input":"2"}`)
	bad.CallID = "bad-reference"
	good := call("record_decision", `{"situation":"s","choice":"c","reason":"r","source_decision":"1","source_input":"3"}`)
	good.CallID = "correct-reference"
	s, p := testSpec(t, response(bad), response(good), response(roleEnd("implementer")))
	s.RunID, s.Lane = "same-run", lane
	invoked := 0
	s.RecordDecision = func(_ context.Context, id string, value Decision) (string, error) {
		invoked++
		if invoked == 1 && id == bad.CallID && value.SourceInput == "2" {
			return "", &InputError{Reason: "source_input is not delivered for D1"}
		}
		if invoked != 2 || id != good.CallID || value.SourceDecision != "1" || value.SourceInput != "3" {
			return "", errors.New("corrected reference changed")
		}
		return "D42", nil
	}
	result, err := Run(t.Context(), s)
	if err != nil || result.Kind != "submit" || invoked != 2 || len(p.requests) != 3 {
		t.Fatalf("reference correction failed: kind=%s calls=%d requests=%d err=%v", result.Kind, invoked, len(p.requests), err)
	}
	if out := skillOutput(t, p.requests[1].Items, bad.CallID); out != "tool_error: source_input is not delivered for D1" {
		t.Fatalf("reference rejection missing: %q", out)
	}
	if out := skillOutput(t, p.requests[2].Items, good.CallID); out != "D42" {
		t.Fatalf("corrected result missing: %q", out)
	}
	for _, req := range p.requests {
		if req.RunID != s.RunID {
			t.Errorf("run changed: %q", req.RunID)
		}
	}
	assertAnsweredCalls(t, result.Conversation.Items)
}

func checkDecisionReferences(t *testing.T) {
	for _, test := range []struct{ sourceKey, inputKey, input string }{
		{"source_decision", "source_input", ""},
		{"source_decision", "source_input", "9223372036854775807"},
		{`\u017fource_deci\u017fion`, `\u017fource_input`, "9223372036854775807"},
	} {
		t.Run(test.sourceKey+"/input="+test.input, func(t *testing.T) {
			want := Decision{Situation: "s", Choice: "c", Reason: "r", SourceDecision: "9223372036854775807", SourceInput: test.input}
			raw := `{"situation":"s","choice":"c","reason":"r","` + test.sourceKey + `":"9223372036854775807"`
			if test.input != "" {
				raw += `,"` + test.inputKey + `":"` + test.input + `"`
			}
			s, p := testSpec(t, response(call("record_decision", raw+`}`)), response(roleEnd("implementer")))
			var got Decision
			s.RecordDecision = func(_ context.Context, _ string, value Decision) (string, error) {
				got = value
				return "D43", nil
			}
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "submit" || !reflect.DeepEqual(got, want) {
				t.Fatalf("reference callback=%+v want=%+v kind=%s err=%v", got, want, r.Kind, err)
			}
			for _, tool := range p.requests[0].Tools {
				if tool.Name == "record_decision" {
					checkDecisionReferenceSchema(t, tool.Parameters, "source_decision", "source_input")
				}
			}
		})
	}
}

func checkDecisionReferenceSchema(t *testing.T, raw json.RawMessage, names ...string) {
	var schema struct {
		Properties map[string]struct{ Type string }
		Required   []string
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if schema.Properties[name].Type != "string" {
			t.Errorf("%s is not a decimal string field: %s", name, raw)
		}
		for _, required := range schema.Required {
			if required == name {
				t.Errorf("%s must remain optional", name)
			}
		}
	}
}

func checkDecisionVisibility(t *testing.T) {
	for _, tc := range []struct {
		role                          string
		lane, without, callback, want bool
	}{
		{"implementer", false, false, true, true},
		{"implementer", true, false, true, true},
		{"implementer", false, true, true, false},
		{"implementer", false, false, false, false},
		{"reviewer", false, false, true, false},
		{"designer", false, false, true, false},
	} {
		s := Spec{Role: tc.role, Lane: tc.lane}
		if tc.callback {
			s.RecordDecision = func(context.Context, string, Decision) (string, error) { return "D1", nil }
		}
		if tc.without {
			s.Without = []string{"record_decision"}
		}
		found := false
		for _, tool := range specTools(s) {
			found = found || tool.Name == "record_decision"
		}
		if found != tc.want {
			t.Fatalf("visibility %+v: %v", tc, found)
		}
	}
}
