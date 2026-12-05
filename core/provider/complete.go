package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type accounts struct {
	dir   string
	http  *http.Client
	mu    sync.Mutex
	files map[string]*account
}

type account struct {
	mu                  sync.Mutex
	stamp               time.Time
	client              *codex.Client
	auth                *codex.Auth
	quota               *codex.Quota
	rejected, exhausted error
	rejectedRevision    string
	unsupported         map[string]time.Time
	queried             time.Time
}

func (pool *accounts) get(key string) *account {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if pool.files[key] == nil {
		pool.files[key] = &account{unsupported: map[string]time.Time{}}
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
	if a.rejected != nil && a.rejectedRevision == a.auth.Revision() {
		return nil, a.rejected
	}
	if a.exhausted != nil {
		return nil, a.exhausted
	}
	if time.Now().Before(a.unsupported[t.Model]) {
		return nil, &codex.ErrModelUnsupported{Body: t.Model}
	}
	if a.windowFull(t.Model) {
		return nil, &codex.ErrQuotaReached{Body: file.key}
	}
	return a.client, nil
}

// Provider window labels may limit only one model family (e.g. Claude Opus).
func (a *account) windowFull(model string) bool {
	if a.quota == nil {
		return false
	}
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
		a.quota = codex.MergeQuota(a.quota, *resp.Quota)
	}
	if err == nil {
		return false, false
	}
	if rejected, ok := errors.AsType[*codex.ErrProviderRejected](err); ok {
		a.rejected = err
		a.rejectedRevision = rejected.AuthRevision
		if a.rejectedRevision == "" {
			a.rejectedRevision = resp.AuthRevision
		}
		return true, false
	}
	if _, ok := errors.AsType[*codex.ErrCreditExhausted](err); ok {
		a.exhausted = err
		return true, false
	}
	if reached, ok := errors.AsType[*codex.ErrQuotaReached](err); ok {
		a.quota = codex.MergeQuota(a.quota, reached.Quota)
		if !a.windowFull(model) && time.Since(a.queried) >= time.Minute {
			a.queried = time.Now()
			return true, true
		}
		return true, false
	}
	if _, ok := errors.AsType[*codex.ErrModelUnsupported](err); ok {
		a.unsupported[model] = time.Now().Add(time.Hour)
		return true, false
	}
	_, request := errors.AsType[*codex.ErrRequestRejected](err)
	return request, false
}

func (a *account) recheck(ctx context.Context, client *codex.Client) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if q, err := client.Quota(ctx); err == nil {
		a.mu.Lock()
		a.quota = codex.MergeQuota(a.quota, q)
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
	a := r.accounts.get(f.key)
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
