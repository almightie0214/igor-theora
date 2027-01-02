package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	ErrAddress = lang.Errorf("http나 https로 시작하는 주소만 열 수 있습니다")
	// ErrKind is that an address is of the other kind than the page: one of this computer, or one that is not.
	ErrKind     = lang.Errorf("이 주소는 다른 탭에서 엽니다")
	ErrGone     = lang.Errorf("닫힌 페이지입니다")
	errMany     = lang.Errorf("열린 페이지가 너무 많습니다. 하나를 닫고 여세요")
	errDead     = lang.Errorf("페이지가 멈춰 닫혔습니다")
	errDownload = lang.Errorf("파일 받기를 막았습니다")
	errChooser  = lang.Errorf("파일 고르기를 막았습니다")
)

// most is how many pages a conversation has open. A page can open others without end.
const most = 20

// Page is one that a conversation has open.
type Page struct {
	ID    string
	Local bool // of this computer, where it opened. It may go elsewhere, as to a login.

	run             *run
	space           *space
	target, session string
	on              *Browser
	conversation    string
	done            chan struct{} // closed when it is gone

	mu       sync.Mutex
	up       context.Context // ends with why no answer comes any more: the page crashed or is gone
	down     context.CancelCauseFunc
	state    State
	history  history
	document string // the request that the page itself comes from
	wanted   string // its address
	ended    error
	views    []*View // the first is the one that the page fits
	used     *View   // the one that a person used last
	size     string  // that it was given last
	still    bool    // a picture for the model is taken, and the size stays until then
	unsized  bool    // it was to get another size meanwhile
	frames   frames
	hand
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
	// From is the page that opened it, if one did, or Model.
	From string `json:"from,omitempty"`
	// By is who has the page: Model from what it does there until its turn ends, Person after one took it over, or nobody.
	By string `json:"by,omitempty"`
	// Did is what the model did last.
	Did Deed `json:"did,omitzero"`
	// Wants tells that the model waits for the person to do something here, and that they have not begun.
	Wants bool `json:"wants,omitempty"`
	// Faults is how many of them the page has.
	Faults int `json:"faults,omitempty"`
	// Width is one of the Widths.
	Width int `json:"width,omitempty"`
	// Asks is what the page waits for an answer to.
	Asks *Question `json:"asks,omitempty"`
	// Failed is why the address could not be shown.
	Failed error `json:"-"`
	// Note is the last thing that the page was kept from.
	Note *Note `json:"-"`
}

// Question is what a page asks in a window of its own, which stops it until somebody answers.
type Question struct {
	Kind string `json:"kind"` // alert, confirm, prompt or beforeunload
	Text string `json:"text"`
	// Answer is what a prompt begins with.
	Answer string `json:"answer,omitempty"`
	// Ours tells that what asks is of this computer. A frame of another site can ask too.
	Ours bool `json:"-"`
}

