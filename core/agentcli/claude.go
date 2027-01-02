package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

const turnPrefix = ".theora-turn-"

// CleanupError must still reach the conversation when a turn is interrupted.
// Do not unwrap a provider error here: retrying would hide the cleanup failure.
type CleanupError struct{ error }

// Only sweep orphaned prompts while no other turn is using this account.
// Keep the files under the protected, sandbox-denied account root, never cwd.
func (cmd Command) leaseTurns(ctx context.Context) (func() error, error) {
	path := filepath.Join(cmd.Home, ".theora-turns.lock")
	release, idle, err := fileio.TryLockFile(path)
	if err != nil {
		return nil, err
	}
	if idle {
		entries, err := os.ReadDir(cmd.Home)
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), turnPrefix) {
				err = errors.Join(err, fileio.RemoveAll(filepath.Join(cmd.Home, e.Name())))
			}
		}
		if err = errors.Join(err, release()); err != nil {
			return nil, err
		}
	}
	return fileio.LockFile(ctx, path, false)
}

func (cmd Command) runClaude(ctx context.Context, t Turn) (resp codex.Response, err error) {
	release, err := cmd.leaseTurns(ctx)
	if err != nil {
		return resp, err
	}
	defer func() { err = errors.Join(err, release()) }()
	dir, err := os.MkdirTemp(cmd.Home, turnPrefix)
	if err != nil {
		return resp, err
	}
	defer func() {
		if e := fileio.RemoveAll(dir); e != nil {
			err = &CleanupError{lang.Errorf("Claude Code 임시 파일 정리 실패: %s: %w", dir, e)}
		}
	}()
	c := &client{ctx: ctx, turn: &t}
	stream := claudeStream{client: c}
	h, err := c.host(stream.invoke)
	if err != nil {
		return resp, err
	}
	defer func() { err = errors.Join(err, h.stop()) }()
	mcp := filepath.Join(dir, "mcp-host.json")
	system := filepath.Join(dir, "instructions.txt")
	server := object{"type": "http", "url": h.address, "headers": object{"Authorization": h.authorization}}
	data, err := json.Marshal(object{"mcpServers": object{"theora": server}})
	if err != nil {
		return resp, err
	}
	if err = os.WriteFile(mcp, data, 0600); err != nil {
		return resp, err
	}
	if err = os.WriteFile(system, []byte(t.Request.Instructions), 0600); err != nil {
		return resp, err
	}
	settings, err := json.Marshal(object{"disableAllHooks": true, "permissions": object{"ask": []string{"mcp__theora"}}, "showThinkingSummaries": t.Request.Thoughts})
	if err != nil {
		return resp, err
	}
	cmd.Provider.Args = []string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--include-partial-messages", "--permission-prompts", "host", "--permission-prompt-tool", "stdio",
		// Empty built-ins alone do not suppress @file expansion. Deny native
		// reads from the filesystem root, keeping user and handoff text literal.
		"--tools", "", "--disallowedTools", "Read(//**)", "--strict-mcp-config", "--mcp-config", mcp,
		// Theora's instructions are the whole system prompt, as on a direct API call. Claude Code's
		// default prompt guides its own tools, which are off here, and pulled replies toward English.
		"--system-prompt-file", system, "--system-prompt-snapshot", "off", "--model", t.Request.Model,
		"--setting-sources", "user", "--settings", string(settings), "--disable-slash-commands",
	}
	if t.Request.Effort != "" {
		cmd.Provider.Args = append(cmd.Provider.Args, "--effort", t.Request.Effort)
	}
	if t.Resume != "" {
		cmd.Provider.Args = append(cmd.Provider.Args, "--resume", t.Resume)
	}
	err = c.connect(cmd, t.Dir, t.Stall, func(c *client) error {
		c.callbacks.Lock()
		c.active = true
		c.callbacks.Unlock()
		defer c.listen()()
		defer func() { c.callbacks.Lock(); c.active = false; c.callbacks.Unlock() }()
		msg := object{"type": "user", "session_id": t.Resume, "parent_tool_use_id": nil, "message": object{"role": "user", "content": t.claudeContent()}}
		if err := c.writer.Encode(msg); err != nil {
			return err
		}
		return stream.read()
	})
	if err != nil {
		c.resp.Status = "failed"
		c.resp.ExternalSession = ""
	}
	return c.resp, err
}

func (t Turn) claudeContent() []object {
	var blocks []object
	text := func(s string) {
		if s != "" {
			blocks = append(blocks, object{"type": "text", "text": s})
		}
	}
	for _, item := range t.input(t.Resume != "") {
		switch item.Kind {
		case "message":
			if item.Role == "assistant" {
				item.Text = lang.Say("[이전 답변]") + " " + item.Text
			}
			blocks = append(blocks, claude.UserBlocks(item)...)
		case "function_call":
			text(lang.Say("[도구 호출]") + " " + item.Name + " " + item.Arguments)
		case "function_call_output":
			text(lang.Say("[도구 결과]") + " " + item.Output)
		}
	}
	return blocks
}
