package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows/registry"
)

//go:embed links.js
var links string

type preferences struct {
	X, Y, Width, Height    int
	Maximised, QuitOnClose bool
	// Empty for the usual key, or off.
	Hotkey string
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func (d *desktop) configPath() string { return filepath.Join(d.home, "config", "desktop.json") }
func (d *desktop) load() error {
	var p preferences
	if _, err := fileio.ReadJSON(d.configPath(), &p, true); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	d.settings = p
	return nil
}
func (d *desktop) save(p preferences) {
	if p == d.settings {
		return
	}
	data, err := json.Marshal(p)
	if err == nil {
		err = fileio.WriteFile(d.configPath(), data, 0600)
	}
	if err != nil {
		d.report(lang.Errorf("앱 설정 저장 실패 · %w", err))
		return
	}
	d.settings = p
}

func (d *desktop) startup(change *bool) (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	value := `"` + exe + `"`
	if change == nil {
		key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		defer key.Close()
		v, _, err := key.GetStringValue(d.id)
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return strings.EqualFold(v, value), err
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()
	if *change {
		return true, key.SetStringValue(d.id, value)
	}
	err = key.DeleteValue(d.id)
	if errors.Is(err, registry.ErrNotExist) {
		err = nil
	}
	return false, err
}

func (d *desktop) options(login string) application.WebviewWindowOptions {
	o := application.WebviewWindowOptions{Name: "console", Title: "Theora", URL: login, Width: 1100, Height: 760, MinWidth: 320,
		Frameless: true, Windows: application.WindowsWindow{WebView2CompositionHosting: true}}
	p := d.settings
	if p.Maximised {
		o.StartState = application.WindowStateMaximised
	}
	if p.Width > 0 && p.Height > 0 {
		for _, screen := range d.app.Screen.GetAll() {
			b := screen.WorkArea
			if p.X+64 < b.X || p.X > b.X+b.Width-64 || p.Y < b.Y || p.Y > b.Y+b.Height-48 {
				continue
			}
			o.X, o.Y, o.Width, o.Height = p.X, p.Y, min(p.Width, b.Width), min(p.Height, b.Height)
			o.InitialPosition = application.WindowXY
			break
		}
	}
	return o
}

func (d *desktop) remember(w *application.WebviewWindow) {
	if w.IsMinimised() {
		return
	}
	p := d.settings
	p.Maximised = w.IsMaximised()
	if !p.Maximised {
		p.X, p.Y = w.Position()
		p.Width, p.Height = w.Size()
	}
	d.save(p)
}

func (d *desktop) open() {
	if d.failure != nil {
		d.failure.Show().Focus()
		return
	}
	if d.session == nil || d.closing.Load() {
		return
	}
	if w := d.window; w != nil {
		if w.IsMinimised() {
			w.Restore()
		}
		w.Show().Focus()
		d.navigate()
		return
	}
	login, err := d.session.Login()
	if err != nil {
		d.problem(d.language().Say("창 로그인 실패"), err, d.open)
		return
	}
	// The login redirect preserves this fragment without sending it to the server.
	w := application.NewWindow(d.options(login + "#theora-console"))
	d.window = w
	d.loaded = false
	var allow atomic.Bool
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if allow.Load() || d.closing.Load() {
			return
		}
		// Capture geometry before Wails destroys the native handle.
		e.Cancel()
		d.post(func() {
			if d.window != w {
				allow.Store(true)
				w.Close()
				return
			}
			if d.settings.QuitOnClose {
				d.quit()
				return
			}
			allow.Store(true)
			d.closeWindow(w)
		})
	})
	var maximised bool
	update := func(*application.WindowEvent) {
		d.post(func() {
			if d.window == w && d.loaded && maximised != w.IsMaximised() {
				maximised = w.IsMaximised()
				d.render()
			}
		})
	}
	w.OnWindowEvent(events.Windows.WindowMaximise, update)
	w.OnWindowEvent(events.Windows.WindowRestore, update)
	// A monitor change can leave the CSS viewport dimensions unchanged.
	w.OnWindowEvent(events.Windows.WindowDPIChanged, func(*application.WindowEvent) {
		d.post(func() {
			if d.window == w && d.loaded {
				d.script("requestAnimationFrame(() => dispatchEvent(new Event('theora-dpi')))")
			}
		})
	})
	w.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		d.post(func() {
			if d.window != w {
				return
			}
			maximised = w.IsMaximised()
			d.loaded = true
			d.script(links)
			d.render()
			d.navigate()
			if measuring {
				d.script(probe)
			}
		})
	})
	d.app.Window.Add(w)
	w.Run()
}

