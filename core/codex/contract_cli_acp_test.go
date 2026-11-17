package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCLIACP(t *testing.T) {
	for _, test := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"protocol", checkACPProtocol},
		{"noEffort", checkACPNoEffort},
		{"resume", checkACPResume},
		{"resumeFailures", checkACPResumeFailures},
		{"failures", checkACPFailures},
		{"models", checkACPModels},
	} {
		t.Run(test.name, test.check)
	}
}

const acpCatalog = `{"sessionId":"acp-session","configOptions":[{"id":"model","currentValue":"flash","options":[{"value":"flash","name":"Flash"},{"value":"oss","name":"OSS"}]}]}`
const acpThinking = `{"configOptions":[{"id":"model","currentValue":"flash"},{"id":"thought_level","options":[{"value":"low"},{"value":"high"}]}]}`
const acpTurnUsage = `{"inputTokens":5020,"outputTokens":30,"cachedReadTokens":4050,"cachedWriteTokens":7,"thoughtTokens":29,"totalTokens":9107}`

// The peer uses generic maps so the assertions also cover the literal wire keys.
func acpRead(p *cliPeer, method string) (map[string]any, error) {
	var line map[string]any
	if err := p.input.Decode(&line); err != nil {
		return nil, err
	}
	if line["jsonrpc"] != "2.0" || line["method"] != method || line["id"] == nil {
		return nil, fmt.Errorf("expected %s: %#v", method, line)
	}
	return line, nil
}

func acpReply(p *cliPeer, call map[string]any, body string, failed bool) error {
	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		return err
	}
	key := "result"
	if failed {
		key = "error"
	}
	return p.output.Encode(map[string]any{"jsonrpc": "2.0", "id": call["id"], key: value})
}

func acpNotify(p *cliPeer, update string) error {
	return p.send(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"acp-session","update":` + update + `}}`)
}

func acpChunk(p *cliPeer, text string) error {
	encoded, _ := json.Marshal(text)
	return acpNotify(p, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":`+string(encoded)+`}}`)
}

func acpHandshake(p *cliPeer, method string, replay bool) (map[string]any, error) {
	init, err := acpRead(p, "initialize")
	if err != nil {
		return nil, err
	}
	params, _ := init["params"].(map[string]any)
	if params["protocolVersion"] != float64(1) || !reflect.DeepEqual(params["clientCapabilities"], map[string]any{}) {
		return nil, fmt.Errorf("initialize params %#v", params)
	}
	if err := acpReply(p, init, `{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"promptCapabilities":{"image":true}},"_meta":{"antigravity":{"systemPrompt":{"append":true}}}}`, false); err != nil {
		return nil, err
	}
	call, err := acpRead(p, method)
	if err != nil {
		return nil, err
	}
	if replay {
		if err := acpNotify(p, `{"sessionUpdate":"tool_call","toolCallId":"old","name":"old_tool","rawInput":{}}`); err != nil {
			return nil, err
		}
		if err := acpNotify(p, `{"sessionUpdate":"tool_call_update","toolCallId":"old","status":"completed","rawOutput":{}}`); err != nil {
			return nil, err
		}
		if err := acpChunk(p, "replayed answer"); err != nil {
			return nil, err
		}
	}
	return call, nil
}

func acpConfigured(p *cliPeer, effort bool) (map[string]any, error) {
	call, err := acpRead(p, "session/set_config_option")
	if err != nil {
		return nil, err
	}
	params := call["params"].(map[string]any)
	if params["sessionId"] != "acp-session" || params["configId"] != "model" || params["value"] != "flash" {
		return nil, fmt.Errorf("model config %#v", params)
	}
	body := `{"configOptions":[]}`
	if effort {
		body = acpThinking
	}
	if err := acpReply(p, call, body, false); err != nil {
		return nil, err
	}
	if effort {
		call, err = acpRead(p, "session/set_config_option")
		if err != nil {
			return nil, err
		}
		params = call["params"].(map[string]any)
		if params["sessionId"] != "acp-session" || params["configId"] != "thought_level" || params["value"] != "high" {
			return nil, fmt.Errorf("effort config %#v", params)
		}
		if err := acpReply(p, call, acpThinking, false); err != nil {
			return nil, err
		}
	}
	return acpRead(p, "session/prompt")
}

