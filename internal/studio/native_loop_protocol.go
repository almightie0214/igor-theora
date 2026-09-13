package studio

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
)

// NativeSubmissionProtocol describes only the Role submission, never text Tool calls.
const NativeSubmissionProtocol = `Use native Tools for operations. For final submission return only a JSON object with contract, summary and the fields required by the admitted Role output contract. A submission is not Flow acceptance.`

func nativeToolDefinitions(allowed []string) []InvocationToolDefinition {
	out := []InvocationToolDefinition{}
	for _, name := range allowed {
		var schema string
		switch name {
		case "tool.request":
			schema = `{"type":"object","properties":{"tool":{"type":"string"},"reason":{"type":"string"},"impact":{"type":"string"}},"required":["tool","reason","impact"],"additionalProperties":false}`
		case "workspace.read":
			schema = `{"type":"object","properties":{"path":{"type":"string"},"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":32768}},"required":["path"],"dependentRequired":{"offset":["limit"],"limit":["offset"]},"additionalProperties":false}`
		case "workspace.patch":
			schema = patchToolSchema
		case "process.run":
			schema = `{"type":"object","properties":{"executable":{"type":"string"},"args":{"type":"array","items":{"type":"string"},"maxItems":256}},"required":["executable","args"],"additionalProperties":false}`
		case "workspace.write":
			schema = `{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"],"additionalProperties":false}`
		case "source.read":
			schema = `{"type":"object","properties":{"source":{"type":"string"},"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1}},"required":["source","offset","limit"],"additionalProperties":false}`
		default:
			continue
		}
		out = append(out, InvocationToolDefinition{Name: name, Schema: json.RawMessage(schema)})
	}
	return out
}

// planNativeTurn validates the whole turn before the first local effect.
func planNativeTurn(request InvocationRequest, events []InvocationEvent) ([]ToolCall, *LoopOutput, error) {
	result, err := AssembleInvocation(request, events)
	if err != nil {
		return nil, nil, err
	}
	if result.Terminal.Delivery != "received" || result.Terminal.Effect != "ended" {
		return nil, nil, ErrConflict
	}
	calls := []ToolCall{}
	var text bytes.Buffer
	for _, item := range result.Content {
		if item.Call == nil {
			text.WriteString(item.Text)
			continue
		}
		call, err := decodeNativeTool(*item.Call)
		if err != nil {
			return nil, nil, err
		}
		calls = append(calls, call)
	}
	if len(calls) > 0 {
		if result.Terminal.Reason != "tool_calls" {
			return nil, nil, ErrConflict
		}
		return calls, nil, nil
	}
	if result.Terminal.Reason != "completed" {
		return nil, nil, ErrConflict
	}
	output, err := decodeRoleSubmission(text.Bytes(), request.OutputContract)
	if err != nil {
		return nil, nil, err
	}
	if err := validateLoopOutput(output, request.OutputContract); err != nil {
		return nil, nil, err
	}
	return nil, output, nil
}

func strictNativeJSON(raw []byte, target any) error {
	if _, err := canonicalJSONObject(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return ErrConflict
	}
	return nil
}

func decodeNativeTool(call InvocationToolCall) (ToolCall, error) {
	out := ToolCall{Invocation: call.Invocation, ID: call.ID, Tool: call.Name}
	var fields map[string]json.RawMessage
	if err := strictNativeJSON(call.Arguments, &fields); err != nil {
		return out, err
	}
	expected := map[string][]string{"workspace.read": {"path"}, "workspace.write": {"path", "content"}, "source.read": {"source", "offset", "limit"}, "workspace.patch": {"files"}, "process.run": {"executable", "args"}, "tool.request": {"tool", "reason", "impact"}}
	keys, ok := expected[call.Name]
	if call.Name == "workspace.read" && len(fields) > 1 {
		keys = []string{"path", "offset", "limit"}
	}
	if !ok || len(fields) != len(keys) {
		return out, ErrConflict
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			return out, ErrConflict
		}
	}
	if call.Name == "workspace.patch" {
		if err := validatePatchWire(fields["files"]); err != nil {
			return out, err
		}
	}
	var args struct {
		Tool       string      `json:"tool"`
		Reason     string      `json:"reason"`
		Impact     string      `json:"impact"`
		Path       string      `json:"path"`
		Content    string      `json:"content"`
		Source     string      `json:"source"`
		Offset     int         `json:"offset"`
		Limit      int         `json:"limit"`
		Files      []PatchFile `json:"files"`
		Executable string      `json:"executable"`
		Args       []string    `json:"args"`
	}
	if err := strictNativeJSON(call.Arguments, &args); err != nil {
		return out, err
	}
	for _, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return out, ErrConflict
		}
	}
	out.Path, out.Content, out.Source, out.Offset, out.Limit = args.Path, []byte(args.Content), args.Source, args.Offset, args.Limit
	out.Files, out.Executable, out.Args = args.Files, args.Executable, args.Args
	out.RequestedTool, out.Reason, out.Impact = args.Tool, args.Reason, args.Impact
	return out, validateNativeToolArguments(out, len(fields))
}

func validateNativeToolArguments(c ToolCall, fields int) error {
	if c.Tool == "tool.request" {
		return validateTemporaryRequest(c)
	}
	if c.Tool == "workspace.patch" {
		return validatePatch(c.Files)
	}
	if c.Tool == "process.run" {
		return validateProcessRequest(processRequest{Call: c.ID, Invocation: c.Invocation, Executable: c.Executable, Args: c.Args})
	}
	if c.Tool == "source.read" && c.Source == "" {
		return ErrConflict
	}
	if c.Tool != "source.read" && c.Path == "" {
		return ErrConflict
	}
	if c.Tool == "source.read" || (c.Tool == "workspace.read" && fields > 1) {
		if c.Offset < 0 || c.Limit < 1 || c.Limit > MaxToolOutputBytes {
			return ErrConflict
		}
	}
	return nil
}

func sameNativeDefinition(a, b InvocationToolDefinition) bool {
	x, err := canonicalJSONObject(a.Schema)
	if err != nil {
		return false
	}
	y, err := canonicalJSONObject(b.Schema)
	return err == nil && a.Name == b.Name && reflect.DeepEqual(x, y)
}