func (d *desktop) closeWindow(w *application.WebviewWindow) {
	if d.window == w {
		d.remember(w)
		d.window = nil
		w.Close()
	}
}

func (d *desktop) origin() string {
	return d.session.Origin()
}

func (d *desktop) script(code string) {
	if d.window != nil && d.session != nil {
		d.window.ExecJSNow(fmt.Sprintf("if (location.origin===%q && window===top) {%s}", d.origin(), code))
	}
}

func (d *desktop) showShutdown(line string) {
	data, _ := json.Marshal(line)
	d.script(fmt.Sprintf("window.theoraDesktop={...window.theoraDesktop,stopping:%s};dispatchEvent(new Event('theora-desktop'))", data))
}

func (d *desktop) navigate() {
	if d.target == "" || !d.loaded {
		return
	}
	path, _ := json.Marshal(d.target)
	state := "{}"
	if d.target == newChat {
		state = "{tab:true}"
	}
	d.script(fmt.Sprintf("history.pushState(%s,'',%s);dispatchEvent(new PopStateEvent('popstate'))", state, path))
	d.target = ""
}

type appError struct {
	ID         int       `json:"id"`
	Text       string    `json:"text"`
	RecordedAt time.Time `json:"recorded_at"`
}

func (d *desktop) language() lang.Language { return config.Language(d.home) }

func (d *desktop) report(err error) {
	d.addError(d.language().Error(err))
	d.render()
}

func (d *desktop) addError(text string) {
	if measuring {
		log.Print(text)
	}
	if len(d.errors) == 32 {
		d.errors = slices.Delete(d.errors, 0, 1)
	}
	d.errorID++
	d.errors = append(d.errors, appError{ID: d.errorID, Text: text, RecordedAt: time.Now()})
}

func (d *desktop) render() {
	if d.window == nil || d.session == nil {
		return
	}
	auto, err := d.startup(nil)
	helper, problem := config.AdminProgram("theora-admin.exe")
	state := map[string]any{"maximised": d.window.IsMaximised(), "connectionError": d.connectionError, "quit": d.settings.QuitOnClose, "startup": auto, "errors": d.errors, "helper": helper, "repairing": d.repairing, "registration": d.registration}
	state["portNotice"] = d.portNotice
	state["hotkey"], state["hotkeyError"] = d.settings.hotkey(), d.hotkeyError
	if err != nil {
		state["error"] = d.language().Error(err)
	}
	if problem != nil {
		state["helperError"] = d.language().Error(problem)
	}
	data, _ := json.Marshal(state)
	d.script(fmt.Sprintf("window.theoraDesktop=%s;dispatchEvent(new Event('theora-desktop'))", data))
}

func (d *desktop) browser() {
	if d.session != nil {
		href, err := d.session.Login()
		if err != nil {
			d.problem(d.language().Say("브라우저 로그인 실패"), err, d.browser)
			return
		}
		d.external(href)
	}
}

func (d *desktop) external(href string) {
	u, err := url.Parse(href)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return
	}
	if err := theora.OpenBrowser(href); err != nil {
		d.report(lang.Errorf("기본 브라우저 열기 실패 · %w", err))
	}
}

