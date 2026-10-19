package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type Models struct {
	Shown        []string                   `json:"shown"`
	Capabilities map[string]ModelCapability `json:"capabilities,omitempty"`
}

type ModelCapability struct {
	ContextTokens    int                `json:"context_tokens"`
	ReasoningEfforts []string           `json:"reasoning_efforts,omitzero"`
	ServiceTiers     []ModelServiceTier `json:"service_tiers,omitzero"`
}

type ModelServiceTier struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func validateShownModels(shown []string) error {
	for i, value := range shown {
		provider, id, ok := strings.Cut(value, ":")
		if !ok || strings.TrimSpace(id) == "" {
			return fmt.Errorf("models.shown[%d] must be <provider>:<id> with a nonempty id", i)
		}
		switch provider {
		case "codex", "claude", "xai", "coral":
		default:
			return fmt.Errorf("models.shown[%d] provider must be codex, claude, xai, or coral", i)
		}
	}
	return nil
}

// SaveShownModels replaces the selection and its capabilities under the config lock.
func SaveShownModels(path string, models Models, revision string) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if rolesRevision(data) != revision {
		return "", ErrConfigChanged
	}
	if err := models.validate(); err != nil {
		return "", err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	if fields == nil {
		return "", errors.New("config must be an object")
	}
	if models.Shown == nil {
		models.Shown = []string{}
	}
	selected := map[string]ModelCapability{}
	for _, name := range models.Shown {
		if caps, ok := models.Capabilities[name]; ok {
			selected[name] = caps
		}
	}
	models.Capabilities = selected
	fields["models"], err = json.Marshal(models)
	if err != nil {
		return "", err
	}
	return writeConfig(path, rawConfig(fields))
}

func (m Models) validate() error {
	if err := validateShownModels(m.Shown); err != nil {
		return err
	}
	for name, caps := range m.Capabilities {
		if err := validateShownModels([]string{name}); err != nil {
			return fmt.Errorf("models.capabilities: %w", err)
		}
		if caps.ContextTokens < 0 {
			return fmt.Errorf("models.capabilities[%s].context_tokens must not be negative", name)
		}
	}
	return nil
}
