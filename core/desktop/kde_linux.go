package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/almightie0214/igor-theora/core/lang"
)

// kde is a desktop that lets the programs see and work the others which a file among those of the applications names.
type kde struct {
	bus    *dbus.Conn
	ids    map[string]int // of the windows, which have long names there
	names  map[int]string
	screen *wayland
	hand   uint32 // what presses and types
	board  clipboard

	mu      sync.Mutex
	quietAt time.Time // when nothing had been used for the time of stillness, or zero while something is
	replies chan reply
}

type reply struct{ key, text string }

const (
	stillness   = 50 * time.Millisecond
	kwinName    = "org.kde.KWin"
	kwinReplies = "org.theora.Desktop"
)

func openKDE() (screen, error) {
	if on, err := linked(); err != nil {
		return nil, err
	} else if !on {
		return nil, lang.Errorf("KDE에서는 설정 → 권한의 KDE 연결을 켜야 앱을 조작할 수 있다")
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, lang.Errorf("데스크톱의 D-Bus에 연결하지 못함: %w", err)
	}
	k := &kde{bus: bus, ids: map[string]int{}, names: map[int]string{}, replies: make(chan reply, 1)}
	if err := errors.Join(bus.Export(kdeReplies{k}, "/", kwinReplies), k.connect()); err != nil {
		return nil, errors.Join(err, bus.Close())
	}
	return k, nil
}

// connect gets a hand on the desktop. That comes a moment after the file which lets Theora have it.
func (k *kde) connect() error {
	for began := time.Now(); ; time.Sleep(250 * time.Millisecond) {
		w, err := openWayland()
		if err != nil {
			return err
		}
		hand, version, err := w.bind("org_kde_kwin_fake_input", 6, nil)
		if err == nil && version == 6 {
			k.screen, k.hand = w, hand
			break
		}
		if err = errors.Join(err, w.conn.Close()); err != nil {
			return err
		}
		if version != 0 {
			return lang.Errorf("이 버전의 KDE에는 앱 조작에 필요한 기능이 없다")
		}
		if time.Since(began) > 3*time.Second {
			return lang.Errorf("KDE가 앱 조작을 허락하지 않았다. 설정 → 권한의 KDE 연결을 껐다가 다시 켠다")
		}
	}
	w := k.screen
	seat, _, err := w.bind("wl_seat", 1, nil)
	if err != nil {
		return err
	}
	idle, version, err := w.bind("ext_idle_notifier_v1", 2, nil)
	if err != nil || version < 2 {
		return errors.Join(err, lang.Errorf("키보드와 마우스를 쉬는지 KDE가 알려 주지 않는다"))
	}
	stillness := w.object(func(op uint16, _ words, _ func() int) {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.quietAt = time.Time{}
		if op == 0 {
			k.quietAt = time.Now()
		}
	})
	return errors.Join(w.say(k.hand, 0, "Theora", "computer"), w.say(idle, 2, stillness, uint32(stillnessMs), seat), k.board.open(w, seat), w.sync())
}

const stillnessMs = uint32(stillness / time.Millisecond)

func (k *kde) gone() bool { return k.screen.ended() != nil || !k.bus.Connected() }

// kdeReplies is what a script in the desktop calls with what it found.
type kdeReplies struct{ k *kde }

// Reply takes the answer of a script, by the key that only that knows.
func (r kdeReplies) Reply(key, text string) *dbus.Error {
	select {
	case <-r.k.replies: // Nobody waited for it any more.
	default:
	}
	r.k.replies <- reply{key, text}
	return nil
}