func (d *desktop) receive(w application.Window, msg string, info *application.OriginInfo) {
	d.post(func() {
		if w == d.failure && d.failure != nil {
			d.problemAction(msg)
			return
		}
		if (d.window != w && !d.children[w]) || info == nil || d.session == nil {
			return
		}
		prefix := d.origin() + "/"
		if !strings.HasPrefix(info.Origin, prefix) || !strings.HasPrefix(info.TopOrigin, prefix) {
			return
		}
		if href, ok := strings.CutPrefix(msg, "open "); ok {
			if strings.HasPrefix(href, prefix) {
				d.openDocument(href)
			} else {
				d.external(href)
			}
			return
		}
		if w == d.window {
			d.command(msg)
		}
	})
}

func (d *desktop) openDocument(href string) {
	w := application.NewWindow(application.WebviewWindowOptions{Title: "Theora", URL: href, Width: 920, Height: 700})
	d.children[w] = true
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) { d.post(func() { delete(d.children, w) }) })
	w.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		d.post(func() {
			if d.session == nil || !d.children[w] {
				return
			}
			w.ExecJSNow(fmt.Sprintf("if(location.origin===%q){%s}", d.origin(), links))
		})
	})
	d.app.Window.Add(w)
	w.Run()
}

func (d *desktop) command(msg string) {
	switch msg {
	case "dismiss-port":
		d.portNotice = ""
		d.render()
	case "minimize":
		d.window.Minimise()
	case "maximize":
		d.window.ToggleMaximise()
	case "close":
		d.window.Close()
	case "ready":
		if measuring {
			select {
			case d.ready <- struct{}{}:
			default:
			}
		}
	case "quit-on", "quit-off":
		p := d.settings
		p.QuitOnClose = msg == "quit-on"
		d.save(p)
		d.render()
	case "startup-on", "startup-off":
		on := msg == "startup-on"
		if _, err := d.startup(&on); err != nil {
			d.report(err)
		}
		d.render()
	case "sandbox-status":
		d.checkRegistration()
	case "register", "profile":
		d.repair(msg)
	default:
		if open, ok := d.openers()[msg]; ok {
			open()
		} else {
			d.argument(msg)
		}
	}
}

// openers are the messages that open a browser or window outside the console.
func (d *desktop) openers() map[string]func() {
	return map[string]func(){"browser": d.browser, "phone": d.phone, "anthropic-console": d.consoleLogin}
}

// argument handles the messages that carry a value after their name.
func (d *desktop) argument(msg string) {
	if start, ok := strings.CutPrefix(msg, "pick-folder "); ok {
		d.pickFolder(start)
	} else if raw, ok := strings.CutPrefix(msg, "seen-error "); ok {
		d.seenError(raw)
	} else if key, ok := strings.CutPrefix(msg, "hotkey "); ok {
		d.changeHotkey(key)
	} else if raw, ok := strings.CutPrefix(msg, "waiting "); ok {
		d.showWaiting(raw)
	}
}

// seenError takes away an error the person has looked at.
func (d *desktop) seenError(raw string) {
	id, err := strconv.Atoi(raw)
	if err != nil {
		return
	}
	d.errors = slices.DeleteFunc(d.errors, func(e appError) bool { return e.ID == id })
	d.render()
}

func (d *desktop) checkRegistration() {
	go func() {
		err := sandbox.CheckRegistration(d.app.Context())
		d.post(func() {
			d.registration = d.language().Error(err)
			d.render()
		})
	}()
}

func (d *desktop) repair(action string) {
	if d.repairing != "" {
		return
	}
	d.repairing = action
	d.render()
	go func() {
		err := sandbox.RepairRegistration(d.app.Context(), d.home, action == "profile")
		d.post(func() {
			d.repairing = ""
			d.checkRegistration()
			if err != nil {
				d.addError(d.language().Error(err))
			}
			d.render()
		})
	}()
}
