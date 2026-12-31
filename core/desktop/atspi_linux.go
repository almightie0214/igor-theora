package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/almightie0214/igor-theora/core/lang"
)

// What AT-SPI, by which programs tell what is in their windows, numbers its roles and states with.
const (
	rolePick, roleListItem, roleTab, rolePassword, roleCell, roleTerminal, roleText = 11, 32, 37, 40, 56, 60, 61
	roleEntry, roleTreeItem, roleDocumentFrame, roleDocumentText, roleDocumentWeb   = 79, 91, 82, 94, 95
	roleFiller, roleIcon, roleImage, roleLabel, rolePanel, roleParagraph            = 20, 26, 27, 29, 39, 73
	roleSection, roleGrouping, roleStatic                                           = 85, 99, 116

	stateChecked, stateEditable, stateEnabled, stateExpanded, stateFocused, statePressed, stateSelected, stateSensitive, stateShowing = 4, 7, 8, 10, 12, 20, 23, 24, 25

	accessible = "org.a11y.atspi.Accessible"
	pressing   = 1 // by its first action
	choosing   = 2 // by what holds it
)

// ref names a thing of a program on the bus.
type ref struct {
	Bus  string
	Path dbus.ObjectPath
}

// element is one thing in a window while it is being worked with.
type element struct {
	Thing
	parent   *element
	area     rect
	terminal bool
	page     bool // a page of the web

	ref      ref
	number   int // among those that its parent holds
	children []*element
	has      []string // the interfaces that it can be worked by
}

func (e *element) can(what string) bool { return slices.Contains(e.has, "org.a11y.atspi."+what) }

// letGo has nothing to do here. What is read is only words.
func letGo([]*element) {}

// answerWithin is for how long a program is waited for before it counts as hung.
const answerWithin = 5 * time.Second

func (a *automation) ask(ctx context.Context, r ref, method string, args ...any) *dbus.Call {
	return a.bus.Object(r.Bus, r.Path).GoWithContext(ctx, method, 0, nil, args...)
}

// got waits for a call and stores what came of it. Something that a program does not know stays empty.
func got(call *dbus.Call, into ...any) error {
	<-call.Done
	return call.Store(into...)
}

// openBus connects to the bus by which programs tell what is in their windows. It starts with the first that asks for it.
func openBus(session *dbus.Conn) (*dbus.Conn, error) {
	var address string
	if err := session.Object("org.a11y.Bus", "/org/a11y/bus").Call("org.a11y.Bus.GetAddress", 0).Store(&address); err != nil {
		return nil, err
	}
	return dbus.Connect(address)
}

// frameOf finds what a program tells of one of its windows. There is none if it tells nothing of itself.
func (a *automation) frameOf(ctx context.Context, w Window) (ref, bool) {
	var programs []ref
	if got(a.ask(ctx, ref{"org.a11y.atspi.Registry", "/org/a11y/atspi/accessible/root"}, accessible+".GetChildren"), &programs) != nil {
		return ref{}, false
	}
	bus := ref{"org.freedesktop.DBus", "/org/freedesktop/DBus"}
	pids := make([]*dbus.Call, len(programs))
	for i, p := range programs {
		pids[i] = a.ask(ctx, bus, "org.freedesktop.DBus.GetConnectionUnixProcessID", p.Bus)
	}
	var frames []ref
	for i, p := range programs {
		var pid uint32
		var held []ref
		if got(pids[i], &pid) == nil && pid == w.pid && got(a.ask(ctx, p, accessible+".GetChildren"), &held) == nil {
			frames = append(frames, held...)
		}
	}
	names := make([]*dbus.Call, len(frames))
	for i, f := range frames {
		names[i] = a.property(ctx, f, "Name")
	}
	for i, f := range frames {
		var name dbus.Variant
		if got(names[i], &name) == nil && name.Value() == w.Title {
			return f, true
		}
	}
	if len(frames) == 1 {
		return frames[0], true
	}
	return ref{}, false
}

