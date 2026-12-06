package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

type pushFailure struct {
	Host   string    `json:"host,omitempty"`
	Status int       `json:"status,omitzero"`
	Error  string    `json:"error,omitempty"`
	At     time.Time `json:"at"`
}

func (a *consoleAPI) pushKey(*http.Request) (any, error) {
	key, err := loadVAPID()
	if err != nil {
		return nil, &apiError{500, fmt.Sprintf("VAPID 키 열기 실패: %v", err)}
	}
	return map[string]string{"public_key": key.public}, nil
}

func subscriptionEndpoint(r *http.Request) (string, error) {
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if d.Decode(&body) != nil || !errors.Is(d.Decode(new(any)), io.EOF) {
		return "", &apiError{400, "구독 JSON을 읽을 수 없음"}
	}
	u, err := url.Parse(body.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", &apiError{400, "endpoint에는 HTTPS 절대 URL을 지정하세요"}
	}
	return body.Endpoint, nil
}

func (a *consoleAPI) subscribePush(r *http.Request) (any, error) {
	endpoint, err := subscriptionEndpoint(r)
	if err != nil {
		return nil, err
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return nil, &apiError{400, "구독에 Origin 헤더가 필요함"}
	}
	return map[string]bool{"ok": true}, a.db.SubscribePush(endpoint, origin)
}

func (a *consoleAPI) unsubscribePush(r *http.Request) (any, error) {
	endpoint, err := subscriptionEndpoint(r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, a.db.UnsubscribePush(endpoint, "")
}

func (a *consoleAPI) dispatchPush(ctx context.Context, cursor int64, sends *sync.WaitGroup) int64 {
	id, send, err := a.db.PushDecisionsAfter(cursor)
	if err != nil {
		a.pushFailed("", 0, fmt.Errorf("결정 조회 실패: %w", err))
		return cursor
	}
	if !send {
		return id
	}
	subs, err := a.db.PushSubscriptions()
	if err != nil {
		a.pushFailed("", 0, fmt.Errorf("구독 조회 실패: %w", err))
		return id
	}
	if len(subs) == 0 {
		return id
	}
	sends.Go(func() {
		key, err := loadVAPID()
		if err != nil {
			a.pushFailed("", 0, fmt.Errorf("VAPID 키 열기 실패: %w", err))
			return
		}
		for _, sub := range subs {
			sends.Go(func() { a.sendPush(ctx, key, sub) })
		}
	})
	return id
}

func (a *consoleAPI) sendPush(ctx context.Context, key vapidKey, sub store.PushSubscription) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, nil)
	if err != nil {
		a.pushFailed("", 0, err)
		return
	}
	host := req.URL.Host
	auth, err := key.authorization(req.URL.Scheme+"://"+host, sub.Origin)
	if err != nil {
		a.pushFailed(host, 0, err)
		return
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	resp, err := a.client.Do(req)
	if err != nil {
		if op, ok := errors.AsType[*url.Error](err); ok {
			err = op.Err
		}
		a.pushFailed(host, 0, err)
		return
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		if err := a.db.UnsubscribePush(sub.Endpoint, sub.CreatedAt); err != nil {
			a.pushFailed(host, resp.StatusCode, err)
		}
	default:
		a.pushFailed(host, resp.StatusCode, nil)
	}
}

func (a *consoleAPI) pushFailed(host string, status int, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f := &pushFailure{Host: host, Status: status, At: time.Now().UTC()}
	if err != nil {
		f.Error = err.Error()
	}
	a.lastPushFailure = f
}
