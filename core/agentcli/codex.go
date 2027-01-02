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
	c.codex = &codexStream{client: c}
	return c.connect(cmd, "", stall, func(c *client) error {
		info := object{"name": "theora", "title": "Theora", "version": "1.0.0"}
		if err := c.call("initialize", object{"clientInfo": info, "capabilities": object{"experimentalApi": true}}, nil); err != nil {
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

// App-server reserves mcp__ for its own servers. Keep the same length for
// names at the protocol limit; permissions and transcripts use the original.
func dynamicName(name string) string {
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		return "ext__" + rest
	}
	return name
}

// A dynamic-only thread has neither local environments nor MCP servers. Never
// submit the transcript until app-server confirms that it applied the policy.
func (s *codexStream) openThread(t Turn, tier any) error {
	tools := make([]object, 0, len(t.Tools))
	for _, spec := range t.Tools {
		tools = append(tools, object{"name": dynamicName(spec.Name), "description": spec.Description, "inputSchema": spec.Parameters, "deferLoading": false})
	}
	params := object{"model": t.Request.Model, "cwd": t.Dir, "serviceTier": tier,
		"approvalPolicy": "untrusted", "approvalsReviewer": "user", "sandbox": "read-only",
		"isolatedDynamicTools": true, "dynamicTools": tools, "ephemeral": true, "environments": []object{},
		"baseInstructions": t.Request.Instructions, "developerInstructions": lang.Say("제공된 Theora 도구만 사용하세요.")}
	var result struct {
		Thread               struct{ ID string }
		IsolatedDynamicTools bool
	}
	err := s.call("thread/start", params, &result)
	if e, ok := errors.AsType[*failure](err); ok && e.Code == -32602 || err == nil && !result.IsolatedDynamicTools {
		return errors.Join(lang.Errorf("Codex CLI가 Theora 도구만 사용하도록 설정되지 않았습니다. Codex CLI를 업데이트하세요: %w", codex.ErrProviderUnavailable), err)
	}
	if err != nil {
		return err
	}
	if result.Thread.ID == "" {
		return lang.Errorf("Codex 스레드 ID 누락")
	}
	s.thread = result.Thread.ID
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
			text(lang.Say("[도구 호출]") + " " + dynamicName(item.Name) + " " + item.Arguments)
		case "function_call_output":
			text(lang.Say("[도구 결과]") + " " + item.Output)
		}
	}
	return blocks, nil
}
