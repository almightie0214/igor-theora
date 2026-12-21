package provider

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

var ErrAllBlocked = errors.New("all provider accounts blocked")

type accounts struct {
	providers    Registry
	measureLocks sync.Map // [provider, model] to *sync.Mutex
	measured     sync.Map // [provider, model, account] measured in this process
	reported     sync.Map // target check failures already written to progress
	states       StateStore
	progress     io.Writer
	dir          string
	http         *http.Client
	mu           sync.Mutex
	files        map[string]*account
}

type account struct {
	pool          *accounts
	provider, key string
	mu            sync.Mutex
	stamp         time.Time
	client        *codex.Client
	auth          *codex.Auth
	quota         codex.Quota
	queried       time.Time
}

func (pool *accounts) get(provider, key string) *account {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if pool.files[key] == nil {
		pool.files[key] = &account{pool: pool, provider: provider, key: key}
	}
	return pool.files[key]
}

func (a *account) available(t config.Target, file accountFile, transport *http.Client) (*codex.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	info, err := os.Stat(file.path)
	if err != nil {
		return nil, err
	}
	q, state, _ := a.pool.states.Load(a.provider, a.key)
	a.quota = q
	if a.client == nil || !info.ModTime().Equal(a.stamp) || state != (State{}) {
		p, ok := a.pool.providers.Find(t.Provider)
		if !ok {
			return nil, codex.ErrAuthFileInvalid
		}
		auth, err := file.auth(p)
		if err != nil {
			return nil, err
		}
		a.auth, a.stamp = auth, info.ModTime()
		a.client = codex.NewClient(auth, options(p), transport)
	}
	rejected, err := state.CurrentRejection(a.pool.states, a.provider, a.key, a.auth.Revision())
	if err != nil {
		return nil, err
	}
	if rejected != nil {
		return nil, &codex.ErrProviderRejected{Status: rejected.Status, Body: rejected.Reason, AuthRevision: state.RejectedRevision}
	}
	if a.windowFull(t.Model) {
		return nil, &codex.ErrQuotaReached{Body: file.key}
	}
	return a.client, nil
}

// Provider window labels may limit only one model family (e.g. Claude Opus).
func (a *account) windowFull(model string) bool {
	for _, w := range a.quota.Windows {
		if w.UsedPercent < 100 || !w.ResetsAt.After(time.Now()) {
			continue
		}
		_, family, scoped := strings.Cut(w.Label, " · ")
		if !scoped {
			return true
		}
		for part := range strings.SplitSeq(strings.ToLower(family), "/") {
			if strings.Contains(strings.ToLower(model), part) {
				return true
			}
		}
	}
	return false
}

func (a *account) outcome(model string, resp codex.Response, err error) (skip, query bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if resp.Quota != nil {
		codex.MergeQuota(&a.quota, *resp.Quota)
	}
	if rejected, ok := errors.AsType[*codex.ErrProviderRejected](err); ok {
		state := State{Rejected: rejected.Body, RejectedStatus: rejected.Status, RejectedRevision: cmp.Or(rejected.AuthRevision, resp.AuthRevision)}
		a.saved(a.pool.states.Save(a.provider, a.key, a.quota, &state))
		return true, false
	}
	if err == nil && resp.AuthRevision != "" {
		a.saved(a.pool.states.ClearRejection(a.provider, a.key, resp.AuthRevision))
	}
	if reached, ok := errors.AsType[*codex.ErrQuotaReached](err); ok {
		codex.MergeQuota(&a.quota, reached.Quota)
		a.saved(a.pool.states.Save(a.provider, a.key, a.quota, nil))
		if !a.windowFull(model) && time.Since(a.queried) >= time.Minute {
			a.queried = time.Now()
			return true, true
		}
		return true, false
	}
	if resp.Quota != nil {
		a.saved(a.pool.states.Save(a.provider, a.key, a.quota, nil))
	}
	_, request := errors.AsType[*codex.ErrRequestRejected](err)
	_, exhausted := errors.AsType[*codex.ErrCreditExhausted](err)
	_, unsupported := errors.AsType[*codex.ErrModelUnsupported](err)
	return request || exhausted || unsupported || errors.Is(err, codex.ErrClientVersion), false
}

// The client's read idle deadline ends a stalled query; no fixed limit on top.
func (a *account) recheck(ctx context.Context, client *codex.Client, file accountFile) {
	if q, err := client.Quota(ctx); err == nil {
		err = a.pool.withRegisteredAccount(ctx, []accountFile{file}, func() error {
			a.mu.Lock()
			defer a.mu.Unlock()
			codex.MergeQuota(&a.quota, q)
			return a.pool.states.Save(a.provider, a.key, a.quota, nil)
		})
		if !errors.Is(err, ErrNoAccount) {
			a.saved(err)
		}
	}
}

