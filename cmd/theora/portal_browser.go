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

// A login is Windows-only: the executable comes from the registry, and only Chrome and Edge are handled (§3.2, §8.1).
// The registry reads and the process start are package values, so a test runs every other step on any OS.
var (
	browserProgID  = readBrowserProgID
	browserAppPath = readBrowserAppPath
	browserStart   = gate.StartDesktop
	browserNow     = time.Now
	browserSleep   = sleepContext
)

const (
	// A browser holds the profile while lockfile exists; the headless one writes its port and path to DevToolsActivePort.
	profileLock, devToolsPort        = "lockfile", "DevToolsActivePort"
	windowPoll, windowStart          = time.Second, 10 * time.Second
	loginLimit, devToolsLimit        = 15 * time.Minute, 10 * time.Second
	devToolsPoll, devToolsFrameLimit = 100 * time.Millisecond, 1 << 20
)

var (
	errBrowserMissing    = portalMessage("Chrome 또는 Edge를 설치하세요")
	errBrowserNotStarted = portalMessage("브라우저를 띄우지 못함")
	errLoginTimeout      = portalMessage("로그인 시간 초과")
	errBrowserPlatform   = portalMessage("Windows에서만 지원")
	// Profile paths and DevTools answers are secrets, so these errors stay fixed text (§13).
	errBrowserProfile = portalMessage("브라우저 프로필을 읽을 수 없음")
	errBrowserDebug   = portalMessage("브라우저 디버그 연결 실패")
)

// A waiting loop answers cancellation through the context, not a wall clock.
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

// Neither installed is the installation notice, not a silent fallback (§8.1).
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

// No automation flag: Google refuses to sign in an automated browser (§8.1).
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

// A window that never takes the profile did not start; one that keeps it past the limit is a timeout, not a hung caller.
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

// Expires is seconds since the epoch, -1 for a session cookie.
type cdpCookie struct {
	Name    string  `json:"name"`
	Value   string  `json:"value"`
	Domain  string  `json:"domain"`
	Path    string  `json:"path"`
	Expires float64 `json:"expires"`
}

// The window must be gone first: a second instance is handed over to the browser that still holds the profile (§8.1).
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

// One net/http upgrade: no WebSocket dependency for a single loopback request (§8.1).
// Every failure is errBrowserDebug: a DevTools answer holds every site's cookies (§13).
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

// A client frame must be masked.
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

// Only one complete text frame is a CDP answer, so a control or fragmented frame ends the read.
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

// A cookie answer of 64KiB or more uses the 64-bit length, so all three WebSocket forms are accepted.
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

// The 64-bit form is refused above the limit before the payload is allocated.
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
		// The limit is far below MaxInt32, so passing it keeps the int conversion safe.
		size := binary.BigEndian.Uint64(extended)
		if size > devToolsFrameLimit {
			return 0, errBrowserDebug
		}
		return int(size), nil
	default:
		return int(field), nil
	}
}
