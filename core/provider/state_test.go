package provider_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/store"
)

func openStore(t *testing.T, home string) *store.Store {
	t.Helper()
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func accountHome(t *testing.T, oauth bool) string {
	t.Helper()
	home := t.TempDir()
	list := `[{"provider":"codex","model":"m","effort":"high"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"implementer":%s,"reviewer":%s}}`, list, list))
	for name, token := range map[string]string{"codex-auth": "A", "codex-auth-2": "B"} {
		auth := fmt.Sprintf(`{"provider":"codex","api_key":%q}`, token)
		if oauth {
			auth = fmt.Sprintf(`{"provider":"codex","access_token":%q,"refresh_token":"refresh","account_id":"test","expires_at":%q}`, token, time.Now().Add(time.Hour).Format(time.RFC3339))
		}
		put(t, home, "secrets/"+name+".json", auth)
	}
	return home
}

func fullWindow(r *http.Response) *http.Response {
	r.Header.Set("x-codex-primary-used-percent", "100")
	r.Header.Set("x-codex-primary-window-minutes", "60")
	r.Header.Set("x-codex-primary-reset-at", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	return r
}

func TestAccountRestart(t *testing.T) {
	for _, reason := range []string{"window", "recheck", "rejected", "exhausted", "unsupported"} {
		t.Run(reason, func(t *testing.T) {
			home := accountHome(t, reason == "window" || reason == "recheck")
			db := openStore(t, home)
			var calls []string
			first := true
			send := transport(func(req *http.Request) *http.Response {
				key := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
				calls = append(calls, req.Method+" "+key)
				if first && key == "A" {
					return blockedReply(reason, req)
				}
				return reply(200, completed)
			})
			run := func(account string, want ...string) {
				t.Helper()
				calls = nil
				roles, err := provider.Load(home, io.Discard, &http.Client{Transport: send}, db)
				if err != nil {
					t.Fatal(err)
				}
				res, err := roles.Implementer.Complete(t.Context(), codex.Request{})
				if err != nil || res.Account != account || !slices.Equal(calls, want) {
					t.Fatalf("account %q, calls %v, err %v", res.Account, calls, err)
				}
			}
			want := []string{"POST A", "POST B"}
			if reason == "recheck" {
				want = []string{"POST A", "GET A", "POST B"}
			}
			start := time.Now()
			run("codex-2", want...)
			first = false
			run("codex-2", "POST B")

			key := unblockAccount(t, db, home, reason, start)
			run("codex", "POST "+key)
		})
	}
}

func unblockAccount(t *testing.T, db *store.Store, home, reason string, start time.Time) string {
	t.Helper()
	q, s, ok := db.Load("codex", "codex")
	if !ok {
		t.Fatal("missing account state")
	}
	switch reason {
	case "rejected":
		if s.Rejected == "" || s.RejectedRevision == "" || s.RejectedStatus != 401 {
			t.Fatalf("missing rejection: %+v", s)
		}
		put(t, home, "secrets/codex-auth.json", `{"provider":"codex","api_key":"new-A"}`)
		return "new-A"
	case "exhausted":
		if s.ExhaustedUntil.Before(start.Add(time.Hour)) || s.ExhaustedUntil.After(time.Now().Add(time.Hour)) {
			t.Fatalf("credit expiry %v", s.ExhaustedUntil)
		}
		s.ExhaustedUntil = start
	case "unsupported":
		if !s.Unsupported["m"].After(start) {
			t.Fatalf("missing model expiry: %+v", s)
		}
		s.Unsupported["m"] = start
	default:
		if len(q.Windows) != 1 || q.Windows[0].UsedPercent != 100 {
			t.Fatalf("missing full window: %+v", q)
		}
		q.Windows[0].ResetsAt = start
	}
	if err := db.Save("codex", "codex", q, s); err != nil {
		t.Fatal(err)
	}
	return "A"
}

func blockedReply(reason string, req *http.Request) *http.Response {
	switch reason {
	case "window":
		return fullWindow(reply(429, `{"error":{"code":"usage_limit_reached"}}`))
	case "recheck":
		if req.Method == http.MethodGet {
			return reply(200, fmt.Sprintf(`{"rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":3600,"reset_at":%d}}}`, time.Now().Add(time.Hour).Unix()))
		}
		return reply(429, `{"error":{"code":"usage_limit_reached"}}`)
	case "rejected":
		return reply(401, "denied")
	case "exhausted":
		return reply(429, `{"error":{"code":"insufficient_quota"}}`)
	default:
		return reply(404, `{"error":{"code":"model_not_found"}}`)
	}
}

type failedStore struct{ provider.AccountState }

func (failedStore) Save(string, string, codex.Quota, provider.State) error {
	return errors.New("disk full")
}

func TestSaveFailure(t *testing.T) {
	home := accountHome(t, true)
	if _, err := provider.Load(home, nil, nil, nil); err == nil {
		t.Fatal("nil account store accepted")
	}
	send := transport(func(*http.Request) *http.Response { return fullWindow(reply(200, completed)) })
	var progress bytes.Buffer
	roles, err := provider.Load(home, &progress, &http.Client{Transport: send}, failedStore{openStore(t, home)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := roles.Implementer.Complete(t.Context(), codex.Request{})
	if err != nil || res.Status != "completed" || res.Account != "codex" {
		t.Fatalf("response %+v, err %v", res, err)
	}
	if msg := progress.String(); !strings.Contains(msg, "disk full") || strings.Count(msg, "\n") != 1 {
		t.Fatalf("progress %q", msg)
	}
}
