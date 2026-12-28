package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Thing is something at a page that can be pressed or written in.
type Thing struct {
	Role, Name  string
	Secret      bool // it takes a password
	node        int
	frame, from string // the frame that it is in, and the document that the page showed then
}

// Sight is what a page shows.
type Sight struct {
	Address, Title string
	// Text is all that the page says, with a number in brackets for each Thing. What stands in its fields is left out.
	Text string
	// Top and Seen are the part of Height that shows now.
	Top, Seen, Height int
	// JPEG is a picture of that part.
	JPEG []byte
}

// kinds are the things that somebody can do something with, as the model reads them.
var kinds = map[string]error{
	"button": lang.Errorf("단추"), "link": lang.Errorf("링크"), "textbox": lang.Errorf("칸"), "searchbox": lang.Errorf("검색 칸"), "spinbutton": lang.Errorf("숫자 칸"), "combobox": lang.Errorf("고르는 목록"), "listbox": lang.Errorf("목록"), "option": lang.Errorf("고를 것"),
	"checkbox": lang.Errorf("체크 상자"), "radio": lang.Errorf("하나만 고르는 단추"), "switch": lang.Errorf("스위치"), "slider": lang.Errorf("슬라이더"), "tab": lang.Errorf("탭"), "treeitem": lang.Errorf("나무의 줄"),
	"menuitem": lang.Errorf("메뉴 줄"), "menuitemcheckbox": lang.Errorf("메뉴 줄"), "menuitemradio": lang.Errorf("메뉴 줄"), "DisclosureTriangle": lang.Errorf("펼침 단추"),
	"Date": lang.Errorf("날짜 칸"), "DateTime": lang.Errorf("날짜와 시각 칸"), "InputTime": lang.Errorf("시각 칸"), "ColorWell": lang.Errorf("색 칸"),
}

// states are what such a thing can be, in the order in which they are told.
var states = []struct {
	name, value string
	words       error
}{
	{"disabled", "true", lang.Errorf("못 누름")}, {"checked", "true", lang.Errorf("체크됨")}, {"checked", "mixed", lang.Errorf("일부 체크됨")}, {"pressed", "true", lang.Errorf("눌림")}, {"selected", "true", lang.Errorf("골라짐")},
	{"expanded", "true", lang.Errorf("펼쳐짐")}, {"expanded", "false", lang.Errorf("접힘")}, {"invalid", "true", lang.Errorf("잘못됨")}, {"required", "true", lang.Errorf("꼭 필요함")}, {"focused", "true", lang.Errorf("글쇠를 받음")},
}

// word is a value of the tree in which a browser tells what a page says to who cannot see it.
type word struct {
	Value any `json:"value"`
}

