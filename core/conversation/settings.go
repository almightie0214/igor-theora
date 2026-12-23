package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// SetMode changes one conversation's mode.
func (e *Engine) SetMode(id, mode string) error {
	if !permission.ValidMode(mode) {
		return lang.Errorf("알 수 없는 권한 모드")
	}
	e.mu.Lock()
	l := e.active[id]
	if l != nil {
		l.mu.Lock()
	}
	var boxes []*shellBox
	var x *executor
	err := e.Store.SetConversationMode(id, mode)
	if l != nil {
		if err == nil {
			l.mode = mode
			if mode == "full" && l.exec != nil {
				x = l.exec
				boxes = x.detachAllLocked()
			}
		}
		l.mu.Unlock()
	}
	e.mu.Unlock()
	if x != nil {
		x.closeBoxes(boxes)
	}
	if err == nil && mode == "full" {
		if cleanup := e.releaseRepos(id); cleanup != nil {
			e.recordSandboxNotice(id, "저장소 쓰기 권한 회수 실패: "+cleanup.Error(), e.access.cleanupTickets(cleanup)...)
		}
	}
	return err
}

// chatModel reads the conversation's model at each call, so a change applies to the next call.
type chatModel struct{ l *live }

func (m chatModel) bind() (session.Provider, config.ChatTarget, error) {
	e := m.l.Engine
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.providerErr != nil {
		return nil, m.l.model, e.providerErr
	}
	if e.chatModels == nil {
		return nil, m.l.model, lang.Errorf("provider: 역할 설정 없음")
	}
	p, err := e.chatModels(m.l.model)
	return p, m.l.model, err
}

// Exchange starts with the selected model and uses only explicit assistant fallbacks.
func (m chatModel) Exchange(ctx context.Context, req codex.Request, run provider.RunCLI) (codex.Response, error) {
	p, t, err := m.bind()
	if err == nil {
		if req.Preferred.Provider != t.Provider || req.Preferred.Model != t.Model {
			req.Preferred = codex.Destination{}
		}
		var res codex.Response
		if res, err = p.Exchange(ctx, req, run); err == nil || ctx.Err() != nil {
			return res, err
		}
		return res, fmt.Errorf("%s/%s: %w", t.Provider, t.Model, err)
	}
	return codex.Response{}, err
}
func (m chatModel) Window(ctx context.Context, provider, model string) (int, error) {
	p, _, err := m.bind()
	if err != nil {
		return 0, err
	}
	return p.Window(ctx, provider, model)
}
func (m chatModel) RefreshWindow(ctx context.Context, provider, model string) (int, int, error) {
	p, _, err := m.bind()
	if err != nil {
		return 0, 0, err
	}
	return p.RefreshWindow(ctx, provider, model)
}

// SetModel changes the conversation's model from its next model call. Another provider
// cannot read the previous provider's reasoning, so the conversation says so.
func (e *Engine) SetModel(id string, t config.ChatTarget) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if err = e.Store.SetConversationModel(id, t); err != nil {
		return err
	}
	if l := e.active[id]; l != nil {
		l.model = t
	}
	if c.Model.Provider == "" || c.Model.Provider == t.Provider {
		return nil
	}
	line := fmt.Sprintf("사람이 대화 모델을 %s/%s(%s)에서 %s/%s(%s)로 바꿈 · 말과 도구 결과는 이어지고, %s의 추론 기록은 %s에 넘어가지 않음",
		c.Model.Provider, c.Model.Model, c.Model.Effort, t.Provider, t.Model, t.Effort, c.Model.Provider, t.Provider)
	return e.Store.ConversationEvent(id, "notice", "turn", line, map[string]string{"text": line})
}
func (e *Engine) loadRules() (*permission.Rules, error) {
	if e.rules != nil {
		return e.rules, nil
	}
	r, err := permission.Load(e.Home, e.Profile)
	if err == nil {
		e.rules = r
	}
	return r, err
}
func (e *Engine) changeRule(edit func(*permission.Rules) error) error {
	e.settings.Lock()
	defer e.settings.Unlock()
	r, err := permission.Load(e.Home, e.Profile)
	if err != nil {
		return err
	}
	if err = edit(r); err != nil {
		return err
	}
	if err = r.Save(); err != nil {
		return err
	}
	e.rules = r
	return nil
}
func (e *Engine) Permissions() (any, error) {
	e.settings.Lock()
	defer e.settings.Unlock()
	r, err := e.loadRules()
	if err != nil {
		return nil, err
	}
	return map[string]any{"rules": r.List(), "invalid": r.Invalid}, nil
}

// Allowed is what the person let this conversation do. A rule still in force carries its place in the rule list.
type Allowed struct {
	store.Allowance
	Rule *permission.Rule `json:"rule,omitempty"`
	N    int              `json:"n,omitempty"`
}

func (e *Engine) Allowed(id string) ([]Allowed, error) {
	rows, err := e.Store.Allowances(id)
	if err != nil {
		return nil, err
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	r, err := e.loadRules()
	if err != nil {
		return nil, err
	}
	rules := r.List()
	list := []Allowed{}
	for _, row := range rows {
		a := Allowed{Allowance: row}
		if err := json.Unmarshal(row.Rule, &a.Rule); err != nil {
			return nil, err
		}
		if a.Rule != nil {
			a.N = slices.IndexFunc(rules, func(rule permission.Rule) bool { return rule.Same(*a.Rule) })
			if a.N < 0 || slices.ContainsFunc(list, func(other Allowed) bool { return other.Rule != nil && other.N == a.N }) {
				continue
			}
			a.Rule = &rules[a.N]
		}
		list = append(list, a)
	}
	return list, nil
}
func (e *Engine) AddRule(rule permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Add(rule) })
}
func (e *Engine) DeleteRule(n int, expected permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Delete(n, expected) })
}

func (e *Engine) SetSandboxIdleSeconds(seconds int64) error {
	if seconds < 1 || seconds > math.MaxInt64/int64(time.Second) {
		return lang.Errorf("대기 시간은 1초 이상이어야 합니다")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.Store.SetSandboxIdleSeconds(seconds); err != nil {
		return err
	}
	e.idleSeconds.Store(seconds)
	for _, l := range e.active {
		l.mu.Lock()
		if x := l.exec; x != nil {
			for _, b := range x.boxes {
				if b.timer != nil {
					b.disarm()
					x.armLocked(b)
				}
			}
		}
		l.mu.Unlock()
	}
	return nil
}
