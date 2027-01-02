package conversation

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
)

// SetMode changes one conversation's mode, and ends its planning.
func (e *Engine) SetMode(id, mode string) error {
	if !permission.ValidMode(mode) {
		return lang.Errorf("알 수 없는 권한 모드")
	}
	e.mu.Lock()
	l := e.active[id]
	after := func() {}
	var err error
	if l != nil {
		l.mu.Lock()
		after, err = l.setMode(mode)
		l.mu.Unlock()
	} else if err = e.Store.SetConversationMode(id, mode); mode == "full" {
		after = func() { e.fullLeave(id) }
	}
	e.mu.Unlock()
	if err == nil {
		after()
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
		req.Answered = req.Preferred
		if req.Preferred.Provider != t.Provider || req.Preferred.Model != t.Model {
			req.Preferred = codex.Destination{}
		}
		req.ReadOnly = m.l.reads() != nil
		var res codex.Response
		if res, err = p.Exchange(ctx, req, m.l.answering(run)); err == nil || ctx.Err() != nil {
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
	if err := e.setModel(id, t); err != nil {
		return err
	}
	return e.Attend(id)
}

func (e *Engine) setModel(id string, t config.ChatTarget) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if c.Planning || c.Side {
		if err := checkHeld(t); err != nil {
			return err
		}
	}
	if t.Delegate == nil {
		t.Delegate = c.Model.Delegate // A model swap keeps the conversation's choice whether the work model is used.
	}
	if err = e.Store.SetConversationModel(id, t); err != nil {
		return err
	}
	if c.Resumes != "" && (c.Model.Provider != t.Provider || c.Model.Model != t.Model) { // It waited for the accounts of the other one.
		if err = e.Store.SetResume(id, ""); err != nil {
			return err
		}
	}
	if l := e.active[id]; l != nil {
		l.model, l.answered = t, codex.Destination{}
	}
	if c.Model.Provider == "" || c.Model.Provider == t.Provider {
		return nil
	}
	return e.notice(id, lang.Say("사람이 대화 모델을 %s/%s(%s)에서 %s/%s(%s)로 바꿈 · 말과 도구 결과는 이어지고, %s의 추론 기록은 %s에 넘어가지 않음",
		c.Model.Provider, c.Model.Model, c.Model.Effort, t.Provider, t.Model, t.Effort, c.Model.Provider, t.Provider), nil)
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
	var invalid []map[string]any
	for _, rule := range r.Invalid {
		invalid = append(invalid, map[string]any{"entry": rule.Entry, "raw": rule.Raw, "reason": rule.Reason.Error()})
	}
	return map[string]any{"rules": r.List(), "invalid": invalid}, nil
}

func (e *Engine) AddRule(rule permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Add(rule) })
}
func (e *Engine) DeleteRule(n int, expected permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Delete(n, expected) })
}
