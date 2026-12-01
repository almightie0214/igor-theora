package main

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"time"
)

type chatWriteProvider struct{}

func (*chatWriteProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	return codex.Response{Status: "completed", Provider: req.Provider, Model: req.Model, Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "reply", Arguments: `{"text":"answer"}`}}}, nil
}

type chatWriteGit struct {
	engine.Git
	dir string
}

func (g chatWriteGit) Upstream(context.Context, string) (string, bool, error) {
	return "origin", true, nil
}
func (g chatWriteGit) RemoteHead(context.Context, string, string) (string, error) { return "base", nil }
func (g chatWriteGit) Fetch(context.Context, string, string) (gitops.CommandResult, error) {
	return gitops.CommandResult{}, nil
}
func (g chatWriteGit) BranchHead(context.Context, string) (string, bool, error) {
	return "base", true, nil
}
func (g chatWriteGit) IsAncestor(context.Context, string, string) (bool, error) { return true, nil }
func (g chatWriteGit) PrepareIntegration(context.Context) (string, error)       { return g.dir, nil }
func (g chatWriteGit) WorktreeHead(context.Context, string) (string, error)     { return "base", nil }
func (g chatWriteGit) Local(context.Context, string, ...string) (string, error) { return "", nil }
func (g chatWriteGit) WikiHistory(context.Context, string) (map[string]bool, string, error) {
	return map[string]bool{}, "", nil
}

type chatWriteClock struct{ at time.Time }

func (c chatWriteClock) Now() time.Time { return c.at }
func (c chatWriteClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}
func (c chatWriteClock) Wait(ctx context.Context, _ time.Duration) error {
	<-ctx.Done()
	return ctx.Err()
}
