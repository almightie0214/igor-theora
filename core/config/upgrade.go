package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Upgrade writes the lists of the roles where this version keeps them, once, from where v0.7.0 and the versions before it did. What
// those wrote stays as it is, for the person who goes back to one of them.
func Upgrade(home string) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return upgrade(home)
}

func upgrade(home string) error {
	var file struct {
		Models  json.RawMessage `json:"models"`
		Earlier json.RawMessage `json:"roles"`
	}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &file, false)
	if errors.Is(err, os.ErrNotExist) || err == nil && (file.Models != nil || file.Earlier == nil) {
		return nil
	}
	if err != nil {
		return err
	}
	roles, err := EarlierRoles(file.Earlier)
	if err == nil {
		err = writeSettings(home, map[string]any{"models": roles})
	}
	if err != nil {
		return lang.Errorf("전에 쓰던 역할별 모델을 이 버전의 설정으로 옮기지 못했습니다: %w", err)
	}
	return nil
}

// EarlierRoles reads the roles that v0.7.0 or a version before it wrote. There an empty list was one that nobody chose. A
// conversation had a list of its own of the models that take it over, or alone where the person wanted none to.
func EarlierRoles(raw json.RawMessage) (Roles, error) {
	var was struct {
		Roles
		Assistant []Target `json:"assistant"`
		Alone     bool     `json:"alone"`
	}
	if err := json.Unmarshal(raw, &was); err != nil {
		return Roles{}, err
	}
	for _, role := range roleNames {
		if list := was.List(role); len(*list) == 0 {
			*list = nil
		}
	}
	switch {
	case was.Orchestrator != nil:
	case was.Alone:
		was.Orchestrator = []Target{}
	case len(was.Assistant) > 0:
		was.Orchestrator = was.Assistant
	}
	return was.Roles, nil
}
