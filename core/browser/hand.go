package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

// Model and Person are who a page is with. While the model uses it nothing that a person does gets there, and the other way round.
const (
	Model  = "model"
	Person = "person"
)

var (
	// ErrTaken is that a person took the browser over from the model.
	ErrTaken = lang.Errorf("사람이 넘겨받았다. 그렇다고 답에 적고 턴을 끝낸다. 사람이 돌려주면 알린다")
	// ErrBusy is that the model uses the page.
	ErrBusy = lang.Errorf("모델이 쓰는 중입니다")
	// ErrMoved is that the page is not what the model saw any more.
	ErrMoved = lang.Errorf("페이지가 바뀌었다. look으로 다시 본다")
	errAsks  = lang.Errorf("페이지가 묻는 것에 사람이 아직 답하지 않았다")
	errStuck = lang.Errorf("페이지가 30초 동안 나아가지 않았다")
)

// hand is what a page has of the model that uses it.
type hand struct {
	sites  map[string]bool // outside this computer, where the model was let be
	typed  bool            // a person wrote something here
	opener *Page
	sight  []Thing // what the model saw last
	loader string  // tells the document that shows from the ones before it
	status int     // what the server answered with
	halted bool    // the page was kept from the address that it asked for last
	since  since
	beat   chan struct{} // gets a value when something happens at the page
	faults []Fault
	before int               // so many of the faults are of the document that a new one is asked for in place of
	calls  map[string]string // requests under way of a page of this computer, for faults
}

// since is what happened at a page after the model began to do something.
type since struct {
	elsewhere string
	asked     []Question
	opened    *Page
	kept      error
}

// Deed is something that the model does with the browser, for a person to see.
type Deed struct {
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
}

// Done is what came of something that the model did.
type Done struct {
	// Page is where the model is now. One that the page before opened comes in front of it.
	Page *Page
	// Elsewhere is an address at another site, to which nobody let the model go.
	Elsewhere string
	// Asked are questions of the page. No was the answer.
	Asked []Question
	// Kept is what else the page was kept from.
	Kept error
	// Closed tells that the page closed itself.
	Closed bool
}

// Fault is something that went wrong at a page of this computer.
type Fault struct {
	What  string `json:"what"`
	Where string `json:"where,omitempty"`
	Times int    `json:"times"`
}

// most faults that a page keeps. One can make them without end.
const mostFaults = 50

// Site names the site of an address outside this computer, whose pages share their logins. It is empty for others.
func Site(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || Local(u.Hostname()) {
		return ""
	}
	return permission.Site(u.Hostname())
}

// At gives the page that the model is at: where it did something last, or else one that a person looks at. It is nil if none is open.
func (b *Browser) At(conversation string) *Page {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.rooms[conversation]
	if r == nil || len(r.pages) == 0 {
		return nil
	}
	if slices.Contains(r.pages, r.at) {
		return r.at
	}
	for _, p := range slices.Backward(r.pages) {
		p.mu.Lock()
		shown := len(p.views) > 0
		p.mu.Unlock()
		if shown {
			return p
		}
	}
	return r.pages[len(r.pages)-1]
}

// Allowed tells whether a person let the pages of a conversation reach a Place.
func (b *Browser) Allowed(conversation, place string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rooms[conversation] != nil && b.rooms[conversation].places[place]
}

// Withdraw takes back what the model was let do at the pages of a conversation, and a Place that they reached. What they have
// open ends, for nobody can tell what of it went by that.
func (b *Browser) Withdraw(conversation, place string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.rooms[conversation]
	if r == nil {
		return
	}
	delete(r.places, place)
	for _, s := range r.parts {
		s.cut()
	}
	for _, p := range r.pages {
		p.mu.Lock()
		p.sites = map[string]bool{}
		p.mu.Unlock()
	}
}

// Rest tells that the turn of the model ended.
func (b *Browser) Rest(conversation string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if r := b.rooms[conversation]; r != nil {
		for _, p := range r.pages {
			p.from(Model, "")
		}
	}
}

// from has a page that is with one be with another.
func (p *Page) from(who, to string) {
	p.change(func() {
		if p.state.By == who {
			p.state.By, p.state.Wants = to, false
		}
	})
}

