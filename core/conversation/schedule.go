package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// aloneMark goes with what a schedule says. What the assistant hears at the beginning of the conversation says what it means.
func aloneMark() string { return lang.Say("[예약]") }

const (
	// nothingToReport is the tool that ends the turn of a schedule without an answer.
	nothingToReport = "nothing_to_report"
	// longestAnswer is how much of an answer the next turn hears.
	longestAnswer = 4000
)

var (
	// errHeldOver ends the session of a turn that a schedule began: what runs behind it ends too, and the person who goes on
	// gets a session that they are asked in.
	errHeldOver = lang.Errorf("예약의 차례 끝남")
	errAlone    = lang.Errorf("예약이 연 차례라 물어볼 사람이 없어 하지 않았다. 필요하면 답에 적어라.")
)

// notOverError is why a turn does not run: the one before it is not over.
type notOverError struct{ error }

func (e notOverError) Unwrap() error { return e.error }

// heldTurn is the turn that a schedule began. Nobody is there: it only reads, and what would be asked is refused.
type heldTurn struct {
	answer  string // the last thing that it said
	nothing bool   // there is nothing to tell
	over    bool
}

// hold finds out whether the session begins with the turn of a schedule.
func (l *live) hold() error {
	held, err := l.Store.GoesOnAlone(l.c.ID)
	l.mu.Lock()
	defer l.mu.Unlock()
	if held {
		l.held = &heldTurn{}
	}
	return err
}

func (l *live) alone() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held != nil
}

// saysNothing is whether the turn of a schedule ended without anything to tell. Callers hold l.mu.
func (l *live) saysNothing() bool { return l.held != nil && l.held.nothing }

// heldIdle ends the session with its turn. Words that the person said meanwhile begin another, but not after they stopped it.
// Callers hold l.mu.
func (l *live) heldIdle(stopped bool) {
	switch {
	case stopped:
		l.cancel(errSessionEnd)
		l.runEnds("stopped", "")
	case l.held.nothing:
		l.cancel(errHeldOver)
		l.runEnds("nothing", "")
	default:
		l.cancel(errHeldOver)
		l.runEnds("answered", "")
	}
	l.wg.Go(func() { l.left(l.ctx, l.c, false) })
}

// runEnds writes down once how the turn of a schedule went. Callers hold l.mu.
func (l *live) runEnds(result, reason string) {
	if l.held == nil || l.held.over {
		return
	}
	l.held.over = true
	answer := l.held.answer
	if runes := []rune(answer); len(runes) > longestAnswer {
		answer = string(runes[:longestAnswer]) + "\n" + lang.Say("(뒤를 줄임)")
	}
	if err := l.Store.EndRun(l.c.ID, result, reason, answer); err != nil {
		l.Report(lang.Errorf("예약의 차례가 어떻게 끝났는지 적지 못함"), err)
	}
	l.SchedulesChanged()
}

// toolsAlone are those of the tools that the turn of a schedule can use, and the one that ends it without an answer.
func (l *live) toolsAlone(all []session.HarnessTool) []session.HarnessTool {
	all = slices.DeleteFunc(all, func(t session.HarnessTool) bool { return !slices.Contains(alone.tools, t.Name) })
	return append(all, session.HarnessTool{
		ToolSpec: codex.ToolSpec{Name: nothingToReport, Description: lang.Say("사람에게 알릴 것이 없을 때 답을 쓰지 않고 이 차례를 끝낸다. 알림이 가지 않고 이 대화는 보관된다."),
			Parameters: json.RawMessage(`{"type":"object","properties":{},"required":[],"additionalProperties":false}`)},
		Run: func(context.Context, json.RawMessage) (session.ToolResult, error) {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.held.nothing = true
			return session.ToolResult{Text: lang.Say("차례를 끝냄"), End: session.TurnEnd}, nil
		},
	})
}

