package agentcli

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Command struct {
	Provider       codex.Provider
	Home, Revision string
}

func (c Command) command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command(c.Provider.Command, args...)
	if c.Provider.ID == "codex-cli" {
		// Start all Codex commands from the installation, not the caller's
		// project. In particular npm's Windows shim looks up node in cwd.
		install := filepath.Dir(cmd.Path)
		cmd = codexLauncher(cmd)
		cmd.Dir = install
		env := []string{"CODEX_HOME=" + c.Home}
		for _, entry := range cmd.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			switch strings.ToUpper(key) {
			case "CODEX_HOME", "OPENAI_API_KEY", "CODEX_API_KEY", "OPENAI_BASE_URL", "CODEX_THREAD_ID", "CODEX_INTERNAL_ORIGINATOR_OVERRIDE", "CODEX_AUTH_JSON":
				continue
			}
			env = append(env, entry)
		}
		cmd.Env = env
		return cmd
	}
	cmd.Dir = dir
	if c.Provider.ID == "claude-cli" {
		// Inherited API credentials would take precedence over this subscription.
		env := []string{"CLAUDE_CONFIG_DIR=" + c.Home}
		for _, entry := range cmd.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			switch strings.ToUpper(key) {
			case "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY":
				continue
			}
			env = append(env, entry)
		}
		cmd.Env = env
	}
	if c.Provider.ID == "grok-cli" {
		cmd.Env = append(cmd.Environ(), "GROK_HOME="+c.Home)
	}
	if c.Provider.ID == "muse-cli" {
		// An API key would take precedence over the subscription and be charged by the token.
		env := []string{}
		for _, entry := range cmd.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if strings.ToUpper(key) == "META_API_KEY" {
				continue
			}
			env = append(env, entry)
		}
		cmd.Env = env
	}
	return cmd
}

type packet struct {
	JSONRPC            string
	ID, Params, Result json.RawMessage
	Method             string
	Error              *failure
}
type failure struct {
	Code    int
	Message string
	Data    json.RawMessage
}

func (e failure) Error() string { return lang.Say("프로그램 오류 %d: %s", e.Code, e.Message) }

// Only accept a numeric status in an HTTP diagnostic or a status field.
// Session IDs, request IDs and token counts are not status codes.
var cliHTTPStatus = regexp.MustCompile(`(?:\b(?:http(?:/[0-9.]+)?|status(?: code)?|api error)(?:\s*:\s*|\s+)|"(?:httpstatuscode|status_?code|status|code)"\s*:\s*"?)([1-5][0-9]{2})\b`)

func failureStatus(code int, lower string) int {
	if code >= 100 && code <= 599 {
		return code
	}
	if m := cliHTTPStatus.FindStringSubmatch(lower); m != nil {
		status, _ := strconv.Atoi(m[1])
		return status
	}
	return 0
}

func (e *failure) classify() error {
	msg := strings.ToLower(e.Message + " " + string(e.Data))
	status := failureStatus(e.Code, msg)
	includes := func(terms ...string) bool {
		for _, s := range terms {
			if strings.Contains(msg, s) {
				return true
			}
		}
		return false
	}
	switch {
	case status == 403:
		return &codex.ErrProviderRejected{Status: 403, Body: lang.Say("프로그램 계정 접근이 거부되었습니다")}
	case status == 401:
		return &codex.ErrProviderRejected{Status: 401, Body: lang.Say("프로그램에 로그인이 필요합니다")}
	case status == 429 || includes("quota", "rate limit", "rate_limit", "resource_exhausted", "usage limit", "usage_limit", "usagelimitexceeded", "ratelimitexceeded", "spendlimitexceeded", "too many requests"):
		q, _ := parseQuota(e.Data)
		return &codex.ErrQuotaReached{Body: lang.Say("구독 한도 소진"), Quota: q}
	case e.Code == -32000 || includes("authentication required", "unauthenticated", "unauthorized", "login required", "not logged in", "log in to muse", "invalid token", "token expired"):
		return &codex.ErrProviderRejected{Status: 401, Body: lang.Say("프로그램에 로그인이 필요합니다")}
	case includes("model not found", "unsupported model", "unknown model", "modelnotfound"):
		return &codex.ErrModelUnsupported{Body: e.Message}
	}
	return e
}

