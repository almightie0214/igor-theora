package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// creditsCache is credits.json, read again only when its mtime changes.
type creditsCache struct {
	stamp time.Time
	allow map[string]bool
}

// blockedTargets summarizes targets one Complete could not use because of
// usage or model support. until is the earliest known reset (zero if none).
type blockedTargets struct {
	until   time.Time
	usage   bool
	changed bool
}

func (b *blockedTargets) add(until time.Time) {
	b.usage = true
	if !until.IsZero() && (b.until.IsZero() || until.Before(b.until)) {
		b.until = until
	}
}

// readCreditsIfChanged follows the accounts.json rules: a missing provider or
// file is false, and an invalid file is one WARN and read as missing.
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
	data, err := os.ReadFile(path)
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

// windowApplies: a "<period> · <name>" window belongs to models whose lower
// case id contains the lower case name; any other window covers the account.
func windowApplies(label, model string) bool {
	_, name, scoped := strings.Cut(label, " · ")
	return !scoped || strings.Contains(strings.ToLower(model), strings.ToLower(name))
}

// quotaSkip finds the judged window that keeps key from serving model: at
// 100% or more, applying to model, with a known reset still ahead. Credits
// keep the target when allowed and not known to be absent.
// Caller holds the provider mutex.
func (p *fileProvider) quotaSkip(provider, key, model string, now time.Time) (codex.QuotaWindow, bool) {
	return p.skipWindow(provider, key, now, func(label string) bool { return windowApplies(label, model) })
}

// skipWindow is quotaSkip over the windows that applies accepts.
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
	if !found || (p.readCreditsIfChanged()[provider] && q.CreditState != "none") {
		return codex.QuotaWindow{}, false
	}
	return full, true
}

// pollDue lists, in key order, the accounts with an auth file and a window
// skipped now whose last query (success or failure) is at least ten minutes
// old (§17.39-4).
func (p *fileProvider) pollDue() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	keys := []string{}
	for key := range p.quotas {
		provider, _, _ := strings.Cut(key, "-")
		if last := p.queried[key]; !last.IsZero() && now.Before(last.Add(10*time.Minute)) {
			continue
		}
		// A logged-out account keeps its quota row but has nothing to query.
		if !accountFileExists(p.dir, provider, key) {
			continue
		}
		if _, skip := p.skipWindow(provider, key, now, func(string) bool { return true }); skip {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// noteSkip logs a changed skip decision for (key, model) once.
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
		"used_percent", w.UsedPercent, "resets_at", w.ResetsAt, "credits", p.credits.allow[provider], "credit_state", p.quotas[key].CreditState)
	return true
}

// quotaRecheck judges again after a usage stop. A target that still looks
// usable is queried once (15 s, at most once a minute per account) and judged
// again; true means the stop was transient.
func (p *fileProvider) quotaRecheck(ctx context.Context, provider, key, model string) bool {
	p.mu.Lock()
	_, skip := p.quotaSkip(provider, key, model, p.now())
	last := p.queried[key]
	p.mu.Unlock()
	if skip {
		return false
	}
	if last.IsZero() || !p.now().Before(last.Add(time.Minute)) {
		queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		q, err := p.quota(queryCtx, key)
		cancel()
		if p.store != nil && ctx.Err() == nil {
			saveQueried(ctx, p.store, key, q, err, p.now())
		}
		connectProjectWake(p.project, p.wake)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, skip = p.quotaSkip(provider, key, model, p.now())
	return !skip
}

// saveQueried is the refresh result rule: success replaces the stored value,
// failure keeps it and records one scrubbed line.
func saveQueried(ctx context.Context, s *store.Store, key string, q codex.Quota, err error, at time.Time) {
	if err != nil {
		message, _ := codex.Redact(err.Error()).(string)
		_ = s.SaveQuotaError(ctx, key, strings.NewReplacer("\n", " ", "\r", " ").Replace(message), at)
		return
	}
	_ = s.SaveQuota(ctx, key, storedQuota(q), at)
}

// useStore attaches the store and loads the quota table as the memory copy.
func (p *fileProvider) useStore(ctx context.Context, s *store.Store) {
	p.store = s
	rows, err := s.Quotas(ctx)
	if err != nil {
		p.logger.Warn("read provider quotas", "error", err)
		return
	}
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

// keepQueried applies SaveQuota to the memory copy: the query replaces plan,
// credits, and windows; an empty credit state keeps the previous one.
func (p *fileProvider) keepQueried(key string, q codex.Quota) {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := codex.Quota{Plan: q.Plan, Credits: q.Credits, CreditState: q.CreditState, Windows: append([]codex.QuotaWindow(nil), q.Windows...)}
	if next.CreditState == "" {
		next.CreditState = p.quotas[key].CreditState
	}
	p.quotas[key] = next
}
