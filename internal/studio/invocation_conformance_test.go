package studio

import (
	"encoding/json"
	"os"
	"testing"
)

// These pinned synthetic source fixtures specify common semantics, not a codec
// implementation or live success. Their missing native item identity is retained.
func TestInvocationSourceConformance(t *testing.T) {
	for _, provider := range []string{"responses", "anthropic"} {
		t.Run(provider, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/invocation-" + provider + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var wire []map[string]json.RawMessage
			if err = json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			v := fixtureMeaning{}
			for _, event := range wire {
				var kind string
				_ = json.Unmarshal(event["type"], &kind)
				if provider == "responses" {
					v.responses(kind, event)
				} else {
					v.anthropic(kind, event)
				}
			}
			text, args, native, terminal := v.text, v.args, v.native, v.terminal
			input, output := v.input, v.output
			if text != "the answer" || args != `{"path":"x"}` || native == "" || terminal != "tool_calls" {
				t.Fatal("source semantics changed")
			}
			r := invocationFixture()
			r.Tools[0].Name = "read_file"
			events := invocationEvents()
			events[1].Content.Call.Name = v.name
			events[2].Terminal.Reason = v.terminal
			events[1].Content.Call.Arguments = json.RawMessage(args)
			events = append(events[:1], append([]InvocationEvent{{Version: InvocationVersion, Invocation: r.ID, ID: "text", Kind: "content", Content: &InvocationContent{ID: "text", Kind: "text", Role: "assistant", Text: text}}}, events[1:]...)...)
			usage := InvocationUsage{Input: InvocationMeasure{Value: &input, Unit: "tokens", Inclusion: "unknown", Source: provider}, Output: InvocationMeasure{Value: &output, Unit: "tokens", Inclusion: "unknown", Source: provider}}
			events = append(events[:3], append([]InvocationEvent{{Version: InvocationVersion, Invocation: r.ID, ID: "usage", Kind: "usage", Usage: &usage}}, events[3:]...)...)
			for i := range events {
				events[i].Sequence = uint64(i)
			}
			result, err := AssembleInvocation(r, events)
			if err != nil {
				t.Fatal(err)
			}
			if *result.Usage.Input.Value != 3 || *result.Usage.Output.Value != 7 || result.Usage.Reasoning.Value != nil {
				t.Fatal("usage lost")
			}
			if err = ValidateNativeCallMappings(r, result, []NativeCallMapping{{Provider: r.Scope.Provider, Invocation: r.ID, NativeCall: native, StudioCall: "call-1"}}); err == nil {
				t.Fatal("source missing item identity was invented")
			}
		})
	}
}

func TestInvocationPartialPrivateAndMapping(t *testing.T) {
	r := invocationFixture()
	e := invocationEvents()
	delta := InvocationEvent{Version: InvocationVersion, Invocation: r.ID, ID: "delta", Kind: "delta", Item: "item-1", Delta: `{"path":"x"}`}
	e = append(e[:1], append([]InvocationEvent{delta}, e[1:]...)...)
	for i := range e {
		e[i].Sequence = uint64(i)
	}
	result, err := AssembleInvocation(r, e)
	if err != nil {
		t.Fatal(err)
	}
	mapping := NativeCallMapping{Provider: r.Scope.Provider, Invocation: r.ID, NativeItem: "native-item", NativeCall: "native-call", StudioCall: "call-1"}
	if err = ValidateNativeCallMappings(r, result, []NativeCallMapping{mapping}); err != nil {
		t.Fatal(err)
	}
	if err = ValidateNativeCallMappings(r, result, []NativeCallMapping{mapping, mapping}); err == nil {
		t.Fatal("duplicate mapping")
	}
	r.Private = []InvocationPrivateRef{{Scope: r.Scope, Reference: "protected-ref"}}
	if _, _, err = CanonicalInvocationRequest(r); err != nil {
		t.Fatal(err)
	}
	r.Private[0].Scope.Principal = "foreign"
	if _, _, err = CanonicalInvocationRequest(r); err == nil {
		t.Fatal("foreign private continuation")
	}
	r = invocationFixture()
	e[1].Delta = `{"path":`
	if _, err = AssembleInvocation(r, e); err == nil {
		t.Fatal("incomplete delta accepted")
	}
}

type fixtureMeaning struct {
	text, args, native, name, terminal string
	stopReason                         string
	input, output                      uint64
}

func (v *fixtureMeaning) responses(kind string, event map[string]json.RawMessage) {
	switch kind {
	case "response.output_text.delta":
		_ = json.Unmarshal(event["delta"], &v.text)
	case "response.output_item.done":
		var item struct {
			Type, CallID, Name, Arguments string
			Call                          string `json:"call_id"`
		}
		_ = json.Unmarshal(event["item"], &item)
		if item.Type == "function_call" {
			v.args = item.Arguments
			v.native = item.Call
			v.name = item.Name
		}
	case "response.completed":
		var response struct {
			Usage struct {
				Input  uint64 `json:"input_tokens"`
				Output uint64 `json:"output_tokens"`
			}
		}
		_ = json.Unmarshal(event["response"], &response)
		v.input, v.output = response.Usage.Input, response.Usage.Output
		v.terminal = "tool_calls"

	}
}
func (v *fixtureMeaning) anthropic(kind string, event map[string]json.RawMessage) {
	switch kind {
	case "message_start":
		var message struct {
			Usage struct {
				Input uint64 `json:"input_tokens"`
			}
		}
		_ = json.Unmarshal(event["message"], &message)
		v.input = message.Usage.Input
	case "content_block_start":
		var block struct{ Type, ID, Name string }
		_ = json.Unmarshal(event["content_block"], &block)
		if block.Type == "tool_use" {
			v.native = block.ID
			v.name = block.Name
		}
	case "content_block_delta":
		var delta struct {
			Type, Text string
			Partial    string `json:"partial_json"`
		}
		_ = json.Unmarshal(event["delta"], &delta)
		if delta.Type == "text_delta" {
			v.text += delta.Text
		}
		if delta.Type == "input_json_delta" {
			v.args += delta.Partial
		}
	case "message_delta":
		var delta struct {
			Stop string `json:"stop_reason"`
		}
		_ = json.Unmarshal(event["delta"], &delta)
		var usage struct {
			Output uint64 `json:"output_tokens"`
		}
		_ = json.Unmarshal(event["usage"], &usage)
		v.output = usage.Output
		v.stopReason = delta.Stop
	case "message_stop":
		// A stop reason announces intent; only message_stop observes completion.
		if v.stopReason == "tool_use" {
			v.terminal = "tool_calls"
		}
	}
}
