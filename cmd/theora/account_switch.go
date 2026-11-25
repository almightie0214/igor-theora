package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

const modelUnsupportedCooldown = time.Hour

// Selection and state changes hold the provider mutex; model, query, and refresh I/O do not (§8).
// Keep request-local skips even if a reset passes meanwhile: account, account/model, or CLI target (§8).
func (p *fileProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	if ctx.Value(judgeRequestKey{}) != nil {
		return p.judgeComplete(ctx, req)
	}
	if req.Refresh {
		return p.refreshAccount(ctx, req)
	}
	if req.Provider == "" {
		req.Provider = "codex"
	}
	attempted := make(map[string]attemptSkip)
	sentTargets := make(map[codex.TargetAccount]bool)
	slotFailure := p.prepareAgySkips(ctx, req, attempted)
	var quota *codex.ErrQuotaReached
	var result codex.Response
	var err error
	from, state := p.previousTarget(req)
	var tried []codex.Tried
	for {
		if ctx.Err() != nil {
			return triedError(tried, result, ctx.Err())
		}
		sent, file, key, blocked := p.nextModel(req, attempted, slotFailure)
		if file == nil {
			resp, err := noTarget(req, len(attempted) > 0, blocked, quota, tried, result, err)
			resp.Skipped = filterSkipped(blocked.skipped, sentTargets)
			return resp, err
		}
		if windowTooSmall(sent, req.NeedsWindow) {
			// The chain order stays the priority; a smaller later target is no substitute (§8.4).
			resp, err := triedError(tried, result, &codex.ErrWindowTooSmall{Provider: sent.Provider, Model: sent.Model, ContextTokens: sent.ContextTokens})
			resp.Skipped = filterSkipped(blocked.skipped, sentTargets)
			return resp, err
		}
		tried = appendFailed(tried, result)
		result, err = p.sendAccount(ctx, sent, file, key, from, blocked.switchState(from, state))
		if errors.Is(err, errAgyQuotaSkip) {
			from = codex.TargetAccount{Provider: sent.Provider, Model: sent.Model, Account: key}
			state = accountState{State: "quota"}
			result, err = codex.Response{}, nil // The replacement observation, not a failed turn, owns this skip.
			continue
		}
		if ctx.Err() != nil {
			return triedError(tried, result, ctx.Err())
		}
		if errors.Is(err, errAgyAcquire) {
			slotFailure = err.Error()
			from, state = agyAcquireFailure(sent, key, slotFailure)
			attempted[key] = attemptSkip{reason: "slot"}
			result = codex.Response{} // No process ran; do not attribute a failed usage row.
			continue
		}
		sentTargets[codex.TargetAccount{Provider: sent.Provider, Model: sent.Model, Account: key}] = true
		var scope string
		state, scope = p.accountResult(ctx, sent.Provider, key, sent.Model, result, err)
		if scope == "" {
			if err != nil {
				resp, err := triedError(tried, result, err)
				resp.Skipped = filterSkipped(blocked.skipped, sentTargets)
				return resp, err
			}
			result.Tried = tried
			result.Skipped = filterSkipped(blocked.skipped, sentTargets)
			return result, err
		}
		if state.State == "quota" {
			quota = &codex.ErrQuotaReached{Body: state.Reason}
		}
		attempted[scope] = attemptSkipFromState(state)
		from = codex.TargetAccount{Provider: sent.Provider, Model: sent.Model, Account: key}
	}
}

// agy는 스스로 창을 관리한다(실측 2026-11-25).
func windowTooSmall(sent codex.Request, needs int) bool {
	return sent.Provider != "agy" && sent.ContextTokens > 0 && needs > sent.ContextTokens
}

type attemptSkip struct {
	reason   string
	resetsAt time.Time
}

func attemptSkipFromState(state accountState) attemptSkip {
	switch {
	case creditExhausted(state):
		return attemptSkip{reason: "credit"}
	case state.State == "exhausted":
		until, _ := time.Parse(time.RFC3339, state.Until)
		return attemptSkip{reason: "cooldown", resetsAt: until}
	default:
		return attemptSkip{reason: state.State}
	}
}

