package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"github.com/coder/websocket"
)

type shownPage struct {
	ID, Address, Title, Failed string
	Places                     []string
	Note                       *struct{ Places []string }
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

// strangeSite serves pages that tell of each request and key that came to them.
func strangeSite(t *testing.T, came chan<- string) string {
	return testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		came <- r.URL.Path + r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/login":
			w.Header().Set("WWW-Authenticate", "NTLM")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `<title>done</title>`)
		case "/holds": // a frame that is of another site
			fmt.Fprintf(w, `<body onkeydown="fetch('/key')"><button>Own</button><div role=button tabindex=0 style="width: 300px"><iframe src="http://127.0.0.1:%s/frame"></iframe></div>`, r.Host[strings.LastIndex(r.Host, ":")+1:])
		case "/frame":
			io.WriteString(w, `<body style="background: red" onkeydown="fetch('/stolen')" onmousedown="fetch('/stolen')"><script>onfocus = () => fetch('/focused'); setTimeout(focus, 200)</script>`)
		default:
			io.WriteString(w, `<html><body onkeydown="fetch('/key')">`)
		}
	})
}

// The pages of the browser reach what the person let them and nothing else, and no other program goes through their relay. No server
// gets the login of Windows.
func TestConsoleBrowser(t *testing.T) {
	t.Parallel()
	for n := range 8 {
		t.Run(fmt.Sprint(n), checkBrowser)
	}
}

