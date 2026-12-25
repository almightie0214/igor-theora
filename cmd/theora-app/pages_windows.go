package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// webPages are the pages of the web that the person opens in the panel. The window draws them behind the console, which
// leaves a hole over them. They have cookies of their own, and neither the console nor the model gets into them.
type webPages struct {
	d    *desktop
	w    *application.WebviewWindow
	data string
	own  *url.URL
	open map[string]*webPage
	// at is the number of the last webState, as messages can overtake each other.
	at      int64
	covered bool
	turn    int
	wiping  bool

	// The window asks for these on its own thread and waits for the answer.
	keys atomic.Pointer[[]string]
	name atomic.Pointer[string] // of this computer for the phone, which leads to the console
	once sync.Once

	mu    sync.Mutex
	queue []func()
}

type webPage struct {
	id   string
	page *application.Page // nil while it starts
	told map[string]any    // what the console heard of it last
	at   application.Rect
	// shown tells that it is in sight, and turn when it came there last.
	shown bool
	turn  int
	// known tells that the console has a place for it, which it makes for a page that another opened.
	known, focus bool
	address      string
	files        map[int]string
}

// webAsk is what the console says of the pages: how they are to be now, or one thing to do with a page.
type webAsk struct {
	State       *webState
	Do, ID, URL string
	File        int
}

type webState struct {
	N int64
	// Fresh tells that the console started again and knows nothing of the pages.
	Fresh   bool
	Covered bool
	Keys    []string
	Keep    []string
	Shown   []struct {
		ID, URL             string
		X, Y, Width, Height int
	}
}

// livePages is how many of them stay open. Those out of sight longest go first, and are read again when they come back.
const livePages = 3

func (d *desktop) pagesOf(w *application.WebviewWindow) *webPages {
	own, _ := url.Parse(d.origin())
	return &webPages{d: d, w: w, data: filepath.Join(d.secrets, "webview2-pages", d.id), own: own, open: map[string]*webPage{}}
}

// later runs f with the rest of what the app does. The window's own thread must never wait for that.
func (p *webPages) later(f func()) {
	p.mu.Lock()
	p.queue = append(p.queue, f)
	first := len(p.queue) == 1
	p.mu.Unlock()
	if first {
		go p.d.post(p.run)
	}
}

func (p *webPages) run() {
	p.mu.Lock()
	queue := p.queue
	p.queue = nil
	p.mu.Unlock()
	for _, f := range queue {
		if p.d.pages == p {
			f()
		}
	}
}

// tell gives the console words of a page only as data.
func (p *webPages) tell(what map[string]any) {
	data, _ := json.Marshal(what)
	p.d.script(fmt.Sprintf("dispatchEvent(new CustomEvent('theora-web',{detail:%s}))", data))
}

func (p *webPages) take(raw string) {
	var a webAsk
	if json.Unmarshal([]byte(raw), &a) != nil {
		return
	}
	if a.State != nil {
		p.arrange(a.State)
	} else if a.Do == "wipe" {
		p.wipe()
	} else if at := p.open[a.ID]; at != nil {
		p.act(at, a)
	}
}

// arrange makes the pages be as the console has them on its screen.
func (p *webPages) arrange(s *webState) {
	if s.Fresh {
		for _, at := range p.open {
			if at.told != nil {
				p.tell(at.told)
			}
		}
	}
	if s.N <= p.at || p.wiping {
		return
	}
	p.at = s.N
	p.keys.Store(&s.Keys)
	for id, at := range p.open {
		if slices.Contains(s.Keep, id) {
			at.known = true
		} else if at.known {
			p.close(at)
		}
	}
	shown := map[string]bool{}
	for _, one := range s.Shown {
		at := p.open[one.ID]
		if at == nil {
			if !p.goes(one.URL) {
				p.tell(map[string]any{"id": one.ID, "gone": p.d.language().Error(browser.ErrConsole)})
				continue
			}
			at = &webPage{id: one.ID, known: true, address: one.URL}
			p.open[one.ID] = at
			go p.start(at, nil)
		}
		shown[one.ID] = true
		at.at = application.Rect{X: one.X, Y: one.Y, Width: one.Width, Height: one.Height}
		p.show(at, true)
	}
	for id, at := range p.open {
		if !shown[id] {
			p.show(at, false)
		}
	}
	if s.Covered != p.covered {
		p.covered = s.Covered
		p.cover()
	}
	p.thin()
}

