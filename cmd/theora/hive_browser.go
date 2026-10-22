package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

// A login is Windows only: only Chrome and Edge are handled and the executable
// comes from the Windows registry (§3.2, §8.1). The registry reads and the
// process start are package values, so a test runs every other step on any OS.
var (
	browserProgID  = readBrowserProgID
	browserAppPath = readBrowserAppPath
	browserStart   = gate.StartDesktop
	browserNow     = time.Now
	browserSleep   = sleepContext
)

const (
	// profileLock is the file a browser keeps while it holds a profile;
	// devToolsPort is where the headless one writes its port and path.
	profileLock, devToolsPort = "lockfile", "DevToolsActivePort"
	// windowPoll is how often the login window's profile lock is read,
	// windowStart how long a window may take to appear at all.
	windowPoll, windowStart = time.Second, 10 * time.Second
	// loginLimit bounds the whole login window, devToolsLimit one CDP request.
	loginLimit, devToolsLimit = 15 * time.Minute, 10 * time.Second
	// devToolsPoll is how often the headless browser's port file is read and
	// devToolsFrameLimit the largest answer frame accepted.
	devToolsPoll, devToolsFrameLimit = 100 * time.Millisecond, 1 << 20
)

var (
	errBrowserMissing    = errors.New("Chrome 또는 Edge를 설치하세요")
	errBrowserNotStarted = errors.New("브라우저를 띄우지 못함")
	errLoginTimeout      = errors.New("로그인 시간 초과")
	errBrowserPlatform   = errors.New("Windows에서만 지원")
	// The two below stand for every failure reached through the profile folder or
	// the debug connection. Their text is fixed: a profile path and a DevTools
	// answer are secrets, so neither reaches an error string (§13).
	errBrowserProfile = errors.New("브라우저 프로필을 읽을 수 없음")
	errBrowserDebug   = errors.New("브라우저 디버그 연결 실패")
)

// sleepContext waits one step or ends with the context error, so a waiting loop
// answers cancellation without a wall clock.
func sleepContext(ctx context.Context, step time.Duration) error {
	timer := time.NewTimer(step)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// findBrowserExecutable picks the login browser: Chrome when it is the default
// https handler and has an executable, otherwise Edge. Neither being installed is
// the installation notice, not a silent fallback (§8.1).
func findBrowserExecutable() (string, error) {
	id, err := browserProgID()
	if errors.Is(err, errBrowserPlatform) {
		return "", err
	}
	edge, edgeErr := browserAppPath("msedge.exe")
	if errors.Is(edgeErr, errBrowserPlatform) {
		return "", edgeErr
	}
	if err == nil && strings.EqualFold(id, "ChromeHTML") {
		if path, err := browserAppPath("chrome.exe"); err == nil && regularFile(path) {
			return path, nil
		}
	}
	if edgeErr == nil && regularFile(edge) {
		return edge, nil
	}
	return "", errBrowserMissing
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// openLogin shows the login window with its own profile and returns once the
// browser released that profile, which is what a closed window leaves behind. It
// carries no automation flag: Google refuses to sign in an automated browser.
func openLogin(ctx context.Context, profile, address string) error {
	path, err := findBrowserExecutable()
	if err != nil {
		return err
	}
	stop, err := browserStart(ctx, path, []string{"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check", "--new-window", address})
	if err != nil {
		return err
	}
	defer func() { _ = stop() }()
	return awaitWindow(ctx, profile)
}

// awaitWindow waits for the profile lock to appear and then disappear. A window
// that never takes the profile did not start; one that keeps it too long ends
// with the login timeout rather than holding the caller forever.
func awaitWindow(ctx context.Context, profile string) error {
	lock := filepath.Join(profile, profileLock)
	started := browserNow()
	opened := false
	for {
		_, err := os.Stat(lock)
		switch {
		case err == nil:
			opened = true
		case !errors.Is(err, os.ErrNotExist):
			return errBrowserProfile
		case opened:
			return nil
		}
		waited := browserNow().Sub(started)
		if !opened && waited >= windowStart {
			return errBrowserNotStarted
		}
		if waited >= loginLimit {
			return errLoginTimeout
		}
		if err := browserSleep(ctx, windowPoll); err != nil {
			return err
		}
	}
}

// cdpCookie is one browser cookie as CDP reports it. Expires is seconds since the
// epoch, -1 for a session cookie.
type cdpCookie struct {
	Name    string  `json:"name"`
	Value   string  `json:"value"`
	Domain  string  `json:"domain"`
	Path    string  `json:"path"`
	Expires float64 `json:"expires"`
}

// readCookies starts the same profile without a window and reads its cookies over
// CDP. The window must be gone first: the browser that showed it holds the
// profile, so a second instance would be handed over to it instead of starting.
func readCookies(ctx context.Context, profile string) ([]cdpCookie, error) {
	path, err := findBrowserExecutable()
	if err != nil {
		return nil, err
	}
	active := filepath.Join(profile, devToolsPort)
	// A port file from an earlier run names a dead port, so it goes first.
	if err := os.Remove(active); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errBrowserProfile
	}
	stop, err := browserStart(ctx, path, []string{"--headless=new", "--user-data-dir=" + profile, "--remote-debugging-port=0", "about:blank"})
	if err != nil {
		return nil, err
	}
	defer func() { _ = stop() }()
	port, target, err := awaitDevTools(ctx, active)
	if err != nil {
		return nil, err
	}
	return devToolsCookies(ctx, port, target)
}

// awaitDevTools reads the port on the file's first line and the WebSocket path on
// its second, or fails after devToolsLimit.
func awaitDevTools(ctx context.Context, active string) (string, string, error) {
	deadline := browserNow().Add(devToolsLimit)
	for {
		data, err := os.ReadFile(active)
		if err == nil {
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			if len(lines) > 1 && lines[1] != "" {
				if port, err := strconv.Atoi(strings.TrimSpace(lines[0])); err == nil && port > 0 {
					return strings.TrimSpace(lines[0]), lines[1], nil
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", "", errBrowserProfile
		}
		if browserNow().After(deadline) {
			return "", "", errBrowserDebug
		}
		if err := browserSleep(ctx, devToolsPoll); err != nil {
			return "", "", err
		}
	}
}

// devToolsCookies asks one CDP connection for Storage.getCookies and returns the
// answer. The connection and its read share one bound so an unresponsive browser
// cannot hold the caller. The WebSocket is one net/http upgrade request: no
// dependency is added for a single request on a loopback port (§2.2). Every
// failure here is errBrowserDebug: a DevTools answer carries cookies of every
// site in the profile, so its text never reaches an error string (§13).
func devToolsCookies(ctx context.Context, port, target string) ([]cdpCookie, error) {
	cookies, err := askDevTools(ctx, port, target)
	if err != nil {
		return nil, errBrowserDebug
	}
	return cookies, nil
}

func askDevTools(ctx context.Context, port, target string) ([]cdpCookie, error) {
	ctx, cancel := context.WithTimeout(ctx, devToolsLimit)
	defer cancel()
	dialer := &net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, err
		}
	}
	host := net.JoinHostPort("127.0.0.1", port)
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", target, host); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		return nil, errBrowserDebug
	}
	if err := writeMaskedText(conn, `{"id":1,"method":"Storage.getCookies"}`); err != nil {
		return nil, err
	}
	return readCookiesReply(reader)
}

