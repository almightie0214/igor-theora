package theora

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/coder/websocket"
)

// pageRoutes serve the pages of the browser that a conversation has open. A person who opens or allows a port of this computer
// lets the pages of the conversation reach it.
func (a *consoleAPI) pageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/conversations/{id}/pages", a.jsonHandler(a.look(a.listPages)))
	mux.HandleFunc("POST /api/conversations/{id}/pages", a.jsonHandler(a.look(a.openPage)))
	mux.HandleFunc("POST /api/conversations/{id}/pages/{page}", a.jsonHandler(a.look(a.turnPage)))
	mux.HandleFunc("DELETE /api/conversations/{id}/pages/{page}", a.jsonHandler(a.look(func(r *http.Request) (any, error) {
		p, err := a.conversations.Browser.Page(r.PathValue("id"), r.PathValue("page"))
		if err == nil {
			p.Close()
		}
		return okResult(nil) // One that is gone is as closed as it can be.
	})))
	mux.HandleFunc("GET /api/conversations/{id}/pages/{page}/errors", a.jsonHandler(a.look(func(r *http.Request) (any, error) {
		p, err := a.conversations.Browser.Page(r.PathValue("id"), r.PathValue("page"))
		if err != nil {
			return nil, &apiError{http.StatusNotFound, err}
		}
		faults, _ := p.Faults()
		return append([]browser.Fault{}, faults...), nil
	})))
	mux.HandleFunc("GET /api/conversations/{id}/pages/{page}/ws", a.pageSocket)
}

// pageView is what a screen shows of a page beside its picture.
type pageView struct {
	browser.State
	// Failed is why the address could not be shown.
	Failed string    `json:"failed,omitempty"`
	Places []string  `json:"places,omitempty"` // the person can allow them, and the address will be shown
	Note   *pageNote `json:"note,omitempty"`
}

// pageNote is what a page was kept from, with what the person can do about it.
type pageNote struct {
	Text    string   `json:"text"`
	Address string   `json:"address,omitempty"` // to open elsewhere
	Places  []string `json:"places,omitempty"`  // to allow
}

func (a *consoleAPI) pageView(s browser.State) pageView {
	v := pageView{State: s}
	places := func(err error) []string {
		if e, ok := errors.AsType[browser.PlaceError](err); ok {
			return e.Places()
		}
		return nil
	}
	if s.Failed != nil {
		v.Failed, v.Places = a.language().Error(s.Failed), places(s.Failed)
	}
	if n := s.Note; n != nil {
		v.Note = &pageNote{a.language().Error(n.Why), n.Address, places(n.Why)}
	}
	return v
}

func (a *consoleAPI) listPages(r *http.Request) (any, error) {
	run, states := a.conversations.Browser.Pages(r.PathValue("id"))
	pages := []pageView{}
	for _, s := range states {
		pages = append(pages, a.pageView(s))
	}
	return map[string]any{"run": run, "pages": pages, "none": browser.Find() == ""}, nil
}

func (a *consoleAPI) openPage(r *http.Request) (any, error) {
	var b struct {
		Address string
		Again   bool // one that shows it already will do
	}
	if err := decode(r, &b, 64<<10); err != nil {
		return nil, err
	}
	if _, pages := a.conversations.Browser.Pages(r.PathValue("id")); b.Again {
		if u, err := browser.Address(b.Address); err == nil {
			for _, s := range pages {
				if strings.TrimSuffix(s.Address, "/") == strings.TrimSuffix(u.String(), "/") {
					return a.pageView(s), nil
				}
			}
		}
	}
	return a.showPage(r, nil, b.Address)
}

// showPage shows an address in a page, or in a new one if that is of the other kind.
func (a *consoleAPI) showPage(r *http.Request, p *browser.Page, address string) (any, error) {
	u, err := browser.Address(address)
	if err != nil {
		return nil, clientError(err)
	}
	id := r.PathValue("id")
	if browser.Local(u.Hostname()) {
		a.conversations.Browser.Let(id, browser.Place(u.Hostname(), browser.Port(u)))
	}
	if p != nil {
		if err = p.Go(u.String()); !errors.Is(err, browser.ErrKind) {
			return a.pageView(p.State()), clientError(err)
		}
	}
	if p, err = a.conversations.Browser.Open(r.Context(), id, u.String()); err != nil {
		return nil, clientError(err)
	}
	return a.pageView(p.State()), nil
}

// pageTurn is what the person pressed beside a page.
type pageTurn struct {
	Do      string
	Address string   // go
	Places  []string // allow
	Width   int      // size
	Yes     bool     // answer
	Words   string   // answer
}

