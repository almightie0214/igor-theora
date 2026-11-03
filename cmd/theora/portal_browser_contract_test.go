package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPortalBrowser(t *testing.T) {
	testHome(t)
	t.Run("ChromeIsDefault", caseBrowserChrome)
	t.Run("EdgeOtherwise", caseBrowserEdge)
	t.Run("InstallNotice", caseBrowserMissing)
	t.Run("LoginWindowClosed", caseBrowserLoginWindow)
	t.Run("WindowDidNotStart", caseBrowserWindowMissing)
	t.Run("LoginTimeout", caseBrowserLoginTimeout)
	t.Run("LoginCancelled", caseBrowserLoginCancelled)
	t.Run("CookiesRead", caseBrowserCookies)
	t.Run("DebugUpgradeRefused", caseBrowserUpgradeRefused)
	t.Run("DebugFrameSplit", caseBrowserSplitFrame)
	t.Run("DebugFrameLarge", caseBrowserLargeFrame)
	t.Run("DebugFrameTooLarge", caseBrowserFrameTooLarge)
	t.Run("ErrorsHoldNoSecret", caseBrowserSecretFree)
	t.Run("DebugNoReply", caseBrowserNoReply)
	t.Run("CommandLengths", caseBrowserCommandLengths)
	t.Run("InvalidFrames", caseBrowserInvalidFrames)
	t.Run("CodexRequests", caseBrowserCodexRequests)
	t.Run("CodexRejectedRequests", caseBrowserCodexRejected)
	t.Run("CodexPageAddress", caseBrowserCodexPage)
	t.Run("DebugCancellation", caseBrowserDebugCancel)
}

// Every step after the choice runs without a real browser on any OS.
type browserFixture struct {
	t      *testing.T
	mu     sync.Mutex
	at     time.Time
	step   func(int)
	steps  int
	starts []browserRun
	stops  int
	start  func(context.Context, string, []string) (func() error, error)
	progID string
	paths  map[string]string
}

type browserRun struct {
	path string
	args []string
}

func newBrowserFixture(t *testing.T) *browserFixture {
	f := &browserFixture{t: t, at: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), paths: map[string]string{}, progID: "ChromeHTML"}
	savedProgID, savedAppPath, savedStart, savedNow, savedSleep := browserProgID, browserAppPath, browserStart, browserNow, browserSleep
	browserProgID = func() (string, error) { return f.progID, nil }
	browserAppPath = func(name string) (string, error) {
		path, ok := f.paths[name]
		if !ok {
			return "", os.ErrNotExist
		}
		return path, nil
	}
	browserStart = func(ctx context.Context, path string, args []string) (func() error, error) {
		f.mu.Lock()
		f.starts = append(f.starts, browserRun{path: path, args: append([]string(nil), args...)})
		start := f.start
		f.mu.Unlock()
		if start != nil {
			return start(ctx, path, args)
		}
		return f.stop, nil
	}
	browserNow = f.now
	browserSleep = f.sleep
	t.Cleanup(func() {
		browserProgID, browserAppPath, browserStart, browserNow, browserSleep = savedProgID, savedAppPath, savedStart, savedNow, savedSleep
	})
	return f
}

func (f *browserFixture) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

// The step hook is how a test makes the profile lock appear or disappear between polls.
func (f *browserFixture) sleep(ctx context.Context, step time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.at = f.at.Add(step)
	f.steps++
	hook := f.step
	f.mu.Unlock()
	if hook != nil {
		hook(f.steps)
	}
	return nil
}

func (f *browserFixture) stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	return nil
}

func (f *browserFixture) clearStart() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts, f.start = nil, nil
}

func (f *browserFixture) runs() []browserRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]browserRun(nil), f.starts...)
}

func (f *browserFixture) wantStop() {
	f.mu.Lock()
	stops := f.stops
	f.mu.Unlock()
	if stops != 1 {
		f.t.Fatalf("stop called %d times; want once", stops)
	}
}

