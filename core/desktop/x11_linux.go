package desktop

import (
	"bytes"
	"encoding/binary"
	"image"
	"io"
	"slices"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/composite"
	"github.com/jezek/xgb/screensaver"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"

	"github.com/almightie0214/igor-theora/core/lang"
)

// x11 is a desktop where any program may see and work the others.
type x11 struct {
	conn  *xgb.Conn
	root  xproto.Window
	atoms map[string]xproto.Atom
	ended atomic.Bool
}

func openX11() (screen, error) {
	xgb.Logger.SetOutput(io.Discard) // What goes wrong comes back as an error too.
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, lang.Errorf("X11 화면에 연결하지 못함: %w", err)
	}
	x := &x11{conn: conn, root: xproto.Setup(conn).DefaultScreen(conn).Root, atoms: map[string]xproto.Atom{}}
	for _, start := range []func(*xgb.Conn) error{composite.Init, xtest.Init, screensaver.Init} {
		if err := start(conn); err != nil {
			conn.Close()
			return nil, lang.Errorf("X11 화면에 필요한 기능이 없음: %w", err)
		}
	}
	if _, err := composite.QueryVersion(conn, 0, 4).Reply(); err != nil {
		conn.Close()
		return nil, lang.Errorf("X11 화면에 필요한 기능이 없음: %w", err)
	}
	go func() { // Everybody is told of a changed keyboard, and what is not taken holds up the answers.
		for {
			if event, err := conn.WaitForEvent(); event == nil && err == nil {
				x.ended.Store(true)
				return
			}
		}
	}()
	return x, nil
}

func (x *x11) gone() bool { return x.ended.Load() }