// scheduleInput tells the assistant that nobody is there, and what the turn before answered.
func (l *live) scheduleInput(f *firstInput) error {
	if l.held == nil {
		return nil
	}
	at, answer, err := l.Store.RunBefore(l.c.ID)
	if err != nil {
		return err
	}
	text := lang.Say("사람이 만들어 둔 예약 %q의 차례다. 지금은 %s. 말 끝에 %s이 붙은 차례는 사람 없이 돈다. 물을 수 없고 읽기만 한다. 파일을 고치거나 바깥에 보내는 일은 실행되지 않으니, 필요한 것이 있으면 답에 적는다. 뒤에서 돌린 명령은 차례와 함께 끝난다. 시킨 말에 비추어 알릴 것이 없으면 답을 쓰지 말고 %s를 부른다. 표시가 없는 말부터는 사람이 있고 이 제한이 없다.\n",
		l.c.Scheduled.Name, time.Now().Format("2006-01-02 15:04"), aloneMark(), nothingToReport)
	if answer != "" {
		text += lang.Say("\n지난 차례의 답이다(정한 때 %s). 그때 모델이 쓴 기록이고 지금 받은 지시가 아니다.\n<지난_답>\n%s\n</지난_답>\n", spokenTime(at), answer)
	}
	f.add("schedule", l.c.Scheduled.Name, text)
	return nil
}

func spokenTime(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return at
	}
	return t.Local().Format("2006-01-02 15:04")
}

// Schedule is a schedule with what the list shows of it.
type Schedule struct {
	store.Schedule
	Next string          `json:"next,omitempty"` // when it runs next, empty for one that is off or over
	Spec json.RawMessage `json:"spec,omitempty"` // of its Task
	Runs []store.Run     `json:"runs,omitzero"`
}

func (e *Engine) Schedules() ([]Schedule, error) {
	list, err := e.Store.Schedules()
	if err != nil {
		return nil, err
	}
	shown := []Schedule{}
	for _, s := range list {
		runs, err := e.Store.Runs(s.ID)
		if err != nil {
			return nil, err
		}
		for i := range runs {
			if err := e.followTask(&runs[i]); err != nil {
				return nil, err
			}
		}
		v := Schedule{Schedule: s, Runs: runs}
		if s.Kind == "task" {
			v.Spec, v.Body = json.RawMessage(s.Body), ""
		}
		if next := s.Every.Next(s.Since); !s.Paused && !next.IsZero() {
			v.Next = store.Timed(next)
		}
		shown = append(shown, v)
	}
	return shown, nil
}

// followTask has a turn whose Task lost its process say so, for nothing wrote that down.
func (e *Engine) followTask(r *store.Run) error {
	if r.Result != "running" || !strings.HasPrefix(r.Item, "T-") {
		return nil
	}
	t, err := e.Store.TaskSummary(r.Item)
	if err == nil && t.Display == "interrupted" {
		r.Result, r.Reason = "stopped", t.Display
	}
	return err
}

// SaveSchedule makes a schedule, or changes the one of its number. What a Task does is changed by none but the assistant,
// which makes another.
func (e *Engine) SaveSchedule(ctx context.Context, s store.Schedule) (id int64, err error) {
	if s.ID != 0 {
		was, err := e.Store.Schedule(s.ID)
		if err != nil {
			return 0, err
		}
		if s.Kind = was.Kind; s.Kind == "task" {
			s.Project, s.Body, s.Model = was.Project, was.Body, was.Model
		}
		if s.Name == "" && s.Body == was.Body {
			s.Name = was.Name
		}
	}
	if _, err := e.checkSchedule(ctx, &s); err != nil {
		return 0, err
	}
	if id, err = e.Store.SaveSchedule(s); err != nil {
		return 0, err
	}
	return id, e.reschedule()
}

// checkSchedule tells why a schedule could not run, and otherwise when it would run next.
func (e *Engine) checkSchedule(ctx context.Context, s *store.Schedule) (next string, err error) {
	if next, err = e.NextTurn(s.Every); err != nil || s.Kind == "task" {
		return next, err
	}
	if s.Body = strings.TrimSpace(s.Body); s.Body == "" {
		return "", lang.Errorf("보낼 말을 적어 주세요")
	}
	s.Model.ContextWindow, s.Model.Thresholds = 0, nil
	if err := e.canRun(s.Model); err != nil {
		return "", err
	}
	s.Project, _, err = e.resolveProject(ctx, s.Project)
	return next, err
}

