package agentcli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type Turn struct {
	Dir, Worker, Resume string
	NewItems            int
	Request             codex.Request
	Tools               []codex.ToolSpec
	Stall               time.Duration
	// The context of Invoke and Permit ends when the agent stops waiting for that call.
	Invoke  func(ctx context.Context, name, args string) (ToolResult, error)
	Permit  func(context.Context, ToolCall) (refusal string, err error)
	Running func([]ToolCall)
	Observe func(ToolCall, string) error
	// Said takes the words the agent wrote before a tool call, ahead of that call.
	Said func(string) error
	// Words signals that the person may have words to be heard now, which WordsWait tells. Leave ends the turn for them.
	Words     <-chan struct{}
	WordsWait func() bool
	Leave     func()
}

type initialization struct {
	ProtocolVersion   int
	AgentCapabilities struct {
		LoadSession         bool
		SessionCapabilities struct {
			SystemPrompt *struct{ Mode struct{ Override *struct{} } }
		}
		MCPCapabilities    struct{ HTTP bool }
		PromptCapabilities struct{ Image, EmbeddedContext bool }
	}
	Meta struct {
		ModelState     models
		ProjectTrusted *bool
	} `json:"_meta"`
}

func (c *client) initialize(grok bool) (initialization, error) {
	var v initialization
	caps := object{}
	if grok {
		caps["_meta"] = object{"x.ai/hooks": object{"blockingEvents": []string{"pre_tool_use"}}}
	}
	err := c.call("initialize", object{"protocolVersion": 1, "clientCapabilities": caps, "clientInfo": object{"name": "Theora", "version": "1"}}, &v)
	if err == nil && v.ProtocolVersion != 1 {
		err = lang.Errorf("지원하지 않는 ACP 버전 %d", v.ProtocolVersion)
	}
	return v, err
}

type sessionInfo struct {
	SessionID     string
	ConfigOptions []struct {
		ID, Category string
		Options      []modelOption
	}
	Models models
	Modes  struct{ CurrentModeID string }
}

func (s sessionInfo) option(category string) string {
	for _, o := range s.ConfigOptions {
		if o.Category == category || o.ID == category || category == "thought_level" && strings.Contains(strings.ToLower(o.ID), "effort") {
			return o.ID
		}
	}
	return ""
}
func (c *client) configure(info sessionInfo, req codex.Request) error {
	set := func(id, value string) error {
		return c.call("session/set_config_option", object{"sessionId": info.SessionID, "configId": id, "value": value}, nil)
	}
	if info.Modes.CurrentModeID != "" && info.Modes.CurrentModeID != "default" && req.Destination.Provider == "agy" {
		if err := c.call("session/set_mode", object{"sessionId": info.SessionID, "modeId": "default"}, nil); err != nil {
			return err
		}
	}
	model := info.option("model")
	if model == "" && (len(info.Models.AvailableModels) > 0 || req.Destination.Provider == "grok-cli") {
		if info.Models.CurrentModelID != req.Model {
			if err := c.call("session/set_model", object{"sessionId": info.SessionID, "modelId": req.Model}, nil); err != nil {
				return err
			}
		}
	} else if model != "" || req.Model != "default" {
		if err := set(cmp.Or(model, "model"), req.Model); err != nil {
			return err
		}
	}
	if req.Effort != "" {
		return set(cmp.Or(info.option("thought_level"), "reasoning_effort"), req.Effort)
	}
	return nil
}

func sessionUnavailable(err error) bool {
	f, ok := errors.AsType[*failure](err)
	return ok && (f.Code == -32002 || f.Code == -32601 || strings.Contains(strings.ToLower(f.Message), "not found"))
}

func (c *client) openSession(params object, resume string) (sessionInfo, bool, error) {
	var info sessionInfo
	if resume != "" {
		params["sessionId"] = resume
		err := c.call("session/load", params, &info)
		if err == nil {
			info.SessionID = resume
			return info, true, nil
		}
		if !sessionUnavailable(err) {
			return info, false, err
		}
		delete(params, "sessionId")
		info = sessionInfo{}
	}
	err := c.call("session/new", params, &info)
	return info, false, err
}