// turnPage does what the person may press also while the model uses the page.
func (a *consoleAPI) turnPage(r *http.Request) (any, error) {
	var b pageTurn
	if err := decode(r, &b, 64<<10); err != nil {
		return nil, err
	}
	p, err := a.conversations.Browser.Page(r.PathValue("id"), r.PathValue("page"))
	if err != nil {
		return nil, &apiError{http.StatusNotFound, err}
	}
	switch b.Do {
	case "take":
		a.conversations.Browser.Take(r.PathValue("id"))
		return a.pageView(p.State()), nil
	case "give":
		err := a.conversations.GiveBrowser(r.PathValue("id"), p)
		return a.pageView(p.State()), err
	case "noted":
		p.Forget()
		return a.pageView(p.State()), nil
	case "allow":
		for _, place := range b.Places {
			a.conversations.Browser.Let(r.PathValue("id"), place)
		}
		p.Reload()
		return a.pageView(p.State()), nil
	}
	return a.leadPage(r, p, b)
}

// leadPage does what only the one does who has the page.
func (a *consoleAPI) leadPage(r *http.Request, p *browser.Page, b pageTurn) (any, error) {
	if p.State().By == browser.Model {
		return nil, &apiError{http.StatusConflict, browser.ErrBusy}
	}
	p.Begun()
	switch b.Do {
	case "go":
		return a.showPage(r, p, b.Address)
	case "back":
		p.Step(-1)
	case "forward":
		p.Step(1)
	case "reload":
		p.Reload()
	case "stop":
		p.Stop()
	case "size":
		p.Resize(b.Width)
	case "answer":
		p.Answer(b.Yes, b.Words)
	default:
		return nil, &apiError{http.StatusBadRequest, lang.Errorf("알 수 없는 동작")}
	}
	return a.pageView(p.State()), nil
}

// pageSocket shows a page on a screen: its state as JSON, each picture as the width and the height of the page in two bytes each
// and a JPEG. The screen sends what the person does there. It tells of each picture that it drew, or it gets no other.
func (a *consoleAPI) pageSocket(w http.ResponseWriter, r *http.Request) {
	// A WebSocket opens with GET, which the console's own origin check lets through without an Origin.
	if origin := r.Header.Values("Origin"); len(origin) != 1 || origin[0] != consoleOrigin(r) {
		a.respond(w, nil, &apiError{403, lang.Errorf("허용되지 않은 요청 출처")})
		return
	}
	var p *browser.Page
	_, err := a.look(func(r *http.Request) (_ any, err error) {
		p, err = a.conversations.Browser.Page(r.PathValue("id"), r.PathValue("page"))
		return nil, err
	})(r)
	c, accept := websocket.Accept(w, r, nil)
	if accept != nil {
		return // Accept answered the request
	}
	defer c.CloseNow()
	if err != nil {
		if errors.Is(err, browser.ErrGone) {
			err = browser.ErrOff // Whoever still shows it did not close it.
		}
		endScreen(r.Context(), c, a.language().Error(err))
		return
	}
	c.SetReadLimit(1 << 20)
	view := p.Watch()
	defer view.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var did struct {
				browser.Input
				Box browser.Box `json:"box"`
			}
			if json.Unmarshal(data, &did) != nil {
				return
			}
			switch did.Do {
			case "fit":
				view.Fit(did.Box)
			case "drawn":
				view.Drawn()
			default:
				view.Input(did.Input)
			}
		}
	}()
	tell := func(what any) error {
		data, _ := json.Marshal(what)
		return c.Write(ctx, websocket.MessageText, data)
	}
	for err := tell(map[string]any{"page": a.pageView(p.State())}); err == nil; {
		select {
		case <-ctx.Done():
			return
		case <-p.Done():
			endScreen(ctx, c, a.language().Error(p.Ended()))
			return
		case <-view.Changed:
			err = tell(map[string]any{"page": a.pageView(p.State())})
		case said := <-view.Said:
			if said.Wrong != nil {
				err = tell(map[string]string{"wrong": a.language().Error(said.Wrong)})
			} else {
				err = tell(said)
			}
		case f := <-view.Frames:
			head := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, uint16(f.Width)), uint16(f.Height))
			err = c.Write(ctx, websocket.MessageBinary, append(head, f.JPEG...))
		}
	}
}

// ownPort tells whether a port of this computer is the console's.
func (a *consoleAPI) ownPort(port int) bool {
	_, own, _ := net.SplitHostPort(a.addr)
	return own == strconv.Itoa(port)
}