type client struct {
	ctx context.Context
	// alive also ends with the CLI's process: whatever it asked has nobody to read the answer then.
	alive     context.Context
	writer    *json.Encoder
	reader    *bufio.Scanner
	sendMu    sync.Mutex
	busy      atomic.Bool
	session   atomic.Pointer[string]
	interrupt atomic.Pointer[object]
	codex     *codexStream
	seq       int
	turn      *Turn
	active    bool
	agy       bool
	agyHost   *host
	// The agy host owns the transcript during Invoke, not the stdout reader.
	invoking    bool
	afterInvoke []func() error
	deliveryErr error
	pending     map[string]ToolCall
	resp        codex.Response
	text        strings.Builder
	thinking    codex.Thinking
	// The agent began another message since the last words; the next words start a new paragraph.
	split bool
	// The words last handed over before a tool call.
	said string
	// Serialize callbacks from HTTP MCP and stdio on the session's transcript.
	callbacks sync.Mutex
}

func (c *client) send(msg object) error {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	msg["jsonrpc"] = "2.0"
	return c.writer.Encode(msg)
}

// Cancellation must also break blocked pipe writes and agents ignoring cancel.
func (c *client) watch(stop context.CancelFunc, finished <-chan struct{}) {
	select {
	case <-finished:
		return
	case <-c.ctx.Done():
	}
	cancel := c.interrupt.Load()
	if sid := c.session.Load(); sid != nil {
		cancel = &object{"method": "session/cancel", "params": object{"sessionId": *sid}}
	}
	if cancel != nil {
		timer := time.AfterFunc(300*time.Millisecond, stop)
		defer timer.Stop()
		if c.send(*cancel) == nil {
			select {
			case <-finished:
			case <-time.After(250 * time.Millisecond):
			}
		}
	}
	stop()
}

func (cmd Command) connect(ctx context.Context, dir string, stall time.Duration, fn func(*client) error) error {
	return (&client{ctx: ctx}).connect(cmd, dir, stall, fn)
}

func (c *client) connect(cmd Command, dir string, stall time.Duration, fn func(*client) error) (err error) {
	ctx := c.ctx
	if err = ctx.Err(); err != nil {
		return err
	}
	proc := cmd.command(dir, cmd.Provider.Args...)
	r, input, err := os.Pipe()
	if err != nil {
		return err
	}
	defer input.Close()
	output, w, err := os.Pipe()
	if err != nil {
		r.Close()
		return err
	}
	defer output.Close()
	proc.Stdin = r
	proc.Stdout = w
	c.writer, c.reader, c.pending = json.NewEncoder(input), bufio.NewScanner(output), map[string]ToolCall{}
	c.reader.Buffer(nil, 32<<20)
	life, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	exit, err := sandbox.StartManaged(life, proc, cmp.Or(stall, 30*time.Second), &c.busy, 0)
	r.Close()
	w.Close()
	if err != nil {
		return lang.Errorf("%w: %s 실행 실패: %w", codex.ErrProviderUnavailable, cmd.Provider.ID, err)
	}
	alive, gone := context.WithCancel(ctx)
	c.alive = alive
	var result sandbox.ManagedExit
	finished, watched, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() { defer close(watched); c.watch(stop, finished) }()
	go func() { defer close(exited); defer gone(); result = <-exit }()
	err = fn(c)
	close(finished)
	stop()
	<-exited
	<-watched
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if errors.Is(err, io.EOF) {
		err = lang.Errorf("%s 응답 도중 종료: %w", cmd.Provider.ID, errors.Join(err, result.Err))
	}
	return errors.Join(err, result.Cleanup)
}

func (c *client) call(method string, params object, result any) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	c.seq++
	if err := c.send(object{"id": c.seq, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		msg, err := c.next()
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		if msg.Method != "" {
			continue
		}
		if string(msg.ID) != strconv.Itoa(c.seq) {
			continue
		}
		if msg.Error != nil {
			return msg.Error.classify()
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(msg.Result, result)
	}
}

func (c *client) next() (packet, error) {
	var msg packet
	if !c.reader.Scan() {
		if err := c.reader.Err(); err != nil {
			return msg, err
		}
		return msg, io.EOF
	}
	// Codex app-server omits the version field on its JSON-RPC packets.
	if json.Unmarshal(c.reader.Bytes(), &msg) != nil || msg.JSONRPC != "2.0" && (c.codex == nil || msg.JSONRPC != "") {
		return msg, lang.Errorf("잘못된 프로그램 응답")
	}
	if msg.Method == "" {
		return msg, nil
	}
	if c.codex != nil {
		c.callbacks.Lock()
		defer c.callbacks.Unlock()
		return msg, c.codex.handle(msg)
	}
	return msg, c.incoming(msg)
}
