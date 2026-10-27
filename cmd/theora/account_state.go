package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type accountsState struct {
	Accounts  map[string]accountState `json:"accounts"`
	CacheKeys map[string]accountCache `json:"cache_keys"`
}

type accountState struct {
	State  string    `json:"state"`
	Until  string    `json:"until,omitempty"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

type accountCache struct {
	Model             string            `json:"model"`
	Account           string            `json:"account"`
	Switched          bool              `json:"switched,omitempty"` // Read old records only.
	Accounts          map[string]string `json:"accounts"`
	SwitchedProviders []string          `json:"switched_providers"`
	At                time.Time         `json:"at"`
}

func accountCacheFromRecord(cache accountCache) accountCache {
	if cache.Accounts == nil {
		cache.Accounts = make(map[string]string)
		if cache.Switched {
			cache.SwitchedProviders = []string{"codex", "xai"}
		} else if cache.Model != "" {
			provider, _, _ := strings.Cut(cache.Account, "-")
			cache.Accounts[provider] = cache.Account
		}
	}
	cache.Switched = false
	if cache.SwitchedProviders == nil {
		cache.SwitchedProviders = []string{}
	}
	return cache
}

// Only a still-future model-denial cooldown is restored; usage is read from the quota table (§8.4).
// Cache records outlive the child because agent events still hold the original items.
func (p *fileProvider) resetAccountState() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = accountsState{Accounts: make(map[string]accountState), CacheKeys: make(map[string]accountCache)}
	saved, err := readAccountState(p.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		p.logger.Warn("read accounts state", "error", err)
		return
	}
	p.state = resetAccounts(saved, p.now())
	p.saveAccountState()
}

func readAccountState(path string) (accountsState, error) {
	var saved accountsState
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	return saved, err
}

func resetAccounts(saved accountsState, now time.Time) accountsState {
	state := accountsState{Accounts: make(map[string]accountState), CacheKeys: make(map[string]accountCache)}
	for key, account := range saved.Accounts {
		until, err := time.Parse(time.RFC3339, account.Until)
		if account.State == "exhausted" && err == nil && until.After(now) && strings.HasPrefix(account.Reason, "model_unsupported: ") {
			state.Accounts[key] = account
		}
	}
	for key, cache := range saved.CacheKeys {
		state.CacheKeys[key] = accountCacheFromRecord(cache)
	}
	return state
}

// Settings publication and rejection updates share a lock so a late result cannot restore an old rejection.
func (p *fileProvider) applySettings(version uint64) {
	changed := false
	p.mu.Lock()
	defer func() {
		p.mu.Unlock()
		if changed {
			accountChanged(p.dir)
		}
	}()
	if p.settingsVersion == version {
		return
	}
	p.settingsVersion = version
	for key, state := range p.state.Accounts {
		if state.State == "rejected" {
			delete(p.state.Accounts, key)
			changed = true
		}
	}
	if changed {
		p.saveAccountState()
	}
}

// Caller holds the provider mutex; Refresh never enters this selection path.
func (p *fileProvider) checkRejectedCredentials(key string, file *providerFile) bool {
	if p.state.Accounts[key].State != "rejected" {
		return false
	}
	info, err := os.Stat(file.path)
	if err != nil || info.ModTime().Equal(file.deniedStamp) {
		return false
	}
	delete(p.state.Accounts, key)
	p.saveAccountState()
	file.deniedStamp = info.ModTime()
	return true
}

// Caller holds the provider mutex. A failed write cannot change a model result.
func (p *fileProvider) saveAccountState() {
	cutoff := p.now().Add(-7 * 24 * time.Hour)
	for key, cache := range p.state.CacheKeys {
		if cache.At.Before(cutoff) {
			delete(p.state.CacheKeys, key)
		}
	}
	if err := writeAccountState(p.statePath, p.state); err != nil {
		p.logger.Warn("write accounts state", "error", err)
	}
}

func writeAccountState(path string, state accountsState) error {
	for key, cache := range state.CacheKeys {
		state.CacheKeys[key] = accountCacheFromRecord(cache)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".accounts-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0600); err != nil {
		return err
	}
	if err := json.NewEncoder(file).Encode(state); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (p *fileProvider) accountRequest(account string, req codex.Request) codex.Request {
	key := req.CacheKey
	if key == "" {
		key = req.RunID
	}
	p.mu.Lock()
	cache, found := p.state.CacheKeys[key]
	oldFormat := cache.Accounts == nil
	cache = accountCacheFromRecord(cache)
	// A compaction delta fills OutputSchema, the same rule as agent.CheckpointRequest.
	if len(req.OutputSchema) == 0 && !req.Refresh {
		previous, known := cache.Accounts[req.Provider]
		changed := (known && previous != account) || (!known && requestHasReasoning(req.Items, req.Provider))
		if changed && !slices.Contains(cache.SwitchedProviders, req.Provider) {
			cache.SwitchedProviders = append(cache.SwitchedProviders, req.Provider)
			slices.Sort(cache.SwitchedProviders)
		}
		if !found || oldFormat || previous != account || cache.Account != account || cache.Model != req.Model || changed {
			cache.Accounts[req.Provider] = account
			cache.Account, cache.Model, cache.At = account, req.Model, p.now().UTC()
			p.state.CacheKeys[key] = cache
			p.saveAccountState()
		}
	}
	switched := slices.Contains(cache.SwitchedProviders, req.Provider)
	p.mu.Unlock()
	req.Items = providerReasoning(req.Items, req.Provider, switched)
	return req
}

func requestHasReasoning(items []codex.Item, provider string) bool {
	for _, item := range items {
		if item.Kind == "reasoning" && reasoningOwner(item.Raw) == provider {
			return true
		}
	}
	return false
}

func reasoningOwner(raw json.RawMessage) string {
	var item struct {
		Type string          `json:"type"`
		ID   json.RawMessage `json:"id"`
	}
	if json.Unmarshal(raw, &item) != nil {
		return ""
	}
	switch item.Type {
	case "thinking", "redacted_thinking":
		return "claude"
	case "reasoning":
		var id string
		if json.Unmarshal(item.ID, &id) != nil {
			return "codex"
		}
		uuid, _ := regexp.MatchString(`^rs_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, id)
		if uuid {
			return "xai"
		}
		return "codex"
	}
	return ""
}

