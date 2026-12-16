package theora

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

type DesktopEvent struct {
	Line       string
	Executable string
	store.PushNotice
}

type consoleOutput struct {
	terminal   io.Writer
	executable string
	mu         sync.Mutex
	lines      []DesktopEvent
	clients    map[chan DesktopEvent]bool
}

func (o *consoleOutput) Write(p []byte) (int, error) {
	o.publish(DesktopEvent{Line: strings.TrimSpace(string(p))})
	return o.terminal.Write(p)
}

func (o *consoleOutput) publish(e DesktopEvent) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e.Line != "" {
		if len(o.lines) == 32 {
			o.lines = slices.Delete(o.lines, 0, 1)
		}
		o.lines = append(o.lines, e)
	}
	for ch := range o.clients {
		select {
		case ch <- e:
		default:
			delete(o.clients, ch)
			close(ch)
		}
	}
}

// Require the file secret explicitly, in addition to normal console auth.
// A browser automatically sends the HttpOnly cookie, but cannot read it.
func desktopRequest(w http.ResponseWriter, r *http.Request) bool {
	cookie, err := r.Cookie("theora_console")
	if err != nil || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+cookie.Value)) != 1 {
		http.Error(w, "앱 인증이 필요합니다", http.StatusForbidden)
		return false
	}
	return true
}

func (o *consoleOutput) stream(w http.ResponseWriter, r *http.Request) {
	if !desktopRequest(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	ch := make(chan DesktopEvent, 64)
	ch <- DesktopEvent{Executable: o.executable}
	o.mu.Lock()
	for _, line := range o.lines {
		ch <- line
	}
	o.clients[ch] = true
	o.mu.Unlock()
	defer func() { o.mu.Lock(); delete(o.clients, ch); o.mu.Unlock() }()
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	for rc.Flush() == nil {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok || enc.Encode(e) != nil {
				return
			}
		}
	}
}

func (a *consoleAPI) shutdownConsole(w http.ResponseWriter, r *http.Request) {
	if !desktopRequest(w, r) {
		return
	}
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	if a.releaseRuns != nil {
		http.Error(w, "이미 종료 중입니다", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	last := ""
	release, err := stopRuns(a.home, a.db, func(line string) {
		if line != last {
			last = line
			enc.Encode(shutdownUpdate{Waiting: line})
			rc.Flush()
		}
	})
	if err != nil {
		enc.Encode(shutdownUpdate{Failure: err.Error()})
		return
	}
	a.releaseRuns = release
	enc.Encode(shutdownUpdate{Waiting: "콘솔 종료와 샌드박스 정리 중", Closing: true})
	rc.Flush()
	a.shutdown()
}

type shutdownUpdate struct {
	Waiting, Failure string
	Closing          bool
}

func (a *consoleAPI) allowRuns() error {
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	if a.releaseRuns != nil {
		return a.releaseRuns()
	}
	return nil
}

type existingServer string

func (s existingServer) Error() string { return "콘솔이 이미 떠 있음: http://" + string(s) }

// The stop event closes before the final database write. Wait for every
// shared run lock, including runs between registration and stop readiness.
func stopRuns(home string, db *store.Store, progress func(string)) (func() error, error) {
	for {
		release, ok, err := fileio.TryLockFile(filepath.Join(home, "data", "runs.lock"))
		if err != nil || ok {
			return release, err
		}
		ids, err := db.TaskIDs()
		if err != nil {
			return nil, err
		}

		var waiting []string
		for _, id := range ids {
			running, err := db.Running(id)
			if err != nil {
				return nil, err
			}
			if !running {
				continue
			}
			if _, err = db.RequestStop(id, store.StopRequest{By: "person", Where: "앱 끝내기", Why: "사람이 멈춤"}); err != nil {
				return nil, err
			}
			waiting = append(waiting, id)
		}

		if len(waiting) > 0 {
			progress("Task 멈춤 대기 · " + strings.Join(waiting, ", "))
		} else {
			progress("Task 실행 준비 또는 결과 기록과 정리 대기")
		}
		time.Sleep(250 * time.Millisecond)
	}
}
