package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseQuotaPerAccount(t *testing.T) {
	testHome(t)
	for _, name := range []string{"codex", "claude", "xai"} {
		t.Run(name, func(t *testing.T) { checkQuotaAccounts(t, name) })
	}
	t.Run("empty", func(t *testing.T) {
		project, s := projectStore(t)
		signals := &childSignals{project: project, ctx: context.Background(), store: s, wake: "invalid-test-address"}
		signals.query = func(context.Context, string) (codex.Quota, error) {
			t.Error("queried without any auth files")
			return codex.Quota{}, fmt.Errorf("queried without any auth files")
		}
		signals.refresh()
		rows, err := s.Quotas(context.Background())
		if err != nil || len(rows) != 0 {
			t.Fatal(rows, err)
		}
	})
}

func caseQuotaSkipsAccountDeletedDuringRefresh(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	writeTestFile(t, authPath("codex"), `{}`)
	second := settingsFileIn("codex-auth-2.json")
	writeTestFile(t, second, `{}`)
	signals := &childSignals{project: project, store: s, ctx: context.Background(), wake: "invalid-test-address", now: func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }}
	var calls []string
	signals.query = func(ctx context.Context, key string) (codex.Quota, error) {
		calls = append(calls, key)
		if err := os.Remove(second); err != nil {
			t.Error(err)
			return codex.Quota{}, err
		}
		return codex.Quota{Plan: "test"}, nil
	}
	signals.refresh()
	if !reflect.DeepEqual(calls, []string{"codex"}) || len(quotaRowsByKey(t, s)) != 1 {
		t.Fatal("queried account removed while refresh was running", calls)
	}
}

func accountQuotaServer(name string, calls chan string) *httptest.Server {
	var mu sync.Mutex
	counts := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls <- r.URL.Path + ":" + key
		if r.URL.Path == "/model" {
			sendQuotaHeaders(w, name, key == name)
			fmt.Fprint(w, "model output")
			return
		}
		mu.Lock()
		counts[key]++
		n := counts[key]
		mu.Unlock()
		if key == name+"-2" && n == 2 {
			http.Error(w, "safe quota error", http.StatusForbidden)
			return
		}
		used := 29 + n
		if key != name {
			used = 70
		}
		sendQuotaBody(w, name, used)
	}))
	return srv
}