// Note is something that a page was kept from.
type Note struct {
	Why     error
	Address string // where the person can go instead, if anywhere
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

// Port gives the port that an address leads to.
func Port(u *url.URL) int {
	if n, err := strconv.Atoi(u.Port()); err == nil {
		return n
	}
	return map[string]int{"http": 80, "https": 443}[u.Scheme]
}

// Open shows an address in a new page of a conversation. How that goes the state of the page tells.
func (b *Browser) Open(ctx context.Context, conversation, address string) (*Page, error) {
	u, err := Address(address)
	if err != nil {
		return nil, err
	}
	p, err := b.blank(ctx, conversation, Local(u.Hostname()))
	if err != nil {
		return nil, err
	}
	return p, p.Go(address)
}

// blank makes a page without an address.
func (b *Browser) blank(ctx context.Context, conversation string, local bool) (*Page, error) {
	b.mu.Lock()
	b.opening++
	b.mu.Unlock()
	r, err := b.on(ctx)
	defer func() {
		b.mu.Lock()
		b.opening--
		b.mu.Unlock()
		if r != nil {
			b.spare(r)
		}
	}()
	if err != nil {
		return nil, err
	}
	s, err := b.space(ctx, r, conversation, local)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	full := len(b.room(conversation).pages) >= most
	b.mu.Unlock()
	if full {
		return nil, errMany
	}
	s.opening.Add(1)
	defer s.opening.Add(-1)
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
			// Sent somewhere before its first document runs, it would crash or never answer again. This is answered once that does.
			if err := p.call(ctx, "Runtime.runIfWaitingForDebugger", nil, nil); err != nil {
				p.Close()
				return nil, err
			}
			r.load()
			return p, nil
		}
		select {
		case <-next:
		case <-r.ended:
			return nil, r.over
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
func (b *Browser) adopt(r *run, session, target, opener, context string) {
	p := &Page{ID: strings.ToLower(rand.Text()), run: r, target: target, session: session, on: b, done: make(chan struct{}), hand: hand{sites: map[string]bool{}, beat: make(chan struct{}, 1), calls: map[string]string{}}}
	p.rise()
	by, _ := r.byTarget(opener)
	b.mu.Lock()
	for id, room := range b.rooms {
		for _, s := range room.parts {
			if s.context != context || len(room.pages) >= most {
				continue
			}
			// A page can keep to itself that it opened this one.
			if i := slices.IndexFunc(room.pages, func(o *Page) bool { return o.space == s }); by == nil && i >= 0 && s.opening.Load() == 0 {
				by = room.pages[i]
			}
			p.conversation, p.space, p.Local = id, s, s.local
			p.state = State{ID: p.ID, Local: p.Local}
			if by != nil {
				by.mu.Lock()
				p.state.From, p.state.By, p.state.Did, p.opener, p.sites, p.typed = by.ID, by.state.By, by.state.Did, by, maps.Clone(by.sites), by.typed
				if p.state.By == Model {
					by.since.opened, room.at = p, p
				}
				by.mu.Unlock()
			}
			room.pages = append(room.pages, p)
		}
	}
	b.mu.Unlock()
	if p.space == nil {
		r.send("", "Target.closeTarget", map[string]any{"targetId": target})
		return
	}
	p.send("Page.enable", nil)
	p.send("Inspector.enable", nil)
	p.send("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
	p.send("Runtime.enable", nil)
	p.send("Runtime.addBinding", map[string]any{"name": "theora", "executionContextName": "theora"})
	p.send("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": watch, "worldName": "theora"})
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
	go b.Changed(p.conversation)
}

// Pages gives what a conversation has open, and what tells the browser from the one before it.
func (b *Browser) Pages(conversation string) (run string, pages []State) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run != nil {
		run = b.run.id
	}
	if r := b.rooms[conversation]; r != nil {
		for _, p := range r.pages {
			pages = append(pages, p.State())
		}
	}
	return run, pages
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

// call has the browser do something with the page and reads into result what it answers. It does not answer for a page that
// crashed or closed meanwhile.
func (p *Page) call(ctx context.Context, method string, params, result any) error {
	p.run.mu.Lock()
	p.run.used = time.Now()
	p.run.mu.Unlock()
	p.mu.Lock()
	up := p.up
	p.mu.Unlock()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(up, func() { cancel(context.Cause(up)) })()
	return p.run.call(ctx, p.session, method, params, result)
}

// rise notes that the browser answers for the page, again if it crashed before. The caller holds p.mu, or nobody else has the page.
func (p *Page) rise() {
	if p.ended == nil && (p.up == nil || p.up.Err() != nil) {
		p.up, p.down = context.WithCancelCause(context.Background())
	}
}

func (p *Page) State() State {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Go shows another address in the page. The answer of the browser comes with the first of it, which may take its time.
func (p *Page) Go(address string) error {
	to, err := p.aim(address)
	if err == nil {
		p.send("Page.navigate", to)
	}
	return err
}

// aim has the page be on its way to an address, and gives what the browser is to be told for that.
func (p *Page) aim(address string) (map[string]any, error) {
	u, err := Address(address)
	if err != nil {
		return nil, err
	}
	if Local(u.Hostname()) != p.Local {
		return nil, ErrKind
	}
	p.change(func() {
		p.rise()
		p.state.Address, p.state.Loading, p.state.Failed, p.state.Note = u.String(), true, nil, nil
	})
	return map[string]any{"url": u.String()}, nil
}

// Step goes back or forward among the addresses that the page showed.
func (p *Page) Step(by int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if at := p.history.Current + by; at >= 0 && at < len(p.history.Entries) {
		p.send("Page.navigateToHistoryEntry", map[string]any{"entryId": p.history.Entries[at].ID})
	}
}

// Reload shows the page anew.
func (p *Page) Reload() {
	p.change(func() { p.state.Loading, p.state.Note = true, nil })
	p.send("Page.reload", nil)
}

// Stop keeps what the page has got so far.
func (p *Page) Stop() { p.send("Page.stopLoading", nil) }

// Answer lets the page go on after its question.
func (p *Page) Answer(yes bool, words string) {
	if words != "" {
		p.wrote()
	}
	p.send("Page.handleJavaScriptDialog", map[string]any{"accept": yes, "promptText": words})
}

// Forget takes back the note of the page.
func (p *Page) Forget() { p.change(func() { p.state.Note = nil }) }

// change does something to the state of the page, and tells of it.
func (p *Page) change(act func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	was := p.state
	act()
	now := p.state
	if now == was {
		return
	}
	for _, v := range p.views {
		select {
		case v.Changed <- struct{}{}:
		default:
		}
	}
	if now.Address != was.Address || now.Title != was.Title || now.Failed != was.Failed || now.Wants != was.Wants {
		go p.on.Changed(p.conversation)
	}
}

// Done is closed when the page is gone, and Ended then says why.
func (p *Page) Done() <-chan struct{} { return p.done }

func (p *Page) Ended() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended
}

// Close closes the page.
func (p *Page) Close() { p.run.send("", "Target.closeTarget", map[string]any{"targetId": p.target}) }

// end tells all who watch the page that it is gone.
func (p *Page) end(why error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended == nil {
		p.ended = why
		p.down(why)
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
		select {
		case p.beat <- struct{}{}:
		default:
		}
		return
	}
	switch method {
	case "Target.targetCreated", "Target.targetInfoChanged":
		var is struct {
			Target struct {
				ID      string `json:"targetId"`
				Type    string `json:"type"`
				URL     string `json:"url"`
				Context string `json:"browserContextId"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(params, &is) == nil && is.Target.Type == "iframe" {
			b.framed(is.Target.ID, is.Target.Context, is.Target.URL)
		}
	case "Target.attachedToTarget":
		var a struct {
			Session string `json:"sessionId"`
			Target  struct {
				ID      string `json:"targetId"`
				Opener  string `json:"openerId"`
				Context string `json:"browserContextId"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(params, &a) == nil {
			b.adopt(r, a.Session, a.Target.ID, a.Target.Opener, a.Target.Context)
		}
	case "Target.targetDestroyed":
		var gone struct {
			Target string `json:"targetId"`
		}
		if json.Unmarshal(params, &gone) == nil {
			if p, _ := r.byTarget(gone.Target); p != nil {
				b.gone(r, p)
			} else {
				b.unframed(gone.Target)
			}
		}
	}
}

// gone forgets a page that closed. The browser goes with the last one.
func (b *Browser) gone(r *run, p *Page) {
	r.mu.Lock()
	delete(r.pages, p.session)
	r.mu.Unlock()
	b.mu.Lock()
	for _, room := range b.rooms {
		room.pages = slices.DeleteFunc(room.pages, func(o *Page) bool { return o == p })
		if room.at == p {
			room.at = p.opener
		}
	}
	b.mu.Unlock()
	p.end(ErrGone)
	go b.Changed(p.conversation)
	b.spare(r)
}

// moved reads what the page is called, its address and where it is among those that were shown.
func (p *Page) moved() {
	var h history
	if p.call(context.Background(), "Page.getNavigationHistory", nil, &h) != nil {
		return
	}
	p.change(func() {
		if h.Current >= len(h.Entries) {
			return
		}
		at := h.Entries[h.Current]
		p.history, p.state.Title = h, at.Title
		if !p.state.Loading && at.URL != "about:blank" {
			p.state.Address = at.URL // The one that it was sent to may never have come.
		}
		p.state.Back = h.Current > 0 && h.Entries[h.Current-1].URL != "about:blank" // What it began with.
		p.state.Forward = h.Current < len(h.Entries)-1
	})
}
