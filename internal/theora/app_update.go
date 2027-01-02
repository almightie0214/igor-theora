package theora

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
)

// appUpdate is what the Windows app last told of a newer release, for the screens outside its window. Only the app looks for
// one and installs it. It is gone with the app's connection.
type appUpdate struct {
	mu    sync.Mutex
	state json.RawMessage
}

// updateAsks are what a person can ask of the app about an update.
var updateAsks = []string{"check", "load", "start", "cancel", "hide"}

// tellUpdate passes on what the app knows of an update now.
func (a *consoleAPI) tellUpdate(r *http.Request) (any, error) {
	var state json.RawMessage
	if err := decode(r, &state, 1<<20); err != nil {
		return nil, err
	}
	a.setUpdate(func() (json.RawMessage, bool) { return state, true })
	return okResult(nil)
}

// desktopEvents takes back what the app told once it listens no more: nobody is left to ask.
func (a *consoleAPI) desktopEvents(w http.ResponseWriter, r *http.Request) {
	a.output.stream(w, r)
	a.setUpdate(func() (json.RawMessage, bool) { return nil, a.update.state != nil && !a.output.heard() })
}

// setUpdate decides and tells in one step, so that the screens hear of the states in their order.
func (a *consoleAPI) setUpdate(next func() (state json.RawMessage, changed bool)) {
	a.update.mu.Lock()
	defer a.update.mu.Unlock()
	if state, changed := next(); changed {
		a.update.state = state
		a.publish(updateFrame(state))
	}
}

// askUpdate hands to the app what a person pressed on a screen outside its window.
func (a *consoleAPI) askUpdate(r *http.Request) (any, error) {
	var b struct {
		Ask string `json:"ask"`
	}
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	if !slices.Contains(updateAsks, b.Ask) {
		return nil, &apiError{http.StatusBadRequest, lang.Errorf("업데이트에 할 수 없는 요청입니다 · %q", b.Ask)}
	}
	a.update.mu.Lock()
	defer a.update.mu.Unlock()
	if a.update.state == nil {
		return nil, &apiError{http.StatusConflict, lang.Errorf("PC의 Theora 앱과 연결되어 있지 않아 업데이트할 수 없습니다. PC에서 앱을 확인하세요.")}
	}
	a.output.publish(DesktopEvent{Update: b.Ask})
	return okResult(nil)
}

func (a *consoleAPI) updateNow() string {
	a.update.mu.Lock()
	defer a.update.mu.Unlock()
	return updateFrame(a.update.state)
}

func updateFrame(state json.RawMessage) string {
	data, _ := json.Marshal(state) // on one line, and null without a state
	return "event: update\ndata: " + string(data) + "\n\n"
}