func assertQuotaCalls(t *testing.T, calls chan string, want []string) {
	t.Helper()
	var got []string
	for len(calls) > 0 {
		got = append(got, awaitSignal(t, calls))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
}

func assertQuotaLastGood(t *testing.T, last, failed store.Quota) {
	if failed.Error == "" || failed.ErrorAt.IsZero() || !reflect.DeepEqual(failed.Windows, last.Windows) || !failed.ObservedAt.Equal(last.ObservedAt) || failed.Plan != last.Plan || failed.Credits != last.Credits {
		t.Fatal("quota error discarded last good values", last, failed)
	}
}

func checkQuotaAccounts(t *testing.T, name string) {
	calls := make(chan string, 20)
	srv := accountQuotaServer(name, calls)
	defer srv.Close()
	p := newAccountProvider(t, name, srv.URL)
	_, p.store = projectStore(t)
	ctx := context.Background()
	clients := map[string]*codex.Client{name: p.files[name].current, name + "-2": p.files[name+"-2"].current}
	for _, key := range []string{name, name + "-2"} {
		writeProviderOrder(t, p, fmt.Sprintf(`{"%s":["%s"]}`, name, key), p.now().Add(time.Duration(len(key))*time.Hour))
		resp, err := p.Complete(ctx, codex.Request{Provider: name, CacheKey: key})
		if err != nil || resp.Quota == nil {
			t.Fatal(resp, err)
		}
		assertQuotaCalls(t, calls, []string{"/model:" + key})
	}
	rows := quotaRowsByKey(t, p.store)
	if len(rows) != 2 || math.Abs(rows[name].Windows[0].UsedPercent-20) > 0.000001 || rows[name+"-2"].Windows[0].UsedPercent != 80 {
		t.Fatal("headers were not merged on the actual requesting accounts", rows)
	}
	if !rows[name].ObservedAt.Equal(p.now()) {
		t.Fatal("header timestamp did not use the injected clock", rows)
	}

	p.state.Accounts[name] = accountState{State: "rejected"}
	p.state.Accounts[name+"-2"] = accountState{State: "exhausted", Until: p.now().Add(time.Hour).Format(time.RFC3339)}
	signals := quotaSignals(t, p)
	signals.refresh()
	assertQuotaCalls(t, calls, []string{"/quota:" + name, "/quota:" + name + "-2"})
	rows = quotaRowsByKey(t, p.store)
	if len(rows) != 2 || rows[name].Windows[0].UsedPercent != 30 || rows[name+"-2"].Windows[0].UsedPercent != 70 {
		t.Fatal("refresh did not save separate account values", rows)
	}
	last := rows[name+"-2"]
	signals.refresh()
	assertQuotaCalls(t, calls, []string{"/quota:" + name, "/quota:" + name + "-2"})
	rows = quotaRowsByKey(t, p.store)
	assertQuotaLastGood(t, last, rows[name+"-2"])
	if rows[name].Windows[0].UsedPercent != 31 || rows[name].Error != "" {
		t.Fatal("one account's error affected the other", rows)
	}
	for key, client := range clients {
		if p.files[key].current != client {
			t.Fatalf("model and quota did not retain the same Client for %s", key)
		}
	}
	checkQuotaRemovedAccounts(t, p, signals, calls, name)
}

func checkQuotaRemovedAccounts(t *testing.T, p *fileProvider, signals *childSignals, calls chan string, name string) {
	if err := os.Remove(p.files[name].path); err != nil {
		t.Fatal(err)
	}
	before := quotaRowsByKey(t, p.store)[name]
	signals.refresh()
	assertQuotaCalls(t, calls, []string{"/quota:" + name + "-2"})
	rows := quotaRowsByKey(t, p.store)
	if !reflect.DeepEqual(rows[name], before) {
		t.Fatal("deleted account was updated", rows[name])
	}
	if rows[name+"-2"].Error != "" || rows[name+"-2"].Windows[0].UsedPercent != 70 {
		t.Fatal("numbered-only account did not refresh and clear its error", rows)
	}
	if err := os.Remove(p.files[name+"-2"].path); err != nil {
		t.Fatal(err)
	}
	all := quotaRowsByKey(t, p.store)
	signals.refresh()
	assertQuotaCalls(t, calls, nil)
	if after := quotaRowsByKey(t, p.store); !reflect.DeepEqual(after, all) {
		t.Fatal("empty account list changed last quota values", after)
	}
	if _, err := p.quota(context.Background(), name+"-2"); err == nil {
		t.Fatal("cached Client queried a deleted auth file")
	}
	assertQuotaCalls(t, calls, nil)
}

func quotaRowsByKey(t *testing.T, s *store.Store) map[string]store.Quota {
	rows, err := s.Quotas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byKey := make(map[string]store.Quota)
	for _, row := range rows {
		byKey[row.Provider] = row
	}
	return byKey
}

func quotaSignals(t *testing.T, p *fileProvider) *childSignals {
	ctx := context.Background()
	s := &childSignals{project: p.project, ctx: ctx, store: p.store, now: p.now, wake: "invalid-test-address"}
	s.query = func(ctx context.Context, key string) (codex.Quota, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 15*time.Second || time.Until(deadline) < 14*time.Second {
			t.Error("query did not receive its own 15 second deadline", deadline)
			return codex.Quota{}, fmt.Errorf("query deadline invalid: %v", deadline)
		}
		return p.quota(ctx, key)
	}
	return s
}

func sendQuotaBody(w http.ResponseWriter, name string, used int) {
	switch name {
	case "codex":
		fmt.Fprintf(w, `{"plan_type":"test-plan","credits":{"balance":"12","unlimited":false},"rate_limit":{"primary_window":{"used_percent":%d,"limit_window_seconds":604800,"reset_at":1900000000}}}`, used)
	case "claude":
		fmt.Fprintf(w, `{"limits":[{"kind":"weekly_all","percent":%d,"resets_at":"2030-01-02T00:00:00Z","severity":"normal"}]}`, used)
	case "xai":
		fmt.Fprintf(w, `{"config":{"creditUsagePercent":%d,"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","end":"2030-01-02T00:00:00Z"}}}`, used)
	}
}

func sendQuotaHeaders(w http.ResponseWriter, name string, first bool) {
	used := 80
	if first {
		used = 20
	}
	switch name {
	case "codex":
		w.Header().Set("x-codex-primary-used-percent", fmt.Sprint(used))
		w.Header().Set("x-codex-primary-window-minutes", "10080")
	case "claude":
		w.Header().Set("anthropic-ratelimit-unified-5h-utilization", fmt.Sprint(float64(used)/100))
	case "xai":
		w.Header().Set("x-ratelimit-limit-requests", "100")
		w.Header().Set("x-ratelimit-remaining-requests", fmt.Sprint(100-used))
	}
}

func caseHiveKeyQuotaSkipped(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	for _, name := range []string{"hive", "coral"} {
		writeTestFile(t, authPath(name), fmt.Sprintf(`{"provider":%q,"api_key":"test-key-123456789012345"}`, name))
	}
	var calls []string
	signals := &childSignals{project: project, store: s, ctx: context.Background(), wake: "invalid-test-address", now: func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }}
	signals.query = func(_ context.Context, key string) (codex.Quota, error) {
		calls = append(calls, key)
		if key == "hive" {
			return codex.Quota{}, codex.ErrQuotaUnsupported
		}
		return codex.Quota{Credits: "$34.14"}, nil
	}
	signals.refresh()
	rows := quotaRowsByKey(t, s)
	if !reflect.DeepEqual(calls, []string{"coral"}) || len(rows) != 1 || rows["coral"].Credits != "$34.14" {
		t.Fatal(calls, rows)
	}
	if row, ok := rows["hive"]; ok {
		t.Fatal("unqueryable Hive account left a quota row", row)
	}
}

