// Package browser runs an Edge, Chrome or Chromium of this computer without a window. A person and the model share its pages.
// It runs with the rights of the person, so nobody but this package leads it, and all that its pages ask for goes through a
// relay that judges the address.
package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// ErrNone is that this computer has no browser that Theora can lead.
var ErrNone = lang.Errorf("이 PC에서 Edge나 Chrome을 찾지 못했습니다")

// idle is how long the browser stays on for pages that nobody looks at.
const idle = 10 * time.Minute

type Options struct {
	// Profiles is the folder in which the browser gets one of its own each time that it starts.
	Profiles string
	// Own tells whether a port of this computer is the console's, which no page reaches.
	Own func(port int) bool
	// Denied tells whether a web rule keeps a conversation from a host.
	Denied func(conversation, host string) bool
	// Shell tells whether the shell of a conversation gets to a host elsewhere without a question to the person. No more do its
	// pages of this computer, which the model may have written.
	Shell func(ctx context.Context, conversation, host string, port int) bool
	// Changed tells that a conversation has another page open, one less, or one that shows something else.
	Changed func(conversation string)
	// Report tells the person of what was left on the disk.
	Report func(error)
}

// Browser is on while a page is open.
type Browser struct {
	Options
	life     context.Context // until the console ends
	end      context.CancelFunc
	starting chan struct{}  // has one in it while the browser starts
	live     sync.WaitGroup // until nothing is left of those that were on

	mu      sync.Mutex
	run     *run
	opening int              // pages on their way
	rooms   map[string]*room // by conversation
}

// room is what a conversation has to itself. No other one sees its pages or shares its cookies.
type room struct {
	places map[string]bool // that its pages of this computer reach, and whether a person let them
	pages  []*Page
	at     *Page           // where the model is
	parts  map[bool]*space // by whether they are for pages of this computer, while the browser is on
	doing  Deed            // what the model does now or did last
	stop   context.CancelCauseFunc
}

// space is where pages of one kind share cookies.
type space struct {
	*part
	context string
	opening atomic.Int32 // the pages that somebody but a page opens now
	typed   sync.Map     // the sites where a person may have logged in
	frames  sync.Map     // where each stranger in the pages is
}

// run is the browser from its start to its end.
type run struct {
	*wire
	id    string
	relay *relay
	load  func() // notes that it is loaded
	stop  context.CancelFunc
	ended chan struct{} // closed when its programs ended and its profile is gone

	mu      sync.Mutex
	pages   map[string]*Page // by session
	arrived chan struct{}    // closed when another one is there
	used    time.Time        // when somebody last looked or did something
}

func New(o Options) *Browser {
	life, end := context.WithCancel(context.Background())
	return &Browser{Options: o, life: life, end: end, starting: make(chan struct{}, 1), rooms: map[string]*room{}}
}

// NoWindowsLogin keeps a browser from giving servers of this computer the login of Windows, which goes to them
// unasked. There is no such name.
const NoWindowsLogin = "--auth-server-allowlist=none.invalid"

var flags = []string{
	"--headless=new", "--remote-debugging-pipe", "--no-startup-window", "--window-size=1280,800",
	// The pictures of a page have this many pixels for one of the page at most, whatever the page is told.
	"--force-device-scale-factor=2",
	"--proxy-bypass-list=<-loopback>",
	NoWindowsLogin,
	// What does not go through the relay does not go.
	"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
	"--disable-background-networking", "--disable-component-update", "--disable-domain-reliability", "--disable-sync",
	"--disable-default-apps", "--disable-extensions", "--disable-breakpad", "--no-pings", "--no-first-run", "--no-default-browser-check",
	"--no-service-autorun", "--password-store=basic", "--mute-audio", "--noerrdialogs",
	// Pages that are not on a screen of this computer are looked at all the same.
	"--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows", "--disable-background-timer-throttling",
	"--disable-features=Translate,msImplicitSignin,msSmartScreenProtection,MediaRouter,OptimizationHints",
}