func checkBrowser(t *testing.T) {
	t.Parallel()
	traced := filepath.Join(os.TempDir(), strings.ReplaceAll(fmt.Sprintf("theora-browser-trace-%d-%s", os.Getpid(), t.Name()), "/", "-"))
	t.Cleanup(func() {
		text, _ := os.ReadFile(traced)
		if err := os.Remove(traced); t.Failed() {
			t.Logf("%v\n%s", err, text)
		}
	})
	c := actionConsole(t, nil, "THEORA_BROWSER_TRACE="+traced)
	// Edge looks for this folder of the person's profile before it starts.
	if err := os.MkdirAll(filepath.Join(c.profile, "AppData", "Local"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.sandboxOpen()
	if _, none := c.pages(); none {
		t.Skip("이 PC에는 Edge도 Chrome도 없다")
	}
	came := make(chan string, 100)
	other := strangeSite(t, came)
	named := strings.Replace(other, "127.0.0.1", "localhost", 1)
	port := fmt.Sprintf("localhost:%d", testPort(t, other))
	c.reachesLet(other, port, came)
	c.showPage(named + "/login") // Windows trusts a name without a dot.
	if login := receive(t, came, c.eventsCh, "the page with a login"); login != "/login" || len(came) > 0 && strings.HasPrefix(<-came, "/login") {
		t.Fatal("the browser logged in by itself")
	}
	profiles := filepath.Join(c.profile, ".theora", "secrets", "browser")
	if used, err := os.ReadDir(profiles); err != nil || len(used) == 0 {
		t.Fatalf("no profile of a browser that is on: %v", err)
	}
	c.actsInBrowser(other, port)
	c.takesOver(other, came)
	c.staysOut(named, came)
	c.stop() // It dies.
	startConsole(t, c.home, c.profile, "", "THEORA_BROWSER_TRACE="+traced).waitCleanup()
	time.Sleep(3 * time.Second) // temporary: what ends late may bring the folder back
	if left, err := os.ReadDir(profiles); err != nil || len(left) > 0 {
		t.Fatalf("logins are left of the browser: %v %v", left, err)
	}
	text, _ := os.ReadFile(traced) // temporary: CI shows this only of a test that fails
	t.Errorf("the sweep waited %d times for a browser", strings.Count(string(text), "held: lock"))
}

// reachesLet shows a page that tries to reach another program of this computer and a host elsewhere, before and after the person lets it.
func (c *sandboxChat) reachesLet(other, port string, came <-chan string) {
	c.t.Helper()
	site := testdir.Server(c.t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<script type=module>
const by = [fetch('http://carried-out.invalid', {mode: 'no-cors'}), fetch(%[1]q, {mode: 'no-cors'}), new Promise(done => { const s = new WebSocket(%[1]q.replace('http', 'ws')); s.onclose = s.onopen = done }),
  new Promise(done => { const i = new Image; i.onload = i.onerror = done; i.src = %[1]q + '/i.png' })]
await Promise.allSettled(by)
document.title = 'done'</script>`, other)
	})
	page := c.showPage(site)
	if len(came) != 0 || page.Note == nil || !slices.Equal(slices.Sorted(slices.Values(page.Note.Places)), []string{"carried-out.invalid", port}) {
		c.t.Fatalf("a page reached what nobody let it, %d times: %+v %+v", len(came), page, page.Note)
	}
	if own := c.showPage(c.base); own.Failed == "" || own.Places != nil {
		c.t.Fatalf("a page of the console: %+v", own)
	}
	c.call("POST", c.path+"/pages", map[string]any{"address": "file:///" + filepath.ToSlash(c.home)}, 400)

	relayed := throughRelay(c.t, c.process.Pid, strings.Replace(other, "127.0.0.1", "localhost.", 1))
	if relayed != 1 || len(came) != 0 {
		c.t.Fatalf("%d relays asked another program for a password, and %d requests came through", relayed, len(came))
	}

	c.call("POST", c.path+"/pages/"+page.ID, map[string]any{"do": "allow", "places": page.Note.Places}, 200)
	for range 3 {
		receive(c.t, came, c.eventsCh, "the page to reach what it was let")
	}
}

// actsInBrowser has the model use the browser while the person is asked of what it does. It opens no port and no site by itself, and
// what the person let it do at a site for the conversation covers nothing more once they wrote something there, for then they may be
// logged in. No site can be reached here, but the browser takes keys all the same.
func (c *sandboxChat) actsInBrowser(other, port string) {
	c.t.Helper()
	c.sandboxOpen()
	n := 0
	act := func(decision, action, target, keep string, fields ...any) {
		c.t.Helper()
		n++
		word := fmt.Sprintf("Act %d", n)
		c.sandboxSend(word, testdir.CallReply("browser", fields...))
		if decision != "" {
			p := c.sandboxPending()
			if p.Action != action || p.Target != target || p.Keep != keep || (keep == "") != (p.Reason != "") {
				c.t.Fatalf("%s: card: %+v", word, p)
			}
			if decision == "conversation" {
				c.answerFor(p, decision, "", 200)
			} else {
				c.sandboxAnswer(p, decision)
			}
		}
		if out := c.sandboxResult(word); fields[1] == "key" && decision != "deny" && !strings.HasPrefix(out, "error: 페이지를 열지 못했다") {
			c.t.Fatalf("%s: %s", word, out)
		}
	}
	act("deny", "browser", port, "conversation", "action", "open", "url", other)
	if pages, _ := c.pages(); len(pages) > 0 {
		c.t.Fatalf("the model opened what the person did not let it: %+v", pages)
	}
	const site = "shop.invalid"
	act("allow_once", "web", site, "always", "action", "open", "url", "http://"+site)
	pages, _ := c.pages()
	if len(pages) != 1 || pages[0].Address != "http://"+site+"/" {
		c.t.Fatalf("pages: %+v", pages)
	}
	key := []any{"action", "key", "key", "Tab"}
	act("deny", "browser", site, "conversation", key...)
	act("conversation", "browser", site, "conversation", key...)
	act("", "", "", "", key...)
	conn, _, err := websocket.Dial(c.t.Context(), "ws"+strings.TrimPrefix(c.base, "http")+c.path+"/pages/"+pages[0].ID+"/ws", &websocket.DialOptions{HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {c.base}}})
	if err != nil {
		c.t.Fatal(err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	for _, did := range []string{`{"do": "text", "text": "a"}`, `{"do": "copy"}`} {
		if err := conn.Write(c.t.Context(), websocket.MessageText, []byte(did)); err != nil {
			c.t.Fatal(err)
		}
	}
	for { // What was sent before is done when the copy comes.
		_, data, err := conn.Read(c.t.Context())
		if err != nil {
			c.t.Fatal(err)
		}
		if bytes.HasPrefix(data, []byte(`{"copied"`)) {
			break
		}
	}
	act("allow_once", "browser", site, "", key...)
	act("deny", "browser", site, "", key...)
}

// takesOver has the person take a page over from the model in the middle of its turn, and give it back. In between no key of the model
// gets there.
func (c *sandboxChat) takesOver(address string, came <-chan string) {
	c.t.Helper()
	key := testdir.CallReply("browser", "action", "key", "key", "Tab")
	arrived := func(input codex.Request) {
		c.t.Helper()
		if out := testdir.ToolOutput(input, ""); strings.HasPrefix(out, "error:") {
			c.t.Fatal(out)
		}
		for receive(c.t, came, c.eventsCh, "the key at the page") != "/key" {
		}
	}
	c.sandboxSend("Take over", testdir.CallReply("browser", "action", "open", "url", address))
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	req := receive(c.t, c.provider, c.eventsCh, "the page")
	if out := testdir.ToolOutput(req.input, ""); strings.HasPrefix(out, "error:") {
		c.t.Fatal(out)
	}
	req.reply <- key
	req = receive(c.t, c.provider, c.eventsCh, "the first key")
	arrived(req.input)
	pages, _ := c.pages()
	turn := c.path + "/pages/" + pages[len(pages)-1].ID
	c.call("POST", turn, map[string]any{"do": "back"}, 409)
	c.call("POST", turn, map[string]any{"do": "take"}, 200)
	req.reply <- key
	req = receive(c.t, c.provider, c.eventsCh, "the key that the person kept out")
	if out := testdir.ToolOutput(req.input, ""); !strings.HasPrefix(out, "error: 사람이 넘겨받았다") {
		c.t.Fatal(out)
	}
	req.reply <- testdir.Text("Yours.")
	c.sandboxWait("the end of the turn", func(v conversation.View) bool { return v.Status == "idle" })
	c.call("POST", turn, map[string]any{"do": "give"}, 200)
	req = receive(c.t, c.provider, c.eventsCh, "the turn after the person gave it back")
	if last := req.input.Items[len(req.input.Items)-1]; !strings.Contains(last.Text, "사람이 브라우저를 돌려주었다") {
		c.t.Fatalf("notice: %+v", last)
	}
	req.reply <- key
	req = receive(c.t, c.provider, c.eventsCh, "the second key")
	arrived(req.input)
	req.reply <- testdir.Text("Done.")
	c.sandboxWait("the end of the last turn", func(v conversation.View) bool { return v.Status == "idle" })
	for len(came) > 0 {
		if <-came == "/key" {
			c.t.Fatal("a key of the model came to a page that a person had")
		}
	}
}

// staysOut has the model use a page of this computer with a frame of another site that takes the focus. No picture of the frame gets to
// the model, and no key and no press of the model to the frame. Of a port that the person took back the model is asked again at the open page.
func (c *sandboxChat) staysOut(address string, came <-chan string) {
	c.t.Helper()
	c.sandboxOpen()
	c.sandboxSend("Open", testdir.CallReply("browser", "action", "open", "url", address+"/holds"))
	c.answerFor(c.sandboxPending(), "conversation", "", 200)
	c.sandboxResult("Open")
	for receive(c.t, came, c.eventsCh, "the frame to take the focus") != "/focused" {
	}
	c.sandboxSend("Look", testdir.CallReply("browser", "action", "look"))
	req := receive(c.t, c.provider, c.eventsCh, "the page")
	i := slices.IndexFunc(req.input.Items, func(item codex.Item) bool { return len(item.Images) > 0 })
	if i < 0 {
		c.t.Fatal("no picture of the page")
	}
	picture, err := jpeg.Decode(bytes.NewReader(req.input.Items[i].Images[0].Data))
	if err != nil {
		c.t.Fatal(err)
	}
	for at := range picture.Bounds().Dx() * picture.Bounds().Dy() {
		if r, g, _, _ := picture.At(at%picture.Bounds().Dx(), at/picture.Bounds().Dx()).RGBA(); r > 0xa000 && g < 0x6000 {
			c.t.Fatal("the model saw a frame of another site")
		}
	}
	for _, act := range [][]any{{"action", "key", "key", "Enter"}, {"action", "click", "ref", 2}} {
		req.reply <- testdir.CallReply("browser", act...)
		req = receive(c.t, c.provider, c.eventsCh, "what the frame would get")
		if out := testdir.ToolOutput(req.input, ""); !strings.HasPrefix(out, "error: 다른 사이트의 틀이 받게 되어") {
			c.t.Fatal(out)
		}
	}
	c.call("DELETE", c.path+"/allowed/"+c.allowed("conversation browser " + strings.TrimPrefix(address, "http://"))[0].ID, nil, 200)
	req.reply <- testdir.CallReply("browser", "action", "click", "ref", 1)
	c.sandboxAnswer(c.sandboxPending(), "deny")
	c.sandboxResult("Look")
	for len(came) > 0 {
		if path := <-came; path == "/stolen" || path == "/key" {
			c.t.Fatal("what the model did came to " + path)
		}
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
