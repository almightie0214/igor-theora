package desktop

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"

	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi = windows.NewLazySystemDLL("dwmapi.dll")
)

// Works tells whether windows can be worked on this computer.
func (d *Desk) Works() bool { return true }

// Link tells of the desktop. Windows keeps programs from nothing here.
func (d *Desk) Link(context.Context) Link { return Link{} }

// Close leaves nothing behind.
func (d *Desk) Close() error { return nil }

// SetLink is for desktops that need a link.
func (d *Desk) SetLink(context.Context, bool) error { return errors.ErrUnsupported }

func text(proc string, h uintptr) string {
	out := make([]uint16, 512)
	n, _, _ := user32.NewProc(proc).Call(h, uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)))
	return windows.UTF16ToString(out[:n])
}

func titleOf(h uintptr) string { return text("GetWindowTextW", h) }
func classOf(h uintptr) string { return text("GetClassNameW", h) }

func processOf(h uintptr) uint32 {
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	return pid
}

func rootOf(h uintptr) uintptr {
	const root = 2
	top, _, _ := user32.NewProc("GetAncestor").Call(h, root)
	return top
}

func (a *automation) front() int { return int(front()) }

func front() uintptr { return uintptr(windows.GetForegroundWindow()) }

func programOf(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	path := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(path))
	if windows.QueryFullProcessImageName(h, 0, &path[0], &size) != nil {
		return ""
	}
	return windows.UTF16ToString(path[:size])
}