func acpFinish(p *cliPeer, call map[string]any, text string) error {
	if err := acpChunk(p, text); err != nil {
		return err
	}
	return acpReply(p, call, `{"stopReason":"end_turn","usage":`+acpTurnUsage+`}`, false)
}

func acpRequest(t *testing.T) Request {
	req := cliRequest(t)
	req.Provider, req.Model = "agy", "flash"
	return req
}

func acpFixture(t *testing.T, scripts ...func(*cliPeer) error) *cliFixture {
	return &cliFixture{t: t, rawInput: true, scripts: scripts}
}

func checkACPProtocol(t *testing.T) {
	req := acpRequest(t)
	req.Items[0].Images = []Image{{Mime: "image/png", Data: []byte("picture")}}
	req.CLI.Paths = map[string]string{"{tmp}": "actual-tmp"}
	req.Tools = []ToolSpec{{Name: "submit", Parameters: json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"}}}`)}, {Name: "read_file"}}
	var events []StreamEvent
	req.CLI.Tool = func(event StreamEvent) error { events = append(events, event); return nil }
	req.Observer = func(StreamEvent) error { t.Error("HTTP observer called"); return nil }
	fixture := acpFixture(t, func(p *cliPeer) error {
		call, err := acpHandshake(p, "session/new", false)
		if err != nil {
			return err
		}
		if err := acpCheckSession(call, req, false); err != nil {
			return err
		}
		if err := acpReply(p, call, acpCatalog, false); err != nil {
			return err
		}
		prompt, err := acpConfigured(p, true)
		if err != nil {
			return err
		}
		params := prompt["params"].(map[string]any)
		blocks, _ := params["prompt"].([]any)
		wantImage := map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString([]byte("picture")), "mimeType": "image/png"}
		if params["sessionId"] != "acp-session" || len(blocks) != 2 || !reflect.DeepEqual(blocks[1], wantImage) {
			return fmt.Errorf("prompt %#v", params)
		}
		text := blocks[0].(map[string]any)
		if text["type"] != "text" || !strings.Contains(text["text"].(string), "first user text") {
			return fmt.Errorf("text block %#v", text)
		}
		return acpProtocolTurn(p, prompt)
	})
	response, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	cliAssertStopped(t, fixture)
	launch := fixture.launches[0]
	if launch.dir != req.CLI.Dir || !reflect.DeepEqual(launch.argv, []string{"agy", "acp", "--disable-telemetry"}) {
		t.Fatalf("launch %+v", launch)
	}
	checkACPResponse(t, response)
	checkACPEvents(t, events)
}

func checkACPResponse(t *testing.T, response Response) {
	t.Helper()
	checkCLICalls(t, response.Items)
	if response.Model != "flash" || response.Provider != "agy" || response.Effort != "high" || !response.Agent || response.Status != "completed" || !reflect.DeepEqual(response.Served, []string{"flash"}) {
		t.Fatalf("response %+v", response)
	}
	wantUsage := Usage{Input: 9077, CachedInput: 4050, Output: 30, Known: UsageKnown{Input: true, CachedInput: true, Output: true}}
	if !reflect.DeepEqual(response.Usage, wantUsage) {
		t.Fatalf("usage %+v", response.Usage)
	}
}

func checkACPEvents(t *testing.T, events []StreamEvent) {
	t.Helper()
	wants := []StreamEvent{
		{Op: "tool_call", CallID: "edit-1", Name: "write_file", Text: `{"Path":"a.txt"}`},
		{Op: "tool_result", CallID: "edit-1", Name: "write_file", Text: "newText"},
		{Op: "tool_call", CallID: "exec-1", Name: "run_command", Text: `{"Path":"a.txt"}`},
		{Op: "tool_result", CallID: "exec-1", Name: "run_command", Text: "output marker"},
	}
	if len(events) != len(wants) {
		t.Fatalf("events %+v", events)
	}
	for i, want := range wants {
		actual := events[i]
		if actual.Op != want.Op || actual.CallID != want.CallID || actual.Name != want.Name || !strings.Contains(actual.Text, want.Text) {
			t.Fatalf("event %+v want %+v", actual, want)
		}
	}
	if !strings.Contains(events[3].Text, "content marker") {
		t.Fatalf("content output missing %+v", events[3])
	}
}

func acpCheckSession(call map[string]any, req Request, resume bool) error {
	params := call["params"].(map[string]any)
	if params["cwd"] != req.CLI.Dir || !reflect.DeepEqual(params["mcpServers"], []any{}) {
		return fmt.Errorf("session params %#v", params)
	}
	if resume && params["sessionId"] != "acp-session" {
		return fmt.Errorf("load id %#v", params)
	}
	meta, _ := params["_meta"].(map[string]any)
	agy, _ := meta["antigravity"].(map[string]any)
	system, _ := agy["systemPrompt"].(map[string]any)
	text, _ := system["append"].(string)
	for _, want := range []string{req.Instructions, "calls"} {
		if !strings.Contains(text, want) {
			return fmt.Errorf("system append missing %s: %s", want, text)
		}
	}
	if len(req.Tools) > 0 {
		if !strings.Contains(text, `"Name":"submit"`) || !strings.Contains(text, `"summary"`) || !strings.Contains(text, "actual-tmp") || strings.Contains(text, `"Name":"read_file"`) {
			return fmt.Errorf("tool schema/paths %s", text)
		}
	}
	return nil
}

func acpProtocolTurn(p *cliPeer, prompt map[string]any) error {
	if err := acpChunk(p, "discard this preliminary answer"); err != nil {
		return err
	}
	for _, tool := range []struct{ id, name, kind string }{{"edit-1", "write_file", "edit"}, {"exec-1", "run_command", "execute"}} {
		if err := acpNotify(p, fmt.Sprintf(`{"sessionUpdate":"tool_call","toolCallId":%q,"name":%q,"kind":%q,"rawInput":{"Path":"a.txt"},"status":"in_progress"}`, tool.id, tool.name, tool.kind)); err != nil {
			return err
		}
		if err := p.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":"permission","method":"session/request_permission","params":{"toolCall":{"kind":%q},"options":[{"optionId":"no","kind":"reject_once"},{"optionId":"yes","kind":"allow_once"}]}}`, tool.kind)); err != nil {
			return err
		}
		var reply any
		if err := p.input.Decode(&reply); err != nil {
			return err
		}
		var want any
		json.Unmarshal([]byte(`{"jsonrpc":"2.0","id":"permission","result":{"outcome":{"outcome":"selected","optionId":"yes"}}}`), &want)
		if !reflect.DeepEqual(reply, want) {
			return fmt.Errorf("permission %#v", reply)
		}
		if err := acpNotify(p, fmt.Sprintf(`{"sessionUpdate":"tool_call_update","toolCallId":%q,"status":"in_progress"}`, tool.id)); err != nil {
			return err
		}
		output := `"rawOutput":{},"content":[{"type":"diff","newText":"hi"}]`
		if tool.kind == "execute" {
			output = `"rawOutput":{"output":"output marker"},"content":[{"type":"content","content":{"type":"text","text":"content marker"}}]`
		}
		if err := acpNotify(p, fmt.Sprintf(`{"sessionUpdate":"tool_call_update","toolCallId":%q,"status":"completed",%s}`, tool.id, output)); err != nil {
			return err
		}
	}
	if err := p.send(`{"jsonrpc":"2.0","id":99,"method":"fs/read_text_file","params":{"path":"anywhere"}}`); err != nil {
		return err
	}
	var reply map[string]any
	if err := p.input.Decode(&reply); err != nil {
		return err
	}
	rpc, _ := reply["error"].(map[string]any)
	if reply["id"] != float64(99) || rpc["code"] != float64(-32601) {
		return fmt.Errorf("unknown method %#v", reply)
	}
	if err := acpChunk(p, "```json\n{\"calls\":["); err != nil {
		return err
	}
	return acpFinish(p, prompt, `{"name":"record_decision","arguments":{"choice":"yes"}},{"name":"submit","arguments":{"summary":"done"}}]}`+"\n```")
}

