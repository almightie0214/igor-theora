package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func goalRef(goal string) (string, error) {
	return gitops.GoalBranch(goal)
}

// goalHead is the commit a Task path reads. The first caller creates the branch.
func (e *Engine) goalHead(ctx context.Context, goal string) (string, error) {
	name, err := goalRef(goal)
	if err != nil {
		return "", err
	}
	head, ok, err := e.deps.Git.BranchHead(ctx, name)
	if err != nil || ok {
		return head, err
	}
	return e.openGoalBranch(ctx, goal, name)
}

func (e *Engine) openGoalBranch(ctx context.Context, goal, name string) (string, error) {
	e.mergeMu.Lock()
	defer e.mergeMu.Unlock()
	head, ok, err := e.deps.Git.BranchHead(ctx, name)
	if err != nil || ok {
		return head, err
	}
	start, err := e.goalStart(ctx)
	if err != nil {
		return "", err
	}
	if err := e.landedReady(ctx, goal, start); err != nil {
		return "", err
	}
	head, err = e.commitGoalDesign(ctx, goal, start)
	if err != nil {
		return "", err
	}
	// Publish only the completed initial head. Failed or interrupted design work
	// leaves no Goal ref for another Task or a later process to consume.
	return e.deps.Git.CreateGoalBranch(ctx, name, head)
}

// goalStart requires the fetched remote-tracking project.branch head.
func (e *Engine) goalStart(ctx context.Context) (string, error) {
	remote, ok, err := e.deps.Git.Upstream(ctx, e.deps.Branch)
	if err != nil {
		return "", fmt.Errorf("Goal base upstream lookup: %w", err)
	}
	if !ok {
		return "", fmt.Errorf("Goal base requires an upstream for %s", e.deps.Branch)
	}
	if _, err := e.deps.Git.Fetch(ctx, remote, e.deps.Branch); err != nil {
		return "", err
	}
	return e.deps.Git.RemoteHead(ctx, remote, e.deps.Branch)
}

func (e *Engine) landedReady(ctx context.Context, goal, head string) error {
	edges, err := e.deps.Store.Edges(ctx, goal)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, edge := range edges {
		if err := e.landedEdge(ctx, goal, head, edge, seen); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) landedEdge(ctx context.Context, goal, head string, edge graph.Edge, seen map[string]bool) error {
	if edge.GoalID != goal {
		return nil
	}
	pred := edge.SourceGoal()
	if pred == goal || seen[pred] {
		return nil
	}
	seen[pred] = true
	card, err := e.deps.Store.Goal(ctx, pred)
	if err != nil {
		return err
	}
	if card.LandedCommit == "" {
		return nil
	}
	ok, err := e.deps.Git.IsAncestor(ctx, card.LandedCommit, head)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("landed commit of %s is not an ancestor of %s", pred, head)
	}
	return nil
}

func (e *Engine) commitGoalDesign(ctx context.Context, goal, start string) (string, error) {
	card, err := e.deps.Store.Goal(ctx, goal)
	if err != nil {
		return "", err
	}
	if card.Design == "" {
		return start, nil
	}
	tree, err := e.deps.Git.PrepareGoalDesign(ctx, start)
	if err != nil {
		return "", err
	}
	return e.deps.Git.CommitGoalDesign(ctx, tree, goal, card.Design)
}

// Reconcile the local Goal cards before admitting work or selecting a landing.
// This also covers updates made while no Tasks remain ready, and process stops
// after UpdateGoal but before the next tick. No network push holds mergeMu.
func (e *Engine) syncGoalDesigns(ctx context.Context) (done bool, err error) {
	// Git may report only a command exit when cancellation stops its process.
	// Retain that cause while exposing cancellation to the engine shutdown path.
	defer func() { err = errors.Join(err, ctx.Err()) }()
	pending, err := e.goalDesignPending(ctx)
	if err != nil || !pending {
		return !pending, err
	}
	// A merged-tree gate can hold this mutex for a long time. Do not hold the
	// admission tick behind it; leave the DB/Git difference for the next tick.
	if !e.mergeMu.TryLock() {
		return false, nil
	}
	defer e.mergeMu.Unlock()
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return false, err
	}
	for _, card := range goals {
		if card.LandedCommit != "" {
			continue
		}
		name, err := goalRef(card.ID)
		if err != nil {
			return false, err
		}
		head, exists, err := e.deps.Git.BranchHead(ctx, name)
		if err != nil {
			return false, err
		}
		if !exists {
			continue
		}
		if err := e.syncGoalDesign(ctx, card, name, head); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (e *Engine) goalDesignPending(ctx context.Context) (bool, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return false, err
	}
	for _, card := range goals {
		if card.LandedCommit != "" {
			continue
		}
		name, err := goalRef(card.ID)
		if err != nil {
			return false, err
		}
		head, exists, err := e.deps.Git.BranchHead(ctx, name)
		if err != nil {
			return false, err
		}
		if !exists {
			continue
		}
		data, err := e.deps.Git.FileAt(ctx, head, "docs/design/"+card.ID+".md")
		if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
			return false, err
		}
		if string(data) != card.Design {
			return true, nil
		}
	}
	return false, nil
}

func (e *Engine) syncGoalDesign(ctx context.Context, card graph.Goal, name, head string) error {
	data, err := e.deps.Git.FileAt(ctx, head, "docs/design/"+card.ID+".md")
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
		return err
	}
	if string(data) == card.Design {
		return nil
	}
	tree, err := e.deps.Git.PrepareGoalDesign(ctx, head)
	if err != nil {
		return err
	}
	next, err := e.deps.Git.CommitGoalDesign(ctx, tree, card.ID, card.Design)
	if err != nil {
		return err
	}
	return e.deps.Git.CasBranch(ctx, name, next, head)
}

func (e *Engine) goalRepo(ctx context.Context, goal string) (*gitops.Repo, error) {
	if _, err := e.goalHead(ctx, goal); err != nil {
		return nil, err
	}
	name, err := goalRef(goal)
	if err != nil {
		return nil, err
	}
	return e.repo(ctx, name)
}
