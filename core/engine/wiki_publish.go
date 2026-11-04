package engine

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

// Tick owns selection; publication shares the Task/design merge boundary.
func (e *Engine) syncWiki(ctx context.Context) error {
	if !e.retryReady("wiki") {
		return nil
	}
	pending, err := e.judgeWiki(ctx)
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

// An unchanged head repeats nothing: the idle judgment stands until a job starts.
func (e *Engine) judgeWiki(ctx context.Context) (*store.Run, error) {
	head, err := e.goalHead(ctx, "")
	if err != nil {
		return nil, err
	}
	if head == e.wikiSynced && e.wiki == nil {
		return nil, nil
	}
	e.wikiSynced = ""
	run, err := e.wikiPending(ctx, head)
	if err != nil {
		return nil, err
	}
	if run != nil {
		return run, nil
	}
	if e.wiki == nil {
		e.wikiSynced = head
	}
	return nil, nil
}

func (e *Engine) wikiPublication(ctx context.Context) (string, *store.Run, error) {
	head, err := e.goalHead(ctx, "")
	if err != nil {
		return "", nil, err
	}
	run, err := e.wikiPending(ctx, head)
	return head, run, err
}

// History and the run scan answer one head; callers hold its repeated judgments.
func (e *Engine) wikiPending(ctx context.Context, head string) (*store.Run, error) {
	completed, _, err := e.deps.Git.WikiHistory(ctx, head)
	if err != nil {
		return nil, err
	}
	return e.pendingWiki(ctx, completed)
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
	next, err := e.deps.Git.CherryPickWiki(ctx, head, note.Commit)
	if err == nil {
		err = e.publishMain(ctx, remote, next)
	}
	if err == nil {
		e.advanceLocal(ctx)
		return true, nil
	}
	var conflict *gitops.ErrMergeConflict
	if errors.As(err, &conflict) {
		return true, e.writeNote(ctx, run.ID, map[string]any{"wiki_dropped": true})
	}
	return false, err
}
