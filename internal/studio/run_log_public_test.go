package studio

import (
	"context"
	"encoding/json"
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
