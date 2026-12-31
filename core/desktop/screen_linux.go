package desktop

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/image/draw"

	"github.com/almightie0214/igor-theora/core/lang"
)

// pane is a window with where it is on the screen.
type pane struct {
	Window
	at     rect
	inset  point // from where the program counts its places to the corner of at
	full   int32 // the width of all that the program draws, with a shadow
	hidden bool  // it is minimized
	popup  bool  // a menu or the like, which is before the others already and never gets the focus
}

// screen is what differs between the desktops of Linux. Programs tell in the same way everywhere what is in their windows.
type screen interface {
	panes() ([]pane, error) // from the one in front
	front() int             // the window that gets the keys, or 0
	under(point) int        // the window that a press there would get to
	capture(pane) (*image.RGBA, error)
	raise(id int) error
	show(id int) error                         // brings back one that is minimized
	back(id int, above []int, focus int) error // puts a window behind the lowest of those that were above it, the first of which was in front
	cursor() (point, error)
	move(point) error
	click(times int) error
	wheel(up bool) error
	chord(keysyms []uint32) error
	words(string) error
	idle() (time.Duration, error) // since the keyboard or the mouse was used
	held() bool                   // a button of the mouse, or a key such as Shift, is down
	gone() bool
}

// automation works the windows of other programs.
type automation struct {
	bus    *dbus.Conn // by which programs tell what is in their windows
	screen screen
	ours   uint32 // the last input that came from here and not from the person
}

func newAutomation() (*automation, error) { return &automation{}, nil }

// open connects to the desktop, again if that ended since.
func (a *automation) open() error {
	if a.screen != nil && !a.screen.gone() && a.bus.Connected() {
		return nil
	}
	s, err := openScreen()
	if err != nil {
		return err
	}
	session, err := dbus.SessionBus()
	if err != nil {
		return lang.Errorf("데스크톱의 D-Bus에 연결하지 못함: %w", err)
	}
	bus, err := openBus(session)
	if err != nil {
		return lang.Errorf("접근성 기능에 연결하지 못함: %w", err)
	}
	if _, err := s.idle(); err != nil {
		return lang.Errorf("키보드와 마우스를 쉬는지 알 수 없음: %w", err)
	}
	a.screen, a.bus = s, bus
	return nil
}

func openScreen() (screen, error) {
	switch desktop := desktopOf(); {
	case desktop == "GNOME":
		return openGNOME()
	case desktop == "KDE":
		return openKDE()
	case os.Getenv("WAYLAND_DISPLAY") != "":
		return nil, lang.Errorf("이 화면 환경에서는 아직 앱을 조작할 수 없다: %s", os.Getenv("XDG_CURRENT_DESKTOP"))
	}
	return openX11()
}

