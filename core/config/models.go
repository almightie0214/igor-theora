package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type Models struct {
	Shown []string `json:"shown"`
}

func validateShownModels(shown []string) error {
	for i, value := range shown {
		provider, id, ok := strings.Cut(value, ":")
		if !ok || strings.TrimSpace(id) == "" {
			return fmt.Errorf("models.shown[%d] must be <provider>:<id> with a nonempty id", i)
		}
		switch provider {
		case "codex", "claude", "xai":
		default:
			return fmt.Errorf("models.shown[%d] provider must be codex, claude, or xai", i)
		}
	}
	return nil
}

// SaveShownModels replaces only the display selection, using the role write lock.
func SaveShownModels(path string, shown []string, revision string) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if rolesRevision(data) != revision {
		return "", ErrConfigChanged
	}
	if err := validateShownModels(shown); err != nil {
		return "", err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	if fields == nil {
		return "", errors.New("config must be an object")
	}
	if shown == nil {
		shown = []string{}
	}
	fields["models"], err = json.Marshal(Models{Shown: shown})
	if err != nil {
		return "", err
	}
	return writeConfig(path, rawConfig(fields))
}
