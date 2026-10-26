package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// Slots follow the Microsoft SDK WebView2.h interfaces, including IUnknown.
const (
	windowQuery            = 0
	windowAddRef           = 1
	windowRelease          = 2
	windowInvoke           = 3 // COM completion and event handlers
	windowCreateController = 3 // ICoreWebView2Environment
	windowVisible          = 4 // ICoreWebView2Controller
	windowBounds           = 6
	windowMoved            = 23
	windowClose            = 24
	windowGetView          = 25
	windowSettings         = 3 // ICoreWebView2
	windowNavigate         = 5
	windowAddNavigation    = 7
	windowPostString       = 33
	windowAddMessage       = 34
	windowAddNewWindow     = 44
	windowNonClient        = 38 // ICoreWebView2Settings9
	windowEventURI         = 3  // NavigationStarting / NewWindowRequested
	windowCancel           = 8  // NavigationStartingEventArgs
	windowHandled          = 6  // NewWindowRequestedEventArgs
	windowMessageSource    = 3  // WebMessageReceivedEventArgs
	windowMessageString    = 5
)

type windowObject struct{ table *[64]uintptr }
type windowHandler struct {
	table *[4]uintptr
	refs  uint32
}

type appWindowHost struct {
	user, ole                     *windows.LazyDLL
	stderr                        io.Writer
	window, instance              uintptr
	class                         *uint16
	icons                         [2]uintptr
	registered, runtimeMissing    bool
	titlebar                      bool
	environment, controller, view *windowObject
	handlers                      []*windowHandler
	err                           error
}

//go:uintptrescapes
func com(object *windowObject, slot int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(object.table[slot], append([]uintptr{uintptr(unsafe.Pointer(object))}, args...)...)
	if int32(r) < 0 {
		return fmt.Errorf("WebView2 slot %d: HRESULT 0x%08x", slot, uint32(r))
	}
	return nil
}

func appWindowRun(stderr io.Writer) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := &appWindowHost{user: windows.NewLazySystemDLL("user32.dll"), ole: windows.NewLazySystemDLL("ole32.dll"), stderr: stderr}
	class := windows.StringToUTF16Ptr("TheoraWindow")
	existing, _, _ := h.user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), 0)
	if existing != 0 {
		h.foreground(existing)
		return 0
	}
	version, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if err != nil || version == "" {
		return h.notice(true, err)
	}
	hr, _, _ := h.ole.NewProc("OleInitialize").Call(0)
	if int32(hr) < 0 {
		return h.notice(false, fmt.Errorf("OleInitialize: HRESULT 0x%08x", uint32(hr)))
	}
	defer h.ole.NewProc("OleUninitialize").Call()
	if err = h.create(); err == nil {
		var home string
		home, err = config.HomeDir()
		if err == nil {
			err = webviewloader.CreateCoreWebView2EnvironmentWithOptions(h, webviewloader.WithUserDataFolder(filepath.Join(home, "data", "webview")))
		}
	}
	if err == nil {
		err = h.loop()
	}
	err = errors.Join(err, h.dispose())
	if err != nil {
		return h.notice(h.runtimeMissing, err)
	}
	return 0
}

func (h *appWindowHost) notice(runtimeMissing bool, err error) int {
	message := fmt.Sprintf(lang.Text(lang.Current(), "앱 창 오류: %v"), err)
	if runtimeMissing {
		message = fmt.Sprintf(lang.Text(lang.Current(), "WebView2 런타임이 필요합니다: %s"), "https://go.microsoft.com/fwlink/p/?LinkId=2124703")
	}
	fmt.Fprintln(h.stderr, message)
	if err := desktopNotice(message); err != nil {
		fmt.Fprintln(h.stderr, err)
	}
	return 1
}

func (h *appWindowHost) foreground(window uintptr) {
	minimized, _, _ := h.user.NewProc("IsIconic").Call(window)
	if minimized != 0 {
		h.user.NewProc("ShowWindow").Call(window, 9)
	}
	ok, _, _ := h.user.NewProc("SetForegroundWindow").Call(window)
	if ok == 0 {
		// Windows may refuse foreground ownership; then alert on the taskbar.
		flash := struct {
			size                  uint32
			window                uintptr
			flags, count, timeout uint32
		}{window: window, flags: 3, count: 3}
		flash.size = uint32(unsafe.Sizeof(flash))
		h.user.NewProc("FlashWindowEx").Call(uintptr(unsafe.Pointer(&flash)))
	}
}

