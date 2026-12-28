package conversation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

// Context is how full the model was at its last answer, or nil when that is not known.
func (e *Engine) Context(id string) (*session.ContextSize, error) {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	var size *session.ContextSize
	if l != nil {
		l.mu.Lock()
		size = l.context
		l.mu.Unlock()
	}
	if size == nil {
		// Without an answer in this session, the last turn that ended tells, unless a compaction came after it.
		data, err := e.Store.LastTurnOrCompaction(id)
		if err != nil || data == nil {
			return nil, err
		}
		var turn turnRow
		if err := json.Unmarshal(data, &turn); err != nil {
			return nil, err
		}
		size = turn.Context
	}
	if size == nil || size.Tokens == 0 {
		return nil, nil
	}
	return size, nil
}

func (l *live) fills(size session.ContextSize) {
	l.mu.Lock()
	l.context = &size
	l.mu.Unlock()
}

// ContextParts reads what the model's context is made of.
func (e *Engine) ContextParts(ctx context.Context, id string) (session.Transcript, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return session.Transcript{}, err
	}
	back, err := e.goesBack(id)
	if err != nil {
		return session.Transcript{}, err
	}
	return session.ReadTranscript(ctx, filepath.Join(c.Dir, "transcript.jsonl"), false, back)
}

// ContextText is what the model reads of one part of what every request begins with.
func (e *Engine) ContextText(ctx context.Context, id, kind, name string) (string, error) {
	t, err := e.ContextParts(ctx, id)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(t.Head, func(p session.HeadPart) bool { return p.Kind == kind && p.Name == name })
	if i < 0 {
		return "", errNoStep
	}
	return t.Head[i].Text, nil
}

// packing is the person's wish to compact, and what the notes are to keep.
type packing struct {
	asked bool
	keep  string
}

// Compact puts notes in the place of the older messages: at once when the conversation waits for the person, else
// before its next request. later tells which.
func (e *Engine) Compact(id, keep string) (later bool, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return false, err
	}
	if err := e.compactable(id); err != nil {
		return false, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.active[id]
	if l == nil {
		// A session starts with a word, so that a compaction does not go on with work that was cut.
		e.packing[id] = packing{true, keep}
		return true, nil
	}
	l.mu.Lock()
	l.packing, later = packing{true, keep}, !l.idle
	l.mu.Unlock()
	e.wakeLocked(c)
	return later, nil
}

// compactable refuses a conversation that Theora keeps no messages of to compact: a CLI keeps its own.
func (e *Engine) compactable(id string) error {
	size, err := e.Context(id)
	if err == nil && size == nil {
		err = lang.Errorf("압축할 대화가 없음")
	}
	return err
}

func (l *live) compactAsked() (bool, string) {
	l.mu.Lock()
	wish := l.packing
	l.packing = packing{}
	l.mu.Unlock()
	if !wish.asked {
		var err error
		wish.asked, err = l.Store.CompactsFirst(l.c.ID)
		l.recorded(err)
	}
	return wish.asked, wish.keep
}

func (l *live) compacting() {
	l.mu.Lock()
	l.progress.Compacting = true
	l.status("working", lang.Say("컨텍스트 압축 중")) // Also when it comes before the first request of a turn.
	l.mu.Unlock()
	l.progressChanged()
}