func (p *webPages) show(at *webPage, on bool) {
	came := on && !at.shown
	if came {
		p.turn++
		at.turn = p.turn
	}
	changed := at.shown != on
	at.shown = on
	if at.page == nil {
		return
	}
	if on {
		p.d.pageError(at.page.SetBounds(at.at))
	}
	if changed {
		p.d.pageError(at.page.SetVisible(on))
	}
	if came && at.told != nil {
		p.tell(at.told)
	}
}

func (p *webPages) thin() {
	for len(p.open) > livePages {
		var oldest *webPage
		for _, at := range p.open {
			if !at.shown && at.known && (oldest == nil || at.turn < oldest.turn) {
				oldest = at
			}
		}
		if oldest == nil {
			return
		}
		p.close(oldest)
		p.tell(map[string]any{"id": oldest.id, "away": true})
	}
}

func (p *webPages) close(at *webPage) {
	delete(p.open, at.id)
	if at.page != nil {
		at.page.Close()
	}
}

func (p *webPages) layer() (*application.PageLayer, error) { return p.w.PageLayer(p.data) }

func (p *webPages) cover() {
	if layer, err := p.layer(); err != nil {
		p.d.pageError(err)
	} else {
		layer.SetCovered(p.covered)
	}
}

// start opens a page, or the one that another asked for. It waits for the browser.
func (p *webPages) start(at *webPage, asked *application.PageWindowRequest) {
	p.once.Do(func() {
		go func() {
			if name, err := phoneName(p.d.app.Context()); err == nil && name != "" {
				p.name.Store(&name)
			}
		}()
	})
	layer, err := p.layer()
	var page *application.Page
	if err == nil {
		if asked == nil {
			page, err = layer.NewPage(p.events(at))
		} else {
			page, err = layer.Accept(asked, p.events(at))
		}
	}
	p.later(func() {
		if err != nil {
			p.close(at)
			p.tell(map[string]any{"id": at.id, "gone": p.d.language().Error(lang.Errorf("페이지를 열 수 없습니다 · %w", err))})
			return
		}
		if p.open[at.id] != at {
			page.Close()
			return
		}
		at.page = page
		layer.SetCovered(p.covered)
		if shown := at.shown; shown {
			at.shown = false
			p.show(at, true)
		}
		if asked == nil {
			p.d.pageError(page.Navigate(at.address))
		}
		if at.focus {
			at.focus = false
			p.d.pageError(page.Focus())
		}
	})
}

