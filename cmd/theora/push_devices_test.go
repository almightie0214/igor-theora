package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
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
	public, auth := pushTestKeys(t)
	if again, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a", public, auth); err != nil || code != 200 || again["device"] != aid {
		t.Fatal(again, code, err)
	}
	config, _, err := newPushStore(home).config()
	designOK(t, err)
	if len(config.Devices) != 2 || config.Devices[0].P256dh != public || config.Devices[0].Auth != auth {
		t.Fatal("re-subscription did not persist replacement keys")
	}
	checkPushDeviceReopen(t, home, origin, aid, bid)
	checkPushDeviceFailures(t, home, origin)
	t.Run("subscription keys", checkPushDeviceKeys)
	t.Run("unsubscribe joins", func(t *testing.T) { checkPushDeviceJoin(t, origin) })
	t.Run("expired send cannot remove a new subscription", func(t *testing.T) { checkPushExpiredOverlap(t, origin) })
}

func pushTestKeys(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	designOK(t, err)
	auth := make([]byte, 16)
	_, err = rand.Read(auth)
	designOK(t, err)
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(auth)
}

func addPushDevice(t *testing.T, p *pushStore, origin, name string) (consoleRow, string) {
	t.Helper()
	public, auth := pushTestKeys(t)
	row, code, err := p.subscribe(origin, "https://fcm.googleapis.com/"+name, public, auth)
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	return row, row["device"].(string)
}

func checkPushDeviceKeys(t *testing.T) {
	public, auth := pushTestKeys(t)
	offCurve := make([]byte, 65)
	offCurve[0] = 4
	for _, tc := range []struct{ name, public, auth string }{
		{"missing keys", "", ""},
		{"public length", base64.RawURLEncoding.EncodeToString([]byte{4}), auth},
		{"off curve", base64.RawURLEncoding.EncodeToString(offCurve), auth},
		{"auth length", public, base64.RawURLEncoding.EncodeToString(make([]byte, 15))},
		{"padded public", public + "=", auth},
		{"padded auth", public, auth + "=="},
		{"public newline", public[:5] + "\n" + public[5:], auth},
		{"auth newline", public, auth[:5] + "\r\n" + auth[5:]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPushStore(t.TempDir())
			addPushDevice(t, p, "https://one.ts.net", "a")
			path := filepath.Join(p.home, "config", "push.json")
			before, err := os.ReadFile(path)
			designOK(t, err)
			_, code, err := p.subscribe("https://one.ts.net", "https://fcm.googleapis.com/a", tc.public, tc.auth)
			if code != 400 || err == nil || err.Error() != "invalid push input" {
				t.Fatalf("invalid subscription keys: %d %v", code, err)
			}
			after, err := os.ReadFile(path)
			designOK(t, err)
			if string(before) != string(after) {
				t.Fatal("rejected subscription changed config")
			}
			c, _, err := p.config()
			designOK(t, err)
			c.Devices[0].P256dh, c.Devices[0].Auth = tc.public, tc.auth
			designOK(t, p.saveConfig(c))
			_, _, err = newPushStore(p.home).config()
			if err == nil || err.Error() != "invalid push state" {
				t.Fatalf("invalid persisted keys: %v", err)
			}
		})
	}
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
	again, _ := addPushDevice(t, p, origin, "a")
	if again["device"] != aid {
		t.Fatal(again)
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
		row, _ := addPushDevice(t, p, origin, "a")
		var code int
		var err error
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