func (r *Role) Exchange(ctx context.Context, req codex.Request, run RunCLI) (result codex.Response, failure error) {
	defer func() {
		if failure != nil && ctx.Err() == nil {
			failure = codex.DescribeFailure(failure)
		}
	}()
	if err := req.CheckBuiltin(r.targets[0].Provider); err != nil && !codex.IsCLI(r.targets[0].Provider) {
		return codex.Response{}, err
	}
	order, _, err := readOrder(r.accounts.dir)
	if err != nil {
		return codex.Response{}, err
	}
	var tried []codex.Tried
	var last, blocked error
	var attempted bool
	skipped := map[string]bool{}
	// A target its model's list refuses is skipped once, for every account, and shown as an attempt.
	refused := map[[2]string]bool{}
	list, err := r.candidates(ctx, order, req)
	if err != nil {
		return codex.Response{}, err
	}
	for _, candidate := range list {
		t, f := candidate.target, candidate.file
		req.Model, req.Effort, req.ServiceTier = t.Model, t.Effort, t.ServiceTier
		if err := ctx.Err(); err != nil {
			return codex.Response{Tried: tried}, err
		}
		target := [2]string{t.Provider, t.Model}
		if skipped[f.key] || refused[target] {
			continue
		}
		var res codex.Response
		var advance bool
		if p, _ := r.accounts.providers.Find(t.Provider); p.Transport() == "cli" {
			if run == nil {
				continue
			}
			res, err, advance = r.attemptCLI(ctx, &req, p, t, f, run, attempted)
		} else {
			res, err, advance = r.attempt(ctx, req, t, f, skipped, attempted)
		}
		attempted = attempted || res.Account != ""
		if !advance {
			res.Tried = tried
			return res, err
		}
		if trial, ok := attemptRecord(res, err); ok {
			refused[target] = trial.Account == ""
			tried = append(tried, trial)
		}
		last = err
		if accountBlocked(err) {
			blocked = err
		}
	}
	return codex.Response{Tried: tried}, exhaustedTargets(ctx, last, blocked)
}

func accountBlocked(err error) bool {
	_, quota := errors.AsType[*codex.ErrQuotaReached](err)
	_, rejected := errors.AsType[*codex.ErrProviderRejected](err)
	_, credit := errors.AsType[*codex.ErrCreditExhausted](err)
	return quota || rejected || credit || errors.Is(err, codex.ErrAuthFileInvalid)
}

// A catalog lookup has already tried the provider's available accounts.
func (pool *accounts) skipTarget(err error) bool {
	if _, setting := errors.AsType[*codex.ErrTargetSetting](err); !setting {
		return errors.Is(err, codex.ErrClientVersion) || accountBlocked(err)
	}
	if _, shown := pool.reported.LoadOrStore(err.Error(), true); !shown {
		fmt.Fprintln(pool.progress, err)
	}
	return true
}

func exhaustedTargets(ctx context.Context, last, blocked error) error {
	if ctx.Err() != nil {
		last = ctx.Err()
	} else if last == nil {
		last = fmt.Errorf("%w: configured targets have no accounts", codex.ErrNotLoggedIn)
	} else if blocked != nil {
		last = fmt.Errorf("%w: %w", ErrAllBlocked, blocked)
	}
	return last
}

// attemptRecord is what a candidate that did not answer leaves in the attempt list: the
// account's failure, or, without an account, why its model's list refuses the target.
func attemptRecord(res codex.Response, err error) (codex.Tried, bool) {
	if res.Model == "" {
		return codex.Tried{}, false
	}
	trial := codex.Tried{Provider: res.Provider, Model: res.Model, Account: res.Account, FailureDetail: codex.DescribeFailure(err).FailureDetail}
	if res.Status == "failed" {
		trial.Usage = &res.Usage
	}
	return trial, true
}

func (r *Role) attempt(ctx context.Context, req codex.Request, t config.Target, f accountFile, skipped map[string]bool, restart bool) (codex.Response, error, bool) {
	a := r.accounts.get(t.Provider, f.key)
	client, err := a.available(t, f, r.accounts.http)
	if err != nil {
		return codex.Response{}, err, true
	}
	if err := req.CheckBuiltin(t.Provider); err != nil {
		return codex.Response{}, err, false
	}
	if err := r.checkTarget(ctx, client, a, t, f); err != nil {
		if r.accounts.skipTarget(err) {
			return codex.Response{Provider: t.Provider, Model: t.Model}, err, true
		}
		return codex.Response{}, err, false
	}
	// A catalog refresh can discover that this account's credentials were rejected.
	client, err = a.available(t, f, r.accounts.http)
	if err != nil {
		return codex.Response{}, err, true
	}
	req = issuedTo(req, codex.Destination{Provider: t.Provider, Model: t.Model, Account: f.key})
	if restart && req.Stream != nil {
		req.Stream(codex.StreamEvent{Restart: true})
	}
	res, err := client.Complete(ctx, req)
	res.Provider, res.Model, res.Account = t.Provider, t.Model, f.key
	res.Effort, res.ServiceTier = t.Effort, t.ServiceTier
	if ctx.Err() != nil {
		return res, ctx.Err(), false
	}
	for i := range res.Items {
		if res.Items[i].Kind == "reasoning" {
			res.Items[i].ReasoningAccount = f.key
		}
	}
	if res.Status == "failed" && err == nil {
		err = codex.FailedResponseError(res)
	}
	advance, query := a.outcome(t.Model, res, err)
	if query {
		a.recheck(ctx, client, f)
	}
	if _, ok := errors.AsType[*codex.ErrQuotaReached](err); ok {
		a.mu.Lock()
		skipped[f.key] = !a.windowFull(t.Model)
		a.mu.Unlock()
	}
	return res, err, advance
}

// issuedTo keeps only what the destination itself issued: its encrypted reasoning and its routing token.
func issuedTo(req codex.Request, to codex.Destination) codex.Request {
	req.Destination = to
	req.Items = reasoningFor(req.Items, to.Account)
	if req.Route.Destination != to {
		req.Route = codex.Route{}
	}
	return req
}

// Provider-specific encrypted reasoning and signatures belong to the issuing account.
// Keep the conversation and tool results when retrying with another account.
func reasoningFor(items []codex.Item, account string) []codex.Item {
	foreign := func(item codex.Item) bool { return item.Kind == "reasoning" && item.ReasoningAccount != account }
	if !slices.ContainsFunc(items, foreign) {
		return items
	}
	return slices.DeleteFunc(slices.Clone(items), foreign)
}
