package main_test

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

func init() {
	programs["fixture-desk"], programs["putty"] = runDeskFixture, runDeskFixture
}

var user32 = windows.NewLazySystemDLL("user32.dll")

// runDeskFixture shows a window behind the others, with a title that tells what was done in it: a button, one to delete, a field and
// a place where there is nothing to be told of.
func runDeskFixture() {
	runtime.LockOSThread()
	perMonitor := ^uintptr(3)
	user32.NewProc("SetProcessDpiAwarenessContext").Call(perMonitor)
	word := func(s string) uintptr { return uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(s))) }
	var counted, deleted, touched int
	var top, field, list uintptr
	tell := func() {
		text := make([]uint16, 200)
		user32.NewProc("GetWindowTextW").Call(field, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
		user32.NewProc("SetWindowTextW").Call(top, word(fmt.Sprintf("%s counted=%d deleted=%d touched=%d text=%s", os.Args[1], counted, deleted, touched, windows.UTF16ToString(text))))
	}
	chosen := func() {
		const current, textOf = 0x147, 0x148
		text := make([]uint16, 20)
		at, _, _ := user32.NewProc("SendMessageW").Call(list, current, 0, 0)
		user32.NewProc("SendMessageW").Call(list, textOf, at, uintptr(unsafe.Pointer(&text[0])))
		user32.NewProc("SetWindowTextW").Call(top, word(os.Args[1]+" counted=0 chosen="+windows.UTF16ToString(text)))
	}
	const destroy, command, leftDown, leftAgain, count, remove, choose = 2, 0x111, 0x201, 0x203, 1, 2, 4
	class := struct {
		style                              uint32
		proc                               uintptr
		classExtra, windowExtra            int32
		instance, icon, cursor, background uintptr
		menu, name                         uintptr
	}{background: 6, name: word("TheoraDeskFixture"), proc: windows.NewCallback(func(h, message, w, l uintptr) uintptr {
		switch message {
		case destroy:
			os.Exit(0)
		case command:
			if w == 1<<16|choose { // The choice changed.
				chosen()
				break
			}
			switch w & 0xffff {
			case count:
				counted++
			case remove:
				deleted++
			}
			tell()
		case leftDown:
			touched++
			tell()
		case leftAgain:
			touched += 10
			tell()
		}
		r, _, _ := user32.NewProc("DefWindowProcW").Call(h, message, w, l)
		return r
	})}
	user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&class)))
	const overlapped, child, border = 0xcf0000, 0x50010000, 0x800000
	make := func(class, text string, style, x, y, width, height, parent, id uintptr) uintptr {
		h, _, _ := user32.NewProc("CreateWindowExW").Call(0, word(class), word(text), style, x, y, width, height, parent, id, 0, 0)
		return h
	}
	top = make("TheoraDeskFixture", os.Args[1], overlapped, 120, 120, 500, 400, 0, 0)
	make("BUTTON", "Count", child, 20, 20, 160, 40, top, count)
	make("BUTTON", "Delete", child, 200, 20, 160, 40, top, remove)
	field = make("EDIT", "", child|border, 20, 80, 340, 30, top, 3)
	list = make("COMBOBOX", "", child|3, 20, 130, 160, 200, top, choose)
	for _, name := range []string{"Red", "Green"} {
		const add = 0x143
		user32.NewProc("SendMessageW").Call(list, add, 0, word(name))
	}
	tell()
	const showNoActivate, bottom, keep = 4, 1, 1 | 2 | 16
	user32.NewProc("ShowWindow").Call(top, showNoActivate)
	user32.NewProc("SetWindowPos").Call(top, bottom, 0, 0, 0, 0, keep)
	var message [6]uint64
	for {
		if got, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0); int32(got) <= 0 {
			return
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&message)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&message)))
	}
}