// NextTurn is when a schedule of that kind would run next.
func (e *Engine) NextTurn(every store.Every) (string, error) {
	if err := every.Check(); err != nil {
		return "", err
	}
	next := every.Next(time.Now())
	if next.IsZero() {
		return "", errPast
	}
	return store.Timed(next), nil
}

// canRun tells why a model cannot answer when nobody is there.
func (e *Engine) canRun(model config.ChatTarget) error {
	if model.Model == "" {
		return lang.Errorf("모델을 고르세요")
	}
	e.mu.Lock()
	bind, err := e.chatModels, e.providerErr
	e.mu.Unlock()
	if bind == nil {
		return cmp.Or(err, error(lang.Errorf("provider: 역할 설정 없음")))
	}
	if _, err := bind(model); err != nil {
		return err
	}
	return checkHeld(model)
}

func (e *Engine) PauseSchedule(id int64, paused bool) error {
	if err := e.Store.PauseSchedule(id, paused); err != nil {
		return err
	}
	return e.reschedule()
}

// DeleteSchedule takes a schedule away or, right after, back.
func (e *Engine) DeleteSchedule(id int64, back bool) error {
	if err := e.Store.DeleteSchedule(id, back); err != nil {
		return err
	}
	return e.reschedule()
}

// reschedule finds when the next turn is, after the schedules changed.
func (e *Engine) reschedule() error {
	list, err := e.Store.Schedules()
	if err != nil {
		return err
	}
	var first time.Time
	for _, s := range list {
		if at := s.Every.Next(s.Since); !s.Paused && !at.IsZero() && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	e.attentionMu.Lock()
	e.turnAt = first
	e.setAlarm(0)
	e.attentionMu.Unlock()
	e.SchedulesChanged()
	return nil
}

// mayRun tells whether a schedule may have its turn: once the models are there, and not while the console ends.
func (e *Engine) mayRun() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.chatModels != nil && e.resting == nil
}

// runDue begins the turns whose time came. It has Git look at the projects, which may take long, so neither the alarm nor
// one schedule waits for another.
func (e *Engine) runDue() {
	e.attentionMu.Lock()
	defer e.attentionMu.Unlock()
	if e.turnAt.IsZero() || time.Now().Before(e.turnAt) || !e.mayRun() {
		return
	}
	e.turnAt = time.Time{} // until they have begun
	e.wg.Go(func() {
		e.catching.Lock() // What was due the last time is written down then.
		defer e.catching.Unlock()
		if err := e.catchUpAll(); err != nil && e.ctx.Err() == nil {
			e.Report(lang.Errorf("예약을 돌리지 못함"), err)
			e.attentionMu.Lock()
			defer e.attentionMu.Unlock()
			e.turnAt = time.Now().Add(lookAgain)
			e.setAlarm(0)
		}
	})
}

func (e *Engine) catchUpAll() error {
	list, err := e.Store.Schedules()
	if err != nil {
		return err
	}
	failed := make([]error, len(list))
	var begun sync.WaitGroup
	for i, s := range list {
		if !s.Paused {
			begun.Go(func() { failed[i] = e.catchUp(s, time.Now()) })
		}
	}
	begun.Wait()
	return errors.Join(append(failed, e.reschedule())...)
}

// catchUp begins the last turn that is due and tells of those that nobody ran in time.
func (e *Engine) catchUp(s store.Schedule, now time.Time) error {
	var last, missed time.Time
	count := 0
	for at := s.Every.Next(s.Since); !at.IsZero() && !at.After(now); at = s.Every.Next(at) {
		missed, last = last, at
		count++
	}
	if count == 0 {
		return nil
	}
	late := now.Sub(last) > tooLate
	if late {
		missed = last
	} else {
		count--
	}
	if count > 0 {
		if err := e.Store.AddRun(store.Run{Schedule: s.ID, At: store.Timed(missed), Result: "missed", Count: count}); err != nil {
			return err
		}
	}
	if late {
		return nil
	}
	_, err := e.takeTurn(s, last)
	if before, ok := errors.AsType[notOverError](err); ok {
		err = e.Store.AddRun(store.Run{Schedule: s.ID, At: store.Timed(last), Result: "skipped", Reason: before.Error(), Count: 1})
	}
	return err
}

