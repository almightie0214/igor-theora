package sandbox

import (
	"encoding/xml"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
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
	start := 0
	for _, tag := range defenderNextResource.FindAllStringIndex(d.Path, -1) {
		if defenderResource(d.Path[start:tag[0]], dirs, commands) {
			return true
		}
		start = tag[0] + 1
	}
	return defenderResource(d.Path[start:], dirs, commands)
}

// A semicolon is also legal in a filename or script. Only a new resource
// tag terminates the preceding value, e.g. "file:_...; process:_pid:...".
var defenderNextResource = regexp.MustCompile(`;\s*[[:alnum:]_-]+:_`)

func defenderResource(resource string, dirs, commands []string) bool {
	resource = strings.TrimSpace(resource)
	kind, line, ok := strings.Cut(resource, ":_")
	if !ok || filepath.IsAbs(resource) {
		line = resource
	}
	if !strings.EqualFold(kind, "cmdline") {
		return detectionUnder(strings.Trim(strings.TrimSpace(line), "\""), dirs)
	}
	exe, arguments := defenderInvocation(strings.ToLower(line))
	if detectionUnder(exe, dirs) {
		return true
	}
	args, inDir := defenderCommand(arguments, dirs)
	if inDir {
		return true
	}
	if args == "" {
		return false
	}
	for _, command := range commands {
		text, _ := defenderCommand(command, nil)
		if strings.Contains(text, args) {
			return true
		}
	}
	return false
}

func detectionUnder(name string, dirs []string) bool {
	if !filepath.IsAbs(name) {
		return false
	}
	path := normalizedRoot(name)
	for _, dir := range dirs {
		if dir != "" && underRoot(path, normalizedRoot(dir)) {
			return true
		}
	}
	return false
}

// A command can quote a path with spaces or embed it in a shell expression.
const windowsPathStart = `(?:[a-zA-Z]:[/\\]|[/\\]{2})`

var (
	defenderCommandPath = regexp.MustCompile(`(?:^|[\s"'=(:,;&|<>])(` +
		`"` + windowsPathStart + `[^"\r\n]*(?:"|$)|'` + windowsPathStart + `[^'\r\n]*(?:'|$)|` +
		windowsPathStart + `[^\s"';&|<>()]*)`)
	defenderSpaces = regexp.MustCompile(`[\s\v\p{Z}\x{85}]+`)
)

func defenderCommand(line string, dirs []string) (string, bool) {
	var text strings.Builder
	end := 0
	for _, match := range defenderCommandPath.FindAllStringSubmatchIndex(line, -1) {
		start, stop := match[2], match[3]
		if line[start] == '"' || line[start] == '\'' {
			if line[stop-1] == line[start] {
				stop--
			}
			start++
		}
		name := line[start:stop]
		if strings.HasPrefix(line[match[0]:], "://") {
			continue // The slashes following a URI scheme do not start a UNC path.
		}
		if detectionUnder(name, dirs) {
			return "", true
		}
		text.WriteString(defenderSpaces.ReplaceAllString(line[end:start], " "))
		// A truncated script can match part of a recorded command, but a
		// path at either end must still match a complete path operand.
		text.WriteByte(0)
		text.WriteString(normalizedRoot(name))
		text.WriteByte(0)
		end = stop
	}
	text.WriteString(defenderSpaces.ReplaceAllString(line[end:], " "))
	return strings.ToLower(strings.TrimSpace(text.String())), false
}

func defenderInvocation(line string) (exe, args string) {
	line = strings.TrimLeftFunc(line, unicode.IsSpace)
	exe = line
	if quoted, ok := strings.CutPrefix(line, `"`); ok {
		exe, args, _ = strings.Cut(quoted, `"`)
	} else if i := strings.IndexFunc(line, unicode.IsSpace); i >= 0 {
		exe, args = line[:i], line[i:]
	}
	args = strings.TrimLeftFunc(args, unicode.IsSpace)
	if inner, ok := strings.CutPrefix(args, "/d /v:off /s /c "); ok {
		args = inner
		if quoted, ok := strings.CutPrefix(inner, `"`); ok {
			args = strings.TrimSuffix(quoted, `"`)
		}
	}
	return exe, args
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
