package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

// Tick owns selection; publication shares the Task/design merge boundary.
func (e *Engine) syncWiki(ctx context.Context) error {
	if !e.ctl.ancillary() || !e.retryReady("wiki") {
		return nil
	}
	_, pending, err := e.wikiPublication(ctx)
	if err == nil && pending == nil {
		return nil
	}
	finished := false
	if err == nil {
		if !e.mergeMu.TryLock() {
			return nil
		}
		finished, err = e.publishWiki(ctx)
		e.unlockMerge()
	}
	if err != nil || !finished {
		e.retryLater("wiki")
		if err != nil {
			var run int64
			if pending != nil {
				run = pending.ID
			}
			e.deps.Logger.Warn("wiki publication failed", "run", run, "stage", "wiki", "exit_code", pushExitCode(err))
		}
	} else {
		e.retryMu.Lock()
		delete(e.retryAt, "wiki")
		e.retryMu.Unlock()
	}
	return ctx.Err()
}

func (e *Engine) wikiPublication(ctx context.Context) (string, *store.Run, error) {
	head, err := e.goalHead(ctx, "")
	if err != nil {
		return "", nil, err
	}
	completed, _, err := e.deps.Git.WikiHistory(ctx, head)
	if err != nil {
		return "", nil, err
	}
	run, err := e.pendingWiki(ctx, completed)
	return head, run, err
}

func (e *Engine) publishWiki(ctx context.Context) (bool, error) {
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return false, err
	}
	if err := e.refreshMain(ctx, remote); err != nil {
		return false, err
	}
	head, run, err := e.wikiPublication(ctx)
	if err != nil || run == nil {
		return err == nil, err
	}
	note, err := e.wikiNote(ctx, run.ID)
	if err != nil {
		return false, err
	}
	var conflict *gitops.ErrMergeConflict
	if e.deps.Pulls != nil {
		err = e.publishWikiPull(ctx, *run, note, remote, head)
	} else {
		var next string
		next, err = e.deps.Git.CherryPickWiki(ctx, head, note.Commit)
		if err == nil {
			err = e.publishMain(ctx, remote, next, head)
		}
		if err == nil {
			e.advanceLocal(ctx)
			return true, nil
		}
	}
	if errors.As(err, &conflict) {
		return true, e.writeNote(ctx, run.ID, map[string]any{"wiki_dropped": true})
	}
	// An open PR, including a successful merge request, is not main history yet.
	return false, err
}

func (e *Engine) publishWikiPull(ctx context.Context, run store.Run, note wikiNote, remote, head string) error {
	target := pullIntent{Repo: e.deps.Pulls.Repository(), Base: e.deps.Branch, Branch: fmt.Sprintf("theora/wiki/%d", run.ID)}
	pulls, err := e.branchPulls(ctx, run.ID, target)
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
		included := false
		if note.Head != "" {
			included, err = e.deps.Git.IsAncestor(ctx, note.Head, pr.HeadRefOid)
			if err != nil {
				return err
			}
		}
		if included && pr.MergeStateStatus != "BEHIND" && pr.MergeStateStatus != "DIRTY" {
			next = pr.HeadRefOid
		}
		break
	}
	if next == "" {
		next, err = e.deps.Git.CherryPickWiki(ctx, head, note.Commit)
		if err != nil {
			return err
		}
	}
	v := mergeValidated{Head: head, Commit: next, Pull: &target}
	pr, err := e.openPull(ctx, run.ID, remote, v, fmt.Sprintf("Wiki %d", run.ID), "Project wiki\n", nil, func(v mergeValidated) error {
		next = v.Commit
		return e.writeNote(ctx, run.ID, map[string]any{"wiki_head": next})
	})
	if err != nil || pr.Number == 0 {
		return err
	}
	if pr.MergeStateStatus == "CLEAN" {
		records, err := e.deps.Pulls.MergePull(ctx, pr.Number, next)
		return e.pullCommands(ctx, run.ID, records, err)
	}
	return nil
}