// on gives the browser, which starts if it is off. As that can take minutes, whoever waits for it may stop, and the console may end.
func (b *Browser) on(ctx context.Context) (*run, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(b.life, func() { cancel(ErrOff) })()
	select {
	case b.starting <- struct{}{}:
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	defer func() { <-b.starting }()
	b.mu.Lock()
	r := b.run
	b.mu.Unlock()
	if r != nil {
		return r, nil
	}
	if b.life.Err() != nil {
		return nil, ErrOff
	}
	r, err := b.start(ctx)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.run = r
	b.mu.Unlock()
	b.live.Go(func() { b.watch(r) })
	return r, nil
}

func (b *Browser) start(ctx context.Context) (_ *run, err error) {
	program := Find()
	if program == "" {
		return nil, ErrNone
	}
	var undo []func()
	defer func() {
		if err != nil {
			for _, f := range slices.Backward(undo) {
				f()
			}
		}
	}()
	profile, remove, err := newProfile(b.Profiles)
	if err != nil {
		return nil, err
	}
	undo = append(undo, func() { err = errors.Join(err, remove()) })
	relay, err := openRelay(b.Own)
	if err != nil {
		return nil, err
	}
	undo = append(undo, func() { relay.server.Close() })
	told, tell, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer told.Close()
	undo = append(undo, func() { tell.Close() })
	hear, says, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer says.Close()
	undo = append(undo, func() { hear.Close() })

	cmd := exec.Command(program, append(slices.Clone(flags), "--user-data-dir="+profile, "--proxy-server=http://"+relay.address())...)
	cmd.Dir = profile
	last := &lastWords{}
	cmd.Stderr = last
	free, err := lead(cmd, told, says)
	if err != nil {
		return nil, err
	}
	life, stop := context.WithCancel(context.Background())
	undo = append(undo, stop)
	var busy atomic.Bool // once it is loaded, for a page that nothing happens on is not stuck
	exit, err := sandbox.StartManaged(life, cmd, stall, &busy, 0)
	free()
	// The end of the browser shows as the end of what it says, for which nobody else may hold it.
	told.Close()
	says.Close()
	if err != nil {
		return nil, err
	}
	r := &run{id: rand.Text(), relay: relay, stop: stop, ended: make(chan struct{}), used: time.Now(), pages: map[string]*Page{}, arrived: make(chan struct{})}
	r.wire = &wire{out: tell, loaded: make(chan struct{}), waits: map[int]chan answer{}, told: func(session, method string, params json.RawMessage) { b.told(r, session, method, params) }}
	r.load = sync.OnceFunc(func() { busy.Store(true); close(r.loaded) })
	go func() {
		r.read(hear)
		stop() // It cannot be led any more.
		end := <-exit
		why := ErrOff
		if errors.Is(end.Err, sandbox.ErrStalled) {
			why = errStill
		}
		r.end(why)
		tell.Close()
		hear.Close()
		relay.server.Close()
		if err := errors.Join(end.Cleanup, remove()); err != nil {
			b.Report(lang.Errorf("브라우저의 자료를 지우지 못했습니다 · %s: %w", profile, err))
		}
		close(r.ended)
	}()
	undo = nil
	err = r.call(ctx, "", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil)
	if err == nil {
		// A page that another opens waits until this package looks after it.
		err = r.call(ctx, "", "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true,
			"filter": []map[string]any{{"type": "page"}}}, nil)
	}
	if err == nil {
		return r, nil
	}
	stop()
	<-r.ended
	if why := last.String(); why != "" && errors.Is(err, ErrOff) {
		err = errors.New(why)
	}
	return nil, lang.Errorf("브라우저를 켜지 못했습니다: %w", err)
}

// lastWords keeps the end of what a program prints, which tells why it ended.
type lastWords struct {
	mu   sync.Mutex
	text []byte
}

func (l *lastWords) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text = append(l.text, p...)
	l.text = l.text[max(0, len(l.text)-1<<10):]
	return len(p), nil
}

// String gives the last line.
func (l *lastWords) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	text := strings.TrimSpace(string(l.text))
	return text[strings.LastIndexByte(text, '\n')+1:]
}

// watch turns a browser off when nobody uses it, and takes note of its end.
func (b *Browser) watch(r *run) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for on := true; on; {
		select {
		case <-r.ended:
			on = false
		case <-tick.C:
			r.mu.Lock()
			for _, p := range r.pages {
				p.mu.Lock()
				if len(p.views) > 0 {
					r.used = time.Now()
				}
				p.mu.Unlock()
			}
			unused := time.Since(r.used) > idle
			r.mu.Unlock()
			if unused {
				b.off(r)
			}
		}
	}
	b.off(r)
}

// off ends a browser, and tells its pages.
func (b *Browser) off(r *run) {
	b.mu.Lock()
	var left []*Page
	if b.run == r {
		left = b.leave()
	}
	b.mu.Unlock()
	r.stop()
	for _, p := range left {
		p.end(ErrOff)
		b.Changed(p.conversation)
	}
}

// spare ends a browser without a page. One that opens while it ends gets another browser.
func (b *Browser) spare(r *run) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if b.run == r && b.opening == 0 && len(r.pages) == 0 {
		b.leave()
		r.stop()
	}
}

