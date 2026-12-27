package theora

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/coder/websocket"
)

// shellTab is a shell tab as the terminal view lists it.
type shellTab struct {
	N      int    `json:"n"`
	Name   string `json:"name"`
	Shell  string `json:"shell"`             // its kind, by id
	Hidden bool   `json:"hidden,omitempty"`  // nobody can tell what it runs
	Run    string `json:"running,omitempty"` // the first of what the shell started that still runs
	End    string `json:"end,omitempty"`     // why the shell ended, once it has
	Exit   int    `json:"exit,omitempty"`
}

// terminalRoutes serve the panel's terminal view: the conversation's shell tabs, and its
// background commands' output as read-only tabs. A console token is the PC's shell.
func (a *consoleAPI) terminalRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		// A stop names a unique in-memory job, not any archived files.
		// Do not keep the item locked while waiting for the process to exit.
		"POST /api/conversations/{id}/background/{n}/stop": func(r *http.Request) (any, error) {
			if err := a.checkLive(r); err != nil {
				return nil, err
			}
			n, err := strconv.ParseUint(r.PathValue("n"), 10, 64)
			if err != nil {
				return nil, &apiError{400, lang.Errorf("명령 번호가 숫자가 아님")}
			}
			if err := a.checkRun(r); err != nil {
				return nil, err
			}
			return okResult(a.conversations.StopBackground(r.PathValue("id"), n))
		},
		"GET /api/conversations/{id}/terminals": a.look(func(r *http.Request) (any, error) {
			id := r.PathValue("id")
			tabs := []shellTab{}
			for _, t := range a.conversations.Terminals(id) {
				tab := shellTab{N: t.N, Name: t.Name(), Shell: t.Shell}
				if end := t.Ended(); end != nil {
					tab.End, tab.Exit = a.language().Error(end), t.Exit()
				} else {
					tab.Run, tab.Hidden = t.Running(), t.Hidden()
				}
				tabs = append(tabs, tab)
			}
			return map[string]any{"tabs": tabs, "background": a.conversations.Background(id), "front": a.conversations.Front(id), "run": a.conversations.TerminalRun()}, nil
		}),
		"POST /api/conversations/{id}/terminals": a.look(func(r *http.Request) (any, error) {
			var b struct {
				Cols, Rows int
				Shell      string
			}
			if err := decode(r, &b, 1024); err != nil {
				return nil, err
			}
			tab, err := a.conversations.OpenTerminal(r.Context(), r.PathValue("id"), b.Shell, b.Cols, b.Rows)
			if errors.Is(err, conversation.ErrNoShell) {
				return nil, &apiError{404, err}
			}
			if err != nil {
				return nil, err
			}
			return map[string]any{"n": tab.N, "run": a.conversations.TerminalRun(), "hidden": tab.Hidden()}, nil
		}),
		"PUT /api/conversations/{id}/terminals/{n}": func(r *http.Request) (any, error) {
			n, err := a.shellNumber(r)
			if err != nil {
				return nil, err
			}
			var b struct{ Name string }
			if err := decode(r, &b, 4096); err != nil {
				return nil, err
			}
			return okResult(a.conversations.NameTerminal(r.PathValue("id"), n, b.Name))
		},
		"DELETE /api/conversations/{id}/terminals/{n}": func(r *http.Request) (any, error) {
			n, err := a.shellNumber(r)
			if err != nil {
				return nil, err
			}
			err = a.conversations.CloseTerminal(r.PathValue("id"), n, r.URL.Query().Has("anyway"))
			if errors.Is(err, conversation.ErrRunning) {
				return nil, &apiError{409, err}
			}
			return okResult(err)
		},
		"GET /api/conversations/{id}/commands": a.look(func(r *http.Request) (any, error) {
			commands, err := a.conversations.ProjectCommands(r.PathValue("id"))
			return map[string]any{"commands": commands}, clientError(err)
		}),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
	mux.HandleFunc("GET /api/conversations/{id}/terminals/{n}/ws", a.screenSocket(func(id, n string) (*conversation.Screen, *conversation.TerminalTab, error) {
		i, err := strconv.Atoi(n)
		if err != nil {
			return nil, nil, &apiError{400, lang.Errorf("탭 번호가 숫자가 아님")}
		}
		tab, err := a.conversations.Terminal(id, i)
		if err != nil {
			return nil, nil, &apiError{404, err}
		}
		return tab.Screen, tab, nil
	}))
	mux.HandleFunc("GET /api/conversations/{id}/background/{n}/ws", a.screenSocket(func(id, n string) (*conversation.Screen, *conversation.TerminalTab, error) {
		i, err := strconv.ParseUint(n, 10, 64)
		if err != nil {
			return nil, nil, &apiError{400, lang.Errorf("명령 번호가 숫자가 아님")}
		}
		out, err := a.conversations.BackgroundOutput(id, i)
		if err != nil {
			return nil, nil, &apiError{404, err}
		}
		return out, nil, nil
	}))
}

