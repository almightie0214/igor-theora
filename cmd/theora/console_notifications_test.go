package main_test

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 66: when the login callback port is busy, the CLI explains how to continue in the selected language.
func TestConsoleLoginLanguage(t *testing.T) {
	home, profile := testdir.Home(t)
	testdir.Write(t, filepath.Join(home, "config", "language.json"), `{"language":"en"}`)
	port, err := net.Listen("tcp4", "127.0.0.1:1455")
	if err != nil {
		t.Fatalf("reserve the login callback port: %v", err)
	}
	t.Cleanup(func() {
		if err := port.Close(); err != nil {
			t.Error(err)
		}
	})
	out, err := childCLI(t, home, profile, "", "login", "codex").CombinedOutput()
	text := strings.ToLower(string(out))
	if err == nil || !strings.Contains(text, "stop") || !strings.Contains(text, "process") || !strings.Contains(text, "1455") {
		t.Fatalf("login guidance: %s (%v)", out, err)
	}
}

// Behavior 67: only subscribed devices receive Task notifications, and a corrupt signing key is reported and preserved.
func TestConsolePushSubscription(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	var tabletRetired atomic.Bool
	devices := map[string]chan struct{}{"/tablet": make(chan struct{}, 1), "/phone": make(chan struct{}, 1)}
	device := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		receiver, ok := devices[r.URL.Path]
		if !ok {
			t.Errorf("unexpected push destination %s", r.URL.Path)
			return
		}
		if r.URL.Path == "/tablet" && tabletRetired.Load() {
			t.Error("the unsubscribed tablet received a Task notification")
		}
		select {
		case receiver <- struct{}{}:
		default:
		}
	}))
	t.Cleanup(device.Close)
	c := startConsole(t, j.home, j.profile, device.URL)
	subscription := func(action, path string) {
		c.call("POST", "/api/push/"+action, map[string]string{"endpoint": "https://push.example.test" + path}, 200)
	}
	expect := func(path string) {
		t.Helper()
		select {
		case <-devices[path]:
		case <-time.After(15 * time.Second):
			t.Fatalf("no notification for %s", path)
		}
	}
	subscription("subscribe", "/tablet")
	j.finish()
	expect("/tablet")
	subscription("unsubscribe", "/tablet")
	tabletRetired.Store(true)
	subscription("subscribe", "/phone")
	consoleAddJob(t, j.home, j.profile, chatRepo(t)).finish()
	expect("/phone")

	path := filepath.Join(j.profile, ".theora", "secrets", "console-vapid.json")
	const damaged = "damaged signing key"
	testdir.Write(t, path, damaged)
	if body := c.call("GET", "/api/push/key", nil, 500); !bytes.Contains(body, []byte("VAPID")) {
		t.Fatalf("missing key failure: %s", body)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != damaged {
		t.Fatalf("damaged key was replaced or lost: %v", err)
	}
}

// Behavior 78: console health gives the cause of a notification failure.
func TestConsoleNotificationHealth(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	cause := consoleBlockNotification(t, home, profile)
	c := startConsole(t, home, profile, "")
	var health struct {
		OK    bool
		Error string `json:"notification_error"`
	}
	c.get("/api/health", &health)
	if health.OK || !strings.Contains(health.Error, cause) {
		t.Fatalf("notification health: %+v, wanted %q", health, cause)
	}
}
