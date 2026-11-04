package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// A round is joined through the worker's own end-of-round notice, not a wall-clock window.
type portalPoll struct {
	t        *testing.T
	project  string
	store    *store.Store
	provider *fileProvider
	signals  *childSignals
	rounds   chan struct{}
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
}

func newPortalPoll(t *testing.T) *portalPoll {
	// A held portal lock stays held for the round, so its wait need not last a second.
	shortenWait(t, &portalLockWait, 100*time.Millisecond)
	f := &portalPoll{t: t, rounds: make(chan struct{}, 32),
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
		f.mu.Unlock()
		if key == "coral" {
			return codex.Quota{Credits: "$1.00", CreditState: "usable"}, nil
		}
		return provider.quota(ctx, key)
	}
	ctx, cancel := context.WithCancel(contractContext(t))
	f.cancel = cancel
	f.signals = &childSignals{project: f.project, wake: "invalid-test-address", ctx: ctx, cancel: cancel,
		store: f.store, now: f.now, query: query, wakeup: make(chan struct{}, 1), rounds: f.rounds}
	t.Cleanup(f.close)
	t.Cleanup(f.release)
	return f
}

func (f *portalPoll) close() {
	f.t.Helper()
	done := make(chan struct{})
	go func() { f.signals.close(); close(done) }()
	awaitSignal(f.t, done)
}

func (f *portalPoll) serve(w http.ResponseWriter, r *http.Request) {
	sent := strings.TrimPrefix(r.Header.Get("Cookie"), "hive-portal-production=")
	if r.URL.Path == "/v1/dashboard/billing/credit_grants" {
		sent = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Method != "GET" || sent == "" || r.Header.Get("OpenAI-Organization") != "77" || r.Header.Get("Cookie") != "" {
			f.t.Error("the OpenAI request did not use only the portal session and organization")
		}
	}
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
	f.balanceReply(w, r, balance)
}

func (f *portalPoll) balanceReply(w http.ResponseWriter, r *http.Request, balance string) {
	if strings.HasSuffix(r.URL.Path, "/prepaid/credits") {
		if r.URL.Path != "/api/organizations/77/prepaid/credits" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
			f.t.Error("the Console request did not use the session's organization and cookies", r.URL.Path)
		}
		fmt.Fprintf(w, `{"amount":%s,"currency":"USD"}`, balance)
		return
	}
	if r.URL.Path == "/v1/dashboard/billing/credit_grants" {
		fmt.Fprintf(w, `{"object":"credit_summary","total_available":%s}`, balance)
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
	f.t.Helper()
	select {
	case cookie := <-f.enter:
		return cookie
	case <-contractContext(f.t).Done():
		f.t.Fatal("the portal request did not start")
		return ""
	}
}

func (f *portalPoll) awaitRound() {
	f.t.Helper()
	select {
	case <-f.rounds:
	case <-contractContext(f.t).Done():
		f.t.Fatal("the quota round did not finish")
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
	portal := codex.Portal{Org: "77", Cookies: []codex.PortalCookie{{Name: "hive-portal-production", Value: cookie, Path: "/"}}}
	if provider == "codex" {
		portal.Cookies, portal.SessionKey = nil, cookie
	}
	body, err := json.Marshal(portal)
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
		{"PortalRejectionAndManualRound", checkPortalRejected},
		{"SignalDuringRound", checkPortalSignalDuringRound},
		{"NewSessionInLaterRound", checkPortalNewSession},
		{"CookiesAfterFailedReply", checkPortalFailedReply},
		{"OneWorkerJoinsOnCancel", checkPortalWorkerJoin},
	} {
		t.Run(tc.name, tc.run)
	}
}

func caseClaudePortalPoll(t *testing.T) {
	testHome(t)
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) { checkKeyPortalPoll(t, provider) })
	}
}

