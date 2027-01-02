package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

const browserTool = "browser"

// browsing is one call of the browser tool. For what it does at a page permit also keeps which page it was let do it at.
type browsing struct {
	Action, URL, Question, Text, Key, To, Width string
	Ref, Offset                                 int
	Enter                                       bool

	page  *browser.Page
	at    string // the host that shows, with the port if it is of this computer
	thing browser.Thing
}

// browseNeeds names the arguments that an action takes, and what of them it cannot do without.
var browseNeeds = map[string]struct{ takes, needs []string }{
	"open": {[]string{"url"}, []string{"url"}}, "look": {[]string{"question", "offset"}, nil}, "click": {[]string{"ref"}, []string{"ref"}},
	"type": {[]string{"ref", "text", "enter"}, []string{"ref", "text"}}, "key": {[]string{"key"}, []string{"key"}},
	"scroll": {[]string{"to"}, []string{"to"}}, "size": {[]string{"width"}, []string{"width"}}, "errors": {}, "handover": {},
}

var browseWidths = map[string]int{"phone": 390, "tablet": 768, "pc": 1280}

// readBrowsing checks a call. A mistake here is the model's to mend.
func readBrowsing(raw json.RawMessage) (browsing, error) {
	var a browsing
	var given map[string]json.RawMessage
	if err := errors.Join(json.Unmarshal(raw, &given), json.Unmarshal(raw, &a)); err != nil {
		return a, err
	}
	known, ok := browseNeeds[a.Action]
	if !ok {
		return a, lang.Errorf("action이 필요함")
	}
	for name := range given {
		if name != "action" && !slices.Contains(known.takes, name) {
			return a, lang.Errorf("%s에는 %s 값을 주지 않는다", a.Action, name)
		}
	}
	for _, name := range known.needs {
		if given[name] == nil {
			return a, lang.Errorf("%s에는 %s 값이 필요하다", a.Action, name)
		}
	}
	return a, nil
}

