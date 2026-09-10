package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridge"
)

func TestDevelopmentSessionPrivateChannel(t *testing.T) {
	c := bridge.DevelopmentSessionConfig{Capacity: 1, API: bridge.LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "session"}}
	raw, _ := json.Marshal(c)
	path := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	config, err := bridge.ResolveConfig(t.TempDir(), commandTestSpawnID)
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var output bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- runDevelopmentSession(ctx, config, path, uint64(w.Fd()), &output) }()
	var channel struct{ Origin, Bearer string }
	if err = json.NewDecoder(r).Decode(&channel); err != nil {
		t.Fatal(err)
	}
	if channel.Bearer == "" || !strings.HasPrefix(channel.Origin, "http://127.0.0.1:") {
		t.Fatal("private channel missing")
	}
	if duplicate, _, err := bridge.StartDevelopmentSession(ctx, config, c); err == nil {
		duplicate.Close()
		t.Fatal("duplicate exclusive runtime")
	}
	cancel()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("drain timeout")
	}
	if strings.Contains(output.String(), channel.Bearer) {
		t.Fatal("bearer in output")
	}
	if _, err = privateSessionChannel(uint64(os.Stdout.Fd())); err == nil {
		t.Fatal("stdout accepted")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = privateSessionChannel(uint64(f.Fd())); err == nil {
		t.Fatal("disk channel accepted")
	}
}
