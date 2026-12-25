package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	ErrAddress = lang.Errorf("http나 https로 시작하는 주소만 열 수 있습니다")
	// ErrKind is that an address is of the other kind than the page: one of this computer, or one that is not.
	ErrKind = lang.Errorf("이 주소는 다른 탭에서 엽니다")
	ErrGone = lang.Errorf("닫힌 페이지입니다")
)

// Page is one that a conversation has open.
type Page struct {
	ID    string
	Local bool // of this computer, where it opened. It may go elsewhere, as to a login.

	run             *run
	space           *space
	target, session string
	done            chan struct{} // closed when it is gone

	mu       sync.Mutex
	state    State
	history  history
	document string // the request that the page itself comes from
	why      string // what the browser says of why that failed
	ended    error
}

// State is what a page shows beside itself.
type State struct {
	ID      string `json:"id"`
	Local   bool   `json:"local"`
	Address string `json:"address"`
	Title   string `json:"title"`
	Loading bool   `json:"loading,omitempty"`
	Back    bool   `json:"back,omitempty"`
	Forward bool   `json:"forward,omitempty"`
	// Failed is why the address could not be shown.
	Failed error `json:"-"`
}

type history struct {
	Current int `json:"currentIndex"`
	Entries []struct {
		ID    int    `json:"id"`
		URL   string `json:"url"`
		Title string `json:"title"`
	} `json:"entries"`
}

// Address reads what somebody wants to open. The browser takes commands to open files of this computer too, so nothing
// else goes to it.
func Address(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, ErrAddress
	}
	return u, nil
}

// Open shows an address in a new page of a conversation. How that goes the state of the page tells.
func (b *Browser) Open(ctx context.Context, conversation, address string) (*Page, error) {
	u, err := Address(address)
	if err != nil {
		return nil, err
	}
	r, err := b.on(ctx)
	if err != nil {
		return nil, err
	}
	s, err := b.space(ctx, r, conversation, Local(u.Hostname()))
	if err != nil {
		return nil, err
	}
	var made struct {
		Target string `json:"targetId"`
	}
	// In a window of its own each is drawn, whichever was opened last.
	if err := r.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": s.context, "newWindow": true}, &made); err != nil {
		return nil, err
	}
	for {
		p, next := r.byTarget(made.Target)
		if p != nil {
			return p, p.Go(ctx, address)
		}
		select {
		case <-next:
		case <-r.ended:
			return nil, ErrOff
		case <-ctx.Done():
			r.send("", "Target.closeTarget", map[string]any{"targetId": made.Target})
			return nil, ctx.Err()
		}
	}
}

// byTarget finds a page, and gives what closes when another one is there.
func (r *run) byTarget(id string) (*Page, chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pages {
		if p.target == id {
			return p, nil
		}
	}
	return nil, r.arrived
}

// adopt looks after a page from before it asks for anything. This package opened it, or another page did.
func (b *Browser) adopt(r *run, session, target, context string) {
	p := &Page{ID: strings.ToLower(rand.Text()), run: r, target: target, session: session, done: make(chan struct{})}
	b.mu.Lock()
	for _, room := range b.rooms {
		for _, s := range room.parts {
			if s.context == context {
				p.space, p.Local = s, s.local
				room.pages = append(room.pages, p)
			}
		}
	}
	b.mu.Unlock()
	if p.space == nil {
		r.send("", "Target.closeTarget", map[string]any{"targetId": target})
		return
	}
	p.state = State{ID: p.ID, Local: p.Local}
	p.send("Page.enable", nil)
	p.send("Network.enable", map[string]any{"maxTotalBufferSize": 0, "maxResourceBufferSize": 0, "maxPostDataSize": 0})
	p.send("Page.setInterceptFileChooserDialog", map[string]any{"enabled": true})
	// The first request of a space is one of these. The relay asks it for the password, which the browser keeps for all others.
	p.send("Fetch.enable", map[string]any{"handleAuthRequests": true, "patterns": []map[string]any{{"resourceType": "Document"}}})
	p.send("Runtime.runIfWaitingForDebugger", nil)
	r.mu.Lock()
	r.pages[session] = p
	close(r.arrived)
	r.arrived = make(chan struct{})
	r.mu.Unlock()
}

// Page finds one that a conversation has open.
func (b *Browser) Page(conversation, id string) (*Page, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if r := b.rooms[conversation]; r != nil {
		if i := slices.IndexFunc(r.pages, func(p *Page) bool { return p.ID == id }); i >= 0 {
			return r.pages[i], nil
		}
	}
	return nil, ErrGone
}

func (p *Page) send(method string, params any) { p.run.send(p.session, method, params) }

func (p *Page) call(ctx context.Context, method string, params, result any) error {
	p.run.mu.Lock()
	p.run.used = time.Now()
	p.run.mu.Unlock()
	return p.run.call(ctx, p.session, method, params, result)
}

func (p *Page) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Go shows another address in the page.
func (p *Page) Go(ctx context.Context, address string) error {
	u, err := Address(address)
	if err != nil {
		return err
	}
	if Local(u.Hostname()) != p.Local {
		return ErrKind
	}
	p.mu.Lock()
	p.state.Address, p.state.Loading, p.state.Failed = u.String(), true, nil
	p.mu.Unlock()
	// The answer comes with the first of the page, which may take its time.
	p.send("Page.navigate", map[string]any{"url": u.String()})
	return nil
}

// Close closes the page.
func (p *Page) Close() { p.run.send("", "Target.closeTarget", map[string]any{"targetId": p.target}) }

