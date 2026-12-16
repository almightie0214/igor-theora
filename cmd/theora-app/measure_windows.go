package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

const probe = `(async()=>{
 if (window.theoraMeasuring) return
 window.theoraMeasuring=true
 const frame=()=>new Promise(resolve=>requestAnimationFrame(resolve))
 const paths=['tasks','conversations','projects','accounts','health']
 while (!document.querySelector('main.main textarea') || !paths.every(p=>
   performance.getEntriesByType('resource').some(r=>new URL(r.name).pathname==='/api/'+p && r.responseStatus===200))) await frame()
 await document.fonts.ready
 await frame()
 await frame()
 chrome.webview.postMessage('ready')
})()`

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var countHandles = kernel.NewProc("GetProcessHandleCount")
var memory = kernel.NewProc("K32GetProcessMemoryInfo")

func privateBytes(h windows.Handle) (uintptr, error) {
	var m struct {
		Size, Faults uint32
		Counters     [8]uintptr
		Private      uintptr
	}
	m.Size = uint32(unsafe.Sizeof(m))
	if ok, _, err := memory.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.Size)); ok == 0 {
		return 0, err
	}
	return m.Private, nil
}

func sample(round int) error {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	var handles uint32
	h := windows.CurrentProcess()
	if ok, _, err := countHandles.Call(uintptr(h), uintptr(unsafe.Pointer(&handles))); ok == 0 {
		return err
	}
	size, err := privateBytes(h)
	if err == nil {
		log.Printf("sample %d %d %d %d %d", round, size, handles, runtime.NumGoroutine(), stats.HeapAlloc)
	}
	return err
}

// Remember parents across snapshots so orphaned renderers still count.
func webviews(family map[uint32]bool) (int, uintptr, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, 0, err
	}
	defer windows.CloseHandle(h)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	parents := map[uint32]uint32{}
	for err = windows.Process32First(h, &p); err == nil; err = windows.Process32Next(h, &p) {
		if strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), "msedgewebview2.exe") {
			parents[p.ProcessID] = p.ParentProcessID
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return 0, 0, err
	}
	for added := true; added; {
		added = false
		for id, parent := range parents {
			if !family[id] && family[parent] {
				family[id] = true
				added = true
			}
		}
	}
	n, total := 0, uintptr(0)
	for id := range parents {
		if !family[id] {
			continue
		}
		child, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, id)
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		size, err := privateBytes(child)
		windows.CloseHandle(child)
		if err != nil {
			return 0, 0, err
		}
		n++
		total += size
	}
	return n, total, nil
}

func (d *desktop) measure() {
	var err error
	for i := 1; i <= d.cycles; i++ {
		if err = d.cycle(i); err != nil {
			err = fmt.Errorf("%d회 · %w", i, err)
			break
		}
	}
	d.post(func() {
		d.failed = err
		if err == nil {
			log.Print("complete")
		} else {
			log.Print(err)
		}
		d.quit()
	})
}

func (d *desktop) cycle(i int) error {
	start := time.Now()
	window := make(chan *application.WebviewWindow, 1)
	d.post(func() { d.open(); window <- d.window })
	w := <-window
	select {
	case msg := <-d.ready:
		if msg != "ready" {
			return fmt.Errorf("unexpected %q", msg)
		}
	case <-time.After(20 * time.Second):
		return errors.New("화면 준비 신호가 없습니다")
	}
	family := map[uint32]bool{uint32(os.Getpid()): true}
	n, total, err := webviews(family)
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("WebView2 프로세스를 찾지 못했습니다")
	}
	log.Printf("load %d %d %d %d", i, time.Since(start).Milliseconds(), n, total)
	if i == 1 {
		if err := d.checkLinks(w); err != nil {
			return err
		}
	}
	start = time.Now()
	w.Close()
	for {
		time.Sleep(40 * time.Millisecond)
		n, _, err = webviews(family)
		if err != nil {
			return err
		}
		if n == 0 && len(d.app.Window.GetAll()) == 0 {
			break
		}
		if time.Since(start) > 10*time.Second {
			return fmt.Errorf("창을 닫은 뒤 WebView2 %d개, 창 %d개 남음", n, len(d.app.Window.GetAll()))
		}
	}
	log.Printf("zero %d %d", i, time.Since(start).Milliseconds())
	if i%10 == 0 || i == d.cycles {
		return sample(i)
	}
	return nil
}

func (d *desktop) checkLinks(w *application.WebviewWindow) error {
	w.ExecJSNow(`(()=>{open('/api/health','_blank');const blank=open('about:blank');blank.location.href='https://example.invalid/auth'
 const a=document.createElement('a');a.target='_blank';a.href='https://example.invalid/link';document.body.append(a);a.click();a.remove()})()`)
	want := map[string]bool{"linked": true, "open https://example.invalid/auth": true, "open https://example.invalid/link": true}
	for len(want) > 0 {
		select {
		case msg := <-d.ready:
			if !want[msg] {
				return errors.New("예상하지 않은 새 창 요청")
			}
			delete(want, msg)
			if msg == "linked" {
				d.post(func() {
					for child := range d.children {
						child.Close()
					}
				})
			}
		case <-time.After(10 * time.Second):
			return errors.New("새 창 요청이 전달되지 않았습니다")
		}
	}
	return nil
}

// Sample the running renderer without exposing a debugging port or retaining
// references to documents. At most one sample may be outstanding.
func (d *desktop) observe(interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-d.app.Context().Done():
			return
		case <-tick.C:
			w := make(chan *application.WebviewWindow, 1)
			d.post(func() { w <- d.window })
			select {
			case <-d.app.Context().Done():
				return
			case window := <-w:
				if window == nil {
					continue
				}
				if err := observeWindow(window); err != nil {
					log.Print("창 측정 실패 · ", err)
				}
			}
		}
	}
}

func observeWindow(w *application.WebviewWindow) error {
	var heap struct{ UsedSize float64 }
	var dom struct{ Nodes, JSEventListeners, Documents int }
	if err := metric(w, "Runtime.getHeapUsage", &heap); err != nil {
		return err
	}
	if err := metric(w, "Memory.getDOMCounters", &dom); err != nil {
		return err
	}
	size, err := privateBytes(windows.CurrentProcess())
	if err != nil {
		return err
	}
	log.Printf("observe private=%d js=%.0f documents=%d nodes=%d listeners=%d", size, heap.UsedSize, dom.Documents, dom.Nodes, dom.JSEventListeners)
	return nil
}

func metric(w *application.WebviewWindow, method string, dst any) error {
	type result struct {
		data string
		err  error
	}
	response := make(chan result, 1)
	err := w.CallDevTools(method, "{}", func(data string, err error) { response <- result{data, err} })
	if err != nil {
		return err
	}
	select {
	case r := <-response:
		if r.err != nil {
			return r.err
		}
		return json.Unmarshal([]byte(r.data), dst)
	case <-time.After(10 * time.Second):
		return fmt.Errorf("%s 응답 없음", method)
	}
}