func (x *x11) atom(name string) xproto.Atom {
	if a, ok := x.atoms[name]; ok {
		return a
	}
	r, err := xproto.InternAtom(x.conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	x.atoms[name] = r.Atom
	return r.Atom
}

// prop gives what a window has written on it, or nothing.
func (x *x11) prop(w xproto.Window, name string) []byte {
	r, err := xproto.GetProperty(x.conn, false, w, x.atom(name), xproto.GetPropertyTypeAny, 0, 1<<16).Reply()
	if err != nil {
		return nil
	}
	return r.Value
}

func (x *x11) numbers(w xproto.Window, name string) (all []uint32) {
	for raw := x.prop(w, name); len(raw) >= 4; raw = raw[4:] {
		all = append(all, binary.LittleEndian.Uint32(raw))
	}
	return all
}

func (x *x11) has(w xproto.Window, name, value string) bool {
	return slices.Contains(x.numbers(w, name), uint32(x.atom(value)))
}

func (x *x11) panes() (all []pane, err error) {
	tree, err := xproto.QueryTree(x.conn, x.root).Reply()
	if err != nil {
		return nil, err
	}
	for _, w := range slices.Backward(tree.Children) { // Menus are not known to what manages the windows.
		look, err := xproto.GetWindowAttributes(x.conn, w).Reply()
		if err != nil || !look.OverrideRedirect || look.MapState != xproto.MapStateViewable || len(x.prop(w, "_NET_WM_PID")) == 0 {
			continue
		}
		if p, ok := x.pane(w); ok {
			p.popup = true
			all = append(all, p)
		}
	}
	for _, id := range slices.Backward(x.numbers(x.root, "_NET_CLIENT_LIST_STACKING")) {
		w := xproto.Window(id)
		if !x.here(w) {
			continue
		}
		if p, ok := x.pane(w); ok {
			p.hidden = x.has(w, "_NET_WM_STATE", "_NET_WM_STATE_HIDDEN")
			all = append(all, p)
		}
	}
	return all, nil
}

// here tells whether a window is of a program, and on the desktop that the person has before them.
func (x *x11) here(w xproto.Window) bool {
	for _, kind := range []string{"_NET_WM_WINDOW_TYPE_DOCK", "_NET_WM_WINDOW_TYPE_DESKTOP"} {
		if x.has(w, "_NET_WM_WINDOW_TYPE", kind) {
			return false
		}
	}
	on, now := x.numbers(w, "_NET_WM_DESKTOP"), x.numbers(x.root, "_NET_CURRENT_DESKTOP")
	const every = 0xffffffff
	return len(on) == 0 || len(now) == 0 || on[0] == now[0] || on[0] == every
}

func (x *x11) pane(w xproto.Window) (pane, bool) {
	size, err := xproto.GetGeometry(x.conn, xproto.Drawable(w)).Reply()
	if err != nil {
		return pane{}, false
	}
	at, err := xproto.TranslateCoordinates(x.conn, w, x.root, 0, 0).Reply()
	if err != nil {
		return pane{}, false
	}
	p := pane{Window: Window{ID: int(w), Title: string(x.prop(w, "_NET_WM_NAME"))}}
	if p.Title == "" {
		p.Title = string(x.prop(w, "WM_NAME"))
	}
	left, top := int32(at.DstX), int32(at.DstY)
	p.full = int32(size.Width)
	p.at = rect{left, top, left + p.full, top + int32(size.Height)}
	grow := func(sides []uint32, by int32) { // left, right, top, bottom
		if len(sides) == 4 {
			p.at = rect{p.at.left - by*int32(sides[0]), p.at.top - by*int32(sides[2]), p.at.right + by*int32(sides[1]), p.at.bottom + by*int32(sides[3])}
		}
	}
	grow(x.numbers(w, "_NET_FRAME_EXTENTS"), 1)  // the title bar around it
	grow(x.numbers(w, "_GTK_FRAME_EXTENTS"), -1) // the shadow that it draws itself
	p.inset = point{p.at.left - left, p.at.top - top}
	if p.at.right-p.at.left < 8 || p.at.bottom-p.at.top < 8 {
		return pane{}, false
	}
	if pid := x.numbers(w, "_NET_WM_PID"); len(pid) > 0 {
		p.pid = pid[0]
	}
	var class string
	if names := bytes.Split(x.prop(w, "WM_CLASS"), []byte{0}); len(names) > 1 {
		class = string(names[1])
	}
	p.Name = class
	p.named(class)
	return p, true
}

func (x *x11) front() int {
	if id := x.numbers(x.root, "_NET_ACTIVE_WINDOW"); len(id) > 0 {
		return int(id[0])
	}
	return 0
}

// topOf gives the window that a window with its title bar is in.
func (x *x11) topOf(w xproto.Window) xproto.Window {
	for {
		tree, err := xproto.QueryTree(x.conn, w).Reply()
		if err != nil || tree.Parent == x.root || tree.Parent == 0 {
			return w
		}
		w = tree.Parent
	}
}

func (x *x11) under(p point) int {
	r, err := xproto.TranslateCoordinates(x.conn, x.root, x.root, int16(p.x), int16(p.y)).Reply()
	if err != nil || r.Child == 0 {
		return 0
	}
	all, _ := x.panes() // Then nothing is there.
	for _, o := range all {
		if x.topOf(xproto.Window(o.ID)) == r.Child {
			return o.ID
		}
	}
	return 0
}

func (x *x11) capture(p pane) (*image.RGBA, error) {
	top := x.topOf(xproto.Window(p.ID))
	if err := composite.RedirectWindowChecked(x.conn, top, composite.RedirectAutomatic).Check(); err != nil {
		return nil, err
	}
	defer composite.UnredirectWindow(x.conn, top, composite.RedirectAutomatic)
	owner, err := xproto.GetSelectionOwner(x.conn, x.atom("_NET_WM_CM_S"+itoa(x.conn.DefaultScreen))).Reply()
	if err != nil {
		return nil, err
	}
	if owner.Owner == 0 { // Nobody kept what is covered, so the program draws it now.
		time.Sleep(250 * time.Millisecond)
	}
	size, err := xproto.GetGeometry(x.conn, xproto.Drawable(top)).Reply()
	if err != nil {
		return nil, err
	}
	pixmap, err := xproto.NewPixmapId(x.conn)
	if err != nil {
		return nil, err
	}
	if err := composite.NameWindowPixmapChecked(x.conn, top, pixmap).Check(); err != nil {
		return nil, err
	}
	defer xproto.FreePixmap(x.conn, pixmap)
	width, height := int(size.Width+2*size.BorderWidth), int(size.Height+2*size.BorderWidth)
	raw, err := xproto.GetImage(x.conn, xproto.ImageFormatZPixmap, xproto.Drawable(pixmap), 0, 0, uint16(width), uint16(height), ^uint32(0)).Reply()
	if err != nil {
		return nil, err
	}
	if len(raw.Data) < width*height*4 {
		return nil, lang.Errorf("화면의 색 깊이가 %d비트라 읽을 수 없다", raw.Depth)
	}
	return cropped(raw.Data, width, height, width*4, point{p.at.left - int32(size.X), p.at.top - int32(size.Y)}, p.at), nil
}

// cropped takes a window out of what was drawn, blue first, from a place of it.
func cropped(raw []byte, width, height, stride int, from point, at rect) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, int(at.right-at.left), int(at.bottom-at.top)))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			fx, fy := x+int(from.x), y+int(from.y)
			if fx < 0 || fx >= width || fy < 0 || fy >= height {
				continue
			}
			from, to := raw[fy*stride+fx*4:], out.Pix[out.PixOffset(x, y):]
			to[0], to[1], to[2], to[3] = from[2], from[1], from[0], 255
		}
	}
	return out
}