// shellNumber reads which shell of this run of the console a request names.
func (a *consoleAPI) shellNumber(r *http.Request) (int, error) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		return 0, &apiError{400, lang.Errorf("탭 번호가 숫자가 아님")}
	}
	return n, a.checkRun(r)
}

// checkRun refuses a request that names a shell or a command of another run of the console:
// their numbers start again with each run.
func (a *consoleAPI) checkRun(r *http.Request) error {
	if run := r.URL.Query().Get("run"); run != "" && run != a.conversations.TerminalRun() {
		return &apiError{409, lang.Errorf("콘솔이 다시 시작됨")}
	}
	return nil
}

// screenSocket streams a screen over a WebSocket: the kept output, then what follows. Binary
// messages from the page are typed into a shell tab and {"cols","rows"} resizes it; a read-only
// screen ignores both. When the screen ends the console sends {"end": why} and closes. The
// page names the console run its tab number is from (?run=); a tab of another run, one
// that is gone, or one the console refuses also gets {"end": why}, so the page stops attaching.
func (a *consoleAPI) screenSocket(find func(id, n string) (*conversation.Screen, *conversation.TerminalTab, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// A WebSocket opens with GET, which the console's own origin check lets through without an Origin.
		if origin := r.Header.Values("Origin"); len(origin) != 1 || origin[0] != consoleOrigin(r) {
			a.respond(w, nil, &apiError{403, lang.Errorf("허용되지 않은 요청 출처")})
			return
		}
		var screen *conversation.Screen
		var tab *conversation.TerminalTab
		_, err := a.look(func(r *http.Request) (any, error) {
			if r.URL.Query().Get("run") != a.conversations.TerminalRun() {
				return nil, errOtherRun
			}
			var err error
			screen, tab, err = find(r.PathValue("id"), r.PathValue("n"))
			return nil, err
		})(r)
		c, accept := websocket.Accept(w, r, nil)
		if accept != nil {
			return // Accept answered the request
		}
		defer c.CloseNow()
		if err != nil {
			endScreen(r.Context(), c, a.language().Error(screenRefused(err)))
			return
		}
		c.SetReadLimit(1 << 20)
		past, next, stop := screen.Watch()
		defer stop()
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go func() {
			defer cancel()
			for {
				kind, data, err := c.Read(ctx)
				if err != nil {
					return
				}
				if tab == nil {
					continue
				}
				if kind == websocket.MessageBinary {
					err = tab.Input(data)
				} else {
					var size struct{ Cols, Rows int }
					if err = json.Unmarshal(data, &size); err == nil {
						err = tab.Resize(size.Cols, size.Rows)
					}
				}
				if err != nil && screen.Ended() == nil {
					c.Close(websocket.StatusInternalError, closeReason(a.language().Error(err)))
					return
				}
			}
		}()
		for data, ok := past, true; ok; {
			if c.Write(ctx, websocket.MessageBinary, data) != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case data, ok = <-next:
			}
		}
		why := screen.Ended()
		if why == nil {
			// The page fell behind the output; it attaches again and reads the kept output.
			c.Close(websocket.StatusTryAgainLater, "")
			return
		}
		endScreen(ctx, c, a.language().Error(why))
	}
}

var errOtherRun = lang.Errorf("콘솔이 다시 켜져 이 탭은 끝남")

// screenRefused says to the page's person why its tab does not attach.
func screenRefused(err error) error {
	api, ok := errors.AsType[*apiError](err)
	switch {
	case errors.Is(err, errOtherRun):
		return err
	case errors.Is(err, sql.ErrNoRows):
		return lang.Errorf("없는 대화라 이 탭은 끝남")
	case ok && api.status == http.StatusConflict:
		return lang.Errorf("대화가 보관되어 이 탭은 끝남")
	case ok:
		return api // the tab or command it names is gone
	}
	return lang.Errorf("탭을 붙이지 못함: %w", err)
}

func endScreen(ctx context.Context, c *websocket.Conn, why string) {
	end, _ := json.Marshal(map[string]string{"end": why})
	if c.Write(ctx, websocket.MessageText, end) == nil {
		c.Close(websocket.StatusNormalClosure, "")
	}
}

// closeReason fits a WebSocket close reason's 123 bytes, cut at a character.
func closeReason(s string) string {
	for len(s) > 123 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}