// events come on the window's own thread, which must not wait.
func (p *webPages) events(at *webPage) application.PageEvents {
	tell := func(name string, what any) {
		p.later(func() {
			if p.open[at.id] == at {
				p.tell(map[string]any{"id": at.id, name: what})
			}
		})
	}
	note := func(kind, what string) { tell("note", map[string]string{"kind": kind, "what": what}) }
	return application.PageEvents{
		Navigating: func(to application.PageNavigation) bool {
			if p.goes(to.URL) {
				return true
			}
			note(p.barred(to.URL), to.URL)
			return false
		},
		Changed: func(s application.PageState) {
			p.later(func() {
				if p.open[at.id] != at {
					return
				}
				at.address = s.URL
				at.told = map[string]any{"id": at.id, "state": map[string]any{"url": s.URL, "title": s.Title, "loading": s.Loading, "back": s.CanGoBack, "forward": s.CanGoForward, "failure": s.Failure}}
				p.tell(at.told)
			})
		},
		NewWindow: func(asked *application.PageWindowRequest) { p.later(func() { p.another(at, asked) }) },
		CloseRequested: func() {
			p.later(func() {
				if p.open[at.id] == at {
					p.close(at)
					p.tell(map[string]any{"id": at.id, "closed": true})
				}
			})
		},
		Download: func(f application.PageDownload) {
			p.later(func() {
				if at.files == nil {
					at.files = map[int]string{}
				}
				at.files[f.ID] = f.Path
			})
			tell("download", map[string]any{"n": f.ID, "name": filepath.Base(f.Path), "received": f.Received, "total": f.Total, "done": f.Done, "failed": f.Failure != 0})
		},
		Refused:         func(what, _ string) { note("permission", what) },
		ExternalRefused: func(address string) { note("program", address) },
		Key: func(k application.PageKey) bool {
			name, code := keyOf(k)
			keys := p.keys.Load()
			if code == "" || keys == nil || !slices.Contains(*keys, name) {
				return false
			}
			p.later(func() { p.press(at, k, code) })
			return true
		},
		Focused: func() { tell("focused", true) },
		Leaving: func() { tell("left", true) },
		Failed: func(bool) {
			p.later(func() {
				if p.open[at.id] == at {
					p.close(at)
					p.tell(map[string]any{"id": at.id, "gone": p.d.language().Say("페이지가 꺼졌습니다")})
				}
			})
		},
	}
}

// another answers a page that opens a window. One that the person did not press for waits for them to say so.
func (p *webPages) another(by *webPage, asked *application.PageWindowRequest) {
	kind := p.barred(asked.URL)
	if kind == "" && !asked.UserInitiated {
		kind = "window"
	}
	if kind != "" || p.open[by.id] != by {
		if layer, err := p.layer(); err == nil {
			p.d.pageError(layer.Refuse(asked))
		}
		p.tell(map[string]any{"id": by.id, "note": map[string]string{"kind": kind, "what": asked.URL}})
		return
	}
	at := &webPage{id: rand.Text(), address: asked.URL}
	p.open[at.id] = at
	p.tell(map[string]any{"id": by.id, "opened": map[string]string{"id": at.id, "url": asked.URL}})
	go p.start(at, asked)
}

// goes tells whether a page may show an address.
func (p *webPages) goes(address string) bool { return p.barred(address) == "" }

// barred says why it may not: the console never shows in a page of somebody else, nor does a page start programs or read files.
func (p *webPages) barred(address string) string {
	if address == "" || address == "about:blank" {
		return ""
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return "program"
	}
	name := p.name.Load()
	if browser.Local(u.Hostname()) && browser.Port(u) == browser.Port(p.own) || name != nil && strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), *name) && browser.Port(u) == 443 {
		return "console"
	}
	return ""
}

func (p *webPages) act(at *webPage, a webAsk) {
	if a.Do == "close" {
		p.close(at)
		return
	}
	if a.Do == "focus" && at.page == nil {
		at.focus = true
	}
	if at.page == nil {
		return
	}
	switch a.Do {
	case "go":
		if kind := p.barred(a.URL); kind != "" {
			// The console shows the address that it asked for by now.
			if at.told != nil {
				p.tell(at.told)
			}
			p.tell(map[string]any{"id": at.id, "note": map[string]string{"kind": kind, "what": a.URL}})
			return
		}
		p.d.pageError(at.page.Navigate(a.URL))
	case "snap":
		p.snap(at)
	case "clear":
		p.clear(at)
	case "cancel":
		p.d.pageError(at.page.CancelDownload(a.File))
	case "folder":
		if path := at.files[a.File]; path != "" {
			p.d.pageError(theora.ShowFile(path))
		}
	default:
		if do := map[string]func() error{"back": at.page.Back, "forward": at.page.Forward, "reload": at.page.Reload, "stop": at.page.Stop, "focus": at.page.Focus, "tools": at.page.OpenDevTools}[a.Do]; do != nil {
			p.d.pageError(do())
		}
	}
}