func (l *live) browseTools() []session.HarnessTool {
	if browser.Find() == "" {
		return nil
	}
	word := func(of ...string) any {
		if len(of) == 0 {
			return map[string]any{"type": "string"}
		}
		return map[string]any{"type": "string", "enum": of}
	}
	number := map[string]any{"type": "integer"}
	keys := []string{"Enter", "Tab", "Escape", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight"}
	return []session.HarnessTool{showing(browserTool, lang.Say(`사람도 패널에서 보는 브라우저의 페이지를 쓴다. 열어도 사람의 패널은 열리지 않으므로, 사람에게 보일 목업은 canvas_put으로 넣는다. 한 번에 action 하나만 한다.
open(url): 연다. look(question, offset): 페이지의 글과, 누르거나 쓸 수 있는 것의 [번호]를 읽는다. 이 PC의 페이지면 그림도 온다. 바깥 페이지면 question을 주고, 웹 읽기 모델의 답을 받는다. click(ref): 그 번호를 누른다. type(ref, text, enter): 그 칸의 글을 text로 바꾼다. 고르는 목록이면 고를 것의 이름을 준다. enter가 true면 Enter도 누른다. key(key), scroll(to), size(width). errors: 이 PC의 페이지에서 난 오류와 실패한 요청. handover: 로그인이나 사람인지 묻는 문제처럼 사람이 할 일이 나온 페이지를 사람에게 넘긴다. 패널이 열리며 그 페이지가 보인다.
번호는 마지막 look의 것이다. 다른 사이트로 가려면 open을 쓴다.`),
		map[string]any{"action": word("open", "look", "click", "type", "key", "scroll", "size", "errors", "handover"), "url": word(), "question": word(), "offset": number, "ref": number,
			"text": word(), "enter": map[string]any{"type": "boolean"}, "key": word(keys...), "to": word("up", "down"), "width": word("phone", "tablet", "pc")},
		[]string{"action"}, func(ctx context.Context, _ json.RawMessage) (session.ToolResult, error) {
			text, picture, err := l.browse(ctx)
			return session.ToolResult{Text: text, Picture: picture}, err
		})}
}

// permitBrowse decides on one act at the browser, and keeps it for that.
func (l *live) permitBrowse(ctx context.Context, p Pending) (string, error) {
	l.browsing = browsing{}
	a, err := readBrowsing(json.RawMessage(p.arguments))
	if err != nil {
		return "error: " + err.Error(), nil
	}
	l.step.Did = a.Action
	if l.Browser.Taken(l.c.ID) {
		return l.step.taken()
	}
	refused := ""
	if a.Action == "open" {
		refused, err = l.permitOpen(ctx, p, a)
	} else {
		refused, err = l.permitAct(ctx, p, &a)
	}
	if refused == "" && err == nil {
		l.browsing = a
	}
	return refused, err
}

// permitOpen goes by the web rules for an address elsewhere, and by the port for one of this computer.
func (l *live) permitOpen(ctx context.Context, p Pending, a browsing) (string, error) {
	u, err := browser.Address(a.URL)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	l.step.Target = shownAddress(u)
	if !browser.Local(u.Hostname()) {
		return l.permitWeb(ctx, u, lang.Say("%s 열기", l.step.Target))
	}
	if l.OwnPort(browser.Port(u)) {
		return l.step.blocked("error: "+browser.ErrConsole.Error(), nil)
	}
	return l.permitPort(ctx, p, u, lang.Say("%s 열기", l.step.Target))
}

// permitPort asks the person of the port of a page of this computer, once.
func (l *live) permitPort(ctx context.Context, p Pending, u *url.URL, does string) (string, error) {
	place := browser.Place(u.Hostname(), browser.Port(u))
	if l.under.mode != "default" || l.Browser.Allowed(l.c.ID, place) {
		return "", nil
	}
	p.Target, p.does, p.arguments = place, does, ""
	refused, err := l.step.blocked(l.permitAsked(ctx, p, "", nil))
	if refused == "" && err == nil {
		l.Browser.Let(l.c.ID, place)
	}
	return refused, err
}

func (l *live) permitWeb(ctx context.Context, u *url.URL, does string) (string, error) {
	host, err := hostOf(u.String())
	if err != nil {
		return "error: " + err.Error(), nil
	}
	return l.permitCall(ctx, Pending{ID: rand.Text(), Action: "web", Tool: browserTool, Target: host, does: does, under: &l.under})
}

// permitAct lets a page of this computer be used while the model may open it. Elsewhere the model may look where it was let open
// a page, and is asked of all that it does there, as nothing takes that back.
func (l *live) permitAct(ctx context.Context, p Pending, a *browsing) (string, error) {
	a.page = l.Browser.At(l.c.ID)
	if a.page == nil {
		return "error: " + lang.Say("열린 페이지가 없다. open으로 연다."), nil
	}
	u, err := browser.Address(a.page.State().Address)
	if err != nil {
		return "error: " + lang.Say("페이지에 주소가 없다. open으로 연다."), nil
	}
	a.at, l.step.Target = u.Host, shownAddress(u)
	if a.Action == "handover" {
		return "", nil
	}
	if a.thing, err = a.on(ctx); err != nil {
		return "error: " + err.Error(), nil
	}
	switch a.Action {
	case "click", "type":
		l.step.Target = a.thing.Name
	case "key":
		l.step.Target = a.Key
	}
	if browser.Local(u.Hostname()) {
		return l.permitPort(ctx, p, u, lang.Say("%s 쓰기", l.step.Target))
	}
	if a.Action == "errors" {
		return "error: " + lang.Say("오류는 이 PC의 페이지에서만 읽는다."), nil
	}
	if a.Action == "look" && strings.TrimSpace(a.Question) == "" {
		return "error: " + lang.Say("바깥 페이지를 볼 때는 question이 필요하다."), nil
	}
	if !a.page.Trusted() {
		if refused, err := l.permitWeb(ctx, u, lang.Say("%s 보기", l.step.Target)); refused != "" || err != nil {
			return refused, err
		}
		a.page.Trust(u.String())
	}
	if slices.Contains([]string{"look", "scroll", "size"}, a.Action) {
		return "", nil
	}
	return l.permitOutside(ctx, p, *a)
}

// on gives what the act is done to.
func (a *browsing) on(ctx context.Context) (browser.Thing, error) {
	switch a.Action {
	case "click", "type":
		return a.page.Thing(ctx, a.Ref)
	case "key":
		return a.page.Focused(ctx)
	}
	return browser.Thing{}, nil
}

// permitOutside decides on a press or on words for a site elsewhere.
func (l *live) permitOutside(ctx context.Context, p Pending, a browsing) (string, error) {
	if a.Action == "type" && a.thing.Secret {
		return l.step.blocked("error: "+lang.Say("암호는 사람이 넣는다. handover로 넘긴다."), nil)
	}
	l.step.Site, p.Target, p.arguments = a.at, a.at, ""
	args := map[string]any{"site": a.at, "action": a.Action, "on": a.thing.Name}
	switch a.Action {
	case "click":
		p.does = lang.Say("%s에서 “%s” 누름", a.at, a.thing.Name)
		p.asks = lang.Say("%s에서 “%s” 단추를 눌러도 될까요?", a.at, a.thing.Name)
	case "type":
		p.asks = lang.Say("%s의 “%s” 칸에 글을 써도 될까요?", a.at, a.thing.Name)
		p.does, p.Summary = lang.Say("%s의 “%s”에 씀", a.at, a.thing.Name), a.Text
		if a.Enter {
			p.does = lang.Say("%s의 “%s”에 쓰고 Enter 누름", a.at, a.thing.Name)
		}
		args["text"], args["enter"] = a.Text, a.Enter
	case "key":
		p.asks = lang.Say("%s에서 %s 키를 눌러도 될까요?", a.at, a.Key)
		p.does = lang.Say("%s에서 %s 누름", a.at, a.Key)
		if a.thing.Name != "" {
			p.does = lang.Say("%s의 “%s”에서 %s 누름", a.at, a.thing.Name, a.Key)
		}
		args["key"] = a.Key
	}
	if p.once = a.page.LoggedIn(); p.once {
		p.why = lang.Errorf("직접 글을 넣은 사이트입니다. 로그인되어 있을 수 있습니다.")
		args["person_may_be_logged_in"] = true
	}
	given, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	return l.step.blocked(l.permitAsked(ctx, p, fingerprint(browserTool, sameArguments(given)), given))
}

// shownAddress is an address without what may let somebody in.
func shownAddress(u *url.URL) string { return u.Host + strings.TrimSuffix(u.EscapedPath(), "/") }

// browse does what permit let.
func (l *live) browse(ctx context.Context) (string, []byte, error) {
	a := l.browsing
	l.browsing = browsing{}
	if err := l.stillLet(); err != nil {
		return "", nil, err
	}
	using, done := l.Browser.Use(ctx, l.c.ID, browser.Deed{Action: a.Action, Target: l.step.Target})
	defer done()
	text, picture, err := l.browseAs(using, a)
	if err != nil && errors.Is(context.Cause(using), browser.ErrTaken) {
		_, _ = l.step.taken()
		err = browser.ErrTaken
	}
	return text, picture, err
}

// taken marks the step as one that a person ended when they took the browser over.
func (s *Step) taken() (string, error) {
	s.Status = "taken"
	return "error: " + browser.ErrTaken.Error(), nil
}

// GiveBrowser has the model go on where a person did something at a page.
func (e *Engine) GiveBrowser(id string, p *browser.Page) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	at, err := url.Parse(p.State().Address)
	if err != nil {
		return err
	}
	if !e.Browser.Give(p) { // On another screen it was given back before.
		return nil
	}
	line := lang.Say("브라우저를 모델에게 돌려줌 · %s", shownAddress(at))
	if err := e.Store.ConversationEvent(id, "notice", "turn", line, map[string]any{"browser": true, "shown": line,
		"text": lang.Say("사람이 브라우저를 돌려주었다. look으로 지금 페이지를 보고 하던 일을 이어서 한다.")}); err != nil {
		return err
	}
	e.wakeLocked(c)
	return nil
}

