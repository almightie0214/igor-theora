package config

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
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
		if !slices.Contains(Providers, provider) {
			return fmt.Errorf("models.shown[%d] provider must be one of %s", i, strings.Join(Providers, ", "))
		}
	}
	return nil
}

func SaveShownModels(path string, models Models, revision string) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := readConfigBytes(path)
	if err != nil {
		return "", err
	}
	if rolesRevision(data) != revision {
		return "", ErrConfigChanged
	}
	if err := models.validate(); err != nil {
		return "", err
	}
	fields, err := configFields(data)
	if err != nil {
		return "", err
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
	next, err := json.Marshal(models)
	if err != nil {
		return "", err
	}
	// The request carries no item lineage, so service tier members follow their id.
	fields["models"] = keepUnknown(fields["models"], next, reflect.TypeOf(Models{}))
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