// Allocate a new slice: the agent's items and events are append-only input.
func providerReasoning(input []codex.Item, provider string, switched bool) []codex.Item {
	items := make([]codex.Item, 0, len(input))
	for _, item := range input {
		if item.Kind == "reasoning" && (reasoningOwner(item.Raw) != provider || (switched && provider != "claude")) {
			continue
		}
		items = append(items, item)
	}
	return items
}

func (p *fileProvider) markAccountActive(provider, key string, result codex.Response, version uint64) {
	changed := false
	p.mu.Lock()
	defer func() {
		p.mu.Unlock()
		if changed {
			accountChanged(p.dir)
		}
	}()
	state := p.state.Accounts[key]
	if state.State == "active" || p.keepAccountRejection(key, result, version) {
		return
	}
	// A late success must not clear a still-valid credit exhaustion (§8.4).
	until, _ := time.Parse(time.RFC3339, state.Until)
	if state.State == "exhausted" && strings.HasPrefix(state.Reason, "credit: ") && until.After(p.now()) {
		return
	}
	for other, state := range p.state.Accounts {
		_, _, sameProvider := accountNumberFromKey(provider, other)
		if sameProvider && state.State == "active" {
			delete(p.state.Accounts, other)
		}
	}
	p.state.Accounts[key] = accountState{State: "active", At: p.now().UTC()}
	p.saveAccountState()
	changed = true
}

func accountChanged(dir string) {
	sendChange(filepath.Dir(filepath.Dir(dir)), []string{"login"})
}
