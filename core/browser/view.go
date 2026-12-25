package browser

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Widths are those that a person or the model can give a page. 0 is that of the screen that shows it.
var Widths = map[int]Box{0: {Width: 1280, Height: 800}, 390: {Width: 390, Height: 844}, 768: {Width: 768, Height: 1024}, 1280: {Width: 1280, Height: 800}}

// Box is the place that a screen has for a page.
type Box struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Scale  float64 `json:"scale"` // the pixels of the screen for one of the place
	Touch  bool    `json:"touch"` // it is a phone
}

// Frame is a picture of the part of a page that shows, whose width and height the page measures otherwise than the picture does.
type Frame struct {
	Width, Height int
	JPEG          []byte
}

// View is one screen that shows a page.
type View struct {
	// Frames gives the latest picture. The next comes when Drawn says that this one is on the screen.
	Frames chan Frame
	// Changed gives a value when the state of the page is another one.
	Changed chan struct{}
	// Said is for this screen alone.
	Said chan Said

	page    *Page
	box     Box
	drawing bool
	seen    int // the number of the last frame that it got
}

// Said answers what a person did on a screen.
type Said struct {
	Copied *string `json:"copied,omitempty"`
	Field  *Field  `json:"field,omitempty"`
	List   *List   `json:"list,omitempty"`
	// Pressed is where on the picture the model did something.
	Pressed *Spot `json:"pressed,omitempty"`
	// Under is what the person points at while they pick something, and Picked what they picked.
	Under  *Area   `json:"under,omitempty"`
	Picked *Picked `json:"picked,omitempty"`
	// Wrong is why there is no answer.
	Wrong error `json:"-"`
}

type Spot struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Field is where what a person types goes.
type Field struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Height float64 `json:"height"` // 0 if nothing takes it
}

// List is what a select offers. The browser would show it in a window of its own, which is on no screen.
type List struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Options []struct {
		Text   string `json:"text"`
		Off    bool   `json:"off,omitempty"`
		Chosen bool   `json:"chosen,omitempty"`
	} `json:"options"`
}

// frames is what the browser sent of a page while somebody looks at it.
type frames struct {
	last  Frame
	count int
	unmet []int   // the browser sends only a few before it is told that they were drawn
	scale float64 // what the page has shrunk itself by to fit in a narrow screen, as one does that was not made for it
}

// Watch shows the page on one more screen.
func (p *Page) Watch() *View {
	v := &View{Frames: make(chan Frame, 1), Changed: make(chan struct{}, 1), Said: make(chan Said, 4), page: p}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.views = append(p.views, v)
	if len(p.views) == 1 {
		p.frames, p.size = frames{}, ""
		p.fit()
	}
	v.next()
	return v
}

// Close takes the page off the screen.
func (v *View) Close() {
	p := v.page
	p.mu.Lock()
	defer p.mu.Unlock()
	p.views = slices.DeleteFunc(p.views, func(o *View) bool { return o == v })
	if len(p.views) == 0 {
		p.send("Page.stopScreencast", nil)
	}
	p.met()
}

// Drawn tells that the last frame is on the screen.
func (v *View) Drawn() {
	v.page.mu.Lock()
	defer v.page.mu.Unlock()
	v.drawing = false
	v.page.met()
	v.next()
}

// next gives a screen the latest frame if it has drawn the one before.
func (v *View) next() {
	if f := &v.page.frames; !v.drawing && f.count > v.seen {
		select {
		case v.Frames <- f.last:
			v.drawing, v.seen = true, f.count
		default: // It told of one that it did not even take.
		}
	}
}

// met has the browser send on.
func (p *Page) met() {
	for _, id := range p.frames.unmet {
		p.send("Page.screencastFrameAck", map[string]any{"sessionId": id})
	}
	p.frames.unmet = nil
}

// Fit has the page fill the place of a screen. That of the one that a person used last counts.
func (v *View) Fit(box Box) {
	in := func(n, least, most float64) float64 { return min(max(n, least), most) }
	v.page.mu.Lock()
	defer v.page.mu.Unlock()
	v.box = Box{in(box.Width, 50, 8000), in(box.Height, 50, 8000), in(box.Scale, 1, 2), box.Touch}
	v.page.fit()
}

// Resize gives the page one of the Widths.
func (p *Page) Resize(width int) {
	p.change(func() {
		if _, ok := Widths[width]; ok {
			p.state.Width = width
			p.fit()
		}
	})
}

