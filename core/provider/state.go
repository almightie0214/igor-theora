package provider

import (
	"context"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type StateStore interface {
	Catalog(key string) *Catalog
	ApplyModelWindows(ctx context.Context, registry Registry, signedIn []string) error
	DeleteAccount(p codex.Provider, account string, last bool) error
	LoadModels(ctx context.Context, p codex.Provider) (map[string]codex.Model, error)
	SaveModels(ctx context.Context, p codex.Provider, models map[string]codex.Model) error
	SaveMeasuredEfforts(ctx context.Context, p codex.Provider, model string, measured []codex.MeasuredEffort) error
	Load(provider, account string) (codex.Quota, State, bool)
	Save(provider, account string, q codex.Quota, rejection *State) error
	ClearRejection(provider, account, revision string) error
}

type State struct {
	Rejected         string `json:"rejected,omitempty"`
	RejectedStatus   int    `json:"rejected_status,omitzero"`
	RejectedRevision string `json:"rejected_revision,omitempty"`
}

type Rejection struct {
	Reason string `json:"reason"`
	Status int    `json:"status,omitzero"`
}

// CurrentRejection drops a saved rejection once a different credential has been observed.
func (s State) CurrentRejection(states StateStore, provider, key, revision string) (*Rejection, error) {
	if s == (State{}) || revision == "" {
		return nil, nil
	}
	if s.RejectedRevision == revision {
		return &Rejection{Reason: s.Rejected, Status: s.RejectedStatus}, nil
	}
	return nil, states.ClearRejection(provider, key, s.RejectedRevision)
}

func (a *account) saved(err error) {
	if err != nil {
		a.pool.mu.Lock()
		defer a.pool.mu.Unlock()
		a.pool.report(lang.Errorf("%s/%s 계정 상태 저장 실패: %w", a.provider, AccountName(a.pool.dir, a.key), err))
	}
}
