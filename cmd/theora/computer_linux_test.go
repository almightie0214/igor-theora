package main_test

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

//go:embed testdata/desk.py
var deskFixture string

// linuxDesk is a desktop without a screen.
type linuxDesk struct {
	t            *testing.T
	folder, code string
	env          []string // for its programs
}

func needs(t *testing.T, programs ...string) {
	t.Helper()
	for _, name := range programs {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s is not here, so this desktop is not tried", name)
		}
	}
	if out, err := exec.Command("python3", "-c", `import gi; gi.require_version("Gtk", "3.0"); from gi.repository import Gtk`).CombinedOutput(); err != nil {
		t.Skipf("GTK for Python is not here, so this desktop is not tried: %s", out)
	}
}

func newLinuxDesk(t *testing.T) *linuxDesk {
	t.Helper()
	run, err := os.MkdirTemp("", "desk") // The name of a socket may not be long.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // The console ended before this.
		left, err := filepath.Glob(filepath.Join(run, "theora", "*"))
		if err = errors.Join(err, os.RemoveAll(run)); err != nil || len(left) > 0 {
			t.Errorf("the console left %v, %v", left, err)
		}
	})
	d := &linuxDesk{t: t, folder: testdir.New(t)}
	d.code = filepath.Join(d.folder, "desk.py")
	if err := os.WriteFile(d.code, []byte(deskFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	d.env = []string{"XDG_RUNTIME_DIR=" + run, "GSETTINGS_BACKEND=keyfile", "LIBGL_ALWAYS_SOFTWARE=1", "WAYLAND_DISPLAY=", "DISPLAY="}
	d.env = append(d.env, "DBUS_SESSION_BUS_ADDRESS="+d.start("dbus-daemon", "--session", "--nofork", "--print-address"))
	return d
}

// start runs a part of the desktop until the test ends, and gives the first line that it says.
func (d *linuxDesk) start(name string, args ...string) string {
	d.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), d.env...)
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		d.t.Fatal(err)
	}
	end := sync.OnceFunc(func() { cmd.Process.Kill(); cmd.Wait() })
	d.t.Cleanup(end)
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		end()
		d.t.Fatalf("%s: %v: %s", name, err, said.String())
	}
	return strings.TrimSpace(line)
}

// show opens a window, and then one of the person that covers it.
func (d *linuxDesk) show(program string) string {
	d.t.Helper()
	title := fmt.Sprintf("%s %d", program, time.Now().UnixNano())
	d.start("python3", d.code, program, title, filepath.Join(d.folder, program))
	d.start("python3", d.code, "person", "Person", filepath.Join(d.folder, "person"))
	return title
}

func (d *linuxDesk) until(what string, so func() bool) {
	d.t.Helper()
	ctx, cancel := context.WithTimeout(d.t.Context(), 30*time.Second)
	defer cancel()
	for !so() {
		select {
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			d.t.Fatalf("no %s", what)
		}
	}
}

// active tells whether the window of a program has the focus.
func (d *linuxDesk) active(program string) bool {
	state, _ := os.ReadFile(filepath.Join(d.folder, program))
	return string(state) == "active"
}

// ranApart has nothing to do, for each desktop here is of the test alone.
func ranApart(*testing.T) bool { return false }

func testDesks() map[string]func(*testing.T) testDesk {
	return map[string]func(*testing.T) testDesk{"X11": x11Desk, "GNOME": gnomeDesk, "KDE": kdeDesk}
}

func x11Desk(t *testing.T) testDesk {
	needs(t, "Xvfb", "openbox", "dbus-daemon", "python3")
	d := newLinuxDesk(t)
	display := ":" + d.start("sh", "-c", "exec Xvfb -displayfd 1 -screen 0 1280x800x24 2>/dev/null")
	d.env = append(d.env, "DISPLAY="+display, "GDK_BACKEND=x11", "XDG_CURRENT_DESKTOP=openbox")
	d.start("sh", "-c", "echo; exec openbox")
	conn, err := xgb.NewConnDisplay(display)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Close)
	return testDesk{env: d.env, orange: true, front: true, begin: func(*sandboxChat) {}, end: func(*sandboxChat) {}, inFront: func(int) bool { return d.active("fixture-desk") }, show: func(t *testing.T, program string) int {
		t.Helper()
		title := d.show(program)
		d.until("the person's window in front", func() bool { return d.active("person") })
		root := xproto.Setup(conn).DefaultScreen(conn).Root
		var find func(xproto.Window) int
		find = func(w xproto.Window) int {
			name, err := xproto.GetProperty(conn, false, w, xproto.AtomWmName, xproto.GetPropertyTypeAny, 0, 100).Reply()
			if err == nil && strings.HasPrefix(string(name.Value), title) {
				return int(w)
			}
			tree, err := xproto.QueryTree(conn, w).Reply()
			if err != nil {
				return 0
			}
			for _, child := range tree.Children {
				if found := find(child); found != 0 {
					return found
				}
			}
			return 0
		}
		return find(root)
	}}
}

// deskState is what the settings show of the link to a desktop.
type deskState struct {
	Desktop, Why string
	On           bool
}

func deskLink(c *sandboxChat) (l deskState) {
	c.t.Helper()
	c.get("/api/desk", &l)
	return l
}

