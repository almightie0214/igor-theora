package codex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStreamWithoutCompletedIsUnavailable(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"hi\"}]}}\n\n"))
	}))
	defer s.Close()
	waits := 0
	c := NewClient(&Auth{AccessToken: "access", AccountID: "account", ExpiresAt: time.Now().Add(time.Hour)}, Options{URL: s.URL, Wait: func(context.Context, time.Duration) error { waits++; return nil }})
	got, err := c.Complete(context.Background(), Request{})
	if !errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrStreamBroken) || waits != 5 || len(got.Items) != 0 || got.Status != "" {
		t.Fatalf("got %v", err)
	}
}