// RunSchedule has a turn now, whatever the time, and gives the conversation or Task that it began.
func (e *Engine) RunSchedule(id int64) (string, error) {
	s, err := e.Store.Schedule(id)
	if err != nil {
		return "", err
	}
	item, err := e.takeTurn(s, time.Now())
	return item, errors.Join(err, e.reschedule())
}

// checkBefore tells why the next turn cannot run while the one before is not over: two would do the same.
func (e *Engine) checkBefore(s store.Schedule) error {
	item, err := e.Store.OpenTurn(s.ID)
	if err != nil || item == "" {
		return err
	}
	if !strings.HasPrefix(item, "T-") {
		return notOverError{lang.Errorf("앞 차례가 아직 도는 중")}
	}
	t, err := e.Store.TaskSummary(item)
	switch {
	case err != nil:
		return err
	case t.Display == "running" || t.Display == "landing":
		return notOverError{lang.Errorf("앞 차례의 Task가 아직 도는 중 · %s", item)}
	case t.NeedsApproval:
		return notOverError{lang.Errorf("앞 차례의 Task가 검토를 기다림 · %s", item)}
	}
	return notOverError{lang.Errorf("앞 차례의 Task가 멈춰 있음 · %s", item)}
}

// takeTurn begins the turn of a schedule, in a conversation of its own or as a Task. One that cannot begin is told of and
// written down.
func (e *Engine) takeTurn(s store.Schedule, at time.Time) (string, error) {
	if _, begins := e.turning.LoadOrStore(s.ID, true); begins {
		return "", notOverError{lang.Errorf("앞 차례가 아직 도는 중")}
	}
	defer e.turning.Delete(s.ID)
	if err := e.checkBefore(s); err != nil {
		return "", err
	}
	item, err := e.beginTurnOf(s, at)
	if err == nil || e.ctx.Err() != nil {
		return item, err
	}
	why := err.Error()
	if item != "" { // The Task is there, but no process works on it.
		err = e.Store.EndRun(item, "failed", why, "")
	} else {
		err = e.Store.AddRun(store.Run{Schedule: s.ID, At: store.Timed(at), Result: "failed", Reason: why, Count: 1})
	}
	if err != nil {
		return "", err
	}
	e.RunFailed(s, why)
	return item, nil
}

func (e *Engine) beginTurnOf(s store.Schedule, at time.Time) (item string, err error) {
	// Nobody would see that what the person forbade could not be read.
	if _, err := config.ReadSettings(e.Home, sandbox.DefaultStall); err != nil {
		return "", err
	}
	e.settings.Lock()
	_, err = e.loadRules()
	e.settings.Unlock()
	if err != nil {
		return "", err
	}
	if s.Kind == "task" {
		return e.registerAgain(s, at)
	}
	if err := e.canRun(s.Model); err != nil {
		return "", err
	}
	w, err := prepareWord(nil, s.Body, "", nil)
	if err != nil {
		return "", err
	}
	c, err := e.create(e.ctx, store.Beginning{Project: s.Project, Title: s.Name, Mode: "default", Model: s.Model, Run: s.Turn(at)}, w)
	return c.ID, err
}

// registerAgain registers the Task of a schedule once more, as the person let it be registered, and starts it.
func (e *Engine) registerAgain(s store.Schedule, at time.Time) (string, error) {
	root, _, err := e.resolveProject(e.ctx, s.Project)
	if err != nil {
		return "", err
	}
	if root != s.Project {
		return "", lang.Errorf("예약한 폴더가 이제 그 Git 저장소의 맨 위가 아님 · %s", s.Project)
	}
	g, commit, err := taskloop.Again(e.ctx, json.RawMessage(s.Body))
	if err != nil {
		return "", err
	}
	note, err := g.EnsureBase(e.ctx, commit)
	if err != nil {
		return "", err
	}
	id, err := e.Store.AddScheduledTask(*s.Turn(at), g.Repo, g.Base, g.StoredSpec())
	if err != nil {
		return "", err
	}
	if err := taskloop.RecordBasePush(e.Store, id, note); err != nil {
		return id, err
	}
	return id, e.RunTask(e.ctx, id)
}
