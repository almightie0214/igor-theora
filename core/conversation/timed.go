package conversation

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	// lookAgain is the longest that the alarm sleeps. On Linux a timer does not count while the PC sleeps, and anywhere a
	// person can set the clock.
	lookAgain = 5 * time.Minute
	// tooLate is how long after its time something may still go by itself. Hours later it may not be what the person wanted.
	tooLate = 10 * time.Minute
)

var errPast = lang.Errorf("이미 지난 때입니다")

// When is when a word goes: as soon as the assistant can hear it, at the end of the turn at work, or at a time.
type When struct {
	Later bool   `json:"later"`
	At    string `json:"at"`
}

func (t When) set(w *store.HumanWord) error {
	if t.Later {
		w.Delivery = "later"
	}
	if t.At == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, t.At)
	if err != nil {
		return lang.Errorf("보낼 때가 올바르지 않습니다")
	}
	if !time.Now().Before(at) {
		return errPast
	}
	w.Delivery, w.At = "later", store.Timed(at)
	return nil
}

// SetTime has a waiting word go at another time.
func (e *Engine) SetTime(id string, seq int, at string) error {
	var w store.HumanWord
	if err := (When{At: at}).set(&w); err != nil {
		return err
	}
	if err := e.Store.SetWordTime(id, seq, w.At); err != nil {
		return err
	}
	return e.waits(id)
}

// Resume has a turn that no account could answer go on once, when the first of them opens again.
func (e *Engine) Resume(id string) error {
	if err := e.resume(id); err != nil {
		return err
	}
	return e.waits(id)
}

func (e *Engine) resume(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	var why failure
	if c.Status == "error" {
		data, err := e.Store.ConversationFailure(id)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &why); err != nil {
			return err
		}
	}
	var opens time.Time
	for _, a := range why.Accounts {
		if !a.OpensAt.IsZero() && (opens.IsZero() || a.OpensAt.Before(opens)) {
			opens = a.OpensAt
		}
	}
	if !time.Now().Before(opens) {
		return lang.Errorf("한도가 풀리는 때가 이미 지났거나 알 수 없습니다. 다시 시도하세요")
	}
	if err := e.Store.SetResume(id, store.Timed(opens.Add(time.Second))); err != nil { // Not in the second before it opens.
		return err
	}
	return e.Store.See([]string{id})
}

// StayStopped takes that back.
func (e *Engine) StayStopped(id string) error {
	if err := e.Store.SetResume(id, ""); err != nil {
		return err
	}
	return e.waits(id)
}

// waits tells the screens that other words wait than before, or for another time.
func (e *Engine) waits(id string) error {
	e.Listed(id)
	return e.Attend(id)
}

// came reports that the time is here. answer is no time.
func came(until string) bool {
	at, err := time.Parse(time.RFC3339, until)
	return err == nil && !time.Now().Before(at)
}

// SetDaily has Digest run every day at a time of the clock, as 09:00, or never without one.
func (e *Engine) SetDaily(clock string) {
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	if clock == e.daily {
		return
	}
	e.daily, e.dailyAt = clock, nextDaily(clock, time.Now())
	e.setAlarm(0)
}

// nextDaily is the first time after now at which a clock shows it, zero without one.
func nextDaily(clock string, now time.Time) time.Time {
	if clock == "" {
		return time.Time{}
	}
	return store.Every{Unit: "day", Clock: clock}.Next(now)
}

// dayOver reports that the time of the digest is here, once a day. A day on which nothing ran then goes without.
func (e *Engine) dayOver() bool {
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	now, at := time.Now(), e.dailyAt
	e.dailyAt = nextDaily(e.daily, now)
	return !at.IsZero() && !now.Before(at) && now.Sub(at) <= tooLate
}

// Waiting counts what waits for the person in the lists.
func (e *Engine) Waiting() (n int) {
	for _, a := range e.Attentions() {
		if a.State == "wait" && !a.side {
			n++
		}
	}
	return n
}

// wind sets the alarm again after something other than what the lists show changed what may go.
func (e *Engine) wind() {
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	e.setAlarm(0)
}

