package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consolePushRoutes() []consoleRoute {
	read := func(w http.ResponseWriter, r *http.Request, _ consoleTarget, c *consoleControl) {
		if !pushRequestAllowed(r) {
			consolePushJSON(w, nil, errors.New("forbidden origin"), http.StatusForbidden)
			return
		}
		c.pushRead(w, r)
	}
	reply := func(w http.ResponseWriter, _ *http.Request, message string, code int) {
		consolePushJSON(w, nil, errors.New(message), code)
	}
	return []consoleRoute{
		{path: "/settings/notify", method: http.MethodGet, shell: true},
		{path: "/api/push", method: http.MethodGet, fetchSite: true, owned: true, errorReply: reply, serve: read},
		{path: "/api/notices", method: http.MethodGet, fetchSite: true, owned: true, errorReply: reply, serve: read},
	}
}

func consolePushWriteRoutes() []consoleRoute {
	serve := func(w http.ResponseWriter, r *http.Request, _ consoleTarget, c *consoleControl) {
		if !pushRequestAllowed(r) {
			consolePushJSON(w, nil, errors.New("forbidden origin"), http.StatusForbidden)
		} else if !(consoleRoute{fetchSite: true}).allowsSite(r) {
			consolePushJSON(w, nil, errors.New("forbidden fetch site"), http.StatusForbidden)
		} else {
			c.pushWrite(w, r)
		}
	}
	reply := func(w http.ResponseWriter, _ *http.Request, message string, code int) {
		consolePushJSON(w, nil, errors.New(message), code)
	}
	body := consoleRouteBody{media: "push", limit: 64 * 1024}
	return []consoleRoute{
		{path: "/settings/push/subscribe", method: http.MethodPost, fetchSite: true, owned: true, body: body, errorReply: reply, serve: serve},
		{path: "/settings/push/unsubscribe", method: http.MethodPost, fetchSite: true, owned: true, body: body, errorReply: reply, serve: serve},
		{path: "/settings/push/test", method: http.MethodPost, fetchSite: true, owned: true, body: body, errorReply: reply, serve: serve},
	}
}

func (c *consoleControl) pushStore() (*pushStore, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.push == nil {
		home, err := config.HomeDir()
		if err != nil {
			return nil, errors.New("push home unavailable")
		}
		c.push = newPushStore(home)
	}
	return c.push, nil
}

func (c *consoleControl) ownedRequest(w http.ResponseWriter, r *http.Request) bool {
	if !pushPath(r.URL.Path) {
		return false
	}
	if !pushRequestAllowed(r) {
		consolePushJSON(w, nil, errors.New("forbidden origin"), http.StatusForbidden)
	} else {
		c.write(w, r, consoleTarget{})
	}
	return true
}

func pushQuery(r *http.Request) (url.Values, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, errors.New("invalid push query")
	}
	for k, values := range q {
		if len(values) != 1 || k != "device" && (r.URL.Path != "/api/notices" || k != "after") {
			return nil, errors.New("invalid push query")
		}
	}
	return q, nil
}

func (c *consoleControl) pushRead(w http.ResponseWriter, r *http.Request) {
	if !consoleReadSite(r) {
		consolePushJSON(w, nil, errors.New("forbidden fetch site"), 403)
		return
	}
	q, err := pushQuery(r)
	if err != nil {
		consolePushJSON(w, nil, err, 400)
		return
	}
	origin := pushOrigin(r)
	if origin == "" {
		if r.URL.Path == "/api/push" {
			consolePushJSON(w, consoleRow{"supported": false, "active": false}, nil, 200)
		} else {
			consolePushJSON(w, nil, errors.New("push unavailable"), 409)
		}
		return
	}
	var after int64
	if r.URL.Path == "/api/notices" {
		text, ok := q["after"]
		if !ok || len(text[0]) == 0 || strings.Trim(text[0], "0123456789") != "" {
			consolePushJSON(w, nil, errors.New("invalid notice position"), 400)
			return
		}
		after, err = strconv.ParseInt(text[0], 10, 64)
		if err != nil || q.Get("device") == "" {
			consolePushJSON(w, nil, errors.New("invalid notice query"), 400)
			return
		}
	}
	store, err := c.pushStore()
	if err != nil {
		consolePushJSON(w, nil, err, 500)
		return
	}
	var value consoleRow
	var code int
	if r.URL.Path == "/api/push" {
		value, code, err = store.status(origin, q.Get("device"))
	} else {
		value, code, err = store.notices(origin, q.Get("device"), after)
	}
	consolePushJSON(w, value, err, code)
}

