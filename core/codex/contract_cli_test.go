package codex

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCLITurn(t *testing.T) {
	for _, test := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"protocol", checkCLIProtocol},
		{"answer", checkCLIAnswer},
		{"resume", checkCLIResume},
		{"resumeFailures", checkCLIResumeFailures},
		{"failures", checkCLIFailures},
		{"temporaryResources", checkCLITemporaryResources},
		{"refreshAndModels", checkCLIRefreshAndModels},
		{"observerFailure", checkCLIObserverFailure},
		{"usageKnown", checkCLIUsageKnown},
		{"observedUsage", checkCLIObservedUsage},
		{"childEnvironment", checkCLIChildEnvironment},
		{"processCleanup", checkCLIProcessCleanup},
	} {
		t.Run(test.name, test.check)
	}
}

type cliPeer struct {
	input     *json.Decoder
	output    *json.Encoder
	rawOutput io.Writer
	stopping  <-chan struct{}
	user      map[string]any
}

type cliLaunch struct {
	dir                string
	argv               []string
	promptPath, prompt string
	user               map[string]any
	stopped            bool
	entries            int
}

type cliFixture struct {
	t           *testing.T
	scripts     []func(*cliPeer) error
	launches    []*cliLaunch
	diagnostic  error
	beforeInput map[int]bool
	rawInput    bool
}

func (f *cliFixture) start(ctx context.Context, dir string, argv, env []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	index := len(f.launches)
	if index >= len(f.scripts) {
		return nil, nil, nil, fmt.Errorf("unexpected process %d", index)
	}
	launch := &cliLaunch{dir: dir, argv: slices.Clone(argv), promptPath: cliArg(argv, "--append-system-prompt-file")}
	if launch.promptPath != "" {
		prompt, err := os.ReadFile(launch.promptPath)
		if err != nil {
			return nil, nil, nil, err
		}
		launch.prompt = string(prompt)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	launch.entries = len(entries)
	f.launches = append(f.launches, launch)
	serverInput, clientInput := io.Pipe()
	clientOutput, serverOutput := io.Pipe()
	stopping, done := make(chan struct{}), make(chan error, 1)
	go func() {
		if f.beforeInput[index] {
			serverInput.Close()
			serverOutput.Close()
			done <- nil
			return
		}
		peer := &cliPeer{input: json.NewDecoder(bufio.NewReader(serverInput)), output: json.NewEncoder(serverOutput), rawOutput: serverOutput, stopping: stopping}
		var err error
		if !f.rawInput {
			err = peer.input.Decode(&peer.user)
		}
		if err == nil {
			launch.user = peer.user
			err = f.scripts[index](peer)
		}
		serverOutput.Close()
		done <- err
	}()
	var once sync.Once
	stop := func() error {
		once.Do(func() {
			close(stopping)
			clientInput.Close()
			clientOutput.Close()
			serverInput.Close()
			serverOutput.Close()
			if err := <-done; err != nil && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, io.EOF) {
				f.t.Errorf("fake CLI: %v", err)
			}
			launch.stopped = true
		})
		return f.diagnostic
	}
	return clientInput, clientOutput, stop, nil
}

func cliArg(argv []string, flag string) string {
	index := slices.Index(argv, flag)
	if index < 0 || index+1 >= len(argv) {
		return ""
	}
	return argv[index+1]
}

func cliRequest(t *testing.T) Request {
	t.Helper()
	return Request{Provider: "claudecode", Model: "haiku", Effort: "high", RunID: "run-1", CacheKey: "cache-1",
		Instructions: "Contract for this role", CLI: &CLIContext{Dir: t.TempDir(), IdleTimeout: time.Second},
		Items: []Item{{Kind: "message", Role: "user", Text: "first user text"}}}
}

func cliSuccess(text string) func(*cliPeer) error {
	return func(peer *cliPeer) error {
		return peer.send(cliInit, cliResult(text, false))
	}
}

func (p *cliPeer) send(lines ...string) error {
	for _, line := range lines {
		var value any
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			return err
		}
		if err := p.output.Encode(value); err != nil {
			return err
		}
	}
	return nil
}

const cliInit = `{"type":"system","subtype":"init","session_id":"session-1","model":"claude-haiku-4-5-20251001"}`
const cliTurnUsage = `"usage":{"input_tokens":10,"cache_read_input_tokens":32913,"cache_creation_input_tokens":140,"output_tokens":57,"cache_creation":{"ephemeral_5m_input_tokens":20,"ephemeral_1h_input_tokens":120}}`

