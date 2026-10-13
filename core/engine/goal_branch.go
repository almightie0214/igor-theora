package engine

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) goalRef(goal string) (string, error) { return e.deps.Branch, nil }

// goalHead reads the cached remote main; only publication paths fetch.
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
	if e.remote.name != "" {
		return e.remote.name, nil
	}
	remote, ok, err := e.deps.Git.Upstream(ctx, e.deps.Branch)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("main requires an upstream for %s", e.deps.Branch)
	}
	e.remote.name = remote
	return remote, nil
}

func (e *Engine) goalRepo(ctx context.Context, goal string) (Git, error) {
	return e.repo(ctx, e.deps.Branch)
}

// Tick holds mu; mergeMu keeps design publication out of an active merge gate.
func (e *Engine) syncGoalDesigns(ctx context.Context) (bool, error) {
	if !e.ctl.ancillary() {
		return false, nil
	}
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return false, err
	}
	for _, card := range goals {
		hash := store.DesignHash(card.Design)
		if hash == card.DesignPublished {
			continue
		}
		if card.Design == "" {
			if err := e.deps.Store.SetGoalDesignPublished(ctx, card.ID, card.Design, ""); err != nil {
				return false, err
			}
			continue
		}
		if !e.mergeMu.TryLock() {
			continue
		}
		err := e.publishGoalDesign(ctx, card, hash)
		e.mergeMu.Unlock()
		if err != nil {
			e.deps.Logger.Warn("design publication failed", "goal", card.ID, "stage", "design", "exit_code", pushExitCode(err))
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
	}
	return true, nil
}

func (e *Engine) publishGoalDesign(ctx context.Context, card graph.Goal, hash string) error {
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return err
	}
	if _, err := e.deps.Git.Fetch(ctx, remote, e.deps.Branch); err != nil {
		return err
	}
	head, err := e.goalHead(ctx, card.ID)
	if err != nil {
		return err
	}
	prior, err := e.deps.Git.LatestDesignHash(ctx, card.ID, head)
	if err != nil {
		return err
	}
	if prior != hash {
		tree, err := e.deps.Git.PrepareGoalDesign(ctx, head)
		if err != nil {
			return err
		}
		next, err := e.deps.Git.CommitGoalDesign(ctx, tree, card.ID, card.Design)
		if err != nil {
			return err
		}
		if err := e.deps.Git.PushCommit(ctx, remote, next, e.deps.Branch); err != nil {
			return err
		}
	}
	e.advanceLocal(ctx)
	return e.deps.Store.SetGoalDesignPublished(ctx, card.ID, card.Design, hash)
}
