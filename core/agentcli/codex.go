package agentcli

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (cmd Command) codexServer(ctx context.Context, stall time.Duration, fn func(*client) error) error {
	c := &client{ctx: ctx}
	c.codex = &codexStream{client: c, hostCalls: make(map[string]string)}
	return c.connect(cmd, "", stall, func(c *client) error {
		info := object{"name": "theora", "title": "Theora", "version": "1.0.0"}
		if err := c.call("initialize", object{"clientInfo": info}, nil); err != nil {
			return err
		}
		if err := c.send(object{"method": "initialized", "params": object{}}); err != nil {
			return err
		}
		return fn(c)
	})
}

func (c *client) codexAccount() (string, error) {
	var result struct{ Account *struct{ Type, Email string } }
	if err := c.call("account/read", object{"refreshToken": false}, &result); err != nil {
		return "", err
	}
	if result.Account == nil || result.Account.Type != "chatgpt" {
		return "", &codex.ErrProviderRejected{Status: 401, Body: lang.Say("Codex에서 ChatGPT 구독 계정으로 로그인하세요")}
	}
	return result.Account.Email, nil
}

func (c *client) codexModels(models map[string]codex.Model) error {
	params := object{"includeHidden": false}
	seen := map[string]bool{}
	for {
		var page struct {
			NextCursor string
			Data       []struct {
				ID, Model                 string
				Hidden, IsDefault         bool
				SupportedReasoningEfforts []struct{ ReasoningEffort string }
				ServiceTiers              []struct{ ID string }
			}
		}
		if err := c.call("model/list", params, &page); err != nil {
			return err
		}
		for _, m := range page.Data {
			name := cmp.Or(m.Model, m.ID)
			if name == "" || m.Hidden {
				continue
			}
			model := codex.Model{Efforts: []string{}, ServiceTiers: []string{}}
			if m.IsDefault {
				model.Rank = 1
			}
			for _, option := range m.SupportedReasoningEfforts {
				if option.ReasoningEffort != "" {
					model.Efforts = append(model.Efforts, option.ReasoningEffort)
				}
			}
			for _, tier := range m.ServiceTiers {
				if tier.ID != "" {
					model.ServiceTiers = append(model.ServiceTiers, tier.ID)
				}
			}
			models[name] = model
		}
		if page.NextCursor == "" {
			if len(models) == 0 {
				return lang.Errorf("Codex 모델 목록이 비었습니다")
			}
			return nil
		}
		if seen[page.NextCursor] {
			return lang.Errorf("Codex 모델 목록 페이지 반복")
		}
		seen[page.NextCursor] = true
		params["cursor"] = page.NextCursor
	}
}

type codexWindow struct {
	UsedPercent        *float64
	WindowDurationMins int
	ResetsAt           int64
}

type codexBucket struct {
	LimitID, NormalModelSlug string
	Primary, Secondary       codexWindow
	Credits                  struct{ Balance string }
}

type codexLimits struct {
	RateLimits          codexBucket
	RateLimitsByLimitID map[string]codexBucket
}

func (limits codexLimits) quota() (codex.Quota, error) {
	var q codex.Quota
	buckets := limits.RateLimitsByLimitID
	if len(buckets) == 0 {
		buckets = map[string]codexBucket{limits.RateLimits.LimitID: limits.RateLimits}
	}
	for _, id := range slices.Sorted(maps.Keys(buckets)) {
		b := buckets[id]
		q.Credits = cmp.Or(q.Credits, b.Credits.Balance)
		for i, w := range []codexWindow{b.Primary, b.Secondary} {
			if w.UsedPercent == nil {
				continue
			}
			label := []string{"기본", "추가"}[i]
			switch n := w.WindowDurationMins; {
			case n <= 0:
			case n%1440 == 0:
				label = fmt.Sprintf("%d일", n/1440)
			case n%60 == 0:
				label = fmt.Sprintf("%d시간", n/60)
			default:
				label = fmt.Sprintf("%d분", n)
			}
			if id != "" && id != "codex" {
				label += " · " + cmp.Or(b.NormalModelSlug, id)
			}
			window := codex.QuotaWindow{Label: label, UsedPercent: *w.UsedPercent}
			if w.ResetsAt > 0 {
				window.ResetsAt = time.Unix(w.ResetsAt, 0).UTC()
			}
			q.Windows = append(q.Windows, window)
		}
	}
	if q.Credits == "" && len(q.Windows) == 0 {
		return q, codex.ErrQuotaFormat
	}
	return q, nil
}

