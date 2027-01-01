package main_test

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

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

// nobodyTypes tells whether this computer only runs tests.
var nobodyTypes = os.Getenv("CI") != ""

// ranApart runs the test again on a desktop that is not shown, where its windows neither show nor take what the person types. Windows has
// no focus, mouse or keys there, so what needs those is tried only where nobody types. It is false where the test is to go on.
func ranApart(t *testing.T) bool {
	t.Helper()
	const apart = "apart"
	if nobodyTypes || flag.Arg(0) == apart {
		return false
	}
	word := windows.StringToUTF16Ptr
	name := word(fmt.Sprintf("theora-test-%d", os.Getpid()))
	const all = 0x10000000
	desktop, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, all, 0)
	if desktop == 0 {
		t.Fatalf("a desktop for the test: %v", err)
	}
	defer user32.NewProc("CloseDesktop").Call(desktop) // It is gone with the last program on it.
	out, err := os.Create(filepath.Join(testdir.New(t), "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	said := windows.Handle(out.Fd())
	start := windows.StartupInfo{Desktop: name, Flags: windows.STARTF_USESTDHANDLES, StdOutput: said, StdErr: said}
	start.Cb = uint32(unsafe.Sizeof(start))
	line := windows.ComposeCommandLine([]string{os.Args[0], "-test.run=^" + t.Name() + "$", "-test.v", apart})
	var made windows.ProcessInformation
	syscall.ForkLock.Lock() // Another program that starts now would keep the file open.
	err = errors.Join(windows.SetHandleInformation(said, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT),
		windows.CreateProcess(nil, word(line), nil, nil, true, 0, nil, nil, &start, &made),
		windows.SetHandleInformation(said, windows.HANDLE_FLAG_INHERIT, 0))
	syscall.ForkLock.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(made.Process)
	windows.CloseHandle(made.Thread)
	var code uint32
	_, err = windows.WaitForSingleObject(made.Process, windows.INFINITE)
	if err = errors.Join(err, windows.GetExitCodeProcess(made.Process, &code)); err != nil || code != 0 {
		text, readErr := os.ReadFile(out.Name())
		t.Fatalf("on a desktop of its own: exit %d, %v\n%s", code, errors.Join(err, readErr), text)
	}
	return true
}

func testDesks() map[string]func(*testing.T) testDesk {
	return map[string]func(*testing.T) testDesk{"Windows": func(*testing.T) testDesk {
		return testDesk{suffix: ".exe", front: nobodyTypes, begin: func(*sandboxChat) {}, end: func(*sandboxChat) {}, show: showDesk, inFront: func(window int) bool { return int(windows.GetForegroundWindow()) == window }}
	}}
}
