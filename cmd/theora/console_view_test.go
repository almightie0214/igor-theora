package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// These tests pair served asset references with real route payloads and writes.
// They do not execute JavaScript; browser rendering is an operational check.
func servedConsoleText(t *testing.T, h http.Handler, path string) string {
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
	if r.Code != http.StatusOK {
		t.Fatal(path, r.Code, r.Body)
	}
	return r.Body.String()
}

func requireConsoleText(t *testing.T, text string, parts ...string) {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Fatalf("served asset missing %q", part)
		}
	}
}

func TestConsoleAccountRows(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	consoleAccountFile(t, dir, "codex", "codex", "same@example.invalid", "first")
	path := consoleAccountFile(t, dir, "codex", "codex-2", "same@example.invalid", "second")
	consoleAccountFile(t, dir, "codex", "codex-3", "third@example.invalid", "third")
	consoleAccountFile(t, dir, "claude", "claude", "waiting@example.invalid", "fourth")
	raw, _ := os.ReadFile(path)
	var fields consoleRow
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields["id_token"] = "fake." + base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_subscription_active_until":"2020-02-01T00:00:00Z"}}`)) + ".signature"
	raw, _ = json.Marshal(fields)
	writeTestFile(t, path, string(raw))
	state := accountsState{Accounts: map[string]accountState{
		"codex": {State: "active"}, "codex-2": {State: "exhausted", Until: "2027-01-01T00:00:00Z"},
		"codex-3": {State: "rejected", Reason: "denied <model>\nsecond line"},
	}}
	if err := writeAccountState(filepath.Join(dir, ".theora", "data", "accounts.state"), state); err != nil {
		t.Fatal(err)
	}
	c.loginError = &consoleLoginError{Provider: "codex", Message: "account_already_registered: same@example.invalid", At: time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)}
	text := servedConsoleText(t, h, "/api/settings")
	var data struct {
		Accounts []consoleRow
		Error    *consoleLoginError `json:"login_error"`
	}
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		t.Fatal(err)
	}
	want := []consoleRow{
		{"key": "codex", "name": "same@example.invalid", "rank": float64(1), "state": "active"},
		{"key": "codex-2", "name": "same@example.invalid", "rank": float64(2), "state": "exhausted", "until": "2027-01-01T00:00:00Z", "subscription_until": "2020-02-01T00:00:00Z"},
		{"key": "codex-3", "rank": float64(3), "state": "rejected", "reason": "denied <model>\nsecond line"},
		{"key": "claude", "rank": float64(1), "state": ""},
	}
	assertConsoleRowFields(t, data.Accounts, want)
	if data.Error == nil || *data.Error != *c.loginError {
		t.Fatal("login failure missing", data.Error)
	}
	for _, secret := range []string{"fake-access", "fake-refresh", "signature"} {
		if strings.Contains(text, secret) {
			t.Fatal("credential exposed", secret)
		}
	}
	checkAccountRowAssets(t, h)
	checkAccountRowWrites(t, h)
}

func assertConsoleRowFields(t *testing.T, rows, want []consoleRow) {
	if len(rows) != len(want) {
		t.Fatal("row count", rows)
	}
	for i, fields := range want {
		for key, value := range fields {
			if rows[i][key] != value {
				t.Fatalf("row %d %s: %v want %v", i, key, rows[i][key], value)
			}
		}
	}
}