// snap gives the console the picture that shows, because the person pressed for it.
func (p *webPages) snap(at *webPage) {
	p.call(at, "picture", "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 92}, func(answer string) any {
		var picture struct{ Data string }
		_ = json.Unmarshal([]byte(answer), &picture)
		return picture.Data
	})
}

func (p *webPages) clear(at *webPage) {
	u, err := url.Parse(at.address)
	if err != nil || u.Host == "" {
		return
	}
	p.call(at, "cleared", "Storage.clearDataForOrigin", map[string]any{"origin": u.Scheme + "://" + u.Host, "storageTypes": "all"}, func(string) any { return u.Host })
}

func (p *webPages) call(at *webPage, name, method string, how any, answer func(string) any) {
	params, _ := json.Marshal(how)
	done := func(result string, err error) {
		p.later(func() {
			what := map[string]any{"id": at.id}
			if err != nil {
				what["wrong"] = p.d.language().Error(err)
			} else {
				what[name] = answer(result)
			}
			p.tell(what)
		})
	}
	if err := at.page.CallDevTools(method, string(params), done); err != nil {
		done("", err)
	}
}

// press gives the console a key that it keeps from the pages.
func (p *webPages) press(at *webPage, k application.PageKey, code string) {
	layer, err := p.layer()
	if err != nil {
		return
	}
	layer.Blur()
	p.tell(map[string]any{"id": at.id, "key": map[string]any{"code": code, "ctrlKey": k.Ctrl, "shiftKey": k.Shift, "altKey": k.Alt}})
}

// wipe takes away the logins and all else that the pages keep. Their browser lets go of the files only once it has ended.
func (p *webPages) wipe() {
	if p.wiping {
		return
	}
	p.wiping = true
	for _, at := range p.open {
		p.close(at)
	}
	go func() {
		var err error
		for range 100 {
			if err = os.RemoveAll(p.data); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		p.later(func() {
			p.wiping = false
			what := map[string]any{"wiped": true}
			if err != nil {
				what["wrong"] = p.d.language().Error(lang.Errorf("%s 폴더를 다 지우지 못했습니다 · %w", p.data, err))
			}
			p.tell(what)
		})
	}()
}

// pageError tells of what went wrong with a page that is still there.
func (d *desktop) pageError(err error) {
	if err != nil {
		d.report(lang.Errorf("패널 브라우저 오류 · %w", err))
	}
}

var keyCodes = map[uint]string{0x09: "Tab", 0x21: "PageUp", 0x22: "PageDown", 0x25: "ArrowLeft", 0x26: "ArrowUp", 0x27: "ArrowRight", 0x28: "ArrowDown", 0xBA: "Semicolon", 0xBB: "Equal", 0xBC: "Comma", 0xBD: "Minus",
	0xBE: "Period", 0xBF: "Slash", 0xC0: "Backquote", 0xDB: "BracketLeft", 0xDC: "Backslash", 0xDD: "BracketRight", 0xDE: "Quote"}

// keyOf names a key as the console does: by its place, with the ones held before it.
func keyOf(k application.PageKey) (name, code string) {
	switch {
	case k.Code >= 'A' && k.Code <= 'Z':
		code = "Key" + string(rune(k.Code))
	case k.Code >= '0' && k.Code <= '9':
		code = "Digit" + string(rune(k.Code))
	case k.Code >= 0x70 && k.Code <= 0x7B:
		code = fmt.Sprintf("F%d", k.Code-0x6F)
	default:
		code = keyCodes[k.Code]
	}
	for _, held := range []struct {
		on   bool
		name string
	}{{k.Ctrl, "Ctrl+"}, {k.Alt, "Alt+"}, {k.Shift, "Shift+"}} {
		if held.on {
			name += held.name
		}
	}
	return name + code, code
}