// writeMaskedText sends one masked text frame. A client frame must be masked.
func writeMaskedText(writer io.Writer, text string) error {
	payload := []byte(text)
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return fmt.Errorf("mask browser debug request: %w", err)
	}
	frame := append([]byte{0x81, 0x80 | byte(len(payload))}, mask[:]...)
	for index, value := range payload {
		frame = append(frame, value^mask[index%4])
	}
	if _, err := writer.Write(frame); err != nil {
		return fmt.Errorf("send browser debug frame: %w", err)
	}
	return nil
}

// readCookiesReply reads frames until the answer to request 1. Only one complete
// text frame is a CDP answer, so a control or fragmented frame ends the read.
func readCookiesReply(reader *bufio.Reader) ([]cdpCookie, error) {
	for {
		payload, err := readTextFrame(reader)
		if err != nil {
			return nil, err
		}
		var reply struct {
			ID     int `json:"id"`
			Result struct {
				Cookies []cdpCookie `json:"cookies"`
			} `json:"result"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &reply); err != nil {
			// The unmarshal error quotes the payload, which holds cookie values.
			return nil, errBrowserDebug
		}
		if reply.Error != nil {
			return nil, errBrowserDebug
		}
		if reply.ID == 1 {
			return reply.Result.Cookies, nil
		}
	}
}

// readTextFrame reads one complete text frame. A masked reply, a fragmented frame,
// and a size outside devToolsFrameLimit are errors. The size covers all three
// WebSocket length forms, because a cookie answer of 64KiB or more uses the
// 64-bit one.
func readTextFrame(reader *bufio.Reader) ([]byte, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(reader, head); err != nil {
		return nil, err
	}
	if head[0]&0x80 == 0 || head[0]&0x0f != 0x1 {
		return nil, errBrowserDebug
	}
	size, err := frameLength(reader, head[1]&0x7f)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// frameLength turns a WebSocket length field into a byte count. The 64-bit form is
// read in full and refused above devToolsFrameLimit before anything is allocated.
func frameLength(reader io.Reader, field byte) (int, error) {
	switch field {
	case 126:
		extended := make([]byte, 2)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, err
		}
		return int(binary.BigEndian.Uint16(extended)), nil
	case 127:
		extended := make([]byte, 8)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, err
		}
		// devToolsFrameLimit bounds a size this far below MaxInt32, so the check
		// above it is enough to keep the allocation safe.
		size := binary.BigEndian.Uint64(extended)
		if size > devToolsFrameLimit {
			return 0, errBrowserDebug
		}
		return int(size), nil
	default:
		return int(field), nil
	}
}
