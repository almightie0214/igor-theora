package main

import (
	"errors"
	"fmt"
	"html"
	"slices"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Only the latest display state needs a UI turn. Slow rendering, a pending
// confirmation and a minimized window must never stop the HTTP reader.
type inbox struct {
	connectionError string
	mu              sync.Mutex
	errors          []string
	portNotice      string
}

func (d *desktop) listen(s *theora.DesktopSession) {
	err := s.Listen(func(e theora.DesktopEvent) {
		if d.closing.Load() {
			return
		}
		if e.Notice != nil {
			if d.notices == nil {
				return
			}
			select {
			case d.notices <- *e.Notice:
				return
			default:
				e.Error = d.language().Say("Windows 알림 전송이 밀려 알림을 보내지 못했습니다.")
			}
		}
		i := &d.inbox
		i.mu.Lock()
		if e.PortNotice != "" {
			i.portNotice = e.PortNotice
		}
		if e.Error != "" {
			if len(i.errors) == 32 {
				i.errors = slices.Delete(i.errors, 0, 1)
			}
			i.errors = append(i.errors, e.Error)
		}
		i.mu.Unlock()
		d.refreshInbox()
	}, func(err error) {
		if d.closing.Load() {
			return
		}
		text := ""
		if err != nil {
			text = d.language().Error(lang.Errorf("콘솔 사건을 다시 연결하는 중 · %w", err))
		}
		d.inbox.mu.Lock()
		d.inbox.connectionError = text
		d.inbox.mu.Unlock()
		d.refreshInbox()
	})
	if d.closing.Load() {
		return
	}
	d.post(func() {
		if d.closing.Load() || s != d.session {
			return
		}
		d.session = nil
		if w := d.window; w != nil {
			d.window = nil
			w.Close()
		}
		for child := range d.children {
			child.Close()
		}
		d.problem(d.language().Say("콘솔 연결이 끊겼습니다"), err, d.connect)
	})
}

func (d *desktop) refreshInbox() {
	select {
	case d.redraw <- struct{}{}:
	default:
	}
}

func (d *desktop) flush() {
	i := &d.inbox
	i.mu.Lock()
	messages := i.errors
	if i.portNotice != "" {
		d.portNotice = i.portNotice
		i.portNotice = ""
	}
	d.connectionError = i.connectionError
	i.errors = nil
	i.mu.Unlock()
	for _, message := range messages {
		d.addError(message)
	}
	d.render()
}

// A local document remains usable even before the server starts. Only
// this exact window may send retry and exit commands.
func (d *desktop) problem(title string, err error, retry func()) {
	if measuring {
		d.failed = errors.Join(d.failed, err)
		if d.session != nil && !d.closing.Load() && !d.session.Closed() {
			d.quit()
			return
		}
		d.exit()
		return
	}
	if d.failure != nil {
		d.failure.Close()
	}
	l, retryButton := d.language(), ""
	if retry != nil {
		retryButton = `<button onclick="chrome.webview.postMessage('retry')">` + l.Say("다시 시도") + `</button>`
	}
	page := fmt.Sprintf(`<!doctype html><html lang="%s"><meta charset="utf-8">
 <meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'">
 <style>:root{color-scheme:light dark;background:Canvas;color:CanvasText;font:15px/1.6 system-ui}main{margin:28px}h1{font-size:20px}p{white-space:pre-wrap;overflow-wrap:anywhere}button{font:inherit;padding:.4em 1em;border-radius:6px;border:1px solid #888;background:transparent;color:inherit;margin-right:8px}button:first-of-type{background:#365bc5;color:white;border-color:#365bc5}</style>
 <main><h1>%s</h1><p>%s</p>
 %s
 <button onclick="chrome.webview.postMessage('exit')">%s</button></main></html>`, l, html.EscapeString(title), html.EscapeString(l.Error(err)), retryButton, l.Say("끝내기"))
	w := application.NewWindow(application.WebviewWindowOptions{Title: "Theora", Width: 550, Height: 340, HTML: page})
	d.failure, d.retry = w, retry
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		d.post(func() {
			if d.failure == w {
				d.failure = nil
				d.retry = nil
				d.quit()
			}
		})
	})
	d.app.Window.Add(w)
	w.Run()
}

func (d *desktop) problemAction(msg string) {
	if msg != "retry" && msg != "exit" {
		return
	}
	w, retry := d.failure, d.retry
	d.failure = nil
	d.retry = nil
	w.Close()
	if msg == "retry" && retry != nil {
		retry()
	} else {
		d.quit()
	}
}
