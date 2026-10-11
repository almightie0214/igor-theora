package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

type designSyncKey struct{ head, design string }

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
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.writeGoalDesign(ctx, goal, start, card.Design)
}

// writeGoalDesign requires mu; initial branch creation takes it above, while
// design synchronization already holds it through Tick.
func (e *Engine) writeGoalDesign(ctx context.Context, goal, start, design string) (string, error) {
	tree, err := e.deps.Git.PrepareGoalDesign(ctx, start)
	if err != nil {
		return "", err
	}
	head, err := e.deps.Git.CommitGoalDesign(ctx, tree, goal, design)
	if err == nil {
		delete(e.designSynced, goal)
	}
	return head, err
}

// Reconcile the local Goal cards before admitting work or selecting a landing.
// This also covers updates made while no Tasks remain ready, and process stops
// after UpdateGoal but before the next tick. No network push holds mergeMu.
func (e *Engine) syncGoalDesigns(ctx context.Context) (done bool, err error) {
	// Git may report only a command exit when cancellation stops its process.
	// Retain that cause while exposing cancellation to the engine shutdown path.
	defer func() { err = errors.Join(err, ctx.Err()) }()
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return false, err
	}
	for _, card := range goals {
		if card.LandedCommit != "" {
			continue
		}
		name := "goal/" + card.ID
		head, exists, err := e.deps.Git.BranchHead(ctx, name)
		if err != nil {
			return false, err
		}
		if !exists {
			continue
		}
		key := designSyncKey{head: head, design: card.Design}
		if prior, ok := e.designSynced[card.ID]; ok && prior == key {
			continue
		}
		if e.designSynced == nil {
			e.designSynced = make(map[string]designSyncKey)
		}
		// Tick holds mu throughout this check, so no caller observes this
		// provisional key. Failure or a successful write removes it; only a
		// successful read-only synchronization leaves the observed head cached.
		e.designSynced[card.ID] = key
		if done, err := e.syncGoalDesign(ctx, card, head); err != nil || !done {
			delete(e.designSynced, card.ID)
			return done, err
		}
	}
	return true, nil
}

func (e *Engine) syncGoalDesign(ctx context.Context, card graph.Goal, head string) (bool, error) {
	name := "docs/design/" + card.ID + ".md"
	data, err := e.deps.Git.FileAt(ctx, head, name)
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
		return false, err
	}
	found := err == nil
	want, wantFound := []byte(card.Design), true
	base := ""
	if card.Design == "" {
		var managed bool
		base, managed, err = e.deps.Git.GoalDesignBase(ctx, card.ID, head, e.deps.Branch)
		if err != nil || !managed {
			return err == nil, err
		}
		want, err = e.deps.Git.FileAt(ctx, base, name)
		if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
			return false, err
		}
		wantFound = err == nil
	}
	if found == wantFound && strings.ReplaceAll(string(data), "\r\n", "\n") == strings.ReplaceAll(string(want), "\r\n", "\n") {
		return true, nil
	}
	return e.applyGoalDesign(ctx, card, head, base)
}

// applyGoalDesign requires mu. A busy merged-tree gate leaves changes pending;
// CAS protects the head selected before taking the merge lock.
func (e *Engine) applyGoalDesign(ctx context.Context, card graph.Goal, head, base string) (bool, error) {
	if !e.mergeMu.TryLock() {
		return false, nil
	}
	defer e.mergeMu.Unlock()
	var next string
	var err error
	if base == "" {
		next, err = e.writeGoalDesign(ctx, card.ID, head, card.Design)
	} else {
		var tree string
		tree, err = e.deps.Git.PrepareGoalDesign(ctx, head)
		if err == nil {
			next, err = e.deps.Git.ResetGoalDesign(ctx, tree, card.ID, base)
			if err == nil {
				delete(e.designSynced, card.ID)
			}
		}
	}
	if err == nil {
		err = e.deps.Git.CasBranch(ctx, "goal/"+card.ID, next, head)
		if err == nil {
			delete(e.designSynced, card.ID)
		}
	}
	return err == nil, err
}

func (e *Engine) goalRepo(ctx context.Context, goal string) (*gitops.Repo, error) {
	if _, err := e.goalHead(ctx, goal); err != nil {
		return nil, err
	}
	// goalHead has already validated the Goal id and opened its ref.
	return e.repo(ctx, "goal/"+goal)
}
