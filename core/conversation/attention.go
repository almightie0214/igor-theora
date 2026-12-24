package conversation

import (
	"cmp"
	"errors"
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
	Ask   string `json:"ask,omitempty"`   // the open question, which only an answer settles
	Until string `json:"until,omitempty"` // when a conversation the person put off comes back: a time, or answer. Until then it does not wait
	side  bool   // a question on the side, which shows it where it was asked and tells the person nowhere else
	news  int64  // what last told the person something: the event of the open question, the error or the last answer, or the end of the Task
}

// AttentionChange is what an item showed before and shows now, nil when it was not there or is gone.
type AttentionChange struct {
	Before, Now *Attention
	// News says that the item waits for something the person was not told of, or that the time came which the person put it
	// off to. What waits again by the person's own act is no news.
	News bool
}

// Stirred reports more than a new line or time.
func (c AttentionChange) Stirred() bool {
	return c.Before == nil || c.Now == nil || c.Before.State != c.Now.State || c.Before.Kind != c.Now.Kind || c.Before.Ask != c.Now.Ask
}

// Attentions is what every live conversation and Task shows now.
func (e *Engine) Attentions() map[string]Attention {
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	return maps.Clone(e.attention)
}

// Attend works out again what the given conversations and Tasks show and tells what changed.
func (e *Engine) Attend(ids ...string) error { return e.attend(ids, false) }

// Restored attends to an item that came back from the archive. What it told before is no news.
func (e *Engine) Restored(id string) error { return e.attend([]string{id}, true) }

func (e *Engine) attend(ids []string, restored bool) error {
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
		fresh := a.news > before.news
		if a.Ask != "" {
			fresh = a.Ask != before.Ask
		}
		a.news = max(a.news, before.news) // At work it tells nothing, and what it told stays told.
		if before == a {
			continue
		}
		e.attention[id] = a
		change := AttentionChange{Now: &a, News: a.State == "wait" && !a.side && !restored && (fresh || came(before.Until))}
		if had {
			change.Before = &before
		}
		changed[id] = change
	}
	if len(changed) > 0 {
		e.AttentionChanged(changed)
	}
	e.setAlarm()
	return nil
}

// setAlarm has the conversation put off until the earliest time come back then.
func (e *Engine) setAlarm() {
	if e.alarm != nil {
		e.alarm.Stop()
	}
	var first string
	var when time.Time
	for id, a := range e.attention {
		if at, err := time.Parse(time.RFC3339, a.Until); err == nil && (first == "" || at.Before(when)) {
			first, when = id, at
		}
	}
	if first == "" || e.ctx.Err() != nil {
		return
	}
	e.alarm = time.AfterFunc(time.Until(when), func() {
		if err := e.Attend(first); err != nil && e.ctx.Err() == nil {
			e.Report(lang.Textf("미룬 대화를 되돌리지 못함"), err)
		}
	})
}

// came reports that the time is here. answer is no time.
func came(until string) bool {
	at, err := time.Parse(time.RFC3339, until)
	return err == nil && !time.Now().Before(at)
}

// Snooze puts a conversation off until a time or, with answer, until its next answer. Without either it comes back as it was.
func (e *Engine) Snooze(id, until string) error {
	if until == "" {
		if err := e.Store.EndSnoozes([]string{id}, false); err != nil {
			return err
		}
	} else if err := e.Store.Snooze(id, until); err != nil {
		return err
	}
	return e.Attend(id)
}

// Follow attends to what changed in the store after the cursor and moves it. A Task whose process died is stopped here
// first. A waiting Task is read again without a new event, for theora status can show it to the person elsewhere, and so is
// a conversation whose time came while the PC slept. A Task that cannot be stopped is told of and holds up nothing else.
func (e *Engine) Follow(after int64) (int64, error) {
	open, failed := e.Store.OpenRuns()
	for _, id := range open {
		if err := taskloop.EndDeadRun(e.Store, id); err != nil {
			failed = errors.Join(failed, lang.Errorf("Task %s 멈춤 기록 실패: %w", id, err))
		}
	}
	ids, next, err := e.Store.ChangedItems(after)
	if err != nil {
		return after, errors.Join(failed, err)
	}
	for id, a := range e.Attentions() {
		if a.State == "wait" && strings.HasPrefix(id, "T-") || came(a.Until) {
			ids = append(ids, id)
		}
	}
	if err := e.Attend(ids...); err != nil {
		return after, errors.Join(failed, err)
	}
	return next, failed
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
		a := e.conversationAttention(language, c, append(running[c.ID], running[c.Task]...))
		if c.Until != "" {
			if a, err = e.putOff(c, a); err != nil {
				return nil, err
			}
		}
		a.side = c.Side
		now[c.ID] = a
	}
	return now, nil
}

// putOff keeps a conversation the person put off from waiting, until its time comes. A new question, a failure and the
// answer it was put off for bring it back too.
func (e *Engine) putOff(c store.Conversation, a Attention) (Attention, error) {
	if came(c.Until) {
		if err := e.Store.EndSnoozes([]string{c.ID}, true); err != nil {
			return a, err
		}
		again, err := e.readAttention([]string{c.ID})
		return again[c.ID], err
	}
	if a.news > c.PutOffAt && (a.Ask != "" || c.Status == "error" || c.Until == "answer") {
		return a, e.Store.EndSnoozes([]string{c.ID}, false)
	}
	a.Until = c.Until
	if a.State == "wait" {
		a.State = "seen"
	}
	return a, nil
}

// conversationAttention goes from what holds the conversation up to what can wait. running are its Tasks at work.
func (e *Engine) conversationAttention(language lang.Language, c store.Conversation, running []string) Attention {
	pending, _, progress := e.snapshot(&c)
	switch {
	case pending != nil:
		return Attention{State: "wait", Kind: pending.Kind, Since: c.StatusAt, Line: pending.line(language), Ask: pending.ID, news: c.StatusID}
	case c.SandboxPending || c.Status == "working" || c.Status == "preparing" || c.Status == "asking" || c.Status == "rewinding":
		since := c.StatusAt
		if !progress.WorkingSince.IsZero() {
			since = progress.WorkingSince.UTC().Format(time.RFC3339Nano)
		}
		return Attention{State: "work", Kind: "work", Since: since, Line: progress.line(language)}
	}
	a := Attention{State: "seen", Since: c.StatusAt, Line: cmp.Or(c.Error, c.Answer), news: c.AnswerID}
	if c.Status == "error" {
		a.news = c.StatusID
	}
	switch {
	case c.Unread && c.Status == "error":
		a.State, a.Kind = "wait", "error"
	case c.Unread:
		a.State, a.Kind = "wait", "answer"
	case len(running) > 0:
		a.State, a.Kind, a.Line = "work", "task", strings.Join(running, " · ")
	}
	return a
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
	a := Attention{State: "seen", Since: t.End.RecordedAt, Line: store.Line(t.End.Reason, 300), news: t.End.ID}
	if t.End.Kind == "landing" {
		a.Line = store.Line(t.End.Choice, 300)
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
func (p *Pending) line(l lang.Language) string {
	text := p.Name
	switch {
	case p.Kind == "question":
		text = p.Questions[0].Question
	case p.Kind == "plan":
		text = l.Say("계획 · %s", p.Name)
	case p.Action == "shell" || p.Action == "write":
		text = p.Target
	}
	return store.Line(text, 300)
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
