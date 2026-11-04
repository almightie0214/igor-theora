package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPushDevices(t *testing.T) {
	home := t.TempDir()
	p := newPushStore(home)
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})
	origin := "https://one.ts.net"
	_, aid := addPushDevice(t, p, origin, "a")
	_, bid := addPushDevice(t, p, origin, "b")
	var code int
	var err error
	if aid == bid {
		t.Fatal("different devices share an id")
	}
	if _, code, err = p.test(context.Background(), origin, aid); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	if again, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a"); err != nil || code != 200 || again["device"] != aid {
		t.Fatal(again, code, err)
	}
	checkPushDeviceReopen(t, home, origin, aid, bid)
	checkPushDeviceFailures(t, home, origin)
	t.Run("unsubscribe joins", func(t *testing.T) { checkPushDeviceJoin(t, origin) })
	t.Run("expired send cannot remove a new subscription", func(t *testing.T) { checkPushExpiredOverlap(t, origin) })
}

func addPushDevice(t *testing.T, p *pushStore, origin, name string) (consoleRow, string) {
	row, code, err := p.subscribe(origin, "https://fcm.googleapis.com/"+name)
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	return row, row["device"].(string)
}

func checkPushDeviceReopen(t *testing.T, home, origin, aid, bid string) {
	p := newPushStore(home)
	if _, code, _ := p.unsubscribe("https://two.ts.net", bid); code != 404 {
		t.Fatal(code)
	}
	if _, code, err := p.unsubscribe(origin, aid); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	if _, code, err := p.unsubscribe(origin, aid); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	again, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a")
	if err != nil || code != 200 || again["device"] != aid {
		t.Fatal(again, code, err)
	}
	state, code, err := p.status(origin, bid)
	if err != nil || code != 200 || state["active"] != true {
		t.Fatal(state, code, err)
	}
}

func checkPushDeviceFailures(t *testing.T, home, origin string) {
	p := newPushStore(home)
	t.Run("corrupt", func(t *testing.T) {
		if _, err := p.recordNotices([]pushNotice{{Key: "seed"}}); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(home, "data", "push.json")
		bad := []byte("broken")
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if _, code, _ := p.status(origin, "corrupt"); code != 500 {
			t.Fatal(code)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != string(bad) {
			t.Fatal(string(got), err)
		}
	})
	t.Run("write failure", func(t *testing.T) {
		home := t.TempDir()
		p := newPushStore(home)
		p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusGone, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
		})
		row, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a")
		if err != nil || code != 200 {
			t.Fatal(code, err)
		}
		path := filepath.Join(home, "config", "push.json")
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		p.write = func(string, any) error { return errors.New("write failed") }
		if _, code, _ = p.unsubscribe(origin, row["device"].(string)); code != 500 {
			t.Fatal(code)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(before) != string(after) {
			t.Fatal(err)
		}
		blocked := filepath.Join(home, "secret-blocked")
		if err := os.WriteFile(blocked, []byte("block"), 0600); err != nil {
			t.Fatal(err)
		}
		p.write = func(_ string, value any) error { return pushWrite(filepath.Join(blocked, "push.json"), value) }
		if _, code, err = p.unsubscribe(origin, row["device"].(string)); code != 500 || err == nil || strings.Contains(err.Error(), "secret-blocked") {
			t.Fatalf("write failure leaked path: %d %v", code, err)
		}
		after, err = os.ReadFile(path)
		if err != nil || string(before) != string(after) {
			t.Fatalf("failed write changed config: %v", err)
		}
		if _, code, _ = p.test(context.Background(), origin, row["device"].(string)); code != 500 {
			t.Fatal(code)
		}
		after, err = os.ReadFile(path)
		designOK(t, err)
		if string(before) != string(after) {
			t.Fatal("failed expiration write changed config")
		}
	})
}