// Leading and trailing newlines so a flag check cannot match a prefix.
func (f *browserFixture) wantRun(index int) string {
	runs := f.runs()
	if len(runs) <= index {
		f.t.Fatalf("browser started %d times; want at least %d", len(runs), index+1)
	}
	return "\n" + strings.Join(runs[index].args, "\n") + "\n"
}

func (f *browserFixture) wantFlags(args string, want, forbidden []string) {
	for _, flag := range forbidden {
		if strings.Contains(args, flag) {
			f.t.Fatalf("the browser was started with %s: %s", flag, args)
		}
	}
	for _, entry := range want {
		if !strings.Contains(args, entry+"\n") {
			f.t.Fatalf("browser arguments lack %q: %s", entry, args)
		}
	}
}

func (f *browserFixture) installPath(name string) string {
	path := filepath.Join(f.t.TempDir(), name)
	writeTestFile(f.t, path, "binary")
	f.paths[name] = path
	return path
}

func caseBrowserChrome(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	chrome := f.installPath("chrome.exe")
	edge := f.installPath("msedge.exe")
	f.progID = "ChromeHTML"
	if got, err := findBrowserExecutable(); err != nil || got != chrome {
		t.Fatalf("default Chrome was not chosen: %q %v", got, err)
	}
	// Without the default handler's executable the login falls to Edge rather than opening nothing (§8.1).
	f.paths = map[string]string{"msedge.exe": edge}
	if got, err := findBrowserExecutable(); err != nil || got != edge {
		t.Fatalf("missing Chrome executable did not fall to Edge: %q %v", got, err)
	}
}

func caseBrowserEdge(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	edge := f.installPath("msedge.exe")
	f.installPath("chrome.exe")
	f.progID = "BraveHTML"
	if got, err := findBrowserExecutable(); err != nil || got != edge {
		t.Fatalf("a non-Chrome default did not choose Edge: %q %v", got, err)
	}
}

func caseBrowserMissing(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.progID = "BraveHTML"
	if _, err := findBrowserExecutable(); err != errBrowserMissing || err.Error() != "Chrome 또는 Edge를 설치하세요" {
		t.Fatalf("missing browsers did not explain the installation: %v", err)
	}
	if err := openLogin(contractContext(t), filepath.Join(t.TempDir(), "profile"), "https://portal.thehive.ai/"); err != errBrowserMissing {
		t.Fatalf("login without a browser: %v", err)
	}
	if len(f.runs()) != 0 {
		t.Fatal("a browser was started without an executable")
	}
}

func caseBrowserLoginWindow(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	profile := filepath.Join(t.TempDir(), "profile")
	lock := filepath.Join(profile, profileLock)
	f.step = func(step int) {
		switch step {
		case 2:
			writeTestFile(t, lock, "")
		case 4:
			if err := os.Remove(lock); err != nil {
				t.Error(err)
			}
		}
	}
	if err := openLogin(contractContext(t), profile, "https://portal.thehive.ai/"); err != nil {
		t.Fatal(err)
	}
	f.wantStop()
	f.wantFlags(f.wantRun(0),
		[]string{"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check", "--new-window", "https://portal.thehive.ai/"},
		[]string{"--remote-debugging-port", "--enable-automation"})
}

func caseBrowserWindowMissing(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	err := openLogin(contractContext(t), filepath.Join(t.TempDir(), "profile"), "https://portal.thehive.ai/")
	if err != errBrowserNotStarted || err.Error() != "브라우저를 띄우지 못함" {
		t.Fatalf("a window that never took the profile: %v", err)
	}
	if f.steps != 10 {
		t.Fatalf("gave up after %d polls; want the 10 second window", f.steps)
	}
	f.wantStop()
}

