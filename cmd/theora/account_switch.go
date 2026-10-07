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
	tried := make(map[string]bool)
	var result codex.Response
	var err error
	var from, reason, detail string
	for {
		if ctx.Err() != nil {
			return codex.Response{}, ctx.Err()
		}
		file, key, until := p.nextAccount(req.Provider, tried)
		if file == nil {
			if !until.IsZero() {
				return codex.Response{}, &codex.ErrAccountExhausted{Until: until}
			}
			if len(tried) == 0 {
				err = &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", req.Provider, req.Provider)}
			}
			return result, err
		}
		tried[key] = true
		client, loadErr := p.loadClient(req.Provider, file)
		result, err = codex.Response{}, loadErr
		var sent codex.Request
		if err == nil {
			p.updateUserAgent(ctx, req.Provider, file)
			sent = p.accountRequest(key, req)
		}
		if from != "" {
			p.accountSwitch(req.Provider, from, key, reason, detail)
		}
		if err == nil {
			result, err = client.Complete(ctx, sent)
		}
		if ctx.Err() != nil {
			return codex.Response{}, ctx.Err()
		}
		state := p.accountResult(ctx, req.Provider, key, result, err)
		if state.State == "" {
			return result, err
		}
		from, reason, detail = key, state.State, state.Reason
	}
}

// Apply observations to the account that sent the request, never to a newly
// selected priority account. This also keeps quota ownership on the same key.
func (p *fileProvider) accountResult(ctx context.Context, provider, key string, result codex.Response, err error) accountState {
	if result.Quota != nil && p.store != nil {
		p.saveQuota(ctx, key, *result.Quota)
	}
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

// Only the two account errors and non-context failed responses permit switching.
func accountOutcome(result codex.Response, err error, now time.Time) accountState {
	state := accountState{At: now.UTC()}
	var exhausted *codex.ErrAccountExhausted
	var rejected *codex.ErrProviderRejected
	var until time.Time
	switch {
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
		state.Until = until.UTC().Format(time.RFC3339)
	}
	state.Reason = accountDetail(state.Reason)
	return state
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
	// The failed account state was written before selecting the destination.
	conn, err := net.DialTimeout("tcp", p.wake, time.Second)
	if err != nil {
		p.logger.Warn("wake after provider account switch", "provider", provider, "error", err)
		return
	}
	_ = conn.Close()
}
