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
	"github.com/almightie0214/igor-theora/core/fileio"
)

type accountsState struct {
	AgyRefreshError string                  `json:"agy_refresh_error,omitempty"`
	Accounts        map[string]accountState `json:"accounts"`
	CacheKeys       map[string]accountCache `json:"cache_keys"`
	CLICooldowns    map[string]cliCooldown  `json:"cli_cooldowns,omitempty"`
}

type cliCooldown struct {
	Until time.Time `json:"until"`
	Body  string    `json:"body"`
}

func cliTargetKey(provider, model, effort string) string {
	return provider + "\x00" + model + "\x00" + effort
}

func (p *fileProvider) recordCLICooldown(key string, cooldown cliCooldown) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state.CLICooldowns == nil {
		p.state.CLICooldowns = make(map[string]cliCooldown)
	}
	if !p.state.CLICooldowns[key].Until.After(cooldown.Until) {
		p.state.CLICooldowns[key] = cooldown
		p.saveAccountState()
	}
}

type accountState struct {
	AuthRevision string    `json:"auth_revision,omitempty"`
	State        string    `json:"state"`
	Until        string    `json:"until,omitempty"`
	Reason       string    `json:"reason"`
	Credit       string    `json:"credit,omitempty"`
	At           time.Time `json:"at"`
}

type accountCache struct {
	Model             string            `json:"model"`
	Account           string            `json:"account"`
	Accounts          map[string]string `json:"accounts"`
	SwitchedProviders []string          `json:"switched_providers"`
	At                time.Time         `json:"at"`
}

func accountCacheFromRecord(cache accountCache) accountCache {
	if cache.Accounts == nil {
		cache.Accounts = make(map[string]string)
		if cache.Model != "" {
			provider, _, _ := strings.Cut(cache.Account, "-")
			cache.Accounts[provider] = cache.Account
		}
	}
	if cache.SwitchedProviders == nil {
		cache.SwitchedProviders = []string{}
	}
	return cache
}

// Credit exhaustion and unexpired HTTP/CLI model denials survive restart; usage is read from quotas (§8).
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
	data, err := fileio.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	return saved, err
}

func resetAccounts(saved accountsState, now time.Time) accountsState {
	state := accountsState{Accounts: make(map[string]accountState), CacheKeys: make(map[string]accountCache)}
	for key, account := range saved.Accounts {
		until, err := time.Parse(time.RFC3339, account.Until)
		_, _, agy := accountNumberFromKey("agy", key)
		if (agy && account.State == "rejected") || creditExhausted(account) || (account.State == "exhausted" && err == nil && until.After(now) && strings.HasPrefix(account.Reason, "model_unsupported: ")) {
			state.Accounts[key] = account
		}
	}
	for key, cache := range saved.CacheKeys {
		state.CacheKeys[key] = accountCacheFromRecord(cache)
	}
	state.AgyRefreshError = saved.AgyRefreshError
	state.CLICooldowns = saved.CLICooldowns
	pruneCLICooldowns(state.CLICooldowns, now)
	return state
}

func pruneCLICooldowns(cooldowns map[string]cliCooldown, now time.Time) {
	for key, cooldown := range cooldowns {
		if !cooldown.Until.After(now) {
			delete(cooldowns, key)
		}
	}
}

// Caller holds the provider mutex. A failed write cannot change a model result.
func (p *fileProvider) saveAccountState() error {
	now := p.now()
	pruneCLICooldowns(p.state.CLICooldowns, now)
	cutoff := now.Add(-7 * 24 * time.Hour)
	for key, cache := range p.state.CacheKeys {
		if cache.At.Before(cutoff) {
			delete(p.state.CacheKeys, key)
		}
	}
	err := writeAccountState(p.statePath, p.state)
	if err != nil {
		p.logger.Warn("write accounts state", "error", err)
	}
	return err
}

func writeAccountState(path string, state accountsState) error {
	for key, cache := range state.CacheKeys {
		state.CacheKeys[key] = accountCacheFromRecord(cache)
	}
	return writeConfigJSON(filepath.Dir(path), filepath.Base(path), state)
}

