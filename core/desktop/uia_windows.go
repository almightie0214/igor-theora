package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

// object is a COM object, by its table of functions.
type object struct{ table *[64]uintptr }

// call does what the nth function of an object does.
//
//go:uintptrescapes
func (o *object) call(n int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.table[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return ole.NewError(hr)
	}
	return nil
}

// give calls a function whose last argument takes an object. There may be none though nothing went wrong.
//
//go:uintptrescapes
func (o *object) give(n int, args ...uintptr) (*object, error) {
	out := new(*object)
	err := o.call(n, append(args, uintptr(unsafe.Pointer(out)))...)
	return *out, err
}

func (o *object) release() {
	if o != nil {
		syscall.SyscallN(o.table[2], uintptr(unsafe.Pointer(o)))
	}
}

// What UI Automation numbers its properties and patterns with.
const (
	propID, propRect, propKind, propKindName, propName, propFocused, propEnabled = 30000, 30001, 30003, 30004, 30005, 30008, 30010
	propClass, propSecret, propHandle, propOffscreen, propFramework              = 30012, 30019, 30020, 30022, 30024
	propCanExpand, propCanInvoke, propCanScroll, propCanSelect                   = 30028, 30031, 30034, 30036
	propCanToggle, propCanWrite, propValue, propReadOnly                         = 30041, 30043, 30045, 30046
	propExpanded, propSelected, propToggled                                      = 30070, 30079, 30086

	patternInvoke, patternValue, patternScroll, patternExpand, patternSelect, patternToggle = 10000, 10002, 10004, 10005, 10010, 10015

	kindPick, kindEdit, kindDocument                     = 50003, 50004, 50030
	kindImage, kindText, kindCustom, kindGroup, kindPane = 50006, 50020, 50025, 50026, 50033
	kindListItem, kindTab, kindTreeItem, kindDataItem    = 50007, 50019, 50024, 50029
)

var (
	automationClass = ole.NewGUID("{E22AD333-B25F-460C-83D0-0581107395C9}")
	automation2     = ole.NewGUID("{34723AFF-0C9D-49D0-9896-7AB52DF8CD8A}")
	patterns        = map[int]*ole.GUID{
		patternInvoke: ole.NewGUID("{FB377FBE-8EA6-46D5-9C73-6499642D3059}"),
		patternValue:  ole.NewGUID("{A94CD8B1-0844-4CD6-9D2D-640537AB39E9}"),
		patternScroll: ole.NewGUID("{88F4D42A-E881-459D-A77C-73BBBB7E02DC}"),
		patternExpand: ole.NewGUID("{619BE086-1F4E-4EE4-BAFA-210128738730}"),
		patternSelect: ole.NewGUID("{A8EFA66A-0FDA-421A-9194-38021F3578EA}"),
		patternToggle: ole.NewGUID("{94CF8058-9B8D-4AB9-8BFD-4CD0A33C8C70}"),
	}
)

// automation reads what is in the windows of other programs, and works them.
type automation struct {
	uia   *object
	cache *object // what is read of a window at once, so that a program is asked one time and not for each element
}

// newAutomation needs a thread of its own that takes part in COM.
func newAutomation() (*automation, error) {
	const perMonitor = ^uintptr(3)
	user32.NewProc("SetThreadDpiAwarenessContext").Call(perMonitor) // Places are in pixels of the screen, not in what Windows makes up.
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		return nil, err
	}
	made, err := ole.CreateInstance(automationClass, automation2)
	if err != nil {
		return nil, err
	}
	a := &automation{uia: (*object)(unsafe.Pointer(made))}
	// Unless told not to, Windows gives the focus to whatever is worked, which takes it from the person.
	if err := a.uia.call(59, 0); err != nil {
		return nil, err
	}
	// A program that does not answer holds nothing up for longer, in milliseconds.
	for _, limit := range []int{61, 63} { // to connect, and for one answer
		if err := a.uia.call(limit, 5000); err != nil {
			return nil, err
		}
	}
	if a.cache, err = a.uia.give(20); err != nil {
		return nil, err
	}
	for _, prop := range []uintptr{propID, propRect, propKind, propKindName, propName, propFocused, propEnabled, propClass, propSecret, propHandle, propOffscreen, propFramework, propCanExpand, propCanInvoke,
		propCanScroll, propCanSelect, propCanToggle, propCanWrite, propValue, propReadOnly, propExpanded, propSelected, propToggled} {
		if err := a.cache.call(3, prop); err != nil {
			return nil, err
		}
	}
	const subtree = 7
	return a, a.cache.call(7, subtree)
}