// tell asks what manages the windows for something, as a taskbar does.
func (x *x11) tell(w xproto.Window, what string, data ...uint32) error {
	const taskbar = 2
	event := xproto.ClientMessageEvent{Format: 32, Window: w, Type: x.atom(what),
		Data: xproto.ClientMessageDataUnionData32New(append(append([]uint32{taskbar}, data...), make([]uint32, 4-len(data))...))}
	return xproto.SendEventChecked(x.conn, false, x.root, xproto.EventMaskSubstructureRedirect|xproto.EventMaskSubstructureNotify, string(event.Bytes())).Check()
}

func (x *x11) raise(id int) error { return x.tell(xproto.Window(id), "_NET_ACTIVE_WINDOW") }
func (x *x11) show(id int) error {
	return xproto.MapWindowChecked(x.conn, xproto.Window(id)).Check()
}

func (x *x11) back(id int, above []int, focus int) error {
	if len(above) > 0 {
		if err := x.tell(xproto.Window(id), "_NET_RESTACK_WINDOW", uint32(above[len(above)-1]), xproto.StackModeBelow); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
		order := x.numbers(x.root, "_NET_CLIENT_LIST_STACKING")
		if i := slices.Index(order, uint32(id)); i < 0 || i+1 == len(order) || order[i+1] != uint32(above[len(above)-1]) { // Openbox puts it behind all.
			if err := x.tell(xproto.Window(id), "_NET_RESTACK_WINDOW", 0, xproto.StackModeAbove); err != nil {
				return err
			}
			for _, over := range slices.Backward(above) {
				if err := x.tell(xproto.Window(over), "_NET_RESTACK_WINDOW", 0, xproto.StackModeAbove); err != nil {
					return err
				}
			}
		}
	}
	if focus == 0 {
		return nil
	}
	return x.raise(focus)
}

func (x *x11) cursor() (point, error) {
	r, err := xproto.QueryPointer(x.conn, x.root).Reply()
	if err != nil {
		return point{}, err
	}
	return point{int32(r.RootX), int32(r.RootY)}, nil
}

func (x *x11) held() bool {
	r, err := xproto.QueryPointer(x.conn, x.root).Reply()
	const modifiers = xproto.ModMaskShift | xproto.ModMaskControl | xproto.ModMask1 | xproto.ModMask4
	const buttons = xproto.KeyButMaskButton1 | xproto.KeyButMaskButton2 | xproto.KeyButMaskButton3
	return err != nil || r.Mask&(modifiers|buttons) != 0
}

func (x *x11) idle() (time.Duration, error) {
	r, err := screensaver.QueryInfo(x.conn, xproto.Drawable(x.root)).Reply()
	if err != nil {
		return 0, err
	}
	return time.Duration(r.MsSinceUserInput) * time.Millisecond, nil
}

func (x *x11) fake(kind, detail byte, p point) error {
	return xtest.FakeInputChecked(x.conn, kind, detail, 0, x.root, int16(p.x), int16(p.y), 0).Check()
}

func (x *x11) move(p point) error { return x.fake(xproto.MotionNotify, 0, p) }