func (p *Page) fit() {
	if p.unsized = p.still; p.still {
		return
	}
	box, wide := Widths[p.state.Width], 1.0
	if i := slices.IndexFunc(p.views, func(v *View) bool { return v == p.used }); i > 0 {
		p.views[0], p.views[i] = p.views[i], p.views[0]
	}
	if len(p.views) > 0 && p.views[0].box.Width > 0 {
		box = p.views[0].box
		if p.state.Width > 0 {
			wide = min(1, box.Width/float64(p.state.Width))
			box.Width, box.Height = float64(p.state.Width), box.Height/wide
		}
	}
	width, height, scale := int(math.Round(box.Width)), int(math.Round(box.Height)), max(box.Scale, 1)
	size := map[string]any{"width": width, "height": height, "deviceScaleFactor": scale,
		"mobile": p.state.Width == 0 && box.Touch || p.state.Width > 0 && p.state.Width < 1000}
	now, _ := json.Marshal([]any{size, wide})
	if string(now) == p.size {
		return
	}
	p.size = string(now)
	p.send("Emulation.setDeviceMetricsOverride", size)
	if len(p.views) > 0 { // Those already under way would go on with pictures of the size before.
		p.send("Page.stopScreencast", nil)
		p.send("Page.startScreencast", map[string]any{"format": "jpeg", "quality": 80, "maxWidth": int(float64(width) * scale * wide), "maxHeight": int(float64(height) * scale * wide)})
	}
}

