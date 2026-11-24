package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

type creditsCache struct {
	stamp time.Time
	allow map[string]bool
}

type blockedTargets struct {
	slotSkipped map[string]string
	slot        string
	missing     string
	until       time.Time
	usage       bool
	changed     bool
	windows     []blockedWindow
	cooldown    cliCooldown
	skipped     []codex.Skipped
}

type blockedWindow struct {
	account string
	window  codex.QuotaWindow
}

func (b *blockedTargets) addSlot(account, reason string) {
	if b.slotSkipped == nil {
		b.slotSkipped = make(map[string]string)
	}
	b.slotSkipped[account] = reason
	b.slot = reason
}

func (b blockedTargets) switchState(from codex.TargetAccount, state accountState) accountState {
	if reason := b.slotSkipped[from.Account]; from.Provider == "agy" && state.State == "order" && reason != "" {
		return accountState{State: "slot", Reason: accountDetail(reason)}
	}
	return state
}

func (b *blockedTargets) addWindow(account string, window codex.QuotaWindow) {
	for _, held := range b.windows {
		if held.account == account && held.window.Label == window.Label {
			return
		}
	}
	b.windows = append(b.windows, blockedWindow{account: account, window: window})
	b.add(window.ResetsAt)
}

func (b *blockedTargets) addCooldown(cooldown cliCooldown) {
	if !cooldown.Until.IsZero() && (b.cooldown.Until.IsZero() || cooldown.Until.Before(b.cooldown.Until)) {
		b.cooldown = cooldown
		b.add(cooldown.Until)
	}
}

func (b *blockedTargets) add(until time.Time) {
	b.usage = true
	if !until.IsZero() && (b.until.IsZero() || until.Before(b.until)) {
		b.until = until
	}
}

func (b *blockedTargets) addSkip(skip codex.Skipped) {
	if !skip.ResetsAt.IsZero() {
		skip.ResetsAt = skip.ResetsAt.UTC()
	}
	for _, seen := range b.skipped {
		if sameSkipped(seen, skip) {
			return
		}
	}
	b.skipped = append(b.skipped, skip)
}

func sameSkipped(a, b codex.Skipped) bool {
	return a.Provider == b.Provider && a.Model == b.Model && a.Account == b.Account &&
		a.Reason == b.Reason && a.Window == b.Window && a.ResetsAt.Equal(b.ResetsAt)
}

// Caller holds the provider mutex.
func (p *fileProvider) readCreditsIfChanged() map[string]bool {
	path := filepath.Join(p.dir, "credits.json")
	info, err := os.Stat(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			p.logger.Warn("invalid credits setting; credits not used", "error", err)
		}
		p.credits = creditsCache{}
		return nil
	}
	if info.ModTime().Equal(p.credits.stamp) {
		return p.credits.allow
	}
	var allow map[string]bool
	data, err := fileio.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &allow)
	}
	if err != nil {
		p.logger.Warn("invalid credits setting; credits not used", "error", err)
		allow = nil
	}
	p.credits = creditsCache{stamp: info.ModTime(), allow: allow}
	return allow
}

func windowApplies(label, model string) bool {
	_, name, scoped := strings.Cut(label, " · ")
	if !scoped {
		return true
	}
	for _, part := range strings.Split(strings.ToLower(name), "/") {
		if strings.Contains(strings.ToLower(model), part) {
			return true
		}
	}
	return false
}

// Caller holds the provider mutex.
func (p *fileProvider) quotaSkip(provider, key, model string, now time.Time) (codex.QuotaWindow, bool) {
	return p.skipWindow(provider, key, now, func(label string) bool { return windowApplies(label, model) })
}

// Caller holds the provider mutex.
func (p *fileProvider) skipWindow(provider, key string, now time.Time, applies func(string) bool) (codex.QuotaWindow, bool) {
	q := p.quotas[key]
	var full codex.QuotaWindow
	found := false
	for _, w := range q.Windows {
		if w.UsedPercent < 100 || w.ResetsAt.IsZero() || !w.ResetsAt.After(now) || !applies(w.Label) {
			continue
		}
		if !found || w.ResetsAt.After(full.ResetsAt) {
			full, found = w, true
		}
	}
	if !found || (p.readCreditsIfChanged()[key] && q.CreditState != "none") {
		return codex.QuotaWindow{}, false
	}
	return full, true
}

