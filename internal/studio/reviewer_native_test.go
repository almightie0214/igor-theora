package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestReviewerNativeReadReopensLargeExactSource(t *testing.T) {
	source := gateFixtureSource + "\n//" + strings.Repeat("x", MaxToolOutputBytes) + "tail\n"
	s, c := reviewerFixtureSource(t, source)
	m, err := s.AdmitReviewer(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	definition := nativeToolDefinitions([]string{"workspace.read"})[0]
	if !strings.Contains(string(definition.Schema), `"offset"`) || !strings.Contains(string(definition.Schema), `"limit"`) {
		t.Fatal("native read does not advertise bounds")
	}
	var actual strings.Builder
	for offset := 0; offset < len(source); offset += MaxToolOutputBytes {
		args, _ := json.Marshal(map[string]any{"path": "cmd/structurecheck/main.go", "offset": offset, "limit": MaxToolOutputBytes})
		call, err := decodeNativeTool(InvocationToolCall{Invocation: "inv", ID: string(args), Name: "workspace.read", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		call.Lane, call.Run = m.Admission.Lane, m.ID
		r, err := s.DispatchTool(context.Background(), call)
		if err != nil || r.Status != ToolSucceeded || r.Truncated {
			t.Fatal("native exact read", r, err)
		}
		actual.Write(r.Output)
	}
	if actual.String() != source {
		t.Fatal("native source lost its tail")
	}
}

func TestReviewerNativeReadRejectsInvalidBounds(t *testing.T) {
	for _, args := range []string{
		`{"path":"x","offset":1}`, `{"path":"x","limit":2}`,
		`{"path":"x","offset":-1,"limit":2}`, `{"path":"x","offset":0,"limit":0}`,
		`{"path":"x","offset":0,"limit":32769}`, `{"path":"x","offset":null,"limit":2}`,
	} {
		if _, err := decodeNativeTool(InvocationToolCall{Name: "workspace.read", Arguments: json.RawMessage(args)}); err == nil {
			t.Fatal("invalid range accepted", args)
		}
	}
}
