package provider_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type accountState struct {
	quota codex.Quota
	state provider.State
}

type memoryStore struct {
	accounts map[[2]string]accountState
	models   map[string]map[string]codex.Model
}

func newStore() *memoryStore {
	return &memoryStore{accounts: make(map[[2]string]accountState), models: make(map[string]map[string]codex.Model)}
}

func (m *memoryStore) Load(p, a string) (codex.Quota, provider.State, bool) {
	entry, ok := m.accounts[[2]string{p, a}]
	entry.quota.Windows = slices.Clone(entry.quota.Windows)
	return entry.quota, entry.state, ok
}
func (m *memoryStore) Save(p, a string, q codex.Quota, s provider.State) error {
	q.Windows = slices.Clone(q.Windows)
	m.accounts[[2]string{p, a}] = accountState{q, s}
	return nil
}
func (m *memoryStore) LoadModels(_ context.Context, p string) (map[string]codex.Model, error) {
	return maps.Clone(m.models[p]), nil
}
func (m *memoryStore) SaveModels(_ context.Context, p string, values map[string]codex.Model, _ time.Time) error {
	if m.models[p] == nil {
		m.models[p] = make(map[string]codex.Model)
	}
	maps.Copy(m.models[p], values)
	return nil
}

func accountHome(t *testing.T, oauth bool) string {
	t.Helper()
	home := testdir.Home(t)
	list := `[{"provider":"codex","model":"m","effort":"high"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, list))
	for name, token := range map[string]string{"codex-auth": "A", "codex-auth-2": "B"} {
		auth := fmt.Sprintf(`{"provider":"codex","api_key":%q}`, token)
		if oauth {
			auth = fmt.Sprintf(`{"provider":"codex","access_token":%q,"refresh_token":"refresh","account_id":"test","expires_at":%q}`, token, time.Now().Add(time.Hour).Format(time.RFC3339))
		}
		put(t, profileHome(), "secrets/"+name+".json", auth)
	}
	return home
}

func fullWindow(r *http.Response) *http.Response {
	r.Header.Set("x-codex-primary-used-percent", "100")
	r.Header.Set("x-codex-primary-window-minutes", "60")
	r.Header.Set("x-codex-primary-reset-at", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	return r
}

func loadImplementer(t *testing.T, home string, db provider.StateStore, send transport) *provider.Role {
	t.Helper()
	roles, err := provider.Load(home, io.Discard, &http.Client{Transport: send}, db)
	if err != nil {
		t.Fatal(err)
	}
	return roles.Implementer
}

func TestAccountRetriedOnNextComplete(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"exhausted", 429, `{"error":{"code":"insufficient_quota"}}`},
		{"unsupported", 404, `{"error":{"code":"model_not_found"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := accountHome(t, false)
			db := newStore()
			var calls []string
			send := transport(func(req *http.Request) *http.Response {
				key := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
				calls = append(calls, req.Method+" "+key)
				if key == "A" {
					return reply(tc.status, tc.body)
				}
				return reply(200, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n"+completed)
			})
			run := func(role *provider.Role) {
				t.Helper()
				calls = nil
				var events []codex.StreamEvent
				res, err := role.Complete(t.Context(), codex.Request{Stream: func(e codex.StreamEvent) { events = append(events, e) }})
				if !slices.Equal(events, []codex.StreamEvent{{Restart: true}, {Text: "ok"}}) {
					t.Fatalf("account switch events %v", events)
				}
				if err != nil || res.Account != "codex-2" || !slices.Equal(calls, []string{"POST A", "POST B"}) {
					t.Fatalf("account %q, calls %v, err %v", res.Account, calls, err)
				}
			}
			role := loadImplementer(t, home, db, send)
			run(role)
			run(role)
			run(loadImplementer(t, home, db, send))
			if _, _, ok := db.Load("codex", "codex"); ok {
				t.Fatal("account A state was saved")
			}
		})
	}
}

func TestAccountRestart(t *testing.T) {
	for _, reason := range []string{"window", "recheck", "rejected"} {
		t.Run(reason, func(t *testing.T) {
			home := accountHome(t, reason == "window" || reason == "recheck")
			db := newStore()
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
				role := loadImplementer(t, home, db, send)
				res, err := role.Complete(t.Context(), codex.Request{})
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

			key := unblockAccount(t, db, reason, start)
			run("codex", "POST "+key)
		})
	}
}

func unblockAccount(t *testing.T, db provider.StateStore, reason string, start time.Time) string {
	t.Helper()
	q, s, ok := db.Load("codex", "codex")
	if !ok {
		t.Fatal("missing account state")
	}
	if reason == "rejected" {
		if s.Rejected == "" || s.RejectedRevision == "" || s.RejectedStatus != 401 {
			t.Fatalf("missing rejection: %+v", s)
		}
		put(t, profileHome(), "secrets/codex-auth.json", `{"provider":"codex","api_key":"new-A"}`)
		return "new-A"
	}
	if len(q.Windows) != 1 || q.Windows[0].UsedPercent != 100 {
		t.Fatalf("missing full window: %+v", q)
	}
	q.Windows[0].ResetsAt = start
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
	default:
		return reply(401, "denied")
	}
}

type failedStore struct{ provider.StateStore }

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
	roles, err := provider.Load(home, &progress, &http.Client{Transport: send}, failedStore{newStore()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := roles.Implementer.Complete(t.Context(), codex.Request{})
	if err != nil || res.Status != "completed" || res.Account != "codex" {
		t.Fatalf("response %+v, err %v", res, err)
	}
	if msg := progress.String(); !strings.Contains(msg, "disk full") {
		t.Fatalf("progress %q", msg)
	}
}
