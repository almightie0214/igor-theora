package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBrowserCDP(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"handshake", checkBrowserHandshake},
		{"frames", checkBrowserFrames},
		{"fragment ping and calls", checkBrowserCalls},
		{"call failures", checkBrowserCallFailures},
		{"launch and close", checkBrowserLaunch},
		{"launch failures", checkBrowserLaunchFailures},
		{"executable lookup", checkBrowserLookup},
	} {
		t.Run(tc.name, tc.check)
	}
}

// A real loopback socket exercises the wire protocol without a browser or external network.
// Later browser contract tests can reuse the launcher and command responder.
type browserCDPServer struct {
	port     string
	conn     net.Conn
	reader   *bufio.Reader
	key      string
	mu       sync.Mutex
	commands []browserTestCommand
}

type browserTestCommand struct {
	ID      uint64         `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
	Session string         `json:"sessionId"`
}

func newBrowserCDPServer(t *testing.T, valid bool, serve func(*browserCDPServer) error) *browserCDPServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	s := &browserCDPServer{port: port}
	done := make(chan struct{})
	var connMu sync.Mutex
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		connMu.Lock()
		s.conn = conn
		connMu.Unlock()
		defer conn.Close()
		s.reader = bufio.NewReader(conn)
		req, err := http.ReadRequest(s.reader)
		if err != nil {
			t.Error(err)
			return
		}
		s.mu.Lock()
		s.key = req.Header.Get("Sec-WebSocket-Key")
		s.mu.Unlock()
		key, err := base64.StdEncoding.DecodeString(s.key)
		if err != nil || len(key) != 16 || req.URL.Path != "/devtools/browser/test" {
			t.Errorf("invalid handshake: %+v", req)
			return
		}
		sum := sha1.Sum([]byte(s.key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		if !valid {
			accept = "wrong"
		}
		_, err = fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)
		if err != nil {
			t.Error(err)
			return
		}
		if serve != nil {
			if err := serve(s); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				t.Error(err)
			}
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		connMu.Lock()
		if s.conn != nil {
			_ = s.conn.Close()
		}
		connMu.Unlock()
		<-done
	})
	return s
}

// This decoder is deliberately independent of production framing and requires masking.
func (s *browserCDPServer) readFrame() (byte, byte, []byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(s.reader, h[:]); err != nil {
		return 0, 0, nil, err
	}
	if h[1]&128 == 0 || h[0]&128 == 0 {
		return 0, 0, nil, errors.New("client frame was not masked/final")
	}
	n := uint64(h[1] & 127)
	field := byte(n)
	var ext [8]byte
	switch field {
	case 126:
		if _, err := io.ReadFull(s.reader, ext[:2]); err != nil {
			return 0, 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(ext[:2]))
	case 127:
		if _, err := io.ReadFull(s.reader, ext[:]); err != nil {
			return 0, 0, nil, err
		}
		n = binary.BigEndian.Uint64(ext[:])
	}
	if n > browserMessageLimit {
		return 0, 0, nil, errors.New("oversized client frame")
	}
	var mask [4]byte
	if _, err := io.ReadFull(s.reader, mask[:]); err != nil {
		return 0, 0, nil, err
	}
	data := make([]byte, int(n))
	if _, err := io.ReadFull(s.reader, data); err != nil {
		return 0, 0, nil, err
	}
	for i := range data {
		data[i] ^= mask[i%4]
	}
	return h[0] & 15, field, data, nil
}

func (s *browserCDPServer) send(op byte, final bool, data []byte) error {
	h := []byte{op, 0}
	if final {
		h[0] |= 128
	}
	switch {
	case len(data) < 126:
		h[1] = byte(len(data))
	case len(data) <= 65535:
		h[1] = 126
		h = binary.BigEndian.AppendUint16(h, uint16(len(data)))
	default:
		h[1] = 127
		h = binary.BigEndian.AppendUint64(h, uint64(len(data)))
	}
	_, err := s.conn.Write(append(h, data...))
	return err
}

func (s *browserCDPServer) readCommand() (browserTestCommand, error) {
	op, _, data, err := s.readFrame()
	var cmd browserTestCommand
	if err != nil {
		return cmd, err
	}
	if op != 1 {
		return cmd, fmt.Errorf("expected text, got %d", op)
	}
	if err := json.Unmarshal(data, &cmd); err != nil {
		return cmd, err
	}
	s.mu.Lock()
	s.commands = append(s.commands, cmd)
	s.mu.Unlock()
	return cmd, nil
}

func (s *browserCDPServer) reply(cmd browserTestCommand, result any) error {
	data, err := json.Marshal(map[string]any{"id": cmd.ID, "result": result})
	if err != nil {
		return err
	}
	return s.send(1, true, data)
}

func (s *browserCDPServer) respond() error {
	for {
		cmd, err := s.readCommand()
		if err != nil {
			return err
		}
		result := map[string]any{}
		switch cmd.Method {
		case "Target.createTarget":
			result["targetId"] = "page"
		case "Target.attachToTarget":
			result["sessionId"] = "session"
		}
		if err := s.reply(cmd, result); err != nil {
			return err
		}
	}
}

func browserTestDial(t *testing.T, s *browserCDPServer) *browserCDP {
	t.Helper()
	c, err := dialBrowserCDP(t.Context(), s.port, "/devtools/browser/test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.close)
	return c
}

func checkBrowserHandshake(t *testing.T) {
	keys := map[string]bool{}
	for _, valid := range []bool{false, true, true} {
		s := newBrowserCDPServer(t, valid, func(s *browserCDPServer) error { _, _, _, err := s.readFrame(); return err })
		c, err := dialBrowserCDP(t.Context(), s.port, "/devtools/browser/test")
		if !valid {
			if err == nil || !strings.Contains(err.Error(), "handshake") {
				t.Fatalf("wrong accept: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		c.close()
		// Closing joins the reader; the handshake key was published before its reply.
		s.mu.Lock()
		key := s.key
		s.mu.Unlock()
		if key == "dGhlIHNhbXBsZSBub25jZQ==" || keys[key] {
			t.Fatal("WebSocket key was not random")
		}
		keys[key] = true
	}
}

func checkBrowserFrames(t *testing.T) {
	for _, size := range []int{125, 126, 65535, 65536} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			payload := []byte(`{"method":"event","params":"` + strings.Repeat("x", size-30) + `"}`)
			if len(payload) != size {
				t.Fatalf("fixture size=%d want=%d", len(payload), size)
			}
			s := newBrowserCDPServer(t, true, func(s *browserCDPServer) error {
				op, field, data, err := s.readFrame()
				if err != nil {
					return err
				}
				want := byte(127)
				if size < 126 {
					want = byte(size)
				} else if size <= 65535 {
					want = 126
				}
				if op != 1 || field != want || !bytes.Equal(data, payload) {
					return errors.New("client frame length or payload differs")
				}
				if err := s.send(1, true, payload); err != nil {
					return err
				}
				_, _, _, err = s.readFrame()
				return err
			})
			c := browserTestDial(t, s)
			if err := c.writeFrame(t.Context(), 1, payload); err != nil {
				t.Fatal(err)
			}
			select {
			case <-c.ready:
			case <-c.done:
				t.Fatal("server frame failed")
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			}
			events, dropped := c.takeEvents()
			if len(events) != 1 || dropped != 0 {
				t.Fatalf("events=%d dropped=%d", len(events), dropped)
			}
			if events[0].Method != "event" || string(events[0].Params) != `"`+strings.Repeat("x", size-30)+`"` {
				t.Fatal("server payload differs")
			}
		})
	}
	for _, wire := range [][]byte{
		binary.BigEndian.AppendUint64([]byte{0x81, 127}, browserMessageLimit+1),
		binary.BigEndian.AppendUint64([]byte{0x81, 127}, 1<<63),
		{0x89, 126, 0, 126}, {0x09, 0}, {0x81, 128},
	} {
		r := bytes.NewReader(wire)
		if _, _, _, err := readBrowserFrame(r, browserMessageLimit); err == nil || errors.Is(err, io.EOF) {
			t.Fatalf("bad length/frame consumed payload: %x %v", wire, err)
		}
	}
	// Aggregate fragment budget must be enforced before reading its payload.
	if _, _, _, err := readBrowserFrame(bytes.NewReader([]byte{0x80, 2}), 1); err == nil || errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func checkBrowserCalls(t *testing.T) {
	s := newBrowserCDPServer(t, true, func(s *browserCDPServer) error {
		first, err := s.readCommand()
		if err != nil {
			return err
		}
		second, err := s.readCommand()
		if err != nil {
			return err
		}
		event := []byte(`{"method":"Page.loadEventFired","params":{"timestamp":3},"sessionId":"session"}`)
		if err := s.send(1, false, event[:20]); err != nil {
			return err
		}
		if err := s.send(9, true, []byte("ping")); err != nil {
			return err
		}
		op, _, data, err := s.readFrame()
		if err != nil {
			return err
		}
		if op != 10 || string(data) != "ping" {
			return errors.New("missing matching pong")
		}
		if err := s.send(0, true, event[20:]); err != nil {
			return err
		}
		if err := s.reply(second, map[string]any{"method": second.Method}); err != nil {
			return err
		}
		if err := s.reply(first, map[string]any{"method": first.Method}); err != nil {
			return err
		}
		_, _, _, err = s.readFrame()
		return err
	})
	c := browserTestDial(t, s)
	errorsCh := make(chan error, 2)
	for _, method := range []string{"first", "second"} {
		go func() {
			var result struct{ Method string }
			err := c.call(t.Context(), "session", method, nil, &result)
			if err == nil && result.Method != method {
				err = fmt.Errorf("mismatched response: %s", result.Method)
			}
			errorsCh <- err
		}()
	}
	for range 2 {
		if err := <-errorsCh; err != nil {
			t.Fatal(err)
		}
	}
	events, dropped := c.takeEvents()
	if len(events) != 1 || events[0].Method != "Page.loadEventFired" || events[0].SessionID != "session" || string(events[0].Params) != `{"timestamp":3}` || dropped != 0 {
		t.Fatalf("events=%+v dropped=%d", events, dropped)
	}
	if events, n := c.takeEvents(); len(events) != 0 || n != 0 {
		t.Fatal("events were not consumed")
	}
}

func checkBrowserCallFailures(t *testing.T) {
	for _, mode := range []string{"CDP error", "cancel", "disconnect", "oversize", "fragment oversize"} {
		t.Run(mode, func(t *testing.T) {
			entered := make(chan struct{})
			s := newBrowserCDPServer(t, true, func(s *browserCDPServer) error {
				cmd, err := s.readCommand()
				if err != nil {
					return err
				}
				close(entered)
				switch mode {
				case "CDP error":
					if err := s.send(1, true, []byte(fmt.Sprintf(`{"id":%d,"error":{"code":-1,"message":"bad method"}}`, cmd.ID))); err != nil {
						return err
					}
					_, _, _, err = s.readFrame()
					return err
				case "disconnect":
					return nil
				case "oversize":
					_, err = s.conn.Write(binary.BigEndian.AppendUint64([]byte{0x81, 127}, browserMessageLimit+1))
					return err
				case "fragment oversize":
					if err := s.send(1, false, bytes.Repeat([]byte("x"), browserMessageLimit)); err != nil {
						return err
					}
					_, err = s.conn.Write([]byte{0x80, 1})
					return err
				default:
					next, err := s.readCommand()
					if err != nil {
						return err
					}
					if err := s.reply(next, map[string]any{}); err != nil {
						return err
					}
					_, _, _, err = s.readFrame()
					return err
				}
			})
			c := browserTestDial(t, s)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- c.call(ctx, "", "test", nil, nil) }()
			<-entered
			if mode == "cancel" {
				cancel()
			}
			err := <-result
			if err == nil {
				t.Fatal("failure accepted")
			}
			if mode == "cancel" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if err := c.call(t.Context(), "", "afterCancel", nil, nil); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "CDP error" && !strings.Contains(err.Error(), "bad method") {
				t.Fatal(err)
			}
			if strings.Contains(mode, "oversize") && !strings.Contains(err.Error(), "8 MiB") {
				t.Fatal(err)
			}
		})
	}
}

type browserFakeProcess struct {
	done  chan struct{}
	ctx   context.Context
	stops int
}

func (p *browserFakeProcess) Done() <-chan struct{} { return p.done }
func (p *browserFakeProcess) Stop() error {
	p.stops++
	select {
	case <-p.done:
	default:
		close(p.done)
	}
	return nil
}

func browserFakeLaunch(t *testing.T, server *browserCDPServer, p *browserFakeProcess, inspect func(string, []string)) BrowserLaunch {
	return func(ctx context.Context, dir string, argv []string, out io.Writer) (BrowserProcess, error) {
		p.ctx = ctx
		if inspect != nil {
			inspect(dir, argv)
		}
		var profile string
		for _, arg := range argv {
			if strings.HasPrefix(arg, "--user-data-dir=") {
				profile = strings.TrimPrefix(arg, "--user-data-dir=")
			}
		}
		if profile == "" {
			return nil, errors.New("no profile")
		}
		if err := os.WriteFile(filepath.Join(profile, "DevToolsActivePort"), []byte(server.port+"\n/devtools/browser/test\n"), 0600); err != nil {
			return nil, err
		}
		return p, nil
	}
}

func checkBrowserLaunch(t *testing.T) {
	root := filepath.Join(t.TempDir(), "browser")
	clock := &toolClock{armed: make(chan toolAlarm, 16)}
	srv := newBrowserCDPServer(t, true, (*browserCDPServer).respond)
	p := &browserFakeProcess{done: make(chan struct{})}
	var profile string
	launch := browserFakeLaunch(t, srv, p, func(dir string, argv []string) {
		if dir != "tree" {
			t.Errorf("worktree=%s", dir)
		}
		for _, arg := range argv {
			if strings.HasPrefix(arg, "--user-data-dir=") {
				profile = strings.TrimPrefix(arg, "--user-data-dir=")
			}
		}
		if filepath.Dir(profile) != root || !strings.HasPrefix(filepath.Base(profile), "run-") {
			t.Errorf("profile=%s", profile)
		}
		want := []string{"--headless=new", "--user-data-dir=" + profile, "--remote-debugging-port=0", "--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-sync", "--disable-background-networking", "--disable-component-update", "--mute-audio", "--window-size=1440,900", "--proxy-server=http://127.0.0.1:2345", "--proxy-bypass-list=<-loopback>", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "about:blank"}
		if !reflect.DeepEqual(argv, want) {
			t.Errorf("flags=%q", argv)
		}
		if info, err := os.Stat(profile); err != nil || !info.IsDir() {
			t.Errorf("profile absent: %v", err)
		}
	})
	s, err := launchBrowser(t.Context(), t.Context(), browserLaunchOptions{Root: root, Worktree: "tree", Proxy: "127.0.0.1:2345", Clock: clock, Launch: launch})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.close() })
	if err := p.ctx.Err(); err != nil {
		t.Fatalf("process inherited the completed action context: %v", err)
	}
	srv.mu.Lock()
	commands := append([]browserTestCommand(nil), srv.commands...)
	srv.mu.Unlock()
	var methods []string
	for i, cmd := range commands {
		methods = append(methods, cmd.Method)
		if i >= 2 && i != 6 && cmd.Session != "session" {
			t.Errorf("session routing: %+v", cmd)
		}
	}
	want := []string{"Target.createTarget", "Target.attachToTarget", "Page.enable", "Runtime.enable", "Network.enable", "Log.enable", "Browser.setDownloadBehavior", "Emulation.setDeviceMetricsOverride"}
	if !reflect.DeepEqual(methods, want) {
		t.Fatalf("commands=%v", methods)
	}
	for i, params := range map[int]map[string]any{
		0: {"url": "about:blank"},
		1: {"targetId": "page", "flatten": true},
		6: {"behavior": "deny"},
		7: {"width": float64(1440), "height": float64(900), "deviceScaleFactor": float64(1), "mobile": false},
	} {
		if !reflect.DeepEqual(commands[i].Params, params) {
			t.Fatalf("parameters for %s=%+v", commands[i].Method, commands[i].Params)
		}
	}
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.cdp.done:
	default:
		t.Fatal("close did not join reader")
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatalf("profile remains: %v", err)
	}
	if err := s.close(); err != nil || p.stops != 1 {
		t.Fatalf("stop count=%d err=%v", p.stops, err)
	}
}

func checkBrowserLaunchFailures(t *testing.T) {
	for _, mode := range []string{"early exit", "timeout", "launch error", "executor start error", "handshake error", "initialize error"} {
		t.Run(mode, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "browser")
			clock := &toolClock{armed: make(chan toolAlarm, 16)}
			p := &browserFakeProcess{done: make(chan struct{})}
			launchErr := errors.New("launch failed")
			var server *browserCDPServer
			if mode == "handshake error" || mode == "initialize error" {
				server = newBrowserCDPServer(t, mode != "handshake error", func(s *browserCDPServer) error {
					if mode == "handshake error" {
						return nil
					}
					cmd, err := s.readCommand()
					if err != nil {
						return err
					}
					if err := s.reply(cmd, map[string]any{}); err != nil {
						return err
					}
					_, _, _, err = s.readFrame()
					return err
				})
			}
			launch := func(ctx context.Context, dir string, argv []string, out io.Writer) (BrowserProcess, error) {
				switch mode {
				case "launch error":
					return nil, launchErr
				case "early exit":
					_, _ = out.Write([]byte(strings.Repeat("old", 30000) + "tail of browser output"))
					close(p.done)
				case "handshake error", "initialize error":
					return browserFakeLaunch(t, server, p, nil)(ctx, dir, argv, out)
				}
				return p, nil
			}
			opts := browserLaunchOptions{Root: root, Clock: clock, Launch: launch}
			if mode == "executor start error" {
				// An executable candidate exists on every platform, but the working directory does not.
				// Even an installed browser found before PATH cannot start in this directory.
				bin := t.TempDir()
				for _, name := range []string{"msedge", "msedge.exe"} {
					if err := os.WriteFile(filepath.Join(bin, name), []byte("not a browser executable"), 0755); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("PATH", bin)
				opts.Worktree = filepath.Join(root, "missing-worktree")
				opts.Launch = nil
			}
			finished := make(chan error, 1)
			go func() {
				_, err := launchBrowser(t.Context(), t.Context(), opts)
				finished <- err
			}()
			if mode == "timeout" {
				// Wait until both the action deadline and first polling timer are armed.
				<-clock.armed
				<-clock.armed
				clock.advance(time.Minute)
			}
			err := <-finished
			if err == nil {
				t.Fatal("startup failure accepted")
			}
			checkBrowserLaunchError(t, mode, err, launchErr)
			wantStops := map[string]int{"early exit": 1, "timeout": 1, "handshake error": 1, "initialize error": 1}[mode]
			if p.stops != wantStops {
				t.Fatalf("process stop count=%d want=%d", p.stops, wantStops)
			}
			entries, readErr := os.ReadDir(root)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("leaked profile: %v %v", entries, readErr)
			}
		})
	}
}

func checkBrowserLaunchError(t *testing.T, mode string, err, launchErr error) {
	t.Helper()
	switch mode {
	case "early exit":
		want := "browser exited before DevTools was ready: " + strings.Repeat("old", 156) + "tail of browser output"
		if err.Error() != want {
			t.Fatal(err)
		}
	case "timeout":
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case "launch error":
		if !errors.Is(err, launchErr) {
			t.Fatal(err)
		}
	case "executor start error":
		if !strings.Contains(err.Error(), "execute") {
			t.Fatal(err)
		}
	}
}

func checkBrowserLookup(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "browser")
	if err := os.WriteFile(file, []byte("binary"), 0600); err != nil {
		t.Fatal(err)
	}
	regular, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	candidates := []string{`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`, `C:\Program Files\Microsoft\Edge\Application\msedge.exe`, `C:\Program Files\Google\Chrome\Application\chrome.exe`, "msedge", "chrome", "google-chrome", "chromium", "chromium-browser", "microsoft-edge"}
	for chosen := 0; chosen <= len(candidates); chosen++ {
		var seen []string
		stat := func(name string) (os.FileInfo, error) {
			seen = append(seen, name)
			if chosen < len(candidates) && name == candidates[chosen] {
				return regular, nil
			}
			return info, nil // Directories are not executable candidates.
		}
		look := func(name string) error {
			seen = append(seen, name)
			if chosen < len(candidates) && name == candidates[chosen] {
				return nil
			}
			return os.ErrNotExist
		}
		got, err := findBrowser(stat, look)
		if chosen == len(candidates) {
			if err == nil || !strings.Contains(err.Error(), "설치된 Edge·Chrome 없음") {
				t.Fatal(err)
			}
		} else if err != nil || got != candidates[chosen] {
			t.Fatalf("got %q err=%v", got, err)
		}
		if !reflect.DeepEqual(seen, candidates[:min(chosen+1, len(candidates))]) {
			t.Fatalf("lookup order=%v", seen)
		}
	}
}
