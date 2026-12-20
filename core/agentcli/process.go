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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type Command struct {
	Provider       codex.Provider
	Home, Revision string
}

func (c Command) command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command(c.Provider.Command, args...)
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

func (e failure) Error() string { return fmt.Sprintf("ACP 오류 %d: %s", e.Code, e.Message) }
func (e *failure) classify() error {
	msg := strings.ToLower(e.Message + " " + string(e.Data))
	includes := func(terms ...string) bool {
		for _, s := range terms {
			if strings.Contains(msg, s) {
				return true
			}
		}
		return false
	}
	switch {
	case e.Code == 429 || includes("quota", "rate limit", "rate_limit", "resource_exhausted", "usage limit", "usage_limit", "429"):
		q, _ := parseQuota(e.Data)
		return &codex.ErrQuotaReached{Body: "CLI 구독 한도 소진", Quota: q}
	case e.Code == -32000 || e.Code == 401 || e.Code == 403 || includes("authentication required", "unauthenticated", "unauthorized", "login required", "not logged in", "invalid token", "token expired"):
		return &codex.ErrProviderRejected{Status: 401, Body: "CLI 로그인이 필요합니다"}
	case includes("model not found", "unsupported model", "unknown model"):
		return &codex.ErrModelUnsupported{Body: e.Message}
	}
	return e
}

type client struct {
	ctx     context.Context
	writer  *json.Encoder
	reader  *bufio.Scanner
	sendMu  sync.Mutex
	busy    atomic.Bool
	session atomic.Pointer[string]
	seq     int
	turn    *Turn
	active  bool
	pending map[string]ToolCall
	resp    codex.Response
	text    strings.Builder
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
	if sid := c.session.Load(); sid != nil {
		timer := time.AfterFunc(300*time.Millisecond, stop)
		defer timer.Stop()
		if c.send(object{"method": "session/cancel", "params": object{"sessionId": *sid}}) == nil {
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
	exit, err := sandbox.StartManaged(life, proc, cmp.Or(stall, 30*time.Second), &c.busy)
	r.Close()
	w.Close()
	if err != nil {
		return fmt.Errorf("%w: %s 실행 실패: %w", codex.ErrProviderUnavailable, cmd.Provider.ID, err)
	}
	finished, watched := make(chan struct{}), make(chan struct{})
	go func() { defer close(watched); c.watch(stop, finished) }()
	err = fn(c)
	close(finished)
	stop()
	result := <-exit
	<-watched
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if errors.Is(err, io.EOF) {
		err = fmt.Errorf("%s 응답 도중 종료: %w", cmd.Provider.ID, errors.Join(err, result.Err))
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
	for c.reader.Scan() {
		var msg packet
		if err := json.Unmarshal(c.reader.Bytes(), &msg); err != nil || msg.JSONRPC != "2.0" {
			return fmt.Errorf("%s: 잘못된 ACP 응답", method)
		}
		if msg.Method != "" {
			if err := c.incoming(msg); err != nil {
				return err
			}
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
	if err := c.reader.Err(); err != nil {
		return err
	}
	return io.EOF
}
