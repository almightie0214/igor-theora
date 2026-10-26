package main

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

func init() {
	awareness := windows.NewLazySystemDLL("user32.dll").NewProc("SetProcessDpiAwarenessContext")
	if awareness.Find() == nil {
		// Request per-monitor v2 before any window; unavailable or preselected levels stay unchanged.
		awareness.Call(^uintptr(3))
	}
}

func desktopConsole() (uint32, error) {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	window, _, _ := kernel.NewProc("GetConsoleWindow").Call()
	if window == 0 {
		return 0, nil
	}
	var processes [2]uint32
	count, _, err := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&processes[0])), uintptr(len(processes)))
	if count == 0 {
		return 0, fmt.Errorf("read console processes: %w", err)
	}
	return uint32(count), nil
}

func desktopHide() error {
	window, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	if window != 0 {
		// ShowWindow returns the previous visibility, not a success status.
		windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow").Call(window, 0)
	}
	return nil
}

func desktopNotice(text string) error {
	message, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return fmt.Errorf("encode desktop notice: %w", err)
	}
	title := [...]uint16{'T', 'h', 'e', 'o', 'r', 'a', 0}
	result, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(&title[0])), 0x10)
	if result == 0 {
		return fmt.Errorf("show desktop notice: %w", err)
	}
	return nil
}

func desktopGitGuide(text string, ready chan<- func() error) (bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	message, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return false, fmt.Errorf("encode Git guide: %w", err)
	}
	user := windows.NewLazySystemDLL("user32.dll")
	var queued desktopMessage
	// PostThreadMessage needs a queue even when the dialog has not opened yet.
	user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&queued)), 0, 0, 0, 0)
	thread := windows.GetCurrentThreadId()
	stopping := make(chan struct{})
	var mu sync.Mutex
	finished := false
	ready <- func() error {
		mu.Lock()
		defer mu.Unlock()
		if finished {
			return nil
		}
		close(stopping)
		result, _, err := user.NewProc("PostThreadMessageW").Call(uintptr(thread), 0x12, 0, 0)
		if result == 0 {
			return fmt.Errorf("close Git guide: %w", err)
		}
		return nil
	}
	title := windows.StringToUTF16Ptr("Theora")
	result, _, err := user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x41)
	mu.Lock()
	finished = true
	// A modal loop may repost WM_QUIT; do not leave it on a reusable Go thread.
	user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&queued)), 0, 0x12, 0x12, 1)
	mu.Unlock()
	if result == 0 {
		select {
		case <-stopping:
			return false, nil
		default:
			return false, fmt.Errorf("show Git guide: %w", err)
		}
	}
	return result == 1, nil
}

// Pointer-sized fields retain the Win32 ABI's native alignment on both architectures.
type desktopWindowClass struct {
	size, style                        uint32
	callback                           uintptr
	classBytes, windowBytes            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}

type desktopIconData struct {
	size               uint32
	window             uintptr
	id, flags, message uint32
	icon               uintptr
	tip                [128]uint16
	state, stateMask   uint32
	info               [256]uint16
	version            uint32
	infoTitle          [64]uint16
	infoFlags          uint32
	guid               [16]byte
	balloon            uintptr
}

type desktopMessage struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	point          [2]int32
	private        uint32
}

type desktopTrayWindow struct {
	user, shell            *windows.LazyDLL
	menu                   func() trayMenu
	choose                 func(int, string)
	mu                     sync.Mutex
	window, icon, instance uintptr
	class                  *uint16
	registered, added      bool
	data                   desktopIconData
	err                    error
}

func desktopTray(menu func() trayMenu, choose func(int, string)) (func() error, <-chan error, error) {
	t := &desktopTrayWindow{user: windows.NewLazySystemDLL("user32.dll"), shell: windows.NewLazySystemDLL("shell32.dll"), menu: menu, choose: choose}
	ready, done := make(chan error, 1), make(chan error, 1)
	go t.run(ready, done)
	if err := <-ready; err != nil {
		<-done
		return nil, nil, err
	}
	var once sync.Once
	var stopErr error
	stop := func() error {
		once.Do(func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.window != 0 {
				stopErr = t.call("PostMessageW", t.window, 0x10, 0, 0)
			}
		})
		return stopErr
	}
	return stop, done, nil
}

func (t *desktopTrayWindow) call(name string, args ...uintptr) error {
	result, _, err := t.user.NewProc(name).Call(args...)
	if result == 0 {
		return fmt.Errorf("tray %s: %w", name, err)
	}
	return nil
}

func (t *desktopTrayWindow) notify(operation uintptr) error {
	result, _, err := t.shell.NewProc("Shell_NotifyIconW").Call(operation, uintptr(unsafe.Pointer(&t.data)))
	if result == 0 {
		return fmt.Errorf("tray notify %d: %w", operation, err)
	}
	return nil
}

