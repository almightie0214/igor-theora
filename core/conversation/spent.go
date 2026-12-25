package conversation

import (
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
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

func (l *live) answeredBy(resp codex.Response) {
	if resp.Model == "" {
		return
	}
	l.mu.Lock()
	l.turn.Provider, l.turn.Model, l.turn.Effort = resp.Provider, resp.Model, resp.Effort
	l.mu.Unlock()
}

// turnEnded tells the conversation what the turn took, and whether there was anything to tell: a turn
// no model answered has nothing unless the person stopped it. Callers hold l.mu.
func (l *live) turnEnded(stopped bool) bool {
	spent := l.turn
	l.turn = Spent{}
	if spent.Model == "" && !stopped {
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