func caseBrowserLoginTimeout(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	profile := filepath.Join(t.TempDir(), "profile")
	// The operator never closed the window.
	writeTestFile(t, filepath.Join(profile, profileLock), "")
	err := openLogin(contractContext(t), profile, "https://portal.thehive.ai/")
	if err != errLoginTimeout || err.Error() != "로그인 시간 초과" {
		t.Fatalf("an unclosed window: %v", err)
	}
	if len(f.runs()) != 1 {
		t.Fatal("the timeout started another browser")
	}
	f.wantStop()
}

func caseBrowserLoginCancelled(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	ctx, cancel := context.WithCancel(contractContext(t))
	cancel()
	if err := openLogin(ctx, filepath.Join(t.TempDir(), "profile"), "https://portal.thehive.ai/"); err != context.Canceled {
		t.Fatalf("cancellation returned %v", err)
	}
	if f.steps != 0 {
		t.Fatalf("cancellation waited %d polls", f.steps)
	}
	f.wantStop()
}

type devToolsFake struct {
	requests chan string
	reply    func(net.Conn)
}

func (d *devToolsFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Upgrade") != "websocket" || r.URL.Path != "/devtools/browser/test" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	conn, buffered, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	fmt.Fprint(buffered, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: fake\r\n\r\n")
	if err := buffered.Flush(); err != nil {
		return
	}
	payload, err := readClientFrame(buffered)
	if err != nil {
		return
	}
	d.requests <- payload
	if d.reply != nil {
		d.reply(conn)
	}
	_, _ = io.Copy(io.Discard, buffered)
}

func readClientFrame(reader io.Reader) (string, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(reader, head); err != nil {
		return "", err
	}
	if head[0] != 0x81 || head[1]&0x80 == 0 {
		return "", fmt.Errorf("a client frame must be one masked text frame")
	}
	size := uint64(head[1] & 0x7f)
	switch size {
	case 126:
		var extended uint16
		if err := binary.Read(reader, binary.BigEndian, &extended); err != nil {
			return "", err
		}
		size = uint64(extended)
	case 127:
		if err := binary.Read(reader, binary.BigEndian, &size); err != nil {
			return "", err
		}
	}
	if size > devToolsFrameLimit {
		return "", fmt.Errorf("oversized client frame")
	}
	mask := make([]byte, 4)
	if _, err := io.ReadFull(reader, mask); err != nil {
		return "", err
	}
	payload := make([]byte, int(size))
	if _, err := io.ReadFull(reader, payload); err != nil {
		return "", err
	}
	for index := range payload {
		payload[index] ^= mask[index%4]
	}
	return string(payload), nil
}

// The length uses the short, 16-bit, or 64-bit form so a test can reach every bound.
func writeTextFrame(conn net.Conn, text string) {
	payload := []byte(text)
	frame := []byte{0x81}
	switch {
	case len(payload) < 126:
		frame = append(frame, byte(len(payload)))
	case len(payload) < 65536:
		length := make([]byte, 2)
		binary.BigEndian.PutUint16(length, uint16(len(payload)))
		frame = append(append(frame, 126), length...)
	default:
		length := make([]byte, 8)
		binary.BigEndian.PutUint64(length, uint64(len(payload)))
		frame = append(append(frame, 127), length...)
	}
	_, _ = conn.Write(append(frame, payload...))
}

// The stale port file must be gone before the browser writes its own.
func startHeadless(t *testing.T, f *browserFixture, profile, server string) {
	active := filepath.Join(profile, devToolsPort)
	f.start = func(context.Context, string, []string) (func() error, error) {
		if _, err := os.Stat(active); !os.IsNotExist(err) {
			t.Errorf("the stale port file was still there when the browser started: %v", err)
		}
		_, port, err := net.SplitHostPort(server)
		if err != nil {
			t.Error(err)
			return nil, errBrowserDebug
		}
		if err := os.MkdirAll(filepath.Dir(active), 0700); err != nil {
			t.Error(err)
			return nil, errBrowserProfile
		}
		if err := os.WriteFile(active, []byte(port+"\n/devtools/browser/test\n"), 0600); err != nil {
			t.Error(err)
			return nil, errBrowserProfile
		}
		return f.stop, nil
	}
}

