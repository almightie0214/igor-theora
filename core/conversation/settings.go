package conversation

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/permission"
)

func (e *Engine) consoleSettings() (map[string]json.RawMessage, error) {
	data, err := fileio.ReadFile(filepath.Join(e.Home, "config", "console.json"))
	v := map[string]json.RawMessage{}
	if errors.Is(err, os.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, errors.New("console.json에 객체가 필요함")
	}
	return v, nil
}
func (e *Engine) defaultMode() (string, error) {
	e.settings.Lock()
	defer e.settings.Unlock()
	settings, err := e.consoleSettings()
	if err != nil {
		return "", err
	}
	var mode string
	if raw := settings["permission_mode"]; raw != nil {
		if err := json.Unmarshal(raw, &mode); err != nil {
			return "", err
		}
	}
	mode = cmp.Or(mode, "default")
	if !permission.ValidMode(mode) {
		return "", errors.New("알 수 없는 기본 권한 모드")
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
	settings, err := e.consoleSettings()
	if err != nil {
		return err
	}
	if settings["permission_mode"], err = json.Marshal(mode); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Join(e.Home, "config")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return fileio.WriteFile(filepath.Join(dir, "console.json"), append(data, '\n'), 0600)
}
func (e *Engine) loadRules() (*permission.Rules, error) {
	if e.rules != nil {
		return e.rules, nil
	}
	r, err := permission.Load(e.Home)
	if err == nil {
		e.rules = r
	}
	return r, err
}
func (e *Engine) changeRule(edit func(*permission.Rules) error) error {
	e.settings.Lock()
	defer e.settings.Unlock()
	r, err := permission.Load(e.Home)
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
	return map[string]any{"mode": mode, "rules": r.List()}, nil
}
func (e *Engine) AddRule(rule permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Add(rule) })
}
func (e *Engine) DeleteRule(n int, expected permission.Rule) error {
	return e.changeRule(func(r *permission.Rules) error { return r.Delete(n, expected) })
}