// hostToolTimeout is a year: long enough that Codex never ends a Theora call on its own clock.
const hostToolTimeout = 365 * 24 * time.Hour

func (cmd Command) runCodex(ctx context.Context, t Turn) (resp codex.Response, err error) {
	err = cmd.codexServer(ctx, t.Stall, func(c *client) (err error) {
		if _, err = c.codexAccount(); err != nil {
			return err
		}
		c.turn = &t
		// Require an approval for writes even inside the project. The host
		// applies each role's stricter rules before allowing a single action.
		params := object{"model": t.Request.Model, "cwd": t.Dir, "developerInstructions": t.Request.Instructions,
			"approvalPolicy": "untrusted", "approvalsReviewer": "user", "sandbox": "read-only"}
		if tier := t.Request.ServiceTier; tier != "" && tier != "default" {
			params["serviceTier"] = tier
		} else {
			params["serviceTier"] = nil
		}
		if len(t.Tools) != 0 {
			h, err := c.host(t.Invoke)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, h.stop()) }()
			// Codex ends any MCP call after 60 seconds by default. A Theora tool may rightly wait
			// longer (a question card waits for the person); Theora stops only calls without progress.
			server := object{"url": h.address, "http_headers": object{"Authorization": h.authorization}, "required": true, "tool_timeout_sec": hostToolTimeout.Seconds()}
			params["config"] = object{"mcp_servers": object{"theora": server}}
		}
		if err = c.codex.openThread(params, t.Resume); err != nil {
			return err
		}
		resp, err = c.codex.run(params["serviceTier"])
		return err
	})
	return resp, err
}

func (s *codexStream) openThread(params object, resume string) error {
	var result struct{ Thread struct{ ID string } }
	if resume != "" {
		params["threadId"] = resume
		params["excludeTurns"] = true
		err := s.call("thread/resume", params, &result)
		if err == nil {
			if result.Thread.ID != resume {
				return lang.Errorf("Codex 재개 스레드 ID 불일치")
			}
			s.thread, s.resumed = resume, true
			return nil
		}
		f, ok := errors.AsType[*failure](err)
		if !sessionUnavailable(err) && (!ok || !strings.Contains(strings.ToLower(f.Message), "no rollout found")) {
			return err
		}
		delete(params, "threadId")
		delete(params, "excludeTurns")
	}
	if err := s.call("thread/start", params, &result); err != nil {
		return err
	}
	s.thread = result.Thread.ID
	if s.thread == "" {
		return lang.Errorf("Codex 스레드 ID 누락")
	}
	return nil
}

func (t Turn) codexInput(resumed bool) ([]object, error) {
	var blocks []object
	text := func(s string) {
		if s != "" {
			blocks = append(blocks, object{"type": "text", "text": s, "text_elements": []object{}})
		}
	}
	for _, item := range t.input(resumed) {
		switch item.Kind {
		case "message":
			if item.Role == "assistant" {
				item.Text = lang.Say("[이전 답변]") + " " + item.Text
			}
			text(item.Text)
			for _, img := range item.Images {
				blocks = append(blocks, object{"type": "image", "url": "data:" + img.Mime + ";base64," + base64.StdEncoding.EncodeToString(img.Data)})
			}
			for _, f := range item.Files {
				if f.Mime != codex.MimeText {
					return nil, &codex.ErrRequestRejected{Status: 415, Body: lang.Say("Codex PDF 입력 미지원")}
				}
				text(f.Text())
			}
		case "function_call":
			text(lang.Say("[도구 호출]") + " " + item.Name + " " + item.Arguments)
		case "function_call_output":
			text(lang.Say("[도구 결과]") + " " + item.Output)
		}
	}
	return blocks, nil
}
