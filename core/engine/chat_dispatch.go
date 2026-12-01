package engine

import (
	"context"
	"errors"
)

// Initialization is complete before either loop can admit work.
func (e *Engine) runLoops(ctx context.Context, cancel context.CancelFunc) error {
	e.reloadSettings(ctx)
	if err := e.tickChats(ctx, false); err != nil {
		return err
	}
	chats := e.startChatLoop(ctx, cancel)
	var err error
	for {
		if err = e.Tick(ctx); err != nil {
			break
		}
		if err = e.waitTick(ctx); err != nil {
			break
		}
	}
	// Classify Tick before our own cancellation, not as an interrupted management call.
	cause := workerError(runFailure(ctx, err))
	cancel()
	return errors.Join(cause, <-chats)
}

// Direct Tick callers use the same owner when Run has not started its loop.
func (e *Engine) tickChats(ctx context.Context, direct bool) error {
	e.chat.mu.Lock()
	defer e.chat.mu.Unlock()
	if e.chat.stopping || direct && e.chat.running {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	defer func() {
		if e.afterChat != nil {
			e.afterChat()
		}
	}()
	if err := e.stopDesigner(ctx); err != nil {
		return err
	}
	if err := e.collectDesigners(ctx); err != nil {
		return err
	}
	return e.startDesigner(ctx)
}

// Run cancels and joins this loop before the final job/cache collection.
func (e *Engine) startChatLoop(ctx context.Context, cancel context.CancelFunc) <-chan error {
	e.chat.mu.Lock()
	e.chat.running = true
	e.chat.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		err := e.chatLoop(ctx)
		if err != nil {
			cancel() // Interrupt a management operation as well as its wake wait.
		}
		done <- err
	}()
	return done
}

func (e *Engine) chatLoop(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-e.chat.wake:
		}
		e.reloadSettings(ctx)
		if err := e.tickChats(ctx, false); err != nil {
			return workerError(runFailure(ctx, err))
		}
	}
}

func (e *Engine) closeChats() {
	e.chat.mu.Lock()
	defer e.chat.mu.Unlock()
	e.chat.stopping = true
}

func (e *Engine) collectStoppedChats(ctx context.Context) error {
	e.chat.mu.Lock()
	defer e.chat.mu.Unlock()
	return e.collectDesigners(ctx)
}