// describesItself gives the name that a program has for people.
func describesItself(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	info := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&info[0])) != nil {
		return ""
	}
	var langs *[2]uint16
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&info[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&langs), &n) != nil || n < 4 {
		return ""
	}
	const digits = "0123456789abcdef"
	var key strings.Builder
	for _, word := range langs {
		for shift := 12; shift >= 0; shift -= 4 {
			key.WriteByte(digits[word>>shift&15])
		}
	}
	var name *uint16
	if windows.VerQueryValue(unsafe.Pointer(&info[0]), `\StringFileInfo\`+key.String()+`\FileDescription`, unsafe.Pointer(&name), &n) != nil || n == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16PtrToString(name))
}

// eachWindow goes through the windows from the one in front.
func eachWindow(parent uintptr, visit func(uintptr)) {
	const next, child, first = 2, 5, 0
	get := user32.NewProc("GetWindow")
	h, _, _ := get.Call(parent, child)
	for seen := 0; h != 0 && seen < 10_000; seen++ {
		visit(h)
		h, _, _ = get.Call(h, next)
	}
}

// windows lists what is open, from the window in front.
func (a *automation) windows() (list []Window, err error) {
	desktop, _, _ := user32.NewProc("GetDesktopWindow").Call()
	names := map[string]string{}
	eachWindow(desktop, func(h uintptr) {
		if w, ok := windowOf(h, names); ok {
			list = append(list, w)
		}
	})
	return list, nil
}

// windowOf tells of a window that a person can see. One of another virtual desktop they cannot.
func windowOf(h uintptr, names map[string]string) (Window, bool) {
	if !windows.IsWindowVisible(windows.HWND(h)) {
		return Window{}, false
	}
	var cloaked uint32
	const isCloaked = 14
	dwmapi.NewProc("DwmGetWindowAttribute").Call(h, isCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	at := boundsOf(h)
	if cloaked != 0 || !minimized(h) && (at.right-at.left < 8 || at.bottom-at.top < 8) {
		return Window{}, false
	}
	w := Window{ID: int(h), Title: titleOf(h), pid: processOf(h)}
	class := classOf(h)
	if class == "ApplicationFrameWindow" { // It holds the window of a program from the Store.
		eachWindow(h, func(inner uintptr) {
			if pid := processOf(inner); pid != w.pid && classOf(inner) == "Windows.UI.Core.CoreWindow" {
				w.pid = pid
			}
		})
	}
	path := programOf(w.pid)
	if path == "" {
		return Window{}, false
	}
	w.App = strings.ToLower(filepath.Base(path))
	name, known := names[path]
	if !known {
		name = describesItself(path)
		names[path] = name
	}
	if w.Name = name; name == "" {
		w.Name = strings.TrimSuffix(w.App, ".exe")
	}
	if w.Reach = reachOf(w.App, class); w.pid == uint32(os.Getpid()) || w.pid == uint32(os.Getppid()) {
		w.Reach = None
	}
	return w, true
}

func minimized(h uintptr) bool {
	yes, _, _ := user32.NewProc("IsIconic").Call(h)
	return yes != 0
}

// boundsOf leaves out the edge that Windows draws nothing in.
func boundsOf(h uintptr) (r rect) {
	const extended = 9
	if hr, _, _ := dwmapi.NewProc("DwmGetWindowAttribute").Call(h, extended, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr != 0 || r == (rect{}) {
		return wholeOf(h)
	}
	return r
}

func wholeOf(h uintptr) (r rect) {
	user32.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&r)))
	return r
}

const (
	noSize, noMove, noActivate = 1, 2, 16
	bottom, top                = 1, 0
	topmost, notTopmost        = ^uintptr(0), ^uintptr(1)
)

func place(h, after uintptr) {
	user32.NewProc("SetWindowPos").Call(h, after, 0, 0, 0, 0, noSize|noMove|noActivate)
}

// before puts a window before the others without giving it the focus. What it gives back puts it where it was.
func before(h uintptr) func() {
	const above, style, isTopmost = 3, ^uintptr(19), 8
	over, _, _ := user32.NewProc("GetWindow").Call(h, above)
	look, _, _ := user32.NewProc("GetWindowLongPtrW").Call(h, style)
	place(h, topmost)
	return func() {
		if look&isTopmost != 0 {
			return
		}
		place(h, notTopmost)
		if over != 0 {
			place(h, over)
		}
	}
}

func (a *automation) boundsOf(id int) rect { return boundsOf(uintptr(id)) }

// find gives a window that is there still, and says why it cannot be worked.
func (a *automation) find(id int) (Window, error) {
	h := uintptr(id)
	w, ok := windowOf(h, map[string]string{})
	if !ok || rootOf(h) != h {
		return w, lang.Errorf("그런 창이 없다. apps로 다시 찾는다")
	}
	if hung, _, _ := user32.NewProc("IsHungAppWindow").Call(h); hung != 0 {
		return w, lang.Errorf("그 앱이 응답하지 않는다")
	}
	return w, nil
}

// unhide brings back a window that is minimized, behind the others, for nothing is drawn of it then.
func (a *automation) unhide(w Window) error {
	if h := uintptr(w.ID); minimized(h) {
		const showNoActivate = 4
		user32.NewProc("ShowWindow").Call(h, showNoActivate)
		place(h, bottom)
		time.Sleep(300 * time.Millisecond)
	}
	return nil
}

// readAwake reads a window. A program made of web pages has nothing to tell of one that was covered all along, as it did not draw it. It
// is shown for a moment then, without the focus, after which it tells what changes there too.
func (a *automation) readAwake(ctx context.Context, w Window) ([]*element, error) {
	h := uintptr(w.ID)
	pages := false
	var in func(uintptr)
	in = func(h uintptr) {
		pages = pages || strings.HasPrefix(classOf(h), "Chrome_WidgetWin_")
		eachWindow(h, in)
	}
	in(h)
	lacks := func(all []*element) bool {
		return pages && !slices.ContainsFunc(all, func(e *element) bool { return e.document && !e.hidden })
	}
	all, err := a.read(w)
	if err != nil || !lacks(all) {
		return all, err
	}
	defer before(h)()
	at := wholeOf(h)
	for _, by := range []int32{1, 0} { // Only when a window moves does such a program look again whether it is covered.
		user32.NewProc("SetWindowPos").Call(h, topmost, uintptr(at.left+by), uintptr(at.top), 0, 0, noSize|noActivate)
		time.Sleep(20 * time.Millisecond)
	}
	for began := time.Now(); lacks(all) && time.Since(began) < time.Second && ctx.Err() == nil; {
		letGo(all)
		time.Sleep(25 * time.Millisecond)
		if all, err = a.read(w); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// refusedBy tells apart that Windows keeps a program from being worked.
func refusedBy(err error, w Window) error {
	if code, ok := errors.AsType[*ole.OleError](err); ok && uint32(code.Code()) == uint32(0x80070005) {
		return lang.Errorf("%s: 관리자 권한으로 띄운 앱이라 Windows가 막는다", w.Name)
	}
	return err
}

// capture has a window draw itself, whatever covers it.
func (a *automation) capture(id int, at rect) (*image.RGBA, error) {
	h := uintptr(id)
	whole := wholeOf(h)
	width, height := int(whole.right-whole.left), int(whole.bottom-whole.top)
	screen, _, _ := user32.NewProc("GetDC").Call(0)
	defer user32.NewProc("ReleaseDC").Call(0, screen)
	dc, _, err := gdi32.NewProc("CreateCompatibleDC").Call(screen)
	if dc == 0 {
		return nil, err
	}
	defer gdi32.NewProc("DeleteDC").Call(dc)
	header := struct {
		size                    uint32
		width, height           int32
		planes, bits            uint16
		compression, imageSize  uint32
		perMeterX, perMeterY    int32
		colors, importantColors uint32
	}{size: 40, width: int32(width), height: -int32(height), planes: 1, bits: 32}
	var pixels unsafe.Pointer
	bitmap, _, err := gdi32.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bitmap == 0 {
		return nil, err
	}
	defer gdi32.NewProc("DeleteObject").Call(bitmap)
	before, _, _ := gdi32.NewProc("SelectObject").Call(dc, bitmap)
	defer gdi32.NewProc("SelectObject").Call(dc, before)
	const all = 2 // also what the graphics card draws
	if ok, _, err := user32.NewProc("PrintWindow").Call(h, dc, all); ok == 0 {
		return nil, err
	}
	raw := unsafe.Slice((*byte)(pixels), width*height*4)
	out := image.NewRGBA(image.Rect(0, 0, int(at.right-at.left), int(at.bottom-at.top)))
	left, high := int(at.left-whole.left), int(at.top-whole.top)
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			if x+left < 0 || x+left >= width || y+high < 0 || y+high >= height {
				continue
			}
			from, to := raw[((y+high)*width+x+left)*4:], out.Pix[out.PixOffset(x, y):]
			to[0], to[1], to[2], to[3] = from[2], from[1], from[0], 255
		}
	}
	return out, nil
}
