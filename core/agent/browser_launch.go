package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

// BrowserProcess retains ownership of descendants even when the launcher exits.
type BrowserProcess interface {
	Done() <-chan struct{}
	Stop() error
}

type BrowserLaunch func(context.Context, string, []string, io.Writer) (BrowserProcess, error)

type browserLaunchOptions struct {
	Root, Worktree, Proxy string
	Clock                 Clock
	Launch                BrowserLaunch
}

type browserSession struct {
	cdp      *browserCDP
	id       string
	profile  string
	process  BrowserProcess
	once     sync.Once
	closeErr error
}

func findBrowser(stat func(string) (os.FileInfo, error), lookPath func(string) error) (string, error) {
	for _, name := range []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		"msedge", "chrome", "google-chrome", "chromium", "chromium-browser", "microsoft-edge",
	} {
		if strings.ContainsAny(name, `/\`) {
			if info, err := stat(name); err == nil && info.Mode().IsRegular() {
				return name, nil
			}
		} else if lookPath(name) == nil {
			return name, nil
		}
	}
	return "", errors.New("설치된 Edge·Chrome 없음")
}

func startBrowserProcess(ctx context.Context, dir string, argv []string, out io.Writer) (BrowserProcess, error) {
	path, err := findBrowser(os.Stat, gate.LookPath)
	if err != nil {
		return nil, err
	}
	process, err := gate.Start(ctx, dir, append([]string{path}, argv...), nil, out)
	if err != nil {
		return nil, err
	}
	return process, nil
}

// The action context bounds startup; lifetime belongs to the run, not this action.
func launchBrowser(ctx, lifetime context.Context, opts browserLaunchOptions) (_ *browserSession, err error) {
	ctx, cancel := opts.Clock.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(opts.Root, 0700); err != nil {
		return nil, err
	}
	profile, err := os.MkdirTemp(opts.Root, "run-")
	if err != nil {
		return nil, err
	}
	s := &browserSession{profile: profile}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.close())
		}
	}()
	launch := opts.Launch
	if launch == nil {
		launch = startBrowserProcess
	}
	out := &browserOutput{}
	s.process, err = launch(lifetime, opts.Worktree, browserFlags(profile, opts.Proxy), out)
	if err != nil {
		return nil, err
	}
	port, target, err := awaitBrowserPort(ctx, opts.Clock, profile, s.process, out)
	if err != nil {
		return nil, err
	}
	s.cdp, err = dialBrowserCDP(ctx, port, target)
	if err != nil {
		return nil, err
	}
	if err := s.initialize(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func browserFlags(profile, proxy string) []string {
	return []string{
		"--headless=new", "--user-data-dir=" + profile, "--remote-debugging-port=0",
		"--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-sync",
		"--disable-background-networking", "--disable-component-update", "--mute-audio",
		"--window-size=1440,900", "--proxy-server=http://" + proxy, "--proxy-bypass-list=<-loopback>",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "about:blank",
	}
}

func awaitBrowserPort(ctx context.Context, clock Clock, profile string, process BrowserProcess, out *browserOutput) (string, string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		select {
		case <-process.Done():
			return "", "", fmt.Errorf("browser exited before DevTools was ready: %s", out.tail(490))
		default:
		}
		data, err := fileio.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
		if err == nil {
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			if len(lines) >= 2 && lines[0] != "" && lines[1] != "" {
				return lines[0], lines[1], nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
		poll, cancel := clock.WithTimeout(ctx, 100*time.Millisecond)
		select {
		case <-ctx.Done():
			cancel()
			return "", "", ctx.Err()
		case <-process.Done():
			cancel()
			return "", "", fmt.Errorf("browser exited before DevTools was ready: %s", out.tail(490))
		case <-poll.Done():
			cancel()
		}
	}
}

func (s *browserSession) initialize(ctx context.Context) error {
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := s.cdp.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		return err
	}
	if target.TargetID == "" {
		return errors.New("CDP returned no target")
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := s.cdp.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
		return err
	}
	if attached.SessionID == "" {
		return errors.New("CDP returned no session")
	}
	s.id = attached.SessionID
	for _, domain := range []string{"Page", "Runtime", "Network", "Log"} {
		if err := s.call(ctx, domain+".enable", nil, nil); err != nil {
			return err
		}
	}
	if err := s.cdp.call(ctx, "", "Browser.setDownloadBehavior", map[string]any{"behavior": "deny"}, nil); err != nil {
		return err
	}
	return s.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": 1440, "height": 900, "deviceScaleFactor": 1, "mobile": false}, nil)
}

func (s *browserSession) call(ctx context.Context, method string, params, result any) error {
	return s.cdp.call(ctx, s.id, method, params, result)
}

func (s *browserSession) close() error {
	s.once.Do(func() {
		if s.cdp != nil {
			s.cdp.close()
		}
		if s.process != nil {
			s.closeErr = s.process.Stop()
		}
		s.closeErr = errors.Join(s.closeErr, os.RemoveAll(s.profile))
	})
	return s.closeErr
}

// Keep the tail while continuously draining output; the writer is shared by stdout/stderr.
type browserOutput struct {
	mu   sync.Mutex
	data []byte
}

func (out *browserOutput) Write(data []byte) (int, error) {
	out.mu.Lock()
	defer out.mu.Unlock()
	n := len(data)
	if len(data) >= 64<<10 {
		out.data = append(out.data[:0], data[len(data)-(64<<10):]...)
	} else {
		drop := max(0, len(out.data)+len(data)-(64<<10))
		out.data = append(out.data[drop:], data...)
	}
	return n, nil
}

func (out *browserOutput) tail(limit int) string {
	out.mu.Lock()
	defer out.mu.Unlock()
	text := []rune(string(out.data))
	return string(text[max(0, len(text)-limit):])
}