func cliResult(text string, failed bool) string {
	encoded, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"result","subtype":"success","session_id":"session-1","is_error":%t,"result":%s,%s,"modelUsage":{"actual":{"inputTokens":20,"outputTokens":147,"cacheReadInputTokens":61675}}}`, failed, encoded, cliTurnUsage)
}

func cliUserText(launch *cliLaunch) string {
	message, _ := launch.user["message"].(map[string]any)
	content, _ := json.Marshal(message["content"])
	return string(content)
}

func cliAssertStopped(t *testing.T, fixture *cliFixture) {
	t.Helper()
	for _, launch := range fixture.launches {
		if !launch.stopped {
			t.Fatal("Complete returned before process stopped")
		}
		if _, err := os.Stat(launch.promptPath); launch.promptPath != "" && !os.IsNotExist(err) {
			t.Fatalf("system prompt not removed: %s: %v", launch.promptPath, err)
		}
	}
}

func checkCLIProtocol(t *testing.T) {
	fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{cliProtocolPeer}}
	client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	req := cliRequest(t)
	req.CLI.Paths = map[string]string{"{tmp}": "actual-tmp-path", "{assets}": "actual-assets-path", "{tools}": "actual-tools-path"}
	req.Items = append(req.Items, Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","secret":"hidden-thought"}`)})
	req.Items[0].Images = []Image{{Mime: "image/png", Data: []byte("picture")}}
	for _, name := range []string{"read_file", "list_dir", "search", "write_file", "edit_file", "delete_file", "run", "delegate", "submit", "record_decision", "mcp__test__tool"} {
		req.Tools = append(req.Tools, ToolSpec{Name: name, Parameters: json.RawMessage(`{"type":"object","properties":{"marker":{"type":"string"}}}`)})
	}
	var events []StreamEvent
	req.CLI.Tool = func(event StreamEvent) error { events = append(events, event); return nil }
	req.Observer = func(StreamEvent) error { t.Error("HTTP observer called"); return nil }
	response, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	cliAssertStopped(t, fixture)
	launch := fixture.launches[0]
	wantArgs := []string{"claude", "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--permission-prompt-tool", "stdio", "--permission-mode", "default", "--safe-mode", "--model", "haiku", "--effort", "high", "--append-system-prompt-file", launch.promptPath}
	if launch.dir != req.CLI.Dir || !reflect.DeepEqual(launch.argv, wantArgs) {
		t.Fatalf("dir %s argv %v", launch.dir, launch.argv)
	}
	checkCLIPrompt(t, launch, req)
	checkCLIResponse(t, response)
	wantEvents := []StreamEvent{{Op: "tool_call", CallID: "write-1", Name: "Write", Text: `{"file_path":"inside.txt","content":"hi"}`},
		{Op: "tool_call", CallID: "bash-1", Name: "Bash", Text: `{"command":"go version"}`},
		{Op: "tool_result", CallID: "write-1", Name: "Write", Text: "created"},
		{Op: "tool_result", CallID: "bash-1", Name: "Bash", Text: "go version go1.26"}}
	if len(events) != len(wantEvents) {
		t.Fatalf("events %+v", events)
	}
	for i, event := range events {
		want := wantEvents[i]
		if event.Op != want.Op || event.CallID != want.CallID || event.Name != want.Name || !cliEqualJSONOrText(event.Text, want.Text) {
			t.Fatalf("event %+v want %+v", event, want)
		}
	}
	encoded, err := json.Marshal(req)
	if err != nil || strings.Contains(string(encoded), "actual-tmp-path") {
		t.Fatalf("CLI context serialized: %s error %v", encoded, err)
	}
}

func cliEqualJSONOrText(a, b string) bool {
	var left, right any
	if json.Unmarshal([]byte(a), &left) == nil && json.Unmarshal([]byte(b), &right) == nil {
		return reflect.DeepEqual(left, right)
	}
	return a == b
}

func cliProtocolPeer(p *cliPeer) error {
	if err := p.send(cliInit,
		`{"type":"assistant","message":{"id":"msg-1","content":[{"type":"tool_use","id":"write-1","name":"Write","input":{"file_path":"inside.txt","content":"hi"}}]}}`,
		`{"type":"assistant","message":{"id":"msg-1","content":[{"type":"tool_use","id":"write-1","name":"Write","input":{"file_path":"inside.txt","content":"hi"}},{"type":"tool_use","id":"bash-1","name":"Bash","input":{"command":"go version"}}]}}`); err != nil {
		return err
	}
	for _, test := range []struct{ name, input string }{{"Write", `{"file_path":"inside.txt","content":"hi"}`}, {"Bash", `{"command":"go version"}`}} {
		request := fmt.Sprintf(`{"type":"control_request","request_id":"permission-%s","request":{"subtype":"can_use_tool","tool_name":"%s","input":%s}}`, test.name, test.name, test.input)
		if err := p.send(request); err != nil {
			return err
		}
		var actual any
		if err := p.input.Decode(&actual); err != nil {
			return err
		}
		var expected any
		json.Unmarshal([]byte(fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":"permission-%s","response":{"behavior":"allow","updatedInput":%s}}}`, test.name, test.input)), &expected)
		if !reflect.DeepEqual(actual, expected) {
			return fmt.Errorf("permission response %#v want %#v", actual, expected)
		}
	}
	return p.send(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"write-1","content":"created"},{"type":"tool_result","tool_use_id":"bash-1","content":"go version go1.26"}]}}`,
		cliResult("```json\n{\"calls\":[{\"name\":\"record_decision\",\"arguments\":{\"choice\":\"yes\"}},{\"name\":\"submit\",\"arguments\":{\"summary\":\"done\"}}]}\n```", false))
}