func (t *desktopTrayWindow) initialize() error {
	png, err := appIcon(32)
	if err != nil {
		return err
	}
	t.icon, _, err = t.user.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&png[0])), uintptr(len(png)), 1, 0x30000, 32, 32, 0)
	if t.icon == 0 {
		return fmt.Errorf("tray create icon: %w", err)
	}
	t.instance, _, err = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	if t.instance == 0 {
		return fmt.Errorf("tray module: %w", err)
	}
	t.class = windows.StringToUTF16Ptr("TheoraTray")
	class := desktopWindowClass{style: 8, callback: windows.NewCallback(t.message), instance: t.instance, name: t.class}
	class.size = uint32(unsafe.Sizeof(class))
	if err := t.call("RegisterClassExW", uintptr(unsafe.Pointer(&class))); err != nil {
		return err
	}
	t.registered = true
	t.window, _, err = t.user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(t.class)), uintptr(unsafe.Pointer(t.class)), 0, 0, 0, 0, 0, 0, 0, t.instance, 0)
	if t.window == 0 {
		return fmt.Errorf("tray create window: %w", err)
	}
	t.data = desktopIconData{window: t.window, id: 1, flags: 7, message: 0x8001, icon: t.icon}
	t.data.size = uint32(unsafe.Sizeof(t.data))
	t.setTip(t.menu().tooltip)
	if err := t.notify(0); err != nil {
		return err
	}
	t.added = true
	return nil
}

func (t *desktopTrayWindow) run(ready, done chan error) {
	defer close(done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := t.initialize(); err != nil {
		ready <- errors.Join(err, t.close())
		return
	}
	ready <- nil
	var message desktopMessage
	for {
		result, _, err := t.user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) == -1 {
			t.err = errors.Join(t.err, fmt.Errorf("tray get message: %w", err))
			break
		}
		if result == 0 {
			break
		}
		t.user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&message)))
		t.user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&message)))
	}
	done <- errors.Join(t.err, t.close())
}

func (t *desktopTrayWindow) message(window uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case 0x10:
		t.user.NewProc("PostQuitMessage").Call(0)
		return 0
	case 0x8001:
		switch uint32(lParam) {
		case 0x203:
			t.choose(0, "")
		case 0x205, 0x7b:
			if err := t.popup(window); err != nil {
				t.err = errors.Join(t.err, err)
				t.user.NewProc("PostQuitMessage").Call(0)
			}
		}
		return 0
	}
	result, _, _ := t.user.NewProc("DefWindowProcW").Call(window, uintptr(message), wParam, lParam)
	return result
}

func (t *desktopTrayWindow) setTip(text string) {
	encoded := windows.StringToUTF16(text)
	clear(t.data.tip[:])
	copy(t.data.tip[:len(t.data.tip)-1], encoded)
}

func (t *desktopTrayWindow) popup(window uintptr) (err error) {
	model := t.menu()
	t.setTip(model.tooltip)
	if err := t.notify(1); err != nil {
		return err
	}
	menu, _, callErr := t.user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return fmt.Errorf("tray create menu: %w", callErr)
	}
	defer func() { err = errors.Join(err, t.call("DestroyMenu", menu)) }()
	for i, label := range model.labels {
		text, err := windows.UTF16PtrFromString(label)
		if err != nil {
			return fmt.Errorf("tray label: %w", err)
		}
		flags := uintptr(0)
		if i == 1 && !model.engineEnabled {
			flags = 1
		}
		if err := t.call("AppendMenuW", menu, flags, uintptr(i+1), uintptr(unsafe.Pointer(text))); err != nil {
			return err
		}
	}
	var point [2]int32
	if err := t.call("GetCursorPos", uintptr(unsafe.Pointer(&point))); err != nil {
		return err
	}
	// Windows requires foreground ownership for outside clicks to dismiss a tray menu.
	if err := t.call("SetForegroundWindow", window); err != nil {
		return err
	}
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	kernel.NewProc("SetLastError").Call(0)
	selected, _, callErr := t.user.NewProc("TrackPopupMenuEx").Call(menu, 0x182, uintptr(point[0]), uintptr(point[1]), window, 0)
	if selected == 0 && callErr != windows.ERROR_SUCCESS {
		return fmt.Errorf("tray track menu: %w", callErr)
	}
	if err := t.call("PostMessageW", window, 0, 0, 0); err != nil {
		return err
	}
	if selected >= 1 && selected <= 3 {
		t.choose(int(selected-1), model.enginePath)
	}
	return nil
}

func (t *desktopTrayWindow) close() error {
	var err error
	if t.added {
		err = t.notify(2)
	}
	t.mu.Lock()
	window := t.window
	t.window = 0
	t.mu.Unlock()
	if window != 0 {
		err = errors.Join(err, t.call("DestroyWindow", window))
	}
	if t.icon != 0 {
		err = errors.Join(err, t.call("DestroyIcon", t.icon))
	}
	if t.registered {
		err = errors.Join(err, t.call("UnregisterClassW", uintptr(unsafe.Pointer(t.class)), t.instance))
	}
	return err
}
