package codex

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
)

// StartAgent owns process-tree termination and collection through the returned stop.
// The launcher returns CLIStopError after stop to deliver stderr separately from cleanup failure.
type StartAgent func(ctx context.Context, dir string, argv, env []string) (io.WriteCloser, io.ReadCloser, func() error, error)

// CLIStopError is returned after process collection, even when Cause is nil.
// Stderr alone is diagnostic, not a failure of an otherwise successful turn.
type CLIStopError struct {
	Stderr string
	Cause  error
}

func (e *CLIStopError) Unwrap() error { return e.Cause }

func (e *CLIStopError) Error() string {
	tail := e.Stderr
	if len(tail) > 64<<10 {
		tail = tail[len(tail)-(64<<10):]
	}
	if e.Cause != nil {
		return e.Cause.Error() + ": " + tail
	}
	return tail
}

type CLIClient struct {
	Provider    string
	StartAgent  StartAgent
	IdleTimeout time.Duration
	mu          sync.Mutex
	sessions    map[string]cliSession
}

type cliSession struct {
	id    string
	count int
	hash  [32]byte
	at    time.Time
}

type cliTurnResult struct {
	response Response
	session  string
	retry    bool
}

type cliDriver struct {
	turn   func(context.Context, *CLIClient, Request, cliSession) (cliTurnResult, error)
	models func(context.Context, StartAgent) (map[string]ModelCapabilities, error)
}

var cliDrivers = map[string]cliDriver{
	"agy":        {turn: acpTurn, models: acpCLIModels},
	"claudecode": {turn: claudeTurn, models: claudeCLIModels},
}

func (c *CLIClient) Complete(ctx context.Context, req Request) (resp Response, err error) {
	driver, ok := cliDrivers[c.Provider]
	if !ok {
		return Response{}, cliUnavailable(c.Provider, "unknown CLI provider")
	}
	if ctx.Err() != nil {
		return Response{}, ctx.Err()
	}

	key := c.Provider + ":" + req.cacheID()
	session := c.takeSession(key, req.Items)
	original := req.Items
	var cli CLIContext
	if req.CLI != nil {
		cli = *req.CLI
	}
	if cli.IdleTimeout <= 0 {
		cli.IdleTimeout = c.IdleTimeout
	}
	if cli.IdleTimeout <= 0 {
		cli.IdleTimeout = 30 * time.Minute
	}
	var temp string
	if cli.Dir == "" {
		dir, makeErr := os.MkdirTemp("", "theora-cli-*")
		if makeErr != nil {
			return Response{}, cliUnavailable(c.Provider, makeErr.Error())
		}
		temp, cli.Dir = dir, dir
	}
	req.CLI = &cli
	if session.id != "" {
		req.Items = original[session.count:]
	}
	result, err := driver.turn(ctx, c, req, session)
	if result.retry && ctx.Err() == nil {
		req.Items = original
		result, err = driver.turn(ctx, c, req, cliSession{})
	}
	if temp != "" {
		err = errors.Join(err, os.RemoveAll(temp))
	}
	resp = result.response
	resp.Provider, resp.Model, resp.Effort, resp.Agent = c.Provider, req.Model, req.Effort, true
	if err != nil {
		resp.Status, resp.Error = "failed", err.Error()
		return resp, err
	}
	resp.Status = "completed"
	if result.session != "" {
		items := append(append([]Item(nil), original...), resp.Items...)
		c.saveSession(key, result.session, items)
	}
	return resp, nil
}

func cliItemsHash(items []Item) [32]byte {
	// Item's wire encoding omits fields; raw reasoning bytes must also be hashable without decoding.
	type plain Item
	type fingerprint struct {
		plain
		Raw []byte
	}
	values := make([]fingerprint, len(items))
	for i, item := range items {
		values[i] = fingerprint{plain: plain(item), Raw: item.Raw}
	}
	data, _ := json.Marshal(values)
	return sha256.Sum256(data)
}

func (c *CLIClient) takeSession(key string, items []Item) cliSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	session := c.sessions[key]
	delete(c.sessions, key)
	if session.id == "" || session.count > len(items) || time.Since(session.at) >= 24*time.Hour {
		return cliSession{}
	}
	if cliItemsHash(items[:session.count]) != session.hash {
		return cliSession{}
	}
	return session
}

func (c *CLIClient) saveSession(key, id string, items []Item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sessions == nil {
		c.sessions = make(map[string]cliSession)
	}
	now := time.Now()
	for key, session := range c.sessions {
		if now.Sub(session.at) >= 24*time.Hour {
			delete(c.sessions, key)
		}
	}
	c.sessions[key] = cliSession{id: id, count: len(items), hash: cliItemsHash(items), at: now}
}