func checkKeyPortalPoll(t *testing.T, provider string) {
	testHome(t)
	f := newPortalPoll(t)
	f.addAccount(provider)
	f.addAccount(provider + "-2")
	authFile := consoleAccountFile(t, f.project, provider, provider+"-3", "", "subscription")
	file := &providerFile{path: authFile, checked: f.now()}
	if _, err := f.provider.loadClient(provider, file); err != nil {
		t.Fatal(err)
	}
	opts := providerOptions(provider, file.auth)
	opts.QuotaURL, opts.TokenURL, opts.NoRefresh = f.provider.portalBase+"/oauth", f.provider.portalBase+"/token", true
	file.current = codex.NewClient(file.auth, opts)
	f.provider.files[provider+"-3"] = file
	writeTestFile(t, filepath.Join(settingsDir(), provider+"-auth-3.portal.json"), `{"org_id":"77","session_key":"oauth","cookies":[{"name":"hive-portal-production","value":"oauth","path":"/"}]}`)
	f.addSession(provider, "a")
	balance, want := "9974", "$99.74"
	if provider == "codex" {
		balance, want = "166.8905086", "$166.89"
	}
	f.set(func(g *portalPoll) { g.bal = balance })
	f.signals.start()
	f.manual()
	f.awaitRound()
	if row := f.row(provider); row.Credits != want || row.CreditState != "usable" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the Console session balance was not saved", row)
	}
	first := f.row(provider)
	f.set(func(g *portalPoll) { g.bal = "0"; g.clock = g.clock.Add(time.Minute) })
	f.manual()
	f.awaitRound()
	last := f.row(provider)
	if last.Credits != "$0.00" || last.CreditState != "none" || !last.ObservedAt.Equal(f.now()) || !last.ObservedAt.After(first.ObservedAt) {
		t.Fatal("the next requested round did not save again", last)
	}
	checkKeyPortalFailure(f, provider, first, last)
	checkKeyPortalRejection(f, provider, last)
	checkPortalReopen(f, provider)
}

func checkKeyPortalFailure(f *portalPoll, provider string, first, last store.Quota) {
	t := f.t
	for _, n := range []int{2, 3} {
		if err := os.Remove(filepath.Join(settingsDir(), accountFileName(provider, n, ".json"))); err != nil {
			t.Fatal(err)
		}
	}
	f.set(func(g *portalPoll) {
		g.status["a"] = http.StatusInternalServerError
		g.clock = g.clock.Add(time.Minute)
	})
	f.manual()
	f.awaitRound()
	assertQuotaLastGood(t, last, f.row(provider))
	history, err := f.store.QuotaHistory(contractContext(t), provider, nil, nil)
	if err != nil || len(history.Observations) != 3 {
		t.Fatal("the failed manual query did not leave its history", history, err)
	}
	for i, want := range []store.Quota{first, last} {
		got := history.Observations[i]
		if got.Kind != "replace" || got.Credits != want.Credits || got.CreditState != want.CreditState || !got.At.Equal(want.ObservedAt) {
			t.Fatal("a failed query changed a successful balance observation", got, want)
		}
	}
	if got := history.Observations[2]; got.Kind != "error" || got.Error == "" || got.Credits != "" || !got.At.Equal(f.now()) {
		t.Fatal("a failure became a balance observation", got)
	}
}