func cliBackgroundGuidance(prompt string) error {
	for line := range strings.Lines(prompt) {
		if strings.Contains(line, "background") && strings.Contains(line, "final answer") && strings.Contains(line, "stop") && strings.Contains(line, "results never arrive") && strings.Contains(line, "wait") {
			return nil
		}
	}
	return errors.New("system prompt did not tell the CLI to wait for needed background results before the final answer")
}

func checkCLIPrompt(t *testing.T, launch *cliLaunch, req Request) {
	t.Helper()
	if err := cliBackgroundGuidance(launch.prompt); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{req.Instructions, "actual-tmp-path", "actual-assets-path", "actual-tools-path", "calls", "submit", "record_decision", "mcp__test__tool", "marker"} {
		if !strings.Contains(launch.prompt, text) {
			t.Fatalf("system prompt lacks %q: %s", text, launch.prompt)
		}
	}
	// Omitted native schemas must not survive as available Theora functions.
	for _, name := range []string{"read_file", "list_dir", "search", "write_file", "edit_file", "delete_file", "run", "delegate"} {
		if strings.Contains(launch.prompt, `"Name":"`+name+`"`) || strings.Contains(launch.prompt, `"name":"`+name+`"`) {
			t.Fatalf("native tool schema exposed: %s", name)
		}
	}
	checkCLIImage(t, launch)
	text := cliUserText(launch)
	for _, want := range []string{"first user text", "image", "image/png", base64.StdEncoding.EncodeToString([]byte("picture"))} {
		if !strings.Contains(text, want) {
			t.Fatalf("user message missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "hidden-thought") {
		t.Fatal("reasoning sent as text")
	}
}

func checkCLIImage(t *testing.T, launch *cliLaunch) {
	t.Helper()
	message, _ := launch.user["message"].(map[string]any)
	if launch.user["type"] != "user" || message["role"] != "user" {
		t.Fatalf("user envelope %#v", launch.user)
	}
	content, _ := message["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content %#v", content)
	}
	expected := map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString([]byte("picture"))}}
	if !reflect.DeepEqual(content[1], expected) {
		t.Fatalf("image block %#v want %#v", content[1], expected)
	}
}

func checkCLIChildEnvironment(t *testing.T) {
	t.Run("bareMode", func(t *testing.T) {
		checkCLIChildLaunches(t, map[string]string{"CLAUDE_CODE_SIMPLE": "1"})
	})
	t.Run("noPromptHistory", func(t *testing.T) {
		checkCLIChildLaunches(t, map[string]string{"CLAUDE_CODE_SKIP_PROMPT_HISTORY": "1"})
	})
	t.Run("settingFamilies", func(t *testing.T) {
		checkCLIChildLaunches(t, map[string]string{
			"AGY_ADC_AUTH": "true", "GOOGLE_CLOUD_QUOTA_PROJECT": "other-project", "GOOGLE_CLOUD_LOCATION": "us",
			"GOOGLE_API_KEY": "fixture", "GEMINI_API_KEY": "fixture", "GOOGLE_GENAI_USE_VERTEXAI": "true", "GOOGLE_APPLICATION_CREDENTIALS": "fixture-path",
			"ANTHROPIC_API_KEY": "fixture", "ANTHROPIC_AUTH_TOKEN": "fixture", "ANTHROPIC_BASE_URL": "https://fixture.invalid", "ANTHROPIC_CUSTOM_HEADERS": "header: fixture",
			"CLAUDE_CODE_OAUTH_TOKEN": "fixture", "claude_code_api_key_file_descriptor": "3", "CLAUDE_CODE_USE_BEDROCK": "true", "CLAUDE_CODE_USE_VERTEX": "true", "CLAUDE_CODE_USE_FOUNDRY": "true",
			"ANTHROPIC_DEFAULT_HAIKU_MODEL": "other-model", "CLAUDE_CODE_EFFORT_LEVEL": "low", "CLAUDE_CODE_EXTRA_BODY": `{"output_config":{"effort":"low"}}`,
			"MAX_THINKING_TOKENS":             "0",
			"claude_code_fixture_new_setting": "1", "ANTHROPIC_FIXTURE_NEW_SETTING": "1",
			"AGY_FIXTURE_NEW_SETTING": "1", "GOOGLE_CLOUD_FIXTURE_NEW_SETTING": "1",
		})
	})
}

