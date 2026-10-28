package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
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
	var got []string
	for len(calls) > 0 {
		got = append(got, <-calls)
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

// A round is joined through the worker's own end-of-round notice, not a wall-clock window.
type portalPoll struct {
	t        *testing.T
	project  string
	store    *store.Store
	provider *fileProvider
	signals  *childSignals
	ticks    chan time.Time
	rounds   chan pollRequests
	cancel   context.CancelFunc

	mu     sync.Mutex
	clock  time.Time
	status map[string]int
	rotate string
	bal    string
	hold   chan struct{}
	enter  chan string
	calls  []string
	sent   []string
	active int
	peak   int
	closed int
	// Runs after the round's pre-check read and before the request, so a test can replace the session file in that window.
	preQuery func() error
}

func newPortalPoll(t *testing.T) *portalPoll {
	f := &portalPoll{t: t, ticks: make(chan time.Time, 8), rounds: make(chan pollRequests, 32),
		clock: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), status: map[string]int{}, enter: make(chan string, 8), bal: "1"}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	f.project, f.store = projectStore(t)
	provider := newFileProvider(f.project, quietLogger())
	provider.store = f.store
	provider.now = f.now
	provider.portalBase = server.URL
	f.provider = provider
	query := func(ctx context.Context, key string) (codex.Quota, error) {
		f.mu.Lock()
		f.calls = append(f.calls, key)
		pre := f.preQuery
		f.mu.Unlock()
		if pre != nil {
			if err := pre(); err != nil {
				t.Error(err)
				return codex.Quota{}, err
			}
		}
		if key == "coral" {
			return codex.Quota{Credits: "$1.00", CreditState: "usable"}, nil
		}
		return provider.quota(ctx, key)
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	f.cancel = cancel
	f.signals = &childSignals{project: f.project, wake: "invalid-test-address", ctx: ctx, cancel: cancel,
		store: f.store, now: f.now, query: query, wakeup: make(chan struct{}, 1), ticks: f.ticks, rounds: f.rounds}
	t.Cleanup(func() { cancel(); f.signals.close() })
	return f
}

func (f *portalPoll) serve(w http.ResponseWriter, r *http.Request) {
	sent := strings.TrimPrefix(r.Header.Get("Cookie"), "hive-portal-production=")
	f.mu.Lock()
	f.sent = append(f.sent, sent)
	f.active++
	if f.active > f.peak {
		f.peak = f.active
	}
	status, rotation, balance, hold := f.status[sent], f.rotate, f.bal, f.hold
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if hold != nil {
		f.enter <- sent
		<-hold
	}
	if rotation != "" {
		http.SetCookie(w, &http.Cookie{Name: "hive-portal-production", Value: rotation, Path: "/", HttpOnly: true})
	}
	if status != 0 && status != http.StatusOK {
		http.Error(w, "{}", status)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/prepaid/credits") {
		if r.URL.Path != "/api/organizations/77/prepaid/credits" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
			f.t.Error("the Console request did not use the session's organization and cookies", r.URL.Path)
		}
		fmt.Fprintf(w, `{"amount":%s,"currency":"USD"}`, balance)
		return
	}
	fmt.Fprintf(w, `{"data":{"billing_info":{"balance":%q,"recurring":false}}}`, balance)
}

func (f *portalPoll) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clock
}

func (f *portalPoll) set(fn func(*portalPoll)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *portalPoll) fire() { f.ticks <- f.now() }

func (f *portalPoll) manual() {
	writeTestFile(f.t, runtimePath(f.project, "quota"), "")
	f.signals.check()
}

func (f *portalPoll) release() {
	f.mu.Lock()
	hold := f.hold
	f.hold = nil
	f.mu.Unlock()
	if hold != nil {
		close(hold)
	}
}

func (f *portalPoll) awaitEnter() string {
	select {
	case cookie := <-f.enter:
		return cookie
	case <-contractContext(f.t).Done():
		f.t.Fatal("the portal request did not start")
		return ""
	}
}