// end tells all who watch the page that it is gone.
func (p *Page) end(why error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended == nil {
		p.ended = why
		close(p.done)
	}
}

// told takes the events of the browser. Those of a page go to it.
func (b *Browser) told(r *run, session, method string, params json.RawMessage) {
	r.mu.Lock()
	p := r.pages[session]
	r.mu.Unlock()
	if p != nil {
		if act := pageEvents[method]; act != nil {
			act(p, params)
		}
		return
	}
	switch method {
	case "Target.attachedToTarget":
		var a struct {
			Session string `json:"sessionId"`
			Target  struct {
				ID      string `json:"targetId"`
				Context string `json:"browserContextId"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(params, &a) == nil {
			b.adopt(r, a.Session, a.Target.ID, a.Target.Context)
		}
	case "Target.targetDestroyed":
		var gone struct {
			Target string `json:"targetId"`
		}
		if json.Unmarshal(params, &gone) == nil {
			if p, _ := r.byTarget(gone.Target); p != nil {
				b.gone(r, p)
			}
		}
	}
}

// gone forgets a page that closed. The browser goes with the last one.
func (b *Browser) gone(r *run, p *Page) {
	r.mu.Lock()
	delete(r.pages, p.session)
	last := len(r.pages) == 0
	r.mu.Unlock()
	b.mu.Lock()
	for _, room := range b.rooms {
		room.pages = slices.DeleteFunc(room.pages, func(o *Page) bool { return o == p })
	}
	b.mu.Unlock()
	p.end(ErrGone)
	if last {
		r.stop()
	}
}

// pageEvents are what the browser tells of a page. None of them waits for the browser.
var pageEvents = map[string]func(*Page, json.RawMessage){
	"Fetch.requestPaused": event(func(p *Page, e struct {
		Request string `json:"requestId"`
	}) {
		p.send("Fetch.continueRequest", map[string]any{"requestId": e.Request})
	}),
	"Fetch.authRequired": event(func(p *Page, e struct {
		Request   string `json:"requestId"`
		Challenge struct {
			Source string `json:"source"`
		} `json:"authChallenge"`
	}) {
		answer := map[string]any{"response": "CancelAuth"}
		if e.Challenge.Source == "Proxy" {
			answer = map[string]any{"response": "ProvideCredentials", "username": "theora", "password": p.space.password}
		}
		p.send("Fetch.continueWithAuth", map[string]any{"requestId": e.Request, "authChallengeResponse": answer})
	}),
	"Network.requestWillBeSent": event(func(p *Page, e struct {
		Request string `json:"requestId"`
		Frame   string `json:"frameId"`
		Type    string `json:"type"`
	}) {
		if e.Type == "Document" && e.Frame == p.target {
			p.document, p.why = e.Request, ""
		}
	}),
	"Network.loadingFailed": event(func(p *Page, e struct {
		Request string `json:"requestId"`
		Why     string `json:"errorText"`
	}) {
		if e.Request == p.document {
			p.why = e.Why
		}
	}),
	"Page.frameStartedLoading": loading(true),
	"Page.frameStoppedLoading": loading(false),
	"Page.frameNavigated": event(func(p *Page, e struct {
		Frame struct {
			ID     string `json:"id"`
			URL    string `json:"url"`
			Failed string `json:"unreachableUrl"`
		} `json:"frame"`
	}) {
		if e.Frame.ID != p.target {
			return
		}
		p.state.Address, p.state.Failed = e.Frame.URL, nil
		if e.Frame.Failed != "" {
			p.state.Address, p.state.Failed = e.Frame.Failed, p.reason(e.Frame.Failed)
		}
		go p.moved()
	}),
	"Page.navigatedWithinDocument": event(func(p *Page, e struct {
		Frame string `json:"frameId"`
		URL   string `json:"url"`
	}) {
		if e.Frame == p.target {
			p.state.Address = e.URL
			go p.moved()
			time.AfterFunc(time.Second/2, p.moved) // A page names itself after it moved.
		}
	}),
	"Page.domContentEventFired": event(func(p *Page, _ struct{}) { go p.moved() }),
}

// event reads what the browser tells into e, and holds the lock of the page meanwhile.
func event[E any](act func(*Page, E)) func(*Page, json.RawMessage) {
	return func(p *Page, params json.RawMessage) {
		var e E
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		act(p, e)
	}
}

func loading(on bool) func(*Page, json.RawMessage) {
	return event(func(p *Page, e struct {
		Frame string `json:"frameId"`
	}) {
		if e.Frame == p.target {
			p.state.Loading = on
			go p.moved()
		}
	})
}

// reason tells why the page at an address could not be shown.
func (p *Page) reason(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return ErrAddress
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	if err := p.space.why(net.JoinHostPort(u.Hostname(), port)); err != nil {
		return err
	}
	if p.why == "" {
		return lang.Errorf("페이지를 읽지 못했습니다")
	}
	return lang.Errorf("페이지를 읽지 못했습니다: %w", errors.New(strings.TrimPrefix(p.why, "net::")))
}

// moved reads what the page is called and where it is among those that were shown.
func (p *Page) moved() {
	var h history
	if p.call(context.Background(), "Page.getNavigationHistory", nil, &h) != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if h.Current >= len(h.Entries) {
		return
	}
	p.history, p.state.Title = h, h.Entries[h.Current].Title
	p.state.Back = h.Current > 0 && h.Entries[h.Current-1].URL != "about:blank" // What it began with.
	p.state.Forward = h.Current < len(h.Entries)-1
}