func caseBrowserCookies(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) {
		writeTextFrame(conn, `{"id":1,"result":{"cookies":[{"name":"hive-portal-production","value":"secret","domain":".thehive.ai","path":"/","expires":-1}]}}`)
	}}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	writeTestFile(t, filepath.Join(profile, devToolsPort), "1\n/devtools/browser/stale\n")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	cookies, err := readCookies(contractContext(t), profile)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(cookies)
	want, marshalErr := json.Marshal([]cdpCookie{{Name: "hive-portal-production", Value: "secret", Domain: ".thehive.ai", Path: "/", Expires: -1}})
	if err != nil || marshalErr != nil || string(got) != string(want) {
		t.Fatalf("cookies = %s; want %s", got, want)
	}
	select {
	case request := <-server.requests:
		if request != `{"id":1,"method":"Storage.getCookies"}` {
			t.Fatalf("debug request = %s", request)
		}
	case <-contractContext(t).Done():
		t.Fatal("the fake DevTools server received no request")
	}
	f.wantFlags(f.wantRun(0),
		[]string{"--headless=new", "--user-data-dir=" + profile, "--remote-debugging-port=0", "about:blank"}, nil)
	f.wantStop()
}

func caseBrowserUpgradeRefused(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	if _, err := readCookies(contractContext(t), profile); err == nil {
		t.Fatal("a refused upgrade returned cookies")
	}
	f.wantStop()
}

func caseBrowserSplitFrame(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) {
		// A continuation frame is not one complete answer.
		if _, err := conn.Write([]byte{0x01, 2, 'h', 'i'}); err != nil {
			return
		}
		writeTextFrame(conn, `{"id":1,"result":{"cookies":[]}}`)
	}}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	if _, err := readCookies(contractContext(t), profile); err == nil {
		t.Fatal("a fragmented answer was accepted")
	}
	f.wantStop()
}

// A frame between 64KiB and 1MiB uses the 64-bit length; a short-frame reader would reject a real cookie answer.
func caseBrowserLargeFrame(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	padding := strings.Repeat("p", 200*1024)
	reply := fmt.Sprintf(`{"id":1,"result":{"cookies":[{"name":"hive-portal-production","value":%q,"domain":".thehive.ai","path":"/","expires":-1}]}}`, padding)
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) { writeTextFrame(conn, reply) }}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	cookies, err := readCookies(contractContext(t), profile)
	if err != nil || len(cookies) != 1 || cookies[0].Value != padding {
		t.Fatalf("a %d byte answer was not read: %v", len(reply), err)
	}
	f.wantStop()
}

// An answer above 1MiB is refused before it is allocated.
func caseBrowserFrameTooLarge(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	oversize := strings.Repeat("x", devToolsFrameLimit+1)
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) { writeTextFrame(conn, oversize) }}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	if _, err := readCookies(contractContext(t), profile); err != errBrowserDebug {
		t.Fatalf("an over-limit answer returned %v", err)
	}
	f.wantStop()
}

// The folder name stands in for the secret inside it.
const secretPath = "session-cookie-of-the-operator"

