package desktop

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/lang"
)

// quiet is for how long the person has to leave the keyboard and the mouse before anything is done. A program may come to the front by
// what is done, and would get what they type until they have theirs back.
const quiet, patience = 700 * time.Millisecond, 30 * time.Second

// ours is the last input that came from here and not from the person.
var ours uint32

// lastInput gives when the keyboard or the mouse was used last, in milliseconds since Windows started.
func lastInput() uint32 {
	info := struct{ size, at uint32 }{size: 8}
	user32.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&info)))
	return info.at
}

func pressed(key uintptr) bool {
	state, _, _ := user32.NewProc("GetAsyncKeyState").Call(key)
	return state&0x8000 != 0
}

// untilQuiet waits until the person does nothing.
func untilQuiet(ctx context.Context) error {
	now := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount")
	for began := time.Now(); time.Since(began) < patience; {
		at := lastInput()
		tick, _, _ := now.Call()
		held := slices.ContainsFunc([]uintptr{1, 2, 4, 0x10, 0x11, 0x12, 0x5b, 0x5c}, pressed) // the buttons, and Shift, Ctrl, Alt and Windows
		if !held && (at == ours || time.Duration(uint32(tick)-at)*time.Millisecond >= quiet) {
			return nil
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return ErrTyping
}

// act does something at a place of what a conversation saw, if that is still so. at is nil for what has no place, and do gets the
// window then.
func (d *Desk) act(ctx context.Context, conversation string, s *Sight, at *Thing, do func(*automation, *element) error) error {
	if err := d.hold(conversation); err != nil {
		return err
	}
	return d.do(ctx, func(a *automation) error {
		if err := untilQuiet(ctx); err != nil {
			return err
		}
		w, err := find(s.ID)
		if err != nil {
			return err
		}
		if w.pid != s.pid || w.App != s.App || w.Reach != s.Reach {
			return ErrMoved
		}
		h := uintptr(s.ID)
		if input := lastInput(); front() == h && input != s.when && input != ours {
			return ErrPerson
		}
		all, err := a.read(h)
		if err != nil {
			return refusedBy(err, w)
		}
		defer letGo(all)
		on := all[0]
		if at != nil {
			i := slices.IndexFunc(all, func(e *element) bool { // The title of a window may tell the time.
				return e.id == at.id && e.Kind == at.Kind && (e.Name == at.Name || e.parent == nil)
			})
			if now := boundsOf(h); i < 0 || int(now.right-now.left) != s.width || int(now.bottom-now.top) != s.height {
				return ErrMoved
			}
			on = all[i]
		}
		there := front()
		err = do(a, on)
		if kept := giveBack(w, there); err == nil {
			err = kept
		}
		return err
	})
}

// Press presses a place. inFront has it done with the mouse, with the window brought to the front for that long. Otherwise that is done only
// where nothing else gets to the program.
func (d *Desk) Press(ctx context.Context, conversation string, s *Sight, at Thing, x, y int, inFront, twice bool) error {
	return d.act(ctx, conversation, s, &at, func(a *automation, e *element) error {
		if e.Off {
			return lang.Errorf("지금은 누를 수 없게 꺼져 있다")
		}
		hears := s.hearing(e)
		switch {
		case inFront:
		case e.how != 0 && !twice && !(e.chosen && e.deaf()):
			if e.framework == "Win32" {
				settle(s.own(e))
			}
			err := e.press()
			if code, ok := err.(*ole.OleError); ok && uint32(code.Code()) == 0x80131505 { // It opened something and answers when that closes.
				return nil
			}
			return err
		case !twice && hears.press, twice && hears.twice:
			if e.chosen && e.deaf() {
				settle(s.own(e))
			}
			s.pressByMessage(s.on(x, y), twice, hears.web)
			return nil
		}
		return s.inFront(func() error {
			if twice {
				return s.mouse(x, y, 2)
			}
			return s.mouse(x, y, 1)
		})
	})
}

// Write puts words into a field in place of those there, or chooses what is named so. Where neither is known they go to where a press
// puts them.
func (d *Desk) Write(ctx context.Context, conversation string, s *Sight, at Thing, x, y int, inFront bool, words string) error {
	return d.act(ctx, conversation, s, &at, func(a *automation, e *element) error {
		all := []uint16{keyNames["ctrl"], 'A'}
		switch {
		case e.Picks:
			return e.pick(a, uintptr(s.ID), words)
		case e.Writes && !inFront:
			return e.write(words)
		case !inFront && s.hearing(e).keys && s.hearing(e).press:
			s.pressByMessage(s.on(x, y), false, s.hearing(e).web)
			h := s.listener(e)
			if e.Text && !(keysByMessage(h, all) && (words != "" || keysByMessage(h, []uint16{Delete}))) {
				break
			}
			if typeByMessage(h, words) {
				return nil
			}
		}
		return s.inFront(func() error {
			if err := s.mouse(x, y, 1); err != nil {
				return err
			}
			if e.Text {
				return send(append(chord(all...), typed(words)...))
			}
			return send(typed(words))
		})
	})
}

// Key presses keys, at a thing if one is given.
func (d *Desk) Key(ctx context.Context, conversation string, s *Sight, at *Thing, inFront bool, keys []uint16) error {
	return d.act(ctx, conversation, s, at, func(_ *automation, e *element) error {
		if !inFront && s.hearing(e).keys && keysByMessage(s.listener(e), keys) {
			return nil
		}
		return s.inFront(func() error {
			if e.parent != nil {
				if err := e.focus(); err != nil {
					return err
				}
			}
			return send(chord(keys...))
		})
	})
}

// Scroll turns what is at a place by a page.
func (d *Desk) Scroll(ctx context.Context, conversation string, s *Sight, at Thing, up bool) error {
	return d.act(ctx, conversation, s, &at, func(a *automation, e *element) error {
		for ; e != nil; e = e.parent {
			if e.scroll && e.roll(up) == nil {
				return nil
			}
		}
		return lang.Errorf("거기에는 굴릴 것이 없다")
	})
}

// inFront brings a window before the others for as long as something is done to it, and puts it back where it was.
func (s *Sight) inFront(do func() error) error {
	h := uintptr(s.ID)
	var cursor point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&cursor)))
	back := before(h)
	take(h)
	defer func() {
		taken(h)
		user32.NewProc("SetCursorPos").Call(uintptr(cursor.x), uintptr(cursor.y))
		ours = lastInput()
		back()
	}()
	for range 50 {
		if front() == h {
			time.Sleep(50 * time.Millisecond) // It draws itself first where it was covered.
			return do()
		}
		time.Sleep(10 * time.Millisecond)
	}
	return lang.Errorf("창을 앞으로 꺼내지 못했다")
}

