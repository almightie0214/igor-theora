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
	"github.com/almightie0214/igor-theora/core/store"
)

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

func (c *consoleControl) ownedRequest(w http.ResponseWriter, r *http.Request, s *store.Store) bool {
	if r.Method == http.MethodGet && (r.URL.Path == "/api/settings" || r.URL.Path == "/api/settings/models") {
		c.settings(w, r, s)
		return true
	}
	if !pushPath(r.URL.Path) {
		return false
	}
	if !pushRequestAllowed(r) {
		consoleJSON(w, nil, errors.New("forbidden origin"), http.StatusForbidden)
	} else if r.Method == http.MethodGet {
		c.pushRead(w, r)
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
		consoleJSON(w, nil, errors.New("forbidden fetch site"), 403)
		return
	}
	q, err := pushQuery(r)
	if err != nil {
		consoleJSON(w, nil, err, 400)
		return
	}
	origin := pushOrigin(r)
	if origin == "" {
		if r.URL.Path == "/api/push" {
			consoleJSON(w, consoleRow{"supported": false, "active": false}, nil, 200)
		} else {
			consoleJSON(w, nil, errors.New("push unavailable"), 409)
		}
		return
	}
	var after int64
	if r.URL.Path == "/api/notices" {
		text, ok := q["after"]
		if !ok || len(text[0]) == 0 || strings.Trim(text[0], "0123456789") != "" {
			consoleJSON(w, nil, errors.New("invalid notice position"), 400)
			return
		}
		after, err = strconv.ParseInt(text[0], 10, 64)
		if err != nil || q.Get("device") == "" {
			consoleJSON(w, nil, errors.New("invalid notice query"), 400)
			return
		}
	}
	store, err := c.pushStore()
	if err != nil {
		consoleJSON(w, nil, err, 500)
		return
	}
	var value consoleRow
	var code int
	if r.URL.Path == "/api/push" {
		value, code, err = store.status(origin, q.Get("device"))
	} else {
		value, code, err = store.notices(origin, q.Get("device"), after)
	}
	consoleJSON(w, value, err, code)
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
		consoleJSON(w, nil, errors.New("push unavailable"), 409)
		return
	}
	if r.URL.RawQuery != "" {
		consoleJSON(w, nil, errors.New("invalid push query"), 400)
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
		consoleJSON(w, nil, errors.New("invalid push input"), 400)
		return
	}
	store, err := c.pushStore()
	if err != nil {
		consoleJSON(w, nil, err, 500)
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
	consoleJSON(w, value, err, code)
}