func (f *portalPoll) awaitRound() pollRequests {
	select {
	case taken := <-f.rounds:
		f.mu.Lock()
		f.closed++
		f.mu.Unlock()
		return taken
	case <-contractContext(f.t).Done():
		f.t.Fatal("the quota round did not finish")
		return pollRequests{}
	}
}

func (f *portalPoll) wantSent() (calls, sent []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), append([]string(nil), f.sent...)
}

func (f *portalPoll) want(calls, sent []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if calls != nil && !reflect.DeepEqual(f.calls, calls) || sent != nil && !reflect.DeepEqual(f.sent, sent) {
		f.t.Fatalf("queried %v sent %v; want %v %v", f.calls, f.sent, calls, sent)
	}
}

func (f *portalPoll) row(key string) store.Quota { return quotaRowsByKey(f.t, f.store)[key] }

func (f *portalPoll) addAccount(key string) {
	provider, _, _ := strings.Cut(key, "-")
	_, n, _ := accountNumberFromKey(provider, key)
	writeTestFile(f.t, filepath.Join(settingsDir(), accountFileName(provider, n, ".json")), fmt.Sprintf(`{"provider":%q,"api_key":"test-key-123456789012345"}`, provider))
}

func (f *portalPoll) addSession(key, cookie string) string {
	provider, _, _ := strings.Cut(key, "-")
	session, ok := portalSessionPath(settingsDir(), provider, key)
	if !ok {
		f.t.Fatal("no portal session path", key)
	}
	body, err := json.Marshal(codex.Portal{Org: "77", Cookies: []codex.PortalCookie{{Name: "hive-portal-production", Value: cookie, Path: "/"}}})
	if err != nil {
		f.t.Fatal(err)
	}
	writeTestFile(f.t, session, string(body))
	return session
}

func caseHivePortalPoll(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"SessionAccountsPolled", checkPortalSessionPoll},
		{"CookieRotationAndLockedWrite", checkPortalCookieWrite},
		{"PortalStopAndManualRound", checkPortalStop},
		{"SignalDuringRound", checkPortalSignalDuringRound},
		{"NewSessionAfterRejectedRound", checkPortalNewSession},
		{"RejectedSessionMarker", checkPortalRejectedMarker},
		{"TickAndManualDuringRound", checkPortalBothMarks},
		{"CookiesAfterFailedReply", checkPortalFailedReply},
		{"OneWorkerJoinsOnCancel", checkPortalWorkerJoin},
	} {
		t.Run(tc.name, tc.run)
	}
}

func caseClaudePortalPoll(t *testing.T) {
	testHome(t)
	f := newPortalPoll(t)
	f.addAccount("claude")
	f.addAccount("claude-2")
	authFile := consoleAccountFile(t, f.project, "claude", "claude-3", "", "subscription")
	file := &providerFile{path: authFile, checked: f.now()}
	if _, err := f.provider.loadClient("claude", file); err != nil {
		t.Fatal(err)
	}
	opts := providerOptions("claude", file.auth)
	opts.QuotaURL, opts.TokenURL, opts.NoRefresh = f.provider.portalBase+"/oauth", f.provider.portalBase+"/token", true
	file.current = codex.NewClient(file.auth, opts)
	f.provider.files["claude-3"] = file
	writeTestFile(t, filepath.Join(settingsDir(), "claude-auth-3.portal.json"), `{"org_id":"77","cookies":[{"name":"hive-portal-production","value":"oauth","path":"/"}]}`)
	f.addSession("claude", "a")
	f.set(func(g *portalPoll) { g.bal = "9974" })
	f.signals.start()
	f.fire()
	f.awaitRound()
	if row := f.row("claude"); row.Credits != "$99.74" || row.CreditState != "usable" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the Console session balance was not saved", row)
	}
	first := f.row("claude")
	f.set(func(g *portalPoll) { g.bal = "0"; g.clock = g.clock.Add(portalPollInterval) })
	f.fire()
	f.awaitRound()
	last := f.row("claude")
	if last.Credits != "$0.00" || last.CreditState != "none" || !last.ObservedAt.Equal(f.now()) || !last.ObservedAt.After(first.ObservedAt) {
		t.Fatal("the next 30 second Console poll did not save again", last)
	}
	checkClaudePortalStop(f, last)
}

