package theora

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Notice tells the person outside the console that a conversation or a Task waits for them. A newer one of the same item
// takes its place.
type Notice struct {
	ID    string    `json:"id"`
	Path  string    `json:"path"`
	Title string    `json:"title"`
	Body  string    `json:"body,omitempty"`
	At    time.Time `json:"at"`
}

// attentionChanged runs under the lock of the states, so what it starts must not wait for them.
func (a *consoleAPI) attentionChanged(changed map[string]conversation.AttentionChange) {
	a.publishAttention(changed)
	news := make(map[string]Notice)
	for id, c := range changed {
		if !c.Waits() {
			continue
		}
		n, err := a.noticeOf(id, *c.Now)
		if err != nil {
			a.output.report(lang.Textf("%s 알림 만들기 실패", id), err)
			continue
		}
		news[id] = n
		a.output.publish(DesktopEvent{Notice: &n})
	}
	a.mu.Lock()
	maps.DeleteFunc(a.notices, func(id string, _ Notice) bool {
		c, ok := changed[id]
		return ok && (c.Now == nil || c.Now.State != "wait")
	})
	maps.Copy(a.notices, news)
	a.mu.Unlock()
	if len(news) > 0 {
		a.wg.Go(a.push)
	}
}

func (a *consoleAPI) noticeOf(id string, at conversation.Attention) (Notice, error) {
	n := Notice{ID: id, Path: "/c/" + id, Body: at.Line, At: time.Now().UTC()}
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
	if at.Ask != "" {
		n.Title = a.language().Say("답을 기다림 · %s", n.Title)
	}
	return n, err
}

// phoneNotices is what the service worker shows after a push: what was told and still waits, the latest last.
func (a *consoleAPI) phoneNotices(*http.Request) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.SortedFunc(maps.Values(a.notices), func(a, b Notice) int { return a.At.Compare(b.At) }), nil
}