// Works tells whether there is a desktop. What else keeps its windows from being worked is told when that is tried.
func (d *Desk) Works() bool { return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" }

func (a *automation) windows() (list []Window, err error) {
	if err := a.open(); err != nil {
		return nil, err
	}
	all, err := a.screen.panes()
	for _, p := range all {
		list = append(list, p.Window)
	}
	return list, err
}

func (a *automation) pane(id int) (pane, error) {
	if err := a.open(); err != nil {
		return pane{}, err
	}
	all, err := a.screen.panes()
	if err != nil {
		return pane{}, err
	}
	i := slices.IndexFunc(all, func(p pane) bool { return p.ID == id })
	if i < 0 {
		return pane{}, lang.Errorf("그런 창이 없다. apps로 다시 찾는다")
	}
	return all[i], nil
}

func (a *automation) find(id int) (Window, error) {
	p, err := a.pane(id)
	return p.Window, err
}

func (a *automation) front() int { return a.screen.front() }

func (a *automation) boundsOf(id int) rect {
	p, _ := a.pane(id) // One that went away has no place.
	return p.at
}

func (a *automation) capture(id int, _ rect) (*image.RGBA, error) {
	p, err := a.pane(id)
	if err != nil {
		return nil, err
	}
	picture, err := a.screen.capture(p)
	size := image.Rect(0, 0, int(p.at.right-p.at.left), int(p.at.bottom-p.at.top))
	if err != nil || picture.Rect == size {
		return picture, err
	}
	out := image.NewRGBA(size) // On a fine screen more is drawn than the places are counted in.
	draw.ApproxBiLinear.Scale(out, size, picture, picture.Rect, draw.Src, nil)
	return out, nil
}

// unhide brings back a window that is minimized, behind the others, for nothing is drawn of it then.
func (a *automation) unhide(w Window) error {
	p, err := a.pane(w.ID)
	if err != nil || !p.hidden {
		return err
	}
	all, err := a.screen.panes()
	if err != nil {
		return err
	}
	there := a.front()
	if err := a.screen.show(w.ID); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	return a.screen.back(w.ID, shownOf(all), there)
}

func shownOf(all []pane) (ids []int) {
	for _, p := range all {
		if !p.hidden && !p.popup {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// lastInput gives when the keyboard or the mouse was used last, in milliseconds.
func (a *automation) lastInput() uint32 {
	idle, _ := a.screen.idle() // Without an answer it counts as used right now, and nothing is done.
	return uint32(time.Now().Add(-idle).UnixMilli())
}

// later tells whether an input came after another. Both are reckoned back from now, so the same one can differ a little.
func later(input, than uint32) bool { return int32(input-than) > 50 }

// usedSince tells whether the person used the keyboard or the mouse after a time.
func (a *automation) usedSince(when uint32) bool {
	input := a.lastInput()
	return later(input, when) && (a.ours == 0 || later(input, a.ours))
}

// rests tells whether the person does nothing now.
func (a *automation) rests() bool {
	if a.screen.held() {
		return false
	}
	idle, err := a.screen.idle()
	return err == nil && (idle >= quiet || a.ours != 0 && !later(a.lastInput(), a.ours))
}

// giveBack watches for a while whether the program comes to the front, and gives the person back what they had there. If they went
// to the program themselves it stays.
func (a *automation) giveBack(w Window, there int) error {
	if p, err := a.pane(there); err != nil || there == w.ID || p.pid == w.pid {
		return nil
	}
	mine := a.lastInput()
	for began := time.Now(); time.Since(began) < 400*time.Millisecond; time.Sleep(20 * time.Millisecond) {
		now := a.front()
		if now == there {
			continue
		}
		if p, err := a.pane(now); err != nil || p.pid != w.pid {
			continue
		}
		if a.usedSince(mine) {
			return nil
		}
		if err := a.toFront(there); err != nil {
			return lang.Errorf("했지만 사람이 쓰던 창으로 초점을 돌려주지 못했다. 답에 적는다")
		}
	}
	return nil
}

// toFront brings a window to the front and waits until it is there.
func (a *automation) toFront(id int) error {
	if err := a.screen.raise(id); err != nil {
		return err
	}
	for range 50 {
		if a.front() == id {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return lang.Errorf("창을 앞으로 꺼내지 못했다")
}

// inFront brings a window before the others for as long as something is done to it, and puts it back where it was.
func (a *automation) inFront(w Window, do func() error) (err error) {
	all, err := a.screen.panes()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(p pane) bool { return p.ID == w.ID })
	if i < 0 {
		return ErrMoved
	}
	cursor, err := a.screen.cursor()
	if err != nil {
		return err
	}
	there, above := a.front(), shownOf(all[:i])
	if there == 0 && len(above) > 0 { // The person was at no window, such as in the overview of GNOME.
		there = above[0]
	}
	defer func() {
		time.Sleep(40 * time.Millisecond) // It takes what came to it first.
		kept := a.screen.move(cursor)
		if there != w.ID && !all[i].popup && kept == nil {
			kept = a.screen.back(w.ID, above, there)
		}
		a.ours = a.lastInput()
		if err == nil && kept != nil {
			err = lang.Errorf("했지만 사람이 쓰던 창으로 초점을 돌려주지 못했다. 답에 적는다")
		}
	}()
	if !all[i].popup && (there != w.ID || len(above) > 0) {
		if err := a.toFront(w.ID); err != nil {
			return err
		}
		time.Sleep(50 * time.Millisecond) // It draws itself first where it was covered.
	}
	return do()
}

// point moves the mouse to a place of the picture.
func (a *automation) point(s *Sight, x, y int) error {
	p := a.on(s, x, y)
	if a.screen.under(p) != s.ID {
		return lang.Errorf("그 자리를 다른 창이 덮고 있거나 화면 밖이다")
	}
	return a.screen.move(p)
}

func (a *automation) mouse(s *Sight, x, y, times int) error {
	if err := a.point(s, x, y); err != nil {
		return err
	}
	return a.screen.click(times)
}

// Press presses a place. inFront has it done with the mouse, with the window brought to the front for that long. Otherwise that is done only
// where nothing else gets to the program.
func (d *Desk) Press(ctx context.Context, conversation string, s *Sight, at Thing, x, y int, inFront, twice bool) error {
	return d.act(ctx, conversation, s, &at, func(a *automation, e *element) error {
		if e.Off {
			return lang.Errorf("지금은 누를 수 없게 꺼져 있다")
		}
		if e.how != 0 && !twice && !inFront {
			return a.press(e)
		}
		times := 1
		if twice {
			times = 2
		}
		return a.inFront(s.Window, func() error { return a.mouse(s, x, y, times) })
	})
}

// Write puts words into a field in place of those there, or chooses what is named so. Where neither is known they go to where a press
// puts them.
func (d *Desk) Write(ctx context.Context, conversation string, s *Sight, at Thing, x, y int, inFront bool, words string) error {
	return d.act(ctx, conversation, s, &at, func(a *automation, e *element) error {
		switch {
		case e.Picks:
			return a.pick(e, words)
		case e.Writes && !inFront:
			return a.write(e, words)
		}
		return a.inFront(s.Window, func() error {
			if err := a.mouse(s, x, y, 1); err != nil {
				return err
			}
			time.Sleep(60 * time.Millisecond) // The field gets the focus first.
			if e.Text {
				if err := a.screen.chord([]uint32{keysymControl, 'a'}); err != nil {
					return err
				}
				time.Sleep(60 * time.Millisecond) // Words can come another way than keys, and would overtake them.
			}
			if words == "" {
				return a.screen.chord([]uint32{keysymOf(Delete)})
			}
			for i, line := range strings.Split(strings.ReplaceAll(words, "\r\n", "\n"), "\n") {
				if i > 0 {
					if err := a.screen.chord([]uint32{keysymOf(Enter)}); err != nil {
						return err
					}
				}
				if line == "" {
					continue
				}
				if err := a.screen.words(line); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// Key presses keys, at a thing if one is given.
func (d *Desk) Key(ctx context.Context, conversation string, s *Sight, at *Thing, _ bool, keys []uint16) error {
	return d.act(ctx, conversation, s, at, func(a *automation, e *element) error {
		return a.inFront(s.Window, func() error {
			if e.parent != nil {
				a.focus(e)
			}
			syms := make([]uint32, len(keys))
			for i, k := range keys {
				syms[i] = keysymOf(k)
			}
			return a.screen.chord(syms)
		})
	})
}

// Scroll turns what is at a place by about a page.
func (d *Desk) Scroll(ctx context.Context, conversation string, s *Sight, at Thing, up bool) error {
	return d.act(ctx, conversation, s, &at, func(a *automation, _ *element) error {
		return a.inFront(s.Window, func() error {
			if err := a.point(s, at.X, at.Y); err != nil {
				return err
			}
			return a.screen.wheel(up)
		})
	})
}

const keysymControl = 0xffe3

// keysymOf names a key as Linux does.
func keysymOf(key uint16) uint32 {
	if sym, ok := map[uint16]uint32{
		0x11: keysymControl, 0x10: 0xffe1, 0x12: 0xffe9, Enter: 0xff0d, Delete: 0xffff, 0x09: 0xff09, 0x1b: 0xff1b, 0x20: ' ', 0x08: 0xff08, 0x2d: 0xff63,
		0x24: 0xff50, 0x23: 0xff57, 0x21: 0xff55, 0x22: 0xff56, 0x25: 0xff51, 0x26: 0xff52, 0x27: 0xff53, 0x28: 0xff54,
	}[key]; ok {
		return sym
	}
	if key >= 0x70 && key <= 0x7b { // F1 to F12
		return 0xffbe + uint32(key-0x70)
	}
	return uint32(strings.ToLower(string(rune(key)))[0])
}

// named fills in which program a window is of. class is what the program calls the window, which it could say wrongly, so that can only
// take from how far the model may go.
func (w *Window) named(class string) {
	path, _ := os.Readlink("/proc/" + itoa(int(w.pid)) + "/exe") // It is unknown for a program of another person.
	w.App = strings.ToLower(filepath.Base(strings.TrimSuffix(path, " (deleted)")))
	class = strings.ToLower(class)
	if path == "" || runsOthers(w.App) && class != "" {
		w.App = class
	}
	if w.Name == "" {
		w.Name = w.App
	}
	w.Reach = min(reachOf(w.App), reachOf(class))
	if w.App == "" || w.pid == uint32(os.Getpid()) || w.pid == uint32(os.Getppid()) {
		w.Reach = None
	}
}