func checkPortalReopen(f *portalPoll, provider string) {
	t := f.t
	f.close()
	before := f.row(provider)
	history, err := f.store.QuotaHistory(contractContext(t), provider, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.OpenReadOnly(filepath.Join(f.project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	after, err := reopened.QuotaHistory(contractContext(t), provider, nil, nil)
	if err != nil || !reflect.DeepEqual(after, history) || !reflect.DeepEqual(quotaRowsByKey(t, reopened)[provider], before) {
		t.Fatal("reopening lost the latest balance or observation history", after, err)
	}
}

func checkPortalRejected(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	f.addSession("hive", "a")
	f.signals.start()
	f.manual()
	f.awaitRound()
	if row := f.row("hive"); row.Error != "" || row.Credits == "" {
		t.Fatal("the requested round did not save the balance", row)
	}
	checkKeyPortalRejection(f, "hive", f.row("hive"))
}

func checkKeyPortalRejection(f *portalPoll, provider string, last store.Quota) {
	t := f.t
	_, before := f.wantSent()
	f.set(func(g *portalPoll) {
		g.status["a"] = http.StatusUnauthorized
		g.clock = g.clock.Add(time.Minute)
	})
	f.manual()
	f.awaitRound()
	failed := f.row(provider)
	assertQuotaLastGood(t, last, failed)
	if failed.Error != portalLoginError || !failed.ErrorAt.Equal(f.now()) {
		t.Fatal("the Console rejection did not request a portal login", failed)
	}
	// Nothing reads the portal on its own, so a later round is the user's own request and reads the session it finds.
	f.set(func(g *portalPoll) { g.clock = g.clock.Add(time.Minute) })
	f.manual()
	f.awaitRound()
	if again := f.row(provider); again.Error != portalLoginError || !again.ErrorAt.After(failed.ErrorAt) {
		t.Fatal("a requested round skipped the session the portal rejected", again)
	}
	f.addSession(provider, "b")
	f.set(func(g *portalPoll) { g.clock = g.clock.Add(time.Minute) })
	f.manual()
	f.awaitRound()
	if row := f.row(provider); row.Error != "" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the replaced Console session did not save its balance", row)
	}
	f.want(nil, append(before, "a", "a", "b"))
}

func checkPortalSessionPoll(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("coral")
	f.addAccount("hive")
	f.addAccount("hive-2")
	f.addSession("hive", "a")
	f.set(func(g *portalPoll) { g.bal = "12.345" })
	f.signals.start()
	f.manual()
	f.awaitRound()
	f.want([]string{"coral", "hive"}, nil)
	if row := f.row("hive"); row.Credits != "$12.35" || row.CreditState != "usable" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the requested round did not save the balance", row)
	}
	if _, ok := quotaRowsByKey(t, f.store)["hive-2"]; ok {
		t.Fatal("a Hive account without a session was queried")
	}
	first := f.row("hive").ObservedAt
	f.set(func(g *portalPoll) { g.bal = "0"; g.clock = g.clock.Add(time.Minute) })
	f.manual()
	f.awaitRound()
	if row := f.row("hive"); row.Credits != "$0.00" || row.CreditState != "none" || !row.ObservedAt.After(first) {
		t.Fatal("the next requested round did not save again", row)
	}
}

func checkPortalCookieWrite(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	session := f.addSession("hive", "a")
	f.set(func(g *portalPoll) { g.rotate = "b" })
	f.signals.start()
	f.manual()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "b" {
		t.Fatal("a response cookie did not reach the session file", value)
	}

	f.set(func(g *portalPoll) { g.rotate = "c"; g.hold = make(chan struct{}) })
	f.manual()
	f.awaitEnter()
	writeTestFile(t, session, `{"org_id":"77","cookies":[{"name":"hive-portal-production","value":"mine","path":"/"}]}`)
	f.release()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "mine" {
		t.Fatal("a session file replaced during the request was overwritten", value)
	}

	f.set(func(g *portalPoll) { g.hold = make(chan struct{}) })
	f.manual()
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
	f.manual()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "d" {
		t.Fatal("the writer ignored a held portal lock", value)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	f.manual()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "e" {
		t.Fatal("the released lock did not let the next round write", value)
	}
}

func checkPortalSignalDuringRound(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("coral")
	f.addAccount("hive")
	f.addSession("hive", "a")
	f.signals.start()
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
	for _, provider := range []string{"hive", "codex"} {
		t.Run(provider, func(t *testing.T) { checkPortalChangedSession(t, provider) })
	}
}

func checkPortalChangedSession(t *testing.T, provider string) {
	testHome(t)
	f := newPortalPoll(t)
	f.addAccount(provider)
	f.addSession(provider, "old")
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
	session := f.addSession(provider, "new")
	stored, err := os.ReadFile(session)
	if err != nil {
		t.Fatal(err)
	}
	f.manual()
	f.release()
	f.awaitRound()
	f.awaitRound()
	row := f.row(provider)
	if row.Error != "" || row.Credits != "$9.00" || !row.ObservedAt.Equal(f.now()) {
		t.Fatal("the new session was not polled without a clock advance", row)
	}
	f.want(nil, []string{"old", "new"})
	var before, after codex.Portal
	current, err := os.ReadFile(session)
	if err != nil || json.Unmarshal(stored, &before) != nil || json.Unmarshal(current, &after) != nil || !reflect.DeepEqual(after, before) {
		t.Fatal("a late rejection overwrote the new session", err)
	}
}

// A failed reply's rotated cookie still reaches the file, and an incomplete session write is stored as an error, not an observation (§8.5).
func checkPortalFailedReply(t *testing.T) {
	f := newPortalPoll(t)
	f.addAccount("hive")
	session := f.addSession("hive", "a")
	f.set(func(g *portalPoll) { g.rotate = "b"; g.status["a"] = http.StatusInternalServerError })
	f.signals.start()
	f.manual()
	f.awaitRound()
	if value := sessionCookie(t, session); value != "b" {
		t.Fatal("a failed reply's rotated cookie was dropped", value)
	}
	if row := f.row("hive"); row.Error == "" || row.ObservedAt.Equal(f.now()) {
		t.Fatal("a failed reply was stored as an observation", row)
	}

	// The lock is free and the path still exists, so a failed re-read is not the allowed skip (§8.1).
	f.set(func(g *portalPoll) { g.rotate = "c"; g.status["b"] = 0; g.bal = "4"; g.hold = make(chan struct{}) })
	f.manual()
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
	f.manual()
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