func checkCLIChildLaunches(t *testing.T, overrides map[string]string) {
	t.Helper()
	for name, value := range overrides {
		t.Setenv(name, value)
	}
	preserved := []string{
		"PATH", "HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR", "THEORA_CLI_TEST_UNRELATED",
		"CLAUDE_CODE_USE_POWERSHELL_TOOL", "CLAUDE_CODE_GIT_BASH_PATH", "CLAUDE_CODE_SHELL",
		"CLAUDE_CODE_SHELL_PREFIX", "CLAUDE_CODE_SUBPROCESS_ENV_SCRUB", "CLAUDE_CODE_SCRIPT_CAPS", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC",
	}
	for _, name := range preserved {
		t.Setenv(name, "preserved=value")
	}
	for _, test := range []struct {
		provider string
		fixture  *cliFixture
		request  Request
	}{
		{"claudecode", &cliFixture{t: t, scripts: []func(*cliPeer) error{cliSuccess("done")}}, cliRequest(t)},
		{"agy", acpFixture(t, acpSimple("session/new", true, "done", nil)), acpRequest(t)},
	} {
		received := make(map[string]string)
		client := &CLIClient{Provider: test.provider, StartAgent: func(ctx context.Context, dir string, argv, childEnv []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
			for _, entry := range childEnv {
				name, value, _ := strings.Cut(entry, "=")
				received[strings.ToUpper(name)] = value
			}
			if argv[0] == "claude" {
				effort := received["CLAUDE_CODE_EFFORT_LEVEL"]
				if effort == "" {
					effort = cliArg(argv, "--effort")
				}
				if effort != test.request.Effort {
					t.Errorf("effective effort %q, requested %q", effort, test.request.Effort)
				}
			}
			return test.fixture.start(ctx, dir, argv, childEnv)
		}}
		resp, err := client.Complete(context.Background(), test.request)
		if err != nil || resp.Effort != test.request.Effort {
			t.Fatalf("response effort=%q err=%v", resp.Effort, err)
		}
		cliAssertStopped(t, test.fixture)
		for name, value := range overrides {
			if _, found := received[strings.ToUpper(name)]; found || os.Getenv(name) != value {
				t.Errorf("%s: %s not filtered only in the child", test.provider, name)
			}
		}
		for _, name := range preserved {
			if received[name] != "preserved=value" {
				t.Errorf("%s: %s not preserved", test.provider, name)
			}
		}
	}
}

func checkCLIObservedUsage(t *testing.T) {
	step := `{"type":"assistant","message":{"id":"msg-1","content":[{"type":"text","text":"{\"calls\":[{\"name\":\"submit\",\"arguments\":{}}]}"}],"usage":{"input_tokens":3,"cache_read_input_tokens":4,"cache_creation_input_tokens":5,"output_tokens":6,"cache_creation":{"ephemeral_5m_input_tokens":2,"ephemeral_1h_input_tokens":3}}}}`
	secondStep := `{"type":"assistant","message":{"id":"msg-2","content":[],"usage":{"input_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":3,"output_tokens":4,"cache_creation":{"ephemeral_5m_input_tokens":1,"ephemeral_1h_input_tokens":2}}}}`
	repeated := strings.Replace(step, `"type":"text"`, `"type":"thinking"`, 1)
	subagent := strings.Replace(secondStep, `"type":"assistant",`, `"type":"assistant","parent_tool_use_id":"toolu_1",`, 1)
	subagent = strings.Replace(subagent, `"id":"msg-2"`, `"id":"msg-subagent"`, 1)
	known := UsageKnown{Input: true, CachedInput: true, CacheWrite5m: true, CacheWrite1h: true}
	observed := Usage{Input: 18, CachedInput: 6, CacheWrite5m: 3, CacheWrite1h: 5, Known: known}
	known.Output = true
	for _, test := range []struct {
		name, last string
		want       Usage
	}{
		{"noResult", "", observed},
		{"noFinalUsage", `{"type":"result","is_error":true,"result":"final"}`, observed},
		{"finalResult", cliResult("final", true), Usage{Input: 33063, CachedInput: 32913, Output: 57, CacheWrite5m: 20, CacheWrite1h: 120, Known: known}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{func(p *cliPeer) error {
				lines := []string{cliInit, step, secondStep, repeated, subagent}
				if test.last != "" {
					lines = append(lines, test.last)
				}
				return p.send(lines...)
			}}}
			client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
			response, err := client.Complete(context.Background(), cliRequest(t))
			if !errors.Is(err, ErrProviderUnavailable) || response.Status != "failed" || response.Usage != test.want {
				t.Fatalf("response %+v want usage %+v error %v", response, test.want, err)
			}
			if test.last == "" && len(response.Items) != 0 || test.last != "" && (len(response.Items) != 1 || response.Items[0].Text != "final") {
				t.Fatalf("intermediate text used as final: %+v", response.Items)
			}
			cliAssertStopped(t, fixture)
		})
	}
}

func checkCLIUsageKnown(t *testing.T) {
	for _, test := range []struct {
		name, usage string
		want        Usage
	}{
		{"unsplit", `{"input_tokens":3,"cache_read_input_tokens":4,"cache_creation_input_tokens":5,"output_tokens":6}`, Usage{Input: 12, CachedInput: 4, Output: 6, Known: UsageKnown{Input: true, CachedInput: true, Output: true}}},
		{"splitOnly", `{"input_tokens":3,"cache_read_input_tokens":4,"cache_creation":{"ephemeral_5m_input_tokens":2,"ephemeral_1h_input_tokens":3},"output_tokens":6}`, Usage{Input: 12, CachedInput: 4, Output: 6, CacheWrite5m: 2, CacheWrite1h: 3, Known: UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite5m: true, CacheWrite1h: true}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{func(p *cliPeer) error {
				return p.send(cliInit, `{"type":"result","is_error":false,"result":"done","usage":`+test.usage+`}`)
			}}}
			client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
			response, err := client.Complete(context.Background(), cliRequest(t))
			if err != nil || !reflect.DeepEqual(response.Usage, test.want) {
				t.Fatalf("usage %+v want %+v error %v", response.Usage, test.want, err)
			}
			cliAssertStopped(t, fixture)
		})
	}
}

