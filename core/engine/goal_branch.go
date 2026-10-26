package engine

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/gitops"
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
	if remote == "" {
		return e.deps.Git.RefHead(ctx, e.localRef())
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
	if !ok {
		remote = ""
	}
	e.remote.name, e.remote.known = remote, true
	return remote, nil
}

func (e *Engine) localRef() string { return "refs/theora/" + e.deps.Branch }

func (e *Engine) resetMain(ctx context.Context) error {
	remote, err := e.mainRemote(ctx)
	if err != nil || remote != "" {
		return err
	}
	head, err := e.deps.Git.RefHead(ctx, e.localRef())
	if err != nil || head != "" {
		return err
	}
	local, _, err := e.deps.Git.BranchHead(ctx, e.deps.Branch)
	if err != nil {
		return err
	}
	_, err = e.deps.Git.CasRef(ctx, e.localRef(), local, "")
	return err
}

func (e *Engine) refreshMain(ctx context.Context, remote string) error {
	if remote != "" {
		_, err := e.deps.Git.Fetch(ctx, remote, e.deps.Branch)
		return err
	}
	head, err := e.deps.Git.RefHead(ctx, e.localRef())
	if err != nil {
		return err
	}
	local, exists, err := e.deps.Git.BranchHead(ctx, e.deps.Branch)
	if err != nil || !exists {
		return err
	}
	forward, err := e.deps.Git.IsAncestor(ctx, head, local)
	if err != nil {
		return err
	}
	if forward && head != local {
		if err := e.catchUpMain(ctx, local, head); err != nil {
			return err
		}
	}
	// A local checkout behind the engine is normal, not divergence.
	behind, err := e.deps.Git.IsAncestor(ctx, local, head)
	if err != nil {
		return err
	}
	e.stateLocalMain(local, head, !forward && !behind)
	return nil
}

type mainCatchUpRace struct{ error }

// A failed CAS is a race only when a fresh observation confirms a head move.
func (e *Engine) catchUpMain(ctx context.Context, local, old string) error {
	_, err := e.deps.Git.CasRef(ctx, e.localRef(), local, old)
	if err == nil {
		return nil
	}
	actual, readErr := e.deps.Git.RefHead(ctx, e.localRef())
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if actual != old {
		return errors.Join(err, &mainCatchUpRace{&gitops.ErrBranchMoved{Actual: actual}})
	}
	return err
}

func (e *Engine) publishMain(ctx context.Context, remote, next, old string) error {
	if remote == "" {
		_, err := e.deps.Git.CasRef(ctx, e.localRef(), next, old)
		return err
	}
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
		if e.deps.Pulls != nil {
			return false, e.publishDesignPull(ctx, card, remote, head, hash)
		}
		next, err := e.designCommit(ctx, card, head)
		if err != nil {
			return false, err
		}
		if err := e.publishMain(ctx, remote, next, head); err != nil {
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

func (e *Engine) publishDesignPull(ctx context.Context, card graph.Goal, remote, head, hash string) error {
	target := pullIntent{Repo: e.deps.Pulls.Repository(), Base: e.deps.Branch, Branch: "theora/design/" + card.ID}
	pulls, err := e.branchPulls(ctx, 0, target)
	if err != nil {
		return err
	}
	next := ""
	for _, pr := range pulls {
		if pr.State != "OPEN" {
			continue
		}
		if err := e.pullHead(ctx, pr); err != nil {
			return err
		}
		prior, err := e.deps.Git.LatestDesignHash(ctx, card.ID, pr.HeadRefOid)
		if err != nil {
			return err
		}
		if prior == hash && pr.MergeStateStatus != "BEHIND" && pr.MergeStateStatus != "DIRTY" {
			next = pr.HeadRefOid
		}
		break
	}
	if next == "" {
		next, err = e.designCommit(ctx, card, head)
		if err != nil {
			return err
		}
	}
	v := mergeValidated{Head: head, Commit: next, Pull: &target}
	pr, err := e.openPull(ctx, 0, remote, v, "Design "+card.ID, card.ID+"/design\n", nil, func(v mergeValidated) error {
		next = v.Commit
		return nil
	})
	if err != nil || pr.Number == 0 {
		return err
	}
	switch pr.MergeStateStatus {
	case "CLEAN", "HAS_HOOKS", "UNSTABLE":
		_, err = e.deps.Pulls.MergePull(ctx, pr.Number, next)
	}
	return err
}

// A publication marker is only a retry cache; admission requires a fresh main observation.
func (e *Engine) designOnMain(ctx context.Context, goal graph.Goal) (bool, error) {
	if goal.Design == "" {
		return true, nil
	}
	remote, err := e.mainRemote(ctx)
	if err == nil && remote != "" {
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