// showDesk starts a program with a window, and gives the number of that.
func showDesk(t *testing.T, program string) int {
	t.Helper()
	exe, title := filepath.Join(testdir.New(t), program+".exe"), fmt.Sprintf("%s %d", program, time.Now().UnixNano())
	if err := copyWindowProgram(os.Args[0], exe); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, title)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	class := windows.StringToUTF16Ptr("TheoraDeskFixture")
	for range 200 {
		var h, after uintptr
		for {
			if h, _, _ = user32.NewProc("FindWindowExW").Call(0, after, uintptr(unsafe.Pointer(class)), 0); h == 0 {
				break
			}
			var pid uint32
			windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
			if int(pid) == cmd.Process.Pid && windows.IsWindowVisible(windows.HWND(h)) {
				return int(h)
			}
			after = h
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no window of %s", program)
	return 0
}

// deskTurn is one turn in which the model uses programs, for what it saw holds until the turn ends.
type deskTurn struct {
	*sandboxChat
	window int
	req    chatRequest
	out    string
}

func (d *deskTurn) call(fields ...any) codex.Response {
	return testdir.CallReply("computer", append(fields, "window", d.window)...)
}

// did waits for what came of a call, after the person answered the card that it needs.
func (d *deskTurn) did(what, decision string) string {
	d.t.Helper()
	if decision != "" {
		p := d.sandboxPending()
		if again := p.Reason != ""; p.Action != "computer" || p.Target != "fixture-desk.exe" || again != (p.Keep == "") || again != (what != "look") {
			d.t.Fatalf("%s: card: %+v", what, p)
		}
		d.answerFor(p, decision, "", 200)
	}
	d.req = receive(d.t, d.provider, d.eventsCh, what)
	d.out = testdir.ToolOutput(d.req.input, "")
	return d.out
}

func (d *deskTurn) act(want, decision string, fields ...any) {
	d.t.Helper()
	d.req.reply <- d.call(fields...)
	if out := d.did(fmt.Sprint(fields...), decision); !strings.Contains(out, want) {
		d.t.Fatalf("%v: no %q in %s", fields, want, out)
	}
	if int(windows.GetForegroundWindow()) == d.window {
		d.t.Fatalf("%v: the program kept the focus", fields)
	}
}

// at finds where a thing is in the picture.
func (d *deskTurn) at(kind string) (x, y int) {
	d.t.Helper()
	m := regexp.MustCompile(kind + ` \((\d+),(\d+)\)`).FindStringSubmatch(d.out)
	if m == nil {
		d.t.Fatalf("no %s in %s", kind, d.out)
	}
	x, _ = strconv.Atoi(m[1])
	y, _ = strconv.Atoi(m[2])
	return x, y
}

// The model uses a program behind the person's windows once they let it, and is asked again of what cannot be undone, in every mode. It
// hears no title before that, and reaches no terminal and nothing that a rule keeps it from.
func TestConsoleComputer(t *testing.T) {
	t.Parallel()
	c := actionConsole(t, nil)
	c.mode = "full"
	c.sandboxOpen()
	d := &deskTurn{sandboxChat: c, window: showDesk(t, "fixture-desk")}
	terminal := showDesk(t, "putty")

	c.sandboxSend("List", testdir.CallReply("computer", "action", "apps"))
	if out := c.sandboxResult("List"); !strings.Contains(out, fmt.Sprintf("%d: fixture-desk", d.window)) || strings.Contains(out, "counted=") || strings.Contains(out, fmt.Sprint(terminal)) {
		t.Fatal(out)
	}
	c.sandboxSend("Refused", d.call("action", "look"))
	c.sandboxAnswer(c.sandboxPending(), "deny")
	if out := c.sandboxResult("Refused"); strings.Contains(out, "counted=") {
		t.Fatal(out)
	}

	c.sandboxSend("Use it", d.call("action", "look"))
	if out := d.did("look", "conversation"); !strings.Contains(out, "counted=0") {
		t.Fatal(out)
	}
	i := slices.IndexFunc(d.req.input.Items, func(item codex.Item) bool { return len(item.Images) > 0 })
	if i < 0 {
		t.Fatal("no picture of the window")
	}
	if _, err := jpeg.Decode(bytes.NewReader(d.req.input.Items[i].Images[0].Data)); err != nil {
		t.Fatal(err)
	}
	x, y := d.at(`"Count"`)
	d.act("counted=1", "", "action", "click", "x", x, "y", y)
	d.act("counted=2", "", "action", "click", "x", x, "y", y, "front", true)
	d.act("touched=1", "", "action", "click", "x", x, "y", y+200) // Nothing tells of that place.
	d.act("touched=12", "", "action", "click", "x", x, "y", y+200, "double", true)
	d.act("touched=13", "", "action", "click", "x", x, "y", y+200, "front", true)
	x, y = d.at(`"Delete"`)
	d.act("사람이 거부함", "deny", "action", "click", "x", x, "y", y)
	d.act("deleted=1", "allow_once", "action", "click", "x", x, "y", y)
	x, y = d.at(`""`)
	d.act("text=한글 12", "", "action", "type", "x", x, "y", y, "text", "한글 12")
	d.act("text=한글 12", "", "action", "key", "x", x, "y", y, "key", "End")
	d.act("text=한글 123", "", "action", "key", "x", x, "y", y, "key", "3")
	d.act("text=한글 1234", "", "action", "key", "x", x, "y", y, "key", "4", "front", true)
	d.act("사람이 거부함", "deny", "action", "key", "x", x, "y", y, "key", "Enter")
	d.act("고를 수 있는 것: Red, Green", "", "action", "type", "x", x-100, "y", y+50, "text", "Blue")
	d.act("chosen=Green", "", "action", "type", "x", x-100, "y", y+50, "text", "Green")

	own := d.window
	other := *c // Another conversation waits until this one's turn is over.
	other.sandboxOpen()
	other.sandboxSend("Also use it", d.call("action", "look"))
	other.sandboxAnswer(other.sandboxPending(), "allow_once")
	if out := other.sandboxResult("Also use it"); !strings.Contains(out, "다른 대화가") {
		t.Fatal(out)
	}
	d.window = terminal
	d.act("조작할 수 없는 앱이다", "", "action", "look")
	d.window = own
	rule := map[string]string{"action": "computer", "target": "Fixture-Desk", "effect": "allow"}
	c.call("POST", "/api/permissions", rule, 400)
	rule["effect"] = "deny"
	c.call("POST", "/api/permissions", rule, 200)
	d.act("거부 규칙", "", "action", "look")
	d.req.reply <- testdir.Text("Done.")
	c.sandboxWait("the end of the turn", func(v conversation.View) bool { return v.Status == "idle" })
}