func (a *automation) property(ctx context.Context, r ref, name string) *dbus.Call {
	return a.ask(ctx, r, "org.freedesktop.DBus.Properties.Get", accessible, name)
}

// read gives all that shows in a window, what holds others before those. A program that tells nothing of itself has only its window.
func (a *automation) read(w Window) ([]*element, error) {
	ctx, cancel := context.WithTimeout(context.Background(), answerWithin)
	defer cancel()
	p, err := a.pane(w.ID)
	if err != nil {
		return nil, err
	}
	root := &element{Thing: Thing{Kind: lang.Say("창"), Name: w.Title, id: "window"}, area: p.at}
	frame, ok := a.frameOf(ctx, w)
	if !ok {
		return []*element{root}, nil
	}
	root.ref = frame
	in := places{point{p.at.left - p.inset.x, p.at.top - p.inset.y}, 1}
	var whole box
	if got(a.extents(ctx, frame), &whole) == nil {
		near := func(width int32) bool { return abs(whole.Width*in.unit-width) <= 1 }
		for ; in.unit <= 3; in.unit++ { // On a fine screen some programs count in steps of two or three pixels.
			if near(p.full) {
				break
			}
			if near(p.at.right - p.at.left) { // It does not count the shadow that it draws.
				in.from = point{p.at.left, p.at.top}
				break
			}
		}
		if in.unit > 3 {
			in.unit = 1
		}
	}
	count := 1
	for level := []*element{root}; len(level) > 0 && count < mostElements; {
		if level = a.below(ctx, level, in); ctx.Err() != nil {
			return nil, lang.Errorf("그 앱이 응답하지 않는다")
		}
		count += len(level)
	}
	return inOrder(root, nil), nil
}

func abs(n int32) int32 { return max(n, -n) }

// inOrder gives things in the order in which a person reads them.
func inOrder(e *element, all []*element) []*element {
	all = append(all, e)
	for _, child := range e.children {
		all = inOrder(child, all)
	}
	return all
}

type box struct{ X, Y, Width, Height int32 }

// places is from where on the screen, and in steps of how many pixels, a program counts.
type places struct {
	from point
	unit int32
}

// extents asks where a thing is within its window.
func (a *automation) extents(ctx context.Context, r ref) *dbus.Call {
	const ofWindow = uint32(1)
	return a.ask(ctx, r, "org.a11y.atspi.Component.GetExtents", ofWindow)
}

// below reads what the things of a level hold and show. All is asked at once, for each answer takes its time.
func (a *automation) below(ctx context.Context, level []*element, in places) (next []*element) {
	held := make([]*dbus.Call, len(level))
	for i, e := range level {
		held[i] = a.ask(ctx, e.ref, accessible+".GetChildren")
	}
	for i, e := range level {
		var children []ref
		if got(held[i], &children) != nil {
			continue
		}
		for n, r := range children[:min(len(children), mostElements)] {
			next = append(next, &element{parent: e, ref: r, number: n})
		}
	}
	asked := make([]questions, len(next))
	for i, e := range next {
		asked[i] = a.about(ctx, e.ref)
	}
	shown := next[:0]
	for i, e := range next {
		if e.learn(asked[i], in) {
			shown = append(shown, e)
		}
	}
	a.words(ctx, shown)
	for _, e := range shown {
		e.parent.children = append(e.parent.children, e)
	}
	return shown
}

// questions are what is asked of a thing.
type questions struct{ name, role, kind, state, has, place *dbus.Call }

func (a *automation) about(ctx context.Context, r ref) questions {
	return questions{a.property(ctx, r, "Name"), a.ask(ctx, r, accessible+".GetRole"), a.ask(ctx, r, accessible+".GetLocalizedRoleName"),
		a.ask(ctx, r, accessible+".GetState"), a.ask(ctx, r, accessible+".GetInterfaces"), a.extents(ctx, r)}
}

