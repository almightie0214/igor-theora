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
)

type accounts struct {
	states   AccountState
	progress io.Writer
	dir      string
	http     *http.Client
	mu       sync.Mutex
	files    map[string]*account
}

type account struct {
	pool          *accounts
	provider, key string
	state         State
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
		a := &account{pool: pool, provider: provider, key: key}
		if q, s, ok := pool.states.Load(provider, key); ok {
			a.quota, a.state = q, s
		}
		pool.files[key] = a
	}
	return pool.files[key]
}

func (a *account) available(t target, file accountFile, transport *http.Client) (*codex.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	info, err := os.Stat(file.path)
	if err != nil {
		return nil, err
	}
	if a.client == nil || !info.ModTime().Equal(a.stamp) {
		auth, err := codex.LoadAuth(file.path)
		if err != nil {
			return nil, err
		}
		if auth.Provider != t.Provider {
			return nil, fmt.Errorf("%s: wrong provider in auth file", file.key)
		}
		a.auth, a.stamp = auth, info.ModTime()
		a.client = codex.NewClient(auth, providerPresets[t.Provider](auth), transport)
	}
	if s := a.state; s.RejectedRevision != "" && s.RejectedRevision == a.auth.Revision() {
		return nil, &codex.ErrProviderRejected{Status: s.RejectedStatus, Body: s.Rejected, AuthRevision: s.RejectedRevision}
	}
	if time.Now().Before(a.state.ExhaustedUntil) {
		return nil, &codex.ErrCreditExhausted{Status: a.state.ExhaustedStatus, Body: a.state.Exhausted}
	}
	if time.Now().Before(a.state.Unsupported[t.Model]) {
		return nil, &codex.ErrModelUnsupported{Body: t.Model}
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
	blocked, query := a.recordBlock(model, resp, err)
	if blocked || resp.Quota != nil {
		a.save()
	}
	_, request := errors.AsType[*codex.ErrRequestRejected](err)
	return blocked || request, query
}

func (a *account) recordBlock(model string, resp codex.Response, err error) (blocked, query bool) {
	if rejected, ok := errors.AsType[*codex.ErrProviderRejected](err); ok {
		a.state.Rejected, a.state.RejectedStatus = rejected.Body, rejected.Status
		a.state.RejectedRevision = cmp.Or(rejected.AuthRevision, resp.AuthRevision)
		return true, false
	}
	if exhausted, ok := errors.AsType[*codex.ErrCreditExhausted](err); ok {
		a.state.Exhausted, a.state.ExhaustedStatus = exhausted.Body, exhausted.Status
		a.state.ExhaustedUntil = time.Now().UTC().Add(time.Hour)
		return true, false
	}
	if reached, ok := errors.AsType[*codex.ErrQuotaReached](err); ok {
		codex.MergeQuota(&a.quota, reached.Quota)
		if !a.windowFull(model) && time.Since(a.queried) >= time.Minute {
			a.queried = time.Now()
			return true, true
		}
		return true, false
	}
	if _, ok := errors.AsType[*codex.ErrModelUnsupported](err); ok {
		if a.state.Unsupported == nil {
			a.state.Unsupported = make(map[string]time.Time)
		}
		a.state.Unsupported[model] = time.Now().UTC().Add(time.Hour)
		return true, false
	}
	return false, false
}

func (a *account) recheck(ctx context.Context, client *codex.Client) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if q, err := client.Quota(ctx); err == nil {
		a.mu.Lock()
		codex.MergeQuota(&a.quota, q)
		a.save()
		a.mu.Unlock()
	}
}

func (r *Role) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	order, err := readOrder(r.accounts.dir)
	if err != nil {
		return codex.Response{}, err
	}
	var tried []codex.Tried
	var last error
	skipped := map[string]bool{}
	for _, t := range r.targets {
		files, _, err := accountFiles(r.accounts.dir, t.Provider, order)
		if err != nil {
			return codex.Response{Tried: tried}, err
		}
		req.Model, req.Effort, req.ServiceTier = t.Model, t.Effort, t.ServiceTier
		req.CacheTTL = ""
		if t.Provider == "claude" {
			req.CacheTTL = "5m"
		}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return codex.Response{Tried: tried}, err
			}
			if skipped[f.key] {
				continue
			}
			res, err, advance := r.attempt(ctx, req, t, f, skipped)
			if !advance {
				res.Tried = tried
				return res, err
			}
			if res.Status == "failed" {
				tried = append(tried, codex.Tried{Provider: t.Provider, Model: t.Model, Account: f.key, Usage: res.Usage, ErrorCode: res.ErrorCode})
			}
			last = err
		}
	}
	if ctx.Err() != nil {
		last = ctx.Err()
	} else if last == nil {
		last = fmt.Errorf("%w: configured targets have no accounts", codex.ErrNotLoggedIn)
	}
	return codex.Response{Tried: tried}, last
}

func (r *Role) attempt(ctx context.Context, req codex.Request, t target, f accountFile, skipped map[string]bool) (codex.Response, error, bool) {
	a := r.accounts.get(t.Provider, f.key)
	client, err := a.available(t, f, r.accounts.http)
	if err != nil {
		return codex.Response{}, err, true
	}
	req.Items = reasoningFor(req.Items, f.key)
	res, err := client.Complete(ctx, req)
	res.Provider, res.Model, res.Account = t.Provider, t.Model, f.key
	res.Effort, res.ServiceTier, res.CacheTTL = t.Effort, t.ServiceTier, req.CacheTTL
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
		a.recheck(ctx, client)
	}
	if _, ok := errors.AsType[*codex.ErrQuotaReached](err); ok {
		a.mu.Lock()
		skipped[f.key] = !a.windowFull(t.Model)
		a.mu.Unlock()
	}
	return res, err, advance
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