func (cmd Command) Run(ctx context.Context, t Turn, session *CodexSession) (resp codex.Response, err error) {
	if cmd.Provider.ID == "codex-cli" {
		return session.run(ctx, cmd, t)
	}
	if err := session.Close(); err != nil {
		return resp, err
	}
	switch cmd.Provider.ID {
	case "claude-cli":
		return cmd.runClaude(ctx, t)
	case "muse-cli":
		cmd.Provider.Args = append(slices.Clone(cmd.Provider.Args), "--disable-request-user-input")
	}
	err = cmd.connect(ctx, t.Dir, t.Stall, func(c *client) (err error) {
		c.turn = &t
		c.agy = cmd.Provider.ID == "agy"
		if c.agy && len(t.Tools) > 0 {
			t.Tools = append(t.Tools[:len(t.Tools):len(t.Tools)], waitSpec())
		}
		init, err := c.initialize(cmd.Provider.ID == "grok-cli")
		if err != nil {
			return err
		}
		if cmd.Provider.ID == "grok-cli" && init.Meta.ProjectTrusted != nil && !*init.Meta.ProjectTrusted {
			// Never grant project trust. Read-only prompts may still succeed.
			defer func() {
				if err != nil {
					err = lang.Errorf("Grok CLI가 작업 폴더를 신뢰하지 않습니다. 자동으로 신뢰를 허용하지 않습니다: %w", err)
				}
			}()
		}
		servers := []object{}
		if len(t.Tools) > 0 {
			h, err := c.host(t.Invoke)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, h.stop()) }()
			servers = append(servers, h.descriptor(t.Worker, init.AgentCapabilities.MCPCapabilities.HTTP))
		}
		params := t.sessionParams(init, servers)
		if !init.AgentCapabilities.LoadSession {
			t.Resume = ""
		}
		info, resumed, err := c.openSession(params, t.Resume)
		if err != nil {
			return err
		}
		if info.SessionID == "" {
			return lang.Errorf("ACP 세션 ID 누락")
		}
		c.session.Store(&info.SessionID)
		if err = c.configure(info, t.Request); err != nil {
			return err
		}
		prompt, err := t.prompt(init, resumed)
		if err != nil {
			return err
		}
		resp, err = c.prompt(info.SessionID, prompt)
		return err
	})
	return resp, err
}

func (t Turn) sessionParams(init initialization, servers []object) object {
	params := object{"cwd": t.Dir, "mcpServers": servers}
	if prompt := init.AgentCapabilities.SessionCapabilities.SystemPrompt; prompt != nil {
		mode := "append"
		if prompt.Mode.Override != nil {
			mode = "override"
		}
		params["systemPrompt"] = object{"mode": mode, "content": []object{{"type": "text", "text": t.Request.Instructions}}}
	} else if t.Request.Destination.Provider == "agy" {
		params["_meta"] = object{"antigravity": object{"systemPrompt": object{"append": t.Request.Instructions}}}
	}
	return params
}

func (t Turn) input(resumed bool) []codex.Item {
	items := t.Request.Items
	if resumed && t.NewItems > 0 && t.NewItems <= len(items) {
		return items[len(items)-t.NewItems:]
	}
	return items
}

func (t Turn) prompt(init initialization, resumed bool) ([]object, error) {
	var blocks []object
	text := func(v string) {
		if v != "" {
			blocks = append(blocks, object{"type": "text", "text": v})
		}
	}
	items := t.input(resumed)
	if !resumed && init.AgentCapabilities.SessionCapabilities.SystemPrompt == nil && t.Request.Destination.Provider != "agy" {
		text(t.Request.Instructions)
	}
	for _, item := range items {
		switch item.Kind {
		case "message":
			if item.Role == "assistant" {
				text(lang.Say("[이전 답변]") + " " + item.Text)
			} else {
				text(item.Text)
			}
			for _, image := range item.Images {
				if !init.AgentCapabilities.PromptCapabilities.Image {
					return nil, &codex.ErrRequestRejected{Status: 415, Body: lang.Say("그림 입력 미지원")}
				}
				blocks = append(blocks, object{"type": "image", "mimeType": image.Mime, "data": image.Data})
			}
			for _, f := range item.Files {
				if f.Mime == codex.MimeText {
					text(f.Text())
					continue
				}
				if !init.AgentCapabilities.PromptCapabilities.EmbeddedContext {
					return nil, &codex.ErrRequestRejected{Status: 415, Body: lang.Say("PDF 입력 미지원")}
				}
				blocks = append(blocks, object{"type": "resource", "resource": object{"uri": "file:///attachment.pdf", "mimeType": f.Mime, "blob": f.Data}})
			}
		case "function_call":
			text(lang.Say("[도구 호출]") + " " + item.Name + " " + item.Arguments)
		case "function_call_output":
			text(lang.Say("[도구 결과]") + " " + item.Output)
		}
	}
	return blocks, nil
}

func (c *client) prompt(sid string, blocks []object) (codex.Response, error) {
	var result struct {
		StopReason string
		Usage      json.RawMessage
		Meta       struct {
			Antigravity struct{ TurnUsage json.RawMessage }
		} `json:"_meta"`
	}
	c.callbacks.Lock()
	c.active = true
	c.callbacks.Unlock()
	defer c.listen()()
	err := c.call("session/prompt", object{"sessionId": sid, "prompt": blocks}, &result)
	c.callbacks.Lock()
	c.active = false
	if c.agyHost != nil {
		c.callbacks.Unlock()
		c.agyHost.endCalls()
		c.callbacks.Lock()
	}
	defer c.callbacks.Unlock()
	err = c.unfinished(errors.Join(err, c.deliveryErr))
	c.usage(result.Meta.Antigravity.TurnUsage)
	c.usage(result.Usage)
	if err == nil && result.StopReason != "end_turn" {
		f := &failure{Message: result.StopReason}
		err = f.classify()
		if err == f {
			f.Message = lang.Say("ACP 종료: %s", result.StopReason)
		}
	}
	if err == nil {
		c.resp.Status = "completed"
		c.resp.ExternalSession = sid
		c.resp.Items = c.closing("")
	} else if c.resp.Usage != (codex.Usage{}) {
		c.resp.Status = "failed"
	}
	return c.resp, err
}
