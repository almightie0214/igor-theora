package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type devCookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain"`
	Path   string `json:"path"`
}

// consoleLogin opens a Claude Console login window and hands the session cookie it receives to the page, which
// registers it. The cookie is read through the WebView2 protocol because the console marks it HttpOnly.
// Afterwards every cookie outside Theora's own origin is cleared, so the session lives only in Theora's secrets
// and the next login can be another account.
func (d *desktop) consoleLogin() {
	if d.session == nil {
		return
	}
	w := application.NewWindow(application.WebviewWindowOptions{Title: lang.Say("Claude Console 로그인"), URL: claude.ConsoleURL + "/login", Width: 560, Height: 780})
	done := make(chan struct{})
	finished := false
	finish := func(reply map[string]string) {
		if finished {
			return
		}
		finished = true
		close(done)
		data, _ := json.Marshal(reply)
		d.script(fmt.Sprintf("dispatchEvent(new CustomEvent('theora-anthropic-console',{detail:%s}))", data))
	}
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		d.post(func() {
			finish(map[string]string{"error": lang.Say("Claude Console 로그인 창을 닫아 로그인하지 않았습니다")})
		})
	})
	app := d.app.Context()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-app.Done():
				return
			case <-tick.C:
			}
			d.post(func() {
				if finished {
					return
				}
				d.consoleCookie(w, func(session string) {
					if finished {
						return
					}
					finish(map[string]string{"session_key": session})
					d.clearCookies(w, w.Close)
				})
			})
		}
	}()
	d.app.Window.Add(w)
	w.Run()
}

// consoleCookie calls found on the action loop once the console has set its session cookie.
func (d *desktop) consoleCookie(w *application.WebviewWindow, found func(string)) {
	params, _ := json.Marshal(map[string][]string{"urls": {claude.ConsoleURL}})
	// Not ready until the first page loads; the next tick tries again.
	_ = w.CallDevTools("Network.getCookies", string(params), func(result string, err error) {
		var reply struct{ Cookies []devCookie }
		if err != nil || json.Unmarshal([]byte(result), &reply) != nil {
			return
		}
		for _, c := range reply.Cookies {
			if c.Name == claude.ConsoleCookie && c.Value != "" {
				// The protocol callback runs on the UI thread, which must not wait for the action loop.
				go d.post(func() { found(c.Value) })
				return
			}
		}
	})
}

// clearCookies removes every cookie the login left outside Theora's own origin, then calls next on the action loop.
func (d *desktop) clearCookies(w *application.WebviewWindow, next func()) {
	own := ""
	if u, err := url.Parse(d.origin()); err == nil {
		own = u.Hostname()
	}
	err := w.CallDevTools("Network.getAllCookies", "{}", func(result string, err error) {
		var reply struct{ Cookies []devCookie }
		if err == nil && json.Unmarshal([]byte(result), &reply) == nil {
			for _, c := range reply.Cookies {
				if strings.TrimPrefix(c.Domain, ".") == own {
					continue
				}
				params, _ := json.Marshal(map[string]string{"name": c.Name, "domain": c.Domain, "path": c.Path})
				_ = w.CallDevTools("Network.deleteCookies", string(params), func(string, error) {})
			}
		}
		go d.post(next)
	})
	if err != nil {
		next()
	}
}