// Input is one thing that a person did on a screen that shows the page.
type Input struct {
	Do      string  `json:"do"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	DX      float64 `json:"dx"`
	DY      float64 `json:"dy"`
	Button  string  `json:"button"`
	Buttons int     `json:"buttons"`
	Clicks  int     `json:"clicks"`
	Held    int     `json:"held"` // Alt 1, Ctrl 2, Meta 4, Shift 8
	Key     string  `json:"key"`
	Code    string  `json:"code"`
	Number  int     `json:"number"` // the old number of the key
	Again   bool    `json:"again"`  // it is held down
	Text    string  `json:"text"`
	N       int     `json:"n"`
}

// took notes that a person uses the page on this screen, and tells how much the page has shrunk itself.
func (v *View) took(in Input) float64 {
	p := v.page
	if in.Text != "" {
		p.wrote()
	}
	p.Begun()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.used != v {
		p.used = v
		p.fit()
	}
	return p.shrunk()
}

// shrunk is how much the page has shrunk itself.
func (p *Page) shrunk() float64 {
	if p.frames.scale <= 0 {
		return 1
	}
	return p.frames.scale
}

// Input takes what a person did. While the model uses the page it does not get there.
func (v *View) Input(in Input) {
	if in.Do == "point" || in.Do == "pick" {
		v.point(in)
	} else if v.page.State().By != Model {
		v.pass(in)
	}
}

// pass has the page get what a person did.
func (v *View) pass(in Input) {
	p, shrunk := v.page, v.took(in)
	mouse := func(kind string) map[string]any { // The browser takes the measure of the page.
		return map[string]any{"type": kind, "x": in.X / shrunk, "y": in.Y / shrunk, "modifiers": in.Held, "button": in.Button, "buttons": in.Buttons, "clickCount": in.Clicks}
	}
	switch in.Do {
	case "move":
		p.send("Input.dispatchMouseEvent", mouse("mouseMoved"))
	case "down":
		if in.Button != "left" || !v.list(in) {
			p.send("Input.dispatchMouseEvent", mouse("mousePressed"))
		}
	case "up":
		p.send("Input.dispatchMouseEvent", mouse("mouseReleased"))
		go v.field()
	case "wheel":
		m := mouse("mouseWheel")
		m["deltaX"], m["deltaY"] = in.DX, in.DY
		p.send("Input.dispatchMouseEvent", m)
	case "key", "keyup":
		p.send("Input.dispatchKeyEvent", in.press())
	case "text":
		p.send("Input.insertText", map[string]any{"text": in.Text})
	case "compose":
		end := len([]rune(in.Text))
		p.send("Input.imeSetComposition", map[string]any{"text": in.Text, "selectionStart": end, "selectionEnd": end})
	case "copy":
		var words string
		if p.ask(selected, &words) == nil {
			v.say(Said{Copied: &words})
		}
	case "choose":
		_ = p.ask(choose, nil, in.N)
	}
}

// press is a key as the browser takes it. Without the number that the system gives it the browser does nothing of its own with one
// that the page leaves.
func (in Input) press() map[string]any {
	key := map[string]any{"type": "keyUp", "key": in.Key, "code": in.Code, "windowsVirtualKeyCode": in.Number, "modifiers": in.Held, "autoRepeat": in.Again}
	if in.Do == "key" {
		key["type"] = "rawKeyDown"
		if in.Text != "" {
			key["type"], key["text"], key["unmodifiedText"] = "keyDown", in.Text, in.Text
		}
	}
	return key
}

// list tells a screen what the select under the pointer offers, if there is one.
func (v *View) list(in Input) bool {
	var list *List
	if v.page.ask(pickList, &list, in.X, in.Y) != nil || list == nil {
		return false
	}
	v.say(Said{List: list})
	return true
}

// say leaves out what a screen does not take, which then is not there any more.
func (v *View) say(s Said) {
	select {
	case v.Said <- s:
	default:
	}
}

// field tells a screen where what the person types goes now.
func (v *View) field() {
	var at Field
	if v.page.ask(focused, &at) == nil {
		v.say(Said{Field: &at})
	}
}

// These run apart from the scripts of the page, which cannot change what they use. inner goes into the frames of the same site.
const (
	// It tells of what the browser itself does not.
	watch = `(() => {
		addEventListener('focusin', () => theora('focus'), true)
		addEventListener('focusout', () => theora('focus'), true)
		if (self === top) addEventListener('DOMContentLoaded', () => {
			let was = document.title
			new MutationObserver(() => { if (document.title !== was) { was = document.title; theora('title') } }).observe(document.head, {childList: true, subtree: true, characterData: true})
		})
	})()`
	inner = `const inner = (d, x, y, dx = 0, dy = 0) => {
		let e = x === undefined ? d.activeElement : d.elementFromPoint(x, y)
		while (e?.shadowRoot) { const next = x === undefined ? e.shadowRoot.activeElement : e.shadowRoot.elementFromPoint(x, y); if (!next || next === e) break; e = next }
		let within; try { within = e?.contentDocument } catch {}
		if (!within) return {e, dx, dy}
		const r = e.getBoundingClientRect(), left = r.left + e.clientLeft, top = r.top + e.clientTop
		return inner(within, x === undefined ? x : x - left, x === undefined ? x : y - top, dx + left, dy + top)
	}, view = visualViewport, seen = (x, y) => ({x: (x - view.offsetLeft) * view.scale, y: (y - view.offsetTop) * view.scale});`
	pickList = `(x, y) => {` + inner + `
		const {e, dx, dy} = inner(document, x / view.scale + view.offsetLeft, y / view.scale + view.offsetTop), list = e?.closest?.('select')
		if (!list || list.disabled || list.multiple || list.size > 1) return null
		list.focus()
		globalThis.theoraList = list
		const r = list.getBoundingClientRect()
		return {...seen(r.left + dx, r.bottom + dy), options: [...list.options].map(o => ({text: o.label, off: o.disabled || !!o.parentElement.disabled, chosen: o.selected}))}
	}`
	choose = `n => {
		const list = globalThis.theoraList
		if (!list?.isConnected || !list.options[n] || list.selectedIndex === n) return
		list.selectedIndex = n
		for (const kind of ['input', 'change']) list.dispatchEvent(new Event(kind, {bubbles: true}))
	}`
	focused = `() => {` + inner + `
		const {e, dx, dy} = inner(document)
		const takes = e && !e.readOnly && !e.disabled && (e.isContentEditable || e.tagName === 'TEXTAREA' || e.tagName === 'INPUT' && !/^(button|checkbox|radio|submit|reset|image|file|color|range)$/.test(e.type))
		if (!takes) return {x: 0, y: 0, height: 0}
		const r = e.getBoundingClientRect()
		return {...seen(r.left + dx, r.top + dy), height: Math.max(1, r.height * view.scale)}
	}`
	selected = `() => {` + inner + `
		const {e} = inner(document)
		if (e && e.type !== 'password' && typeof e.selectionStart === 'number') return e.value.slice(e.selectionStart, e.selectionEnd)
		return String((e?.ownerDocument ?? document).getSelection())
	}`
)

// ask runs a function of this package at the page. One whose own scripts do not end gets no answer from it.
func (p *Page) ask(function string, result any, args ...any) error {
	ctx, cancel := context.WithTimeoutCause(context.Background(), time.Second, lang.Errorf("페이지가 답하지 않습니다"))
	defer cancel()
	return p.do(ctx, p.target, "", function, result, args...)
}
