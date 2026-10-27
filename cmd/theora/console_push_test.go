package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func pushAPIRequest(h http.Handler, method, path, host, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	r.Host = host
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		r.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestConsolePushAPI(t *testing.T) {
	projectHome(t)
	project, _ := projectStore(t)
	c := newConsoleControl(context.Background(), project, "", newConsoleSignals(context.Background()))
	c.push = newPushStore(t.TempDir())
	c.push.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		parts := strings.Split(strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t="), ", k=")[0], ".")
		if len(parts) != 3 {
			t.Fatal("missing VAPID token")
		}
		checkPushClaims(t, parts[1], "https://machine.tail.ts.net", c.now())
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	h := uiHandlerControl(nil, c.home, "127.0.0.1:1234", "", c.signals, c)
	host := "Machine.Tail.ts.net"
	origin := "https://machine.tail.ts.net"
	headers := map[string]string{"Origin": origin, "X-Forwarded-Proto": "http", "X-Forwarded-Host": "evil.test"}
	endpoint := "https://fcm.googleapis.com/send/secret-endpoint"
	w := pushAPIRequest(h, "POST", "/settings/push/subscribe", host, `{"endpoint":"`+endpoint+`"}`, headers)
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret-endpoint") {
		t.Fatalf("subscribe %d %s", w.Code, w.Body.String())
	}
	var sub struct {
		Device string `json:"device"`
		After  int64  `json:"after"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sub); err != nil || sub.Device == "" {
		t.Fatalf("subscribe result %s %v", w.Body.String(), err)
	}
	for _, path := range []string{"/api/push?device=" + sub.Device, "/api/notices?device=" + sub.Device + "&after=0"} {
		w = pushAPIRequest(h, "GET", path, host, "", headers)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "secret-endpoint") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	w = pushAPIRequest(h, "POST", "/settings/push/test", host, `{"device":"`+sub.Device+`"}`, headers)
	if w.Code != 200 {
		t.Fatalf("test: %d %s", w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		path, host string
		want       int
	}{
		{"/api/notices?device=" + sub.Device + "&after=999", host, 400},
		{"/api/notices?device=" + sub.Device + "&after=0", "other.tail.ts.net", 404},
	} {
		w = pushAPIRequest(h, "GET", tc.path, tc.host, "", nil)
		if w.Code != tc.want {
			t.Fatalf("%s %s: %d %s", tc.host, tc.path, w.Code, w.Body.String())
		}
	}
	w = pushAPIRequest(h, "POST", "/settings/push/unsubscribe", host, `{"device":"`+sub.Device+`"}`, headers)
	if w.Code != 200 {
		t.Fatalf("unsubscribe: %d %s", w.Code, w.Body.String())
	}
	checkPushAPIErrors(t, h, host, sub.Device)
}

func checkPushAPIErrors(t *testing.T, h http.Handler, host, device string) {
	for _, tc := range []struct {
		method, path, host, body string
		headers                  map[string]string
		want                     int
	}{
		{"GET", "/api/push", "localhost:1234", "", nil, 200},
		{"GET", "/api/notices?device=x&after=0", "localhost:1234", "", nil, 409},
		{"POST", "/settings/push/subscribe", "localhost:1234", `{"endpoint":"x"}`, nil, 409},
		{"POST", "/settings/push/subscribe", "evil.test", `{}`, nil, 403},
		{"GET", "/api/push", host, "", map[string]string{"Origin": "http://localhost:1234"}, 403},
		{"POST", "/settings/push/test", host, `{"device":"x"}`, map[string]string{"Origin": "https://evil.test"}, 403},
		{"GET", "/api/push", host, "", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"POST", "/settings/push/test", host, `{"device":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"GET", "/api/push", host, "", map[string]string{"Tailscale-Funnel-Request": "1"}, 403},
		{"POST", "/settings/push/subscribe", host, `{"endpoint":"a","endpoint":"b"}`, nil, 400},
		{"POST", "/settings/push/test", host, `{"device":null}`, nil, 400},
		{"POST", "/settings/push/test", host, `{"device":"x","target":"x"}`, nil, 400},
		{"POST", "/settings/push/test?project=x", host, `{"device":"x"}`, nil, 400},
		{"GET", "/api/notices?device=" + device + "&after=-1", host, "", nil, 400},
		{"GET", "/api/notices?device=" + device + "&after=1&after=2", host, "", nil, 400},
		{"GET", "/api/notices?device=" + device + "&after=0;bad", host, "", nil, 400},
		{"GET", "/api/notices?device=" + device + "&after=0&other=1", host, "", nil, 400},
	} {
		w := pushAPIRequest(h, tc.method, tc.path, tc.host, tc.body, tc.headers)
		if w.Code != tc.want {
			t.Errorf("%s %s host %s: got %d want %d: %s", tc.method, tc.path, tc.host, w.Code, tc.want, w.Body.String())
		}
	}
}
