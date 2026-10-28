package engine

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) designStopped(ctx context.Context, chat, turn int64) (bool, error) {
	_, turns, err := e.deps.Store.DesignChat(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, row := range turns {
		if row.ID == turn {
			return row.Error == store.DesignTurnStopped, nil
		}
	}
	return false, nil
}

// The chat owner retains the job until completion; a turn stop cancels only its request.
func (e *Engine) stopDesigner(ctx context.Context) error {
	var errs error
	for _, j := range e.designers {
		stopped, err := e.designStopped(ctx, j.chatID, j.turnID)
		if stopped {
			j.cancel()
		}
		errs = errors.Join(errs, err)
	}
	return errs
}

func (e *Engine) collectDesigners(ctx context.Context) error {
	var errs error
	for chat, slot := range e.designers {
		job := slot
		err := collectBackground(&slot)
		errs = errors.Join(errs, err)
		if slot == nil {
			e.keepChatWait(chat, job)
			delete(e.designers, chat)
			if err == nil && !e.chatStopping {
				errs = errors.Join(errs, e.startChatCache(ctx, job))
			}
		}
	}
	return errs
}

type chatCacheWorker struct {
	cancel context.CancelFunc
	join   func()
}

func (e *Engine) startChatCache(ctx context.Context, job *backgroundJob) error {
	_, turns, err := e.deps.Store.DesignChat(ctx, job.chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var turn store.DesignTurn
	for _, row := range turns {
		if row.ID == job.turnID {
			turn = row
		}
	}
	if !chatTurnAnswered(turn) {
		return nil
	}
	p := observedProvider{engine: e, task: store.DesignGoal + "/" + store.DesignTask, run: job.runID, stage: "design"}
	snapshot, err := e.runCacheSnapshot(ctx, job.runID, p)
	if err != nil || snapshot == nil || snapshot.request.CacheTTL == "" {
		return err
	}
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.ID != job.runID {
			continue
		}
		e.stopChatCache(job.chatID)
		e.chatCacheMu.Lock()
		defer e.chatCacheMu.Unlock()
		if e.chatCaches == nil {
			e.chatCaches = make(map[int64]*chatCacheWorker)
		}
		workCtx, cancel := context.WithCancel(ctx)
		end := run.FinishedAt.Add(time.Duration(e.deps.ChatKeepMinutes()) * time.Minute)
		e.chatCaches[job.chatID] = &chatCacheWorker{cancel: cancel, join: e.startCache(workCtx, snapshot, end)}
		break
	}
	return nil
}

func (e *Engine) stopChatCache(chat int64) {
	e.chatCacheMu.Lock()
	worker := e.chatCaches[chat]
	e.chatCacheMu.Unlock()
	if worker == nil {
		return
	}
	worker.cancel()
	// Shutdown must still own this worker while its chat waits outside the map lock.
	worker.join()
	e.chatCacheMu.Lock()
	defer e.chatCacheMu.Unlock()
	if e.chatCaches[chat] == worker {
		delete(e.chatCaches, chat)
	}
}

func (e *Engine) cancelChatCaches() func() {
	e.chatCacheMu.Lock()
	defer e.chatCacheMu.Unlock()
	var workers []*chatCacheWorker
	for _, worker := range e.chatCaches {
		worker.cancel()
		workers = append(workers, worker)
	}
	return func() {
		for _, worker := range workers {
			worker.join()
		}
	}
}

func (e *Engine) linkDesigner(ctx context.Context, a *attemptState, turn store.DesignDelivery) (bool, error) {
	_, err := e.deps.Store.ClaimDesignQueue(ctx, turn.ChatID, turn.ID, turn.EditVersion, a.runID, e.deps.Clock.Now())
	if err == nil {
		return true, nil
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	closeErr := e.closeStage(writeCtx, a, &agent.RunError{Failure: string(graph.Interrupted), Cause: err}, "")
	if errors.Is(err, store.ErrDesignQueueChanged) || errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return false, errors.Join(err, closeErr)
}