// A profile folder holds every site's cookies, so neither a path nor a DevTools answer may appear in an error (§13).
func caseBrowserSecretFree(t *testing.T) {
	testHome(t)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	profile := filepath.Join(t.TempDir(), secretPath)
	// A non-empty folder cannot be removed, so the failure would carry a path.
	writeTestFile(t, filepath.Join(profile, devToolsPort, "child"), "")
	if _, err := readCookies(contractContext(t), profile); err != errBrowserProfile {
		t.Fatalf("an unreadable profile returned %v", err)
	}
	if strings.Contains(errBrowserProfile.Error(), secretPath) || !strings.Contains(errBrowserProfile.Error(), "프로필") {
		t.Fatalf("the profile error is not fixed text: %q", errBrowserProfile)
	}

	// The DevTools error text carries a cookie value.
	server := &devToolsFake{requests: make(chan string, 4), reply: func(conn net.Conn) {
		writeTextFrame(conn, `{"id":1,"error":{"message":"cannot read cookie `+secretPath+`"}}`)
	}}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	second := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, second, srv.Listener.Addr().String())
	_, err := readCookies(contractContext(t), second)
	if err != errBrowserDebug || strings.Contains(err.Error(), secretPath) {
		t.Fatalf("a DevTools answer reached the error: %v", err)
	}
	// The decoder quotes a malformed answer, so that text is handled too.
	server.reply = func(conn net.Conn) {
		writeTextFrame(conn, `{"id":1,"result":`+secretPath)
	}
	third := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, third, srv.Listener.Addr().String())
	_, err = readCookies(contractContext(t), third)
	if err != errBrowserDebug || strings.Contains(err.Error(), secretPath) {
		t.Fatalf("a malformed answer reached the error: %v", err)
	}
	f.clearStart()
	if err := openLogin(contractContext(t), filepath.Join(t.TempDir(), secretPath), "https://portal.thehive.ai/"); err != errBrowserNotStarted || strings.Contains(err.Error(), secretPath) {
		t.Fatalf("the window error carries the profile: %v", err)
	}
}

func caseBrowserNoReply(t *testing.T) {
	testHome(t)
	// The answer never comes, so the read's own limit ends it instead of ten seconds.
	shortenWait(t, &devToolsLimit, 250*time.Millisecond)
	f := newBrowserFixture(t)
	f.installPath("msedge.exe")
	server := &devToolsFake{requests: make(chan string, 4)}
	srv := httptest.NewServer(http.HandlerFunc(server.serve))
	defer srv.Close()
	profile := filepath.Join(t.TempDir(), "profile")
	startHeadless(t, f, profile, srv.Listener.Addr().String())
	// A connection that never answers ends at the read limit as the fixed debug failure, not another error.
	started := time.Now()
	if _, err := readCookies(contractContext(t), profile); err != errBrowserDebug {
		t.Fatalf("an unresponsive debug connection returned %v", err)
	}
	if waited := time.Since(started); waited < devToolsLimit {
		t.Fatalf("the read gave up after %v; want the %v limit", waited, devToolsLimit)
	}
	select {
	case <-server.requests:
	case <-contractContext(t).Done():
		t.Fatal("the fake DevTools server received no request")
	}
	f.wantStop()
}

func caseBrowserCommandLengths(t *testing.T) {
	for _, size := range []int{125, 126, 65535, 65536, devToolsFrameLimit} {
		text := strings.Repeat("x", size)
		var frame bytes.Buffer
		if err := writeMaskedText(&frame, text); err != nil {
			t.Fatal(size, err)
		}
		got, err := readClientFrame(&frame)
		if err != nil || got != text {
			t.Fatal("masked command did not round trip", size, err)
		}
	}
	var frame bytes.Buffer
	if err := writeMaskedText(&frame, strings.Repeat("x", devToolsFrameLimit+1)); err == nil || frame.Len() != 0 {
		t.Fatal("oversized command was sent", err)
	}
	if err := writeMaskedText(portalShortWriter{}, "command"); err != io.ErrShortWrite {
		t.Fatal("short frame write was successful", err)
	}
}

type portalShortWriter struct{}

func (portalShortWriter) Write(data []byte) (int, error) { return len(data) - 1, nil }

func caseBrowserInvalidFrames(t *testing.T) {
	for _, frame := range [][]byte{{0x81}, {0x81, 126, 0}, {0x81, 127, 0}, {0x89, 0}, {0x01, 0}, {0xc1, 0}, {0x81, 0x80}, {0x81, 2, 'x'}} {
		if _, err := readTextFrame(bufio.NewReader(bytes.NewReader(frame))); err == nil {
			t.Fatal("invalid server frame was accepted", frame)
		}
	}
}

