package agent

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDecisionRecord(t *testing.T) {
	for _, lane := range []bool{false, true} {
		t.Run(map[bool]string{false: "parent", true: "lane"}[lane], func(t *testing.T) {
			checkDecisionTurn(t, lane)
		})
	}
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
			t.Fatal(ctx.Err())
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
	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			s, p := testSpec(t, response(call("record_decision", raw)), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			s.RecordDecision = func(context.Context, string, Decision) (string, error) {
				t.Fatal("invalid decision reached storage")
				return "", nil
			}
			result, err := Run(t.Context(), s)
			if err != nil || result.Kind != "submit" || !strings.HasPrefix(skillOutput(t, p.requests[1].Items, "record_decision"), "tool_error:") {
				t.Fatalf("invalid=%s result=%s err=%v", raw, result.Kind, err)
			}
		})
	}
}

func checkDecisionFailure(t *testing.T) {
	failure := errors.New("storage failed")
	s, p := testSpec(t, response(call("record_decision", `{"situation":"s","choice":"c","reason":"r"}`), call("submit", `{"summary":"done","tests_run":[]}`)))
	s.RecordDecision = func(context.Context, string, Decision) (string, error) { return "", failure }
	result, err := Run(t.Context(), s)
	if !errors.Is(err, failure) || result.Kind != "" || len(p.requests) != 1 {
		t.Fatalf("storage failure lost: result=%+v err=%v", result, err)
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
