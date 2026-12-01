package engine

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// The job writes its wait until done; collection transfers it to the chat owner.
type chatWait struct {
	turn         int64
	backoff      time.Duration
	after, stamp time.Time
	provider     string
	role         Role
}

func (e *Engine) chatReady(turn store.DesignTurn) bool {
	wait := e.chat.waits[turn.ChatID]
	if wait == nil || wait.turn != turn.ID {
		return true
	}
	if wait.provider != "" {
		stamp := e.roleAuthTime(wait.provider, wait.role)
		return !stamp.IsZero() && !stamp.Equal(wait.stamp)
	}
	return !e.deps.Clock.Now().Before(wait.after)
}

func (e *Engine) observeChatWait(ctx context.Context, wait *chatWait, req codex.Request, resp codex.Response, err error, role *Role) {
	if wait == nil {
		return
	}
	if err == nil && resp.Status == "failed" {
		err = codex.FailedResponseError(resp)
	}
	if err == nil && resp.Status == "completed" {
		*wait = chatWait{turn: wait.turn}
	}
	if errors.Is(err, codex.ErrProviderUnavailable) {
		limits := e.settings().Limits
		wait.backoff = min(wait.backoff*2, limits.ProviderBackoffMax)
		if wait.backoff == 0 {
			wait.backoff = limits.ProviderBackoffInitial
		}
		wait.after = e.deps.Clock.Now().Add(wait.backoff)
		timerCtx := e.runCtx
		if timerCtx == nil {
			timerCtx = ctx
		}
		e.wakeAfter(timerCtx, wait.backoff)
	}
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &rejected) {
		e.rejectChatWait(wait, req.Provider, role)
	}
}

func (e *Engine) rejectChatWait(wait *chatWait, provider string, role *Role) {
	if wait == nil || wait.provider != "" {
		return // Preserve the credential observation made by the actual rejected request.
	}
	wait.provider = provider
	if role != nil {
		wait.role = *role
	}
	wait.stamp = e.roleAuthTime(provider, wait.role)
	wait.after = time.Time{}
}

func (e *Engine) keepChatWait(chat int64, job *backgroundJob) {
	wait := job.chatWait
	delete(e.chat.waits, chat)
	if wait != nil && (!wait.after.IsZero() || wait.provider != "") {
		if e.chat.waits == nil {
			e.chat.waits = make(map[int64]*chatWait)
		}
		e.chat.waits[chat] = wait
	}
}
