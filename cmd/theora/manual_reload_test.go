package main

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestEngineReloadRoute(t *testing.T) {
	t.Parallel()
	project, s, c, h := writeConsole(t)
	if _, err := s.SetRunControl(context.Background(), store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
		t.Fatal(err)
	}
	setEndpointContract(t, project, 1)
	listener := endpointListener(t, project)
	c.wake = listener.Addr().String()
	if out := consolePost(h, "/engine/reload", `{}`); out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	acceptEndpoint(t, listener).Close()
	quietEndpoint(t, listener)
	if _, err := os.Stat(runtimePath(project, "reload")); err != nil {
		t.Fatal("missing reload signal", err)
	}
	if _, err := os.Stat(runtimePath(project, "quota")); !os.IsNotExist(err) {
		t.Fatal("reload requested a quota query", err)
	}
	if err := os.Remove(runtimePath(project, "reload")); err != nil {
		t.Fatal(err)
	}
	c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{"state": "stopped"}, nil }
	if out := consolePost(h, "/engine/reload", `{}`); out.Code != 409 || !strings.Contains(out.Body.String(), "엔진이 꺼져 있다") {
		t.Fatal(out.Code, out.Body)
	}
	if _, err := os.Stat(runtimePath(project, "reload")); !os.IsNotExist(err) {
		t.Fatal("stopped engine received signal", err)
	}
	quietEndpoint(t, listener)
	for _, body := range []string{`{"extra":true}`, `[]`} {
		if out := consolePost(h, "/engine/reload", body); out.Code != 400 {
			t.Fatal(out.Code, out.Body)
		}
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/engine/reload", nil))
	if out.Code != 405 || out.Header().Get("Allow") != "POST" {
		t.Fatal(out.Code, out.Header())
	}
}

func TestLoginWakesEngine(t *testing.T) {
	t.Parallel()
	project, _ := executionTestProject(t)
	listener := endpointListener(t, project)
	failed := errors.New("login failed")
	if err := authenticate(context.Background(), "login", "codex", "", project, io.Discard, func(context.Context, string) error { return failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	quietEndpoint(t, listener)
	if err := authenticate(context.Background(), "login", "codex", "", project, io.Discard, loginWriter("codex", "one", "one@example.com")); err != nil {
		t.Fatal(err)
	}
	acceptEndpoint(t, listener).Close()
	quietEndpoint(t, listener)
}

func TestChildReloadSignal(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	s := &childSignals{project: project, ctx: ctx, cancel: cancel, reload: func() { calls++ }}
	if err := writeRuntimeSignal(project, "reload"); err != nil {
		t.Fatal(err)
	}
	s.check()
	s.check()
	if calls != 1 {
		t.Fatal("reload signal count", calls)
	}
	if _, err := os.Stat(runtimePath(project, "reload")); !os.IsNotExist(err) {
		t.Fatal("reload signal not consumed", err)
	}
}

func TestEngineReloadAssets(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("console/console.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"다시 확인", "/engine/reload", "엔진이 설정·main·인증을 다시 확인합니다"} {
		if !strings.Contains(string(data), text) {
			t.Fatal("missing reload UI", text)
		}
	}
}