func gnomeDesk(t *testing.T) testDesk {
	needs(t, "gnome-shell", "gsettings", "dbus-daemon", "python3")
	d := newLinuxDesk(t)
	d.env = append(d.env, "WAYLAND_DISPLAY=theora-test", "GDK_BACKEND=wayland", "XDG_CURRENT_DESKTOP=GNOME", "XDG_SESSION_TYPE=wayland")
	begin := func(c *sandboxChat) {
		if l := deskLink(c); l.Desktop != "GNOME" || l.On {
			t.Fatalf("before the link: %+v", l)
		}
		c.call("PUT", "/api/desk", map[string]bool{"on": true}, 200)
		if l := deskLink(c); !l.On || !strings.Contains(l.Why, "로그아웃") {
			t.Fatalf("before GNOME read the extension: %+v", l)
		}
		d.env = append(d.env, "HOME="+c.profile)
		// Without a mouse the pointer stands in the corner that opens the overview.
		d.start("sh", "-c", "gsettings set org.gnome.desktop.interface enable-hot-corners false; echo; exec gnome-shell --headless --wayland --no-x11 --wayland-display theora-test --virtual-monitor 1280x800 >"+filepath.Join(d.folder, "gnome")+" 2>&1")
		d.until("link to GNOME", func() bool { l := deskLink(c); return l.On && l.Why == "" })
	}
	end := func(c *sandboxChat) {
		for _, turn := range []string{"disable", "enable"} { // as when the screen is locked and unlocked
			cmd := exec.Command("gnome-extensions", turn, "theora@almightie0214.github.io")
			cmd.Env = append(os.Environ(), d.env...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v: %s", turn, err, out)
			}
			time.Sleep(time.Second)
		}
		c.sandboxSend("List again", testdir.CallReply("computer", "action", "apps"))
		if out := c.sandboxResult("List again"); !strings.Contains(out, "fixture-desk") {
			t.Fatal(out)
		}
		c.call("PUT", "/api/desk", map[string]bool{"on": false}, 200)
		if left, err := filepath.Glob(filepath.Join(c.profile, ".local/share/gnome-shell/extensions/*")); err != nil || len(left) > 0 {
			t.Errorf("the link left %v, %v", left, err)
		}
	}
	return testDesk{env: d.env, orange: true, front: true, begin: begin, end: end, inFront: func(int) bool { return d.active("fixture-desk") }, show: func(t *testing.T, program string) int {
		t.Helper()
		d.show(program)
		return 0
	}}
}

func kdeDesk(t *testing.T) testDesk {
	needs(t, "kwin_wayland", "dbus-daemon", "python3")
	if card, err := os.OpenFile("/dev/dri/renderD128", os.O_RDWR, 0); err != nil {
		t.Skipf("KDE takes pictures of windows only with a graphics card: %v", err)
	} else {
		card.Close()
	}
	d := newLinuxDesk(t)
	d.env = append(d.env, "WAYLAND_DISPLAY=theora-test", "GDK_BACKEND=wayland", "XDG_CURRENT_DESKTOP=KDE", "XDG_SESSION_TYPE=wayland")
	files := func(c *sandboxChat) []string {
		left, err := filepath.Glob(filepath.Join(c.profile, ".local/share/applications/*"))
		if err != nil {
			t.Fatal(err)
		}
		return left
	}
	begin := func(c *sandboxChat) {
		menus := filepath.Join(c.profile, ".config/menus") // Without the rest of Plasma nothing says where its applications are.
		menu := `<!DOCTYPE Menu PUBLIC "-//freedesktop//DTD Menu 1.0//EN" "http://www.freedesktop.org/standards/menu-spec/1.0/menu.dtd"><Menu><Name>Applications</Name><DefaultAppDirs/><Include><All/></Include></Menu>`
		if err := errors.Join(os.MkdirAll(menus, 0o700), os.WriteFile(filepath.Join(menus, "applications.menu"), []byte(menu), 0o600)); err != nil {
			t.Fatal(err)
		}
		d.env = append(d.env, "HOME="+c.profile)
		d.start("sh", "-c", "echo; unset WAYLAND_DISPLAY; exec kwin_wayland --virtual --width 1280 --height 800 --socket theora-test --no-lockscreen >"+filepath.Join(d.folder, "kde")+" 2>&1")
		if l := deskLink(c); l.Desktop != "KDE" || l.On {
			t.Fatalf("before the link: %+v", l)
		}
		c.call("PUT", "/api/desk", map[string]bool{"on": true}, 200)
		d.until("link to KDE", func() bool { l := deskLink(c); return l.On && l.Why == "" })
	}
	end := func(c *sandboxChat) {
		c.call("PUT", "/api/desk", map[string]bool{"on": false}, 200)
		if left := files(c); len(left) > 0 {
			t.Errorf("the link left %v", left)
		}
	}
	return testDesk{env: d.env, orange: true, front: true, begin: begin, end: end, inFront: func(int) bool { return d.active("fixture-desk") }, show: func(t *testing.T, program string) int {
		t.Helper()
		d.show(program)
		d.until("the person's window in front", func() bool { return d.active("person") })
		return 0
	}}
}
