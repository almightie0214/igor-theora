package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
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
// Delegate is the person's choice for this conversation whether the work model does the changes. Nil keeps the old default.
type ChatTarget struct {
	Target
	Endpoint string `json:"endpoint,omitempty"`
	Delegate *bool  `json:"delegate,omitempty"`
}

// Hands tells whether the conversation lets the work model change files: nil keeps the default, which hands when a work
// model is set and differs from the conversation model, and true or false is the person's choice.
func (t ChatTarget) Hands(implementer string) bool {
	if t.Delegate != nil && !*t.Delegate {
		return false
	}
	return implementer != "" && implementer != t.Model
}

type Thresholds struct {
	Net      *float64 `json:"net,omitempty"`
	MCP      *float64 `json:"mcp,omitempty"`
	ReadOnly *float64 `json:"read_only,omitempty"`
	Risk     *float64 `json:"risk,omitempty"`
	Asked    *float64 `json:"asked,omitempty"`
}

// Roles has the models that do each kind of work, in the order they are tried. No other model does that work, so an empty list
// leaves it undone. A list that is nil was never settled, and Theora writes it once there is an account.
type Roles struct {
	// Orchestrator leads a Task, and takes a conversation over from the model that was picked for it.
	Orchestrator []Target `json:"orchestrator"`
	// Implementer changes the files of a Task, and does the work that the model of a conversation hands over.
	Implementer []Target `json:"implementer"`
	Reviewer    []Target `json:"reviewer"`
	Reader      []Target `json:"reader"`
	Judge       []Target `json:"judge"`
}

var roleNames = []string{"orchestrator", "implementer", "reviewer", "reader", "judge"}

// List is the list of a role, and nil for a name that is none.
func (r *Roles) List(role string) *[]Target {
	switch role {
	case "orchestrator":
		return &r.Orchestrator
	case "implementer":
		return &r.Implementer
	case "reviewer":
		return &r.Reviewer
	case "reader":
		return &r.Reader
	case "judge":
		return &r.Judge
	}
	return nil
}

func (r Roles) All() iter.Seq2[string, []Target] {
	return func(yield func(string, []Target) bool) {
		for _, role := range roleNames {
			if !yield(role, *r.List(role)) {
				return
			}
		}
	}
}

func ReadRoles(home string) (Roles, error) {
	var settings struct {
		Models Roles `json:"models"`
	}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &settings, false)
	return settings.Models, err
}

// ChangeModels saves what change makes of the lists of the roles and of what Theora goes by to write them, the two at once.
func ChangeModels(home string, change func(*Roles, *Auto) error) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if err := upgrade(home); err != nil {
		return err
	}
	roles, err := ReadRoles(home)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	auto, err := ReadAuto(home)
	if err != nil {
		return err
	}
	text := func(v any) string {
		data, _ := json.Marshal(v)
		return string(data)
	}
	models, settled := text(roles), text(auto)
	if err := change(&roles, &auto); err != nil {
		return err
	}
	changed := map[string]any{}
	if text(roles) != models {
		changed["models"] = roles
	}
	if text(auto) != settled {
		changed["auto"] = auto
	}
	if len(changed) == 0 {
		return nil
	}
	return writeSettings(home, changed)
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

// settingsMu is held from reading theora.json to writing it, for what does not change is written back as it was read.
var settingsMu sync.Mutex

func saveSetting(home, key string, value any) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return writeSettings(home, map[string]any{key: value})
}

func writeSettings(home string, changed map[string]any) error {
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
			return lang.Errorf("%s: theora.json must be a JSON object", path)
		}
		for k, v := range raw {
			doc[k] = v
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	maps.Copy(doc, changed)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	return fileio.WriteFile(path, out.Bytes(), 0600)
}