func acpSimple(method string, effort bool, text string, capture func(map[string]any) error) func(*cliPeer) error {
	return func(p *cliPeer) error {
		call, err := acpHandshake(p, method, method == "session/load")
		if err != nil {
			return err
		}
		if err := acpReply(p, call, acpCatalog, false); err != nil {
			return err
		}
		prompt, err := acpConfigured(p, effort)
		if err != nil {
			return err
		}
		if capture != nil {
			if err := capture(prompt); err != nil {
				return err
			}
		}
		return acpFinish(p, prompt, text)
	}
}

func checkACPNoEffort(t *testing.T) {
	fixture := acpFixture(t, acpSimple("session/new", false, "plain answer", nil))
	resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(context.Background(), acpRequest(t))
	if err != nil || len(resp.Items) != 1 || resp.Items[0].Text != "plain answer" {
		t.Fatalf("response %+v error %v", resp, err)
	}
	cliAssertStopped(t, fixture)
}

func checkACPResume(t *testing.T) {
	req := acpRequest(t)
	fixture := acpFixture(t, acpSimple("session/new", true, "first answer", nil), func(p *cliPeer) error {
		call, err := acpHandshake(p, "session/load", true)
		if err != nil {
			return err
		}
		if err := acpCheckSession(call, req, true); err != nil {
			return err
		}
		if err := acpReply(p, call, acpCatalog, false); err != nil {
			return err
		}
		prompt, err := acpConfigured(p, true)
		if err != nil {
			return err
		}
		data, _ := json.Marshal(prompt["params"])
		if !strings.Contains(string(data), "next text") || strings.Contains(string(data), "first user text") {
			return fmt.Errorf("delta %s", data)
		}
		return acpFinish(p, prompt, "next answer")
	}, acpSimple("session/new", true, "compacted answer", nil))
	client := &CLIClient{Provider: "agy", StartAgent: fixture.start}
	first, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Items = append(req.Items, first.Items...)
	req.Items = append(req.Items, Item{Kind: "message", Role: "user", Text: "next text"})
	var events []StreamEvent
	req.CLI.Tool = func(event StreamEvent) error { events = append(events, event); return nil }
	second, err := client.Complete(context.Background(), req)
	if err != nil || len(events) != 0 || second.Items[0].Text != "next answer" || second.Usage.Input != first.Usage.Input {
		t.Fatalf("response %+v events %+v err %v", second, events, err)
	}
	req.Items[0].Text = "checkpoint"
	if _, err := client.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	cliAssertStopped(t, fixture)
}

