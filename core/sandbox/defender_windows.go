package sandbox

import (
	"encoding/xml"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Detection is one Microsoft Defender detection (Operational event 1116).
type Detection struct{ ID, Threat, Path, Process string }

// ParseDefenderEvent reads a rendered event XML.
func ParseDefenderEvent(eventXML string) (Detection, error) {
	var event struct {
		Data []struct {
			Name string `xml:"Name,attr"`
			Text string `xml:",chardata"`
		} `xml:"EventData>Data"`
	}
	if err := xml.Unmarshal([]byte(eventXML), &event); err != nil {
		return Detection{}, err
	}
	var d Detection
	for _, field := range event.Data {
		switch field.Name {
		case "Detection ID":
			d.ID = strings.TrimSpace(field.Text)
		case "Threat Name":
			d.Threat = field.Text
		case "Path":
			d.Path = field.Text
		case "Process Name":
			d.Process = field.Text
		}
	}
	if d.ID == "" {
		return Detection{}, errors.New("Defender event has no Detection ID")
	}
	return d, nil
}

// Concerns reports whether the detection is about a file under one of dirs
// or a process started by one of commands.
func (d Detection) Concerns(dirs, commands []string) bool {
	path := strings.ToLower(d.Path)
	for _, dir := range dirs {
		if dir != "" && strings.Contains(path, strings.ToLower(filepath.Clean(dir))) {
			return true
		}
	}
	line, ok := strings.CutPrefix(path, "cmdline:_")
	if !ok {
		return false
	}
	args := defenderArgs(line)
	if args == "" {
		return false
	}
	for _, command := range commands {
		if strings.Contains(strings.ToLower(strings.Join(strings.Fields(command), " ")), args) {
			return true
		}
	}
	return false
}

func defenderArgs(line string) string {
	line = strings.TrimLeftFunc(line, unicode.IsSpace)
	var args string
	if quoted, ok := strings.CutPrefix(line, `"`); ok {
		_, args, _ = strings.Cut(quoted, `"`)
	} else if i := strings.IndexFunc(line, unicode.IsSpace); i >= 0 {
		args = line[i:]
	}
	args = strings.TrimLeftFunc(args, unicode.IsSpace)
	if inner, ok := strings.CutPrefix(args, "/d /v:off /s /c "); ok {
		args = strings.TrimSuffix(strings.TrimPrefix(inner, `"`), `"`)
	}
	return strings.Join(strings.Fields(args), " ")
}

var (
	wevtapi      = windows.NewLazySystemDLL("wevtapi.dll")
	evtSubscribe = wevtapi.NewProc("EvtSubscribe")
	evtNext      = wevtapi.NewProc("EvtNext")
	evtRender    = wevtapi.NewProc("EvtRender")
	evtClose     = wevtapi.NewProc("EvtClose")
)

// WatchDefender reports newly logged detections on one goroutine until stop is called.
// Stop waits for that goroutine.
func WatchDefender(found func(Detection, error)) (stop func(), err error) {
	const channel = "Microsoft-Windows-Windows Defender/Operational"
	signal, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	quit, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(signal)
		return nil, err
	}
	path, _ := windows.UTF16PtrFromString(channel)
	query, _ := windows.UTF16PtrFromString("*[System[(EventID=1116)]]")
	const evtSubscribeToFutureEvents = 1
	sub, _, err := evtSubscribe.Call(0, uintptr(signal), uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(query)), 0, 0, 0, evtSubscribeToFutureEvents)
	if sub == 0 {
		windows.CloseHandle(quit)
		windows.CloseHandle(signal)
		return nil, fmt.Errorf("EvtSubscribe(%s): %w", channel, err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			index, err := windows.WaitForMultipleObjects([]windows.Handle{signal, quit}, false, windows.INFINITE)
			if err != nil {
				found(Detection{}, err)
				return
			}
			if index == windows.WAIT_OBJECT_0+1 {
				return
			}
			// Reset before draining so events arriving during the drain wake us again.
			if err := windows.ResetEvent(signal); err != nil {
				found(Detection{}, err)
				return
			}
			readDefenderEvents(sub, found)
		}
	})
	return sync.OnceFunc(func() {
		windows.SetEvent(quit)
		wg.Wait()
		evtClose.Call(sub)
		windows.CloseHandle(quit)
		windows.CloseHandle(signal)
	}), nil
}

func readDefenderEvents(sub uintptr, found func(Detection, error)) {
	var handles [16]uintptr
	for {
		var n uint32
		ok, _, err := evtNext.Call(sub, uintptr(len(handles)), uintptr(unsafe.Pointer(&handles[0])), 0, 0, uintptr(unsafe.Pointer(&n)))
		if ok == 0 {
			// A zero timeout may report an empty queue as a timeout.
			if !errors.Is(err, windows.ERROR_NO_MORE_ITEMS) && !errors.Is(err, windows.ERROR_TIMEOUT) {
				found(Detection{}, fmt.Errorf("EvtNext: %w", err))
			}
			return
		}
		for _, h := range handles[:n] {
			d, err := renderDefenderEvent(h)
			evtClose.Call(h)
			found(d, err)
		}
	}
}

func renderDefenderEvent(h uintptr) (Detection, error) {
	const evtRenderEventXML = 1
	var size, count uint32
	_, _, err := evtRender.Call(0, h, evtRenderEventXML, 0, 0, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)))
	if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
		return Detection{}, fmt.Errorf("EvtRender: %w", err)
	}
	buf := make([]uint16, size/2)
	ok, _, err := evtRender.Call(0, h, evtRenderEventXML, uintptr(size), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)))
	if ok == 0 {
		return Detection{}, fmt.Errorf("EvtRender: %w", err)
	}
	return ParseDefenderEvent(windows.UTF16ToString(buf))
}