// take gives a window the focus. Windows lets only the thread do that which has it, or the one that got the last input.
func take(h uintptr) bool {
	thread := func(h uintptr) uint32 { id, _ := windows.GetWindowThreadProcessId(windows.HWND(h), nil); return id }
	me, attach, set := windows.GetCurrentThreadId(), user32.NewProc("AttachThreadInput"), user32.NewProc("SetForegroundWindow")
	for try := range 20 {
		now := front()
		if now == h {
			return true
		}
		if try > 0 { // A key that no keyboard has makes the last input ours.
			send([]keystroke{{key: 0xe8}, {key: 0xe8, flags: keyUp}})
		}
		if of := thread(now); now != 0 && of != me {
			attach.Call(uintptr(me), uintptr(of), 1)
			set.Call(h)
			attach.Call(uintptr(me), uintptr(of), 0)
		} else {
			set.Call(h)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return front() == h
}

// giveBack watches for a while whether the program comes to the front, and gives the person back what they had there. If they went
// to the program themselves it stays.
func giveBack(w Window, there uintptr) error {
	if there == 0 || processOf(there) == w.pid || there == uintptr(w.ID) {
		return nil
	}
	mine := lastInput()
	for began := time.Now(); time.Since(began) < 400*time.Millisecond; time.Sleep(5 * time.Millisecond) {
		now := front()
		if now == there || now != uintptr(w.ID) && processOf(now) != w.pid {
			continue
		}
		if input := lastInput(); input != mine && input != ours {
			return nil
		}
		if !take(there) {
			return lang.Errorf("했지만 사람이 쓰던 창으로 초점을 돌려주지 못했다. 답에 적는다")
		}
		ours = lastInput()
		mine = ours
	}
	return nil
}

// mouse presses a place of the picture, once or twice.
func (s *Sight) mouse(x, y, times int) error {
	h := uintptr(s.ID)
	p := s.on(x, y)
	under, _, _ := user32.NewProc("WindowFromPoint").Call(*(*uintptr)(unsafe.Pointer(&p)))
	if rootOf(under) != h {
		return lang.Errorf("그 자리를 다른 창이 덮고 있거나 화면 밖이다")
	}
	if ok, _, err := user32.NewProc("SetCursorPos").Call(uintptr(p.x), uintptr(p.y)); ok == 0 {
		return err
	}
	down, up := uint32(2), uint32(4)
	const swapped = 23
	if yes, _, _ := user32.NewProc("GetSystemMetrics").Call(swapped); yes != 0 {
		down, up = 8, 16
	}
	type input struct {
		kind, _   uint32
		x, y      int32
		data      uint32
		flags     uint32
		time, pad uint32
		extra     uintptr
	}
	var all []input
	for range times {
		all = append(all, input{flags: down}, input{flags: up})
	}
	return sendInput(len(all), unsafe.Pointer(&all[0]), unsafe.Sizeof(all[0]))
}

// taken waits until a window took the input that came to it.
func taken(h uintptr) {
	const nothing, unlessHung = 0, 2
	for range 3 {
		time.Sleep(30 * time.Millisecond)
		var answer uintptr
		user32.NewProc("SendMessageTimeoutW").Call(h, nothing, 0, 0, unlessHung, 500, uintptr(unsafe.Pointer(&answer)))
	}
}

// sendInput sends all at once, so that nothing of the person's comes between.
func sendInput(count int, all unsafe.Pointer, size uintptr) error {
	n, _, err := user32.NewProc("SendInput").Call(uintptr(count), uintptr(all), size)
	ours = lastInput()
	if int(n) != count {
		return err
	}
	return nil
}

// keystroke is a key that goes down or up. A letter that is no key has scan and not key.
type keystroke struct {
	key, scan uint16
	flags     uint32
}

const keyUp, isLetter = 2, 4

func send(strokes []keystroke) error {
	type input struct {
		kind, _ uint32
		keystroke
		time  uint32
		extra uintptr
		_     [8]byte
	}
	const isKey = 1
	all := make([]input, len(strokes))
	for i, k := range strokes {
		all[i] = input{kind: isKey, keystroke: k}
	}
	return sendInput(len(all), unsafe.Pointer(&all[0]), unsafe.Sizeof(all[0]))
}

func chord(keys ...uint16) (strokes []keystroke) {
	for _, k := range keys {
		strokes = append(strokes, keystroke{key: k})
	}
	for _, k := range slices.Backward(keys) {
		strokes = append(strokes, keystroke{key: k, flags: keyUp})
	}
	return strokes
}

func typed(words string) (strokes []keystroke) {
	if words == "" {
		return chord(Delete)
	}
	for _, unit := range utf16.Encode([]rune(strings.ReplaceAll(words, "\r\n", "\n"))) {
		if unit == '\n' {
			strokes = append(strokes, chord(Enter)...)
			continue
		}
		strokes = append(strokes, keystroke{scan: unit, flags: isLetter}, keystroke{scan: unit, flags: isLetter | keyUp})
	}
	return strokes
}
