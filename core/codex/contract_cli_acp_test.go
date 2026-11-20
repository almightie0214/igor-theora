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
	"unicode/utf8"
)

func TestCLIACP(t *testing.T) {
	for _, test := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"protocol", checkACPProtocol},
		{"lastAnswer", checkACPLastAnswer},
		{"noEffort", checkACPNoEffort},
		{"unsplitLimit", checkACPUnsplitLimit},
		{"split", checkACPSplit},
		{"splitLongLine", checkACPSplitLongLine},
		{"splitMissingReject", checkACPSplitMissingReject},
		{"splitResume", checkACPSplitResume},
		{"resume", checkACPResume},
		{"resumeFailures", checkACPResumeFailures},
		{"failures", checkACPFailures}, {"quota", checkACPQuota},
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
	return acpPartAnswer(text, acpTurnUsage)(p, call)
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
	if err := cliBackgroundGuidance(text); err != nil {
		return err
	}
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
		if err := acpPermission(p, tool.kind, "yes"); err != nil {
			return err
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

func acpPermission(p *cliPeer, kind, wantID string) error {
	options := `{"optionId":"yes","kind":"allow_once"}`
	if wantID != "" {
		options = `{"optionId":"no","kind":"reject_once"},` + options
	}
	if err := p.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":"permission","method":"session/request_permission","params":{"toolCall":{"kind":%q},"options":[%s]}}`, kind, options)); err != nil {
		return err
	}
	var reply any
	if err := p.input.Decode(&reply); err != nil {
		return err
	}
	if wantID == "" {
		return fmt.Errorf("unexpected reply without reject option: %#v", reply)
	}
	var want any
	json.Unmarshal([]byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":"permission","result":{"outcome":{"outcome":"selected","optionId":%q}}}`, wantID)), &want)
	if !reflect.DeepEqual(reply, want) {
		return fmt.Errorf("permission %#v", reply)
	}
	return nil
}

func acpStartPrompt(p *cliPeer, method string, effort bool) (map[string]any, error) {
	call, err := acpHandshake(p, method, method == "session/load")
	if err != nil {
		return nil, err
	}
	body := acpCatalog
	if method == "session/load" {
		if params := call["params"].(map[string]any); params["sessionId"] != "acp-session" {
			return nil, fmt.Errorf("load id %#v", params)
		}
		body = `{}`
	}
	if err := acpReply(p, call, body, false); err != nil {
		return nil, err
	}
	return acpConfigured(p, effort)
}

func acpSimple(method string, effort bool, text string, capture func(map[string]any) error) func(*cliPeer) error {
	return func(p *cliPeer) error {
		prompt, err := acpStartPrompt(p, method, effort)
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

func checkACPLastAnswer(t *testing.T) {
	first := `{"calls":[{"name":"record_decision","arguments":{"choice":"yes"}}]}`
	args := "{\"summary\":\"done with ``` and }{\"}"
	last := `{"calls":[{"name":"submit","arguments":` + args + `}]}`
	fencedFirst, fencedLast := "```\n"+first+"\n```", "```json\r\n"+last+"\r\n```"
	for _, tc := range []struct {
		name, a, b, message string
		call                bool
	}{
		{"duplicate", last, last, last, true},
		{"different", first, last, last, true},
		{"fenced", fencedFirst, fencedLast, last, true},
		{"mixed", "[null, true]\t", fencedLast, last, true},
		{"prose prefix", "Waiting for results.\n", last, "Waiting for results.\n" + last, false},
		{"inline code before fenced calls", "```go test``` 결과를 기다린다.", fencedLast, "```go test``` 결과를 기다린다." + fencedLast, false},
		{"prose suffix", first, "\nWaiting for results.", first + "\nWaiting for results.", false},
		{"bad fenced part", "```json\nWaiting for results.\n```\n", fencedLast, "```json\nWaiting for results.\n```\n" + fencedLast, false},
		{"indented closer between answers", "```\n기다린다\n  ```", fencedLast, "```\n기다린다\n  ```" + fencedLast, false},
		{"multiple values in one fence", "```\n" + first + last + "\n```\n", fencedLast, "```\n" + first + last + "\n```\n" + fencedLast, false},
		{"no calls in last", first, `{"summary":"done"}`, `{"summary":"done"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := acpFixture(t, func(p *cliPeer) error {
				prompt, err := acpStartPrompt(p, "session/new", false)
				if err != nil {
					return err
				}
				if err := acpChunk(p, tc.a); err != nil {
					return err
				}
				return acpFinish(p, prompt, tc.b)
			})
			resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(t.Context(), acpRequest(t))
			cliAssertStopped(t, fixture)
			if !tc.call {
				checkACPAnswer(t, resp, err, tc.message)
				return
			}
			if err != nil || len(resp.Items) != 2 {
				t.Fatalf("response %+v error %v", resp, err)
			}
			item := resp.Items[1]
			if item.Kind != "function_call" || item.Name != "submit" || item.CallID == "" || item.Arguments != args {
				t.Fatalf("call %+v", item)
			}
			resp.Items = resp.Items[:1]
			checkACPAnswer(t, resp, nil, tc.message)
		})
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

const acpWireLimit = 192_000

func checkACPUnsplitLimit(t *testing.T) {
	for _, size := range []int{acpWireLimit - 1, acpWireLimit} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			req := acpRequest(t)
			req.Items[0].Text = ""
			framing, _ := cliMessage(req.Items)
			req.Items[0].Text = strings.Repeat("x", size-len(framing))
			req.Items[0].Images = []Image{{Mime: "image/png", Data: []byte("picture")}}
			var calls []map[string]any
			fixture := acpFixture(t, acpCaptureTurn("session/new", &calls, acpPartAnswer("answer", acpTurnUsage)))
			resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(context.Background(), req)
			checkACPAnswer(t, resp, err, "answer")
			checkACPParts(t, calls, req.Items, 1)
			cliAssertStopped(t, fixture)
		})
	}
}

func checkACPSplit(t *testing.T) {
	req := acpRequest(t)
	line := strings.Repeat("x", 60_000) + "\n"
	req.Items[0].Text = strings.Repeat(line, 7) + "last line"
	req.Items[0].Images = []Image{{Mime: "image/png", Data: []byte("picture")}}
	var events []StreamEvent
	req.CLI.Tool = func(e StreamEvent) error { events = append(events, e); return nil }
	var calls []map[string]any
	fixture := acpFixture(t, acpCaptureTurn("session/new", &calls, acpSplitFirst,
		acpPartWithPermission("no", "second ok", `{"inputTokens":2,"cachedReadTokens":3,"cachedWriteTokens":5,"outputTokens":7}`),
		acpPartWithPermission("yes", "final answer", acpTurnUsage)))
	resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(context.Background(), req)
	checkACPAnswer(t, resp, err, "final answer")
	want := Usage{Input: 18_164, CachedInput: 8_103, Output: 67, Known: UsageKnown{Input: true, CachedInput: true, Output: true}}
	if resp.Usage != want {
		t.Fatalf("usage %+v want %+v", resp.Usage, want)
	}
	parts := checkACPParts(t, calls, req.Items, 3)
	if !strings.HasSuffix(parts[0], "\n") || parts[1] != strings.Repeat(line, 3) || parts[2] != line+"last line\n" {
		t.Fatal("did not split at the last available line breaks")
	}
	if want := []StreamEvent{{Op: "tool_call", CallID: "early", Name: "write_file", Text: `{}`}}; !reflect.DeepEqual(events, want) {
		t.Fatalf("events %+v want %+v", events, want)
	}
	cliAssertStopped(t, fixture)
}

func acpSplitFirst(p *cliPeer, call map[string]any) error {
	if err := acpNotify(p, `{"sessionUpdate":"tool_call","toolCallId":"early","name":"write_file","rawInput":{}}`); err != nil {
		return err
	}
	if err := acpPermission(p, "edit", "no"); err != nil {
		return err
	}
	return acpFinish(p, call, `{"calls":[{"name":"submit","arguments":{}}]}`)
}

func checkACPSplitLongLine(t *testing.T) {
	req := acpRequest(t)
	// Enough for a two-digit part count, with no line breaks in the item.
	req.Items[0].Text = strings.Repeat("🙂", 430_000)
	var calls []map[string]any
	ack := acpPartAnswer("ok", acpTurnUsage)
	partial := acpPartAnswer("ok", `{"inputTokens":4,"cachedReadTokens":2}`)
	answer := acpPartAnswer("answer", acpTurnUsage)
	fixture := acpFixture(t, acpCaptureTurn("session/new", &calls, ack, partial, ack, ack, ack, ack, ack, ack, ack, answer))
	resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(context.Background(), req)
	checkACPAnswer(t, resp, err, "answer")
	want := Usage{Input: 81_699, CachedInput: 36_452, Output: 270, Known: UsageKnown{CachedInput: true}}
	if resp.Usage != want {
		t.Fatalf("usage %+v want %+v", resp.Usage, want)
	}
	parts := checkACPParts(t, calls, req.Items, 10)
	if strings.Contains(parts[1], "\n") || !utf8.ValidString(parts[1]) {
		t.Fatal("did not split the long line at a UTF-8 boundary")
	}
	cliAssertStopped(t, fixture)
}

func checkACPSplitMissingReject(t *testing.T) {
	req := acpRequest(t)
	req.Items[0].Text = strings.Repeat("x", acpWireLimit)
	var calls []map[string]any
	fixture := acpFixture(t, acpCaptureTurn("session/new", &calls, func(p *cliPeer, _ map[string]any) error {
		return acpPermission(p, "execute", "")
	}))
	resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(context.Background(), req)
	if !errors.Is(err, ErrProviderUnavailable) || !strings.Contains(err.Error(), "reject_once") || resp.Status != "failed" || len(resp.Items) != 0 || len(calls) != 1 {
		t.Fatalf("response %+v error %v prompts %d", resp, err, len(calls))
	}
	cliAssertStopped(t, fixture)
}

func checkACPSplitResume(t *testing.T) {
	req := acpRequest(t)
	delta := []Item{{Kind: "function_call_output", CallID: "c1", Name: "tool", Output: strings.Repeat(strings.Repeat("x", 90_000)+"\n", 5)}}
	var loaded, failed, fresh []map[string]any
	ack := acpPartAnswer("ok", acpTurnUsage)
	answer := acpPartAnswer("answer", acpTurnUsage)
	fixture := acpFixture(t, acpSimple("session/new", false, "first answer", nil),
		acpCaptureTurn("session/load", &loaded, ack, ack, answer),
		acpCaptureTurn("session/load", &failed, ack, func(p *cliPeer, call map[string]any) error {
			if err := acpChunk(p, "not a final answer"); err != nil {
				return err
			}
			return acpReply(p, call, `{"usage":`+acpTurnUsage+`}`, false)
		}),
		acpCaptureTurn("session/new", &fresh, ack, ack, ack, ack, answer))
	client := &CLIClient{Provider: "agy", StartAgent: fixture.start}
	first, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Items = append(append(req.Items, first.Items...), delta...)
	loadedResp, err := client.Complete(context.Background(), req)
	checkACPAnswer(t, loadedResp, err, "answer")
	checkACPParts(t, loaded, delta, 3)
	req.Items = append(append(req.Items, loadedResp.Items...), delta...)
	resp, err := client.Complete(context.Background(), req)
	want := Usage{Input: 18_154, CachedInput: 8_100, Output: 60, Known: UsageKnown{Input: true, CachedInput: true, Output: true}}
	if !errors.Is(err, ErrProviderUnavailable) || !strings.Contains(err.Error(), "stopReason") || resp.Status != "failed" || len(resp.Items) != 0 || resp.Usage != want || len(fixture.launches) != 3 {
		t.Fatalf("failed response %+v error %v starts %d", resp, err, len(fixture.launches))
	}
	if len(failed) != 2 || !reflect.DeepEqual(failed[0]["params"], loaded[0]["params"]) || !reflect.DeepEqual(failed[1]["params"], loaded[1]["params"]) {
		t.Fatal("failed turn did not send the first two delta parts")
	}
	resp, err = client.Complete(context.Background(), req)
	checkACPAnswer(t, resp, err, "answer")
	checkACPParts(t, fresh, req.Items, 5)
	cliAssertStopped(t, fixture)
}

func checkACPAnswer(t *testing.T, resp Response, err error, text string) {
	t.Helper()
	want := []Item{{Kind: "message", Role: "assistant", Text: text}}
	if err != nil || resp.Status != "completed" || !reflect.DeepEqual(resp.Items, want) {
		t.Fatalf("response %+v error %v", resp, err)
	}
}

func acpPartWithPermission(wantID, text, usage string) func(*cliPeer, map[string]any) error {
	return func(p *cliPeer, call map[string]any) error {
		if err := acpPermission(p, "execute", wantID); err != nil {
			return err
		}
		return acpPartAnswer(text, usage)(p, call)
	}
}

func acpPartAnswer(text, usage string) func(*cliPeer, map[string]any) error {
	return func(p *cliPeer, call map[string]any) error {
		if err := acpChunk(p, text); err != nil {
			return err
		}
		return acpReply(p, call, `{"stopReason":"end_turn","usage":`+usage+`}`, false)
	}
}

func acpCaptureTurn(method string, calls *[]map[string]any, steps ...func(*cliPeer, map[string]any) error) func(*cliPeer) error {
	return func(p *cliPeer) error {
		call, err := acpStartPrompt(p, method, false)
		for i, step := range steps {
			if i > 0 {
				call, err = acpRead(p, "session/prompt")
			}
			if err != nil {
				return err
			}
			*calls = append(*calls, call)
			if err := step(p, call); err != nil {
				return err
			}
		}
		var extra map[string]any
		if err := p.input.Decode(&extra); err != nil {
			return err
		}
		return fmt.Errorf("unexpected call after last reply: %v", extra["method"])
	}
}

func checkACPParts(t *testing.T, calls []map[string]any, items []Item, total int) []string {
	t.Helper()
	if len(calls) != total {
		t.Fatalf("got %d prompts, want %d", len(calls), total)
	}
	wantText, images := cliMessage(items)
	var parts []string
	for i, call := range calls {
		params := call["params"].(map[string]any)
		blocks := params["prompt"].([]any)
		wantBlocks := 1
		if i == total-1 {
			wantBlocks += len(images)
		}
		if params["sessionId"] != "acp-session" || len(blocks) != wantBlocks {
			t.Fatalf("prompt %d: session %v, %d blocks, want %d", i+1, params["sessionId"], len(blocks), wantBlocks)
		}
		text := blocks[0].(map[string]any)["text"].(string)
		if len(text) > acpWireLimit || !reflect.DeepEqual(blocks[0], map[string]any{"type": "text", "text": text}) {
			t.Fatalf("prompt %d: invalid text block (%d bytes)", i+1, len(text))
		}
		if total > 1 {
			header, body, ok := strings.Cut(text, "\n")
			if !ok {
				t.Fatalf("prompt %d: missing part header", i+1)
			}
			checkACPPartHeader(t, header, i+1, total)
			text = body
		}
		parts = append(parts, text)
		for j, block := range blocks[1:] {
			image := images[j]
			want := map[string]any{"type": "image", "mimeType": image.Mime, "data": base64.StdEncoding.EncodeToString(image.Data)}
			if !reflect.DeepEqual(block, want) {
				t.Fatalf("prompt %d: image %#v want %#v", i+1, block, want)
			}
		}
	}
	if got := strings.Join(parts, ""); got != wantText {
		t.Fatalf("prompt bodies differ from cliMessage (got %d bytes, want %d)", len(got), len(wantText))
	}
	return parts
}

func checkACPPartHeader(t *testing.T, header string, part, total int) {
	t.Helper()
	if !strings.Contains(header, fmt.Sprintf("%d/%d", part, total)) {
		t.Fatalf("prompt %d/%d: missing part number in %q", part, total, header)
	}
	instruction := strings.ToLower(header)
	wait := strings.Contains(instruction, "do not act yet")
	ackOnly := strings.Contains(instruction, "reply only with ok")
	ended := strings.Contains(instruction, "end of message")
	more := part < total
	if wait != more || ackOnly != more || ended == more {
		t.Fatalf("prompt %d/%d: wrong action timing in wire header %q", part, total, header)
	}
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