// element is one thing in a window while it is being worked with.
type element struct {
	Thing
	on       *object
	parent   *element
	area     rect
	scroll   bool
	terminal bool
	// document tells that it is a page or a text and not a field.
	document bool
	// framework is what its program is made with, that of what holds it if it does not say.
	framework string
	// chosen tells that it is one of several of which some are chosen, and handle is its own window.
	chosen  bool
	handle  uintptr
	focused bool
}

// read gives all that shows in a window, what holds others before those. The caller lets go of them.
func (a *automation) read(w Window) ([]*element, error) {
	root, err := a.uia.give(10, uintptr(w.ID), uintptr(unsafe.Pointer(a.cache)))
	if err != nil || root == nil {
		return nil, refusedBy(fmt.Errorf("UI Automation: %w", err), w)
	}
	var all []*element
	var walk func(*object, *element) error
	walk = func(on *object, parent *element) error {
		e := describe(on)
		if e.parent = parent; e.framework == "" && parent != nil {
			e.framework = parent.framework
		}
		all = append(all, e)
		children, err := on.give(19)
		if err != nil || children == nil {
			return err
		}
		defer children.release()
		count := new(int32)
		if err := children.call(3, uintptr(unsafe.Pointer(count))); err != nil {
			return err
		}
		for i := range *count {
			if len(all) >= mostElements {
				return nil
			}
			child, err := children.give(4, uintptr(i))
			if err != nil {
				return err
			}
			if err := walk(child, e); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, nil); err != nil {
		letGo(all)
		return nil, refusedBy(fmt.Errorf("UI Automation: %w", err), w)
	}
	return all, nil
}

func letGo(all []*element) {
	for _, e := range all {
		e.on.release()
	}
}

func describe(on *object) *element {
	e := &element{on: on}
	e.id = fmt.Sprint(prop(on, propID))
	e.Kind, _ = prop(on, propKindName).(string)
	kind, _ := prop(on, propKind).(int32)
	e.Name, _ = prop(on, propName).(string)
	e.Name = strings.TrimSpace(e.Name)
	e.terminal = prop(on, propClass) == "TermControl"
	is := func(id int) bool { yes, _ := prop(on, id).(bool); return yes }
	e.focused = is(propFocused)
	e.Secret, e.Off, e.hidden = is(propSecret), !is(propEnabled), is(propOffscreen)
	e.Text = kind == kindEdit || kind == kindDocument
	e.framework, _ = prop(on, propFramework).(string)
	handle, _ := prop(on, propHandle).(int32)
	e.handle = uintptr(uint32(handle))
	e.document, e.Picks = kind == kindDocument, kind == kindPick
	e.chosen = slices.Contains([]int32{kindListItem, kindTab, kindTreeItem, kindDataItem}, kind)
	e.idle = slices.Contains([]int32{kindImage, kindText, kindCustom, kindGroup, kindPane}, kind)
	e.scroll = is(propCanScroll)
	e.how, e.On = pressing(on, e.chosen)
	if is(propCanWrite) {
		e.Writes = !is(propReadOnly)
		if !e.Secret {
			e.Value, _ = prop(on, propValue).(string)
		}
	}
	e.area = areaOf(on)
	return e
}

// pressing gives the pattern that a press at an element goes by, and whether it is on.
func pressing(on *object, chosen bool) (how int, yes bool) {
	is := func(id int) bool { yes, _ := prop(on, id).(bool); return yes }
	state := func(id int) int32 { state, _ := prop(on, id).(int32); return state }
	const open, holdsNothing = 1, 3
	switch {
	case chosen && is(propCanSelect): // To invoke it can mean to open it, which takes a person two presses.
		return patternSelect, is(propSelected)
	case is(propCanInvoke):
		return patternInvoke, false
	case is(propCanToggle):
		return patternToggle, state(propToggled) == 1
	case is(propCanSelect):
		return patternSelect, is(propSelected)
	case is(propCanExpand) && state(propExpanded) != holdsNothing:
		return patternExpand, state(propExpanded) == open
	}
	return 0, false
}

// areaOf gives where an element is on the screen, and an empty place for one that is nowhere.
func areaOf(on *object) rect {
	sides, _ := prop(on, propRect).([]any)
	var at [4]int32
	for i, side := range sides[:min(len(sides), len(at))] {
		value, _ := side.(float64)
		if math.IsInf(value, 0) || math.IsNaN(value) {
			return rect{}
		}
		at[i] = int32(math.Round(value))
	}
	return rect{at[0], at[1], at[0] + at[2], at[1] + at[3]}
}

// prop gives what was read of an element, or nil if it has no such thing.
func prop(on *object, id int) any {
	v := new(ole.VARIANT)
	if on.call(12, uintptr(id), uintptr(unsafe.Pointer(v))) != nil {
		return nil
	}
	defer v.Clear()
	if array := v.ToArray(); array != nil {
		return array.ToValueArray()
	}
	return v.Value()
}

// use calls a function of a pattern that an element has.
//
//go:uintptrescapes
func (e *element) use(pattern, n int, args ...uintptr) error {
	p, err := e.on.give(14, uintptr(pattern), uintptr(unsafe.Pointer(patterns[pattern])))
	if err != nil {
		return err
	}
	if p == nil {
		return ole.NewError(ole.E_NOINTERFACE)
	}
	defer p.release()
	return p.call(n, args...)
}

// press works an element as a press would.
func (e *element) press() error {
	n := 3
	if e.how == patternExpand && e.On {
		n = 4
	}
	return e.use(e.how, n)
}

func (e *element) write(text string) error {
	words := ole.SysAllocStringLen(text)
	defer ole.SysFreeString(words)
	return e.use(patternValue, 3, uintptr(unsafe.Pointer(words)))
}

// deaf tells that a program made in the old way is not told of what is chosen through UI Automation, though it shows.
func (e *element) deaf() bool { return e.framework == "Win32" || e.framework == "WinForm" }

// pick chooses what is named so in a list that opens.
func (e *element) pick(a *automation, w Window, name string) error {
	if e.deaf() && e.handle != 0 {
		return pickByMessage(e.handle, name)
	}
	if err := e.use(patternExpand, 3); err != nil {
		return err
	}
	all, err := a.read(w)
	if err != nil {
		return err
	}
	defer letGo(all)
	defer e.use(patternExpand, 4)
	var names []string
	for _, o := range all {
		if o.how != patternSelect || !o.in(e.id) {
			continue
		}
		if o.Name == name {
			return o.press()
		}
		names = append(names, o.Name)
	}
	return notThere(names)
}

// pickByMessage has a list of Windows choose, and tells its program as a press would.
func pickByMessage(h uintptr, name string) error {
	const count, textOf, lengthOf, choose = 0x146, 0x148, 0x149, 0x14e
	ask := func(to, message, w, l uintptr) int {
		answer := ^uintptr(0)
		const unlessHung = 2
		user32.NewProc("SendMessageTimeoutW").Call(to, message, w, l, unlessHung, 2000, uintptr(unsafe.Pointer(&answer)))
		return int(int32(answer))
	}
	var names []string
	for i := range max(0, ask(h, count, 0, 0)) {
		text := make([]uint16, max(0, ask(h, lengthOf, uintptr(i), 0))+1)
		ask(h, textOf, uintptr(i), uintptr(unsafe.Pointer(&text[0])))
		names = append(names, windows.UTF16ToString(text))
	}
	at := slices.Index(names, name)
	if at < 0 {
		return notThere(names)
	}
	ask(h, choose, uintptr(at), 0)
	const parent, id, command, changed, ends = 1, ^uintptr(11), 0x111, 1, 9
	owner, _, _ := user32.NewProc("GetAncestor").Call(h, parent)
	number, _, _ := user32.NewProc("GetWindowLongPtrW").Call(h, id)
	for _, what := range []uintptr{ends, changed} {
		ask(owner, command, what<<16|number&0xffff, h)
	}
	return nil
}

func (e *element) in(id string) bool {
	for ; e != nil; e = e.parent {
		if e.id == id {
			return true
		}
	}
	return false
}

// roll scrolls by a page.
func (e *element) roll(up bool) error {
	const back, none, on = 0, 2, 3
	by := uintptr(on)
	if up {
		by = back
	}
	return e.use(patternScroll, 3, none, by)
}

// focus has an element get the keys once its window is in front.
func (e *element) focus() error { return e.on.call(3) }
