package theora

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/almightie0214/igor-theora/core/lang"
)

func ShowFile(path string) error {
	exe, err := exec.LookPath("explorer.exe")
	if err != nil {
		return err
	}
	// Explorer expects only the path, after the comma, to be quoted.
	return shellOpen(exe, `/select,"`+path+`"`)
}

// The separator keeps a program of the same name from being meant.
func openFolder(path string) error { return shellOpen(strings.TrimRight(path, `\`)+`\`, "") }

func openCommand(program string, args []string) error {
	return shellOpen(program, windows.ComposeCommandLine(args))
}

func openProgram(path string) error { return shellOpen(path, "") }

func openAddress(href string) error { return shellOpen(href, "") }

func OpenBrowser(href string) error { return shellOpen(href, "") }

// StartSetup runs a setup of the app, which must outlive the app.
func StartSetup(path, args string) error { return shellOpen(path, args) }

func openText(path string) error { return shellOpen(textProgram(), `"`+path+`"`) }

var queryAssociation = windows.NewLazySystemDLL("shlwapi.dll").NewProc("AssocQueryStringW")

// textProgram is the program for .txt files. One from the Store has no path to start it by, and
// Notepad has one that leads to its own.
func textProgram() string {
	const executable = 2 // ASSOCSTR_EXECUTABLE
	ending, verb := windows.StringToUTF16Ptr(".txt"), windows.StringToUTF16Ptr("open")
	out := make([]uint16, 1<<15)
	size := uint32(len(out))
	hr, _, _ := queryAssociation.Call(0, executable, uintptr(unsafe.Pointer(ending)), uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(&size)))
	if program := windows.UTF16ToString(out); hr == 0 && strings.EqualFold(filepath.Ext(program), ".exe") && !strings.Contains(strings.ToLower(program), `\windowsapps\`) {
		return program
	}
	return "notepad.exe"
}

// opensAddresses tells whether a program registered itself for a scheme.
func opensAddresses(scheme string) bool {
	key, err := registry.OpenKey(registry.CLASSES_ROOT, scheme+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	command, _, err := key.GetStringValue("")
	return err == nil && command != ""
}

// Shell.Application created in this process would still launch children
// in our job. Ask the running desktop's own Application to do the launch.
func shellOpen(target, args string) error {
	if windows.GetShellWindow() == 0 {
		return lang.Errorf("Windows 바탕 화면 셸을 찾을 수 없습니다. 탐색기를 시작한 뒤 다시 시도하세요.")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		// S_FALSE still increments the initialization count. An existing
		// apartment with a different model belongs to the caller.
		switch e, ok := errors.AsType[*ole.OleError](err); {
		case ok && e.Code() == 1:
			defer ole.CoUninitialize()
		case ok && e.Code() == uintptr(windows.RPC_E_CHANGED_MODE):
		default:
			return lang.Errorf("Windows 셸 연결 준비 실패: %w", err)
		}
	} else {
		defer ole.CoUninitialize()
	}
	return launchFromDesktop(target, args)
}

func launchFromDesktop(target, args string) error {
	manager, err := oleutil.CreateObject("Shell.Application")
	if err != nil {
		return lang.Errorf("Windows 셸 연결 실패: %w", err)
	}
	defer manager.Release()
	shell, err := manager.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer shell.Release()
	collection, err := oleutil.CallMethod(shell, "Windows")
	if err != nil {
		return err
	}
	defer collection.Clear()
	if collection.ToIDispatch() == nil {
		return lang.Errorf("Windows 셸 창 목록을 읽을 수 없습니다")
	}
	const desktopClass, needDispatch = 8, 1 // SWC_DESKTOP, SWFO_NEEDDISPATCH
	location := ole.NewVariant(ole.VT_I4, 0)
	var root ole.VARIANT
	var hwnd int32
	desk, err := oleutil.CallMethod(collection.ToIDispatch(), "FindWindowSW", &location, &root, desktopClass, &hwnd, needDispatch)
	if err != nil {
		return lang.Errorf("Windows 바탕 화면 조회 실패: %w", err)
	}
	defer desk.Clear()
	if desk.ToIDispatch() == nil {
		return lang.Errorf("Windows 바탕 화면이 열려 있지 않습니다")
	}
	doc, err := oleutil.GetProperty(desk.ToIDispatch(), "Document")
	if err != nil {
		return err
	}
	defer doc.Clear()
	if doc.ToIDispatch() == nil {
		return lang.Errorf("Windows 바탕 화면 문서를 찾을 수 없습니다")
	}
	app, err := oleutil.GetProperty(doc.ToIDispatch(), "Application")
	if err != nil {
		return err
	}
	defer app.Clear()
	if app.ToIDispatch() == nil {
		return lang.Errorf("탐색기에 실행을 요청할 수 없습니다")
	}
	result, err := oleutil.CallMethod(app.ToIDispatch(), "ShellExecute", target, args, "", "open", 1)
	if result != nil {
		result.Clear()
	}
	return err
}