func checkACPResumeFailures(t *testing.T) {
	for _, mode := range []string{"load", "initialize", "loadEOF", "prompt", "promptEOF", "promptMissingStop"} {
		t.Run(mode, func(t *testing.T) { checkACPResumeFailure(t, mode) })
	}
}

func checkACPResumeFailure(t *testing.T, mode string) {
	fixture := acpFixture(t, acpSimple("session/new", false, "first", nil), func(p *cliPeer) error {
		if mode == "initialize" {
			call, err := acpRead(p, "initialize")
			if err != nil {
				return err
			}
			return acpReply(p, call, `{"code":-32000,"message":"init failed"}`, true)
		}
		call, err := acpHandshake(p, "session/load", true)
		if err != nil {
			return err
		}
		if mode == "load" {
			return acpReply(p, call, `{"code":-32000,"message":"session missing"}`, true)
		}
		if mode == "loadEOF" {
			return nil
		}
		if err := acpReply(p, call, acpCatalog, false); err != nil {
			return err
		}
		prompt, err := acpConfigured(p, false)
		if err != nil {
			return err
		}
		// These context-size notifications are not billable turn usage.
		if err := acpNotify(p, `{"sessionUpdate":"usage_update","used":9100,"size":1048576}`); err != nil {
			return err
		}
		if mode == "promptEOF" {
			return nil
		}
		if mode == "promptMissingStop" {
			return acpReply(p, prompt, `{"usage":`+acpTurnUsage+`}`, false)
		}
		return acpReply(p, prompt, `{"code":-32000,"message":"prompt failed"}`, true)
	}, acpSimple("session/new", false, "fresh", func(prompt map[string]any) error {
		data, _ := json.Marshal(prompt)
		if !strings.Contains(string(data), "first user text") {
			return fmt.Errorf("retry missing full history %s", data)
		}
		return nil
	}))
	client := &CLIClient{Provider: "agy", StartAgent: fixture.start}
	req := acpRequest(t)
	first, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Items = append(req.Items, first.Items...)
	req.Items = append(req.Items, Item{Kind: "message", Role: "user", Text: "second"})
	resp, err := client.Complete(context.Background(), req)
	if mode == "load" {
		if err != nil || len(fixture.launches) != 3 {
			t.Fatalf("retry %+v %v starts %d", resp, err, len(fixture.launches))
		}
	} else {
		if !errors.Is(err, ErrProviderUnavailable) || len(fixture.launches) != 2 || resp.Status != "failed" {
			t.Fatalf("failure %+v %v starts %d", resp, err, len(fixture.launches))
		}
		wantUsage := Usage{}
		if mode == "promptMissingStop" {
			wantUsage = Usage{Input: 9077, CachedInput: 4050, Output: 30, Known: UsageKnown{Input: true, CachedInput: true, Output: true}}
		}
		if !reflect.DeepEqual(resp.Usage, wantUsage) {
			t.Fatalf("failed turn usage %+v want %+v", resp.Usage, wantUsage)
		}
		if _, err := client.Complete(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	cliAssertStopped(t, fixture)
}

func checkACPFailures(t *testing.T) {
	for _, mode := range []string{"model", "effort", "rpc", "eof", "malformed", "idle", "cancel", "observer", "start", "badUsage"} {
		t.Run(mode, func(t *testing.T) { checkACPFailure(t, mode) })
	}
}

func checkACPFailure(t *testing.T, mode string) {
	ctx, cancel := authTestContext(t)
	defer cancel()
	fixture := acpFixture(t, func(p *cliPeer) error {
		call, err := acpHandshake(p, "session/new", false)
		if err != nil {
			return err
		}
		if mode == "rpc" {
			return acpReply(p, call, `{"code":-32602,"message":"session failed"}`, true)
		}
		if mode == "eof" {
			return nil
		}
		if mode == "malformed" {
			_, err := io.WriteString(p.rawOutput, "broken\n")
			return err
		}
		if mode == "idle" {
			<-p.stopping
			return nil
		}
		if mode == "cancel" {
			cancel()
			<-p.stopping
			return nil
		}
		if err := acpReply(p, call, acpCatalog, false); err != nil {
			return err
		}
		if mode == "model" || mode == "effort" {
			return acpRejectConfig(p, mode)
		}
		prompt, err := acpConfigured(p, false)
		if err != nil {
			return err
		}
		if mode == "observer" {
			return acpNotify(p, `{"sessionUpdate":"tool_call","toolCallId":"id","name":"read_file","rawInput":{}}`)
		}
		return acpReply(p, prompt, `{"stopReason":"end_turn","usage":{"inputTokens":"invalid"}}`, false)
	})
	fixture.diagnostic = &CLIStopError{Stderr: "stderr-end-marker"}
	req := acpRequest(t)
	if mode == "idle" {
		req.CLI.IdleTimeout = 20 * time.Millisecond
	}
	if mode == "observer" {
		req.CLI.Tool = func(StreamEvent) error { return errors.New("sink failed") }
	}
	client := &CLIClient{Provider: "agy", StartAgent: fixture.start}
	if mode == "start" {
		client.StartAgent = func(context.Context, string, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
			return nil, nil, nil, errors.New("binary missing")
		}
	}
	resp, err := client.Complete(ctx, req)
	cliAssertStopped(t, fixture)
	if err == nil || resp.Status != "failed" {
		t.Fatalf("response %+v err %v", resp, err)
	}
	checkACPFailureKind(t, mode, err)
}

func acpRejectConfig(p *cliPeer, mode string) error {
	call, err := acpRead(p, "session/set_config_option")
	if err != nil {
		return err
	}
	if mode == "effort" {
		if err := acpReply(p, call, acpThinking, false); err != nil {
			return err
		}
		call, err = acpRead(p, "session/set_config_option")
		if err != nil {
			return err
		}
	}
	params := call["params"].(map[string]any)
	key := "model"
	if mode == "effort" {
		key = "thought_level"
	}
	if params["configId"] != key {
		return fmt.Errorf("wrong rejected config %#v", params)
	}
	return acpReply(p, call, `{"code":-32602,"message":"unsupported selection"}`, true)
}

func checkACPFailureKind(t *testing.T, mode string, err error) {
	t.Helper()
	var unsupported *ErrModelUnsupported
	var observer *ErrStreamObserver
	switch mode {
	case "cancel":
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case "observer":
		if !errors.As(err, &observer) || errors.Is(err, ErrProviderUnavailable) {
			t.Fatal(err)
		}
	case "model", "effort":
		if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), "correct model/effort") {
			t.Fatal(err)
		}
	default:
		if !errors.Is(err, ErrProviderUnavailable) || errors.As(err, &unsupported) || !strings.Contains(err.Error(), "install agy") || !strings.Contains(err.Error(), "log in") {
			t.Fatal(err)
		}
		if mode != "start" && !strings.Contains(err.Error(), "stderr-end-marker") {
			t.Fatal(err)
		}
	}
}