func checkCLIResponse(t *testing.T, response Response) {
	t.Helper()
	if response.Provider != "claudecode" || response.Model != "haiku" || response.Effort != "high" || !response.Agent || response.Status != "completed" || !reflect.DeepEqual(response.Served, []string{"claude-haiku-4-5-20251001"}) {
		t.Fatalf("response %+v", response)
	}
	wantUsage := Usage{Input: 33063, CachedInput: 32913, Output: 57, CacheWrite5m: 20, CacheWrite1h: 120,
		Known: UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite5m: true, CacheWrite1h: true}}
	if !reflect.DeepEqual(response.Usage, wantUsage) {
		t.Fatalf("usage %+v want %+v", response.Usage, wantUsage)
	}
	checkCLICalls(t, response.Items)
}

func checkCLICalls(t *testing.T, items []Item) {
	t.Helper()
	if len(items) != 3 || items[0].Kind != "message" || items[0].Role != "assistant" || !strings.Contains(items[0].Text, `"calls"`) {
		t.Fatalf("items %+v", items)
	}
	ids := map[string]bool{"write-1": true, "bash-1": true}
	for i, name := range []string{"record_decision", "submit"} {
		item := items[i+1]
		if item.Kind != "function_call" || item.Name != name || item.CallID == "" || ids[item.CallID] || !json.Valid([]byte(item.Arguments)) {
			t.Fatalf("call %+v", item)
		}
		ids[item.CallID] = true
	}
	if !cliEqualJSONOrText(items[1].Arguments, `{"choice":"yes"}`) || !cliEqualJSONOrText(items[2].Arguments, `{"summary":"done"}`) {
		t.Fatalf("call arguments %+v", items)
	}
}

func checkCLIAnswer(t *testing.T) {
	for _, tc := range []struct{ name, answer, want string }{
		{"plain", "plain answer", "plain answer"},
		{"checkpoint", `{"summary":"checkpoint"}`, `{"summary":"checkpoint"}`},
		{"malformed calls", `{"calls":"bad"}`, `{"calls":"bad"}`},
		{"schema suppresses calls", `{"calls":[{"name":"reply","arguments":{"text":"ok"}}]}`, `{"calls":[{"name":"reply","arguments":{"text":"ok"}}]}`},
		{"single fenced text", "```\nplain answer with ``` inline\n```", "plain answer with ``` inline"},
		{"single fence with indented example", "```\n예시:\n    ```go\n    func f() {}\n    ```\n```", "예시:\n    ```go\n    func f() {}\n    ```"},
		{"single fence with inline code on a new line", "```\n예시:\n```go test```를 실행한다.\n```", "예시:\n```go test```를 실행한다."},
		{"single fence with inline JSON example", "```\n예시:\n```{}```는 빈 객체다.\n```", "예시:\n```{}```는 빈 객체다."},
		{"single fence with inline expression", "```\n예시:\n```1 + 2```를 계산한다.\n```", "예시:\n```1 + 2```를 계산한다."},
		{"numeric answer after enclosed prose", "```\nWaiting.\n```1```json\n{}\n```", "```\nWaiting.\n```1```json\n{}\n```"},
		{"last checkpoint", `{"summary":"draft"}` + "\t\n" + `{ "summary": "checkpoint" }`, `{ "summary": "checkpoint" }`},
		{"bare value after enclosed prose", "```\nWaiting.\n```{}\n```json\n{}\n```", "```\nWaiting.\n```{}\n```json\n{}\n```"},
		{"multiline bare value after enclosed prose", "```\nWaiting.\n```{\n}\n```json\n{}\n```", "```\nWaiting.\n```{\n}\n```json\n{}\n```"},
		{"multiline bare value glued on both ends", "```\nWaiting.\n```{\n}```json\n{}\n```", "```\nWaiting.\n```{\n}```json\n{}\n```"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{cliSuccess(tc.answer)}}
			client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
			req := cliRequest(t)
			req.OutputSchema = json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"}}}`)
			response, err := client.Complete(context.Background(), req)
			if err != nil || len(response.Items) != 1 || response.Items[0].Kind != "message" || response.Items[0].Role != "assistant" || response.Items[0].Text != tc.want {
				t.Fatalf("response %+v error %v", response, err)
			}
			if err := cliBackgroundGuidance(fixture.launches[0].prompt); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(fixture.launches[0].prompt, string(req.OutputSchema)) {
				t.Fatalf("output schema not delivered: %s", fixture.launches[0].prompt)
			}
			cliAssertStopped(t, fixture)
		})
	}
	for _, answer := range []string{"not JSON", `{"summary":"not calls"}`, `{"calls":"bad"}`} {
		fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{cliSuccess(answer)}}
		client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
		response, err := client.Complete(context.Background(), cliRequest(t))
		if err != nil || len(response.Items) != 1 || response.Items[0].Text != answer {
			t.Fatalf("non-call response %+v error %v", response, err)
		}
		cliAssertStopped(t, fixture)
	}
}

