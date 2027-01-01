package conversation

import (
	"cmp"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/session"
)

// Spent is what a turn took: the model that answered, the time without waits for the person,
// and the tokens of every model the turn used.
type Spent struct {
	Provider     string `json:"provider,omitempty"`
	Model        string `json:"model,omitempty"`
	Effort       string `json:"effort,omitempty"`
	Milliseconds int64  `json:"ms"`
	// NewInput is the input no cache held, as a Task's token limit counts it.
	NewInput    int  `json:"new_input"`
	CachedInput int  `json:"cached_input"`
	Output      int  `json:"output"`
	Stopped     bool `json:"stopped,omitzero"`
}

// turnRow is the row a turn leaves at its end. Context is for a console that starts again.
type turnRow struct {
	Spent
	Context *session.ContextSize `json:"context,omitempty"`
}

func (s *Spent) add(u codex.Usage) {
	s.NewInput += max(u.Input-u.CachedInput, 0)
	s.CachedInput += u.CachedInput
	s.Output += u.Output
}

func (s *Spent) answeredBy(model config.Target) {
	s.Provider, s.Model, s.Effort = model.Provider, model.Model, model.Effort
}

// answers is what answers in the turn at work, empty before anything did. An agent CLI has the turn from its start, for it
// gives one response for all of it. Callers hold l.mu.
func (l *live) answers() config.Target {
	return cmp.Or(l.running, config.Target{Provider: l.turn.Provider, Model: l.turn.Model, Effort: l.turn.Effort})
}

// spend stores the usage of one response and counts it in the turn.
func (l *live) spend(role string, resp codex.Response) error {
	l.mu.Lock()
	for _, attempt := range resp.Tried {
		if attempt.Usage != nil {
			l.turn.add(*attempt.Usage)
		}
	}
	l.turn.add(resp.Usage)
	l.mu.Unlock()
	return l.Store.ConversationUsage(l.c.ID, role, resp)
}

// turnEnded records what the turn took if it called a model or the person stopped it.
// Callers hold l.mu.
func (l *live) turnEnded(stopped bool) bool {
	spent, called := l.turn, l.called
	l.turn, l.called = Spent{}, config.Target{}
	if stopped {
		spent.answeredBy(called)
	} else if called.Model == "" {
		return false
	}
	spent.Stopped = stopped
	if since := l.progress.WorkingSince; !since.IsZero() {
		spent.Milliseconds = time.Since(since).Milliseconds()
	}
	if err := l.Store.ConversationEvent(l.c.ID, "done", "turn", "", turnRow{spent, l.context}); err != nil {
		l.cancel(err)
	}
	return true
}