func checkACPModels(t *testing.T) {
	fixture := acpFixture(t, func(p *cliPeer) error {
		call, err := acpHandshake(p, "session/new", false)
		if err != nil {
			return err
		}
		if err := acpReply(p, call, acpCatalog, false); err != nil {
			return err
		}
		for _, model := range []string{"flash", "oss"} {
			call, err := acpRead(p, "session/set_config_option")
			if err != nil {
				return err
			}
			params := call["params"].(map[string]any)
			if params["sessionId"] != "acp-session" || params["configId"] != "model" || params["value"] != model {
				return fmt.Errorf("catalog config %#v", params)
			}
			body := acpThinking
			if model == "oss" {
				body = `{"configOptions":[{"id":"model","currentValue":"oss"}]}`
			}
			if err := acpReply(p, call, body, false); err != nil {
				return err
			}
		}
		// Keep stdout open: only client stop, never a prompt, may finish this process.
		var extra any
		err = p.input.Decode(&extra)
		if err == nil {
			return fmt.Errorf("unexpected model-list command %#v", extra)
		}
		return err
	})
	models, err := CLIModels(context.Background(), "agy", fixture.start)
	want := map[string]ModelCapabilities{"flash": {ReasoningEfforts: []string{"low", "high"}}, "oss": {ReasoningEfforts: []string{}}}
	if err != nil || !reflect.DeepEqual(models, want) || len(fixture.launches) != 1 {
		t.Fatalf("models %+v err %v", models, err)
	}
	cliAssertStopped(t, fixture)
	if _, err := os.Stat(fixture.launches[0].dir); !os.IsNotExist(err) {
		t.Fatalf("catalog workspace remains: %v", err)
	}
}
