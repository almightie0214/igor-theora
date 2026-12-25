// Package browser runs an Edge, Chrome or Chromium of this computer without a window. A person and the model share its pages.
// It runs with the rights of the person, so nobody but this package leads it, and all that its pages ask for goes through a
// relay that judges the address.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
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
	// Report tells the person of what was left on the disk.
	Report func(error)
}

// Browser is on while a page is open.
type Browser struct {
	Options
	starting sync.Mutex // held while it starts

	mu    sync.Mutex
	run   *run
	rooms map[string]*room // by conversation
}

// room is what a conversation has to itself. No other one sees its pages or shares its cookies.
type room struct {
	ports map[int]bool // of this computer, that somebody let its pages reach
	pages []*Page
	parts map[bool]*space // by whether they are for pages of this computer, while the browser is on
}

// space is where pages of one kind share cookies.
type space struct {
	*part
	context string
}

// run is the browser from its start to its end.
type run struct {
	*wire
	relay *relay
	stop  context.CancelFunc
	ended chan struct{} // closed when its programs ended and its profile is gone

	mu      sync.Mutex
	pages   map[string]*Page // by session
	arrived chan struct{}    // closed when another one is there
	used    time.Time        // when somebody last looked or did something
}

func New(o Options) *Browser { return &Browser{Options: o, rooms: map[string]*room{}} }

var flags = []string{
	"--headless=new", "--remote-debugging-pipe", "--no-startup-window", "--window-size=1280,800",
	"--proxy-bypass-list=<-loopback>",
	// What does not go through the relay does not go.
	"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
	"--disable-background-networking", "--disable-component-update", "--disable-domain-reliability", "--disable-sync",
	"--disable-default-apps", "--disable-extensions", "--disable-breakpad", "--no-pings", "--no-first-run", "--no-default-browser-check",
	"--no-service-autorun", "--password-store=basic", "--mute-audio", "--noerrdialogs",
	// Pages that are not on a screen of this computer are looked at all the same.
	"--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows", "--disable-background-timer-throttling",
	"--disable-features=Translate,msImplicitSignin,msSmartScreenProtection,MediaRouter,OptimizationHints",
}

// on gives the browser, which starts if it is off.
func (b *Browser) on(ctx context.Context) (*run, error) {
	b.starting.Lock()
	defer b.starting.Unlock()
	b.mu.Lock()
	r := b.run
	b.mu.Unlock()
	if r != nil {
		return r, nil
	}
	r, err := b.start(ctx)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.run = r
	b.mu.Unlock()
	go b.watch(r)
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
	free, err := lead(cmd, told, says)
	if err != nil {
		return nil, err
	}
	life, stop := context.WithCancel(context.Background())
	undo = append(undo, stop)
	var busy atomic.Bool // A page that nothing happens on is not stuck.
	busy.Store(true)
	exit, err := sandbox.StartManaged(life, cmd, stall, &busy, 0)
	free()
	if err != nil {
		return nil, err
	}
	r := &run{relay: relay, stop: stop, ended: make(chan struct{}), used: time.Now(), pages: map[string]*Page{}, arrived: make(chan struct{})}
	r.wire = &wire{out: tell, waits: map[int]chan answer{}, told: func(session, method string, params json.RawMessage) { b.told(r, session, method, params) }}
	go func() {
		r.read(hear)
		stop() // It cannot be led any more.
		end := <-exit
		tell.Close()
		hear.Close()
		relay.server.Close()
		if err := errors.Join(end.Cleanup, remove()); err != nil {
			b.Report(lang.Errorf("브라우저의 자료를 지우지 못했습니다 · %s: %w", profile, err))
		}
		close(r.ended)
	}()
	undo = []func(){func() { stop(); <-r.ended }}
	if err := r.call(ctx, "", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil); err != nil {
		return nil, lang.Errorf("브라우저를 켜지 못했습니다: %w", err)
	}
	// A page that another opens waits until this package looks after it.
	return r, r.call(ctx, "", "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true,
		"filter": []map[string]any{{"type": "page"}}}, nil)
}

// watch turns the browser off when nobody uses it, and takes note of its end.
func (b *Browser) watch(r *run) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for on := true; on; {
		select {
		case <-r.ended:
			on = false
		case <-tick.C:
			r.mu.Lock()
			if time.Since(r.used) > idle {
				r.stop()
			}
			r.mu.Unlock()
		}
	}
	b.mu.Lock()
	var left []*Page
	for _, room := range b.rooms {
		left = append(left, room.pages...)
		room.pages, room.parts = nil, map[bool]*space{}
	}
	b.run = nil
	b.mu.Unlock()
	for _, p := range left {
		p.end(ErrOff)
	}
}

// Close turns the browser off and waits until nothing of it is left.
func (b *Browser) Close() {
	b.starting.Lock()
	defer b.starting.Unlock()
	b.mu.Lock()
	r := b.run
	b.mu.Unlock()
	if r != nil {
		r.stop()
		<-r.ended
	}
}

func (b *Browser) room(conversation string) *room {
	r := b.rooms[conversation]
	if r == nil {
		r = &room{ports: map[int]bool{}, parts: map[bool]*space{}}
		b.rooms[conversation] = r
	}
	return r
}

// Let has the pages of a conversation reach a port of this computer.
func (b *Browser) Let(conversation string, port int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.room(conversation).ports[port] = true
}

// space gives where the pages of a conversation of one kind are, and makes it before the first of them.
func (b *Browser) space(ctx context.Context, r *run, conversation string, local bool) (*space, error) {
	b.mu.Lock()
	s := b.room(conversation).parts[local]
	b.mu.Unlock()
	if s != nil {
		return s, nil
	}
	s = &space{part: r.relay.add(local, func(host string) bool { return b.Denied(conversation, host) }, func(port int) bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.room(conversation).ports[port]
	})}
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

func (r *relay) address() string { return "127.0.0.1:" + strconv.Itoa(r.port()) }
