package engine

import (
	"context"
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