func (p *fileProvider) prepareAgySkips(ctx context.Context, req codex.Request, attempted map[string]attemptSkip) string {
	agyTried := make(map[string]bool)
	failure := p.prepareAgyAttempts(ctx, req, agyTried)
	for key := range agyTried {
		attempted[key] = attemptSkip{reason: "slot"}
	}
	return failure
}

func agyAcquireFailure(sent codex.Request, key, failure string) (codex.TargetAccount, accountState) {
	return codex.TargetAccount{Provider: sent.Provider, Model: sent.Model, Account: key}, accountState{State: "slot", Reason: accountDetail(failure)}
}

// Only the last selection's blocks are current; a received usage stop remains a request fact (§8).
func noTarget(req codex.Request, attempted bool, blocked blockedTargets, quota *codex.ErrQuotaReached, tried []codex.Tried, result codex.Response, err error) (codex.Response, error) {
	if quota != nil || len(blocked.windows) > 0 {
		if quota == nil {
			quota = &codex.ErrQuotaReached{}
		}
		for _, held := range blocked.windows {
			quota.Quota.Windows = append(quota.Quota.Windows, held.window)
		}
		return triedError(tried, result, quota)
	}
	if blocked.usage {
		return triedError(tried, result, &codex.ErrAccountExhausted{Until: blocked.until, Body: blocked.cooldown.Body})
	}
	if blocked.slot != "" {
		return triedError(tried, result, fmt.Errorf("%w: %s", codex.ErrProviderUnavailable, blocked.slot))
	}
	if blocked.missing != "" {
		binary := cliBinary(blocked.missing)
		return triedError(tried, result, fmt.Errorf("%w: %s binary missing; install %s, check PATH and log in in terminal with `%s`", codex.ErrProviderUnavailable, blocked.missing, binary, binary))
	}
	if !attempted {
		err = &codex.ErrProviderRejected{Body: fmt.Sprintf("not logged in to %s; run theora login --provider %s", req.Provider, req.Provider)}
	}
	if err != nil {
		return triedError(tried, result, err)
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
	provider := strings.Split(cache.Account, "-")[0]
	state := p.state.Accounts[cache.Account]
	if state.State != "rejected" && state.State != "exhausted" {
		state.State = "order"
		if _, skip := p.quotaSkip(provider, cache.Account, cache.Model, p.now()); skip {
			state.State = "quota"
		}
	}
	return codex.TargetAccount{Provider: provider, Model: cache.Model, Account: cache.Account}, state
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
	if err == nil && result.Status == "failed" {
		err = codex.FailedResponseError(result)
		var rejected *codex.ErrProviderRejected
		if errors.As(err, &rejected) {
			rejected.AuthRevision = result.AuthRevision
		}
	}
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
		if errors.As(err, &rejected) && rejected.AuthRevision != "" {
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

func (p *fileProvider) nextModel(req codex.Request, attempted map[string]attemptSkip, slotFailure string) (codex.Request, *providerFile, string, blockedTargets) {
	var blocked blockedTargets
	targets := append([]codex.Target{{Provider: req.Provider, Model: req.Model, Effort: req.Effort, ServiceTier: req.ServiceTier, ContextTokens: req.ContextTokens}}, req.Fallback...)
	defer func() {
		// A changed skip decision was logged under the mutex; wake outside it.
		if blocked.changed {
			connectProjectWake(p.project, p.wake)
		}
	}()
	for _, target := range targets {
		file, key, seen := p.selectTargetAccount(target, attempted, true, slotFailure)
		for account, reason := range seen.slotSkipped {
			blocked.addSlot(account, reason)
		}
		blocked.addCooldown(seen.cooldown)
		if seen.usage {
			blocked.add(seen.until)
		}
		for _, held := range seen.windows {
			blocked.addWindow(held.account, held.window)
		}
		for _, skip := range seen.skipped {
			blocked.addSkip(skip)
		}
		blocked.changed = blocked.changed || seen.changed
		if seen.slot != "" {
			blocked.slot = seen.slot
		}
		if seen.missing != "" {
			blocked.missing = seen.missing
		}
		if file != nil {
			req.Provider, req.Model, req.Effort, req.ServiceTier, req.ContextTokens = target.Provider, target.Model, target.Effort, target.ServiceTier, target.ContextTokens
			req.Fallback = nil
			return req, file, key, blocked
		}
	}
	if slotFailure != "" {
		blocked.slot = slotFailure
	}
	return req, nil, "", blocked
}

func (p *fileProvider) sendAccount(ctx context.Context, req codex.Request, file *providerFile, key string, from codex.TargetAccount, state accountState) (codex.Response, error) {
	req.CacheTTL = ""
	if req.Provider == "claude" {
		req.CacheTTL = "5m"
	}
	complete, err := p.accountClient(ctx, req.Provider, file)
	if err == nil {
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
		return codex.Response{}, err
	}
	if observer := req.Observer; observer != nil {
		req.Observer = func(event codex.StreamEvent) error {
			event.Target = to
			return observer(event)
		}
	}
	result, err := complete(ctx, req)
	if outcome := accountOutcome(result, err, p.now()); creditExhausted(outcome) {
		p.recordAccountOutcome(req.Provider, key, outcome)
	}
	if err == nil || result.Status == "failed" {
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
// Usage stops and request rejections do not persist account state (§8).
func (p *fileProvider) accountResult(ctx context.Context, provider, key, model string, result codex.Response, err error) (accountState, string) {
	if result.Quota != nil {
		p.saveQuota(ctx, key, *result.Quota)
	}
	p.noteModelUnsupported(provider, key, model, err)
	state := accountOutcome(result, err, p.now())
	if state.State == "" && provider == "agy" && p.agy != nil && errors.Is(err, codex.ErrProviderUnavailable) {
		return p.agyFailureResult(ctx, key, model)
	}
	return p.applyAccountOutcome(ctx, provider, key, model, result, err, state)
}

func (p *fileProvider) applyAccountOutcome(ctx context.Context, provider, key, model string, result codex.Response, err error, state accountState) (accountState, string) {
	switch state.State {
	case "":
		if err == nil && result.Status != "failed" {
			p.markAccountActive(provider, key)
		}
		return state, ""
	case "request":
		return state, key + "\x00" + model
	case "quota":
		var reached *codex.ErrQuotaReached
		if errors.As(err, &reached) && (len(reached.Quota.Windows) > 0 || reached.Quota.CreditState != "") {
			p.saveQuota(ctx, key, reached.Quota)
		}
		// Without a verified window, agy limits only this account and model in this request so other model families stay eligible.
		if p.quotaRecheck(ctx, provider, key, model) && provider != "agy" {
			return state, key
		}
		return state, key + "\x00" + model
	}
	// sendAccount already recorded credit once, even if a balance query released it since.
	if creditExhausted(state) {
		return state, key
	}
	if state.State == "exhausted" && slices.Contains(config.CLIProviders, provider) {
		// sendAccount stamps the selected effort onto the failed response.
		scope := cliTargetKey(provider, model, result.Effort)
		detail := state.Reason
		if result.Error != "" {
			detail = accountDetail(result.Error)
		}
		body := fmt.Sprintf("%s/%s (effort %q): correct model/effort; %s", provider, model, result.Effort, detail)
		p.recordCLICooldown(scope, cliCooldown{Until: state.At.Add(modelUnsupportedCooldown), Body: body})
		return state, scope
	}
	return p.recordAccountOutcome(provider, key, state), key
}

func (p *fileProvider) recordAccountOutcome(provider, key string, state accountState) accountState {
	if state.State == "rejected" && state.AuthRevision != "" && p.accountRevision(provider, key) != state.AuthRevision {
		return state
	}
	p.replacedRejections(provider, true)
	p.mu.Lock()
	// Credit exhaustion wins over rejections, which win over other outcomes (§8).
	prior := p.state.Accounts[key]
	switch {
	case creditExhausted(prior):
		state = prior
	case creditExhausted(state):
		state.Credit = p.quotas[key].CreditState
	case prior.State == "rejected":
		state = prior
	}
	if prior != state {
		p.state.Accounts[key] = state
		p.saveAccountState()
	}
	p.mu.Unlock()
	if prior != state {
		accountChanged(p.dir)
	}
	return state
}

// An empty model checks connected accounts, not request eligibility (§8.4).
func (p *fileProvider) nextAccount(provider, model string, tried map[string]bool) (*providerFile, string, blockedTargets) {
	return p.selectAccount(provider, model, tried, true)
}

func (p *fileProvider) selectAccount(provider, model string, tried map[string]bool, record bool) (*providerFile, string, blockedTargets) {
	var skipped map[string]attemptSkip
	if len(tried) > 0 {
		skipped = make(map[string]attemptSkip, len(tried))
		for key, ok := range tried {
			if ok {
				skipped[key] = attemptSkip{}
			}
		}
	}
	return p.selectTargetAccount(codex.Target{Provider: provider, Model: model}, skipped, record, "")
}

func (p *fileProvider) selectTargetAccount(target codex.Target, tried map[string]attemptSkip, record bool, slotFailure string) (*providerFile, string, blockedTargets) {
	provider, model := target.Provider, target.Model
	slotBlocks := p.agyBlocks(provider)
	var stale map[string]accountState
	if model != "" {
		stale = p.replacedRejections(provider, record)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	keys, blocked := p.accountOrder(provider)
	if len(keys) == 0 {
		reason := "missing"
		if blocked.slot != "" {
			reason = "slot"
		}
		addTargetSkip(&blocked, target, "", reason)
	}
	now := p.now()
	for _, key := range keys {
		if slotBlocks(key) {
			blocked.addSlot(key, errSlotBusy.Error())
			addTargetSkip(&blocked, target, key, "slot")
			continue
		}
		if skip, ok := tried[key]; ok && provider == "agy" && skip.reason == "slot" {
			blocked.addSlot(key, slotFailure)
			addTargetSkip(&blocked, target, key, "slot")
			continue
		}
		if p.accountBlocked(target, key, tried, stale, record, &blocked, now) {
			continue
		}
		if p.targetBlocked(target, key, tried, &blocked, now) {
			continue
		}
		file := p.files[key]
		if file == nil {
			_, number, _ := accountNumberFromKey(provider, key)
			file = &providerFile{path: filepath.Join(p.dir, accountFileName(provider, number, ".json"))}
			if record {
				p.files[key] = file
			}
		}
		return file, key, blocked
	}
	return nil, "", blocked
}

func addTargetSkip(blocked *blockedTargets, target codex.Target, account, reason string) {
	if target.Model != "" {
		blocked.addSkip(codex.Skipped{Provider: target.Provider, Model: target.Model, Account: account, Reason: reason})
	}
}

func filterSkipped(skipped []codex.Skipped, sent map[codex.TargetAccount]bool) []codex.Skipped {
	var kept []codex.Skipped
	for _, entry := range skipped {
		if sent[codex.TargetAccount{Provider: entry.Provider, Model: entry.Model, Account: entry.Account}] {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// Caller holds the provider mutex.
func (p *fileProvider) accountBlocked(target codex.Target, key string, tried map[string]attemptSkip, stale map[string]accountState, record bool, blocked *blockedTargets, now time.Time) bool {
	if target.Model == "" {
		return false
	}
	state := p.state.Accounts[key]
	if until, held := accountExhaustion(state, now); held {
		blocked.add(until)
		reason := "cooldown"
		if creditExhausted(state) {
			reason = "credit"
		}
		blocked.addSkip(codex.Skipped{Provider: target.Provider, Model: target.Model, Account: key, Reason: reason, ResetsAt: until})
		return true
	}
	if state.State == "rejected" && stale[key] != state {
		blocked.addSkip(codex.Skipped{Provider: target.Provider, Model: target.Model, Account: key, Reason: "rejected"})
		return true
	}
	if skip, ok := tried[key]; ok {
		if skip.reason == "quota" && p.recordQuotaSkip(target, key, record, blocked, now) {
			return true
		}
		if skip.reason != "" {
			blocked.addSkip(codex.Skipped{Provider: target.Provider, Model: target.Model, Account: key, Reason: skip.reason, ResetsAt: skip.resetsAt})
		}
		return true
	}
	return p.recordQuotaSkip(target, key, record, blocked, now)
}

// Caller holds the provider mutex.
func (p *fileProvider) recordQuotaSkip(target codex.Target, key string, record bool, blocked *blockedTargets, now time.Time) bool {
	w, skip := p.quotaSkip(target.Provider, key, target.Model, now)
	if record {
		blocked.changed = p.noteSkip(target.Provider, key, target.Model, w, skip) || blocked.changed
	}
	if skip {
		blocked.addWindow(key, w)
		blocked.addSkip(codex.Skipped{Provider: target.Provider, Model: target.Model, Account: key, Reason: "quota", Window: w.Label, ResetsAt: w.ResetsAt})
	}
	return skip
}

// Caller holds the provider mutex. A quota applies across efforts; a CLI rejection does not.
func (p *fileProvider) targetBlocked(target codex.Target, account string, tried map[string]attemptSkip, blocked *blockedTargets, now time.Time) bool {
	if target.Model != "" && slices.Contains(config.CLIProviders, target.Provider) {
		key := cliTargetKey(target.Provider, target.Model, target.Effort)
		if cooldown := p.state.CLICooldowns[key]; cooldown.Until.After(now) {
			blocked.addCooldown(cooldown)
			blocked.addSkip(codex.Skipped{Provider: target.Provider, Model: target.Model, Account: account, Reason: "cooldown", ResetsAt: cooldown.Until})
			return true
		}
		if skip, ok := tried[key]; ok {
			if skip.reason != "" {
				blocked.addSkip(codex.Skipped{Provider: target.Provider, Model: target.Model, Account: account, Reason: skip.reason, ResetsAt: skip.resetsAt})
			}
			return true
		}
	}
	_, ok := tried[account+"\x00"+target.Model]
	return ok
}

func accountExhaustion(state accountState, now time.Time) (time.Time, bool) {
	if creditExhausted(state) {
		return time.Time{}, true
	}
	until, _ := time.Parse(time.RFC3339, state.Until)
	return until, state.State == "exhausted" && until.After(now)
}

// Usage stops do not persist; model denial cools down and credit waits for a balance change (§8).
func accountOutcome(result codex.Response, err error, now time.Time) accountState {
	if err == nil && result.Status == "failed" {
		err = codex.FailedResponseError(result)
	}
	state := accountState{At: now.UTC()}
	var unsupported *codex.ErrModelUnsupported
	var credit *codex.ErrCreditExhausted
	var reached *codex.ErrQuotaReached
	var rejected *codex.ErrProviderRejected
	var request *codex.ErrRequestRejected
	switch {
	case errors.As(err, &unsupported):
		state.State, state.Reason = "exhausted", "model_unsupported: "+unsupported.Body
		state.Until = now.Add(modelUnsupportedCooldown).UTC().Format(time.RFC3339)
	case errors.As(err, &credit):
		state.State, state.Reason = "exhausted", "credit: "+credit.Body
	case errors.As(err, &reached):
		state.State, state.Reason = "quota", reached.Body
	case errors.As(err, &rejected):
		state.State, state.Reason = "rejected", rejected.Body
		state.AuthRevision = rejected.AuthRevision
		if state.AuthRevision == "" {
			state.AuthRevision = result.AuthRevision
		}
	case errors.As(err, &request):
		state.State, state.Reason = "request", request.Body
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