func checkClaudePortalStop(f *portalPoll, last store.Quota) {
	t := f.t
	f.set(func(g *portalPoll) {
		g.status["a"] = http.StatusUnauthorized
		g.clock = g.clock.Add(portalPollInterval)
	})
	f.fire()
	f.awaitRound()
	failed := f.row("claude")
	assertQuotaLastGood(t, last, failed)
	if failed.Error != portalLoginError || !failed.ErrorAt.Equal(f.now()) {
		t.Fatal("the Console rejection did not request a portal login", failed)
	}
	f.set(func(g *portalPoll) { g.clock = g.clock.Add(portalPollInterval) })
	f.fire()
	f.awaitRound()
	f.want([]string{"claude", "claude", "claude"}, []string{"a", "a", "a"})
	if !reflect.DeepEqual(f.row("claude"), failed) {
		t.Fatal("the rejected session was polled again")
	}
	f.addSession("claude", "b")
	f.set(func(g *portalPoll) { g.bal = "700"; g.clock = g.clock.Add(portalPollInterval) })
	f.fire()
	f.awaitRound()
	if row := f.row("claude"); row.Error != "" || row.Credits != "$7.00" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the replaced Console session did not restart polling", row)
	}
	f.want([]string{"claude", "claude", "claude", "claude"}, []string{"a", "a", "a", "b"})
	if rows := quotaRowsByKey(t, f.store); len(rows) != 1 {
		t.Fatal("a sessionless key or OAuth account entered the 30 second poll", rows)
	}
}

func checkPortalSessionPoll(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("coral")
	f.addAccount("hive")
	f.addAccount("hive-2")
	f.addSession("hive", "a")
	f.set(func(g *portalPoll) { g.bal = "12.345" })
	f.signals.start()
	f.fire()
	f.awaitRound()
	f.want([]string{"hive"}, nil)
	if row := f.row("hive"); row.Credits != "$12.35" || row.CreditState != "usable" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the first poll did not save the balance", row)
	}
	if _, ok := quotaRowsByKey(t, f.store)["hive-2"]; ok {
		t.Fatal("a Hive account without a session was queried")
	}
	first := f.row("hive").ObservedAt
	f.set(func(g *portalPoll) { g.bal = "0"; g.clock = g.clock.Add(portalPollInterval) })
	f.fire()
	f.awaitRound()
	if row := f.row("hive"); row.Credits != "$0.00" || row.CreditState != "none" || !row.ObservedAt.After(first) {
		t.Fatal("the next 30 second poll did not save again", row)
	}
}