func checkAccountRowAssets(t *testing.T, h http.Handler) {
	requireConsoleText(t, servedConsoleText(t, h, "/settings/accounts"), "/static/console.js")
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views,
		"if (tab==='accounts') body=accountGroups(data)", "data.accounts.filter(a=>a.provider===provider)",
		"accounts.map(accountRow)", "${a.rank}. ${esc(a.name||a.key)}", "${accountBadge(a)}",
		"const attrs=`data-provider=\"${esc(a.provider)}\" data-account=\"${esc(a.key)}\"`", "${a.account_id?esc(a.account_id)+' · ':''}", "${a.plan?`<p>플랜 ${esc(a.plan)}", "${a.subscription_status?' · '+esc(a.subscription_status):''}", "토큰 만료 ${esc(stamp(a.expires_at))}", "다음 사용 때 갱신", "!tokenAt.startsWith('0001')", "<tr ${attrs} tabindex=\"0\" aria-roledescription=\"드래그로 순서 변경 · Alt+↑↓\">",
		"${a.subscription_until?`<p class=", "(시작일 기준 매월)", "Date.parse(a.subscription_until)<=Date.now()", "${expired?'warning':''}", "구독 만료 ${esc(stamp(a.subscription_until))}",
		"a.state==='active'?'사용 중'", "한도 소진", "stamp(a.until)", "a.state==='rejected'", "a.reason.split('\\n')[0]", "'대기'",
		"actionButton('연결 해제','provider-disconnect',attrs+' class=\"btn-danger\"')", "actionButton('계정 추가','provider-connect'",
		"data.login_error?.provider===provider", "role=\"alert\"", "esc(error.message)", "stamp(error.at)", "esc(a.error)")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "JSON.stringify(data)", "{handle:'.provider-table tr[data-account]',skip:'button,a',item:'tr[data-account]',list:'tbody',drop:accountDropped}",
		"[...d.list.querySelectorAll('tr[data-account]')].map(row=>row.dataset.account)", "post('/provider/order',{provider,accounts})", "await refresh(true)",
		"event.altKey && ['ArrowUp','ArrowDown'].includes(event.key)", "accountDropped({entry:row,list:row.parentElement},true)",
		"post('/provider/disconnect',{provider:button.dataset.provider,account:button.dataset.account})",
		"post('/provider/connect',{provider:button.dataset.provider})", "state.loginPending=loginMark(state.settings,button.dataset.provider)",
		"state.loginPending && loginDone(data)", "action==='accounts-refresh'")
	requireConsoleText(t, servedConsoleText(t, h, "/static/console.css"), ".warning{color:var(--warn)}")
}