func (w word) String() string {
	switch v := w.Value.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

type branch struct {
	ID         string `json:"nodeId"`
	Ignored    bool   `json:"ignored"`
	Role       word   `json:"role"`
	Name       word   `json:"name"`
	Value      word   `json:"value"`
	Properties []struct {
		Name  string `json:"name"`
		Value word   `json:"value"`
	} `json:"properties"`
	Children []string `json:"childIds"`
	Node     int      `json:"backendDOMNodeId"`
}

func (n *branch) is(property string) string {
	for _, p := range n.Properties {
		if p.Name == property {
			return p.Value.String()
		}
	}
	return ""
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// telling writes down the tree of a page.
type telling struct {
	page   *Page
	ctx    context.Context
	from   string
	things []Thing
	out    strings.Builder
	quiet  int // within something whose name says it all
	fresh  bool
}

func (t *telling) line(start string) {
	if t.quiet > 0 {
		return
	}
	if !t.fresh && t.out.Len() > 0 {
		t.out.WriteByte('\n')
	}
	t.out.WriteString(start)
	t.fresh = true
}

func (t *telling) say(text string) {
	if text = oneLine(text); t.quiet > 0 || text == "" {
		return
	}
	if !t.fresh {
		t.out.WriteByte(' ')
	}
	t.out.WriteString(text)
	t.fresh = false
}

// frame writes what one frame of the page says.
func (t *telling) frame(id string) error {
	var tree struct {
		Nodes []*branch `json:"nodes"`
	}
	if err := t.page.call(t.ctx, "Accessibility.getFullAXTree", map[string]any{"frameId": id}, &tree); err != nil || len(tree.Nodes) == 0 {
		return err
	}
	nodes := make(map[string]*branch, len(tree.Nodes))
	for _, n := range tree.Nodes {
		nodes[n.ID] = n
	}
	return t.node(nodes, tree.Nodes[0], id)
}

func (t *telling) all(nodes map[string]*branch, of *branch, frame string) error {
	for _, id := range of.Children {
		if n := nodes[id]; n != nil {
			if err := t.node(nodes, n, frame); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *telling) node(nodes map[string]*branch, n *branch, frame string) error {
	role := n.Role.String()
	if n.Ignored {
		return t.all(nodes, n, frame)
	}
	if kinds[role] != nil || n.is("focusable") == "true" && !slices.Contains([]string{"RootWebArea", "Iframe", "dialog", "document"}, role) {
		return t.thing(nodes, n, frame)
	}
	switch role {
	case "StaticText":
		t.say(n.Name.String())
		return nil
	case "InlineTextBox", "ListMarker":
		return nil
	case "Iframe":
		return t.within(n)
	case "image", "img":
		if name := oneLine(n.Name.String()); name != "" {
			t.say(lang.Say("[그림 %s]", strconv.Quote(name)))
		}
	case "heading":
		level, _ := strconv.Atoi(n.is("level"))
		t.line(strings.Repeat("#", max(1, min(level, 6))) + " ")
	case "listitem":
		t.line("- ")
	case "cell", "gridcell", "columnheader", "rowheader":
		t.say("|")
	case "strong", "emphasis", "code", "mark", "time", "superscript", "subscript", "Abbr":
	default:
		t.line("")
	}
	return t.all(nodes, n, frame)
}

// within goes on in a frame. The browser tells only of those of the same site.
func (t *telling) within(n *branch) error {
	var frame struct {
		Node struct {
			Frame string `json:"frameId"`
		} `json:"node"`
	}
	if err := t.page.call(t.ctx, "DOM.describeNode", map[string]any{"backendNodeId": n.Node}, &frame); err != nil || frame.Node.Frame == "" {
		return t.ctx.Err()
	}
	t.line("")
	if t.frame(frame.Node.Frame) != nil {
		t.say(lang.Say("[다른 사이트의 틀이라 보이지 않음]"))
	}
	return t.ctx.Err()
}

func (t *telling) thing(nodes map[string]*branch, n *branch, frame string) error {
	role, name := n.Role.String(), oneLine(n.Name.String())
	kind := kinds[role]
	if name == "" {
		name = oneLine(textOf(nodes, n))
	}
	if kind == nil {
		if name == "" { // Something that only scrolls takes keys too.
			return t.all(nodes, n, frame)
		}
		kind = lang.Errorf("누를 것")
	}
	t.things = append(t.things, Thing{Role: role, Name: cut(name, 200), node: n.Node, frame: frame, from: t.from})
	words, editable := "["+strconv.Itoa(len(t.things))+"] "+kind.Error()+" "+strconv.Quote(cut(name, 200)), n.is("editable") != ""
	if is := statesOf(nodes, n, editable); len(is) > 0 {
		words += " (" + strings.Join(is, ", ") + ")"
	}
	if to := n.is("url"); to != "" {
		words += " → " + cut(t.page.shorter(to), 200)
	}
	t.say(words)
	if editable && role != "combobox" || strings.HasPrefix(role, "Date") || role == "InputTime" { // The parts of a date are things of their own.
		return nil
	}
	if role == "combobox" {
		if options := optionsOf(nodes, n); len(options) > 0 {
			t.say(lang.Say("고를 것: %s", strings.Join(options[:min(len(options), 40)], " / ")))
			return nil
		}
	}
	t.quiet++
	defer func() { t.quiet-- }()
	return t.all(nodes, n, frame)
}

func statesOf(nodes map[string]*branch, n *branch, editable bool) (is []string) {
	if editable && n.Value.String() == "" && textOf(nodes, n) == "" {
		is = append(is, lang.Say("비어 있음"))
	} else if editable {
		is = append(is, lang.Say("채워짐"))
	}
	for _, s := range states {
		if n.is(s.name) == s.value {
			is = append(is, s.words.Error())
		}
	}
	return is
}

// textOf gives what is written in a part of the tree.
func textOf(nodes map[string]*branch, n *branch) string {
	var words []string
	for _, id := range n.Children {
		if c := nodes[id]; c == nil {
			continue
		} else if c.Role.String() == "StaticText" && !c.Ignored {
			words = append(words, c.Name.String())
		} else {
			words = append(words, textOf(nodes, c))
		}
	}
	return strings.TrimSpace(strings.Join(words, " "))
}

func optionsOf(nodes map[string]*branch, n *branch) (names []string) {
	for _, id := range n.Children {
		if c := nodes[id]; c == nil {
			continue
		} else if c.Role.String() == "option" && c.is("disabled") != "true" {
			names = append(names, oneLine(c.Name.String()))
		} else {
			names = append(names, optionsOf(nodes, c)...)
		}
	}
	return names
}

func cut(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most]) + "…"
	}
	return text
}

// shorter leaves out of an address what the page has in its own.
func (p *Page) shorter(address string) string {
	at, err := url.Parse(p.State().Address)
	to, wrong := url.Parse(address)
	if err != nil || wrong != nil || at.Host != to.Host || at.Scheme != to.Scheme {
		return address
	}
	to.Scheme, to.Host = "", ""
	return to.String()
}

// Look has the model see the page.
func (p *Page) Look(ctx context.Context, picture bool) (*Sight, error) {
	done, err := p.act(ctx, func() error { return nil })
	if err != nil {
		return nil, err
	}
	p = done.Page
	p.mu.Lock()
	t := telling{page: p, ctx: ctx, from: p.loader, fresh: true}
	p.mu.Unlock()
	if err := t.frame(p.target); err != nil {
		return nil, err
	}
	var at struct{ Top, Seen, Height float64 }
	if err := p.do(ctx, p.target, "", place, &at); err != nil {
		return nil, err
	}
	s := &Sight{Text: strings.TrimSpace(t.out.String()), Top: int(at.Top), Seen: int(at.Seen), Height: int(at.Height)}
	if picture {
		if s.JPEG, err = p.picture(ctx); err != nil {
			return nil, err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loader != t.from {
		return nil, ErrMoved
	}
	p.sight = t.things
	s.Address, s.Title = p.state.Address, p.state.Title
	return s, nil
}

// clearest is how many pixels the longer side of a picture for the model has at most. It would be made smaller anyway.
const clearest = 1568

// picture gives what shows of the page, but no stranger.
func (p *Page) picture(ctx context.Context) ([]byte, error) {
	var at struct{ X, Y, Width, Height, Scale float64 }
	if err := p.do(ctx, p.target, "", shown, &at); err != nil {
		return nil, err
	}
	scale := min(1, clearest/(max(at.Width, at.Height)*at.Scale))
	var taken struct {
		Data []byte `json:"data"`
	}
	// The browser gives the page another size for it, and then the one from before.
	p.mu.Lock()
	p.still = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.still = false; p.unsized {
			p.unsized = false
			p.fit()
		}
	}()
	err := p.without(ctx, func() error {
		return p.call(ctx, "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 80,
			"clip": map[string]any{"x": at.X, "y": at.Y, "width": at.Width, "height": at.Height, "scale": scale}}, &taken)
	})
	return taken.Data, err
}

// Thing gives what the model saw under a number, if it is still that.
func (p *Page) Thing(ctx context.Context, number int) (Thing, error) {
	p.mu.Lock()
	things, loader := p.sight, p.loader
	p.mu.Unlock()
	if number < 1 || number > len(things) {
		return Thing{}, lang.Errorf("그 번호는 마지막 look에 없다")
	}
	t := things[number-1]
	if t.from != loader {
		return Thing{}, ErrMoved
	}
	now, err := p.named(ctx, map[string]any{"backendNodeId": t.node})
	if err != nil {
		return Thing{}, err
	}
	if now.Role != t.Role || now.Name != "" && now.Name != t.Name {
		return Thing{}, ErrMoved
	}
	if t.Secret = now.Secret; now.Name == "" { // The browser gives no name to what has none of its own, so it goes by what is written there.
		if err := p.at(ctx, t, `function() { return this.innerText ?? this.textContent }`, &now.Name); err != nil {
			return Thing{}, err
		}
		t.Name = cut(oneLine(now.Name), 200)
	}
	return t, nil
}

// Focused gives what of the page takes the keys, without a name if nothing does.
func (p *Page) Focused(ctx context.Context) (Thing, error) {
	if err := p.astray(ctx); err != nil {
		return Thing{}, err
	}
	world, err := p.world(ctx, p.target)
	if err != nil {
		return Thing{}, err
	}
	var got struct {
		Result remote `json:"result"`
	}
	if err := p.call(ctx, "Runtime.callFunctionOn", map[string]any{"functionDeclaration": "() => {" + inner + " return inner(document).e }", "executionContextId": world}, &got); err != nil || got.Result.ID == "" {
		return Thing{}, err
	}
	t, err := p.named(ctx, map[string]any{"objectId": got.Result.ID})
	p.mu.Lock()
	defer p.mu.Unlock()
	t.from = p.loader
	return t, err
}

// named reads what an element is called now.
func (p *Page) named(ctx context.Context, element map[string]any) (Thing, error) {
	ask := map[string]any{"fetchRelatives": false}
	for k, v := range element {
		ask[k] = v
	}
	var tree struct {
		Nodes []*branch `json:"nodes"`
	}
	var made struct {
		Node struct {
			Attributes []string `json:"attributes"`
		} `json:"node"`
	}
	err := p.call(ctx, "Accessibility.getPartialAXTree", ask, &tree)
	if err == nil {
		err = p.call(ctx, "DOM.describeNode", element, &made)
	}
	if _, gone := errors.AsType[*failure](err); gone || err == nil && len(tree.Nodes) == 0 {
		return Thing{}, ErrMoved
	}
	if err != nil {
		return Thing{}, err
	}
	n, a := tree.Nodes[0], made.Node.Attributes
	i := slices.Index(a, "type")
	return Thing{Role: n.Role.String(), Name: cut(oneLine(n.Name.String()), 200), Secret: i >= 0 && i%2 == 0 && strings.EqualFold(a[i+1], "password")}, nil
}

// world is where the scripts of this package run in a frame, apart from those of the page.
func (p *Page) world(ctx context.Context, frame string) (int, error) {
	var world struct {
		ID int `json:"executionContextId"`
	}
	err := p.call(ctx, "Page.createIsolatedWorld", map[string]any{"frameId": frame, "worldName": "theora"}, &world)
	return world.ID, err
}

// do runs a function of this package in a frame. It has the element of that object for this, or none.
func (p *Page) do(ctx context.Context, frame, object, function string, result any, args ...any) error {
	given := []map[string]any{}
	for _, a := range args {
		given = append(given, map[string]any{"value": a})
	}
	run := map[string]any{"functionDeclaration": function, "arguments": given, "returnByValue": true}
	if object != "" {
		run["objectId"] = object
	} else {
		world, err := p.world(ctx, frame)
		if err != nil {
			return err
		}
		run["executionContextId"] = world
	}
	var answer struct {
		Result remote `json:"result"`
		Failed *struct {
			Text  string `json:"text"`
			Error remote `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := p.call(ctx, "Runtime.callFunctionOn", run, &answer); err != nil {
		return err
	}
	if answer.Failed != nil {
		return &failure{answer.Failed.Text + " " + answer.Failed.Error.Text}
	}
	if result == nil || answer.Result.Value == nil {
		return nil
	}
	return json.Unmarshal(answer.Result.Value, result)
}

// at runs a function of this package on a thing that the model saw.
func (p *Page) at(ctx context.Context, t Thing, function string, result any, args ...any) error {
	world, err := p.world(ctx, t.frame)
	if err != nil {
		return err
	}
	var found struct {
		Object remote `json:"object"`
	}
	err = p.call(ctx, "DOM.resolveNode", map[string]any{"backendNodeId": t.node, "executionContextId": world}, &found)
	if err == nil {
		err = p.do(ctx, "", found.Object.ID, function, result, args...)
	}
	if _, gone := errors.AsType[*failure](err); gone {
		return ErrMoved
	}
	return err
}

const (
	place = `() => { const e = document.scrollingElement ?? document.documentElement; return {top: e.scrollTop, seen: innerHeight, height: e.scrollHeight} }`
	shown = `() => ({x: visualViewport.pageLeft, y: visualViewport.pageTop, width: visualViewport.width, height: visualViewport.height, scale: devicePixelRatio})`
	// It brings an element into view, and finds a spot where a press reaches it: on the element, or on a label of it.
	spot = `function() {
		if (!this.isConnected) return {gone: true}
		this.scrollIntoView({block: 'center', inline: 'center', behavior: 'instant'})
		const under = (d, x, y) => { let e = d.elementFromPoint(x, y); while (e?.shadowRoot) { const next = e.shadowRoot.elementFromPoint(x, y); if (!next || next === e) break; e = next } return e }
		const has = (e, hit) => { for (let n = hit; n; n = n.assignedSlot ?? n.parentElement ?? n.getRootNode().host) if (n === e) return true; return false }
		let over = ''
		for (const e of [this, ...this.labels ?? []]) for (const r of e.getClientRects()) {
			if (r.width < 1 || r.height < 1) continue
			let x = r.left + r.width / 2, y = r.top + r.height / 2, hit = under(document, x, y), good = has(e, hit)
			for (let w = window; good && w !== w.top; w = w.parent) {
				const f = w.frameElement, b = f.getBoundingClientRect()
				x += b.left + f.clientLeft; y += b.top + f.clientTop
				hit = under(w.parent.document, x, y); good = hit === f
			}
			const v = top.visualViewport
			if (good) return {x: x - v.offsetLeft, y: y - v.offsetTop, list: this.tagName === 'SELECT' && !this.multiple && this.size < 2}
			over ||= hit ? hit.innerText?.trim().slice(0, 80) || hit.tagName.toLowerCase() : ''
		}
		return {over}
	}`
	// It has an element ready to be written in, or puts in what no key could.
	ready = `function(text) {
		if (!this.isConnected) return 'gone'
		const kind = this.tagName === 'INPUT' ? this.type : '', tell = () => { for (const what of ['input', 'change']) this.dispatchEvent(new Event(what, {bubbles: true})) }
		if (this.disabled || this.readOnly) return 'off'
		if (this.tagName === 'SELECT') {
			const n = [...this.options].findIndex(o => !o.disabled && o.label.trim() === text.trim())
			if (n < 0) return 'none'
			if (this.selectedIndex !== n) { this.selectedIndex = n; tell() }
			return 'done'
		}
		if (!this.isContentEditable && this.tagName !== 'TEXTAREA' && this.tagName !== 'INPUT' || /^(button|checkbox|radio|submit|reset|image|file)$/.test(kind)) return 'not'
		this.scrollIntoView({block: 'center', inline: 'center', behavior: 'instant'})
		this.focus()
		if (/^(date|time|month|week|datetime-local|color|range)$/.test(kind)) {
			const was = this.value
			this.value = text
			if (text && this.value !== text) { this.value = was; return 'form' }
			tell()
			return 'done'
		}
		if (this.select) this.select(); else getSelection().selectAllChildren(this)
		return this.matches(':focus') || this.contains(document.activeElement) ? 'write' : 'off'
	}`
)
