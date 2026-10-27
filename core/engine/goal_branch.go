package engine

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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
	if _, err := e.syncGoalDesigns(ctx); err != nil {
		return err
	}
	return e.syncWiki(ctx)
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
	e.recordDefectLessons(ctx, goals)
	for _, card := range goals {
		hash := store.DesignHash(card.Design)
		if hash == card.DesignPublished {
			continue
		}
		if card.Design == "" {
			if err := e.deps.Store.SetGoalDesignPublished(ctx, card.ID, card.Design, ""); err != nil {
				return false, err
			}
			e.retryMu.Lock()
			delete(e.retryAt, "design/"+card.ID)
			e.retryMu.Unlock()
			continue
		}
		if !e.retryReady("design/"+card.ID) || !e.mergeMu.TryLock() {
			continue
		}
		published, err := e.publishGoalDesign(ctx, card, hash)
		e.unlockMerge()
		if err != nil || !published {
			e.retryLater("design/" + card.ID)
			if err != nil {
				e.deps.Logger.Warn("design publication failed", "goal", card.ID, "stage", "design", "exit_code", pushExitCode(err))
			}
		} else {
			e.retryMu.Lock()
			delete(e.retryAt, "design/"+card.ID)
			e.retryMu.Unlock()
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
	}
	return true, nil
}

func (e *Engine) publishGoalDesign(ctx context.Context, card graph.Goal, hash string) (bool, error) {
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return false, err
	}
	if err := e.refreshMain(ctx, remote); err != nil {
		return false, err
	}
	head, err := e.goalHead(ctx, card.ID)
	if err != nil {
		return false, err
	}
	prior, err := e.deps.Git.LatestDesignHash(ctx, card.ID, head)
	if err != nil {
		return false, err
	}
	if prior != hash {
		next, err := e.designCommit(ctx, card, head)
		if err != nil {
			return false, err
		}
		if err := e.publishMain(ctx, remote, next); err != nil {
			return false, err
		}
	}
	e.advanceLocal(ctx)
	return true, e.deps.Store.SetGoalDesignPublished(ctx, card.ID, card.Design, hash)
}

func (e *Engine) designCommit(ctx context.Context, card graph.Goal, head string) (string, error) {
	tree, err := e.deps.Git.PrepareGoalDesign(ctx, head)
	if err != nil {
		return "", err
	}
	return e.deps.Git.CommitGoalDesign(ctx, tree, card.ID, card.Design)
}

// A publication marker is only a retry cache; admission requires a fresh main observation.
func (e *Engine) designOnMain(ctx context.Context, goal graph.Goal) (bool, error) {
	if goal.Design == "" {
		return true, nil
	}
	remote, err := e.mainRemote(ctx)
	if err == nil {
		err = e.refreshMain(ctx, remote)
	}
	if err != nil {
		e.retryLater("design/" + goal.ID)
		return false, nil
	}
	head, err := e.goalHead(ctx, goal.ID)
	if err != nil {
		return false, err
	}
	hash, err := e.deps.Git.LatestDesignHash(ctx, goal.ID, head)
	if err != nil {
		return false, err
	}
	if hash == store.DesignHash(goal.Design) {
		return true, nil
	}
	if err := e.deps.Store.SetGoalDesignPublished(ctx, goal.ID, goal.Design, ""); err != nil {
		return false, err
	}
	e.Wake()
	return false, nil
}
