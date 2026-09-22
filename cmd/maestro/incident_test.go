package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/maestro"
)

func TestStartIncidentPeerUsesConfiguredRequestTimeout(t *testing.T) {
	canceled := make(chan struct{}, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	defer server.Close()
	config := maestro.Config{DataDir: t.TempDir(), API: &maestro.APIConfig{}, PeerRequestTimeout: 35 * time.Millisecond}
	stop, err := startIncidentPeer(context.Background(), &config, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	session := struct{ Origin, Project, Bearer string }{server.URL, "project", "private-test-bearer"}
	if err := json.NewEncoder(config.API.PeerSession).Encode(session); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("configured peer timeout did not cancel the actual HTTP request")
	}
}