func (l *live) browseAs(ctx context.Context, a browsing) (string, []byte, error) {
	if a.Action == "open" {
		done, err := l.Browser.Show(ctx, l.c.ID, a.URL)
		return l.browsed(a, done, lang.Say("열었다"), err)
	}
	u, err := browser.Address(a.page.State().Address)
	if err != nil || u.Host != a.at {
		return "", nil, browser.ErrMoved
	}
	// While a person decided, the page may have made something else of it.
	if now, err := a.on(ctx); err != nil || now != a.thing {
		return "", nil, browser.ErrMoved
	}
	var done browser.Done
	var did string

	l.step.Page = a.page.ID
	switch a.Action {
	case "look":
		return l.lookAt(ctx, a)
	case "handover":
		l.Browser.Want(a.page)
		return lang.Say("사람에게 넘겼다. 무엇을 해야 하는지 답에 적고 턴을 끝낸다. 사람이 돌려주면 알린다."), nil, nil
	case "errors":
		text, err := l.faults(a.page)
		return text, nil, err
	case "click":
		did = a.actionText(browser.Local(u.Hostname()))
		done, err = a.page.Press(ctx, a.thing)
	case "type":
		did = a.actionText(browser.Local(u.Hostname()))
		done, err = a.page.Write(ctx, a.thing, a.Text, a.Enter)
	case "key":
		did = lang.Say("%s를 눌렀다", a.Key)
		done, err = a.page.Key(ctx, a.Key)
	case "scroll":
		did = lang.Say("굴렸다")
		done, err = a.page.Scroll(ctx, a.To == "up")
	case "size":
		did = lang.Say("폭을 바꿨다")
		done, err = a.page.Size(ctx, browseWidths[a.Width])
	}
	return l.browsed(a, done, did, err)
}

func (a browsing) actionText(local bool) string {
	if a.Action == "type" {
		if local {
			return lang.Say("썼다: %q", a.thing.Name)
		}
		return lang.Say("썼다")
	}
	if local {
		return lang.Say("눌렀다: %q", a.thing.Name)
	}
	return lang.Say("눌렀다")
}