func (x *x11) button(which byte, times int) error {
	for range times {
		for _, kind := range []byte{xproto.ButtonPress, xproto.ButtonRelease} {
			if err := x.fake(kind, which, point{}); err != nil {
				return err
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func (x *x11) click(times int) error {
	button := byte(1)
	if order, err := xproto.GetPointerMapping(x.conn).Reply(); err == nil { // of a left-handed person
		button = byte(slices.Index(order.Map, 1) + 1)
	}
	return x.button(max(button, 1), times)
}

func (x *x11) wheel(up bool) error {
	const notches = 5
	if up {
		return x.button(4, notches)
	}
	return x.button(5, notches)
}

// keyboard gives what every key means.
func (x *x11) keyboard() (first, each int, syms []xproto.Keysym, err error) {
	setup := xproto.Setup(x.conn)
	r, err := xproto.GetKeyboardMapping(x.conn, setup.MinKeycode, byte(int(setup.MaxKeycode)-int(setup.MinKeycode)+1)).Reply()
	if err != nil {
		return 0, 0, nil, err
	}
	return int(setup.MinKeycode), int(r.KeysymsPerKeycode), r.Keysyms, nil
}

func (x *x11) stroke(code byte) error {
	if err := x.fake(xproto.KeyPress, code, point{}); err != nil {
		return err
	}
	return x.fake(xproto.KeyRelease, code, point{})
}

func (x *x11) chord(keys []uint32) (err error) {
	first, each, syms, err := x.keyboard()
	if err != nil {
		return err
	}
	var codes []byte
	for _, key := range keys {
		i := slices.Index(syms, xproto.Keysym(key))
		if i < 0 {
			return lang.Errorf("이 키보드 배열에 없는 키다")
		}
		codes = append(codes, byte(first+i/each))
	}
	var down []byte
	defer func() {
		for _, code := range slices.Backward(down) { // No key stays down, whatever went wrong.
			if up := x.fake(xproto.KeyRelease, code, point{}); err == nil {
				err = up
			}
		}
	}()
	for _, code := range codes {
		if err := x.fake(xproto.KeyPress, code, point{}); err != nil {
			return err
		}
		down = append(down, code)
	}
	return nil
}

// words types what may be on no key. Keys that mean nothing get to mean its letters for as long as that takes.
func (x *x11) words(text string) (err error) {
	first, each, syms, err := x.keyboard()
	if err != nil {
		return err
	}
	var spare []byte
	for i := 0; i+each <= len(syms); i += each {
		if !slices.ContainsFunc(syms[i:i+each], func(s xproto.Keysym) bool { return s != 0 }) {
			spare = append(spare, byte(first+i/each))
		}
	}
	if len(spare) == 0 {
		return lang.Errorf("키보드 배열에 글을 넣을 빈 키가 없다")
	}
	mean := func(code byte, sym uint32) error {
		return xproto.ChangeKeyboardMappingChecked(x.conn, 1, xproto.Keycode(code), byte(each), slices.Repeat([]xproto.Keysym{xproto.Keysym(sym)}, each)).Check()
	}
	const settle = 60 * time.Millisecond // Programs read the keyboard again when it changed.
	var used int
	defer func() {
		time.Sleep(settle)
		for _, code := range spare[:used] {
			if undone := mean(code, 0); err == nil {
				err = undone
			}
		}
	}()
	for rest := []rune(text); len(rest) > 0; {
		on := map[rune]byte{}
		n := 0
		for ; n < len(rest); n++ {
			if _, ok := on[rest[n]]; ok {
				continue
			}
			if len(on) == len(spare) {
				break
			}
			code := spare[len(on)]
			const unicode = 0x01000000
			if err := mean(code, unicode|uint32(rest[n])); err != nil {
				return err
			}
			on[rest[n]] = code
			used = max(used, len(on))
		}
		time.Sleep(settle)
		for _, r := range rest[:n] {
			if err := x.stroke(on[r]); err != nil {
				return err
			}
			time.Sleep(4 * time.Millisecond)
		}
		if rest = rest[n:]; len(rest) > 0 {
			time.Sleep(settle)
		}
	}
	return nil
}
