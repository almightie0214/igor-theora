package studio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func codecRequest() InvocationRequest {
	r := invocationFixture()
	r.Scope.Provider = "openai"
	r.Scope.Protocol = CodexProtocol
	r.CapabilityRevision = CodexProtocol
	r.Effort = "high"
	return r
}
func TestCodexCodecEncoding(t *testing.T) {
	r := codecRequest()
	w, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, d, _ := CanonicalInvocationRequest(r)
	if w.CommonDigest != d || w.WireDigest != sha256.Sum256(w.Body) || w.CommonDigest == w.WireDigest {
		t.Fatal("digest identity")
	}
	if !strings.Contains(string(w.Body), `"store":false`) {
		t.Fatal(string(w.Body))
	}
}

// Source-derived Responses shape; identity/status are explicit synthetic additions
// to the pinned reference's deliberately identity-incomplete fixtures.
func codecStream() string {
	return strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"r1","status":"in_progress"}}`,
		`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"m1","type":"message"}}`,
		`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m1","delta":"the answer"}`,
		`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"m1","type":"message","status":"completed","content":[{"type":"output_text","text":"the answer"}]}}`,
		`data: {"type":"response.output_item.added","output_index":1,"item":{"id":"f1","type":"function_call","call_id":"c1","name":"workspace_read","arguments":""}}`,
		`data: {"type":"response.function_call_arguments.delta","output_index":1,"item_id":"f1","delta":"{\"path\":"}`,
		`data: {"type":"response.function_call_arguments.delta","output_index":1,"item_id":"f1","delta":"\"x\"}"}`,
		`data: {"type":"response.output_item.done","output_index":1,"item":{"id":"f1","type":"function_call","status":"completed","call_id":"c1","name":"workspace_read","arguments":"{\"path\":\"x\"}"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"id":"m1","type":"message","status":"completed","content":[{"type":"output_text","text":"the answer"}]},{"id":"f1","type":"function_call","status":"completed","call_id":"c1","name":"workspace_read","arguments":"{\"path\":\"x\"}"}],"usage":{"input_tokens":3,"output_tokens":7}}}`,
		"",
	}, "\n\n")
}
func TestCodexCodecFragmentedConformance(t *testing.T) {
	raw := strings.Replace(codecStream(), `"type":"response.created",`, `"type":"response.created",`+"\ndata: ", 1)
	raw = strings.ReplaceAll(raw, "\n", "\r\n")
	var p CodexSSEParser
	if err := p.Start(codecRequest(), nil); err != nil {
		t.Fatal(err)
	}
	for _, b := range []byte(raw) {
		if err := p.Feed([]byte{b}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := p.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if out.Result.Terminal.Reason != "tool_calls" || len(out.Result.Content) != 2 || len(out.Mappings) != 1 {
		t.Fatal(out)
	}
	assertCodexOtherConformance(t, out)
}
func assertCodexOtherConformance(t *testing.T, out CodexDecodedInvocation) {
	t.Helper()
	wire, err := os.ReadFile("testdata/invocation-anthropic.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := codexOtherConformance(out, wire); err != nil {
		t.Fatal(err)
	}
}

func codexOtherConformance(out CodexDecodedInvocation, wire []byte) error {
	var events []map[string]json.RawMessage
	if err := json.Unmarshal(wire, &events); err != nil {
		return err
	}
	var other fixtureMeaning
	for _, e := range events {
		var kind string
		_ = json.Unmarshal(e["type"], &kind)
		other.anthropic(kind, e)
	}
	ar := codecRequest()
	ar.Scope.Provider = "anthropic"
	ar.Tools[0].Name = "read_file"
	ae := invocationEvents()
	ae[1].Content.Call.Name = other.name
	ae[1].Content.Call.Arguments = json.RawMessage(other.args)
	ae[2].Terminal.Reason = other.terminal
	ae = append(ae[:1], append([]InvocationEvent{{Invocation: ar.ID, ID: "text", Kind: "content", Content: &InvocationContent{ID: "text", Role: "assistant", Kind: "text", Text: other.text}}}, ae[1:]...)...)
	for i := range ae {
		ae[i].Sequence = uint64(i)
	}
	common, err := AssembleInvocation(ar, ae)
	if err != nil {
		return err
	}
	// The pinned fixture uses read_file for the codec's workspace.read Tool.
	// Keep the alias explicit; never replace an observed name with the expectation.
	toolNames := map[string]string{"read_file": "workspace.read"}
	if toolNames[common.Content[1].Call.Name] != out.Result.Content[1].Call.Name {
		return fmt.Errorf("conformance tool name")
	}
	if common.Terminal.Reason != out.Result.Terminal.Reason {
		return fmt.Errorf("conformance terminal")
	}
	if other.text != out.Result.Content[0].Text || other.args != string(out.Result.Content[1].Call.Arguments) || other.terminal != out.Result.Terminal.Reason || other.output != *out.Result.Usage.Output.Value {
		return fmt.Errorf("different common meaning")
	}
	if out.Result.Usage.Reasoning.Value != nil || out.Result.Usage.CacheWrite.Value != nil {
		return fmt.Errorf("unknown became zero")
	}
	return nil
}
func TestCodexCodecKeepsEmptyCallIDForProcessing(t *testing.T) {
	raw := strings.ReplaceAll(codecStream(), `"call_id":"c1"`, `"call_id":""`)
	out, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
	if err != nil || len(out.Mappings) != 1 || out.Mappings[0].NativeCall != "" {
		t.Fatal(err, out.Mappings)
	}
	if ValidateNativeCallMappings(codecRequest(), out.Result, out.Mappings) == nil {
		t.Fatal("empty native call accepted as bound")
	}
}

func TestCodexCodecRejectsCorruption(t *testing.T) {
	raw := codecStream()
	cases := []string{
		strings.Replace(raw, `"item_id":"f1"`, `"item_id":"foreign"`, 1),
		strings.Replace(raw, `"id":"f1","type":"function_call"`, `"id":"m1","type":"function_call"`, 1),
		strings.Replace(raw, `"delta":"the answer"`, `"delta":"wrong"`, 1),
		strings.Replace(raw, `"input_tokens":3`, `"input_tokens":-1`, 1),
		strings.Replace(raw, `"input_tokens":3`, `"input_tokens":3,"input_tokens":4`, 1),
		raw[:len(raw)-1], raw + `data: {"type":"response.created"}` + "\n\n",
	}
	for i, v := range cases {
		if _, err := DecodeCodexInvocation(codecRequest(), []byte(v)); err == nil {
			t.Fatalf("case %d", i)
		}
	}
	var p CodexSSEParser
	if err := p.Start(codecRequest(), nil); err != nil {
		t.Fatal(err)
	}
	if p.Feed([]byte(strings.Repeat("x", MaxCodexFrameBytes+1))) == nil || p.Feed(nil) == nil {
		t.Fatal("bounds/poison")
	}
}
func TestCodexCodecFailureAndMissingMeter(t *testing.T) {
	for _, kind := range []string{"failed", "incomplete", "completed"} {
		raw := `data: {"type":"response.created","response":{"id":"r","status":"in_progress"}}` + "\n\n" + `data: {"type":"response.` + kind + `","response":{"id":"r","status":"` + kind + `"}}` + "\n\n"
		out, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if out.Result.Usage.Input.Value != nil {
			t.Fatal("missing meter")
		}
		if kind != "completed" && out.Result.Terminal.Reason == "completed" {
			t.Fatal("failure completed")
		}
	}
}
func TestCodexCodecToolRoundTrip(t *testing.T) {
	r := codecRequest()
	out, err := DecodeCodexInvocation(r, []byte(codecStream()))
	if err != nil {
		t.Fatal(err)
	}
	r.ID = "next"
	r.Content = append(r.Content, out.Result.Content...)
	call := out.Result.Content[1].Call
	r.Content = append(r.Content, InvocationContent{ID: "result", Kind: "tool_result", Role: "tool", Result: &InvocationToolResult{Call: call.ID, Invocation: call.Invocation, Status: ToolSucceeded, Output: "ok", Source: "source", EffectReceipt: "receipt"}})
	wire, err := EncodeCodexInvocation(r, out.Mappings, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wire.Body), `"type":"function_call_output"`) || !strings.Contains(string(wire.Body), `"call_id":"c1"`) {
		t.Fatal("native result missing")
	}
	if _, err = EncodeCodexInvocation(r, nil, nil); err == nil {
		t.Fatal("missing mapping")
	}
	r.Content[len(r.Content)-1].Result.Status = ToolEffectUnknown
	if _, err = EncodeCodexInvocation(r, out.Mappings, nil); err == nil {
		t.Fatal("unknown effect replay")
	}
}

func TestCodexCodecNoSyntheticTerminal(t *testing.T) {
	for _, raw := range []string{"", "data: [DONE]\n\n", "data: {\"type\":\"response.completed\"}\n\n", "data: {", "data: {\"type\":\"unknown\"}\n\n"} {
		if _, err := DecodeCodexInvocation(codecRequest(), []byte(raw)); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