// learn takes the answers, and tells whether the thing shows.
func (e *element) learn(q questions, in places) bool {
	var name dbus.Variant
	var role uint32
	var states []uint32
	var place box
	errs := errors.Join(got(q.name, &name), got(q.role, &role), got(q.kind, &e.Kind), got(q.state, &states), got(q.has, &e.has))
	is := func(state int) bool { return isIn(states, state) }
	if errs != nil || !is(stateShowing) {
		return false
	}
	e.id = e.ref.Bus + string(e.ref.Path)
	e.Name, _ = name.Value().(string)
	e.Name = strings.TrimSpace(e.Name)
	e.takes(role, is)
	if got(q.place, &place) == nil && place.Width > 0 && place.Height > 0 {
		left, top := in.from.x+place.X*in.unit, in.from.y+place.Y*in.unit
		e.area = rect{left, top, left + place.Width*in.unit, top + place.Height*in.unit}
	}
	return true
}

func isIn(states []uint32, state int) bool {
	return state/32 < len(states) && states[state/32]>>(state%32)&1 != 0
}

// takes tells what can be done with a thing, by its role and what is so of it now.
func (e *element) takes(role uint32, is func(int) bool) {
	among := func(roles ...uint32) bool { return slices.Contains(roles, role) }
	e.terminal, e.page = role == roleTerminal, role == roleDocumentWeb
	e.Secret, e.Picks = role == rolePassword, role == rolePick
	e.Off = !is(stateSensitive) && !is(stateEnabled)
	e.On = slices.ContainsFunc([]int{stateChecked, stateSelected, statePressed, stateExpanded}, is)
	e.Text = is(stateEditable) || among(roleEntry, rolePassword, roleText, roleDocumentText)
	e.Writes = e.can("EditableText") && is(stateEditable)
	e.idle = among(roleFiller, roleIcon, roleImage, roleLabel, rolePanel, roleParagraph, roleSection, roleGrouping, roleStatic)
	if among(roleListItem, roleTab, roleCell, roleTreeItem) { // To act on one of several can mean to open it, which takes a person two presses.
		if e.parent.can("Selection") {
			e.how = choosing
		}
		return
	}
	if e.can("Action") && !e.Text && !e.idle && !among(roleDocumentWeb, roleDocumentFrame) {
		e.how = pressing
	}
}

// words reads what is written in fields and texts, but in none that is for a password.
func (a *automation) words(ctx context.Context, all []*element) {
	asked := map[*element]*dbus.Call{}
	for _, e := range all {
		if e.Text && !e.Secret && e.can("Text") {
			asked[e] = a.ask(ctx, e.ref, "org.a11y.atspi.Text.GetText", int32(0), int32(-1))
		}
	}
	for e, call := range asked {
		_ = got(call, &e.Value) // Without it the thing is known by its name.
	}
}

