package desktop

import (
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// hears tells what a window takes from messages of its own, which need neither the cursor nor the focus of the person. One that does not
// take them says nothing of it, so only what was seen to is here: WPF and programs from the Store go by where the cursor is.
type hears struct{ press, twice, keys, web bool }

// hearing tells what the window takes where an element is.
func (s *Sight) hearing(e *element) hears {
	class := classOf(uintptr(s.ID))
	switch {
	case strings.HasPrefix(class, "Chrome_WidgetWin_"):
		return hears{true, true, true, true}
	case class == "ApplicationFrameWindow", class == "WinUIDesktopWin32WindowClass": // They only hold what is made in another way.
		return hears{}
	case e.framework == "WinForm", strings.HasPrefix(class, "WindowsForms"):
		return hears{press: true, keys: true} // At the second press it asks whether the cursor is there.
	case e.framework == "Win32":
		return hears{press: true, twice: true, keys: true}
	}
	return hears{}
}

func post(h, message, w, l uintptr) {
	user32.NewProc("PostMessageW").Call(h, message, w, l)
	time.Sleep(15 * time.Millisecond)
}

// on gives where a place of the picture is on the screen.
func (s *Sight) on(x, y int) point {
	at := boundsOf(uintptr(s.ID))
	return point{at.left + int32(float64(x)*s.scale), at.top + int32(float64(y)*s.scale)}
}

// pressByMessage tells what is at a place of the screen that it was pressed there. A web page counts the presses itself, and others are
// told which is the second.
func (s *Sight) pressByMessage(p point, twice, web bool) {
	h := uintptr(s.ID)
	inside := func(h uintptr) point {
		in := p
		user32.NewProc("ScreenToClient").Call(h, uintptr(unsafe.Pointer(&in)))
		return in
	}
	for {
		in := inside(h)
		const seen = 1 | 2 | 4 // not those that are hidden, off or see-through
		child, _, _ := user32.NewProc("ChildWindowFromPointEx").Call(h, *(*uintptr)(unsafe.Pointer(&in)), seen)
		if child == 0 || child == h {
			break
		}
		h = child
	}
	const moved, down, up, again, held = 0x200, 0x201, 0x202, 0x203, 1
	in := inside(h)
	at := uintptr(uint32(in.y)<<16 | uint32(in.x)&0xffff)
	post(h, moved, 0, at)
	send := func(messages ...uintptr) {
		for _, m := range messages {
			with := uintptr(0)
			if m != up {
				with = held
			}
			user32.NewProc("PostMessageW").Call(h, m, with, at)
		}
	}
	switch {
	case !twice:
		send(down, up)
	case web: // It tells itself between two presses where the cursor is, and then the second is a first one. All at once leaves no time for that.
		send(down, up, down, up)
	default:
		send(down, up, again, up)
	}
	taken(h)
}

// own gives the window that an element has to itself within that of its program, or shares with those around it, and 0 if there is none.
func (s *Sight) own(e *element) uintptr {
	for ; e.parent != nil; e = e.parent {
		if e.handle != 0 && e.handle != uintptr(s.ID) {
			return e.handle
		}
	}
	return 0
}

// listener gives the window that keys for an element go to, or 0 if they would get nowhere.
func (s *Sight) listener(e *element) uintptr {
	top := uintptr(s.ID)
	if own := s.own(e); own != 0 {
		return own
	}
	web := s.hearing(e).web
	switch { // What it is in has no window of its own.
	case e.parent == nil, e.focused:
	case web && e.Text: // Windows would bring the program to the front to give it the focus.
		s.pressByMessage(point{(e.area.left + e.area.right) / 2, (e.area.top + e.area.bottom) / 2}, false, web)
	default:
		_ = e.focus()
	}
	thread, _ := windows.GetWindowThreadProcessId(windows.HWND(top), nil)
	info := windows.GUIThreadInfo{Size: uint32(unsafe.Sizeof(windows.GUIThreadInfo{}))}
	if windows.GetGUIThreadInfo(thread, &info) == nil && info.Focus != 0 && rootOf(uintptr(info.Focus)) == top {
		return uintptr(info.Focus)
	}
	if web { // A page that lost the focus takes no keys.
		return 0
	}
	return top
}

// settle gives a window the focus among those of its own program, which leaves the person's where it is. A button of Windows that gets it
// only by being pressed can lose the press by that.
func settle(h uintptr) {
	if h == 0 {
		return
	}
	thread, _ := windows.GetWindowThreadProcessId(windows.HWND(h), nil)
	me, attach := uintptr(windows.GetCurrentThreadId()), user32.NewProc("AttachThreadInput")
	if ok, _, _ := attach.Call(me, uintptr(thread), 1); ok != 0 {
		user32.NewProc("SetFocus").Call(h)
		attach.Call(me, uintptr(thread), 0)
	}
}

// keysByMessage has a window get keys that are pressed together. It asks Windows whether Ctrl or Shift is down, which is told to its
// thread alone. It is false if that cannot be done.
func keysByMessage(h uintptr, keys []uint16) bool {
	if h == 0 || slices.Contains(keys, keyNames["alt"]) { // It belongs to the menu of the window in front.
		return false
	}
	thread, _ := windows.GetWindowThreadProcessId(windows.HWND(h), nil)
	me, attach := uintptr(windows.GetCurrentThreadId()), user32.NewProc("AttachThreadInput")
	if ok, _, _ := attach.Call(me, uintptr(thread), 1); ok == 0 {
		return false
	}
	defer attach.Call(me, uintptr(thread), 0)
	var was [256]byte
	state := func(proc string, keys *[256]byte) bool {
		ok, _, _ := user32.NewProc(proc).Call(uintptr(unsafe.Pointer(keys)))
		return ok != 0
	}
	if !state("GetKeyboardState", &was) {
		return false
	}
	held := was
	for _, k := range keys[:len(keys)-1] {
		held[k] = 0x80
		if k == keyNames["ctrl"] {
			held[0xa2] = 0x80 // the left one
		}
	}
	if !state("SetKeyboardState", &held) {
		return false
	}
	defer state("SetKeyboardState", &was)
	for _, stroke := range chord(keys...) {
		const down, up, once, ended = 0x100, 0x101, 1, 0xc0000001
		code, _, _ := user32.NewProc("MapVirtualKeyW").Call(uintptr(stroke.key), 0)
		message, how := uintptr(down), uintptr(once)
		if stroke.flags&keyUp != 0 {
			message, how = up, ended
		}
		post(h, message, uintptr(stroke.key), code<<16|how)
	}
	taken(h)
	return true
}

// typeByMessage has a window get words as if they were typed.
func typeByMessage(h uintptr, words string) bool {
	const letter = 0x102
	for _, unit := range utf16.Encode([]rune(strings.ReplaceAll(words, "\r\n", "\n"))) {
		if unit != '\n' {
			user32.NewProc("PostMessageW").Call(h, letter, uintptr(unit), 1)
			time.Sleep(time.Millisecond)
		} else if !keysByMessage(h, []uint16{Enter}) {
			return false
		}
	}
	taken(h)
	return true
}
