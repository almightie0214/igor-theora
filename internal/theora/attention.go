package theora

import (
	"encoding/json"
	"net/http"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
)

// attentionFrame tells what the items show, null for one that is gone. A whole frame replaces what the screen knew.
func attentionFrame(whole bool, items any) string {
	data, _ := json.Marshal(map[string]any{"whole": whole, "items": items})
	return "event: attention\ndata: " + string(data) + "\n\n"
}

// publishAttention tells every screen what changed. A screen in the background hears only of a new state.
func (a *consoleAPI) publishAttention(changed map[string]conversation.AttentionChange) {
	items, stirred := map[string]*conversation.Attention{}, false
	for id, c := range changed {
		items[id] = c.Now
		stirred = stirred || c.Stirred()
	}
	a.send(attentionFrame(false, items), stirred)
}

func (a *consoleAPI) attend(id string) { a.attended(a.conversations.Attend(id)) }

func (a *consoleAPI) attended(err error) {
	if err != nil && a.ctx.Err() == nil {
		a.output.report(lang.Errorf("대화 상태 확인 실패"), err)
	}
}

func (a *consoleAPI) progressChanged(id string) {
	a.publishSandbox(id)
	a.attend(id)
}

type itemList struct {
	IDs []string `json:"ids"`
}

// seeItems marks conversations and Tasks as seen, and unseeItems has them wait for the person again.
func (a *consoleAPI) seeItems(r *http.Request) (any, error) {
	return changeItems(r, a.conversations.See)
}

func (a *consoleAPI) unseeItems(r *http.Request) (any, error) {
	return changeItems(r, a.conversations.Unsee)
}

func changeItems(r *http.Request, change func(ids ...string) error) (any, error) {
	var body itemList
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	return okResult(change(body.IDs...))
}
