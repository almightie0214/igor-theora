package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type Target struct {
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	ServiceTier string `json:"service_tier,omitempty"`
	// ContextWindow, when set, replaces the window from the provider's model list.
	ContextWindow int         `json:"context_window,omitempty"`
	Thresholds    *Thresholds `json:"thresholds,omitempty"`
}

// ChatTarget remembers the endpoint the person selected, even after a restart.
type ChatTarget struct {
	Target
	Endpoint string `json:"endpoint,omitempty"`
}

type Thresholds struct {
	Net      *float64 `json:"net,omitempty"`
	MCP      *float64 `json:"mcp,omitempty"`
	ReadOnly *float64 `json:"read_only,omitempty"`
	Risk     *float64 `json:"risk,omitempty"`
	Asked    *float64 `json:"asked,omitempty"`
}

type Roles struct {
	Assistant    []Target `json:"assistant"`
	Orchestrator []Target `json:"orchestrator"`
	Implementer  []Target `json:"implementer"`
	Reviewer     []Target `json:"reviewer"`
	Reader       []Target `json:"reader"`
	Judge        []Target `json:"judge"`
}

func (r Roles) All() iter.Seq2[string, []Target] {
	return func(yield func(string, []Target) bool) {
		if yield("assistant", r.Assistant) && yield("orchestrator", r.Orchestrator) && yield("implementer", r.Implementer) &&
			yield("reviewer", r.Reviewer) && yield("reader", r.Reader) {
			yield("judge", r.Judge)
		}
	}
}

func ReadRoles(home string) (Roles, error) {
	var settings struct {
		Roles struct {
			Roles
			Judge *[]Target `json:"judge"`
		} `json:"roles"`
	}
	// A missing list gets defaults; an explicit null or empty list disables it.
	settings.Roles.Judge = new([]Target)
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &settings, false)
	roles := settings.Roles.Roles
	if judge := settings.Roles.Judge; judge != nil {
		roles.Judge = *judge
		if roles.Judge == nil {
			roles.Judge = []Target{{Provider: "typesafe", Model: "jev-preview"}, {Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "low"}}
		}
	}
	return roles, err
}

func SaveRoles(home string, roles Roles) error {
	return saveSetting(home, "roles", roles)
}

type ModelName struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// ReadUnusedModels lists the models a person turned off. Every other listed model is in use.
func ReadUnusedModels(home string) ([]ModelName, error) {
	var settings struct {
		Models []ModelName `json:"unused_models"`
	}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &settings, false)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return settings.Models, err
}

func SaveUnusedModels(home string, models []ModelName) error {
	return saveSetting(home, "unused_models", models)
}

func saveSetting(home, key string, value any) error {
	dir := filepath.Join(home, "config")
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, "theora.json")
	// Raw members keep unrelated settings, including large number literals, as written.
	doc := map[string]any{}
	var raw map[string]json.RawMessage
	_, err := fileio.ReadJSON(path, &raw, false)
	if err == nil {
		if raw == nil {
			return fmt.Errorf("%s: theora.json must be a JSON object", path)
		}
		for k, v := range raw {
			doc[k] = v
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	doc[key] = value
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	return fileio.WriteFile(path, out.Bytes(), 0600)
}
