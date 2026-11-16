package agent

import (
	"context"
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
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

func browserServeArguments(raw json.RawMessage, argv []string) error {
	if len(argv) == 0 || argv[0] == "" || !strings.Contains(strings.Join(argv, "\x00"), "{port}") {
		return errors.New("serve argv requires an executable and {port}")
	}
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	for _, value := range values {
		if string(value) == "null" {
			return errors.New("serve argv must not contain null")
		}
	}
	return nil
}

func (b *BrowserAccess) action(ctx context.Context, spec Spec, args browserArgs) (string, batchStats, error) {
	if args.Action == "serve" {
		origin, err := b.serve(ctx, spec, args.Argv)
		data, _ := json.Marshal(map[string]string{"origin": origin})
		return string(data), batchStats{}, err
	}
	if args.Action == "console" && b.page == nil && b.serveOutput != nil {
		return "serve: " + b.serveOutput.read(), batchStats{}, nil
	}
	if err := b.start(ctx, spec); err != nil {
		return "", batchStats{}, err
	}
	out, stats, err := b.page.action(ctx, spec, args)
	if args.Action == "console" && b.serveOutput != nil {
		out += "\nserve: " + b.serveOutput.read()
	}
	return out, stats, err
}

func (b *BrowserAccess) serve(ctx context.Context, spec Spec, argv []string) (string, error) {
	if argv != nil {
		if !b.CommandServe {
			return "", fmt.Errorf("%w: command serve is unavailable for this role", errWebDenied)
		}
		return b.serveCommand(ctx, spec, argv)
	}
	if b.static == nil {
		listener, err := b.listen(ctx)
		if err != nil {
			return "", err
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			browserServeFile(w, r, spec.Worktree)
		})}
		b.static = &browserStaticServe{server: server, port: listener.Addr().(*net.TCPAddr).Port, done: make(chan struct{})}
		done := b.static.done
		go func() { defer close(done); _ = server.Serve(listener) }()
	}
	b.allowServePorts()
	return browserServeOrigin(b.static.port), nil
}

func browserServeOrigin(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

func (b *BrowserAccess) allowServePorts() {
	if b.proxy == nil {
		return
	}
	b.proxy.AllowPort(b.commandPort)
	if b.static != nil {
		b.proxy.AllowPort(b.static.port)
	}
}

func (b *BrowserAccess) stopCommand() error {
	if b.proxy != nil {
		b.proxy.RemovePort(b.commandPort)
	}
	b.commandPort = 0
	process := b.command
	b.command = nil
	if process != nil {
		return process.Stop()
	}
	return nil
}

func startBrowserServe(ctx context.Context, dir string, argv []string, out io.Writer) (BrowserProcess, error) {
	process, err := gate.Start(ctx, dir, argv, nil, out)
	if err != nil {
		return nil, err
	}
	return process, nil
}

func (b *BrowserAccess) serveCommand(ctx context.Context, spec Spec, argv []string) (string, error) {
	if err := b.stopCommand(); err != nil {
		return "", err
	}
	listener, err := b.listen(ctx)
	if err != nil {
		return "", err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return "", err
	}
	expanded := append([]string(nil), argv...)
	for i, arg := range expanded {
		expanded[i] = strings.ReplaceAll(arg, "{port}", strconv.Itoa(port))
	}
	start := b.Start
	if start == nil {
		start = startBrowserServe
	}
	if b.serveOutput == nil {
		b.serveOutput = &browserServeOutput{}
	}
	lifetime := b.lifetime
	if lifetime == nil {
		lifetime = ctx
	}
	b.command, err = start(lifetime, spec.Worktree, expanded, b.serveOutput)
	if b.command != nil {
		b.served = true
	}
	if err == nil {
		err = b.waitServe(ctx, spec.Clock, b.command, browserServeOrigin(port))
	}
	if err != nil {
		stopErr := b.stopCommand()
		return "", fmt.Errorf("serve did not respond: %w: %s", errors.Join(err, stopErr), b.serveOutput.tail())
	}
	b.commandPort = port
	b.allowServePorts()
	return browserServeOrigin(port), nil
}

func (b *BrowserAccess) listen(ctx context.Context) (net.Listener, error) {
	if b.Listen != nil {
		return b.Listen("tcp", "127.0.0.1:0")
	}
	return (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
}

func (b *BrowserAccess) waitServe(ctx context.Context, clock Clock, process BrowserProcess, origin string) error {
	if process == nil {
		return errors.New("serve returned no process")
	}
	ctx, cancel := context.WithCancel(ctx)
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		select {
		case <-process.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	defer func() { cancel(); <-joined }()
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: b.DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-process.Done():
			return errors.New("serve exited before responding")
		default:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/", nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			if err := resp.Body.Close(); err != nil {
				return err
			}
			select {
			case <-process.Done():
				return errors.New("serve exited before responding")
			default:
				return ctx.Err()
			}
		}
		poll, cancel := clock.WithTimeout(ctx, 200*time.Millisecond)
		select {
		case <-poll.Done():
		case <-ctx.Done():
		}
		cancel()
	}
}

type browserStaticServe struct {
	server *http.Server
	port   int
	done   chan struct{}
}

func (s *browserStaticServe) close() error {
	err := s.server.Close()
	<-s.done
	return err
}

func browserServeFile(w http.ResponseWriter, r *http.Request, worktree string) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "."
	}
	file, err := browserOpenServeFile(worktree, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := file.Stat()
	if err == nil && info.IsDir() {
		_ = file.Close()
		file, err = browserOpenServeFile(worktree, filepath.Join(name, "index.html"))
		if err == nil {
			info, err = file.Stat()
		}
	}
	if file != nil {
		defer file.Close()
	}
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func browserOpenServeFile(worktree, name string) (*os.File, error) {
	root, rel, err := checkedPath(worktree, name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(rel)
}

type browserServeOutput struct {
	mu  sync.Mutex
	log browserLog
}

func (o *browserServeOutput) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := len(data)
	if n >= toolOutputLimit {
		drop := n - toolOutputLimit + 1
		o.log.dropped += drop
		data = data[drop:]
	}
	o.log.append(string(data))
	return n, nil
}

func (o *browserServeOutput) read() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.log.read()
}

func (o *browserServeOutput) tail() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	text := []rune(strings.Join(o.log.lines, "\n"))
	return string(text[max(0, len(text)-490):])
}
