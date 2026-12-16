package main_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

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
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			c.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.base+path, &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		c.t.Fatalf("%s %s: %s", method, path, responseDetail(resp))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return data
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
