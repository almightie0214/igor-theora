package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/theora"
)

// A phone sees what the app on the PC knows of an update, and what the person presses there reaches the app.
func TestPhoneUpdate(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	c := startConsole(t, home, profile, "")
	phone := c.events(t.Context(), "")
	shows := func(screen consoleEvents, want string) {
		t.Helper()
		for {
			if e := screen.next(t, "update "+want); e.Kind == "update" {
				if e.Data != want {
					t.Fatalf("the screen shows %s, not %s", e.Data, want)
				}
				return
			}
		}
	}
	ask := func(what string, want int) string {
		t.Helper()
		return string(c.call("POST", "/api/update", map[string]string{"ask": what}, want))
	}
	shows(phone, "null")
	if said := ask("load", 409); !strings.Contains(said, "연결되어 있지 않아") {
		t.Fatal(said)
	}

	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	app := json.NewDecoder(c.desktopClient(ctx, "GET", "events", nil).Body)
	const newer, loading = `{"own":"0.8.0","latest":"0.9.0","newer":true,"percent":0}`, `{"own":"0.8.0","latest":"0.9.0","newer":true,"step":"load","percent":40}`
	tell := func(state string) { c.desktopClient(t.Context(), "POST", "update", bytes.NewReader([]byte(state))) }
	tell(newer)
	shows(phone, newer)
	ask("shutdown", 400)
	ask("load", 200)
	for {
		var e theora.DesktopEvent
		if err := app.Decode(&e); err != nil {
			t.Fatal(err)
		}
		if e.Update != "" {
			if e.Update != "load" {
				t.Fatalf("the app was asked for %q", e.Update)
			}
			break
		}
	}
	tell(loading)
	shows(phone, loading)
	shows(c.events(t.Context(), ""), loading) // a phone that comes back later

	// Only the app tells of an update: a login of a screen is not enough.
	c.call("POST", "/api/desktop/update", map[string]string{"own": "9.9.9"}, 403)
	leave()
	shows(phone, "null")
	ask("start", 409)
}
