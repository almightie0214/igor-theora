package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// Selection and state changes hold the provider mutex; model, query, and refresh I/O do not (§8.4).
// This request's attempted set is an account, or an account and model after a usage stop, even if a reset passes meanwhile (§8.4).
func (p *fileProvider) Complete(ctx context.Context, req codex.Request) (reply codex.Response, failure error) {
	if ctx.Value(judgeRequestKey{}) != nil {
		return p.judgeComplete(ctx, req)
	}
	if req.Refresh {
		return p.refreshAccount(ctx, req)
	}
	p.mu.Lock()
	version := p.settingsVersion
	p.mu.Unlock()
	if req.SettingsVersion != nil {
		version = *req.SettingsVersion
	}
	req.SettingsVersion = &version
	var uses []codex.AuthUse
	defer func() { reply.AuthUses = uses }()
	if req.Provider == "" {
		req.Provider = "codex"
	}
	attempted := make(map[string]bool)
	var blocked blockedTargets
	var result codex.Response
	var err error
	from, state := p.previousTarget(req)
	var tried []codex.Tried
	for {
		if ctx.Err() != nil {
			return triedError(tried, result, ctx.Err())
		}
		sent, file, key := p.nextModel(req, attempted, &blocked)
		if file == nil {
			return noTarget(req, len(attempted) > 0, blocked, tried, result, err)
		}
		if sent.ContextTokens > 0 && req.NeedsWindow > sent.ContextTokens {
			// The chain order stays the priority; a smaller later target is no substitute (§8.4).
			return triedError(tried, result, &codex.ErrWindowTooSmall{Provider: sent.Provider, Model: sent.Model, ContextTokens: sent.ContextTokens})
		}
		tried = appendFailed(tried, result)
		result, err = p.sendAccount(ctx, sent, file, key, from, state)
		uses = append(uses, result.AuthUses...)
		if ctx.Err() != nil {
			return triedError(tried, result, ctx.Err())
		}
		var scope string
		state, scope = p.accountResult(ctx, sent.Provider, key, sent.Model, result, err, version)
		if scope == "" {
			result.Tried = tried
			return result, err
		}
		blocked.usage = blocked.usage || state.State == "quota"
		attempted[scope] = true
		from = codex.TargetAccount{Provider: sent.Provider, Model: sent.Model, Account: key}
	}
}

// Usage and model-support blocks win over the last rejection, with the earliest known reset (§8.4).
func noTarget(req codex.Request, attempted bool, blocked blockedTargets, tried []codex.Tried, result codex.Response, err error) (codex.Response, error) {
	if blocked.usage {
		return triedError(tried, result, &codex.ErrAccountExhausted{Until: blocked.until})
	}
	if !attempted {
		err = &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", req.Provider, req.Provider)}
	}
	result.Tried = tried
	return result, err
}