// Use begins something that the model does. The context ends with ErrTaken when a person takes the browser over, or at once if
// one has it.
func (b *Browser) Use(ctx context.Context, conversation string, what Deed) (context.Context, context.CancelFunc) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.room(conversation)
	ctx, cancel := context.WithCancelCause(ctx)
	r.stop, r.doing = cancel, what
	if r.taken() {
		cancel(ErrTaken)
	} else if r.at != nil {
		r.at.change(func() {
			if r.at.state.By == Model {
				r.at.state.Did = what
			}
		})
	}
	return ctx, func() { cancel(nil) }
}

// Taken tells whether a person has the browser of a conversation, and the model waits for it.
func (b *Browser) Taken(conversation string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.rooms[conversation]
	return r != nil && r.taken()
}

func (r *room) taken() bool {
	return slices.ContainsFunc(r.pages, func(p *Page) bool { return p.State().By == Person })
}

// Take gives a person what the model uses. If it uses nothing any more they have it already.
func (b *Browser) Take(conversation string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.room(conversation)
	for _, p := range r.pages {
		if p.State().By == Model {
			p.hold()
		}
	}
	if r.taken() && r.stop != nil {
		r.stop(ErrTaken)
	}
}

// hold gives a page to a person, with those that led to it, where they may end up.
func (p *Page) hold() {
	for ; p != nil; p = p.opener {
		p.change(func() { p.state.By = Person })
	}
}

// Want has the person do something at a page that the model cannot.
func (b *Browser) Want(p *Page) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p.hold()
	p.change(func() { p.state.Wants = true })
}

// Begun tells that a person does something at the page.
func (p *Page) Begun() { p.change(func() { p.state.Wants = false }) }

// Give has the model go on at a page of those that a person took. It tells whether they had any.
func (b *Browser) Give(p *Page) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.room(p.conversation)
	if !r.taken() {
		return false
	}
	r.at = p
	for _, o := range r.pages {
		o.from(Person, "")
	}
	return true
}

// Show has the model open an address, which the caller let it. It takes a page that is open if that is of the same kind and no
// person wrote anything there.
func (b *Browser) Show(ctx context.Context, conversation, address string) (Done, error) {
	u, err := Address(address)
	if err != nil {
		return Done{}, err
	}
	local := Local(u.Hostname())
	if local {
		b.mu.Lock()
		places, place := b.room(conversation).places, Place(u.Hostname(), Port(u))
		places[place] = places[place] // No person let it by that.
		b.mu.Unlock()
	}
	p := b.At(conversation)
	if p == nil || !p.fits(local) {
		b.mu.Lock()
		pages := slices.Clone(b.room(conversation).pages)
		b.mu.Unlock()
		p = nil
		for _, o := range pages {
			if o.fits(local) {
				p = o
			}
		}
	}
	if p == nil {
		if p, err = b.blank(ctx, conversation, local); err != nil {
			return Done{}, err
		}
		p.change(func() { p.state.From = Model })
	}
	p.Trust(address)
	return p.act(ctx, func() error {
		to, err := p.aim(address)
		if err != nil {
			return err
		}
		// Only the answer tells that the page is there, or why not. That it stopped loading is heard of one that crashed too.
		if err = p.call(ctx, "Page.navigate", to, nil); errors.Is(err, errSilent) {
			return errStuck
		}
		return err
	})
}

func (p *Page) fits(local bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Local == local && !p.typed && p.state.Asks == nil
}

// Trust lets the model be at the site of an address while the page is open.
func (p *Page) Trust(address string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if site := Site(address); site != "" {
		p.sites[site] = true
	}
}

// Trusted tells whether the model was let be where the page is now.
func (p *Page) Trusted() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	site := Site(p.state.Address)
	return site == "" || p.sites[site]
}

// LoggedIn tells whether a person may have logged in where the page is now: they wrote something there, or on the way to it.
func (p *Page) LoggedIn() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	site := Site(p.state.Address)
	_, typed := p.space.typed.Load(site)
	return typed
}

// wrote notes that a person wrote something at the page. A login there also lets them in at the site that they came from, and at
// the page that opened this one for it. The caller does not hold p.mu.
func (p *Page) wrote() {
	for ; p != nil; p = p.opener {
		p.mu.Lock()
		p.typed = true
		p.mark()
		p.mu.Unlock()
	}
}

// mark notes the site of the page as one where a person may have logged in, if they wrote something. That may have been in a
// stranger, and nobody can tell in which.
func (p *Page) mark() {
	if !p.typed {
		return
	}
	p.space.logged(p.state.Address)
	for _, address := range p.space.frames.Range {
		p.space.logged(address.(string))
	}
}