func checkPortalCookieWrite(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	session := f.addSession("hive", "a")
	f.set(func(g *portalPoll) { g.rotate = "b" })
	f.signals.start()
	f.fire()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "b" {
		t.Fatal("a response cookie did not reach the session file", value)
	}

	f.set(func(g *portalPoll) { g.rotate = "c"; g.hold = make(chan struct{}) })
	f.fire()
	f.awaitEnter()
	writeTestFile(t, session, `{"org_id":"77","cookies":[{"name":"hive-portal-production","value":"mine","path":"/"}]}`)
	f.release()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "mine" {
		t.Fatal("a session file replaced during the request was overwritten", value)
	}

	f.set(func(g *portalPoll) { g.hold = make(chan struct{}) })
	f.fire()
	f.awaitEnter()
	if err := os.Remove(session); err != nil {
		t.Fatal(err)
	}
	f.release()
	f.awaitRound()
	if _, err := os.Stat(session); !os.IsNotExist(err) {
		t.Fatal("a session file deleted during the request came back", err)
	}

	session = f.addSession("hive", "d")
	f.set(func(g *portalPoll) { g.rotate = "e" })
	release, err := codex.LockFile(f.signals.ctx, portalLockPath(session))
	if err != nil {
		t.Fatal(err)
	}
	f.fire()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "d" {
		t.Fatal("the writer ignored a held portal lock", value)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	f.fire()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "e" {
		t.Fatal("the released lock did not let the next round write", value)
	}
}

func checkPortalStop(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	f.addSession("hive", "a")
	f.set(func(g *portalPoll) { g.status["a"] = http.StatusUnauthorized })
	f.signals.start()
	f.fire()
	f.awaitRound()
	row := f.row("hive")
	if row.Error != portalLoginError || !row.ErrorAt.Equal(f.now()) {
		t.Fatal("a rejected session did not store its line", row)
	}
	f.set(func(g *portalPoll) { g.clock = g.clock.Add(portalPollInterval) })
	f.fire()
	f.awaitRound()
	f.want(nil, []string{"a"})
	f.set(func(g *portalPoll) { g.clock = g.clock.Add(portalPollInterval) })
	f.manual()
	f.awaitRound()
	if stopped := f.row("hive"); !stopped.ErrorAt.After(row.ErrorAt) || stopped.Error != portalLoginError {
		t.Fatal("the manual poll did not move the error time", stopped)
	}
	f.addSession("hive", "b")
	f.set(func(g *portalPoll) { g.bal = "7"; g.clock = g.clock.Add(portalPollInterval) })
	f.fire()
	f.awaitRound()
	if after := f.row("hive"); after.Error != "" || after.Credits != "$7.00" {
		t.Fatal("the poll after the new login kept the rejection", after)
	}
}

func checkPortalSignalDuringRound(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("coral")
	f.addAccount("hive")
	f.addSession("hive", "a")
	f.signals.start()
	f.set(func(g *portalPoll) { g.hold = make(chan struct{}) })
	f.fire()
	f.awaitEnter()
	f.manual()
	f.release()
	f.awaitRound()
	f.awaitRound()
	f.want([]string{"hive", "coral", "hive"}, nil)

	f.set(func(g *portalPoll) { g.calls, g.sent, g.closed = nil, nil, 0 })
	f.set(func(g *portalPoll) { g.hold = make(chan struct{}) })
	f.manual()
	f.awaitEnter()
	f.manual()
	f.release()
	f.awaitRound()
	f.awaitRound()
	f.want([]string{"coral", "hive", "coral", "hive"}, nil)
}

func checkPortalNewSession(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	f.addSession("hive", "old")
	f.set(func(g *portalPoll) {
		g.status["old"] = http.StatusUnauthorized
		g.bal = "9"
		g.hold = make(chan struct{})
	})
	f.signals.start()
	f.manual()
	if sent := f.awaitEnter(); sent != "old" {
		t.Fatal("the round did not send the old session", sent)
	}
	f.addSession("hive", "new")
	f.manual()
	f.release()
	f.awaitRound()
	f.awaitRound()
	row := f.row("hive")
	if row.Error != "" || row.Credits != "$9.00" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the new session was not polled without a clock advance", row)
	}
	f.want(nil, []string{"old", "new"})
}

// Replaces the session between the pre-check read and the request; the stop marker must name the file the request sent (§8.5).
func checkPortalRejectedMarker(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	session := f.addSession("hive", "a")
	body, err := json.Marshal(codex.Portal{Org: "77", Cookies: []codex.PortalCookie{{Name: "hive-portal-production", Value: "b", Path: "/"}}})
	designOK(t, err)
	f.set(func(g *portalPoll) {
		g.status["b"] = http.StatusUnauthorized
		g.preQuery = func() error { return os.WriteFile(session, body, 0600) }
	})
	f.signals.start()
	f.fire()
	f.awaitRound()
	if row := f.row("hive"); row.Error != portalLoginError {
		t.Fatal("the rejected session did not store its line", row)
	}
	f.want(nil, []string{"b"})
	f.set(func(g *portalPoll) { g.clock = g.clock.Add(portalPollInterval); g.preQuery = nil })
	f.fire()
	f.awaitRound()
	if _, sent := f.wantSent(); len(sent) != 1 {
		t.Fatal("the rejected sent session was polled again", sent)
	}
	stored, err := os.ReadFile(portalSessionPath0(t, f))
	if err != nil {
		t.Fatal(err)
	}
	f.signals.mu.Lock()
	stopped := f.signals.stopped["hive"]
	f.signals.mu.Unlock()
	if !bytes.Equal(stopped, stored) {
		t.Fatal("the stop marker does not name the session the request sent")
	}
}