func (p *fileProvider) previousTarget(req codex.Request) (codex.TargetAccount, accountState) {
	key := req.CacheKey
	if key == "" {
		key = req.RunID
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cache := p.state.CacheKeys[key]
	if cache.Model == "" {
		return codex.TargetAccount{}, accountState{}
	}
	state := p.state.Accounts[cache.Account]
	if state.State != "rejected" && state.State != "exhausted" {
		state.State = "quota"
	}
	return codex.TargetAccount{Provider: strings.Split(cache.Account, "-")[0], Model: cache.Model, Account: cache.Account}, state
}

// Reading another account's prefix would create a different cache instead of extending this one.
func (p *fileProvider) refreshAccount(ctx context.Context, req codex.Request) (codex.Response, error) {
	from, state := p.previousTarget(req)
	if from.Account == "" || from.Provider != req.Provider || from.Model != req.Model || state.State == "rejected" || state.State == "exhausted" {
		return codex.Response{}, codex.ErrRefreshSkipped
	}
	p.mu.Lock()
	_, skip := p.quotaSkip(req.Provider, from.Account, req.Model, p.now())
	file := p.files[from.Account]
	if !skip && file == nil {
		_, number, _ := accountNumberFromKey(req.Provider, from.Account)
		file = &providerFile{path: filepath.Join(p.dir, accountFileName(req.Provider, number, ".json"))}
		p.files[from.Account] = file
	}
	p.mu.Unlock()
	if skip {
		return codex.Response{}, codex.ErrRefreshSkipped
	}
	result, err := p.sendAccount(ctx, req, file, from.Account, from, state)
	if result.Quota != nil {
		p.saveQuota(ctx, from.Account, *result.Quota)
	}
	var reached *codex.ErrQuotaReached
	if errors.As(err, &reached) && (len(reached.Quota.Windows) > 0 || reached.Quota.CreditState != "") {
		p.saveQuota(ctx, from.Account, reached.Quota)
	}
	return result, err
}

type judgeRequestKey struct{}

// Judging reads account eligibility but is not a turn of the account's conversation (§8.4).
func (p *fileProvider) judgeComplete(ctx context.Context, req codex.Request) (codex.Response, error) {
	file, key, _ := p.nextAccount(req.Provider, req.Model, nil)
	if file == nil {
		return codex.Response{}, codex.ErrNotLoggedIn
	}
	result, err := p.sendAccount(ctx, req, file, key, codex.TargetAccount{}, accountState{})
	if result.Quota != nil {
		p.saveQuota(context.WithoutCancel(ctx), key, *result.Quota)
	}
	var reached *codex.ErrQuotaReached
	if errors.As(err, &reached) && (len(reached.Quota.Windows) > 0 || reached.Quota.CreditState != "") {
		p.saveQuota(context.WithoutCancel(ctx), key, reached.Quota)
	}
	if err != nil {
		var rejected *codex.ErrProviderRejected
		revision := ""
		if errors.As(err, &rejected) && rejected.Status == 401 && rejected.AuthRevision != "" {
			revision = judgeIdentity(&config.Judge{Provider: req.Provider, Model: req.Model}, rejected.AuthRevision)
		}
		err = keyedJudgeError{err: err, revision: revision}
	}
	return result, err
}

func appendFailed(tried []codex.Tried, result codex.Response) []codex.Tried {
	if result.Status == "failed" {
		tried = append(tried, codex.Tried{Provider: result.Provider, Model: result.Model, Account: result.Account, ErrorCode: result.ErrorCode, Usage: result.Usage})
	}
	return tried
}

func triedError(tried []codex.Tried, result codex.Response, err error) (codex.Response, error) {
	return codex.Response{Tried: appendFailed(tried, result)}, err
}

func (p *fileProvider) nextModel(req codex.Request, attempted map[string]bool, blocked *blockedTargets) (codex.Request, *providerFile, string) {
	targets := append([]codex.Target{{Provider: req.Provider, Model: req.Model, Effort: req.Effort, ServiceTier: req.ServiceTier, ContextTokens: req.ContextTokens}}, req.Fallback...)
	defer func() {
		// A changed skip decision was logged under the mutex; wake outside it.
		if blocked.changed {
			blocked.changed = false
			connectProjectWake(p.project, p.wake)
		}
	}()
	for _, target := range targets {
		file, key, seen := p.nextAccount(target.Provider, target.Model, attempted, true)
		if seen.usage {
			blocked.add(seen.until)
		}
		blocked.changed = blocked.changed || seen.changed
		if file != nil {
			req.Provider, req.Model, req.Effort, req.ServiceTier, req.ContextTokens = target.Provider, target.Model, target.Effort, target.ServiceTier, target.ContextTokens
			req.Fallback = nil
			return req, file, key
		}
	}
	return req, nil, ""
}

func (p *fileProvider) sendAccount(ctx context.Context, req codex.Request, file *providerFile, key string, from codex.TargetAccount, state accountState) (codex.Response, error) {
	req.CacheTTL = ""
	if req.Provider == "claude" {
		req.CacheTTL = "5m"
	}
	client, err := p.loadClient(req.Provider, file)
	if err == nil {
		p.updateUserAgent(ctx, req.Provider, file)
		if ctx.Value(judgeRequestKey{}) == nil {
			req = p.accountRequest(key, req)
		}
	}
	// Publish the destination cache record before switch INFO and wake I/O.
	to := codex.TargetAccount{Provider: req.Provider, Model: req.Model, Account: key}
	if from.Account != "" && from != to {
		p.targetSwitch(req, from, to, state)
	}
	if err != nil {
		var rejected *codex.ErrProviderRejected
		if errors.As(err, &rejected) && !rejected.AuthStamp.IsZero() {
			return codex.Response{AuthStamp: rejected.AuthStamp, AuthUses: []codex.AuthUse{{File: filepath.Base(file.path), Stamp: rejected.AuthStamp}}}, err
		}
		return codex.Response{}, err
	}
	if observer := req.Observer; observer != nil {
		req.Observer = func(event codex.StreamEvent) error {
			event.Target = to
			return observer(event)
		}
	}
	result, err := client.Complete(ctx, req)
	var rejected *codex.ErrProviderRejected
	if result.AuthStamp.IsZero() && errors.As(err, &rejected) {
		result.AuthStamp = rejected.AuthStamp
	}
	if !result.AuthStamp.IsZero() || result.AuthRevision != "" {
		result.AuthUses = append(result.AuthUses, codex.AuthUse{File: filepath.Base(file.path), Stamp: result.AuthStamp})
	}
	if err == nil {
		result.Provider, result.Model, result.Account = req.Provider, req.Model, key
		result.CacheTTL, result.Effort, result.ServiceTier = req.CacheTTL, req.Effort, req.ServiceTier
		result.Refresh = req.Refresh
	}
	return result, err
}

func (p *fileProvider) targetSwitch(req codex.Request, from, to codex.TargetAccount, state accountState) {
	if from.Provider == to.Provider && from.Model == to.Model {
		p.accountSwitch(to.Provider, from.Account, to.Account, state.State, state.Reason)
		return
	}
	p.logger.Info("provider model switch", "run", req.RunID, "cache_key", req.CacheKey,
		"from", from.Provider+"/"+from.Model+"@"+from.Account, "to", to.Provider+"/"+to.Model+"@"+to.Account, "reason", state.State, "detail", state.Reason)
	p.wakeAccountSwitch(to.Provider)
}

// Observations stay on the account that sent the request, not a newly selected priority account.
// A usage stop never writes accounts.state (§8.4).
func (p *fileProvider) accountResult(ctx context.Context, provider, key, model string, result codex.Response, err error, version uint64) (accountState, string) {
	if result.Quota != nil {
		p.saveQuota(ctx, key, *result.Quota)
	}
	p.noteModelUnsupported(provider, key, model, err)
	state := accountOutcome(result, err, p.now())
	switch state.State {
	case "":
		if err == nil && result.Status != "failed" {
			p.markAccountActive(provider, key, result, version)
		}
		return state, ""
	case "quota":
		var reached *codex.ErrQuotaReached
		if errors.As(err, &reached) && (len(reached.Quota.Windows) > 0 || reached.Quota.CreditState != "") {
			p.saveQuota(ctx, key, reached.Quota)
		}
		if p.quotaRecheck(ctx, provider, key, model) {
			return state, key
		}
		return state, key + "\x00" + model
	}
	return p.writeAccountOutcome(key, result, state, version), key
}

func (p *fileProvider) writeAccountOutcome(key string, result codex.Response, state accountState, version uint64) accountState {
	p.mu.Lock()
	if state.State == "rejected" && !p.currentAccountResult(key, result, version) {
		p.mu.Unlock()
		return state
	}
	prior := p.state.Accounts[key]
	if p.keepAccountRejection(key, result, version) {
		state = prior
	} else {
		if state.State == "rejected" && p.files[key] != nil {
			p.files[key].deniedStamp = result.AuthStamp
		}
		p.state.Accounts[key] = state
		p.saveAccountState()
	}
	p.mu.Unlock()
	if prior != state {
		accountChanged(p.dir)
	}
	return state
}

// Caller holds the provider mutex through the outcome update.
func (p *fileProvider) currentAccountResult(key string, result codex.Response, version uint64) bool {
	if version != p.settingsVersion {
		return false
	}
	file := p.files[key]
	if file == nil {
		return true
	}
	stamp := result.AuthStamp
	info, err := os.Stat(file.path)
	if !stamp.IsZero() && err == nil && !info.ModTime().Equal(stamp) {
		return false
	}
	// An unknown failed read cannot identify a newly visible credential file.
	if stamp.IsZero() && result.AuthRevision == "" && err == nil {
		return false
	}
	return true
}

// Only a current result from changed credentials can replace a prior rejection (§8.4).
func (p *fileProvider) keepAccountRejection(key string, result codex.Response, version uint64) bool {
	if p.state.Accounts[key].State != "rejected" {
		return false
	}
	file := p.files[key]
	return file == nil || result.AuthStamp.IsZero() || file.deniedStamp.Equal(result.AuthStamp) || !p.currentAccountResult(key, result, version)
}

// An empty model checks connected accounts, not request eligibility (§8.4).
func (p *fileProvider) nextAccount(provider, model string, tried map[string]bool, checkCredentials ...bool) (*providerFile, string, blockedTargets) {
	return p.selectAccount(provider, model, tried, true, checkCredentials...)
}

func (p *fileProvider) selectAccount(provider, model string, tried map[string]bool, record bool, checkCredentials ...bool) (*providerFile, string, blockedTargets) {
	changed := false
	p.mu.Lock()
	defer func() {
		p.mu.Unlock()
		if changed {
			accountChanged(p.dir)
		}
	}()
	var blocked blockedTargets
	now := p.now()
	for _, key := range readAccountOrderIfChanged(p.dir, provider, &p.order, p.logger) {
		file := p.accountFile(provider, key, record)
		if model != "" {
			if record && len(checkCredentials) > 0 && checkCredentials[0] {
				changed = p.checkRejectedCredentials(key, file) || changed
			}
			state := p.state.Accounts[key]
			until, _ := time.Parse(time.RFC3339, state.Until)
			if state.State == "exhausted" && until.After(now) {
				blocked.add(until)
				continue
			}
			if state.State == "rejected" || tried[key] {
				continue
			}
			w, skip := p.quotaSkip(provider, key, model, now)
			if record {
				blocked.changed = p.noteSkip(provider, key, model, w, skip) || blocked.changed
			}
			if skip {
				blocked.add(w.ResetsAt)
				continue
			}
		}
		if tried[key+"\x00"+model] {
			continue
		}
		return file, key, blocked
	}
	return nil, "", blocked
}

// Caller holds the provider mutex; read-only selection must not register a file.
func (p *fileProvider) accountFile(provider, key string, record bool) *providerFile {
	file := p.files[key]
	if file == nil {
		_, number, _ := accountNumberFromKey(provider, key)
		file = &providerFile{path: filepath.Join(p.dir, accountFileName(provider, number, ".json"))}
		if record {
			p.files[key] = file
		}
	}
	return file
}

// A usage stop is not account exhaustion; only model denial and credit exhaustion take the one-hour cooldown (§8.4).
func accountOutcome(result codex.Response, err error, now time.Time) accountState {
	state := accountState{At: now.UTC()}
	var unsupported *codex.ErrModelUnsupported
	var credit *codex.ErrCreditExhausted
	var reached *codex.ErrQuotaReached
	var rejected *codex.ErrProviderRejected
	switch {
	case errors.As(err, &unsupported):
		state.State, state.Reason = "exhausted", "model_unsupported: "+unsupported.Body
		state.Until = now.Add(time.Hour).UTC().Format(time.RFC3339)
	case errors.As(err, &credit):
		state.State, state.Reason = "exhausted", "credit: "+credit.Body
		state.Until = now.Add(time.Hour).UTC().Format(time.RFC3339)
	case errors.As(err, &reached):
		state.State, state.Reason = "quota", reached.Body
	case errors.As(err, &rejected):
		state.State, state.Reason = "rejected", rejected.Body
	case err == nil && result.Status == "failed" && result.ErrorCode != "context_length_exceeded":
		state.State, state.Reason = "rejected", result.Error
		switch result.ErrorCode {
		case "usage_limit_reached", "rate_limit_exceeded", "insufficient_quota":
			state.State = "quota"
		}
	default:
		return accountState{}
	}
	state.Reason = accountDetail(state.Reason)
	return state
}

func (p *fileProvider) noteModelUnsupported(provider, key, model string, err error) {
	var unsupported *codex.ErrModelUnsupported
	if !errors.As(err, &unsupported) {
		return
	}
	p.logger.Warn("provider model unsupported", "provider", provider, "account", key, "model", model, "body", accountDetail(unsupported.Body))
}

func accountDetail(detail string) string {
	detail, _ = codex.Redact(detail).(string)
	runes := []rune(strings.Join(strings.Fields(detail), " "))
	if len(runes) > 200 {
		runes = runes[:200]
	}
	return string(runes)
}

func (p *fileProvider) accountSwitch(provider, from, to, reason, detail string) {
	p.logger.Info("provider account switch", "provider", provider, "from", from, "to", to, "reason", reason, "detail", detail)
	p.wakeAccountSwitch(provider)
}

func (p *fileProvider) wakeAccountSwitch(provider string) {
	// The failed account state was written before selecting the destination.
	conn, err := dialProjectWake(context.Background(), p.project, p.wake)
	if err != nil {
		p.logger.Warn("wake after provider account switch", "provider", provider, "error", err)
		return
	}
	_ = conn.Close()
}