// Each action has exactly one string field; duplicate and case variants are not equivalent.
func pushInput(data []byte, field string) (string, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') || !d.More() {
		return "", errors.New("invalid push input")
	}
	key, err := d.Token()
	if err != nil || key != field {
		return "", errors.New("invalid push input")
	}
	var value *string
	if err := d.Decode(&value); err != nil || value == nil || *value == "" || d.More() {
		return "", errors.New("invalid push input")
	}
	if token, err = d.Token(); err != nil || token != json.Delim('}') {
		return "", errors.New("invalid push input")
	}
	if d.Decode(new(any)) != io.EOF {
		return "", errors.New("invalid push input")
	}
	return *value, nil
}

func (c *consoleControl) pushWrite(w http.ResponseWriter, r *http.Request) {
	if pushOrigin(r) == "" {
		consolePushJSON(w, nil, errors.New("push unavailable"), 409)
		return
	}
	if r.URL.RawQuery != "" {
		consolePushJSON(w, nil, errors.New("invalid push query"), 400)
		return
	}
	data, err := consoleBody(r, 64*1024)
	field := "device"
	if r.URL.Path == "/settings/push/subscribe" {
		field = "endpoint"
	}
	var input string
	if err == nil {
		input, err = pushInput(data, field)
	}
	if err != nil {
		consolePushJSON(w, nil, errors.New("invalid push input"), 400)
		return
	}
	store, err := c.pushStore()
	if err != nil {
		consolePushJSON(w, nil, err, 500)
		return
	}
	var value consoleRow
	var code int
	switch r.URL.Path {
	case "/settings/push/subscribe":
		c.noticeMu.Lock()
		value, code, err = store.subscribe(pushOrigin(r), input, func() error {
			return c.noticeBaseline(r.Context(), store)
		})
		c.noticeMu.Unlock()
	case "/settings/push/unsubscribe":
		value, code, err = store.unsubscribe(pushOrigin(r), input)
	case "/settings/push/test":
		value, code, err = store.test(r.Context(), pushOrigin(r), input)
		c.signals.committed(c.home, []string{"design_turns"})
	}
	consolePushJSON(w, value, err, code)
}

// journal과 내부 진단을 오역하지 않도록 알려진 플랫폼 오류만 번역한다.
func consolePushJSON(w http.ResponseWriter, value any, err error, code int) {
	if err != nil {
		messages := map[string]string{
			"push home unavailable":              "알림 홈을 사용할 수 없습니다",
			"forbidden host":                     "허용되지 않은 호스트입니다",
			"forbidden origin":                   "허용되지 않은 출처입니다",
			"forbidden fetch site":               "허용되지 않은 요청 사이트입니다",
			"GET only":                           "GET 요청만 허용됩니다",
			"POST only":                          "POST 요청만 허용됩니다",
			"invalid push query":                 "알림 조회 조건이 올바르지 않습니다",
			"push unavailable":                   "이 주소에서는 푸시 알림을 사용할 수 없습니다",
			"invalid notice position":            "알림 조회 위치가 올바르지 않습니다",
			"invalid notice query":               "알림 조회 조건이 올바르지 않습니다",
			"invalid push input":                 "알림 입력이 올바르지 않습니다",
			"push device not found":              "이 기기의 알림 구독을 찾을 수 없습니다",
			"push state read or write failed":    "알림 상태를 읽거나 저장하지 못했습니다",
			"invalid push origin":                "알림 출처가 올바르지 않습니다",
			"invalid push destination":           "알림 전송 주소가 올바르지 않습니다",
			"push sequence exhausted":            "알림 번호를 더 만들 수 없습니다",
			"push delivery failed":               "알림을 전송하지 못했습니다",
			"push subscription expired":          "알림 구독이 만료되었습니다",
			"push delivery canceled":             "알림 전송이 취소되었습니다",
			"push state read failed":             "알림 상태를 읽지 못했습니다",
			"invalid push state":                 "알림 상태가 올바르지 않습니다",
			"push state write failed":            "알림 상태를 저장하지 못했습니다",
			"push key creation failed":           "알림 키를 만들지 못했습니다",
			"empty notice key":                   "알림 사건 키가 비어 있습니다",
			"notice source registry unavailable": "알림 출처 목록을 읽지 못했습니다",
			"notice source unavailable":          "알림 출처를 읽지 못했습니다",
		}
		if id, ok := messages[err.Error()]; ok {
			err = errors.New(lang.Text(lang.Current(), id))
		}
	}
	consoleJSON(w, value, err, code)
}