func CLIModels(ctx context.Context, provider string, start StartAgent) (map[string]ModelCapabilities, error) {
	driver, ok := cliDrivers[provider]
	if !ok {
		return nil, cliUnavailable(provider, "unknown CLI provider")
	}
	return driver.models(ctx, start)
}

func cliInstructions(req Request) string {
	var text strings.Builder
	text.WriteString(req.Instructions)
	if req.CLI.NoNativeTools {
		text.WriteString("\n\nNative tools are disabled. Inspect the repository only with the provided Theora read_file, list_dir and search tools; use repository-relative paths. Do not execute commands or modify repository files.\n")
	} else {
		text.WriteString("\n\n탐색·편집·일반 명령에는 native 도구를 쓰되, submit에 인용할 검사는 Theora `run`으로 실행한다. native 명령은 엔진 검사 기록이 아니므로 tests_run에 인용할 수 없다. 역할 계약을 계속 따른다.\n")
	}
	if !req.CLI.NoNativeTools {
		paths, _ := json.Marshal(req.CLI.Paths)
		text.WriteString("Path aliases (use the real paths with native tools): " + string(paths) + "\n")
	}
	const finalAnswer = "Your final answer ends the Theora turn: background commands, subagents and tasks you started stop then and their results never arrive, so wait for any result you need before answering.\n"
	if len(req.OutputSchema) > 0 {
		text.WriteString(finalAnswer)
		text.WriteString("End the turn with one JSON value conforming to this output schema:\n" + string(req.OutputSchema))
		return text.String()
	}
	text.WriteString("Call Theora tools only in your final answer, as one JSON object: {\"calls\":[{\"name\":\"tool_name\",\"arguments\":{}}]}. Calls execute in order; results arrive in the next message.\n")
	text.WriteString(finalAnswer)
	text.WriteString("Available Theora tools:\n")
	for _, tool := range req.Tools {
		if !CLIToolAllowed(tool.Name, req.CLI.NoNativeTools) {
			continue
		}
		data, _ := json.Marshal(tool)
		text.Write(data)
		text.WriteByte('\n')
	}
	return text.String()
}

// CLIToolAllowed reports whether CLI turns may call a Theora tool, in addition
// to the role's usual tool permissions.
func CLIToolAllowed(name string, noNative bool) bool {
	if noNative {
		switch name {
		case "read_file", "list_dir", "search":
			return true
		case "run":
			return false
		}
	}
	switch name {
	case "read_file", "list_dir", "search", "write_file", "edit_file", "delete_file", "delegate":
		return false
	default:
		return true
	}
}

func cliMessage(items []Item) (string, []Image) {
	var text strings.Builder
	var images []Image
	for _, item := range items {
		switch item.Kind {
		case "message":
			fmt.Fprintf(&text, "[%s message]\n%s\n", item.Role, item.Text)
			if item.Role == "user" {
				images = append(images, item.Images...)
			}
		case "function_call":
			fmt.Fprintf(&text, "[assistant tool call %s %s]\n%s\n", item.CallID, item.Name, item.Arguments)
		case "function_call_output":
			fmt.Fprintf(&text, "[tool result %s %s]\n%s\n", item.CallID, item.Name, item.Output)
		}
	}
	return text.String(), images
}

