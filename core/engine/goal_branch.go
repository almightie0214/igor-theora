package engine

import (
	"context"
	"fmt"
)

func (e *Engine) goalRef(goal string) (string, error) { return e.deps.Branch, nil }

// Does not fetch; publication and admission refresh the integration head.
func (e *Engine) goalHead(ctx context.Context, goal string) (string, error) {
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return "", err
	}
	return e.deps.Git.RemoteHead(ctx, remote, e.deps.Branch)
}

func (e *Engine) mainRemote(ctx context.Context) (string, error) {
	e.remote.mu.Lock()
	defer e.remote.mu.Unlock()
	if e.remote.known {
		return e.remote.name, nil
	}
	remote, ok, err := e.deps.Git.Upstream(ctx, e.deps.Branch)
	if err != nil {
		return "", err
	}
	if !ok || remote == "" {
		return "", fmt.Errorf("integration branch %s requires an upstream", e.deps.Branch)
	}
	e.remote.name, e.remote.known = remote, true
	return remote, nil
}

func (e *Engine) refreshMain(ctx context.Context, remote string) error {
	_, err := e.deps.Git.Fetch(ctx, remote, e.deps.Branch)
	return err
}

func (e *Engine) publishMain(ctx context.Context, remote, next string) error {
	return e.deps.Git.PushCommit(ctx, remote, next, e.deps.Branch)
}

func (e *Engine) goalRepo(ctx context.Context, goal string) (Git, error) {
	return e.repo(ctx, e.deps.Branch)
}

func (e *Engine) syncDocuments(ctx context.Context) error {
	goals, err := e.deps.Store.DefectGoals(ctx)
	if err != nil {
		return err
	}
	e.recordDefectLessons(ctx, goals)
	return e.startWiki(ctx)
}