// browsed tells what came of an act. Words of a page elsewhere are not among it.
func (l *live) browsed(a browsing, done browser.Done, did string, err error) (string, []byte, error) {
	if err != nil {
		return "", nil, err
	}
	l.step.Page = done.Page.ID
	if done.Closed {
		return lang.Say("%s. 페이지가 스스로 닫혔다.", did), nil, nil
	}
	s := done.Page.State()
	var out strings.Builder

	if s.Failed != nil {
		fmt.Fprintln(&out, lang.Say("페이지를 열지 못했다: %v", s.Failed))
	} else {
		fmt.Fprintln(&out, lang.Say("%s.", did))
	}
	if status := done.Page.Status(); a.Action == "open" && status >= 400 {
		fmt.Fprintln(&out, lang.Say("서버의 답: HTTP %d", status))
	}
	if done.Elsewhere != "" {
		fmt.Fprintln(&out, lang.Say("다른 사이트로 가려 해 멈췄다: %s\n가려면 open으로 연다.", withoutKeys(done.Elsewhere)))
	}
	for _, q := range done.Asked {
		if q.Ours {
			fmt.Fprintln(&out, lang.Say("페이지가 물었다(%s). 취소로 답했다: %q", q.Kind, store.Cut(q.Text, 500)))
		} else {
			fmt.Fprintln(&out, lang.Say("페이지가 물었다(%s). 취소로 답했다.", q.Kind))
		}
	}
	if done.Kept != nil {
		fmt.Fprintln(&out, lang.Say("%v", done.Kept))
	}
	if _, place := done.Kept.(browser.PlaceError); place {
		fmt.Fprintln(&out, lang.Say("꼭 필요하면 사람이 패널의 페이지에서 허용한다."))
	}
	if s.Address != "" {
		fmt.Fprintln(&out, lang.Say("지금 주소: %s", l.addressFor(s.Address)))
	}
	if s.Failed != nil {
		return "", nil, errors.New(strings.TrimSpace(out.String()))
	}
	return strings.TrimSpace(out.String()), nil, nil
}

// addressFor is an address as the model gets it: whole if it is of this computer.
func (l *live) addressFor(address string) string {
	if browser.Site(address) == "" {
		return address
	}
	return withoutKeys(address)
}

// withoutKeys leaves out of an address what may let somebody in.
func withoutKeys(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return store.Cut((&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String(), 300)
}

// lookLimit is how much of a page the model gets at once, and the reader model of a page elsewhere.
const lookLimit, readerLookLimit = 30_000, 120_000

func (l *live) lookAt(ctx context.Context, a browsing) (string, []byte, error) {
	if a.page.State().Failed != nil { // What shows is the browser's own page.
		return l.browsed(a, browser.Done{Page: a.page}, "", nil)
	}
	here := browser.Site(a.page.State().Address) == ""
	s, err := a.page.Look(ctx, here)
	if err != nil {
		return "", nil, err
	}
	if (browser.Site(s.Address) == "") != here { // It went elsewhere meanwhile.
		return "", nil, browser.ErrMoved
	}
	text, limit := []rune(s.Text), lookLimit
	if !here {
		limit = readerLookLimit
	}
	if a.Offset < 0 || a.Offset > len(text) {
		return "", nil, lang.Errorf("offset이 글 길이를 넘음")
	}
	end := min(len(text), a.Offset+limit)
	part := string(text[a.Offset:end])
	if end < len(text) {
		part += "\n" + lang.Say("(글 %d자 가운데 %d자까지다. 나머지는 offset %d으로 본다.)", len(text), end, end)
	}
	if here {
		return lang.Say("주소: %s\n제목: %s\n보이는 곳: 위에서 %d~%d / %d\n\n%s", s.Address, s.Title, s.Top, s.Top+s.Seen, s.Height, part), s.JPEG, nil
	}
	var r reading
	address := withoutKeys(s.Address)
	r.addSource(address)
	brief, err := json.Marshal(map[string]string{"question": a.Question, "url": address, "title": s.Title, "page": part})
	if err != nil {
		return "", nil, err
	}
	out, err := l.readExternal(ctx, &r, string(brief))
	l.step.Pages = nil
	if err != nil {
		return "", nil, lang.Errorf("외부 자료를 읽지 못함: %w", err)
	}
	return out, nil, nil
}

func (l *live) faults(p *browser.Page) (string, error) {
	list, here := p.Faults()
	if !here {
		return "", lang.Errorf("오류는 이 PC의 페이지에서만 읽는다.")
	}
	if len(list) == 0 {
		return lang.Say("오류가 없다."), nil
	}
	var out strings.Builder
	for _, f := range list {
		out.WriteString("- " + f.What)
		if f.Where != "" {
			out.WriteString(" (" + f.Where + ")")
		}
		if f.Times > 1 {
			fmt.Fprintf(&out, " ×%d", f.Times)
		}
		out.WriteByte('\n')
	}
	return strings.TrimSpace(out.String()), nil
}