// Caller holds the provider mutex and wakes after releasing it.
func (p *fileProvider) noteSkip(provider, key, model string, w codex.QuotaWindow, skip bool) bool {
	pair := key + "\x00" + model
	before, was := p.skipping[pair]
	if was == skip {
		return false
	}
	if skip {
		p.skipping[pair] = w
	} else {
		delete(p.skipping, pair)
		w = before
		for _, current := range p.quotas[key].Windows {
			if current.Label == before.Label {
				w = current
			}
		}
	}
	p.logger.Info("provider quota skip", "skip", skip, "provider", provider, "account", key, "model", model, "window", w.Label,
		"used_percent", w.UsedPercent, "resets_at", w.ResetsAt, "credits", p.credits.allow[key], "credit_state", p.quotas[key].CreditState)
	return true
}

func (p *fileProvider) quotaRecheck(ctx context.Context, provider, key, model string) bool {
	p.mu.Lock()
	_, skip := p.quotaSkip(provider, key, model, p.now())
	last := p.queried[key]
	p.mu.Unlock()
	if skip {
		return false
	}
	if last.IsZero() || !p.now().Before(last.Add(time.Minute)) {
		timeout := 15 * time.Second
		if provider == "agy" {
			timeout = 30 * time.Second
		}
		queryCtx, cancel := context.WithTimeout(ctx, timeout)
		q, err := p.quota(queryCtx, key)
		cancel()
		if provider != "agy" && p.store != nil && ctx.Err() == nil {
			saveQueried(ctx, p.store, key, q, err, p.now())
		}
		connectProjectWake(p.project, p.wake)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, skip = p.quotaSkip(provider, key, model, p.now())
	return !skip
}

func (p *fileProvider) agyFailureResult(ctx context.Context, key, model string) (accountState, string) {
	available := p.quotaRecheck(ctx, "agy", key, model)
	p.mu.Lock()
	state := p.state.Accounts[key]
	p.mu.Unlock()
	if state.State == "rejected" {
		return state, key
	}
	if !available {
		return accountState{State: "quota"}, key + "\x00" + model
	}
	// A status outage is not an account outcome or a reason to retry a turn
	// on another account. Keep the original provider-unavailable failure.
	return accountState{}, ""
}

func saveQueried(ctx context.Context, s *store.Store, key string, q codex.Quota, err error, at time.Time) {
	if err != nil {
		message, _ := codex.Redact(err.Error()).(string)
		_ = s.SaveQuotaError(ctx, key, strings.NewReplacer("\n", " ", "\r", " ").Replace(message), at)
		return
	}
	_ = s.SaveQuota(ctx, key, storedQuota(q), at)
}

func (p *fileProvider) useStore(ctx context.Context, s *store.Store) {
	p.store = s
	rows, err := s.Quotas(ctx)
	if err != nil {
		p.logger.Warn("read provider quotas", "error", err)
		return
	}
	p.setQuotas(rows)
}

func (p *fileProvider) setQuotas(rows []store.Quota) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, row := range rows {
		q := codex.Quota{Plan: row.Plan, Credits: row.Credits, CreditState: row.CreditState}
		for _, w := range row.Windows {
			q.Windows = append(q.Windows, codex.QuotaWindow{Label: w.Label, UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt, Severity: w.Severity})
		}
		p.quotas[row.Provider] = q
	}
}

func (p *fileProvider) keepQueried(key string, q codex.Quota, started time.Time) {
	p.mu.Lock()
	before := p.quotas[key]
	next := codex.Quota{Plan: q.Plan, Credits: q.Credits, CreditState: q.CreditState, Windows: append([]codex.QuotaWindow(nil), q.Windows...)}
	if next.CreditState == "" {
		next.CreditState = before.CreditState
	}
	p.quotas[key] = next
	changed := !sameQuota(before, next)
	state := p.state.Accounts[key]
	if creditExhausted(state) && started.After(state.At) {
		switch q.CreditState {
		case "none":
			state.Credit, state.At = "none", started.UTC()
			p.state.Accounts[key] = state
			p.saveAccountState()
			changed = true
		case "usable":
			if state.Credit != "usable" {
				delete(p.state.Accounts, key)
				p.saveAccountState()
				changed = true
			}
		}
	}
	p.mu.Unlock()
	if changed {
		accountChanged(p.dir)
	}
}

func sameQuota(a, b codex.Quota) bool {
	return a.Plan == b.Plan && a.Credits == b.Credits && a.CreditState == b.CreditState && slices.EqualFunc(a.Windows, b.Windows, func(x, y codex.QuotaWindow) bool {
		return x.Label == y.Label && x.UsedPercent == y.UsedPercent && x.Severity == y.Severity && x.ResetsAt.Equal(y.ResetsAt)
	})
}