// script has the desktop run something and takes what it returns.
func (k *kde) script(into any, code string, args ...any) (err error) {
	given, err := json.Marshal(args)
	if err != nil {
		return err
	}
	key := rand.Text()
	text := fmt.Sprintf(`const reply = r => callDBus(%q, "/", %q, "Reply", %q, JSON.stringify(r));
const window = id => { const w = workspace.windowList().find(w => String(w.internalId) === id); if (!w) throw new Error("no window"); return w; };
try { reply({gives: (function (args) { %s })(%s) ?? null}); } catch (e) { reply({error: String(e)}); }
`, k.bus.Names()[0], kwinReplies, key, code, given)
	folder := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "theora")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	path := filepath.Join(folder, "kwin-"+itoa(os.Getpid())+".js")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.Remove(path)) }()
	kwin := k.bus.Object(kwinName, "/Scripting")
	var id int32
	if err := kwin.Call("org.kde.kwin.Scripting.loadScript", 0, path, key).Store(&id); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, kwin.Call("org.kde.kwin.Scripting.unloadScript", 0, key).Err) }()
	if err := k.bus.Object(kwinName, dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", id))).Call("org.kde.kwin.Script.run", 0).Err; err != nil {
		return err
	}
	for late := time.After(answerWithin); ; {
		select {
		case r := <-k.replies:
			if r.key != key {
				continue
			}
			var answer struct {
				Gives json.RawMessage `json:"gives"`
				Error string          `json:"error"`
			}
			if err := json.Unmarshal([]byte(r.text), &answer); err != nil {
				return err
			}
			if answer.Error != "" {
				return errors.New(answer.Error)
			}
			if into == nil {
				return nil
			}
			return json.Unmarshal(answer.Gives, into)
		case <-late:
			return lang.Errorf("화면이 응답하지 않는다")
		}
	}
}

func (k *kde) number(name string) int {
	if name == "" {
		return 0
	}
	if _, ok := k.ids[name]; !ok {
		k.ids[name] = len(k.ids) + 1
		k.names[k.ids[name]] = name
	}
	return k.ids[name]
}

func (k *kde) panes() (all []pane, err error) {
	var windows []struct {
		ID, Title, Class string
		PID              uint32
		At, Full         [4]float64
		Hidden, Popup    bool
	}
	err = k.script(&windows, `const box = r => [r.x, r.y, r.width, r.height];
return workspace.stackingOrder.filter(w => !w.deleted && (!w.specialWindow || w.popupWindow) && (w.onAllDesktops || w.desktops.includes(workspace.currentDesktop)))
	.reverse().map(w => ({id: String(w.internalId), title: w.caption, class: String(w.resourceClass), pid: w.pid, at: box(w.frameGeometry), full: box(w.bufferGeometry), hidden: w.minimized, popup: w.popupWindow}));`)
	if err != nil {
		return nil, err
	}
	for _, w := range windows {
		p := pane{Window: Window{ID: k.number(w.ID), Title: w.Title, pid: w.PID}, full: int32(w.Full[2]), hidden: w.Hidden, popup: w.Popup}
		p.at = rect{int32(w.At[0]), int32(w.At[1]), int32(w.At[0] + w.At[2]), int32(w.At[1] + w.At[3])}
		p.inset = point{int32(w.At[0] - w.Full[0]), int32(w.At[1] - w.Full[1])}
		p.Name = w.Class[strings.LastIndexByte(w.Class, '.')+1:]
		p.named(w.Class)
		all = append(all, p)
	}
	return all, nil
}

func (k *kde) front() int {
	var name string
	if k.script(&name, `return workspace.activeWindow ? String(workspace.activeWindow.internalId) : "";`) != nil {
		return 0
	}
	return k.number(name)
}

func (k *kde) under(p point) int {
	var name string
	if k.script(&name, `const [x, y] = args, holds = r => x >= r.x && x < r.x + r.width && y >= r.y && y < r.y + r.height;
const w = workspace.stackingOrder.filter(w => !w.minimized && (w.onAllDesktops || w.desktops.includes(workspace.currentDesktop)) && holds(w.frameGeometry)).pop();
return w ? String(w.internalId) : "";`, p.x, p.y) != nil {
		return 0
	}
	return k.number(name)
}