func cliAnswer(text string, schema json.RawMessage) []Item {
	text, parsed := cliLastAnswer(text)
	items := []Item{{Kind: "message", Role: "assistant", Text: text}}
	if !parsed || len(schema) > 0 {
		return items
	}
	var answer struct {
		Calls []struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"calls"`
	}
	if json.Unmarshal([]byte(text), &answer) != nil || answer.Calls == nil {
		return items
	}
	for _, call := range answer.Calls {
		if call.Name == "" || len(call.Arguments) == 0 || call.Arguments[0] != '{' {
			return items[:1]
		}
	}
	for _, call := range answer.Calls {
		var id [16]byte
		_, _ = rand.Read(id[:])
		items = append(items, Item{Kind: "function_call", CallID: "cli_" + hex.EncodeToString(id[:]), Name: call.Name, Arguments: string(call.Arguments)})
	}
	return items
}

func cliLastAnswer(text string) (string, bool) {
	text = strings.TrimSpace(text)
	last, parsed := cliJSONAnswers(text)
	if parsed {
		return last, true
	}
	if last == "" {
		return cliUnfenceMessage(text), false
	}
	return text, false
}

func cliJSONAnswers(text string) (last string, parsed bool) {
	for rest := strings.TrimSpace(text); rest != ""; {
		part, tail := cliAnswerPart(rest)
		if part == "" {
			return last, false
		}
		last, rest = part, strings.TrimLeftFunc(tail, unicode.IsSpace)
	}
	return last, last != ""
}

const cliFence = "```"

func cliFenceOpen(text string) (info, body string, ok bool) {
	header, found := strings.CutPrefix(text, cliFence)
	if !found {
		return "", "", false
	}
	info, body, ok = strings.Cut(header, "\n")
	return strings.TrimSpace(info), body, ok && !strings.ContainsRune(info, '`')
}

func cliAnswerPart(text string) (part, rest string) {
	fenced := strings.HasPrefix(text, cliFence)
	if fenced {
		lang, body, ok := cliFenceOpen(text)
		if !ok || (lang != "" && lang != "json") {
			return "", ""
		}
		text = strings.TrimLeftFunc(body, unicode.IsSpace)
	}
	// Decode one value before looking for the fence: backticks can occur in JSON strings.
	decoder := json.NewDecoder(strings.NewReader(text))
	var value json.RawMessage
	if err := decoder.Decode(&value); err != nil {
		return "", ""
	}
	end := decoder.InputOffset()
	part, rest = text[:end], text[end:]
	if fenced {
		var closed bool
		rest, closed = strings.CutPrefix(strings.TrimLeftFunc(rest, unicode.IsSpace), cliFence)
		if !closed {
			return "", ""
		}
	}
	return part, rest
}

// Only unwrap one enclosing fence for display, never for call decoding.
func cliUnfenceMessage(text string) string {
	_, body, opened := cliFenceOpen(text)
	content, closed := strings.CutSuffix(body, cliFence)
	if !opened || !closed || cliEarlierFenceClose(body) {
		return text
	}
	return strings.TrimSpace(content)
}

func cliEarlierFenceClose(body string) bool {
	remaining := body
	for line := range strings.Lines(body) {
		remaining = remaining[len(line):]
		content := strings.TrimLeft(line, " \t")
		indent := line[:len(line)-len(content)]
		// Any leading tab reaches at least the first four-column tab stop.
		if len(indent) >= 4 || strings.ContainsRune(indent, '\t') {
			continue // An indented code example is part of the prose.
		}
		if cliLineFenceBoundary(content, remaining != "") {
			return true
		}
	}
	return false
}

// Display boundaries depend on fence syntax, not on inline contents being JSON.
func cliLineFenceBoundary(line string, more bool) bool {
	for rest := line; rest != ""; {
		at, found := cliNextFence(rest)
		if !found {
			return false
		}
		marker := rest[at:]
		lang, _, opens := cliFenceOpen(marker)
		if opens && (lang == "" || lang == "json") {
			return more
		}
		tail := marker[len(cliFence):]
		end, closed := cliNextFence(tail)
		if !closed {
			return rest == line && at == 0 && more
		}
		closing := tail[end:]
		lang, _, opens = cliFenceOpen(closing)
		// An explicit answer opener takes precedence over an inline closing
		// marker. A bare marker closes this pair and is not counted twice.
		if opens && lang == "json" {
			return true
		}
		rest = closing[len(cliFence):]
	}
	return false
}

// Only closed quotes hide fence markers. Prose and native command examples
// need not use valid JSON escapes, so only lexical quoting matters.
func cliNextFence(text string) (int, bool) {
	quoted, escaped := false, false
	pending := -1
	for at, r := range text {
		if quoted {
			if pending < 0 && strings.HasPrefix(text[at:], cliFence) {
				pending = at
			}
			switch {
			case escaped:
				escaped = false
			case r == '\\':
				escaped = true
			case r == '"':
				quoted = false
				pending = -1
			}
			continue
		}
		if r == '"' {
			quoted = true
			continue
		}
		if strings.HasPrefix(text[at:], cliFence) {
			return at, true
		}
	}
	return pending, pending >= 0
}

func cliUnavailable(provider, detail string) error {
	binary := provider
	if provider == "claudecode" {
		binary = "claude"
	}
	if len(detail) > 64<<10 {
		detail = detail[len(detail)-(64<<10):]
	}
	return fmt.Errorf("%w: %s: %s; install %s, check PATH and log in/account in terminal with `%s`", ErrProviderUnavailable, provider, detail, binary, binary)
}

type cliWire struct {
	reader   *bufio.Reader
	encoder  *json.Encoder
	activity chan struct{}
}

func (w *cliWire) read(value any) error {
	bytes, err := w.reader.ReadBytes('\n')
	if err != nil && !(errors.Is(err, io.EOF) && len(bytes) > 0) {
		return err
	}
	select {
	case w.activity <- struct{}{}:
	default:
	}
	line := strings.TrimSpace(string(bytes))
	if len(line) == 0 || line[0] != '{' {
		return errors.New("invalid CLI protocol line")
	}
	if err := json.Unmarshal([]byte(line), value); err != nil {
		return fmt.Errorf("invalid CLI protocol JSON: %w", err)
	}
	return nil
}

func cliEnvironment() []string {
	// Saved sign-in chooses the account; the request chooses model and effort.
	// Preserve login discovery and native tool settings, not inherited overrides.
	env := os.Environ()
	kept := env[:0]
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if cliInheritsEnv(strings.ToUpper(name)) {
			kept = append(kept, entry)
		}
	}
	return kept
}

func cliInheritsEnv(name string) bool {
	switch name {
	case "CLAUDE_CODE_USE_POWERSHELL_TOOL", "CLAUDE_CODE_GIT_BASH_PATH", "CLAUDE_CODE_SHELL":
		// The native command tool needs the user's shell choice and nonstandard installation paths.
		return true
	case "CLAUDE_CODE_SHELL_PREFIX", "CLAUDE_CODE_SUBPROCESS_ENV_SCRUB", "CLAUDE_CODE_SCRIPT_CAPS":
		// Do not remove the user's auditing or limits on native subprocesses.
		return true
	case "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC":
		// Do not undo the user's opt-out of telemetry and other optional traffic.
		return true
	case "GEMINI_API_KEY", "GOOGLE_API_KEY", "MAX_THINKING_TOKENS":
		// These request controls are published outside the CLI-specific namespaces.
		return false
	}
	// Reserve provider namespaces, including settings introduced by newer binaries.
	for _, prefix := range [...]string{"CLAUDE_CODE_", "ANTHROPIC_", "AGY_", "GOOGLE_APPLICATION_", "GOOGLE_CLOUD_", "GOOGLE_GENAI_", "GOOGLE_GEMINI_", "GOOGLE_VERTEX_"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return true
}

func (c *CLIClient) process(ctx context.Context, req Request, argv []string, turn func(*cliWire) (cliTurnResult, error)) (result cliTurnResult, err error) {
	if c.StartAgent == nil {
		return result, cliUnavailable(c.Provider, "missing process launcher")
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	input, output, stop, err := c.StartAgent(child, req.CLI.Dir, argv, cliEnvironment())
	if err != nil {
		if stop != nil {
			err = errors.Join(err, stop())
		}
		if input != nil {
			err = errors.Join(err, input.Close())
		}
		if output != nil {
			err = errors.Join(err, output.Close())
		}
		if ctx.Err() != nil {
			return result, errors.Join(ctx.Err(), err)
		}
		return result, errors.Join(cliUnavailable(c.Provider, err.Error()), err)
	}
	wire := &cliWire{reader: bufio.NewReader(output), encoder: json.NewEncoder(input), activity: make(chan struct{}, 1)}
	done := make(chan struct{})
	var turnErr error
	go func() { result, turnErr = turn(wire); close(done) }()
	err = cliWait(ctx, req.CLI.IdleTimeout, wire.activity, done)
	cancel()
	// Close both owned pipes even when the launcher fails to collect the process.
	stopErr := stop()
	pipeErr := errors.Join(cliClose(input), cliClose(output))
	<-done
	var stopped *CLIStopError
	cleanupErr := stopErr
	if errors.As(stopErr, &stopped) {
		cleanupErr = stopped.Cause
	}
	cleanupErr = errors.Join(cleanupErr, pipeErr)
	stopErr = errors.Join(stopErr, pipeErr)
	if cleanupErr != nil {
		result.retry = false
	}
	if ctx.Err() != nil {
		return result, errors.Join(ctx.Err(), stopErr)
	}
	if err != nil {
		result.retry = false
	} else {
		err = turnErr
	}
	if err != nil {
		return result, cliProcessError(c.Provider, err, stopErr)
	}
	if cleanupErr != nil {
		return result, errors.Join(cliUnavailable(c.Provider, cleanupErr.Error()), cleanupErr)
	}
	return result, nil
}

func cliClose(pipe io.Closer) error {
	err := pipe.Close()
	if errors.Is(err, os.ErrClosed) || errors.Is(err, io.ErrClosedPipe) {
		return nil
	}
	return err
}

func cliProcessError(provider string, err, stopErr error) error {
	if observerFailed(err) {
		return errors.Join(err, stopErr)
	}
	var unsupported *ErrModelUnsupported
	var quota *ErrQuotaReached
	if errors.As(err, &unsupported) || errors.As(err, &quota) {
		return errors.Join(err, stopErr)
	}
	return errors.Join(cliUnavailable(provider, err.Error()), stopErr)
}

func cliWait(ctx context.Context, idle time.Duration, activity <-chan struct{}, done <-chan struct{}) error {
	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errors.New("CLI output idle timeout")
		case <-activity:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(idle)
		}
	}
}