func checkAccountRowWrites(t *testing.T, h http.Handler) {
	// The up/down buttons use the selected key, not the duplicate display name.
	for _, keys := range [][]string{{"codex-2", "codex", "codex-3"}, {"codex", "codex-2", "codex-3"}} {
		body, _ := json.Marshal(consoleRow{"provider": "codex", "accounts": keys})
		if r := consolePost(h, "/provider/order", string(body)); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		rows := consoleRows(t, h, "/api/settings")
		for i, key := range keys {
			if rows[i]["key"] != key || rows[i]["rank"] != float64(i+1) {
				t.Fatal("button order not applied", rows)
			}
		}
	}
	if r := consolePost(h, "/provider/order", `{"provider":"codex","accounts":["same@example.invalid"]}`); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/provider/disconnect", `{"provider":"codex"}`); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/provider/disconnect", `{"provider":"codex","account":"codex-2"}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	rows := consoleRows(t, h, "/api/settings")
	if len(rows) != 3 || rows[0]["key"] != "codex" || rows[1]["key"] != "codex-3" {
		t.Fatal("wrong same-name account removed", rows)
	}
	// Existing route test injects the async login and checks success/conflict/error.
	t.Run("add-account", TestConsoleProviderConnectAddsAccount)
}

func TestConsoleAccountQuotaCards(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	modelCalls := 0
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		modelCalls++
		return consoleModelList{}, nil
	}
	consoleAccountFile(t, dir, "codex", "codex", "same@example.invalid", "one")
	consoleAccountFile(t, dir, "codex", "codex-2", "same@example.invalid", "two")
	consoleAccountFile(t, dir, "claude", "claude", "other@example.invalid", "three")
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	at := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{}`, store.Usage{Input: 100, CachedInput: 80, Output: 7}, at); err != nil {
		t.Fatal(err)
	}
	for key, percent := range map[string]float64{"codex": 88, "codex-2": 42, "claude": 12} {
		q := store.Quota{Plan: key + "-plan", Windows: []store.QuotaWindow{{Label: "1주", UsedPercent: percent, ResetsAt: at.Add(time.Hour)}}}
		if err := s.SaveQuota(context.Background(), key, q, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveQuotaError(context.Background(), "codex-2", "quota unavailable <test>", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, ".theora", "data", "accounts.state")
	checkQuotaSelections(t, h, statePath)
	if r := consolePost(h, "/provider/order", `{"provider":"codex","accounts":["codex-2","codex"]}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if err := writeAccountState(statePath, accountsState{}); err != nil {
		t.Fatal(err)
	}
	rows := consoleRows(t, h, "/api/quotas")
	if quotaRowChoice(rows, "codex") != "codex" || rows[0]["rank"] != float64(1) {
		t.Fatal("exact key selection or priority incorrect", rows)
	}
	if quotaRowChoice(nil, "codex") != "" {
		t.Fatal("empty quota selection")
	}
	if modelCalls != 0 {
		t.Fatal("quota changes queried models", modelCalls)
	}
	checkQuotaCardAssets(t, h)
	usage := servedConsoleText(t, h, "/api/usage?by=goal")
	var data struct{ Total consoleRow }
	if err := json.Unmarshal([]byte(usage), &data); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(data.Total, consoleRow{"id": "", "runs": float64(1), "failed": float64(0), "input": float64(100), "cached": float64(80), "uncached": float64(20), "output": float64(7)}) {
		t.Fatal("runs totals changed", data.Total)
	}
	checkQuotaChangedPath(t, h, c)
}

func checkQuotaSelections(t *testing.T, h http.Handler, statePath string) {
	for _, tc := range []struct{ active, provider, want string }{
		{"codex-2", "codex", "codex"}, {"", "codex-2", "codex-2"}, {"", "codex", "codex"}, {"codex-2", "claude", "claude"}, {"", "missing", "codex"},
	} {
		state := accountsState{Accounts: map[string]accountState{}}
		if tc.active != "" {
			state.Accounts[tc.active] = accountState{State: "active"}
		}
		if err := writeAccountState(statePath, state); err != nil {
			t.Fatal(err)
		}
		rows := consoleRows(t, h, "/api/quotas")
		if key := quotaRowChoice(rows, tc.provider); key != tc.want {
			t.Fatal("active/fallback", key, tc.want)
		}
		assertQuotaObservations(t, rows)
	}
}

func assertQuotaObservations(t *testing.T, rows []consoleRow) {
	if len(rows) != 4 || rows[0]["key"] != "codex" || rows[1]["key"] != "codex-2" || rows[0]["name"] != rows[1]["name"] {
		t.Fatal(rows)
	}
	if rows[1]["error"] != "quota unavailable <test>" || rows[1]["plan"] != "codex-2-plan" {
		t.Fatal("last-good quota or error missing", rows[1])
	}
	for i, percent := range []float64{88, 42, 12} {
		windows := rows[i]["windows"].([]any)
		if len(windows) != 1 || windows[0].(map[string]any)["used_percent"] != percent {
			t.Fatal("quota assigned to wrong account", rows)
		}
	}
}

// Assert the selection contract using real API rows; served JS is checked below.
func quotaRowChoice(rows []consoleRow, provider string) string {
	for _, row := range rows {
		if row["key"] == provider {
			return row["key"].(string)
		}
	}
	var first consoleRow
	for _, row := range rows {
		if row["provider"] != provider {
			continue
		}
		if first == nil {
			first = row
		}
		if row["connected"] == true && row["state"] == "active" {
			return row["key"].(string)
		}
	}
	if first != nil {
		return first["key"].(string)
	}
	if len(rows) > 0 {
		return rows[0]["key"].(string)
	}
	return ""
}

func checkQuotaCardAssets(t *testing.T, h http.Handler) {
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "rows.filter(q=>q.provider===choice)", "exact || accounts.find(q=>q.connected && q.state==='active') || accounts[0] || rows[0]",
		"data-quota=\"${esc(q.key)}\"", "${q.rank}. ${esc(quotaName(q.name,q.key)||'계정 '+q.rank)}", "accountBadge({...q,reason:quotaName(q.reason)})", "quotaWindows(q)", "quotaName(q.plan)", "quotaCredits(q.credits)", "relative(q.observed_at)", "quotaName(q.error)", "quotaCells(q,credits)")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "V.quotaChoice(state.quotas,state.quota)", "V.quotaName(q.name,q.key)", "V.providerName(q.provider)",
		"sort((a,b)=>a.rank-b.rank).map(row=>V.quotaDetails(row,q.key))", "$('page-summary').textContent=V.usageSummary(data.total)", "accountQuotas()",
		"'/api/usage?by='+state.usage", "quota.dataset.quota", "remember('quota',state.quota)",
		"new EventSource('/events')", "events.addEventListener('changed',refreshSignal)", "events.addEventListener('engine',refreshSignal)",
		"get('/api/snapshot'),get('/api/quotas')", "await view(serial)", "async function refresh(reloadSettings=false)",
		"if (!state.settings || state.settingsDirty || state.loginPending)")
	if strings.Contains(js, "if (!state.settings || route==='/settings'") {
		t.Fatal("routine change fetches model settings")
	}
}

// Static control-flow checks are paired with the API write/completion tests
// above, per the no-JavaScript-runtime test contract. They pin the lifetimes
// that allow a newer SSE request to finish an interrupted settings refresh.
func TestConsoleAccountRefreshState(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	js := servedConsoleText(t, h, "/static/console.js")
	refresh := consoleTextSection(t, js, "async function refresh(", "async function openTask(")
	requireConsoleSequence(t, refresh,
		"if(reloadSettings){state.settingsDirty=true;state.settingsSerial++;}", "const serial=++state.serial;",
		"await Promise.all", "if (serial!==state.serial) return;", "await view(serial)")
	if strings.Contains(refresh, "state.settingsDirty=false") {
		t.Fatal("snapshot or discarded request cleared the settings obligation")
	}
	view := consoleTextSection(t, js, "if (!state.settings || state.settingsDirty || state.loginPending)", "function roleEffort(")
	requireConsoleSequence(t, view,
		"if(state.settingsBusy || state.dragging)return;", "state.settingsBusy=true;", "const settingsSerial=state.settingsSerial;",
		"await get('/api/settings')", "if(settingsSerial!==state.settingsSerial)return;", "state.settings=data;",
		"if(screen==='settings')paintSettings(data);", "state.settingsDirty=false;", "finally", "state.settingsBusy=false;",
		"if(settingsSerial!==state.settingsSerial || (state.loginPending && serial!==state.serial))refresh();")
	if strings.Contains(view, "if (serial!==state.serial) return;") {
		t.Fatal("ordinary snapshot wake invalidated the settings response")
	}
	if strings.Count(view, "state.settingsDirty=false") != 1 {
		t.Fatal("settings obligation must be cleared only after applying the latest response")
	}
	write := consoleTextSection(t, js, "async function writeAction(", "async function sendAction(")
	requireConsoleSequence(t, write,
		"if(action==='provider-connect' && state.loginPending){if(!$('toasts').querySelector('[data-toast-key=\"login\"]'))toast('로그인이 진행 중이다','info');return;}",
		"if(state.writeBusy)return;", "window.open('about:blank'", "state.loginPending=loginMark(state.settings,button.dataset.provider)",
		"await sendAction(action,button)", "await refresh(action.startsWith('provider-')||action.startsWith('telegram-')||action.startsWith('judge-'))")
	// Reordering/deleting a key while the login is pending is not completion.
	// Only a newly added key of that provider or a new failure ends observation.
	done := consoleTextSection(t, js, "function loginDone(", "async function refresh(")
	requireConsoleText(t, done,
		"a.provider===pending.provider && !pending.keys.includes(a.key)",
		"data.login_error?.provider===pending.provider && JSON.stringify(data.login_error)!==pending.error")
	if strings.Contains(done, "loginMark(data)") {
		t.Fatal("unrelated account order changes must not end login observation")
	}
}

func consoleTextSection(t *testing.T, text, start, end string) string {
	first := strings.Index(text, start)
	if first < 0 {
		t.Fatal("missing section", start)
	}
	last := strings.Index(text[first:], end)
	if last < 0 {
		t.Fatal("missing section end", end)
	}
	return text[first : first+last]
}

func requireConsoleSequence(t *testing.T, text string, parts ...string) {
	for _, part := range parts {
		index := strings.Index(text, part)
		if index < 0 {
			t.Fatalf("missing or out-of-order asset statement %q", part)
		}
		text = text[index+len(part):]
	}
}

type consoleStreamEnd struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w consoleStreamEnd) Flush() { w.ResponseRecorder.Flush(); w.cancel() }

func checkQuotaChangedPath(t *testing.T, h http.Handler, c *consoleControl) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := consoleStreamEnd{httptest.NewRecorder(), cancel}
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/events", nil).WithContext(ctx))
	if out.Code != 200 || out.Header().Get("Content-Type") != "text/event-stream" || !strings.Contains(out.Body.String(), "event: changed\ndata:\n\n") {
		t.Fatal("changed stream", out.Code, out.Body)
	}
	modelCalls := 0
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		modelCalls++
		return consoleModelList{}, nil
	}
	consoleRows(t, h, "/api/quotas")
	if modelCalls != 0 {
		t.Fatal("changed quota read called settings models")
	}
	consoleRows(t, h, "/api/settings")
	if modelCalls != 0 {
		t.Fatal("settings read queried models")
	}
	servedConsoleText(t, h, "/api/settings/models")
	if modelCalls != 3 {
		t.Fatal("model counter does not observe model candidates", modelCalls)
	}
}
