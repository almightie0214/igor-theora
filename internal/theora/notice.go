package theora

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	// answerDelay leaves the person who sees an answer come the time to look at it.
	answerDelay = 10 * time.Second
	// handsOn is how long after the last touch of a screen the person still counts as being at it.
	handsOn = time.Minute
	// testNoticeID is the notice that shows the person what notices look like.
	testNoticeID = "test"
	// digestNoticeID is the notice that the person asked for at a time of the day.
	digestNoticeID = "digest"
)

// Notice tells the person outside the console that a conversation or a Task waits for them. A newer one of the same item
// takes its place.
type Notice struct {
	ID     string    `json:"id"`
	Path   string    `json:"path"`
	Title  string    `json:"title"`
	Body   string    `json:"body,omitempty"`
	At     time.Time `json:"at,omitzero"`      // when the phones were woken
	Always bool      `json:"always,omitempty"` // also while the console is in front
	news   bool      // of no conversation or Task that waits, so the phones show it for a day
}

// attentionChanged runs under the lock of the states, so what it starts must not wait for them.
func (a *consoleAPI) attentionChanged(changed map[string]conversation.AttentionChange) {
	a.publishAttention(changed)
	for id, c := range changed {
		if c.Stirred() {
			a.checkAwake()
		}
		if !c.News && c.Now != nil && c.Now.State == "wait" {
			continue
		}
		a.mu.Lock()
		delete(a.notices, id) // What was told of it waits no more. A new question may not be told yet.
		a.mu.Unlock()
		if stop := a.telling[id]; stop != nil {
			stop()
			delete(a.telling, id)
		}
		if c.News {
			ctx, stop := context.WithCancel(a.ctx)
			a.telling[id] = stop
			a.wg.Go(func() { defer stop(); a.tell(ctx, id, *c.Now) })
		}
	}
}

// tell reaches the person outside the screen. Only an answer can wait: for the person to see it by themselves, and with
// the phones until they have left the screen.
func (a *consoleAPI) tell(ctx context.Context, id string, at conversation.Attention) {
	answer := at.Kind == "answer"
	if answer && !stillWaits(ctx, answerDelay) {
		return
	}
	n, err := a.noticeOf(id, at)
	if err != nil {
		a.output.report(lang.Errorf("%s 알림 만들기 실패", id), err)
	}
	n, phones := a.announce(n, at.Ask != "")
	if !phones {
		return
	}
	for answer {
		a.mu.Lock()
		left := handsOn - time.Since(a.touched)
		a.mu.Unlock()
		if left <= 0 {
			break
		}
		if !stillWaits(ctx, left) {
			return
		}
	}
	a.push(n)
}

// stillWaits reports, after the time, whether what is to be told still waits: its end cancels the context.
func stillWaits(ctx context.Context, after time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(after):
		return true
	}
}

func (a *consoleAPI) noticeOf(id string, at conversation.Attention) (Notice, error) {
	n := Notice{ID: id, Path: "/c/" + id, Body: at.Line}
	var err error
	if strings.HasPrefix(id, "T-") {
		n.Path = "/task/" + id
		n.Title, err = a.db.TaskTitle(id)
	} else {
		var c store.Conversation
		c, err = a.db.Conversation(id)
		n.Title = c.Title
	}
	n.Title = cmp.Or(n.Title, id)
	return n, err
}

// announce tells this PC as the person chose: the open screens by sound, the Windows app by a notice. It gives the notice
// as the person wants to read it, and whether they want one at all.
func (a *consoleAPI) announce(n Notice, ask bool) (Notice, bool) {
	choices, _ := config.ReadConsole(a.home)
	kind, ways, wordless := "done", choices.Notify.Done, lang.Say("끝난 일이 있습니다")
	if ask {
		kind, ways, wordless = "ask", choices.Notify.Ask, lang.Say("답을 기다리는 대화가 있습니다")
		n.Title = lang.Say("답을 기다림 · %s", n.Title)
	}
	if !choices.NotifyWords {
		n.Title, n.Body = wordless, ""
	}
	if ways.Sound {
		data, _ := json.Marshal(map[string]any{"kind": kind, "at": time.Now()})
		a.send("event: sound\ndata: "+string(data)+"\n\n", true)
	}
	n.Always = n.Always || choices.NotifyWhen == "always"
	told := ways.Notice || n.ID == testNoticeID
	if told {
		a.output.publish(DesktopEvent{Notice: &n})
	}
	return n, told
}

// testNotice shows the person what notices look like, on this PC and on the phones, even with the console in front.
func (a *consoleAPI) testNotice(*http.Request) (any, error) {
	n, _ := a.announce(Notice{ID: testNoticeID, Path: "/now", Title: lang.Say("시험 알림"), Body: lang.Say("대화가 끝나면 답의 앞부분이 여기에 보입니다."), Always: true, news: true}, false)
	a.wg.Go(func() { a.push(n) })
	return okResult(nil)
}

// digest counts what waits for the person and what ended since the day before. It says nothing when there is nothing, or
// while the settings cannot be read.
func (a *consoleAPI) digest() error {
	if _, err := config.ReadConsole(a.home); err != nil {
		return err
	}
	landed, stopped, err := a.db.EndedTasks(time.Now().AddDate(0, 0, -1))
	if err != nil {
		return err
	}
	failed, err := a.db.FailedRuns(time.Now().AddDate(0, 0, -1))
	if err != nil {
		return err
	}
	waiting := a.conversations.Waiting()
	var said []string
	for _, count := range []struct {
		n    int
		text string
	}{{waiting, lang.Say("확인 필요 %d", waiting)}, {landed, lang.Say("끝난 Task %d", landed)}, {stopped, lang.Say("멈춘 Task %d", stopped)}, {failed, lang.Say("예약 실패 %d", failed)}} {
		if count.n > 0 {
			said = append(said, count.text)
		}
	}
	if len(said) == 0 {
		return nil
	}
	n := Notice{ID: digestNoticeID, Path: "/now", Title: lang.Say("하루 정리"), Body: strings.Join(said, " · "), Always: true, news: true}
	a.output.publish(DesktopEvent{Notice: &n})
	a.push(n)
	return nil
}

// phoneNotices is what the service worker shows after a push: what was told and still waits, and the news of the day, the
// latest last.
func (a *consoleAPI) phoneNotices(*http.Request) (any, error) {
	now := a.conversations.Attentions()
	a.mu.Lock()
	defer a.mu.Unlock()
	maps.DeleteFunc(a.notices, func(id string, n Notice) bool {
		if n.news {
			return time.Since(n.At) > 24*time.Hour
		}
		return now[id].State != "wait"
	})
	return slices.SortedFunc(maps.Values(a.notices), func(a, b Notice) int { return a.At.Compare(b.At) }), nil
}

// touch learns from a request when the person last touched the screen that sent it.
func (a *consoleAPI) touch(r *http.Request) {
	idle, err := strconv.ParseUint(r.Header.Get("Theora-Idle"), 10, 31)
	if err != nil {
		return
	}
	at := time.Now().Add(-time.Duration(idle) * time.Second)
	a.mu.Lock()
	defer a.mu.Unlock()
	if at.After(a.touched) {
		a.touched = at
	}
}