func caseCoralKeyQuota(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	writeTestFile(t, authPath("coral"), `{"provider":"coral","api_key":"cb_12345678901234567890"}`)
	writeTestFile(t, authPath("claude"), `{"provider":"claude","api_key":"sk_12345678901234567890"}`)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/quota" || r.Header.Get("Authorization") != "Bearer cb_12345678901234567890" {
			t.Error("wrong quota request")
		}
		if calls > 1 {
			http.Error(w, "quota unavailable", 403)
			return
		}
		fmt.Fprint(w, `{"currency":"USD","balance":34.14}`)
	}))
	defer srv.Close()
	p := newFileProvider(project, nil)
	p.store = s
	p.wake = "invalid-test-address"
	p.now = func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	file := p.files["coral"]
	if _, err := p.loadClient("coral", file); err != nil {
		t.Fatal(err)
	}
	opts := providerOptions("coral", file.auth)
	opts.QuotaURL = srv.URL + "/v1/quota"
	file.current = codex.NewClient(file.auth, opts)
	signals := quotaSignals(t, p)
	signals.refresh()
	rows := quotaRowsByKey(t, s)
	last := rows["coral"]
	if calls != 1 || len(rows) != 1 || last.Credits != "$34.14" || !last.ObservedAt.Equal(p.now()) {
		t.Fatal(calls, rows)
	}
	signals.refresh()
	rows = quotaRowsByKey(t, s)
	assertQuotaLastGood(t, last, rows["coral"])
	if calls != 2 || len(rows) != 1 {
		t.Fatal(calls, rows)
	}
}

// Queries wait at HTTP so their start and completion can be ordered independently.
type creditRecoveryFixture struct {
	p       *fileProvider
	clock   atomic.Int64
	queries chan chan string
	models  chan string
	refuse  atomic.Bool
}

type creditRecoveryQuery struct {
	started time.Time
	reply   chan string
	done    chan error
}