// act has the model do something at the page and waits until the page is done with it.
func (p *Page) act(ctx context.Context, do func() error) (Done, error) {
	if err := p.begin(ctx); err != nil {
		return Done{Page: p}, err
	}
	err := do()
	if err == nil {
		err = p.settle(ctx)
	}
	p.mu.Lock()
	s := p.since
	p.mu.Unlock()
	done := Done{Page: p, Elsewhere: s.elsewhere, Asked: s.asked, Kept: s.kept}
	select {
	case <-p.done:
		if done.Closed = true; errors.Is(err, ErrGone) {
			err = nil
		}
	default:
	}
	if o := s.opened; o != nil && err == nil {
		err = o.settle(ctx)
		o.mu.Lock()
		elsewhere, empty := o.since.elsewhere, o.loader == ""
		o.mu.Unlock()
		if done.Elsewhere = elsewhere; elsewhere != "" && empty {
			o.Close()
		} else {
			done.Page = o
		}
	}
	return done, err
}

// begin has the page be with the model, unless a person came before it.
func (p *Page) begin(ctx context.Context) (err error) {
	p.on.mu.Lock()
	defer p.on.mu.Unlock()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	r := p.on.room(p.conversation)
	r.at = p
	p.change(func() {
		if p.state.Asks != nil {
			err = errAsks
			return
		}
		p.state.By, p.state.Did, p.since = Model, r.doing, since{}
	})
	return err
}

// settle waits for what an act set off. That begins at once, or nobody can tell that it belongs to it.
func (p *Page) settle(ctx context.Context) error {
	select {
	case <-time.After(300 * time.Millisecond):
	case <-p.done:
		return nil // It closed itself.
	case <-ctx.Done():
		return ctx.Err()
	}
	for {
		p.mu.Lock()
		busy := p.state.Loading
		p.mu.Unlock()
		if !busy {
			return nil
		}
		select {
		case <-p.beat:
		case <-time.After(stall):
			return errStuck
		case <-p.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// strays tells whether a page that the model uses is on its way to a site where nobody let it be.
func (p *Page) strays(address string) bool {
	site := Site(address)
	return p.state.By == Model && site != "" && !p.sites[site]
}

// answered gives what the page asks while the model uses it an answer, for nobody else would.
func (p *Page) answered(q Question) bool {
	if p.state.By != Model {
		return false
	}
	// What only the model wrote may go.
	yes := q.Kind == "alert" || q.Kind == "beforeunload" && !p.typed
	p.send("Page.handleJavaScriptDialog", map[string]any{"accept": yes})
	if q.Kind != "beforeunload" || !yes {
		p.since.asked = append(p.since.asked, q)
	}
	return true
}

// Status is what the server of the page answered with.
func (p *Page) Status() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// Faults gives what went wrong since the page came from its server, and whether it is one of this computer.
func (p *Page) Faults() ([]Fault, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.faults), Site(p.state.Address) == ""
}

// fault keeps one more. Those of others than pages of this computer are nobody's here.
func (p *Page) fault(what, where string) {
	if Site(p.state.Address) != "" {
		return
	}
	if i := slices.IndexFunc(p.faults[p.before:], func(f Fault) bool { return f.What == what && f.Where == where }); i >= 0 {
		p.faults[p.before+i].Times++
		return
	}
	p.faults = append(p.faults, Fault{what, where, 1})
	if len(p.faults) > mostFaults {
		p.faults, p.before = p.faults[1:], max(0, p.before-1)
	}
}

// source is where a script did something.
type source struct {
	URL   string `json:"url"`
	Line  int    `json:"lineNumber"`
	Stack struct {
		Calls []struct {
			URL  string `json:"url"`
			Line int    `json:"lineNumber"`
		} `json:"callFrames"`
	} `json:"stackTrace"`
}

func (s source) String() string {
	if len(s.Stack.Calls) > 0 {
		s.URL, s.Line = s.Stack.Calls[0].URL, s.Stack.Calls[0].Line
	}
	if s.URL == "" {
		return ""
	}
	if u, err := url.Parse(s.URL); err == nil && u.Path != "" {
		s.URL = u.Path
	}
	return s.URL + ":" + strconv.Itoa(s.Line+1)
}

// remote is a value of a script.
type remote struct {
	ID    string          `json:"objectId"`
	Value json.RawMessage `json:"value"`
	Text  string          `json:"description"`
}

func (r remote) String() string {
	var text string
	if json.Unmarshal(r.Value, &text) == nil {
		return text
	}
	if r.Text != "" {
		return r.Text
	}
	return string(r.Value)
}
