package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

type shownPage struct {
	ID, Address, Title, Failed string
	Port                       int
	Note                       *struct{ Port int }
}

func (c *sandboxChat) pages() (pages []shownPage, none bool) {
	c.t.Helper()
	var all struct {
		Pages []shownPage
		None  bool
	}
	c.get(c.path+"/pages", &all)
	return all.Pages, all.None
}

// showPage opens an address as the person does, and waits until it says that it is done or could not be shown.
func (c *sandboxChat) showPage(address string) (page shownPage) {
	c.t.Helper()
	if err := json.Unmarshal(c.call("POST", c.path+"/pages", map[string]any{"address": address}, 200), &page); err != nil {
		c.t.Fatal(err)
	}
	id := page.ID
	waitConsole(c.t, c.eventsCh, "the page "+address, func() bool {
		pages, _ := c.pages()
		for _, page = range pages {
			if page.ID == id {
				return page.Title == "done" || page.Failed != ""
			}
		}
		c.t.Fatalf("the page %s is gone", address)
		return false
	})
	return page
}

// The pages of the browser reach what the person let them and nothing else of this computer, and no other program goes through their relay.
func TestConsoleBrowser(t *testing.T) {
	t.Parallel()
	c := actionConsole(t, nil)
	// Edge looks for this folder of the person's profile before it starts.
	if err := os.MkdirAll(filepath.Join(c.profile, "AppData", "Local"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.sandboxOpen()
	if _, none := c.pages(); none {
		t.Skip("이 PC에는 Edge도 Chrome도 없다")
	}
	var reached atomic.Int32
	other := testdir.Server(t, func(http.ResponseWriter, *http.Request) { reached.Add(1) })
	site := testdir.Server(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<script type=module>
const by = [fetch(%[1]q, {mode: 'no-cors'}), new Promise(done => { const s = new WebSocket(%[1]q.replace('http', 'ws')); s.onclose = s.onopen = done }),
  new Promise(done => { const i = new Image; i.onload = i.onerror = done; i.src = %[1]q + '/i.png' })]
await Promise.allSettled(by)
document.title = 'done'</script>`, other)
	})
	page := c.showPage(site)
	port := testPort(t, other)
	if reached.Load() != 0 || page.Failed != "" || page.Note == nil || page.Note.Port != port {
		t.Fatalf("a page reached a port that nobody let it, %d times: %+v", reached.Load(), page)
	}
	if own := c.showPage(c.base); own.Failed == "" || own.Port != 0 {
		t.Fatalf("a page of the console: %+v", own)
	}
	c.call("POST", c.path+"/pages", map[string]any{"address": "file:///" + filepath.ToSlash(c.home)}, 400)

	relayed := throughRelay(t, c.process.Pid, strings.Replace(other, "127.0.0.1", "localhost.", 1))
	if relayed != 1 || reached.Load() != 0 {
		t.Fatalf("%d relays asked another program for a password, and %d requests came through", relayed, reached.Load())
	}

	c.call("POST", c.path+"/pages/"+page.ID, map[string]any{"do": "allow", "port": port}, 200)
	waitConsole(t, c.eventsCh, "the page to reach what it was let", func() bool { return reached.Load() >= 3 })
	profiles := filepath.Join(c.profile, ".theora", "secrets", "browser")
	if used, err := os.ReadDir(profiles); err != nil || len(used) == 0 {
		t.Fatalf("no profile of a browser that is on: %v", err)
	}
	c.stop() // It dies.
	startConsole(t, c.home, c.profile, "").waitCleanup()
	if left, err := os.ReadDir(profiles); err != nil || len(left) > 0 {
		t.Fatalf("logins are left of the browser: %v %v", left, err)
	}
}

// throughRelay asks every program that a console has listening to fetch an address, and counts those that wanted a password for it.
func throughRelay(t *testing.T, pid int, address string) (refused int) {
	t.Helper()
	for _, port := range listening(t, pid) {
		proxy := &url.URL{Scheme: "http", Host: "127.0.0.1:" + port}
		resp, err := (&http.Client{Transport: &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return proxy, nil }, DisableKeepAlives: true}}).Get(address)
		if err != nil {
			continue
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusProxyAuthRequired {
			refused++
		}
	}
	return refused
}

func testPort(t *testing.T, address string) (port int) {
	t.Helper()
	u, err := url.Parse(address)
	if err == nil {
		_, err = fmt.Sscan(u.Port(), &port)
	}
	if err != nil {
		t.Fatal(err)
	}
	return port
}

// listening gives the ports of this computer on which a program takes connections.
func listening(t *testing.T, pid int) (ports []string) {
	t.Helper()
	cmd, line := exec.Command("ss", "-ltnpH"), `127\.0\.0\.1:(\d+) .*pid=%d,`
	if runtime.GOOS == "windows" {
		cmd, line = exec.Command("netstat", "-ano", "-p", "TCP"), `127\.0\.0\.1:(\d+)\s+0\.0\.0\.0:0\s+\S+\s+%d\s`
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(fmt.Sprintf(line, pid)).FindAllSubmatch(out, -1) {
		ports = append(ports, string(m[1]))
	}
	return ports
}