func portalSessionPath0(t *testing.T, f *portalPoll) string {
	session, ok := portalSessionPath(settingsDir(), "hive", "hive")
	if !ok {
		t.Fatal("no hive session path")
	}
	return session
}

// A tick waiting in the timer channel must be folded into the set the manual signal raised, or the next round drops it (§8.5).
func checkPortalBothMarks(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("coral")
	f.addAccount("hive")
	f.addSession("hive", "a")
	f.signals.start()
	f.set(func(g *portalPoll) { g.hold = make(chan struct{}) })
	f.manual()
	f.awaitEnter()
	f.fire()
	f.manual()
	f.release()
	if first, second := f.awaitRound(), f.awaitRound(); !first.all || !second.all || !second.hive {
		t.Fatalf("the standing tick was not folded into the manual round: %+v %+v", first, second)
	}
	f.want([]string{"coral", "hive", "coral", "hive"}, nil)
	if all, hive := f.signals.take(); all || hive {
		t.Fatal("a round was left standing after the combined round", all, hive)
	}
	f.mu.Lock()
	closed := f.closed
	f.mu.Unlock()
	if closed != 2 {
		t.Fatal("the standing tick ran a round of its own", closed)
	}
}

// A failed reply's rotated cookie still reaches the file, and an incomplete session write is stored as an error, not an observation (§8.5).
func checkPortalFailedReply(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	session := f.addSession("hive", "a")
	f.set(func(g *portalPoll) { g.rotate = "b"; g.status["a"] = http.StatusInternalServerError })
	f.signals.start()
	f.fire()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "b" {
		t.Fatal("a failed reply's rotated cookie was dropped", value)
	}
	if row := f.row("hive"); row.Error == "" || row.ObservedAt.Equal(f.now()) {
		t.Fatal("a failed reply was stored as an observation", row)
	}

	// The lock is free and the path still exists, so a failed re-read is not the allowed skip (§8.1).
	f.set(func(g *portalPoll) { g.rotate = "c"; g.status["b"] = 0; g.bal = "4"; g.hold = make(chan struct{}) })
	f.fire()
	f.awaitEnter()
	if err := os.Remove(session); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(session, 0700); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(session) }()
	f.release()
	f.awaitRound()
	if row := f.row("hive"); row.Error != errPortalSessionWrite.Error() || !row.ObservedAt.IsZero() {
		t.Fatal("an incomplete session write was stored as success", row)
	}
	if row := f.row("hive"); row.Credits != "" {
		t.Fatal("an unrecorded session rotation stored the new balance", row)
	}
}

func checkPortalWorkerJoin(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	f.addAccount("hive-2")
	f.addSession("hive", "a")
	f.addSession("hive-2", "a")
	f.signals.start()
	done := f.signals.done
	f.signals.start()
	if f.signals.done != done {
		t.Fatal("a second start opened another worker")
	}
	f.fire()
	f.awaitRound()
	f.mu.Lock()
	peak := f.peak
	f.mu.Unlock()
	if peak != 1 {
		t.Fatal("two portal requests overlapped inside the one worker", peak)
	}
	f.cancel()
	joined := make(chan struct{})
	go func() { defer close(joined); f.signals.close() }()
	select {
	case <-joined:
	case <-contractContext(t).Done():
		t.Fatal("close did not join the worker after cancellation")
	}
	select {
	case <-done:
	default:
		t.Fatal("the worker outlived its join")
	}
}

func sessionCookie(t *testing.T, path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var portal codex.Portal
	if err := json.Unmarshal(data, &portal); err != nil {
		t.Fatal(err)
	}
	for _, cookie := range portal.Cookies {
		if cookie.Name == "hive-portal-production" {
			return cookie.Value
		}
	}
	return ""
}
