package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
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
	w := pushAPIRequest(h, "POST", "/settings/push/subscribe", host, pushSubscribeBody(t, endpoint), headers)
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret-endpoint") {
		t.Fatalf("subscribe %d %s", w.Code, w.Body.String())
	}
	var sub struct {
		Device string `json:"device"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sub); err != nil || sub.Device == "" {
		t.Fatalf("subscribe result %s %v", w.Body.String(), err)
	}
	w = pushAPIRequest(h, "GET", "/api/push?device="+sub.Device, host, "", headers)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "secret-endpoint") {
		t.Fatalf("status: %d %s", w.Code, w.Body.String())
	}
	w = pushAPIRequest(h, "POST", "/settings/push/test", host, `{"device":"`+sub.Device+`"}`, headers)
	if w.Code != 200 {
		t.Fatalf("test: %d %s", w.Code, w.Body.String())
	}
	w = pushAPIRequest(h, "GET", "/api/push?device="+sub.Device, "other.tail.ts.net", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"active":false`) {
		t.Fatalf("foreign host: %d %s", w.Code, w.Body.String())
	}
	w = pushAPIRequest(h, "POST", "/settings/push/unsubscribe", host, `{"device":"`+sub.Device+`"}`, headers)
	if w.Code != 200 {
		t.Fatalf("unsubscribe: %d %s", w.Code, w.Body.String())
	}
	t.Run("subscribe input", func(t *testing.T) { checkPushSubscribeInput(t, c.push, h, host) })
	checkPushAPIErrors(t, h, host, sub.Device)
	checkPushAPIFailures(t, c, h, host)
}

func pushSubscribeBody(t *testing.T, endpoint string) string {
	t.Helper()
	public, auth := pushTestKeys(t)
	body, err := json.Marshal(map[string]string{"endpoint": endpoint, "p256dh": public, "auth": auth})
	designOK(t, err)
	return string(body)
}

func checkPushSubscribeInput(t *testing.T, p *pushStore, h http.Handler, host string) {
	public, auth := pushTestKeys(t)
	fields := []string{`"endpoint":"https://fcm.googleapis.com/input"`, `"p256dh":"` + public + `"`, `"auth":"` + auth + `"`}
	valid := "{" + strings.Join(fields, ",") + "}"
	invalid := []string{"null", "[]", "{}", valid + " {}", valid + " trailing", valid[:len(valid)-1], valid[:len(valid)-1] + `,"extra":"x"}`}
	for i, name := range []string{"endpoint", "p256dh", "auth"} {
		missing := append([]string{}, fields[:i]...)
		missing = append(missing, fields[i+1:]...)
		invalid = append(invalid, "{"+strings.Join(missing, ",")+"}", valid[:len(valid)-1]+","+fields[i]+"}")
		for _, value := range []string{`""`, "null", "123"} {
			bad := append([]string{}, fields...)
			bad[i] = `"` + name + `":` + value
			invalid = append(invalid, "{"+strings.Join(bad, ",")+"}")
		}
		bad := append([]string{}, fields...)
		bad[i] = strings.Replace(fields[i], name, strings.ToUpper(name), 1)
		invalid = append(invalid, "{"+strings.Join(bad, ",")+"}")
	}
	path := filepath.Join(config.SecretsIn(p.home), "push.json")
	before, err := os.ReadFile(path)
	designOK(t, err)
	for _, body := range invalid {
		w := pushAPIRequest(h, "POST", "/settings/push/subscribe", host, body, nil)
		if w.Code != 400 {
			t.Fatalf("invalid subscribe input: %d %s", w.Code, w.Body)
		}
		checkPushAPIMessage(t, w, lang.Current(), "알림 입력이 올바르지 않습니다")
		after, err := os.ReadFile(path)
		designOK(t, err)
		if string(before) != string(after) {
			t.Fatal("rejected input changed configuration")
		}
	}
	// Reverse the order to exercise order independence through the HTTP entry point.
	body := "{" + fields[2] + "," + fields[1] + "," + fields[0] + "}"
	w := pushAPIRequest(h, "POST", "/settings/push/subscribe", host, body, nil)
	if w.Code != 200 {
		t.Fatalf("reordered subscribe: %d %s", w.Code, w.Body)
	}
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
			{"GET", "/api/push?device=" + device + "&device=" + device, host, "", nil, 400, "알림 조회 조건이 올바르지 않습니다"},
			{"GET", "/api/push?after=0", host, "", nil, 400, "알림 조회 조건이 올바르지 않습니다"},
			{"GET", "/settings/push/test", host, "", nil, 405, "POST 요청만 허용됩니다"},
			{"POST", "/api/push", host, `{}`, nil, 405, "GET 요청만 허용됩니다"},
			{"POST", "/settings/push/test", host, `{"device":"x"}`, map[string]string{"Content-Type": "text/plain"}, 400, "알림 입력이 올바르지 않습니다"},
			{"POST", "/settings/push/subscribe", host, pushSubscribeBody(t, "https://evil.test/secret"), nil, 400, "알림 전송 주소가 올바르지 않습니다"},
			{"POST", "/settings/push/test", host, `{"device":"x"}`, nil, 404, "이 기기의 알림 구독을 찾을 수 없습니다"},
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
