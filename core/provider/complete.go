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
	"github.com/almightie0214/igor-theora/core/lang"
)

// ErrAllBlocked says that no account can answer this request or the next: none is signed in, or each is blocked.
var ErrAllBlocked = lang.Errorf("all provider accounts blocked")

// errWholeTurns is why an agent CLI cannot answer a request beside the turn, as one for notes.
var errWholeTurns = lang.Errorf("an agent CLI answers whole turns only")

// ErrNoneHeld says that a request that must change nothing had no other account left than those of agents that run
// commands of their own.
var ErrNoneHeld = lang.Errorf("읽기만 하게 막을 수 있는 계정이 없습니다")

// Blocked is ErrAllBlocked with the accounts that could not answer, for a person to choose what to do.
type Blocked struct {
	Accounts []BlockedAccount
	last     error
	open     bool // an account was left out that can answer another request
	loose    bool // one was, for its agent runs commands of its own
}

type BlockedAccount struct {
	Provider string    `json:"provider"`
	Account  string    `json:"account"`
	Kind     string    `json:"kind"`              // as in codex.FailureDetail
	OpensAt  time.Time `json:"opens_at,omitzero"` // when its quota opens, if it says
}

func (b *Blocked) Error() string   { return ErrAllBlocked.Error() + ": " + b.last.Error() }
func (b *Blocked) Unwrap() []error { return []error{ErrAllBlocked, b.last} }

func (b *Blocked) note(t config.Target, a *account, err error) {
	if !accountBlocked(err) {
		return
	}
	b.last = err
	if slices.ContainsFunc(b.Accounts, func(o BlockedAccount) bool { return o.Provider == t.Provider && o.Account == a.key }) {
		return
	}
	row := BlockedAccount{Provider: t.Provider, Account: a.key, Kind: codex.DescribeFailure(err).Kind}
	if row.Kind == "quota" {
		row.OpensAt = a.full(t.Model).ResetsAt
	}
	b.Accounts = append(b.Accounts, row)
}

type accounts struct {
	providers    Registry
	measureLocks sync.Map // [provider, model] to *sync.Mutex
	measured     sync.Map // [provider, model, account] measured in this process
	reported     sync.Map // target check failures already reported
	states       StateStore
	progress     io.Writer
	home         string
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
	if _, full := a.fullWindow(t.Model); full {
		return nil, &codex.ErrQuotaReached{Body: file.key}
	}
	return a.client, nil
}

// fullWindow is the quota window that keeps the account from model, the one that opens last when several do.
func (a *account) fullWindow(model string) (last codex.QuotaWindow, full bool) {
	for _, w := range a.quota.Windows {
		if w.UsedPercent >= 100 && w.ResetsAt.After(time.Now()) && limits(w.Label, model) && w.ResetsAt.After(last.ResetsAt) {
			last, full = w, true
		}
	}
	return last, full
}

func (a *account) full(model string) codex.QuotaWindow {
	a.mu.Lock()
	defer a.mu.Unlock()
	w, _ := a.fullWindow(model)
	return w
}

// Provider window labels may limit only one model family (e.g. Claude Opus).
func limits(label, model string) bool {
	_, family, scoped := strings.Cut(label, " · ")
	if !scoped {
		return true
	}
	for part := range strings.SplitSeq(strings.ToLower(family), "/") {
		if strings.Contains(strings.ToLower(model), part) {
			return true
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
		if _, full := a.fullWindow(model); !full && time.Since(a.queried) >= time.Minute {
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
	order, _, err := readOrder(r.accounts.dir)
	if err != nil {
		return codex.Response{}, err
	}
	var tried []codex.Tried
	var blocked Blocked
	var left *codex.Left
	var attempted bool
	skipped := map[string]bool{}
	// A target its model's list refuses is skipped once, for every account, and shown as an attempt.
	refused := map[[2]string]bool{}
	list, loose, err := r.candidates(ctx, order, req)
	if err != nil {
		return codex.Response{}, err
	}
	blocked.loose = loose
	// A model that cannot search the web leaves the search to the next one that can. Without one it is the reason.
	unable := func(t config.Target) error {
		if codex.IsCLI(t.Provider) && !codex.IsHeld(t.Provider) {
			return nil
		}
		return req.CheckBuiltin(t.Provider)
	}
	var last error
	for _, t := range r.targets {
		last = cmp.Or(last, unable(t))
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
		if unable(t) != nil {
			continue
		}
		var res codex.Response
		var advance bool
		if p, _ := r.accounts.providers.Find(t.Provider); p.Transport() == "cli" {
			if run == nil {
				blocked.open = true
				continue
			}
			res, err, advance = r.attemptCLI(ctx, &req, p, t, f, run, attempted)
		} else {
			res, err, advance = r.attempt(ctx, req, t, f, skipped, attempted)
		}
		attempted = attempted || res.Account != ""
		if !advance {
			res.Tried, res.Left = tried, left
			return res, err
		}
		a := r.accounts.get(t.Provider, f.key)
		if at := (codex.Destination{Provider: t.Provider, Model: t.Model, Account: f.key}); at == req.Answered {
			left = &codex.Left{Destination: at, Kind: codex.DescribeFailure(err).Kind, Window: a.full(t.Model).Label}
		}
		if trial, ok := attemptRecord(res, err); ok {
			refused[target] = trial.Account == ""
			tried = append(tried, trial)
		}
		last = err
		blocked.note(t, a, err)
	}
	return codex.Response{Tried: tried}, exhaustedTargets(ctx, last, &blocked)
}

func accountBlocked(err error) bool {
	_, quota := errors.AsType[*codex.ErrQuotaReached](err)
	_, rejected := errors.AsType[*codex.ErrProviderRejected](err)
	_, credit := errors.AsType[*codex.ErrCreditExhausted](err)
	return quota || rejected || credit || errors.Is(err, codex.ErrAuthFileInvalid) || errors.Is(err, codex.ErrNotLoggedIn)
}

// A catalog lookup has already tried the provider's available accounts.
func (pool *accounts) skipTarget(err error) bool {
	setting, ok := errors.AsType[*codex.ErrTargetSetting](err)
	if !ok {
		return errors.Is(err, codex.ErrClientVersion) || accountBlocked(err)
	}
	if _, shown := pool.reported.LoadOrStore([2]any{setting.Role, setting.Target}, true); !shown {
		pool.report(err)
	}
	return true
}

func exhaustedTargets(ctx context.Context, last error, blocked *Blocked) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case blocked.loose && last == nil:
		return ErrNoneHeld
	case blocked.loose && blocked.last == nil:
		return fmt.Errorf("%w: %w", ErrNoneHeld, last)
	case blocked.loose:
		return fmt.Errorf("%w: %w", ErrNoneHeld, blocked)
	case blocked.open && last == nil:
		return errWholeTurns
	case last == nil:
		blocked.last = lang.Errorf("%w: configured targets have no accounts", codex.ErrNotLoggedIn)
	case blocked.open || blocked.last == nil:
		return last
	}
	return blocked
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
		_, full := a.fullWindow(t.Model)
		skipped[f.key] = !full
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