func (h *appWindowHost) create() error {
	png, err := appIcon(32)
	if err != nil {
		return err
	}
	for i, size := range []uintptr{32, 16} {
		h.icons[i], _, err = h.user.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&png[0])), uintptr(len(png)), 1, 0x30000, size, size, 0)
		if h.icons[i] == 0 {
			return fmt.Errorf("window icon: %w", err)
		}
	}
	h.instance, _, err = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	if h.instance == 0 {
		return fmt.Errorf("window module: %w", err)
	}
	h.class = windows.StringToUTF16Ptr("TheoraWindow")
	class := desktopWindowClass{callback: windows.NewCallback(h.message), instance: h.instance, name: h.class, icon: h.icons[0], smallIcon: h.icons[1]}
	class.cursor, _, _ = h.user.NewProc("LoadCursorW").Call(0, 32512)
	class.size = uint32(unsafe.Sizeof(class))
	ok, _, err := h.user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class)))
	if ok == 0 {
		return fmt.Errorf("window class: %w", err)
	}
	h.registered = true
	title := windows.StringToUTF16Ptr("Theora")
	h.window, _, err = h.user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(h.class)), uintptr(unsafe.Pointer(title)), 0x00cf0000, 0x80000000, 0x80000000, 1280, 800, 0, 0, h.instance, 0)
	if h.window == 0 {
		return fmt.Errorf("create window: %w", err)
	}
	dpi, _, _ := h.user.NewProc("GetDpiForWindow").Call(h.window)
	if dpi != 0 {
		ok, _, err := h.user.NewProc("SetWindowPos").Call(h.window, 0, 0, 0, 1280*dpi/96, 800*dpi/96, 0x16)
		if ok == 0 {
			return fmt.Errorf("window initial size: %w", err)
		}
	}
	h.user.NewProc("ShowWindow").Call(h.window, 5)
	return nil
}

func (h *appWindowHost) loop() error {
	var message desktopMessage
	for {
		result, _, err := h.user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) == -1 {
			return fmt.Errorf("window get message: %w", err)
		}
		if result == 0 {
			return h.err
		}
		h.user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&message)))
		h.user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&message)))
	}
}

func (h *appWindowHost) message(window uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case 0x83: // WM_NCCALCSIZE: retain the system's side and bottom resize borders.
		if h.titlebar && wParam != 0 {
			// Other messages carry integers in LPARAM; do not put them in Go's pointer map.
			memory := windows.NewLazySystemDLL("kernel32.dll").NewProc("RtlMoveMemory")
			var top int32
			memory.Call(uintptr(unsafe.Pointer(&top)), lParam+unsafe.Sizeof(top), unsafe.Sizeof(top))
			r, _, _ := h.user.NewProc("DefWindowProcW").Call(window, uintptr(message), wParam, lParam)
			zoomed, _, _ := h.user.NewProc("IsZoomed").Call(window)
			if zoomed != 0 {
				dpi, _, _ := h.user.NewProc("GetDpiForWindow").Call(window)
				frame, _, _ := h.user.NewProc("GetSystemMetricsForDpi").Call(33, dpi)
				padding, _, _ := h.user.NewProc("GetSystemMetricsForDpi").Call(92, dpi)
				top += int32(frame + padding)
			}
			memory.Call(lParam+unsafe.Sizeof(top), uintptr(unsafe.Pointer(&top)), unsafe.Sizeof(top))
			return r
		}
	case 0x02e0: // WM_DPICHANGED
		var bounds [4]int32
		windows.NewLazySystemDLL("kernel32.dll").NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&bounds)), lParam, unsafe.Sizeof(bounds))
		ok, _, err := h.user.NewProc("SetWindowPos").Call(window, 0, uintptr(bounds[0]), uintptr(bounds[1]), uintptr(bounds[2]-bounds[0]), uintptr(bounds[3]-bounds[1]), 0x14)
		if ok == 0 {
			h.event(fmt.Errorf("window DPI bounds: %w", err))
		}
		return 0
	case 5: // WM_SIZE
		if h.controller != nil {
			h.event(h.resize())
		}
		if h.titlebar && (wParam == 0 || wParam == 2) {
			h.event(h.windowState())
		}
	case 3: // WM_MOVE
		if h.controller != nil {
			h.event(com(h.controller, windowMoved))
		}
	case 2: // WM_DESTROY
		h.window = 0
		h.err = errors.Join(h.err, h.closeView())
		h.user.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := h.user.NewProc("DefWindowProcW").Call(window, uintptr(message), wParam, lParam)
	return r
}

