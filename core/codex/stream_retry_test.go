package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const partialStream = "event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"partial\"}]}}\n\n"

func TestBrokenStreamRetries(t *testing.T) {
	t.Run("completed", checkBrokenThenCompleted)
	t.Run("limit", checkBrokenLimit)
	t.Run("cancel", checkBrokenCancel)
}

func checkBrokenThenCompleted(t *testing.T) {
	var bodies [][]byte
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		// Stream interruptions do not use Retry-After.
		w.Header().Set("Retry-After", "100")
		if len(bodies) == 1 {
			fmt.Fprint(w, partialStream)
			return
		}
		respondText(t, w)
	})
	var logs bytes.Buffer
	client.opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	got, err := client.Complete(context.Background(), Request{RunID: "42", Model: "m", Items: []Item{{Kind: "message", Role: "user", Text: "same"}}})
	if err != nil || got.Status != "completed" || len(got.Items) != 1 || got.Items[0].Text != "pong" || got.Usage != (Usage{21, 2, 8}) {
		t.Fatalf("response %+v error %v", got, err)
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) || !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second}) {
		t.Fatalf("bodies %q waits %v", bodies, *waits)
	}
	checkBrokenLogs(t, logs.String(), 1)
}

func checkBrokenLimit(t *testing.T) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, partialStream)
	})
	got, err := client.Complete(context.Background(), Request{})
	var rejected *ErrProviderRejected
	if calls != 6 || !reflect.DeepEqual(got, Response{}) || !errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrStreamBroken) || errors.As(err, &rejected) {
		t.Fatalf("calls %d response %+v error %v", calls, got, err)
	}
	if !strings.Contains(err.Error(), "stream broken") || !reflect.DeepEqual(*waits, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}) {
		t.Fatalf("error %v waits %v", err, *waits)
	}
}

func checkBrokenCancel(t *testing.T) {
	calls := 0
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, partialStream)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client.opts.Wait = func(waitCtx context.Context, delay time.Duration) error {
		*waits = append(*waits, delay)
		if waitCtx != ctx {
			t.Error("Wait did not receive request context")
		}
		cancel()
		return wait(waitCtx, delay)
	}
	got, err := client.Complete(ctx, Request{})
	if !errors.Is(err, context.Canceled) || calls != 1 || len(*waits) != 1 || !reflect.DeepEqual(got, Response{}) {
		t.Fatalf("calls %d waits %v response %+v error %v", calls, *waits, got, err)
	}
}

func TestStreamErrorKeepsCause(t *testing.T) {
	err := Frames(frameErrorReader{}, func(string, string) (bool, error) { return false, nil })
	if !errors.Is(err, ErrStreamBroken) || !errors.Is(err, ErrProviderUnavailable) || !strings.Contains(err.Error(), "read failed") {
		t.Fatal(err)
	}
	err = Frames(strings.NewReader(""), func(string, string) (bool, error) { return false, nil })
	if !errors.Is(err, ErrStreamBroken) || !errors.Is(err, ErrProviderUnavailable) || !strings.Contains(err.Error(), "without a terminal event") {
		t.Fatal(err)
	}
}

type streamErrorReader struct{ message string }

func (r streamErrorReader) Read([]byte) (int, error) { return 0, errors.New(r.message) }

func TestStreamErrorIsScrubbed(t *testing.T) {
	t.Run("readResponse", checkStreamScrubbed)
	t.Run("Complete", checkTrailerScrubbed)
}

func checkStreamScrubbed(t *testing.T) {
	client := NewClient(testAuth(), Options{})
	token := client.auth.AccessToken
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(streamErrorReader{message: "bad trailer " + token + " old-secret"})}
	_, err := client.readResponse(context.Background(), resp, []string{"old-secret"}, nil)
	if !errors.Is(err, ErrStreamBroken) || !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "old-secret") || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatal(err)
	}
}

func checkTrailerScrubbed(t *testing.T) {
	calls := 0
	token := testAuth().AccessToken
	client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		conn, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprintf(buffer, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n0\r\nbad trailer %s\r\n\r\n", len(partialStream), partialStream, token)
		if err := buffer.Flush(); err != nil {
			t.Error(err)
		}
	})
	var logs bytes.Buffer
	client.opts.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	got, err := client.Complete(context.Background(), Request{RunID: "42"})
	if calls != 6 || len(*waits) != 5 || !reflect.DeepEqual(got, Response{}) || !errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrStreamBroken) {
		t.Fatalf("calls %d waits %v response %+v error %v", calls, *waits, got, err)
	}
	if strings.Contains(err.Error(), token) || strings.Contains(logs.String(), token) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error %v logs %s", err, logs.String())
	}
	checkBrokenLogs(t, logs.String(), 5)
}

func checkBrokenLogs(t *testing.T, text string, count int) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != count {
		t.Fatalf("logs %s", text)
	}
	for i, line := range lines {
		var entry struct {
			Level, Msg, Run, Cause string
			Try                    int
			Delay                  time.Duration
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if entry.Level != "INFO" || entry.Msg != "model stream broken; retrying" || entry.Run != "42" || entry.Try != i+1 || entry.Delay != time.Duration(2<<i)*time.Second || entry.Cause == "" {
			t.Fatalf("log %+v", entry)
		}
		if count == 5 && !strings.Contains(entry.Cause, "[redacted]") {
			t.Fatalf("cause %q", entry.Cause)
		}
	}
}

func TestTerminalFailedStreamIsNotRetried(t *testing.T) {
	checkOtherFailedNoRetry(t)
}
