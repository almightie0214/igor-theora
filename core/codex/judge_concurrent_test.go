package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

type batchArrival struct {
	id      int
	release chan int
	written chan struct{}
}

type batchResult struct {
	answers map[string]float64
	usage   JudgeUsage
	err     error
}

func TestNoulsConcurrentBatches(t *testing.T) {
	t.Parallel()
	t.Run("bounded_reverse", testNoulsBounded)
	t.Run("cancel_on_error", testNoulsCancel)
}

func startBatchJudge(t *testing.T) (chan batchArrival, chan int, <-chan batchResult) {
	arrivals, canceled := make(chan batchArrival, 5), make(chan int, 5)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Questions map[string]noulQuestion `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		id := 5
		for key := range body.Questions {
			n, err := strconv.Atoi(key)
			if err != nil {
				t.Error(err)
				return
			}
			id = min(id, n/40)
		}
		release := make(chan int, 1)
		written := make(chan struct{})
		defer close(written)
		arrivals <- batchArrival{id, release, written}
		select {
		case status := <-release:
			if status != 200 {
				w.WriteHeader(status)
				return
			}
			answers := map[string]any{}
			for key := range body.Questions {
				n, _ := strconv.Atoi(key)
				answers[key] = map[string]float64{"noul": float64(n) / 200}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]int{"input_tokens": id + 1}})
			w.(http.Flusher).Flush()
		case <-r.Context().Done():
			canceled <- id
		case <-ctx.Done():
		}
	}))
	t.Cleanup(server.Close)
	// Cleanup cancellation must happen before Close waits for blocked handlers.
	t.Cleanup(cancel)
	qs := make([]JudgeQuestion, 200)
	for i := range qs {
		qs[i] = JudgeQuestion{ID: fmt.Sprint(i), Instructions: "read"}
	}
	done := make(chan batchResult, 1)
	go func() {
		a, u, err := (Judge{URL: server.URL, HTTP: server.Client()}).Nouls(ctx, "state", qs)
		done <- batchResult{a, u, err}
	}()
	return arrivals, canceled, done
}

func takeBatch(t *testing.T, arrivals <-chan batchArrival) batchArrival {
	select {
	case a := <-arrivals:
		return a
	case <-time.After(15 * time.Second):
		t.Fatal("batch did not arrive")
		return batchArrival{}
	}
}

func takeBatchResult(t *testing.T, done <-chan batchResult) batchResult {
	select {
	case r := <-done:
		return r
	case <-time.After(15 * time.Second):
		t.Fatal("Nouls did not join its requests")
		return batchResult{}
	}
}

func testNoulsBounded(t *testing.T) {
	arrivals, _, done := startBatchJudge(t)
	first := make([]batchArrival, 4)
	for i := range first {
		first[i] = takeBatch(t, arrivals)
	}
	select {
	case <-arrivals:
		t.Fatal("fifth request exceeded four in flight")
	case <-time.After(100 * time.Millisecond):
	}
	// Release in reverse arrival order, with the fifth preceding the first three.
	writeBatch(t, first[3])
	fifth := takeBatch(t, arrivals)
	writeBatch(t, fifth)
	for i := 2; i >= 0; i-- {
		writeBatch(t, first[i])
	}
	r := takeBatchResult(t, done)
	if r.err != nil || r.usage != (JudgeUsage{Requests: 5, InputTokens: 15}) || len(r.answers) != 200 {
		t.Fatalf("result: %+v answers=%d", r, len(r.answers))
	}
	for i := 0; i < 200; i++ {
		if r.answers[fmt.Sprint(i)] != float64(i)/200 {
			t.Fatalf("ID %d merged incorrectly", i)
		}
	}
}

func writeBatch(t *testing.T, batch batchArrival) {
	batch.release <- 200
	select {
	case <-batch.written:
	case <-time.After(15 * time.Second):
		t.Fatal("released response was not written")
	}
}

func testNoulsCancel(t *testing.T) {
	arrivals, canceled, done := startBatchJudge(t)
	first := make([]batchArrival, 4)
	for i := range first {
		first[i] = takeBatch(t, arrivals)
	}
	first[0].release <- 200
	fifth := takeBatch(t, arrivals) // The successful batch was accounted for.
	first[1].release <- 422
	r := takeBatchResult(t, done)
	var status *JudgeStatusError
	if !errors.As(r.err, &status) || status.Status != 422 || r.answers != nil || r.usage != (JudgeUsage{Requests: 2, InputTokens: first[0].id + 1}) {
		t.Fatalf("partial failure: %+v", r)
	}
	want := map[int]bool{first[2].id: true, first[3].id: true, fifth.id: true}
	for range 3 {
		select {
		case id := <-canceled:
			if !want[id] {
				t.Fatalf("unexpected cancellation %d", id)
			}
			delete(want, id)
		case <-time.After(15 * time.Second):
			t.Fatal("remaining batch was not canceled")
		}
	}
}
