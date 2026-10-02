package studio

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"
)

// NativeSubmissionProtocol describes only the Role submission, never text Tool calls.
const NativeSubmissionProtocol = `Use native Tools for operations. For final submission return only a JSON object with contract, summary and the fields required by the admitted Role output contract. When the work cannot complete, omit success fields and use stop with reason, completed, remaining, evidence, resume_condition and next_action. A submission is not Flow acceptance.`

const activeWorkToolSchema = `{"type":"object","$defs":{"change":{"type":"object","properties":{"operation":{"type":"string","enum":["add","replace","revoke"]},"id":{"type":"string"},"value":{"type":"string","maxLength":2048}},"required":["operation","id","value"],"additionalProperties":false},"question_change":{"type":"object","properties":{"operation":{"type":"string","enum":["add","resolve","reopen"]},"id":{"type":"string"},"value":{"type":"string","maxLength":2048}},"required":["operation","id","value"],"additionalProperties":false},"source":{"type":"object","properties":{"origin_run":{"type":"string"},"invocation":{"type":"string"},"call":{"type":"string"},"receipt":{"type":"string"},"output_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"original_size":{"type":"integer","minimum":0}},"required":["origin_run","invocation","call","receipt","output_digest","original_size"],"additionalProperties":false},"source_change":{"type":"object","properties":{"operation":{"type":"string","enum":["add","replace","revoke"]},"id":{"type":"string"},"value":{"$ref":"#/$defs/source"}},"required":["operation","id"],"additionalProperties":false}},"properties":{"expected_state_revision":{"type":"string","pattern":"^[0-9a-f]{64}$"},"decisions":{"type":"array","items":{"$ref":"#/$defs/change"},"maxItems":16},"questions":{"type":"array","items":{"$ref":"#/$defs/question_change"},"maxItems":16},"observed_state":{"type":"array","items":{"$ref":"#/$defs/change"},"maxItems":16},"verification":{"type":"array","items":{"$ref":"#/$defs/change"},"maxItems":16},"unverified":{"type":"array","items":{"$ref":"#/$defs/change"},"maxItems":16},"remaining_work":{"type":"array","items":{"$ref":"#/$defs/change"},"maxItems":16},"pending_input":{"type":"array","items":{"$ref":"#/$defs/change"},"maxItems":16},"pins":{"type":"array","items":{"$ref":"#/$defs/change"},"maxItems":16},"required_sources":{"type":"array","items":{"$ref":"#/$defs/source_change"},"maxItems":16}},"required":["expected_state_revision","decisions","questions","observed_state","verification","unverified","remaining_work","pending_input","pins","required_sources"],"additionalProperties":false}`

func nativeToolDefinitions(allowed []string) []InvocationToolDefinition {
	out := []InvocationToolDefinition{}
	for _, name := range allowed {
		var schema string
		switch name {
		case "tool.request":
			schema = `{"type":"object","properties":{"tool":{"type":"string"},"reason":{"type":"string"},"impact":{"type":"string"}},"required":["tool","reason","impact"],"additionalProperties":false}`
		case "workspace.read":
			schema = `{"type":"object","properties":{"path":{"type":"string"},"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":32768}},"required":["path"],"dependentRequired":{"offset":["limit"],"limit":["offset"]},"additionalProperties":false}`
		case "workspace.diff":
			schema = `{"type":"object","properties":{"path":{"type":"string","description":"Literal repository path, or empty for the complete fixed base/candidate diff"},"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":32768}},"required":["path","offset","limit"],"additionalProperties":false}`
		case "workspace.patch":
			schema = patchToolSchema
		case "process.run":
			schema = `{"type":"object","properties":{"executable":{"type":"string"},"args":{"type":"array","items":{"type":"string"},"maxItems":256}},"required":["executable","args"],"additionalProperties":false}`
		case "workspace.write":
			schema = `{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"],"additionalProperties":false}`
		case "source.read":
			schema = `{"type":"object","properties":{"origin_run":{"type":"string"},"source":{"type":"string"},"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1}},"required":["source","offset","limit"],"additionalProperties":false}`
		case "context.search":
			schema = `{"type":"object","properties":{"query":{"type":"string","minLength":1,"maxLength":512},"limit":{"type":"integer","minimum":1,"maximum":8}},"required":["query","limit"],"additionalProperties":false}`
		case "context.update":
			schema = activeWorkToolSchema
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
			if item.Phase == "commentary" {
				continue
			}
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
		return out, invalidArgument("arguments are not valid Tool JSON", nil)
	}
	expected := map[string][]string{"workspace.diff": {"path", "offset", "limit"}, "workspace.read": {"path"}, "workspace.write": {"path", "content"}, "source.read": {"source", "offset", "limit"}, "context.search": {"query", "limit"}, "workspace.patch": {"files"}, "process.run": {"executable", "args"}, "tool.request": {"tool", "reason", "impact"}, "context.update": {"expected_state_revision", "decisions", "questions", "observed_state", "verification", "unverified", "remaining_work", "pending_input", "pins", "required_sources"}}
	keys, ok := expected[call.Name]
	if call.Name == "source.read" && len(fields) == 4 {
		keys = []string{"origin_run", "source", "offset", "limit"}
	}
	if call.Name == "workspace.read" && len(fields) > 1 {
		keys = []string{"path", "offset", "limit"}
	}
	if !ok {
		return out, unknownToolError(call.Name)
	}
	if len(fields) != len(keys) {
		return out, invalidArgument("argument fields do not match the Tool schema", fieldIssues(fields, keys))
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			return out, invalidArgument("argument fields do not match the Tool schema", fieldIssues(fields, keys))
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
		Query      string      `json:"query"`
		OriginRun  AgentRunID  `json:"origin_run"`
		Offset     int         `json:"offset"`
		Limit      int         `json:"limit"`
		Files      []PatchFile `json:"files"`
		Executable string      `json:"executable"`
		Args       []string    `json:"args"`
		ActiveWorkUpdate
	}
	if err := strictNativeJSON(call.Arguments, &args); err != nil {
		return out, invalidArgument("arguments are not valid Tool JSON", nil)
	}
	for name, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return out, invalidArgument("null is not a valid Tool argument", []ToolFieldIssue{{Name: name, Issue: "null"}})
		}
	}
	out.Path, out.Content, out.Source, out.Query, out.OriginRun, out.Offset, out.Limit = args.Path, []byte(args.Content), args.Source, args.Query, args.OriginRun, args.Offset, args.Limit
	out.Files, out.Executable, out.Args = args.Files, args.Executable, args.Args
	out.ActiveWork = args.ActiveWorkUpdate
	out.RequestedTool, out.Reason, out.Impact = args.Tool, args.Reason, args.Impact
	return out, validateNativeToolArguments(out, len(fields))
}