func (k *kde) capture(p pane) (picture *image.RGBA, err error) {
	from, to, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer from.Close()
	type drawn struct {
		raw []byte
		err error
	}
	all := make(chan drawn, 1)
	go func() {
		raw, err := io.ReadAll(from)
		all <- drawn{raw, err}
	}()
	how := map[string]dbus.Variant{"include-decoration": dbus.MakeVariant(true), "include-shadow": dbus.MakeVariant(false), "include-cursor": dbus.MakeVariant(false)}
	var is map[string]dbus.Variant
	err = k.bus.Object("org.kde.KWin.ScreenShot2", "/org/kde/KWin/ScreenShot2").
		Call("org.kde.KWin.ScreenShot2.CaptureWindow", 0, k.names[p.ID], how, dbus.UnixFD(to.Fd())).Store(&is)
	if err = errors.Join(err, to.Close()); err != nil {
		return nil, err
	}
	got := <-all
	if got.err != nil {
		return nil, got.err
	}
	number := func(name string) int { n, _ := is[name].Value().(uint32); return int(n) }
	width, height, stride, format := number("width"), number("height"), number("stride"), number("format")
	if width <= 0 || height <= 0 || stride < width*4 || len(got.raw) < stride*height {
		return nil, lang.Errorf("KDE가 준 그림을 읽을 수 없다")
	}
	redFirst := slices.Contains([]int{16, 17, 18}, format) // as Qt numbers them
	if !redFirst && !slices.Contains([]int{4, 5, 6}, format) {
		return nil, lang.Errorf("KDE가 준 그림을 읽을 수 없다")
	}
	out := cropped(got.raw, width, height, stride, point{}, rect{0, 0, int32(width), int32(height)})
	if redFirst {
		for i := 0; i < len(out.Pix); i += 4 {
			out.Pix[i], out.Pix[i+2] = out.Pix[i+2], out.Pix[i]
		}
	}
	return out, nil
}

func (k *kde) raise(id int) error {
	return k.script(nil, `workspace.activeWindow = window(args[0]);`, k.names[id])
}

func (k *kde) show(id int) error {
	return k.script(nil, `window(args[0]).minimized = false;`, k.names[id])
}

func (k *kde) back(_ int, above []int, focus int) error {
	names := []string{}
	for _, id := range slices.Backward(above) {
		names = append(names, k.names[id])
	}
	return k.script(nil, `for (const id of args[0]) workspace.raiseWindow(window(id)); if (args[1]) workspace.activeWindow = window(args[1]);`, names, k.names[focus])
}

func (k *kde) cursor() (point, error) {
	var at [2]float64
	err := k.script(&at, `return [workspace.cursorPos.x, workspace.cursorPos.y];`)
	return point{int32(at[0]), int32(at[1])}, err
}

// held is not told by the desktop. While the person moves or types something they do not rest either.
func (k *kde) held() bool { return false }

func (k *kde) idle() (time.Duration, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.quietAt.IsZero() {
		return 0, nil
	}
	return time.Since(k.quietAt) + stillness, nil
}

const down, up = uint32(1), uint32(0)

// do sends input and waits until the desktop took it.
func (k *kde) do(op uint16, args ...any) error {
	return errors.Join(k.screen.say(k.hand, op, args...), k.screen.sync())
}

func (k *kde) move(p point) error { return k.do(9, p.x<<8, p.y<<8) }

