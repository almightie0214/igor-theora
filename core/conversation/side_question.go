package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// sideMark goes with the person's words on the side. What the assistant hears there first says what it means.
func sideMark() string { return lang.Say("[곁질문]") }

func askedHere() string {
	return lang.Say("사람이 하던 일과 따로 곁질문을 연다. 앞의 내용은 본 대화의 사본이다. 본 대화는 따로 이어지고 이 뒤의 진행은 여기서 알 수 없다. 사람 말 끝에 %s이 붙어 있는 동안은 읽기만 한다. 본 대화에서 하던 일이나 할 일 목록을 이어서 하지 않고, 물은 것에만 짧게 답한다.", sideMark())
}

// sideStays is how long a question on the side can still be opened after the person closed it.
const sideStays = 10 * time.Minute

// AskOnSide begins a conversation that only reads with all of another, which goes on by itself and hears nothing of it.
func (e *Engine) AskOnSide(ctx context.Context, id string, comments []Comment, text string, model config.ChatTarget) (side string, err error) {
	word, err := prepareWord(comments, text, "", nil)
	if err == nil {
		err = checkHeld(model)
	}
	if err != nil {
		return "", err
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", err
	}
	side, err = e.fork(ctx, c, store.Fork{Asked: &store.Asked{Word: word, Text: text, Model: model}}, session.Until{Began: e.workingSince(id)}, askedHere(), false)
	if errors.Is(err, os.ErrNotExist) {
		err = lang.Errorf("대화를 시작하는 중입니다. 잠시 뒤에 물어보세요")
	}
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	asked, err := e.Store.Conversation(side)
	if err == nil {
		err = e.ctx.Err()
	}
	if err == nil {
		e.startLocked(asked, "")
	}
	return side, err
}

// workingSince is when the turn of a conversation at work began, zero for one at rest.
func (e *Engine) workingSince(id string) time.Time {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil {
		return time.Time{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.idle {
		return time.Time{}
	}
	return l.progress.WorkingSince
}

// notOnSide answers for the tools of MCP servers, which are not started for a question on the side.
func (l *live) notOnSide(context.Context, json.RawMessage) (session.ToolResult, error) {
	out, err := l.step.blocked("error: "+onSide.refusal.Error(), nil)
	return session.ToolResult{Text: out, Failed: true}, err
}

// CloseSide stops a question on the side and has it go after a while, or keeps it after all. It tells the conversation that
// the question is of.
func (e *Engine) CloseSide(id string, closed bool) (origin string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return "", err
	}
	if _, busy := e.halted[id]; busy {
		return "", lang.Errorf("이미 지우는 중인 곁질문입니다")
	}
	if origin, err = e.Store.CloseSide(id, closed); err != nil {
		return "", err
	}
	if !closed {
		wait, err := e.Store.WordsWait(id)
		if err != nil || !wait {
			return origin, err
		}
		c, err := e.Store.Conversation(id)
		if err == nil { // It was closed before the model heard them.
			e.wakeLocked(c)
		}
		return origin, err
	}
	if err := e.interruptLocked(id); err != nil {
		return origin, err
	}
	e.wg.Go(func() {
		select {
		case <-e.ctx.Done():
		case <-time.After(sideStays):
			e.RemoveSides()
		}
	})
	return origin, nil
}

// GrowSide makes a question on the side a conversation like any other. It tells the conversation that the question is of.
func (e *Engine) GrowSide(id string) (origin string, err error) {
	if e.working(id) {
		return "", errAtWork
	}
	if !e.halt(id) {
		return "", lang.Errorf("이미 지우는 중인 곁질문입니다")
	}
	if origin, err = e.Store.GrowSide(id); err == nil {
		err = e.Attend(id)
	}
	return origin, errors.Join(err, e.goOn(id))
}

// HoldSides stops writers before the parent snapshot, including a question still closing.
// Only the archive transaction takes their calls. If it fails the questions still belong to the parent.
func (e *Engine) HoldSides(id string, automatic bool) (open int, release func(bool) error, err error) {
	e.mu.Lock()
	all, open, err := e.Store.AllSides(id)
	if err != nil || automatic && open > 0 {
		e.mu.Unlock()
		return 0, nil, err
	}
	for _, side := range all {
		if _, busy := e.halted[side]; busy {
			e.mu.Unlock()
			return 0, nil, nil
		}
	}
	var ends []func()
	for _, side := range all {
		ends = append(ends, e.haltLocked(side))
	}
	e.mu.Unlock()
	for _, end := range ends {
		end()
	}
	return open, func(archived bool) error {
		if len(all) == 0 {
			return nil
		}
		if !archived {
			var err error
			for _, side := range all {
				err = errors.Join(err, e.goOn(side))
			}
			return err
		}
		e.mu.Lock()
		for _, side := range all {
			delete(e.halted, side)
		}
		e.mu.Unlock()
		e.wg.Go(e.RemoveSides)
		return nil
	}, nil
}

// RemoveSides removes the questions on the side that were closed a while ago, and those whose conversation is no longer
// here. What cannot be removed is told of and goes when the console starts next.
func (e *Engine) RemoveSides() {
	if err := e.removeSides(time.Now().Add(-sideStays)); err != nil && e.ctx.Err() == nil {
		e.Report(lang.Errorf("곁질문을 지우지 못함"), err)
	}
}

func (e *Engine) removeSides(closedBefore time.Time) error {
	gone, err := e.Store.GoneSides(closedBefore)
	errs := []error{err}
	for _, q := range gone {
		errs = append(errs, e.removeSide(q, closedBefore))
	}
	return errors.Join(errs...)
}

func (e *Engine) removeSide(q store.GoneSide, closedBefore time.Time) error {
	// The person may have opened it again since, and its session goes on then. CloseSide takes the lock too.
	e.mu.Lock()
	still, err := e.Store.GoneSides(closedBefore)
	var ended func()
	if err == nil && slices.Contains(still, q) {
		ended = e.haltLocked(q.ID)
	}
	e.mu.Unlock()
	if ended == nil {
		return err // Or it is being removed, or grows.
	}
	defer func() {
		e.mu.Lock()
		delete(e.halted, q.ID)
		e.mu.Unlock()
	}()
	ended()
	if err := fileio.RemoveAll(q.Dir); err != nil {
		return fmt.Errorf("%s: %w", q.Dir, err)
	}
	if err := e.Store.RemoveSide(q.ID); err != nil {
		return err
	}
	return e.Attend(q.ID)
}