// readAwake reads a window. A program made of web pages tells what is in them only once it is asked for attributes, as a screen reader
// asks, and needs a moment then.
func (a *automation) readAwake(ctx context.Context, w Window) ([]*element, error) {
	all, err := a.read(w)
	if err != nil || all[0].ref.Bus == "" || slices.ContainsFunc(all, func(e *element) bool { return e.page }) {
		return all, err
	}
	var toolkit dbus.Variant
	root := ref{all[0].ref.Bus, "/org/a11y/atspi/accessible/root"}
	if got(a.ask(ctx, root, "org.freedesktop.DBus.Properties.Get", "org.a11y.atspi.Application", "ToolkitName"), &toolkit) != nil || toolkit.Value() != "Chromium" {
		return all, nil
	}
	for _, e := range all {
		var attributes map[string]string
		_ = got(a.ask(ctx, e.ref, accessible+".GetAttributes"), &attributes)
	}
	for began := time.Now(); time.Since(began) < 3*time.Second && ctx.Err() == nil && !slices.ContainsFunc(all, func(e *element) bool { return e.page }); {
		time.Sleep(100 * time.Millisecond)
		if all, err = a.read(w); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// press works a thing as a press would.
func (a *automation) press(e *element) error {
	ctx, cancel := context.WithTimeout(context.Background(), answerWithin)
	defer cancel()
	var did bool
	call := a.ask(ctx, e.ref, "org.a11y.atspi.Action.DoAction", int32(0))
	if e.how == choosing {
		call = a.ask(ctx, e.parent.ref, "org.a11y.atspi.Selection.SelectChild", int32(e.number))
	}
	if err := got(call, &did); err != nil {
		if errors.Is(err, context.DeadlineExceeded) { // It opened something and answers when that closes.
			return nil
		}
		return err
	}
	if !did {
		return lang.Errorf("앱이 누르기를 받지 않았다. front를 true로 해서 다시 한다")
	}
	return nil
}

func (a *automation) write(e *element, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), answerWithin)
	defer cancel()
	var did bool
	if err := got(a.ask(ctx, e.ref, "org.a11y.atspi.EditableText.SetTextContents", text), &did); err != nil {
		return err
	}
	if !did {
		return lang.Errorf("앱이 글을 받지 않았다. front를 true로 해서 다시 한다")
	}
	return nil
}

// pick chooses what is named so in a list that opens. What it holds is told also while it is closed, though it does not show.
func (a *automation) pick(e *element, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), answerWithin)
	defer cancel()
	type choice struct {
		ref
		in     ref
		number int
	}
	var names []string
	for level := []choice{{ref: e.ref}}; len(level) > 0; {
		var next []choice
		for _, c := range level {
			var children []ref
			_ = got(a.ask(ctx, c.ref, accessible+".GetChildren"), &children) // It holds nothing then.
			for n, r := range children {
				next = append(next, choice{r, c.ref, n})
			}
		}
		for _, c := range next {
			var called dbus.Variant
			_ = got(a.property(ctx, c.ref, "Name"), &called) // It cannot be meant then.
			if called.Value() == name {
				return a.choose(ctx, []ref{e.ref, c.in}, c.number, c.ref)
			}
			if other, _ := called.Value().(string); other != "" {
				names = append(names, other)
			}
		}
		level = next
	}
	return notThere(names)
}

// choose has one of several things chosen by what holds them, or acts on it where that cannot. A menu says that it chose, but nothing
// comes of that, so the field that opens it is asked first and the menu last.
func (a *automation) choose(ctx context.Context, by []ref, number int, r ref) error {
	did, err := false, error(nil)
	for _, call := range []func() *dbus.Call{
		func() *dbus.Call { return a.ask(ctx, by[0], "org.a11y.atspi.Selection.SelectChild", int32(number)) },
		func() *dbus.Call { return a.ask(ctx, r, "org.a11y.atspi.Action.DoAction", int32(0)) },
		func() *dbus.Call { return a.ask(ctx, by[1], "org.a11y.atspi.Selection.SelectChild", int32(number)) },
	} {
		if err = got(call(), &did); err == nil && did {
			return nil
		}
	}
	return errors.Join(lang.Errorf("앱이 누르기를 받지 않았다. front를 true로 해서 다시 한다"), err)
}

// focus has a thing get the keys once its window is in front.
func (a *automation) focus(e *element) {
	ctx, cancel := context.WithTimeout(context.Background(), answerWithin)
	defer cancel()
	var states []uint32
	if got(a.ask(ctx, e.ref, accessible+".GetState"), &states) == nil && isIn(states, stateFocused) { // To get it again selects all that is written in a field.
		return
	}
	var did bool
	_ = got(a.ask(ctx, e.ref, "org.a11y.atspi.Component.GrabFocus"), &did) // Then they go to what had them last.
}