func (p *fileProvider) accountRequest(account string, req codex.Request) codex.Request {
	key := req.CacheKey
	if key == "" {
		key = req.RunID
	}
	p.mu.Lock()
	cache, found := p.state.CacheKeys[key]
	cache = accountCacheFromRecord(cache)
	// A compaction delta fills OutputSchema, the same rule as agent.CheckpointRequest.
	if len(req.OutputSchema) == 0 && !req.Refresh {
		previous, known := cache.Accounts[req.Provider]
		changed := (known && previous != account) || (!known && requestHasReasoning(req.Items, req.Provider))
		if changed && !slices.Contains(cache.SwitchedProviders, req.Provider) {
			cache.SwitchedProviders = append(cache.SwitchedProviders, req.Provider)
			slices.Sort(cache.SwitchedProviders)
		}
		if !found || previous != account || cache.Account != account || cache.Model != req.Model || changed {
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
		Type            string          `json:"type"`
		ID              json.RawMessage `json:"id"`
		GeminiSignature string          `json:"gemini_signature"`
	}
	if json.Unmarshal(raw, &item) != nil {
		return ""
	}
	if item.GeminiSignature != "" {
		return "vertex"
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

func (p *fileProvider) markAccountActive(provider, key string) {
	changed := false
	p.mu.Lock()
	defer func() {
		p.mu.Unlock()
		if changed {
			accountChanged(p.dir)
		}
	}()
	state := p.state.Accounts[key]
	if state.State == "active" || state.State == "rejected" {
		return
	}
	// Only a later balance observation can release credit exhaustion (§8).
	if creditExhausted(state) {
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

// Reuse loadClient's file-change detection without holding the selection mutex across Reload.
func (p *fileProvider) accountRevision(provider, key string) string {
	if provider == "agy" {
		return agyAccountRevision(p.dir, key)
	}
	p.mu.Lock()
	file := p.files[key]
	if file == nil {
		_, number, _ := accountNumberFromKey(provider, key)
		file = &providerFile{path: filepath.Join(p.dir, accountFileName(provider, number, ".json"))}
		p.files[key] = file
	}
	p.mu.Unlock()
	if _, err := p.loadClient(provider, file); err != nil {
		return ""
	}
	file.mu.Lock()
	auth := file.auth
	file.mu.Unlock()
	return auth.Revision()
}

func (p *fileProvider) replacedRejections(provider string, record bool) map[string]accountState {
	p.mu.Lock()
	rejected := make(map[string]accountState)
	for key, state := range p.state.Accounts {
		if _, _, ok := accountNumberFromKey(provider, key); ok && state.State == "rejected" {
			rejected[key] = state
		}
	}
	p.mu.Unlock()
	changed := false
	stale := make(map[string]accountState)
	for key, state := range rejected {
		revision := ""
		if provider == "agy" {
			revision = agyAccountRevision(p.dir, key)
		} else if record {
			revision = p.accountRevision(provider, key)
		} else {
			_, number, _ := accountNumberFromKey(provider, key)
			revision = judgeFileRevision(filepath.Join(p.dir, accountFileName(provider, number, ".json")))
		}
		if revision == state.AuthRevision {
			continue
		}
		stale[key] = state
		if !record {
			continue
		}
		p.mu.Lock()
		if p.state.Accounts[key] == state {
			delete(p.state.Accounts, key)
			p.saveAccountState()
			changed = true
		}
		p.mu.Unlock()
	}
	if changed {
		accountChanged(p.dir)
	}
	return stale
}

func agyAccountRevision(dir, key string) string {
	account, err := newAgySlot(dir).account(key)
	if err != nil {
		return ""
	}
	return agyDigest(account.Credential)
}

func creditExhausted(state accountState) bool {
	return state.State == "exhausted" && strings.HasPrefix(state.Reason, "credit:")
}

func accountChanged(dir string) {
	sendChange(filepath.Dir(filepath.Dir(dir)), []string{"login"})
}