func newCreditRecoveryFixture(t *testing.T, initial string) *creditRecoveryFixture {
	f := &creditRecoveryFixture{queries: make(chan chan string, 4), models: make(chan string, 20)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/quota" {
			reply := make(chan string, 1)
			f.queries <- reply
			select {
			case state := <-reply:
				if state == "failure" {
					http.Error(w, "balance unavailable", http.StatusForbidden)
					return
				}
				credits := `{}`
				if state != "" {
					credits = fmt.Sprintf(`{"has_credits":%t}`, state == "usable")
				}
				fmt.Fprintf(w, `{"rate_limit":{},"credits":%s}`, credits)
			case <-r.Context().Done():
			}
			return
		}
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		f.models <- key
		if key == "codex" && f.refuse.Swap(false) {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"code":"organization_spend_limit_exceeded"}}`)
			return
		}
		sendCompleted(w)
	}))
	t.Cleanup(srv.Close)
	f.p = newQuotaSkipProvider(t, "codex", srv.URL, false, decodeCompleted)
	f.clock.Store(f.p.now().UnixNano())
	f.p.now = func() time.Time { return time.Unix(0, f.clock.Load()).UTC() }
	seedQuota(f.p, "codex", initial)
	f.refuse.Store(true)
	return f
}

func (f *creditRecoveryFixture) exhaust(t *testing.T) accountState {
	t.Helper()
	f.clock.Add(int64(time.Second))
	completeTo(t, f.p, quotaRequest("codex", "fake-model"), "codex-2", "fake-model")
	if first, second := awaitSignal(t, f.models), awaitSignal(t, f.models); first != "codex" || second != "codex-2" {
		t.Fatal("credit failure did not switch accounts", first, second)
	}
	state := readStateFile(t, f.p.statePath).Accounts["codex"]
	if !creditExhausted(state) || state.Until != "" || !state.At.Equal(f.p.now()) {
		t.Fatal("credit exhaustion was not persisted", state)
	}
	return state
}

func (f *creditRecoveryFixture) begin(t *testing.T) creditRecoveryQuery {
	t.Helper()
	f.clock.Add(int64(time.Second))
	query := creditRecoveryQuery{started: f.p.now(), done: make(chan error, 1)}
	ctx := contractContext(t)
	go func() {
		_, err := f.p.quota(ctx, "codex")
		query.done <- err
	}()
	query.reply = awaitSignal(t, f.queries)
	return query
}

func finishCreditQuery(t *testing.T, query creditRecoveryQuery, state string) {
	t.Helper()
	query.reply <- state
	err := awaitSignal(t, query.done)
	if (err != nil) != (state == "failure") {
		t.Fatal("unexpected balance query outcome", state, err)
	}
}

func (f *creditRecoveryFixture) assertHeld(t *testing.T, want accountState) {
	t.Helper()
	f.p.mu.Lock()
	got := f.p.state.Accounts["codex"]
	f.p.mu.Unlock()
	saved := readStateFile(t, f.p.statePath).Accounts["codex"]
	if got != want || saved != want {
		t.Fatal("balance observation changed the credit hold", got, saved, want)
	}
	completeTo(t, f.p, quotaRequest("codex", "fake-model"), "codex-2", "fake-model")
	if key := awaitSignal(t, f.models); key != "codex-2" {
		t.Fatal("held account received a model request", key)
	}
}

func (f *creditRecoveryFixture) assertRecovered(t *testing.T) {
	t.Helper()
	if state := readStateFile(t, f.p.statePath).Accounts["codex"]; state.State != "" {
		t.Fatal("recovered balance retained credit hold", state)
	}
	completeTo(t, f.p, quotaRequest("codex", "fake-model"), "codex", "fake-model")
	if key := awaitSignal(t, f.models); key != "codex" {
		t.Fatal("recovered account was not selected", key)
	}
}

func caseCreditRecovery(t *testing.T) {
	for _, initial := range []string{"", "none", "usable"} {
		t.Run("observed/"+initial, func(t *testing.T) { checkCreditRecovery(t, initial) })
	}
	t.Run("NoneObservation", func(t *testing.T) {
		f := newCreditRecoveryFixture(t, "")
		state := f.exhaust(t)
		query := f.begin(t)
		finishCreditQuery(t, query, "none")
		state.Credit, state.At = "none", query.started
		f.assertHeld(t, state)
		finishCreditQuery(t, f.begin(t), "usable")
		f.assertRecovered(t)
	})
	t.Run("StartedBeforeExhaustion", checkCreditQueryBeforeExhaustion)
	t.Run("OlderUsableAfterNewerNone", checkCreditQueryAfterNewerNone)
}

func checkCreditRecovery(t *testing.T, initial string) {
	f := newCreditRecoveryFixture(t, initial)
	state := f.exhaust(t)
	if state.Credit != initial {
		t.Fatal("credit hold lost the balance known at exhaustion", state, initial)
	}
	// Stored startup observations and model response headers are not balance queries.
	f.p.setQuotas([]store.Quota{{Provider: "codex", CreditState: "usable"}})
	f.p.saveQuota(contractContext(t), "codex", codex.Quota{CreditState: "usable"})
	f.assertHeld(t, state)
	for _, result := range []string{"failure", ""} {
		finishCreditQuery(t, f.begin(t), result)
		f.assertHeld(t, state)
	}
	finishCreditQuery(t, f.begin(t), "usable")
	if initial == "usable" {
		f.assertHeld(t, state)
		finishCreditQuery(t, f.begin(t), "usable")
		f.assertHeld(t, state)
		query := f.begin(t)
		finishCreditQuery(t, query, "none")
		state.Credit, state.At = "none", query.started
		f.assertHeld(t, state)
		finishCreditQuery(t, f.begin(t), "usable")
	}
	f.assertRecovered(t)
}

func checkCreditQueryBeforeExhaustion(t *testing.T) {
	f := newCreditRecoveryFixture(t, "none")
	before := f.begin(t)
	state := f.exhaust(t)
	after := f.begin(t)
	finishCreditQuery(t, before, "usable")
	f.assertHeld(t, state)
	finishCreditQuery(t, after, "usable")
	f.assertRecovered(t)
}

func checkCreditQueryAfterNewerNone(t *testing.T) {
	f := newCreditRecoveryFixture(t, "usable")
	state := f.exhaust(t)
	older, newer := f.begin(t), f.begin(t)
	finishCreditQuery(t, newer, "none")
	state.Credit, state.At = "none", newer.started
	f.assertHeld(t, state)
	finishCreditQuery(t, older, "usable")
	f.assertHeld(t, state)
	finishCreditQuery(t, f.begin(t), "usable")
	f.assertRecovered(t)
}
