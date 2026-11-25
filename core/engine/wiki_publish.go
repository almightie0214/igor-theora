package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// The wiki slot owns publication; only its Git work shares the merge boundary.
func (e *Engine) publishWiki(ctx context.Context, run int64) error {
	if err := e.lockMerge(ctx, mergeLockOwner{Holder: "wiki", Run: run}); err != nil {
		return e.wikiPublicationResult(ctx, run, err)
	}
	defer e.unlockMerge()
	return e.wikiPublicationResult(ctx, run, e.publishWikiRun(ctx, run))
}

// Publication judgments and jobs are best-effort; they must not stop unrelated scheduling.
func (e *Engine) wikiPublicationResult(ctx context.Context, run int64, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		e.deps.Logger.Warn("wiki publication failed", "run", run, "stage", "wiki", "exit_code", pushExitCode(err))
		e.retryLater("wiki")
	}
	return nil
}

func (e *Engine) publishWikiRun(ctx context.Context, run int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return err
	}
	if err := e.refreshMain(ctx, remote); err != nil {
		return err
	}
	head, err := e.goalHead(ctx, "")
	if err != nil {
		return err
	}
	completed, _, err := e.deps.Git.WikiHistory(ctx, head)
	if err != nil {
		return err
	}
	note, err := e.wikiNote(ctx, run)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(note.Goals, func(goal string) bool { return !completed[goal] }) {
		return nil
	}
	next, err := e.deps.Git.CherryPickWiki(ctx, head, note.Commit)
	if err == nil {
		err = e.publishMain(ctx, remote, next)
	}
	if err == nil {
		e.advanceLocal(ctx)
		return nil
	}
	var conflict *gitops.ErrMergeConflict
	if errors.As(err, &conflict) {
		return e.writeNote(ctx, run, map[string]any{"wiki_dropped": true})
	}
	return err
}
