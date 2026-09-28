package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridge"
)

type privateDelivery chan []byte

func (p privateDelivery) Write(b []byte) (int, error) {
	p <- append([]byte(nil), b...)
	return len(b), nil
}

func TestLocalUISessionAndShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config := bridge.Config{DataDir: t.TempDir(), SpawnID: strings.Repeat("a", 32)}
	api := bridge.LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "local"}
	var output bytes.Buffer
	channel := make(privateDelivery, 1)
	done := make(chan error, 1)
	go func() { done <- serve(ctx, config, api, channel, &output) }()
	var session struct{ Origin, Project, Bearer string }
	select {
	case payload := <-channel:
		if err := json.Unmarshal(payload, &session); err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("private session not delivered")
	}
	if session.Project != "project" || session.Bearer == "" || !strings.HasPrefix(session.Origin, "http://127.0.0.1:") {
		t.Fatal("invalid private session")
	}
	request, _ := http.NewRequest(http.MethodPost, session.Origin+"/api/flow/tasks/query", strings.NewReader(`{"Project":"project"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", session.Origin)
	request.Header.Set("Authorization", "Bearer "+session.Bearer)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("authenticated query: %d", response.StatusCode)
	}
	cancel()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("UI shutdown did not join")
	}
	if strings.Contains(output.String(), session.Bearer) || strings.TrimSpace(output.String()) != session.Origin {
		t.Fatal("stdout must contain only the non-secret origin")
	}
	server, _, err := bridge.StartLocalAPI(context.Background(), config, api)
	if err != nil {
		t.Fatal("exclusive lease not released after shutdown")
	}
	server.Close()
}

func TestRunRejectsRemovedCapacityFlag(t *testing.T) {
	err := run([]string{"--capacity", "1"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "flag provided but not defined: -capacity") {
		t.Fatalf("removed capacity flag was not rejected: %v", err)
	}
}

func TestPrivatePipeRejectsStandardStreamsAndFiles(t *testing.T) {
	for _, handle := range []uint64{0, uint64(os.Stdin.Fd()), uint64(os.Stdout.Fd()), uint64(os.Stderr.Fd())} {
		if _, err := privatePipe(handle); err == nil {
			t.Fatal("standard handle accepted")
		}
	}
	file, err := os.CreateTemp(t.TempDir(), "not-a-pipe")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err = privatePipe(uint64(file.Fd())); err == nil {
		t.Fatal("disk session channel accepted")
	}
}

func TestAPIConfigRejectsUnknownAndTrailingData(t *testing.T) {
	for _, content := range []string{
		`{"Bearer":"forbidden"}`,
		`{"Project":"p","Mutations":true}`,
		`{"Project":"p","Administrator":true}`,
		`{"Project":"p","ExecutionCapacity":1}`,
		`{"Project":"p","CrewCeiling":{"Concurrency":1}}`,
		`{"Project":"p"}{}`,
		strings.Repeat(" ", 65537),
	} {
		path := filepath.Join(t.TempDir(), "api.json")
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readAPIConfig(path); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}