func checkCLIResume(t *testing.T) {
	fixture := &cliFixture{t: t}
	for range 6 {
		fixture.scripts = append(fixture.scripts, cliSuccess(`{"calls":[{"name":"submit","arguments":{}}]}`))
	}
	client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	req := cliRequest(t)
	first, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Items = append(req.Items, first.Items...)
	req.Items = append(req.Items, Item{Kind: "function_call_output", CallID: first.Items[1].CallID, Name: "submit", Output: "validation error"},
		Item{Kind: "message", Role: "assistant", Text: "intervening HTTP answer"}, Item{Kind: "message", Role: "user", Text: "next user text"})
	second, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	launch := fixture.launches[1]
	if cliArg(launch.argv, "--resume") != "session-1" {
		t.Fatalf("resume argv %v", launch.argv)
	}
	text := cliUserText(launch)
	for _, want := range []string{first.Items[1].CallID, "submit", "validation error", "next user text", "intervening HTTP answer"} {
		if !strings.Contains(text, want) {
			t.Fatalf("delta missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "first user text") {
		t.Fatalf("old prefix resent: %s", text)
	}
	if second.Items[1].CallID == first.Items[1].CallID {
		t.Fatal("Theora call IDs reused across turns")
	}
	if second.Usage.Input != first.Usage.Input || second.Usage.Output != 57 {
		t.Fatalf("cumulative usage used: %+v", second.Usage)
	}
	req.Items = append(req.Items, second.Items...)
	req.Items[0].Text = "compacted checkpoint"
	third, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	cliAssertFresh(t, fixture.launches[2], "compacted checkpoint")
	req.Items = append(req.Items, third.Items...)
	req.CacheKey = "other-key"
	fourth, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	cliAssertFresh(t, fixture.launches[3], "compacted checkpoint")
	req.Items = append(req.Items, fourth.Items...)
	client = &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	if _, err := client.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	cliAssertFresh(t, fixture.launches[4], "compacted checkpoint")
	cliAssertStopped(t, fixture)
}

func cliAssertFresh(t *testing.T, launch *cliLaunch, contains string) {
	t.Helper()
	if slices.Contains(launch.argv, "--resume") || !strings.Contains(cliUserText(launch), contains) {
		t.Fatalf("expected fresh session: argv %v user %s", launch.argv, cliUserText(launch))
	}
}

func checkCLIResumeFailures(t *testing.T) {
	for _, mode := range []string{"beforeInit", "beforeInput", "progressBeforeInit", "usageBeforeInit", "afterInit", "cancel"} {
		t.Run(mode, func(t *testing.T) { checkCLIResumeFailure(t, mode) })
	}
}

func checkCLIResumeFailure(t *testing.T, mode string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture := &cliFixture{t: t}
	if mode == "beforeInput" {
		fixture.beforeInput = map[int]bool{1: true}
	}
	fixture.scripts = []func(*cliPeer) error{cliSuccess("first"), cliResumeFailurePeer(mode, cancel), cliSuccess("fresh")}
	client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	req := cliRequest(t)
	first, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Items = append(req.Items, first.Items...)
	req.Items = append(req.Items, Item{Kind: "message", Role: "user", Text: "second"})
	response, err := client.Complete(ctx, req)
	if mode == "beforeInit" || mode == "beforeInput" {
		if err != nil || len(fixture.launches) != 3 {
			t.Fatalf("resume retry response %+v err %v starts %d", response, err, len(fixture.launches))
		}
		cliAssertFresh(t, fixture.launches[2], "first user text")
	} else {
		if err == nil || len(fixture.launches) != 2 {
			t.Fatalf("unexpected retry: response %+v err %v starts %d", response, err, len(fixture.launches))
		}
		checkCLIResumeFailureOutcome(t, mode, response, err)
		if _, err := client.Complete(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		cliAssertFresh(t, fixture.launches[2], "first user text")
	}
	cliAssertStopped(t, fixture)
}

func checkCLIResumeFailureOutcome(t *testing.T, mode string, response Response, err error) {
	t.Helper()
	if mode == "cancel" && !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error %v", err)
	}
	if mode == "afterInit" && (response.Status != "failed" || response.Usage.Input != 33063) {
		t.Fatalf("lost failed usage %+v", response)
	}
	if mode == "usageBeforeInit" && (response.Status != "failed" || response.Usage.Input != 7 || !response.Usage.Known.Input || response.Usage.Known.Output) {
		t.Fatalf("lost usage observed before init %+v", response)
	}
}

func cliResumeFailurePeer(mode string, cancel context.CancelFunc) func(*cliPeer) error {
	return func(p *cliPeer) error {
		switch mode {
		case "beforeInit":
			return nil
		case "progressBeforeInit":
			return p.send(`{"type":"stream_event","event":{"type":"message_start"}}`)
		case "usageBeforeInit":
			return p.send(`{"type":"assistant","message":{"id":"msg","content":[],"usage":{"input_tokens":7,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":5}}}`)
		}
		if err := p.send(cliInit); err != nil {
			return err
		}
		if mode == "cancel" {
			cancel()
			<-p.stopping
			return nil
		}
		return p.send(cliResult("failure after init", true))
	}
}

func checkCLIFailures(t *testing.T) {
	for _, mode := range []string{"model", "auth", "quota", "quotaAssistant", "quotaAssistantFirst", "quotaWindowlessLater", "quotaEOF", "quotaNoWindows", "eof", "malformed", "idle", "cancel", "start"} {
		t.Run(mode, func(t *testing.T) { checkCLIFailure(t, mode) })
	}
}

func checkCLIFailure(t *testing.T, mode string) {
	ctx, cancel := authTestContext(t)
	defer cancel()
	fixture := &cliFixture{t: t, diagnostic: &CLIStopError{Stderr: "stderr-end-marker"}, scripts: []func(*cliPeer) error{func(p *cliPeer) error {
		if mode == "eof" {
			return nil
		}
		if mode == "idle" {
			<-p.stopping
			return nil
		}
		if err := p.send(cliInit); err != nil {
			return err
		}
		switch mode {
		case "model", "auth":
			code := "model_not_found"
			if mode == "auth" {
				code = "authentication_failed"
			}
			if err := p.send(fmt.Sprintf(`{"type":"assistant","error":"%s","message":{"content":[{"type":"text","text":"provider explanation"}]}}`, code)); err != nil {
				return err
			}
			return p.send(cliResult("provider explanation", true))
		case "quota", "quotaAssistant", "quotaAssistantFirst", "quotaWindowlessLater", "quotaEOF", "quotaNoWindows":
			return cliQuotaFailure(p, mode)
		case "malformed":
			_, err := io.WriteString(p.rawOutput, "not-json\n")
			return err
		case "cancel":
			cancel()
			<-p.stopping
		}
		return nil
	}}}
	client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	if mode == "start" {
		client.StartAgent = func(context.Context, string, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
			return nil, nil, nil, errors.New("binary not found")
		}
	}
	req := cliRequest(t)
	if mode == "idle" {
		req.CLI.IdleTimeout = 20 * time.Millisecond
	}
	response, err := client.Complete(ctx, req)
	checkCLIErrorKind(t, mode, response, err)
	cliAssertStopped(t, fixture)
}

func cliQuotaFailure(p *cliPeer, mode string) error {
	event := `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","unifiedWindows":{"five_hour":{"utilization":1.06,"resetsAt":1794842400},"seven_day":{"utilization":0.66,"resetsAt":1795233600}}}}`
	windowless := `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","unifiedWindows":{}}}`
	assistant := `{"type":"assistant","error":"rate_limit","message":{"content":[{"type":"text","text":"rate limited"}]}}`
	lines := []string{event}
	switch mode {
	case "quotaAssistant", "quotaEOF":
		lines = append(lines, assistant)
	case "quotaAssistantFirst":
		lines = []string{assistant, event}
	case "quotaWindowlessLater":
		lines = append(lines, windowless)
	case "quotaNoWindows":
		lines = []string{windowless}
	}
	if mode != "quotaEOF" {
		lines = append(lines, cliResult("rate limited", true))
	}
	return p.send(lines...)
}

func checkCLIErrorKind(t *testing.T, mode string, response Response, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s succeeded: %+v", mode, response)
	}
	if mode == "cancel" {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
		return
	}
	if !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("%s not unavailable: %v", mode, err)
	}
	checkCLIErrorDetail(t, mode, err)
}

