package codex

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestXAIDeviceLoginFlow(t *testing.T) {
	calls := 0
	jwt := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"xai-account"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.Header.Get("Accept") != "application/json" {
			t.Error("wrong device request")
		}
		r.ParseForm()
		if r.Form.Get("client_id") != xaiClientID {
			t.Error("wrong client id")
		}
		if r.URL.Path == "/device" {
			if r.Form.Get("scope") != "openid profile email offline_access grok-cli:access api:access" {
				t.Error("wrong scope")
			}
			fmt.Fprint(w, `{"device_code":"device-secret","user_code":"ABCD-EFGH","verification_uri_complete":"https://example.invalid/device?user_code=ABCD-EFGH","expires_in":1800,"interval":1}`)
			return
		}
		if r.Form.Get("device_code") != "device-secret" || r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" {
			t.Error("wrong token form")
		}
		calls++
		switch calls {
		case 1, 2:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"authorization_pending"}`)
		case 3:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"slow_down"}`)
		default:
			fmt.Fprintf(w, `{"access_token":"access-secret","refresh_token":"refresh-secret","id_token":%q,"expires_in":21600}`, jwt)
		}
	}))
	defer server.Close()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	start := now
	var waits []time.Duration
	shown := false
	opts := DeviceOptions{Path: filepath.Join(t.TempDir(), "auth.json"), DeviceURL: server.URL + "/device", TokenURL: server.URL + "/token",
		Now: func() time.Time { return now }, Wait: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			now = now.Add(d)
			return ctx.Err()
		},
		Show: func(url, code string) error {
			shown = true
			if url != "https://example.invalid/device?user_code=ABCD-EFGH" || code != "ABCD-EFGH" {
				t.Error("wrong display")
			}
			return nil
		}}
	auth, err := LoginDevice(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !shown || calls != 4 || !reflect.DeepEqual(waits, []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second, 10 * time.Second}) {
		t.Fatal("poll schedule", calls, waits)
	}
	saved, err := LoadAuth(opts.Path)
	if err != nil || auth.AccountID != "xai-account" || saved.AccountID != auth.AccountID || saved.IDToken != jwt || saved.Provider != "xai" || !saved.ExpiresAt.Equal(start.Add(21625*time.Second)) {
		t.Fatal("saved credentials", err)
	}
	if _, err := LoginDevice(context.Background(), opts); !errors.Is(err, ErrAlreadyLoggedIn) {
		t.Fatal(err)
	}
}

func TestXAIDeviceLoginDeniedAndExpired(t *testing.T) {
	for _, mode := range []string{"access_denied", "expired_token", "timeout", "cancel", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/device" {
					fmt.Fprint(w, `{"device_code":"secret-device","user_code":"USER","verification_uri_complete":"https://example.invalid","interval":5}`)
					return
				}
				w.WriteHeader(400)
				fmt.Fprintf(w, `{"error":%q,"error_description":"secret-access secret-refresh"}`, mode)
			}))
			defer srv.Close()
			now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
			path := filepath.Join(t.TempDir(), "auth.json")
			opts := DeviceOptions{Path: path, DeviceURL: srv.URL + "/device", TokenURL: srv.URL + "/token", Show: func(string, string) error { return nil }, Now: func() time.Time { return now },
				Wait: func(ctx context.Context, d time.Duration) error {
					if mode == "cancel" {
						return context.Canceled
					}
					if mode == "timeout" {
						now = now.Add(10 * time.Minute)
					} else {
						now = now.Add(d)
					}
					return nil
				}}
			_, err := LoginDevice(context.Background(), opts)
			want := map[string]error{"access_denied": ErrDeviceDenied, "expired_token": ErrDeviceExpired, "timeout": ErrLoginTimeout, "cancel": context.Canceled}[mode]
			if err == nil || (want != nil && !errors.Is(err, want)) {
				t.Fatal("wrong error", err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("leaked token")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed login wrote auth")
			}
		})
	}
}