func codexBrowserEvents() []string {
	return []string{
		`{"method":"Network.requestWillBeSent","params":{"requestId":"credit","request":{"url":"` + codexPortalCredits + `","method":"GET","headers":{"Authorization":"Bearer portal-secret"}}}}`,
		`{"method":"Network.requestWillBeSentExtraInfo","params":{"requestId":"credit","headers":{"authorization":"Bearer portal-secret","OpenAI-Organization":"org-test"}}}`,
		`{"method":"Network.responseReceived","params":{"requestId":"credit","response":{"url":"` + codexPortalCredits + `","status":200}}}`,
	}
}

func codexBrowserServer(t *testing.T, events []string, entered chan struct{}) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/new" {
			if r.Method != "PUT" || r.URL.RawQuery != "about:blank" {
				t.Error("wrong page creation", r.Method, r.URL)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": "ws://" + r.Host + "/devtools/page/test"})
			return
		}
		if r.URL.Path != "/devtools/page/test" || r.Header.Get("Upgrade") != "websocket" {
			t.Error("wrong page socket", r.URL)
			w.WriteHeader(400)
			return
		}
		conn, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprint(buffered, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		if err := buffered.Flush(); err != nil {
			t.Error(err)
			return
		}
		if !codexBrowserCommands(t, conn, buffered) {
			return
		}
		if entered != nil {
			close(entered)
			_, _ = io.Copy(io.Discard, buffered)
			return
		}
		for _, event := range events {
			writeTextFrame(conn, event)
		}
	}))
}

func codexBrowserCommands(t *testing.T, conn net.Conn, buffered *bufio.ReadWriter) bool {
	command, err := readClientFrame(buffered)
	if err != nil || command != `{"id":1,"method":"Network.enable"}` {
		t.Error("wrong network command", command, err)
		return false
	}
	writeTextFrame(conn, `{"id":1,"result":{}}`)
	command, err = readClientFrame(buffered)
	var navigation struct {
		Method string
		Params struct{ URL string }
	}
	if err != nil || json.Unmarshal([]byte(command), &navigation) != nil || navigation.Method != "Page.navigate" || navigation.Params.URL != codexPortalLogin {
		t.Error("wrong page navigation", command, err)
		return false
	}
	return true
}

func caseBrowserCodexRequests(t *testing.T) {
	for _, order := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			f := newBrowserFixture(t)
			f.installPath("msedge.exe")
			all := codexBrowserEvents()
			events := []string{strings.ReplaceAll(all[1], "credit", "unrelated")}
			for _, index := range order {
				events = append(events, all[index])
			}
			srv := codexBrowserServer(t, events, nil)
			defer srv.Close()
			profile := filepath.Join(t.TempDir(), "profile")
			startHeadless(t, f, profile, srv.Listener.Addr().String())
			portal, err := readCodexSession(contractContext(t), profile)
			if err != nil || portal.Org != "org-test" || portal.SessionKey != "portal-secret" || len(portal.Cookies) != 0 {
				t.Fatal("wrong request authentication", err)
			}
			f.wantStop()
		})
	}
}

func caseBrowserCodexRejected(t *testing.T) {
	for _, name := range []string{"destination", "method", "failed", "missing extra", "missing org", "missing bearer", "conflict", "case conflict", "requestId", "redirect", "protocol", "malformed"} {
		t.Run(name, func(t *testing.T) {
			events := codexRejectedEvents(name)
			f := newBrowserFixture(t)
			f.installPath("msedge.exe")
			srv := codexBrowserServer(t, events, nil)
			defer srv.Close()
			profile := filepath.Join(t.TempDir(), "profile")
			startHeadless(t, f, profile, srv.Listener.Addr().String())
			portal, err := readCodexSession(contractContext(t), profile)
			if err != errBrowserDebug || portal.SessionKey != "" || strings.Contains(err.Error(), "portal-secret") {
				t.Fatal("invalid request yielded credentials or disclosed a secret", err)
			}
			f.wantStop()
		})
	}
}

