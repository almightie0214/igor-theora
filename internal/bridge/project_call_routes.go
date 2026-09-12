package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) ensureProjectCallRoutes(ctx context.Context) error {
	if s.config.API.Development == nil {
		return nil
	}
	if uint64(s.config.Capacity) > uint64(^uint32(0)) {
		return errors.New("project execution capacity exceeds call resource limits")
	}
	current, err := s.rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(s.config.API.Project))
	if err != nil {
		return err
	}
	accounts, err := s.rt.agents.store.OperatorAccounts(ctx)
	if err != nil {
		return err
	}
	capacity := uint32(s.config.Capacity)
	for _, account := range accounts {
		if !account.Active || account.Auth != studio.AuthReady || account.Concurrency == 0 {
			continue
		}
		for _, route := range current.Routes {
			if route.Provider != account.Provider {
				continue
			}
			key := flow.CallRoute{Provider: account.Provider, Group: account.QuotaGroup, Account: string(account.ID), Model: route.Model}
			limits := flow.CallLimits{Provider: capacity, Group: capacity, Account: account.Concurrency, Model: capacity}
			if err := s.rt.root.flow.EnsureCallRoute(ctx, key, limits); err != nil {
				return err
			}
		}
	}
	return nil
}
