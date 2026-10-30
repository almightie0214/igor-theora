package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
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
	checkPushAPIFailures(t, c, h, host)
	checkPushAPIBaseline(t, c, h, host)
	t.Run("Jev warning before subscription", checkPushAPIJev)
}

func checkPushAPIErrors(t *testing.T, h http.Handler, host, device string) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range lang.Languages() {
		if err := lang.Save(home, language.Code); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			method, path, host, body string
			headers                  map[string]string
			want                     int
			id                       string
		}{
			{"GET", "/api/push", "localhost:1234", "", nil, 200, ""},
			{"GET", "/api/notices?device=x&after=0", "localhost:1234", "", nil, 409, "이 주소에서는 푸시 알림을 사용할 수 없습니다"},
			{"POST", "/settings/push/subscribe", "localhost:1234", `{"endpoint":"x"}`, nil, 409, "이 주소에서는 푸시 알림을 사용할 수 없습니다"},
			{"POST", "/settings/push/subscribe", "evil.test", `{}`, nil, 403, "허용되지 않은 호스트입니다"},
			{"GET", "/api/push", host, "", map[string]string{"Origin": "http://localhost:1234"}, 403, "허용되지 않은 출처입니다"},
			{"POST", "/settings/push/test", host, `{"device":"x"}`, map[string]string{"Origin": "https://evil.test"}, 403, "허용되지 않은 출처입니다"},
			{"GET", "/api/push", host, "", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403, "허용되지 않은 요청 사이트입니다"},
			{"POST", "/settings/push/test", host, `{"device":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403, "허용되지 않은 요청 사이트입니다"},
			{"GET", "/api/push", host, "", map[string]string{"Tailscale-Funnel-Request": "1"}, 403, "허용되지 않은 호스트입니다"},
			{"POST", "/settings/push/subscribe", host, `{"endpoint":"a","endpoint":"b"}`, nil, 400, "알림 입력이 올바르지 않습니다"},
			{"POST", "/settings/push/test", host, `{"device":null}`, nil, 400, "알림 입력이 올바르지 않습니다"},
			{"POST", "/settings/push/test", host, `{"device":"x","target":"x"}`, nil, 400, "알림 입력이 올바르지 않습니다"},
			{"POST", "/settings/push/test?project=x", host, `{"device":"x"}`, nil, 400, "알림 조회 조건이 올바르지 않습니다"},
			{"GET", "/api/notices?device=" + device + "&after=-1", host, "", nil, 400, "알림 조회 위치가 올바르지 않습니다"},
			{"GET", "/api/notices?device=" + device + "&after=1&after=2", host, "", nil, 400, "알림 조회 조건이 올바르지 않습니다"},
			{"GET", "/api/notices?device=" + device + "&after=0;bad", host, "", nil, 400, "알림 조회 조건이 올바르지 않습니다"},
			{"GET", "/api/notices?device=" + device + "&after=0&other=1", host, "", nil, 400, "알림 조회 조건이 올바르지 않습니다"},
			{"GET", "/settings/push/test", host, "", nil, 405, "POST 요청만 허용됩니다"},
			{"POST", "/api/push", host, `{}`, nil, 405, "GET 요청만 허용됩니다"},
			{"POST", "/settings/push/test", host, `{"device":"x"}`, map[string]string{"Content-Type": "text/plain"}, 400, "알림 입력이 올바르지 않습니다"},
			{"POST", "/settings/push/subscribe", host, `{"endpoint":"https://evil.test/secret"}`, nil, 400, "알림 전송 주소가 올바르지 않습니다"},
			{"GET", "/api/notices?device=x&after=0", host, "", nil, 404, "이 기기의 알림 구독을 찾을 수 없습니다"},
			{"POST", "/settings/push/test", host, `{"device":"x"}`, nil, 404, "이 기기의 알림 구독을 찾을 수 없습니다"},
			{"GET", "/api/notices?after=0", host, "", nil, 400, "알림 조회 조건이 올바르지 않습니다"},
		} {
			w := pushAPIRequest(h, tc.method, tc.path, tc.host, tc.body, tc.headers)
			if w.Code != tc.want {
				t.Fatalf("%s %s host %s: got %d want %d: %s", tc.method, tc.path, tc.host, w.Code, tc.want, w.Body.String())
			}
			if tc.id != "" {
				checkPushAPIMessage(t, w, language.Code, tc.id)
			}
		}
	}
}

func checkPushAPIMessage(t *testing.T, w *httptest.ResponseRecorder, language, id string) {
	want := lang.Text(language, id)
	if language != "ko" && want == id {
		t.Fatal("missing push error translation", language, id)
	}
	var body consoleRow
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["error"] != want {
		t.Fatalf("%s: %d %s want %q: %v", language, w.Code, w.Body, want, err)
	}
}

func checkPushAPIFailures(t *testing.T, c *consoleControl, h http.Handler, host string) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	origin := "https://" + strings.ToLower(host)
	for _, language := range lang.Languages() {
		if err := lang.Save(home, language.Code); err != nil {
			t.Fatal(err)
		}
		c.push = newPushStore(t.TempDir())
		_, device := addPushDevice(t, c.push, origin, "failure")
		c.push.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("secret transport error")
		})
		w := pushAPIRequest(h, "POST", "/settings/push/test", host, `{"device":"`+device+`"}`, nil)
		if w.Code != 502 {
			t.Fatal(w.Code, w.Body)
		}
		checkPushAPIMessage(t, w, language.Code, "알림을 전송하지 못했습니다")
		c.push.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 410, Body: io.NopCloser(strings.NewReader("secret service response"))}, nil
		})
		w = pushAPIRequest(h, "POST", "/settings/push/test", host, `{"device":"`+device+`"}`, nil)
		if w.Code != 410 {
			t.Fatal(w.Code, w.Body)
		}
		checkPushAPIMessage(t, w, language.Code, "알림 구독이 만료되었습니다")
		writeTestFile(t, c.push.home+"/data/push.json", "broken")
		w = pushAPIRequest(h, "GET", "/api/push", host, "", nil)
		if w.Code != 500 {
			t.Fatal(w.Code, w.Body)
		}
		checkPushAPIMessage(t, w, language.Code, "알림 상태가 올바르지 않습니다")
	}
}

func checkPushAPIBaseline(t *testing.T, c *consoleControl, h http.Handler, host string) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	path, err := projectRegistryFile()
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range lang.Languages() {
		if err := lang.Save(home, language.Code); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ registry, id string }{
			{"broken", "알림 출처 목록을 읽지 못했습니다"},
			{string(mustJSON(t, []projectEntry{{Name: "missing-db", Path: t.TempDir()}})), "알림 출처를 읽지 못했습니다"},
		} {
			writeTestFile(t, path, tc.registry)
			c.push = newPushStore(t.TempDir())
			w := pushAPIRequest(h, "POST", "/settings/push/subscribe", host, `{"endpoint":"https://fcm.googleapis.com/baseline"}`, nil)
			if w.Code != 500 {
				t.Fatal(w.Code, w.Body)
			}
			checkPushAPIMessage(t, w, language.Code, tc.id)
			config, _, err := c.push.config()
			if err != nil || len(config.Devices) != 0 {
				t.Fatal("baseline failure registered a device", config.Devices, err)
			}
		}
	}
}