// leave has nobody take the browser any more, and gives the pages that it still had.
func (b *Browser) leave() (left []*Page) {
	for _, room := range b.rooms {
		left = append(left, room.pages...)
		room.pages, room.at, room.parts = nil, nil, map[bool]*space{}
	}
	b.run = nil
	return left
}

// Forget closes the pages of a conversation, and takes back what they were let.
func (b *Browser) Forget(conversation string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	room, r := b.rooms[conversation], b.run
	delete(b.rooms, conversation)
	if room == nil || r == nil {
		return
	}
	for _, s := range room.parts {
		r.relay.remove(s.part)
		r.send("", "Target.disposeBrowserContext", map[string]any{"browserContextId": s.context})
	}
}

// Close turns the browser off for good and waits until nothing is left of it, nor of one before it. It ends one that starts.
func (b *Browser) Close() {
	b.end()
	b.starting <- struct{}{}
	defer func() { <-b.starting }()
	b.mu.Lock()
	r := b.run
	b.mu.Unlock()
	if r != nil {
		b.off(r)
	}
	b.live.Wait()
}

func (b *Browser) room(conversation string) *room {
	r := b.rooms[conversation]
	if r == nil {
		r = &room{places: map[string]bool{}, parts: map[bool]*space{}}
		b.rooms[conversation] = r
	}
	return r
}

// Let has the pages of this computer that a conversation has reach a Place, as a person wants it.
func (b *Browser) Let(conversation, place string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.room(conversation).places[place] = true
}

// reaches tells whether the pages of this computer that a conversation has get somewhere.
func (b *Browser) reaches(ctx context.Context, conversation, host string, port int) bool {
	b.mu.Lock()
	let := false
	if r := b.rooms[conversation]; r != nil {
		_, let = r.places[Place(host, port)]
	}
	b.mu.Unlock()
	return let || !Local(host) && b.Shell(ctx, conversation, host, port)
}

// space gives where the pages of a conversation of one kind are, and makes it before the first of them.
func (b *Browser) space(ctx context.Context, r *run, conversation string, local bool) (*space, error) {
	b.mu.Lock()
	s := b.room(conversation).parts[local]
	b.mu.Unlock()
	if s != nil {
		return s, nil
	}
	s = &space{part: r.relay.add(&part{local: local, kept: func(place PlaceError) { b.kept(conversation, place) },
		denied: func(host string) bool { return b.Denied(conversation, host) },
		let:    func(ctx context.Context, host string, port int) bool { return b.reaches(ctx, conversation, host, port) }})}
	var made struct {
		Context string `json:"browserContextId"`
	}
	err := r.call(ctx, "", "Target.createBrowserContext", map[string]any{"disposeOnDetach": true, "proxyServer": "http://" + r.relay.address(), "proxyBypassList": "<-loopback>"}, &made)
	if err != nil {
		r.relay.remove(s.part)
		return nil, err
	}
	s.context = made.Context
	r.send("", "Browser.setDownloadBehavior", map[string]any{"behavior": "deny", "browserContextId": s.context, "eventsEnabled": true})
	r.send("", "Browser.grantPermissions", map[string]any{"permissions": []string{}, "browserContextId": s.context})
	b.mu.Lock()
	defer b.mu.Unlock()
	if other := b.room(conversation).parts[local]; other != nil { // Two pages opened at once.
		r.relay.remove(s.part)
		r.send("", "Target.disposeBrowserContext", map[string]any{"browserContextId": s.context})
		return other, nil
	}
	b.room(conversation).parts[local] = s
	return s, nil
}

// kept notes at the pages of this computer that a conversation has open that one of them did not get somewhere. Which, nobody can tell.
func (b *Browser) kept(conversation string, place PlaceError) {
	b.mu.Lock()
	var pages []*Page
	if r := b.rooms[conversation]; r != nil {
		pages = slices.DeleteFunc(slices.Clone(r.pages), func(p *Page) bool { return !p.Local })
	}
	b.mu.Unlock()
	for _, p := range pages {
		p.change(func() { p.blocked(place) })
	}
}

// blocked notes that the page did not get to a place.
func (p *Page) blocked(place PlaceError) {
	p.since.kept = place.after(p.since.kept)
	var was error
	if p.state.Note != nil {
		was = p.state.Note.Why
	}
	if now := place.after(was); now != was {
		p.state.Note = &Note{Why: now}
	}
}

func (r *relay) address() string { return "127.0.0.1:" + strconv.Itoa(r.port()) }
