package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/crew"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localAccountCommand struct {
	Project     flow.ProjectKey
	Command     string
	Action      string
	Account     studio.AccountID
	Revision    uint64
	Name        string
	Concurrency uint32
	Priority    int
}

type localAccountReceipt struct {
	Project flow.ProjectKey
	Command string
	Action  string
	Account studio.OperatorAccount
}

type localAccountObservationRequest struct {
	Project flow.ProjectKey
	Account studio.AccountID
}

// Global administration is gated separately from Project mutation authority.
// No caller-supplied group, auth, grant or raw provider identity is accepted.
func (h *LocalAPI) accountRoutes(owner *studio.Store) {
	h.accountConnectionRoutes(owner)
	h.routes["/api/studio/accounts/observe"] = localRoute{admin: true, mutation: true, execute: localCommand(func(ctx context.Context, c localAccountObservationRequest) (any, error) {
		observed, err := owner.ObserveCodex(ctx, c.Account)
		return struct {
			Project flow.ProjectKey
			Account studio.AccountID
			Catalog studio.CatalogObservation
			Quota   studio.QuotaObservation
		}{c.Project, c.Account, observed.Catalog, observed.Quota}, err
	})}
	h.routes["/api/studio/accounts/query"] = localRoute{admin: true, execute: localCommand(func(ctx context.Context, _ localQuery) (any, error) {
		accounts, err := owner.OperatorAccounts(ctx)
		return struct {
			Project   flow.ProjectKey
			Mutations bool
			Accounts  []studio.OperatorAccount
		}{h.config.Project, h.config.Mutations, accounts}, err
	})}
	h.routes["/api/studio/accounts/command"] = localRoute{admin: true, mutation: true, execute: localCommand(func(ctx context.Context, c localAccountCommand) (any, error) {
		command := studio.OperatorAccountCommand{Command: c.Command, ID: c.Account, ExpectedRevision: c.Revision, Name: c.Name}
		var account studio.OperatorAccount
		var err error
		switch c.Action {
		case "create":
			account, err = owner.CreateOAuthAccount(ctx, command)
		case "rename":
			account, err = owner.RenameAccount(ctx, command)
		case "configure":
			account, err = owner.ConfigureOAuthOperations(ctx, command, c.Concurrency, c.Priority)
		case "disable", "disconnect":
			account, err = owner.AccountLifecycle(ctx, studio.AccountLifecycleCommand{Command: c.Command, ID: c.Account, ExpectedRevision: c.Revision, Action: c.Action})
		default:
			return nil, studio.ErrConflict
		}
		return localAccountReceipt{c.Project, c.Command, c.Action, account}, err
	})}
	// Acquisition is intentionally one-shot, unlike durable metadata commands.
	// A login URL is returned only on begin, never through account/status queries.
	for _, action := range []string{"begin", "status", "cancel"} {
		h.routes["/api/studio/accounts/login/"+action] = localRoute{admin: true, mutation: action != "status", execute: localCommand(func(ctx context.Context, c localLoginCommand) (any, error) {
			return h.accountLogin(ctx, action, c)
		})}
	}
}

// Explicit selection connects just this account through Crew's authority. A
// successful OAuth grant alone never authorizes the entire global registry.
func (h *LocalAPI) accountConnectionRoutes(owner *studio.Store) {
	h.routes["/api/studio/accounts/connections"] = localRoute{admin: true, execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return h.accountAuthority.ConnectedAccounts(ctx, crew.ProjectKey(c.Project))
	})}
	h.routes["/api/studio/accounts/connect"] = localRoute{admin: true, mutation: true, execute: localCommand(func(ctx context.Context, c localAccountObservationRequest) (any, error) {
		a, err := owner.Account(ctx, c.Account)
		if err != nil {
			return nil, err
		}
		if !a.Spec.Active || a.Spec.Auth != studio.AuthReady {
			return nil, studio.ErrUnavailable
		}
		if err := owner.EnsureAccountSelectionPolicy(ctx); err != nil {
			return nil, err
		}
		if err := h.accountAuthority.ConnectAccount(ctx, crew.ProjectKey(c.Project), crew.AccountID(c.Account)); err != nil {
			return nil, err
		}
		return struct {
			Project flow.ProjectKey
			Account studio.AccountID
		}{c.Project, c.Account}, nil
	})}
}

type localLoginCommand struct {
	Project   flow.ProjectKey
	RequestID string
	Account   studio.AccountID
	Revision  uint64
	Attempt   string
}

func (h *LocalAPI) accountLogin(ctx context.Context, action string, c localLoginCommand) (any, error) {
	session := h.session
	session.mu.Lock()
	defer session.mu.Unlock()
	if !operatorRequestID(c.RequestID) {
		return nil, errLocalJSON
	}
	// Unowned attempts disclose no remote state and are never cancelled here.
	// A renewed session can end local tracking without replaying the handoff.
	if action != "begin" && !session.attempts[c.Attempt] {
		return studio.OAuthAttemptStatus{ID: c.Attempt, State: "untracked"}, nil
	}
	if action == "begin" {
		if session.requests[c.RequestID] || len(session.requests) >= 1024 {
			return nil, studio.ErrConflict
		}
		session.requests[c.RequestID] = true
	}
	return session.loginCommand(ctx, operatorCommand{Action: action, Account: c.Account, Revision: c.Revision, Attempt: c.Attempt})
}