func (k *kde) click(times int) error {
	const left = uint32(0x110)
	for range times {
		if err := errors.Join(k.do(2, left, down), k.do(2, left, up)); err != nil {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func (k *kde) wheel(up bool) error {
	notch := int32(15 << 8)
	if up {
		notch = -notch
	}
	for range 5 {
		if err := k.do(3, uint32(0), notch); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

func (k *kde) chord(keys []uint32) (err error) {
	for _, key := range keys {
		err = errors.Join(err, k.do(12, key, down))
	}
	for _, key := range slices.Backward(keys) {
		err = errors.Join(err, k.do(12, key, up))
	}
	return err
}

// words go in through the clipboard, for only what is on the keyboard can be typed. The person gets back what they had copied.
func (k *kde) words(text string) error {
	return k.board.lend(text, func() error {
		if err := k.chord([]uint32{keysymControl, 'v'}); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
		return nil
	})
}

// clipboard is what the person copied last.
type clipboard struct {
	w               *wayland
	manager, device uint32

	mu     sync.Mutex
	offers map[uint32][]string // the kinds in which what was copied is there
	now    uint32              // the offer that counts
}

func (c *clipboard) open(w *wayland, seat uint32) error {
	c.w, c.offers = w, map[uint32][]string{}
	for _, kind := range []string{"ext_data_control_manager_v1", "zwlr_data_control_manager_v1"} {
		manager, _, err := w.bind(kind, 1, nil)
		if err != nil {
			return err
		}
		if manager != 0 {
			c.manager = manager
			break
		}
	}
	if c.manager == 0 {
		return lang.Errorf("KDE가 클립보드를 내주지 않는다")
	}
	c.device = w.object(func(op uint16, body words, _ func() int) {
		c.mu.Lock()
		defer c.mu.Unlock()
		id := body.number()
		switch op {
		case 0: // something copied, of which the kinds come next
			c.offers[id] = nil
			w.hears[id] = func(_ uint16, body words, _ func() int) {
				c.mu.Lock()
				defer c.mu.Unlock()
				c.offers[id] = append(c.offers[id], body.text())
			}
		case 1:
			for old := range c.offers {
				if old != id {
					delete(c.offers, old)
					delete(w.hears, old)
				}
			}
			c.now = id
		}
	})
	return w.say(c.manager, 1, c.device, seat)
}

// take reads what was copied, in all kinds.
func (c *clipboard) take() (map[string][]byte, error) {
	c.mu.Lock()
	offer, kinds := c.now, slices.Clone(c.offers[c.now])
	c.mu.Unlock()
	all := map[string][]byte{}
	for _, kind := range kinds {
		from, to, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		err = c.w.say(offer, 0, kind, to)
		if err = errors.Join(err, to.Close(), from.SetReadDeadline(time.Now().Add(answerWithin))); err == nil {
			all[kind], err = io.ReadAll(from)
		}
		if err = errors.Join(err, from.Close()); err != nil {
			return nil, lang.Errorf("사람이 복사해 둔 것을 지킬 수 없어 글을 넣지 않았다: %w", err)
		}
	}
	return all, nil
}

// put has something be what was copied last. It is given from here until something else is copied.
func (c *clipboard) put(all map[string][]byte) error {
	if len(all) == 0 {
		return errors.Join(c.w.say(c.device, 0, uint32(0)), c.w.sync())
	}
	source := c.w.object(func(op uint16, body words, file func() int) {
		if op != 0 {
			return
		}
		fd := file()
		if fd < 0 {
			return
		}
		data, to := all[body.text()], os.NewFile(uintptr(fd), "clipboard")
		go func() {
			_, _ = to.Write(data) // Whoever pasted it may be gone.
			to.Close()
		}()
	})
	err := c.w.say(c.manager, 0, source)
	for kind := range all {
		err = errors.Join(err, c.w.say(source, 0, kind))
	}
	return errors.Join(err, c.w.say(c.device, 0, source), c.w.sync())
}

// lend has the clipboard hold something for as long as it is used.
func (c *clipboard) lend(text string, use func() error) error {
	before, err := c.take()
	if err != nil {
		return err
	}
	lent := map[string][]byte{"x-kde-passwordManagerHint": []byte("secret")} // So the history of the clipboard does not keep it.
	for _, kind := range []string{"text/plain;charset=utf-8", "text/plain", "UTF8_STRING"} {
		lent[kind] = []byte(text)
	}
	if err := c.put(lent); err != nil {
		return err
	}
	return errors.Join(use(), c.put(before))
}
