package main_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// RoundTrip monitors each exchange, including redirects and error bodies.
// Event streams and upgraded sockets have their own waits after the handshake.
func (c *testConsole) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancelCause(req.Context())
	progress := make(testdir.OutputActivity, 1)
	what := req.Method + " " + req.URL.Path + " "
	watch := func(phase string) func() {
		return testdir.WatchIdle(ctx, progress, 30*time.Second, c.activity, func(err error) {
			cancel(c.failure(what+phase, err))
		})
	}
	stop := watch("response headers")
	req = req.WithContext(ctx)
	if req.Body != nil && req.Body != http.NoBody {
		req.Body = struct {
			io.Reader
			io.Closer
		}{io.TeeReader(req.Body, progress), req.Body}
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		stop()
		cancel(err)
		return nil, context.Cause(ctx)
	}
	stop()
	if resp.StatusCode == http.StatusSwitchingProtocols || (resp.StatusCode == http.StatusOK && (req.URL.Path == "/api/events" || req.URL.Path == "/api/desktop/events")) {
		return resp, nil
	}
	stop = watch("response body")
	resp.Body = &consoleBody{ReadCloser: resp.Body, ctx: ctx, progress: progress, stop: func() { stop(); cancel(nil) }}
	return resp, nil
}

type consoleBody struct {
	io.ReadCloser
	ctx      context.Context
	progress testdir.OutputActivity
	stop     func()
}

func (b *consoleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.progress.Write(p[:n])
	if err != nil {
		if cause := context.Cause(b.ctx); cause != nil && err != io.EOF {
			err = cause
		}
		b.stop()
	}
	return n, err
}

func (b *consoleBody) Close() error {
	b.stop()
	return b.ReadCloser.Close()
}

// responseDetail reads a bounded diagnostic before the caller closes the body.
func responseDetail(resp *http.Response) string {
	if resp.Body == nil {
		return resp.Status
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return fmt.Sprintf("%s: %s (reading response: %v)", resp.Status, data, err)
	}
	return fmt.Sprintf("%s: %s", resp.Status, data)
}

// call sends an authenticated console request and returns its response body.
func (c *testConsole) call(method, path string, body any, want int) []byte {
	c.t.Helper()
	data, err := c.request(method, path, body, want)
	if err != nil {
		c.t.Fatal(err)
	}
	return data
}

func (c *testConsole) request(method, path string, body any, want int) ([]byte, error) {
	return c.requestFor(c.t.Context(), method, path, body, want)
}

// requestFor asks as a screen that goes when ctx ends.
func (c *testConsole) requestFor(ctx context.Context, method, path string, body any, want int) ([]byte, error) {
	var buf bytes.Buffer
	if raw, ok := body.([]byte); ok {
		buf.Write(raw)
	} else if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		return nil, fmt.Errorf("%s %s: %s", method, path, responseDetail(resp))
	}
	return io.ReadAll(resp.Body)
}

// get decodes the JSON served by a console read endpoint.
func (c *testConsole) get(path string, dst any) {
	c.t.Helper()
	if err := json.Unmarshal(c.call("GET", path, nil, 200), dst); err != nil {
		c.t.Fatal(err)
	}
}

type consoleEvent struct{ ID, Kind, Data string }

// Keep the event stream paired with the process tree that produces it.
type consoleEvents struct {
	stream   <-chan consoleEvent
	activity processIO
}

func (events consoleEvents) next(t *testing.T, what string) consoleEvent {
	t.Helper()
	return receive(t, events.stream, consoleEvents{activity: events.activity}, what)
}

// events subscribes with an optional replay cursor and yields complete SSE events until cancellation.
func (c *testConsole) events(ctx context.Context, lastID string) consoleEvents {
	c.t.Helper()
	req, err := http.NewRequestWithContext(ctx, "GET", c.base+"/api/events", nil)
	if err != nil {
		c.t.Fatal(err)
	}
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		defer resp.Body.Close()
		c.t.Fatalf("GET /api/events: %s", responseDetail(resp))
	}
	stream := make(chan consoleEvent)
	go func() {
		defer close(stream)
		defer resp.Body.Close()
		scan := bufio.NewScanner(resp.Body)
		scan.Buffer(make([]byte, 4096), 16<<20)
		var event consoleEvent
		for scan.Scan() {
			field, value, _ := strings.Cut(scan.Text(), ":")
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "id":
				event.ID = value
			case "event":
				event.Kind = value
			case "data":
				if event.Data != "" {
					event.Data += "\n"
				}
				event.Data += value
			}
			if scan.Text() == "" && event.Kind != "" {
				select {
				case stream <- event:
				case <-ctx.Done():
					return
				}
				event = consoleEvent{}
			}
		}
	}()
	return consoleEvents{stream: stream, activity: c.activity}
}

// waitConsole checks the public view immediately and on each event until the expected result appears.
func waitConsole(t *testing.T, events consoleEvents, description string, check func() bool) {
	t.Helper()
	for !check() {
		_, ok, err := waitProcessEvent(events.activity, events.stream, 15*time.Second)
		if err != nil {
			if !check() {
				t.Fatalf("waiting for %s: %v", description, err)
			}
			return
		}
		if !ok {
			t.Fatalf("event stream closed while waiting for %s", description)
		}
	}
}

// turnOnPlugins does what the person does for plugins a test puts in their folder.
func turnOnPlugins(t *testing.T, home string, names ...string) {
	t.Helper()
	testdir.WriteJSON(t, filepath.Join(home, "config", "turned-on.json"), map[string][]string{"plugins": names})
}

// mustGit runs the person's Git in a folder and gives what it says.
func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := testdir.Git(dir, args...)
	if err != nil {
		t.Fatal(args, err, out)
	}
	return strings.TrimSpace(out)
}
