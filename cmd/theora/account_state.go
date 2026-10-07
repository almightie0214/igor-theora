package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	Account  string    `json:"account"`
	Switched bool      `json:"switched"`
	At       time.Time `json:"at"`
}

// Only future exhaustion survives a child restart. The cache records must
// outlive the child because agent events still contain the original items.
func (p *fileProvider) resetAccountState() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = accountsState{Accounts: make(map[string]accountState), CacheKeys: make(map[string]accountCache)}
	data, err := os.ReadFile(p.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var saved accountsState
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil {
		p.logger.Warn("read accounts state", "error", err)
		return
	}
	for key, state := range saved.Accounts {
		until, err := time.Parse(time.RFC3339, state.Until)
		if state.State == "exhausted" && err == nil && until.After(p.now()) {
			p.state.Accounts[key] = state
		}
	}
	for key, cache := range saved.CacheKeys {
		p.state.CacheKeys[key] = cache
	}
	p.saveAccountState()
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
	responses := req.Provider == "codex" || req.Provider == "xai"
	switched := cache.Switched || (found && cache.Account != account)
	if !found && responses {
		for _, item := range req.Items {
			if item.Kind == "reasoning" {
				switched = true
				break
			}
		}
	}
	if !found || cache.Account != account || cache.Switched != switched {
		p.state.CacheKeys[key] = accountCache{Account: account, Switched: switched, At: p.now().UTC()}
		p.saveAccountState()
	}
	p.mu.Unlock()
	if responses && switched {
		req.Items = withoutReasoning(req.Items)
	}
	return req
}

// Allocate a new slice: the agent's items and events are append-only input.
func withoutReasoning(input []codex.Item) []codex.Item {
	items := make([]codex.Item, 0, len(input))
	for _, item := range input {
		if item.Kind != "reasoning" {
			items = append(items, item)
		}
	}
	return items
}

func (p *fileProvider) markAccountActive(provider, key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state.Accounts[key].State == "active" || p.state.Accounts[key].State == "rejected" {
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
}