func checkCLIErrorDetail(t *testing.T, mode string, err error) {
	t.Helper()
	var unsupported *ErrModelUnsupported
	var quota *ErrQuotaReached
	switch mode {
	case "model":
		if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), "model") {
			t.Fatalf("model error %v", err)
		}
	case "quota", "quotaAssistant", "quotaAssistantFirst", "quotaWindowlessLater", "quotaEOF":
		if !errors.As(err, &quota) || len(quota.Quota.Windows) != 2 {
			t.Fatalf("quota error %v", err)
		}
		checkCLIQuotaWindows(t, quota.Quota.Windows)
	case "quotaNoWindows":
		if errors.As(err, &quota) {
			t.Fatalf("windowless quota: %v", err)
		}
	case "auth":
		if !strings.Contains(err.Error(), "claude") || !(strings.Contains(strings.ToLower(err.Error()), "login") || strings.Contains(strings.ToLower(err.Error()), "log in")) {
			t.Fatalf("missing login action: %v", err)
		}
	case "eof", "malformed":
		if !strings.Contains(err.Error(), "stderr-end-marker") {
			t.Fatalf("stderr lost: %v", err)
		}
	}
}

func checkCLIQuotaWindows(t *testing.T, windows []QuotaWindow) {
	t.Helper()
	actual := map[int64]float64{}
	for _, window := range windows {
		actual[window.ResetsAt.Unix()] = window.UsedPercent
	}
	if actual[1794842400] != 106 || actual[1795233600] != 66 {
		t.Fatalf("quota windows %+v", windows)
	}
}