func (h *appWindowHost) resize() error {
	var bounds [4]int32
	ok, _, err := h.user.NewProc("GetClientRect").Call(h.window, uintptr(unsafe.Pointer(&bounds)))
	if ok == 0 {
		return fmt.Errorf("window bounds: %w", err)
	}
	return com(h.controller, windowBounds, uintptr(unsafe.Pointer(&bounds)))
}

func (h *appWindowHost) EnvironmentCompleted(code webviewloader.HRESULT, environment *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	if h.window == 0 {
		return 0
	}
	if code < 0 || environment == nil {
		h.failed(fmt.Errorf("create environment: HRESULT 0x%08x", uint32(code)))
		return 0
	}
	h.environment = (*windowObject)(unsafe.Pointer(environment))
	_ = com(h.environment, windowAddRef)
	handler := h.handler("6c4819f3-c9b7-4260-8127-c9f5bde7f68c")
	handler.table[windowInvoke] = windows.NewCallback(func(_ *windowHandler, code int32, controller *windowObject) uintptr {
		if h.window == 0 {
			return 0
		}
		if code < 0 || controller == nil {
			h.failed(fmt.Errorf("create controller: HRESULT 0x%08x", uint32(code)))
		} else {
			h.controller = controller
			_ = com(controller, windowAddRef)
			h.failed(h.prepare())
		}
		return 0
	})
	h.failed(com(h.environment, windowCreateController, h.window, uintptr(unsafe.Pointer(handler))))
	return 0
}

func (h *appWindowHost) handler(id string) *windowHandler {
	handler := &windowHandler{table: new([4]uintptr), refs: 1}
	iid, _ := windows.GUIDFromString("{" + id + "}")
	unknown := windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	handler.table[windowQuery] = windows.NewCallback(func(self *windowHandler, requested *windows.GUID, result **windowHandler) uintptr {
		if result == nil {
			return 0x80004003
		}
		*result = nil
		if requested == nil || (*requested != iid && *requested != unknown) {
			return 0x80004002
		}
		*result = self
		self.refs++
		return 0
	})
	handler.table[windowAddRef] = windows.NewCallback(func(self *windowHandler) uintptr { self.refs++; return uintptr(self.refs) })
	handler.table[windowRelease] = windows.NewCallback(func(self *windowHandler) uintptr { self.refs--; return uintptr(self.refs) })
	h.handlers = append(h.handlers, handler)
	return handler
}

func (h *appWindowHost) prepare() error {
	var view *windowObject
	if err := com(h.controller, windowGetView, uintptr(unsafe.Pointer(&view))); err != nil {
		return err
	}
	h.view = view
	_ = com(view, windowAddRef)
	_ = com(view, windowRelease) // Balance the output reference; the host owns its AddRef.
	if err := h.settings(); err != nil {
		return err
	}
	for _, event := range []struct {
		slot int
		id   string
		call func(*windowObject) error
	}{
		{windowAddNavigation, "9adbe429-f36d-432b-9ddc-f8881fbd76e3", h.navigation},
		{windowAddNewWindow, "d4c185fe-c81c-4989-97af-2d3fa7ab5651", h.newWindow},
		{windowAddMessage, "57213f19-00e6-49fa-8e07-898ea01ecbd2", h.webMessage},
	} {
		handler := h.handler(event.id)
		call := event.call
		handler.table[windowInvoke] = windows.NewCallback(func(_ *windowHandler, _ *windowObject, args *windowObject) uintptr {
			h.event(call(args))
			return 0
		})
		var token int64
		if err := com(view, event.slot, uintptr(unsafe.Pointer(handler)), uintptr(unsafe.Pointer(&token))); err != nil {
			return err
		}
	}
	if err := h.resize(); err != nil {
		return err
	}
	if err := com(h.controller, windowVisible, 1); err != nil {
		return err
	}
	return h.navigate(appAddress + "/")
}

func (h *appWindowHost) settings() error {
	var settings, nonClient *windowObject
	if err := com(h.view, windowSettings, uintptr(unsafe.Pointer(&settings))); err != nil {
		return err
	}
	defer com(settings, windowRelease)
	iid, _ := windows.GUIDFromString("{0528a73b-e92d-49f4-927a-e547dddaa37d}")
	if err := com(settings, windowQuery, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&nonClient))); err != nil {
		h.runtimeMissing = true
		return err
	}
	defer com(nonClient, windowRelease)
	if err := com(nonClient, windowNonClient, 1); err != nil {
		h.runtimeMissing = true
		return err
	}
	return nil
}

func (h *appWindowHost) text(object *windowObject, slot int) (string, error) {
	var value *uint16
	err := com(object, slot, uintptr(unsafe.Pointer(&value)))
	if value == nil {
		return "", err
	}
	text := windows.UTF16PtrToString(value)
	h.ole.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(value)))
	return text, err
}

