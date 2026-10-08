package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Selection and state changes hold the provider mutex; model and refresh I/O
// never do. The tried set belongs to this request, even if a reset time passes.
func (p *fileProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	if req.Provider == "" {
		req.Provider = "codex"
	}
	attempted := make(map[string]bool)
	var result codex.Response
	var err error
	from, state := p.previousTarget(req)
	var tried []codex.Tried
	for {
		if ctx.Err() != nil {
			return triedError(tried, result, ctx.Err())
		}
		sent, file, key, until := p.nextModel(req, attempted)
		if file == nil {
			if !until.IsZero() {
				return triedError(tried, result, &codex.ErrAccountExhausted{Until: until})
			}
			if len(attempted) == 0 {
				err = &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", req.Provider, req.Provider)}
			}
			result.Tried = tried
			return result, err
		}
		tried = appendFailed(tried, result)
		attempted[key] = true
		result, err = p.sendAccount(ctx, sent, file, key, from, state)
		if ctx.Err() != nil {
			return triedError(tried, result, ctx.Err())
		}
		state = p.accountResult(ctx, sent.Provider, key, sent.Model, result, err)
		if state.State == "" {
			result.Tried = tried
			return result, err
		}
		from = codex.TargetAccount{Provider: sent.Provider, Model: sent.Model, Account: key}
	}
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
	if state.State != "rejected" {
		state.State = "exhausted"
	}
	return codex.TargetAccount{Provider: strings.Split(cache.Account, "-")[0], Model: cache.Model, Account: cache.Account}, state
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

func (p *fileProvider) nextModel(req codex.Request, attempted map[string]bool) (codex.Request, *providerFile, string, time.Time) {
	targets := append([]codex.Target{{Provider: req.Provider, Model: req.Model, Effort: req.Effort, ServiceTier: req.ServiceTier}}, req.Fallback...)
	var earliest time.Time
	for _, target := range targets {
		file, key, until := p.nextAccount(target.Provider, attempted)
		if file != nil {
			req.Provider, req.Model, req.Effort, req.ServiceTier = target.Provider, target.Model, target.Effort, target.ServiceTier
			req.Fallback = nil
			return req, file, key, time.Time{}
		}
		if !until.IsZero() && (earliest.IsZero() || until.Before(earliest)) {
			earliest = until
		}
	}
	return req, nil, "", earliest
}

func (p *fileProvider) sendAccount(ctx context.Context, req codex.Request, file *providerFile, key string, from codex.TargetAccount, state accountState) (codex.Response, error) {
	client, err := p.loadClient(req.Provider, file)
	if err == nil {
		p.updateUserAgent(ctx, req.Provider, file)
		req = p.accountRequest(key, req)
	}
	// Publish the destination cache record before switch INFO and wake I/O.
	to := codex.TargetAccount{Provider: req.Provider, Model: req.Model, Account: key}
	if from.Account != "" && from != to {
		p.targetSwitch(req, from, to, state)
	}
	if err != nil {
		return codex.Response{}, err
	}
	result, err := client.Complete(ctx, req)
	if err == nil {
		result.Provider, result.Model, result.Account = req.Provider, req.Model, key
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

// Apply observations to the account that sent the request, never to a newly
// selected priority account. This also keeps quota ownership on the same key.
func (p *fileProvider) accountResult(ctx context.Context, provider, key, model string, result codex.Response, err error) accountState {
	if result.Quota != nil && p.store != nil {
		p.saveQuota(ctx, key, *result.Quota)
	}
	p.noteModelUnsupported(provider, key, model, err)
	state := accountOutcome(result, err, p.now())
	if state.State == "" {
		if err == nil && result.Status != "failed" {
			p.markAccountActive(provider, key)
		}
		return state
	}
	p.mu.Lock()
	// Rejection lasts for the child lifetime, including overlapping requests
	// whose success or exhaustion arrives after the rejection was recorded.
	if prior := p.state.Accounts[key]; prior.State == "rejected" {
		state = prior
	} else {
		p.state.Accounts[key] = state
		p.saveAccountState()
	}
	p.mu.Unlock()
	return state
}

func (p *fileProvider) nextAccount(provider string, tried map[string]bool) (*providerFile, string, time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var earliest time.Time
	for _, key := range readAccountOrderIfChanged(p.dir, provider, &p.order, p.logger) {
		state := p.state.Accounts[key]
		until, _ := time.Parse(time.RFC3339, state.Until)
		if state.State == "exhausted" && until.After(p.now()) {
			if earliest.IsZero() || until.Before(earliest) {
				earliest = until
			}
			continue
		}
		if state.State == "rejected" || tried[key] {
			continue
		}
		file := p.files[key]
		if file == nil {
			_, number, _ := accountNumberFromKey(provider, key)
			file = &providerFile{path: filepath.Join(p.dir, accountFileName(provider, number, ".json"))}
			p.files[key] = file
		}
		return file, key, time.Time{}
	}
	return nil, "", earliest
}

// Exhaustion, model denial, rejection, and non-context failed responses permit switching.
func accountOutcome(result codex.Response, err error, now time.Time) accountState {
	state := accountState{At: now.UTC()}
	var unsupported *codex.ErrModelUnsupported
	var exhausted *codex.ErrAccountExhausted
	var rejected *codex.ErrProviderRejected
	var until time.Time
	switch {
	case errors.As(err, &unsupported):
		state.State, state.Reason, until = "exhausted", "model_unsupported: "+unsupported.Body, now.Add(time.Hour)
	case errors.As(err, &exhausted):
		state.State, state.Reason, until = "exhausted", exhausted.Body, exhausted.Until
	case errors.As(err, &rejected):
		state.State, state.Reason = "rejected", rejected.Body
	case err == nil && result.Status == "failed" && result.ErrorCode != "context_length_exceeded":
		state.State, state.Reason = "rejected", result.Error
		switch result.ErrorCode {
		case "usage_limit_reached", "rate_limit_exceeded", "insufficient_quota":
			state.State = "exhausted"
		}
	default:
		return accountState{}
	}
	if state.State == "exhausted" {
		if until.IsZero() {
			until = now.Add(10 * time.Minute)
		}
		if until.After(now.Add(time.Hour)) {
			until = now.Add(time.Hour)
		}
		state.Until = until.UTC().Format(time.RFC3339)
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
	conn, err := net.DialTimeout("tcp", p.wake, time.Second)
	if err != nil {
		p.logger.Warn("wake after provider account switch", "provider", provider, "error", err)
		return
	}
	_ = conn.Close()
}
