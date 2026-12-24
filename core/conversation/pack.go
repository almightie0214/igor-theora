package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

// context is how full the model was at its last answer, or nil when that is not known.
func (e *Engine) context(id string) (*session.ContextSize, error) {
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

// Compact puts notes in the place of the older messages: at once when the conversation waits for the person, else
// before its next request. later tells which.
func (e *Engine) Compact(id string) (later bool, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return false, err
	}
	if size, err := e.context(id); err != nil || size == nil {
		return false, cmp.Or(err, lang.Errorf("압축할 대화가 없음"))
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	l := e.active[id]
	if l == nil {
		// A session starts with a word, so that a compaction does not go on with work that was cut.
		e.packing[id] = true
		return true, nil
	}
	l.mu.Lock()
	l.packing, later = true, !l.idle
	l.mu.Unlock()
	e.wakeLocked(c)
	return later, nil
}

func (l *live) compactAsked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	asked := l.packing
	l.packing = false
	return asked
}

func (l *live) compacting() {
	l.mu.Lock()
	l.progress.Compacting = true
	if l.tidying {
		l.status("working", "컨텍스트 압축 중")
	}
	l.mu.Unlock()
	l.progressChanged()
}
