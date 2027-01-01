package theora

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type pushFailure struct {
	Host   string    `json:"host,omitempty"`
	Status int       `json:"status,omitzero"`
	Error  string    `json:"error,omitempty"`
	At     time.Time `json:"at"`
}

func (a *consoleAPI) pushKey(*http.Request) (any, error) {
	key, err := loadVAPID(a.profile)
	if err != nil {
		return nil, &apiError{500, lang.Errorf("VAPID 키 열기 실패: %v", err)}
	}
	return map[string]string{"public_key": key.public}, nil
}

func subscriptionEndpoint(r *http.Request) (string, error) {
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if d.Decode(&body) != nil || !errors.Is(d.Decode(new(any)), io.EOF) {
		return "", &apiError{400, lang.Errorf("구독 JSON을 읽을 수 없음")}
	}
	u, err := url.Parse(body.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", &apiError{400, lang.Errorf("endpoint에는 HTTPS 절대 URL을 지정하세요")}
	}
	return body.Endpoint, nil
}

func (a *consoleAPI) subscribePush(r *http.Request) (any, error) {
	endpoint, err := subscriptionEndpoint(r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, a.db.SubscribePush(endpoint, consoleOrigin(r))
}

func (a *consoleAPI) unsubscribePush(r *http.Request) (any, error) {
	endpoint, err := subscriptionEndpoint(r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, a.db.UnsubscribePush(endpoint, "")
}

// push wakes the phones. The message carries no words: each phone reads what the notices say.
func (a *consoleAPI) push(n Notice) {
	n.At = time.Now().UTC()
	a.mu.Lock()
	delete(a.notices, testNoticeID)
	a.notices[n.ID] = n
	a.mu.Unlock()
	subs, err := a.db.PushSubscriptions()
	if err != nil {
		a.pushFailed("", 0, lang.Errorf("구독 조회 실패: %w", err))
		return
	}
	if len(subs) == 0 {
		return
	}
	key, err := loadVAPID(a.profile)
	if err != nil {
		a.pushFailed("", 0, lang.Errorf("VAPID 키 열기 실패: %w", err))
		return
	}
	for _, sub := range subs {
		a.wg.Go(func() { a.sendPush(a.ctx, key, sub) })
	}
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
	client := http.Client{Transport: a.transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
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
