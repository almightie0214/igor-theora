package config

import (
	"bytes"
	"encoding/json"
	"errors"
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

type Thresholds struct {
	Net *float64 `json:"net,omitempty"`
	MCP *float64 `json:"mcp,omitempty"`
}

type Roles struct {
	Orchestrator []Target `json:"orchestrator"`
	Implementer  []Target `json:"implementer"`
	Reviewer     []Target `json:"reviewer"`
	Assistant    []Target `json:"assistant"`
	Reader       []Target `json:"reader"`
	Judge        []Target `json:"judge"`
}

func (r Roles) All() iter.Seq2[string, []Target] {
	return func(yield func(string, []Target) bool) {
		if yield("orchestrator", r.Orchestrator) && yield("implementer", r.Implementer) &&
			yield("reviewer", r.Reviewer) && yield("assistant", r.Assistant) && yield("reader", r.Reader) {
			yield("judge", r.Judge)
		}
	}
}

func ReadRoles(home string) (Roles, error) {
	var settings struct {
		Roles struct {
			Roles
			Judge json.RawMessage `json:"judge"`
		} `json:"roles"`
	}
	data, err := fileio.ReadFile(filepath.Join(home, "config", "theora.json"))
	if err == nil {
		err = json.Unmarshal(data, &settings)
	}
	roles := settings.Roles.Roles
	if raw := settings.Roles.Judge; raw == nil {
		roles.Judge = []Target{{Provider: "typesafe", Model: "jev-preview"}, {Provider: "claude", Model: "claude-sonnet-5-5", Effort: "low"}}
	} else if err == nil {
		err = json.Unmarshal(raw, &roles.Judge)
	}
	return roles, err
}

func SaveRoles(home string, roles Roles) error {
	dir := filepath.Join(home, "config")
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, "theora.json")
	// Raw members keep unrelated settings, including large number literals, as written.
	doc := map[string]any{}
	data, err := fileio.ReadFile(path)
	if err == nil {
		var raw map[string]json.RawMessage
		if json.Unmarshal(data, &raw) != nil || raw == nil {
			return errors.New("theora.json must be a JSON object")
		}
		for k, v := range raw {
			doc[k] = v
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	doc["roles"] = roles
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	return fileio.WriteFile(path, out.Bytes(), 0600)
}