func codexRejectedEvents(name string) []string {
	events := codexBrowserEvents()
	switch name {
	case "destination":
		events[0] = strings.ReplaceAll(events[0], codexPortalCredits, "https://other.test/credits")
	case "method":
		events[0] = strings.ReplaceAll(events[0], "GET", "POST")
	case "failed":
		events[2] = strings.ReplaceAll(events[2], "200", "403")
	case "missing extra":
		events = []string{events[0], events[2]}
	case "missing org":
		events[1] = strings.ReplaceAll(events[1], `,"OpenAI-Organization":"org-test"`, "")
	case "missing bearer":
		for i := range events {
			events[i] = strings.ReplaceAll(events[i], "Bearer portal-secret", "Basic portal-secret")
		}
	case "conflict":
		events[1] = strings.ReplaceAll(events[1], "Bearer portal-secret", "Bearer other-secret")
	case "case conflict":
		events[1] = strings.ReplaceAll(events[1], `"authorization":`, `"Authorization":"Bearer other-secret","authorization":`)
	case "requestId":
		events[1] = strings.ReplaceAll(events[1], `"credit"`, `"other"`)
	case "redirect":
		events[0] = strings.ReplaceAll(events[0], `"requestId":`, `"redirectResponse":{},"requestId":`)
	case "protocol":
		events = []string{`{"id":2,"error":{"message":"portal-secret"}}`}
	case "malformed":
		events = []string{`{"portal-secret"`}
	}
	return events
}

func caseBrowserCodexPage(t *testing.T) {
	for _, address := range []string{"ws://evil.test:PORT/devtools/page/test", "ws://127.0.0.1:1/devtools/page/test", "wss://127.0.0.1:PORT/devtools/page/test", "ws://127.0.0.1:PORT/devtools/browser/test", "ws://127.0.0.1:PORT/devtools/page/test?x=secret", "ws://user@127.0.0.1:PORT/devtools/page/test", "ws://127.0.0.1:PORT/devtools/page/a%2fb"} {
		t.Run(address, func(t *testing.T) {
			f := newBrowserFixture(t)
			f.installPath("msedge.exe")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, port, _ := net.SplitHostPort(r.Host)
				_ = json.NewEncoder(w).Encode(map[string]string{"webSocketDebuggerUrl": strings.ReplaceAll(address, "PORT", port)})
			}))
			defer srv.Close()
			profile := filepath.Join(t.TempDir(), "profile")
			startHeadless(t, f, profile, srv.Listener.Addr().String())
			if _, err := readCodexSession(contractContext(t), profile); err != errBrowserDebug {
				t.Fatal("foreign page accepted", err)
			}
			f.wantStop()
		})
	}
}

func caseBrowserDebugCancel(t *testing.T) {
	for _, cookies := range []bool{false, true} {
		t.Run(fmt.Sprint(cookies), func(t *testing.T) {
			f := newBrowserFixture(t)
			f.installPath("msedge.exe")
			entered := make(chan struct{})
			var srv *httptest.Server
			if cookies {
				server := &devToolsFake{requests: make(chan string, 1), reply: func(net.Conn) { close(entered) }}
				srv = httptest.NewServer(http.HandlerFunc(server.serve))
			} else {
				srv = codexBrowserServer(t, nil, entered)
			}
			defer srv.Close()
			profile := filepath.Join(t.TempDir(), "profile")
			startHeadless(t, f, profile, srv.Listener.Addr().String())
			ctx, cancel := context.WithCancel(contractContext(t))
			defer cancel()
			done := make(chan error, 1)
			go func() {
				var err error
				if cookies {
					_, err = readCookies(ctx, profile)
				} else {
					_, err = readCodexSession(ctx, profile)
				}
				done <- err
			}()
			awaitSignal(t, entered)
			cancel()
			select {
			case err := <-done:
				if err != context.Canceled {
					t.Fatal("debug cancellation lost", err)
				}
			case <-contractContext(t).Done():
				t.Fatal("canceled socket did not close")
			}
			f.wantStop()
		})
	}
}
