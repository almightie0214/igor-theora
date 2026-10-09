package codex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStreamIdleTimeoutAndCancellation(t *testing.T) {
	for _, mode := range []string{"idle", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				if mode == "cancel" {
					cancel()
				}
				<-r.Context().Done()
			}))
			defer s.Close()
			start := time.Now()
			waits := 0
			_, err := NewClient(testAuth(), Options{URL: s.URL, IdleTimeout: 20 * time.Millisecond, Wait: func(context.Context, time.Duration) error { waits++; return nil }}).Complete(ctx, Request{})
			want := ErrProviderUnavailable
			if mode == "cancel" {
				want = context.Canceled
			}
			wantWaits := 5
			if mode == "cancel" {
				wantWaits = 0
			}
			if !errors.Is(err, want) || waits != wantWaits {
				t.Fatalf("got %v want %v", err, want)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatal("did not return promptly")
			}
		})
	}
}

func TestRedirectsAreRejected(t *testing.T) {
	visits := 0
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visits++ }))
	defer destination.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, 302) }))
	defer s.Close()
	_, err := NewClient(testAuth(), Options{URL: s.URL}).Complete(context.Background(), Request{})
	var rejected *ErrProviderRejected
	if !errors.As(err, &rejected) || rejected.Status != 302 || visits != 0 {
		t.Fatalf("error %v visits %d", err, visits)
	}
}

func TestConnectionFailureAndCancelledBackoff(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	address := s.URL
	s.Close()
	delays := 0
	_, err := NewClient(testAuth(), Options{URL: address, Wait: func(context.Context, time.Duration) error { delays++; return nil }}).Complete(context.Background(), Request{})
	if !errors.Is(err, ErrProviderUnavailable) || delays != 5 {
		t.Fatalf("%v waits=%d", err, delays)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := wait(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
