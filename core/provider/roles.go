// Package provider binds ordered role targets to the API accounts in Theora home.
package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type target struct {
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	ServiceTier string `json:"service_tier"`
}

type Role struct {
	targets  []target
	accounts *accounts
}

type Roles struct{ Implementer, Reviewer *Role }

func Load(home string, progress io.Writer, client *http.Client, states AccountState) (Roles, error) {
	if states == nil {
		return Roles{}, fmt.Errorf("provider account state store is required")
	}
	data, err := os.ReadFile(filepath.Join(home, "config", "theora.json"))
	if err != nil {
		return Roles{}, err
	}
	var doc struct {
		Roles struct{ Implementer, Reviewer []target }
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return Roles{}, err
	}
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
	}
	if progress == nil {
		progress = io.Discard
	}
	pool := &accounts{dir: config.SecretsIn(home), http: client, files: make(map[string]*account), states: states, progress: progress}
	cli := func(t target) bool { return t.Provider == "agy" || t.Provider == "claudecode" }
	i, r := doc.Roles.Implementer, doc.Roles.Reviewer
	implTargets, reviewTargets := slices.DeleteFunc(i, cli), slices.DeleteFunc(r, cli)
	if n := len(i) + len(r) - len(implTargets) - len(reviewTargets); n > 0 {
		fmt.Fprintf(progress, "역할 설정에서 CLI provider 항목 %d개를 건너뜁니다.\n", n)
	}
	impl, err := pool.role("implementer", implTargets)
	if err != nil {
		return Roles{}, err
	}
	review, err := pool.role("reviewer", reviewTargets)
	if err != nil {
		return Roles{}, err
	}
	return Roles{impl, review}, nil
}

func (pool *accounts) role(name string, list []target) (*Role, error) {
	seen := make(map[[2]string]bool)
	for _, t := range list {
		if providerPresets[t.Provider] == nil {
			return nil, fmt.Errorf("roles.%s: unknown API provider %q", name, t.Provider)
		}
		if strings.TrimSpace(t.Model) == "" || strings.TrimSpace(t.Effort) == "" {
			return nil, fmt.Errorf("roles.%s: model and effort are required", name)
		}
		if t.ServiceTier != "" && t.ServiceTier != "default" && t.Provider != "codex" {
			return nil, fmt.Errorf("roles.%s: service_tier %q requires codex", name, t.ServiceTier)
		}
		key := [2]string{t.Provider, t.Model}
		if seen[key] {
			return nil, fmt.Errorf("roles.%s: duplicate target %s/%s", name, t.Provider, t.Model)
		}
		seen[key] = true
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("roles.%s: at least one API target is required", name)
	}
	return &Role{targets: list, accounts: pool}, nil
}