func checkCLITemporaryResources(t *testing.T) {
	for _, mode := range []string{"success", "failed", "cancel", "idle"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := authTestContext(t)
			defer cancel()
			fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{func(p *cliPeer) error {
				if mode == "idle" {
					<-p.stopping
					return nil
				}
				if err := p.send(cliInit); err != nil {
					return err
				}
				if mode == "cancel" {
					cancel()
					<-p.stopping
					return nil
				}
				return p.send(cliResult(`{"summary":"done"}`, mode == "failed"))
			}}}
			client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start, IdleTimeout: time.Second}
			if mode == "idle" {
				client.IdleTimeout = 20 * time.Millisecond
			}
			req := Request{Model: "haiku", Effort: "high", OutputSchema: json.RawMessage(`{"type":"object"}`), Items: []Item{{Kind: "message", Role: "user", Text: "summarize"}}}
			response, err := client.Complete(ctx, req)
			if mode == "success" && err != nil {
				t.Fatal(err)
			}
			if mode != "success" && err == nil {
				t.Fatalf("expected %s failure: %+v", mode, response)
			}
			cliAssertStopped(t, fixture)
			if len(fixture.launches) != 1 {
				t.Fatalf("starts %d", len(fixture.launches))
			}
			if fixture.launches[0].entries != 0 {
				t.Fatal("context-free workspace was not empty")
			}
			if _, err := os.Stat(fixture.launches[0].dir); !os.IsNotExist(err) {
				t.Fatalf("temporary workspace remains: %v", err)
			}
		})
	}
}

func checkCLIRefreshAndModels(t *testing.T) {
	start := func(context.Context, string, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		t.Error("unexpected binary start")
		return nil, nil, nil, errors.New("unexpected start")
	}
	client := &CLIClient{Provider: "claudecode", StartAgent: start}
	if _, err := client.Complete(context.Background(), Request{Refresh: true}); !errors.Is(err, ErrRefreshSkipped) {
		t.Fatalf("refresh error %v", err)
	}
	models, err := CLIModels(context.Background(), "claudecode", start)
	if err != nil || len(models) != 4 {
		t.Fatalf("models %v err %v", models, err)
	}
	for _, name := range []string{"fable", "opus", "sonnet", "haiku"} {
		if !reflect.DeepEqual(models[name].ReasoningEfforts, []string{"low", "medium", "high", "xhigh", "max"}) {
			t.Fatalf("model %s capabilities %+v", name, models[name])
		}
	}
}

func checkCLIProcessCleanup(t *testing.T) {
	cleanup := errors.New("process collection failed")
	for _, mode := range []string{"warning", "tail", "cleanup", "canceledCleanup"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := authTestContext(t)
			defer cancel()
			diagnostic := &CLIStopError{Stderr: "obsolete-prefix" + strings.Repeat("x", 64<<10) + "tail-marker"}
			if mode == "cleanup" || mode == "canceledCleanup" {
				diagnostic.Cause = cleanup
			}
			fixture := &cliFixture{t: t, diagnostic: diagnostic, scripts: []func(*cliPeer) error{func(p *cliPeer) error {
				if err := p.send(cliInit); err != nil {
					return err
				}
				switch mode {
				case "tail":
					return nil
				case "canceledCleanup":
					cancel()
					<-p.stopping
					return nil
				default:
					return p.send(cliResult("done", false))
				}
			}}}
			client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
			response, err := client.Complete(ctx, cliRequest(t))
			cliAssertStopped(t, fixture)
			checkCLIStopOutcome(t, mode, response, err, cleanup)
		})
	}
}

func checkCLIStopOutcome(t *testing.T, mode string, response Response, err, cleanup error) {
	t.Helper()
	if mode == "warning" {
		if err != nil || response.Status != "completed" {
			t.Fatalf("stderr warning failed turn: %+v %v", response, err)
		}
		return
	}
	if err == nil || response.Status != "failed" {
		t.Fatalf("missing failure: %+v %v", response, err)
	}
	if mode == "tail" {
		if !errors.Is(err, ErrProviderUnavailable) || !strings.Contains(err.Error(), "tail-marker") || strings.Contains(err.Error(), "obsolete-prefix") {
			t.Fatalf("unbounded/missing stderr tail: %v", err)
		}
		return
	}
	if !errors.Is(err, cleanup) {
		t.Fatalf("cleanup error lost: %v", err)
	}
	if mode == "canceledCleanup" && !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation identity lost: %v", err)
	}
}

func checkCLIObserverFailure(t *testing.T) {
	fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{func(p *cliPeer) error {
		return p.send(cliInit, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"call","name":"Read","input":{}}]}}`)
	}}}
	client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
	req := cliRequest(t)
	req.CLI.Tool = func(StreamEvent) error { return errors.New("sink failed") }
	_, err := client.Complete(context.Background(), req)
	var delivery *ErrStreamObserver
	if !errors.As(err, &delivery) || errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("observer failure misclassified: %v", err)
	}
	cliAssertStopped(t, fixture)
}
