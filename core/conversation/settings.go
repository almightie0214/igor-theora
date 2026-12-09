package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
)

func (e *Engine) defaultMode() (string, error) {
	e.settings.Lock()
	defer e.settings.Unlock()
	path := filepath.Join(e.Home, "config", "console.json")
	var settings map[string]json.RawMessage
	data, err := fileio.ReadJSON(path, &settings, false)
	if errors.Is(err, os.ErrNotExist) {
		return "default", nil
	}
	if err != nil {
		return "", err
	}
	if settings == nil {
		return "", fmt.Errorf("%s: console.json에 객체가 필요함", path)
	}
	var mode string
	if raw := settings["permission_mode"]; raw != nil {
		if err := json.Unmarshal(raw, &mode); err != nil {
			start := maps.Collect(fileio.JSONMemberOffsets(data))["permission_mode"]
			return "", fmt.Errorf("%s: %w", fileio.JSONLocation(path, data, start, err), err)
		}
	}
	mode = cmp.Or(mode, "default")
	if !permission.ValidMode(mode) {
		return "", fmt.Errorf("%s: 알 수 없는 기본 권한 모드", path)
	}
	return mode, nil
}

// SetMode changes one conversation's mode and makes it the default for new conversations.
func (e *Engine) SetMode(id, mode string) error {
	if !permission.ValidMode(mode) {
		return errors.New("알 수 없는 권한 모드")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if l := e.active[id]; l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if err = e.Store.SetConversationMode(id, mode); err != nil {
		return err
	}
	if err = e.SetDefaultMode(mode); err != nil {
		return errors.Join(err, e.Store.SetConversationMode(id, c.Mode))
	}
	if l := e.active[id]; l != nil {
		l.mode = mode
	}
	return nil
}

// SetDefaultMode saves the mode new conversations start with.
func (e *Engine) SetDefaultMode(mode string) error {
	if !permission.ValidMode(mode) {
		return errors.New("알 수 없는 권한 모드")
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	dir := filepath.Join(e.Home, "config")
	path := filepath.Join(dir, "console.json")
	settings := map[string]json.RawMessage{}
	_, err := fileio.ReadJSON(path, &settings, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if settings == nil {
		return fmt.Errorf("%s: console.json에 객체가 필요함", path)
	}
	if settings["permission_mode"], err = json.Marshal(mode); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return fileio.WriteFile(path, append(data, '\n'), 0600)
}

// chatModel reads the conversation's model at each call, so a change applies to the next call.
type chatModel struct{ l *live }

func (m chatModel) bind() (session.Provider, config.Target, error) {
	e := m.l.Engine
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.providerErr != nil {
		return nil, m.l.model, e.providerErr
	}
	if e.chatModels == nil {
		return nil, m.l.model, errors.New("provider: 역할 설정 없음")
	}
	return e.chatModels(m.l.model), m.l.model, nil
}

// Complete names the chosen model in its error; the assistant never falls back to another one.
func (m chatModel) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	p, t, err := m.bind()
	if err == nil {
		var res codex.Response
		if res, err = p.Complete(ctx, req); err == nil || ctx.Err() != nil {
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

func checkModel(t config.Target) error {
	if p, _ := codex.ProviderByID(t.Provider); p.JudgeOnly {
		return fmt.Errorf("%s은 판정 역할에서만 사용할 수 있습니다", p.Name)
	}
	if t.Provider == "" || t.Model == "" || t.Effort == "" {
		return errors.New("대화 모델 없음: 모델과 effort를 고르세요")
	}
	return nil
}

// SetModel changes the conversation's model from its next model call. Another provider
// cannot read the previous provider's reasoning, so the conversation says so.
func (e *Engine) SetModel(id string, t config.Target) error {
	if err := checkModel(t); err != nil {
		return err
	}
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
	mode, err := e.defaultMode()
	if err != nil {
		return nil, err
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	r, err := e.loadRules()
	if err != nil {
		return nil, err
	}
	return map[string]any{"mode": mode, "rules": r.List(), "invalid": r.Invalid}, nil
}
func (e *Engine) AddRule(rule permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Add(rule) })
}
func (e *Engine) DeleteRule(n int, expected permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Delete(n, expected) })
}