// setAlarm has the alarm ring at the next time at which something goes or comes back by itself, but not before the wait is
// over. There is one alarm for all. Callers hold attentionMu.
func (e *Engine) setAlarm(wait time.Duration) {
	if e.alarm != nil {
		e.alarm.Stop()
	}
	next := e.dailyAt
	if !e.turnAt.IsZero() && (next.IsZero() || e.turnAt.Before(next)) && e.bound() {
		next = e.turnAt
	}
	for id, a := range e.attention {
		if a.Goes != "" && !e.mayGo(id) {
			a.Goes = ""
		}
		for _, until := range []string{a.Until, a.Goes} {
			if at, err := time.Parse(time.RFC3339, until); err == nil && (next.IsZero() || at.Before(next)) {
				next = at
			}
		}
	}
	if next.IsZero() {
		return
	}
	e.alarm = time.AfterFunc(min(max(time.Until(next), wait), lookAgain), func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.ctx.Err() == nil {
			e.wg.Go(e.ring)
		}
	})
}

// mayGo tells whether something of the conversation can go by itself: not while it is moved, or while the person changes a
// word of it. What ends that sets the alarm again.
func (e *Engine) mayGo(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mayGoLocked(id)
}

func (e *Engine) mayGoLocked(id string) bool {
	_, halted := e.halted[id]
	e.rewording.Lock()
	defer e.rewording.Unlock()
	return e.chatModels != nil && !halted && e.rewording.first(id) == 0
}

// ring does what is due. It looks at the clock and at what the lists show, and reads nothing before a time has come. What
// fails is told and tried again later.
func (e *Engine) ring() {
	var wait time.Duration
	for id, a := range e.Attentions() {
		goes := came(a.Goes) && e.mayGo(id)
		if !goes && !came(a.Until) {
			continue
		}
		var err error
		if goes {
			if err = e.sendDue(id); err == nil {
				err = e.waits(id)
			}
		} else {
			err = e.Attend(id)
		}
		if err != nil && e.ctx.Err() == nil {
			wait = lookAgain
			e.Report(lang.Textf("%s: 정한 때에 할 일을 하지 못함", id), err)
		}
	}
	if err := e.runDue(); err != nil && e.ctx.Err() == nil {
		wait = lookAgain
		e.Report(lang.Textf("예약을 돌리지 못함"), err)
	}
	if e.dayOver() {
		if err := e.Digest(); err != nil {
			e.Report(lang.Textf("하루 정리를 알리지 못함"), err)
		}
	}
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	e.setAlarm(wait)
}

// sendDue has the words go whose time came: to an assistant at rest now, and otherwise at the end of its turn, for they
// close no question that the person has not answered.
func (e *Engine) sendDue(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx.Err() != nil || !e.mayGoLocked(id) {
		return e.ctx.Err()
	}
	c, err := e.Store.Conversation(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	delivery := "now"
	l := e.active[id]
	if l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		if !l.idle || l.pending != nil {
			delivery = "later"
		}
	}
	now := time.Now()
	going, err := e.Store.SendDue(id, delivery, now, now.Add(-tooLate))
	if err != nil {
		return err
	}
	if came(c.Resumes) {
		return e.goOnDue(c, c.Resumes < store.Timed(now.Add(-tooLate)))
	}
	if going > 0 && (l == nil || l.pending == nil) {
		e.wakeLocked(c)
	}
	return nil
}

// goOnDue has the turn go on that stopped until now, or tells that its time passed without it. Callers hold the lock.
func (e *Engine) goOnDue(c store.Conversation, missed bool) error {
	if err := e.Store.GoOnDue(c.ID, missed); err != nil {
		return err
	}
	if missed {
		return e.notice(c.ID, lang.Textf("정한 때가 지나 이어 하지 않았습니다. 그때 콘솔이 꺼져 있었거나 PC가 잠들어 있었습니다"), nil)
	}
	c.Resumes = ""
	e.wakeLocked(c)
	return nil
}
