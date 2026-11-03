package main

import (
	"context"
	"errors"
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
	// How long a DevTools answer may take; a test shortens it instead of waiting (§8.1).
	devToolsLimit = 10 * time.Second
)

const (
	// A browser holds the profile while lockfile exists; the headless one writes its port and path to DevToolsActivePort.
	profileLock, devToolsPort        = "lockfile", "DevToolsActivePort"
	windowPoll, windowStart          = time.Second, 10 * time.Second
	loginLimit                       = 15 * time.Minute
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
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return portalBrowserError(err)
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
func readCookies(ctx context.Context, profile string) (cookies []cdpCookie, err error) {
	err = headlessDevTools(ctx, profile, func(ctx context.Context, port, target string) error {
		cookies, err = askDevTools(ctx, port, target)
		return err
	})
	return cookies, err
}

func headlessDevTools(ctx context.Context, profile string, read func(context.Context, string, string) error) error {
	path, err := findBrowserExecutable()
	if err != nil {
		return err
	}
	active := filepath.Join(profile, devToolsPort)
	// A port file from an earlier run names a dead port, so it goes first.
	if err := os.Remove(active); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errBrowserProfile
	}
	stop, err := browserStart(ctx, path, []string{"--headless=new", "--user-data-dir=" + profile, "--remote-debugging-port=0", "about:blank"})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return portalBrowserError(err)
	}
	defer func() { _ = stop() }()
	port, target, err := awaitDevTools(ctx, active)
	if err == nil {
		readCtx, cancel := context.WithTimeout(ctx, devToolsLimit)
		defer cancel()
		err = read(readCtx, port, target)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if errors.Is(err, errBrowserProfile) {
			return errBrowserProfile
		}
		return errBrowserDebug
	}
	return nil
}

func awaitDevTools(ctx context.Context, active string) (string, string, error) {
	deadline := browserNow().Add(devToolsLimit)
	for {
		data, err := os.ReadFile(active)
		if err == nil {
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			if len(lines) > 1 && lines[1] != "" {
				if port, err := strconv.Atoi(strings.TrimSpace(lines[0])); err == nil && port > 0 && port <= 65535 {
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