func (h *appWindowHost) navigation(args *windowObject) error {
	uri, err := h.text(args, windowEventURI)
	if err != nil {
		return err
	}
	inside, external := appWindowTarget(uri)
	if inside {
		return h.windowFrame(false)
	}
	if err := com(args, windowCancel, 1); err != nil {
		return err
	}
	if external {
		return h.external(uri)
	}
	return nil
}

func (h *appWindowHost) newWindow(args *windowObject) error {
	if err := com(args, windowHandled, 1); err != nil {
		return err
	}
	uri, err := h.text(args, windowEventURI)
	if err != nil {
		return err
	}
	inside, external := appWindowTarget(uri)
	if inside {
		return h.navigate(uri)
	}
	if external {
		return h.external(uri)
	}
	return nil
}

func (h *appWindowHost) webMessage(args *windowObject) error {
	source, err := h.text(args, windowMessageSource)
	if err != nil {
		return err
	}
	message, err := h.text(args, windowMessageString)
	command, ok := appWindowCommand(source, message, err)
	if !ok {
		return fmt.Errorf("window command rejected: %q: %v", message, err)
	}
	switch command {
	case "titlebar":
		if err := h.windowFrame(true); err != nil {
			return err
		}
		return h.windowState()
	case "minimize":
		h.user.NewProc("ShowWindow").Call(h.window, 6)
	case "maximize":
		show := uintptr(3)
		zoomed, _, _ := h.user.NewProc("IsZoomed").Call(h.window)
		if zoomed != 0 {
			show = 9
		}
		h.user.NewProc("ShowWindow").Call(h.window, show)
	case "close":
		ok, _, err := h.user.NewProc("PostMessageW").Call(h.window, 0x10, 0, 0)
		if ok == 0 {
			return fmt.Errorf("window close: %w", err)
		}
	}
	return nil
}

func (h *appWindowHost) windowFrame(titlebar bool) error {
	if h.titlebar == titlebar {
		return nil
	}
	h.titlebar = titlebar
	ok, _, err := h.user.NewProc("SetWindowPos").Call(h.window, 0, 0, 0, 0, 0, 0x27)
	if ok == 0 {
		h.titlebar = !titlebar
		return fmt.Errorf("window frame: %w", err)
	}
	return nil
}

func (h *appWindowHost) windowState() error {
	state := "restored"
	zoomed, _, _ := h.user.NewProc("IsZoomed").Call(h.window)
	if zoomed != 0 {
		state = "maximized"
	}
	text := windows.StringToUTF16Ptr(state)
	return com(h.view, windowPostString, uintptr(unsafe.Pointer(text)))
}

func (h *appWindowHost) navigate(uri string) error {
	text, err := windows.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	return com(h.view, windowNavigate, uintptr(unsafe.Pointer(text)))
}

func (h *appWindowHost) external(uri string) error {
	text, err := windows.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), text, nil, nil, windows.SW_SHOWNORMAL)
}

func (h *appWindowHost) event(err error) {
	if err != nil {
		fmt.Fprintln(h.stderr, "window event:", err)
	}
}

func (h *appWindowHost) failed(err error) {
	if err == nil {
		return
	}
	h.err = errors.Join(h.err, err)
	h.user.NewProc("PostQuitMessage").Call(0)
}

func (h *appWindowHost) closeView() error {
	var err error
	if h.controller != nil {
		err = com(h.controller, windowClose)
	}
	for _, object := range []*windowObject{h.view, h.controller, h.environment} {
		if object != nil {
			_ = com(object, windowRelease)
		}
	}
	h.view, h.controller, h.environment = nil, nil, nil
	return err
}

func (h *appWindowHost) dispose() error {
	err := h.closeView()
	if h.window != 0 {
		ok, _, cause := h.user.NewProc("DestroyWindow").Call(h.window)
		if ok == 0 {
			err = errors.Join(err, fmt.Errorf("destroy window: %w", cause))
		}
	}
	if h.registered {
		ok, _, cause := h.user.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(h.class)), h.instance)
		if ok == 0 {
			err = errors.Join(err, fmt.Errorf("unregister window: %w", cause))
		}
	}
	for _, icon := range h.icons {
		if icon == 0 {
			continue
		}
		ok, _, cause := h.user.NewProc("DestroyIcon").Call(icon)
		if ok == 0 {
			err = errors.Join(err, fmt.Errorf("destroy icon: %w", cause))
		}
	}
	runtime.KeepAlive(h.handlers)
	return err
}
