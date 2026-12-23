package conversation

import (
	"cmp"
	"maps"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// Attention is the one state a person sees of a conversation or a Task, in every list, title and notice.
type Attention struct {
	State string `json:"state"`          // wait for the person, work, or seen
	Kind  string `json:"kind,omitempty"` // why it waits or works: permission, question, answer, error, task or work
	Since string `json:"since,omitempty"`
	Line  string `json:"line,omitempty"`
	Ask   string `json:"ask,omitempty"` // the open question, which only an answer settles
}

// AttentionChange is what an item showed before and shows now, nil when it was not there or is gone.
type AttentionChange struct{ Before, Now *Attention }

// Stirred reports more than a new line or time.
func (c AttentionChange) Stirred() bool {
	return c.Before == nil || c.Now == nil || c.Before.State != c.Now.State || c.Before.Kind != c.Now.Kind || c.Before.Ask != c.Now.Ask
}

// Waits reports that the item began to wait for the person, or waits for something new.
func (c AttentionChange) Waits() bool {
	return c.Now != nil && c.Now.State == "wait" && (c.Before == nil || c.Before.State != "wait" || c.Before.Since != c.Now.Since || c.Before.Ask != c.Now.Ask)
}

// Attentions is what every live conversation and Task shows now.
func (e *Engine) Attentions() map[string]Attention {
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	return maps.Clone(e.attention)
}

// Attend works out again what the given conversations and Tasks show and tells what changed.
func (e *Engine) Attend(ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	now, err := e.readAttention(ids)
	if err != nil {
		return err
	}
	changed := make(map[string]AttentionChange)
	for _, id := range ids {
		if before, had := e.attention[id]; had && now[id] == (Attention{}) {
			delete(now, id)
			delete(e.attention, id)
			changed[id] = AttentionChange{Before: &before}
		}
	}
	for id, a := range now {
		before, had := e.attention[id]
		if before == a {
			continue
		}
		e.attention[id] = a
		change := AttentionChange{Now: &a}
		if had {
			change.Before = &before
		}
		changed[id] = change
	}
	if len(changed) > 0 {
		e.AttentionChanged(changed)
	}
	return nil
}

// Follow attends to what changed in the store after the cursor and moves it. A Task whose process died is stopped here
// first. A waiting Task is read again without a new event, for theora status can show it to the person elsewhere.
func (e *Engine) Follow(after int64) (int64, error) {
	dead, err := e.Store.DeadRuns()
	if err != nil {
		return after, err
	}
	for _, id := range dead {
		if err := taskloop.EndDeadRun(e.Store, id); err != nil {
			return after, err
		}
	}
	ids, next, err := e.Store.ChangedItems(after)
	if err != nil {
		return after, err
	}
	for id, a := range e.Attentions() {
		if a.State == "wait" && strings.HasPrefix(id, "T-") {
			ids = append(ids, id)
		}
	}
	return next, e.Attend(ids...)
}

// See marks what the conversations and Tasks last told as seen.
func (e *Engine) See(ids ...string) error {
	if err := e.Store.See(ids); err != nil {
		return err
	}
	return e.Attend(ids...)
}

// Unsee has the last answer of the conversations and the last end of the Tasks wait for the person again.
func (e *Engine) Unsee(ids ...string) error {
	if err := e.Store.Unsee(ids); err != nil {
		return err
	}
	return e.Attend(ids...)
}

// readAttention reads the items of ids and those that show the same news, or all of them without any.
func (e *Engine) readAttention(ids []string) (map[string]Attention, error) {
	conversations, tasks, err := e.Store.Attended(ids)
	if err != nil {
		return nil, err
	}
	now := make(map[string]Attention, len(conversations)+len(tasks))
	language := e.language()
	running := make(map[string][]string)
	for _, t := range tasks {
		now[t.ID] = taskAttention(language, t)
		if now[t.ID].State == "work" {
			running[t.ID] = []string{t.ID + " " + t.Title}
			if t.Origin != "" {
				running[t.Origin] = append(running[t.Origin], running[t.ID]...)
			}
		}
	}
	for _, c := range conversations {
		now[c.ID] = e.conversationAttention(language, c, append(running[c.ID], running[c.Task]...))
	}
	return now, nil
}

// conversationAttention goes from what holds the conversation up to what can wait. running are its Tasks at work.
func (e *Engine) conversationAttention(language lang.Language, c store.Conversation, running []string) Attention {
	pending, _, progress := e.snapshot(&c)
	switch {
	case pending != nil:
		return Attention{"wait", pending.Kind, c.StatusAt, pending.line(), pending.ID}
	case c.SandboxPending || c.Status == "working" || c.Status == "preparing" || c.Status == "asking":
		since := c.StatusAt
		if !progress.WorkingSince.IsZero() {
			since = progress.WorkingSince.UTC().Format(time.RFC3339Nano)
		}
		return Attention{State: "work", Kind: "work", Since: since, Line: progress.line(language)}
	case c.Unread && c.Status == "error":
		return Attention{State: "wait", Kind: "error", Since: c.StatusAt, Line: c.Error}
	case c.Unread:
		return Attention{State: "wait", Kind: "answer", Since: c.StatusAt, Line: c.Answer}
	case len(running) > 0:
		return Attention{State: "work", Kind: "task", Since: c.StatusAt, Line: strings.Join(running, " · ")}
	}
	return Attention{State: "seen", Since: c.StatusAt, Line: cmp.Or(c.Error, c.Answer)}
}

func taskAttention(language lang.Language, t store.TaskSummary) Attention {
	if t.Display == "running" || t.Display == "landing" {
		a := Attention{State: "work", Kind: "task", Since: t.CreatedAt, Line: language.Say("회차 %d", t.Round)}
		// A run that is still getting ready has only its last event.
		if since := cmp.Or(t.RunningSince, t.LastEvent); since != nil {
			a.Since = *since
		}
		return a
	}
	if t.End == nil {
		return Attention{State: "seen", Since: t.CreatedAt}
	}
	a := Attention{State: "seen", Since: t.End.RecordedAt, Line: shortLine(t.End.Reason, 300)}
	if t.End.Kind == "landing" {
		a.Line = shortLine(t.End.Choice, 300)
	}
	if t.End.Unseen {
		a.State, a.Kind = "wait", "task"
		if t.End.Choice == "error" || t.End.Choice == "interrupted" {
			a.Kind = "error"
		}
	}
	return a
}

// line is what the person decides on: the question, the command or the file, or else what the tool would do.
func (p *Pending) line() string {
	text := p.Name
	switch {
	case p.Kind == "question":
		text = p.Questions[0].Question
	case p.Action == "shell" || p.Action == "write":
		text = p.Target
	}
	return shortLine(text, 300)
}

// line says what the turn is at.
func (p Progress) line(l lang.Language) string {
	switch {
	case p.Compacting:
		return l.Say("컨텍스트 압축 중")
	case p.Retry != nil:
		return l.Say("곧 다시 시도")
	case p.Command != nil:
		return p.Command.Line
	case p.Activity != "":
		return p.Activity
	case p.Thinking != nil:
		return cmp.Or(p.Thinking.Title, l.Say("생각 중"))
	}
	return ""
}