func validateNativeToolArguments(c ToolCall, fields int) error {
	switch c.Tool {
	case "context.update":
		return argumentError(validateActiveWorkUpdate(c.ActiveWork), "context.update requires a bounded revisioned delta", []ToolFieldIssue{{Name: "expected_state_revision", Issue: "invalid"}, {Name: "decisions", Issue: "invalid"}, {Name: "questions", Issue: "invalid"}, {Name: "required_sources", Issue: "invalid"}})
	case "tool.request":
		return argumentError(validateTemporaryRequest(c), "tool.request requires tool, reason and impact", []ToolFieldIssue{{Name: "tool", Issue: "invalid"}, {Name: "reason", Issue: "invalid"}, {Name: "impact", Issue: "invalid"}})
	case "workspace.patch":
		return argumentError(validatePatch(c.Files), "", []ToolFieldIssue{{Name: "files", Issue: "invalid"}})
	case "process.run":
		return argumentError(validateProcessRequest(processRequest{Call: c.ID, Invocation: c.Invocation, Executable: c.Executable, Args: c.Args}), "", []ToolFieldIssue{{Name: "executable", Issue: "invalid"}, {Name: "args", Issue: "invalid"}})
	case "workspace.diff":
		if invalidToolRange(c) {
			return invalidArgument("bounded diff range required", nil)
		}
		return nil
	case "source.read":
		return validateSourceReadArguments(c)
	case "context.search":
		if invalidContextSearchBounds(c) {
			return invalidArgument("context search requires a bounded query", []ToolFieldIssue{{Name: "query", Issue: "invalid"}, {Name: "limit", Issue: "invalid"}})
		}
		return nil
	}
	if c.Path == "" {
		return invalidArgument("path is required", []ToolFieldIssue{{Name: "path", Issue: "required"}})
	}
	if c.Tool == "workspace.read" && fields > 1 && invalidToolRange(c) {
		return invalidArgument("offset/limit is out of bounds", []ToolFieldIssue{{Name: "offset", Issue: "invalid"}, {Name: "limit", Issue: "invalid"}})
	}
	return nil
}

func invalidContextSearchBounds(c ToolCall) bool {
	return strings.TrimSpace(c.Query) == "" || len(c.Query) > MaxProjectSourceQueryBytes || c.Limit < 1 || c.Limit > MaxProjectSourceHits
}

func validateSourceReadArguments(c ToolCall) error {
	if c.Source == "" {
		return invalidArgument("source is required", []ToolFieldIssue{{Name: "source", Issue: "required"}})
	}
	if c.OriginRun != "" && !validKey(string(c.OriginRun)) {
		return invalidArgument("origin_run is invalid", []ToolFieldIssue{{Name: "origin_run", Issue: "invalid"}})
	}
	if invalidToolRange(c) {
		return invalidArgument("offset/limit is out of bounds", []ToolFieldIssue{{Name: "offset", Issue: "invalid"}, {Name: "limit", Issue: "invalid"}})
	}
	return nil
}

func invalidToolRange(c ToolCall) bool {
	return c.Offset < 0 || c.Limit < 1 || c.Limit > MaxToolOutputBytes
}

func argumentError(err error, message string, fields []ToolFieldIssue) error {
	if err == nil {
		return nil
	}
	if message == "" {
		message = err.Error()
	}
	return invalidArgument(message, fields)
}

func fieldIssues(fields map[string]json.RawMessage, keys []string) []ToolFieldIssue {
	expected := map[string]bool{}
	var out []ToolFieldIssue
	for _, key := range keys {
		expected[key] = true
		if _, ok := fields[key]; !ok {
			out = append(out, ToolFieldIssue{Name: key, Issue: "required"})
		}
	}
	for name := range fields {
		if !expected[name] {
			out = append(out, ToolFieldIssue{Name: name, Issue: "unexpected"})
		}
	}
	return out
}

func sameNativeDefinition(a, b InvocationToolDefinition) bool {
	x, err := canonicalJSONObject(a.Schema)
	if err != nil {
		return false
	}
	y, err := canonicalJSONObject(b.Schema)
	return err == nil && a.Name == b.Name && reflect.DeepEqual(x, y)
}
