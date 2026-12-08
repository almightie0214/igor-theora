package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// cliStep is one provider request a test expects, in order: method and credential, and the answer.
type cliStep struct {
	want  string
	reply func(w http.ResponseWriter)
	body  []byte
}

type cliSteps struct {
	memoAttempts chan struct{}
	window       atomic.Int32
	t            *testing.T
	mu           sync.Mutex
	steps        []*cliStep
	next         int
}

func (s *cliSteps) add(want string, reply func(http.ResponseWriter)) *cliStep {
	step := &cliStep{want: want, reply: reply}
	s.steps = append(s.steps, step)
	return step
}

func (s *cliSteps) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && !strings.HasSuffix(r.URL.Path, "/wham/usage") {
		fmt.Fprintf(w, `{"models":[{"slug":"m","context_window":%d}]}`, s.window.Load())
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	if s.memoReply(w, body) {
		return
	}
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") + r.Header.Get("x-api-key")
	got := r.Method + " " + r.Host + " " + key
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next == len(s.steps) || s.steps[s.next].want != got {
		s.t.Errorf("unexpected request %d: %s", s.next+1, got)
		http.Error(w, "unexpected", http.StatusBadRequest)
		return
	}
	step := s.steps[s.next]
	s.next++
	step.body = body
	step.reply(w)
}

// The prefetched memo overflows, refreshes the model window, and retries in round one.
func (s *cliSteps) memoReply(w http.ResponseWriter, body []byte) bool {
	var request struct{ Input []json.RawMessage }
	if json.Unmarshal(body, &request) != nil || len(request.Input) == 0 || !bytes.Contains(request.Input[len(request.Input)-1], []byte("작업 메모를 JSON")) {
		return false
	}
	if s.window.CompareAndSwap(100, 200) {
		s.memoAttempts <- struct{}{}
		cliStatus(400, `{"error":{"code":"context_length_exceeded","message":"input exceeds the context window"}}`)(w)
		return true
	}
	const memo = `{"plan":"finish the piece","remaining":[],"findings":[],"blockers":[],"discarded":[],"decisions":[],"title":"planning","decision":"continue","history":"started the task","instructions":[]}`
	cliStream(fmt.Sprintf(`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}}`, memo),
		`{"type":"response.completed","response":{"usage":{"input_tokens":10,"input_tokens_details":{"cached_tokens":5},"output_tokens":1}}}`)(w)
	close(s.memoAttempts)
	return true
}

// key is the prompt cache key of the request this step answered.
func (s *cliStep) key() string {
	var body struct {
		Key string `json:"prompt_cache_key"`
	}
	json.Unmarshal(s.body, &body)
	return body.Key
}

// done checks that every expected request came.
func (s *cliSteps) done() {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next != len(s.steps) {
		s.t.Fatalf("%d of %d expected requests came; next %s", s.next, len(s.steps), s.steps[s.next].want)
	}
}

func cliStream(events ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			fmt.Fprintf(w, "data: %s\n\n", e)
		}
	}
}

func cliStatus(status int, body string, header ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

const cliDecide = `{"type":"response.output_item.done","item":{"type":"function_call","call_id":"d1","name":"decide","arguments":"{\"situation\":\"task\",\"choice\":\"continue\",\"reason\":\"requested\"}"}}`

// D38, D26, D42, D39: two codex accounts and a claude fallback target across three `theora run`s.
// A session stays on the account that answered; a full quota window, credit exhaustion, an
// unknown model and a rejected key each move the request on; a 429 that names no window makes
// theora ask the account's quota; a window past its reset time no longer blocks; a window one role
// fills is skipped by the next role of the same run; what is stored survives into the next run;
// when every account is known blocked a run ends all_blocked without asking any provider; and a
// console quota refresh stores new windows without leaking provider bodies.
func TestCLIAccountFallback(t *testing.T) {
	testdir.SRT(t) // Piece and review sessions use real workers.
	c := newTaskCLI(t)
	id := c.add()
	const targets = `[{"provider":"codex","model":"m","effort":"high"},{"provider":"claude","model":"next","effort":"low","context_window":100000}]`
	writeFile(t, filepath.Join(c.home, "config", "theora.json"), fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, targets))
	// Installed theora keeps the profile folder out of the sandbox's reach; the implementer's worker checks it.
	if err := fileio.EnsurePrivateDirectory(filepath.Join(c.profile, ".theora")); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(c.profile, ".theora", "secrets")
	expires := time.Now().Add(time.Hour).Format(time.RFC3339)
	for file, token := range map[string]string{"codex-auth": "A", "codex-auth-2": "B"} {
		writeFile(t, filepath.Join(secrets, file+".json"), fmt.Sprintf(`{"provider":"codex","access_token":%q,"refresh_token":"refresh","account_id":"acct-%s","expires_at":%q}`, token, token, expires))
	}
	writeFile(t, filepath.Join(secrets, "claude-auth.json"), `{"provider":"claude","api_key":"C"}`)
	s := &cliSteps{t: t, memoAttempts: make(chan struct{}, 1)}
	s.window.Store(100)
	var url string
	c.client, url = cliServer(t, s.serve)
	api := cliConsole(t, c.home, c.profile, url, false)
	reset := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	past := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)
	full := func(reset string) []string {
		return []string{"x-codex-primary-used-percent", "100", "x-codex-primary-window-minutes", "60", "x-codex-primary-reset-at", reset}
	}
	const codex, claude = "POST chatgpt.com ", "POST api.anthropic.com "

	// Run 1: A does not know the model, so B answers and the session stays with B. B's 429 names
	// no window, so theora asks B's quota: full, but its reset time has passed. A has no credit; the
	// claude target rejects its key.
	s.add(codex+"A", cliStatus(404, `{"error":{"code":"model_not_found"}}`))
	first := s.add(codex+"B", cliStream(`{"type":"response.output_item.done","item":{"type":"reasoning","id":"rs_1","encrypted_content":"reasoning-of-B","summary":[]}}`, cliDecide,
		`{"type":"response.completed","response":{"usage":{"input_tokens":65,"input_tokens_details":{"cached_tokens":25},"output_tokens":2}}}`))
	s.add(codex+"B", func(w http.ResponseWriter) {
		for {
			select {
			case _, open := <-s.memoAttempts:
				if open {
					continue
				}
			case <-time.After(10 * time.Second):
				t.Error("no memo attempt before propose_done")
				http.Error(w, "missing memo retry", 400)
				return
			}
			break
		}
		cliStream(
			taskCall("s", "spawn", `{"description":"check piece"}`), taskCall("w", "wait", `{}`),
			taskCall("r", "review", `{"piece":"p1","focus":"result"}`), taskCall("p", "propose_done", `{"reason":"ready"}`),
			`{"type":"response.completed","response":{"usage":{"input_tokens":25,"input_tokens_details":{"cached_tokens":10},"output_tokens":2}}}`)(w)
	})
	initial, resumed, replacement := s.pieceRepairs()
	pinned := s.add(codex+"B", cliStatus(429, `{"error":{"code":"usage_limit_reached"}}`))
	s.add("GET chatgpt.com B", cliStatus(200, `{"rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":3600,"reset_at":`+past+`}}}`))
	moved := s.add(codex+"A", cliStream(`{"type":"response.failed","response":{"error":{"code":"insufficient_quota","message":"no credit"},"usage":{"input_tokens":7,"output_tokens":0}}}`))
	fallback := s.add(claude+"C", cliStatus(401, "denied"))
	runBlocked := func() {
		t.Helper()
		run := cliCommand(t.Context(), t, installed(t, "console-test"), "", append(placeEnv(c.home, c.profile), "THEORA_TEST_CLI_MODEL="+url), "run", id)
		if out, err := run.CombinedOutput(); err == nil || !strings.Contains(string(out), "blocked") {
			t.Fatalf("run: %v: %s", err, out)
		}
	}
	runBlocked()
	s.done()
	if initial.key() == "" || resumed.key() != initial.key() || replacement.key() == initial.key() || replacement.key() == "" {
		t.Fatal("expected the first gate fix to resume p1 and the second unsuccessful repair to replace its session")
	}
	c.cliSameSession(first.body, pinned.body, moved.body)
	if !bytes.Contains(fallback.body, []byte(`"model":"next"`)) || !bytes.Contains(fallback.body, []byte(`"effort":"low"`)) {
		t.Fatalf("fallback target request %s", fallback.body)
	}

	// Run 2: B is past its reset, so the orchestrator stays on B. B's answer reports its window
	// full; the implementer the orchestrator starts skips B without a request and tries A again,
	// whose 429 fills A's window. C's stored rejection skips C.
	s.add(codex+"B", func(w http.ResponseWriter) {
		h := full(reset)
		for i := 0; i < len(h); i += 2 {
			w.Header().Set(h[i], h[i+1])
		}
		cliStream(`{"type":"response.output_item.done","item":{"type":"function_call","call_id":"s1","name":"spawn","arguments":"{\"description\":\"piece\"}"}}`,
			`{"type":"response.output_item.done","item":{"type":"function_call","call_id":"w1","name":"wait","arguments":"{}"}}`,
			`{"type":"response.completed","response":{"usage":{"input_tokens":50,"input_tokens_details":{"cached_tokens":10},"output_tokens":1}}}`)(w)
	})
	implementer := s.add(codex+"A", cliStatus(429, `{"error":{"code":"usage_limit_reached"}}`, full(reset)...))
	runBlocked()
	s.done()
	// Not the orchestrator: another session, without the orchestrator's tools.
	if bytes.Contains(implementer.body, []byte(first.key())) || bytes.Contains(implementer.body, []byte(`"name":"spawn"`)) {
		t.Fatalf("implementer request %s", implementer.body)
	}

	// Run 3: every account is known blocked, so no provider is asked.
	c.fails("blocked", "run", id)
	s.done()
	c.checkQuotaRefresh(s, api, reset)
	c.cliAccountUsage(api, id)
	c.checkTaskUsage(api, id)
}

func taskCall(id, name, args string) string {
	return fmt.Sprintf(`{"type":"response.output_item.done","item":{"type":"function_call","call_id":%q,"name":%q,"arguments":%q}}`, id, name, args)
}

func (s *cliSteps) report(args string, input, cached, output int) *cliStep {
	return s.add("POST chatgpt.com A", cliStream(taskCall("report", "report", args),
		fmt.Sprintf(`{"type":"response.completed","response":{"usage":{"input_tokens":%d,"input_tokens_details":{"cached_tokens":%d},"output_tokens":%d}}}`, input, cached, output)))
}

// All repairs take place in round two, while the piece keeps its original id.
func (s *cliSteps) pieceRepairs() (initial, resumed, replacement *cliStep) {
	initial = s.report(`{"status":"done","summary":"ready"}`, 11, 6, 1)
	s.report(`{"findings":[]}`, 30, 15, 3)
	s.report(`{"findings":[{"number":7,"location":"result","observation":"read result: missing","expected":"ready"}]}`, 50, 10, 2)
	s.add("POST chatgpt.com B", cliStream(
		taskCall("f", "fix", `{"piece":"p1","findings":[7]}`), taskCall("wf", "wait", `{"piece":"p1"}`),
		taskCall("r1", "review", `{"piece":"p1","focus":"result"}`), taskCall("w1", "wait", `{"piece":"p1"}`),
		taskCall("r2", "review", `{"piece":"p1","focus":"result"}`), taskCall("w2", "wait", `{"piece":"p1"}`),
		`{"type":"response.completed","response":{"usage":{"input_tokens":9,"input_tokens_details":{"cached_tokens":2},"output_tokens":1}}}`))
	resumed = s.report(`{"status":"done","summary":"fixed","dispositions":[{"number":7,"action":"fixed","reason":"checked output","cause":"wrong output default"}]}`, 12, 4, 1)
	s.report(`{"checks":[{"number":7,"closed":true,"reason":"checked the default"}]}`, 14, 3, 2)
	s.report(`{"findings":[{"number":8,"reraises":7,"location":"result","observation":"still missing","expected":"ready"}]}`, 16, 4, 3)
	s.report(`{"status":"done","summary":"checked","dispositions":[{"number":8,"action":"rejected","reason":"result was ready"}]}`, 18, 5, 4)
	s.report(`{"findings":[{"number":9,"reraises":8,"location":"result","observation":"still missing","expected":"ready"}]}`, 20, 6, 5)
	replacement = s.report(`{"status":"done","summary":"checked again","dispositions":[{"number":9,"action":"rejected","reason":"observed the required result"}]}`, 22, 7, 6)
	return initial, resumed, replacement
}

// checkQuotaRefresh: the console refresh stores new windows and reports a refusal without its body.
func (c *taskCLI) checkQuotaRefresh(s *cliSteps, api *consoleTest, reset string) {
	t := c.t
	t.Helper()
	// The console refresh asks each account's quota in order; a refusal is reported without its body.
	s.add("GET chatgpt.com A", cliStatus(200, `{"rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":3600,"reset_at":`+reset+`}}}`))
	s.add("GET chatgpt.com B", cliStatus(403, `{"private_key":"leaked-value"}`))
	var refreshed struct{ Errors map[string]string }
	if err := json.Unmarshal([]byte(api.check("POST", "/api/accounts/refresh", "", "", nil, 200)), &refreshed); err != nil {
		t.Fatal(err)
	}
	s.done()
	if len(refreshed.Errors) != 1 || refreshed.Errors["codex-2"] != "한도 조회 거부됨 · HTTP 403" {
		t.Fatal(refreshed.Errors)
	}
	var accounts []struct {
		Account string
		State   struct {
			Status int `json:"rejected_status"`
		}
		Windows []struct {
			Remaining *float64 `json:"remaining_percent"`
			ResetsAt  *string  `json:"resets_at"`
		}
	}
	api.getJSON("/api/accounts", &accounts)
	got := map[string]string{}
	for _, a := range accounts {
		got[a.Account] = fmt.Sprint(a.State.Status)
		for _, w := range a.Windows {
			if w.Remaining != nil && w.ResetsAt != nil {
				got[a.Account] += fmt.Sprintf(" %v%%", *w.Remaining)
			}
		}
	}
	if fmt.Sprint(got) != "map[claude:401 codex:0 0% codex-2:0 0%]" {
		t.Fatalf("accounts %v", got)
	}
}

// D42, D38: requests of one session share the cache key and the fixed prefix, and encrypted
// reasoning goes back only to the account that made it.
func (c *taskCLI) cliSameSession(first, pinned, moved []byte) {
	t := c.t
	t.Helper()
	var a, b, m struct {
		Key   string            `json:"prompt_cache_key"`
		Input []json.RawMessage `json:"input"`
	}
	if json.Unmarshal(first, &a) != nil || json.Unmarshal(pinned, &b) != nil || json.Unmarshal(moved, &m) != nil {
		t.Fatal("request bodies")
	}
	if a.Key == "" || b.Key != a.Key || m.Key != a.Key || len(b.Input) <= len(a.Input) {
		t.Fatalf("cache keys %q %q %q", a.Key, b.Key, m.Key)
	}
	for i := range a.Input {
		if !bytes.Equal(a.Input[i], b.Input[i]) {
			t.Fatalf("changed prefix at %d: %s -> %s", i, a.Input[i], b.Input[i])
		}
	}
	if !bytes.Contains(pinned, []byte("reasoning-of-B")) || bytes.Contains(moved, []byte("reasoning-of-B")) || !bytes.Contains(moved, []byte(`"call_id":"d1"`)) {
		t.Fatalf("reasoning: pinned %s, moved %s", pinned, moved)
	}
}

// D39: the usage report counts the failed attempt on A beside the answers.
func (c *taskCLI) cliAccountUsage(api *consoleTest, id string) {
	t := c.t
	t.Helper()
	var report struct {
		Rows []struct {
			ID      string
			Details []struct {
				Account string
				Usage   store.UsageTotals
			}
		}
	}
	api.getJSON("/api/usage", &report)
	got := map[string]int64{}
	for _, r := range report.Rows {
		for _, d := range r.Details {
			if r.ID == id {
				got[d.Account] += d.Usage.NewInput
			}
		}
	}
	if len(got) != 2 || got["codex"] != 140 || got["codex-2"] != 107 {
		t.Fatalf("usage by account %v", got)
	}
}

func (c *taskCLI) checkTaskUsage(api *consoleTest, id string) {
	t := c.t
	t.Helper()
	type entry struct{ Usage store.UsageTotals }
	var d struct {
		Summary        entry
		Pieces, Rounds []entry
		Roles          []store.RoleUsage
	}
	api.getJSON("/api/tasks/"+id, &d)
	check := func(scope string, u store.UsageTotals, fresh, cached, out, unknown int64, pct float64) {
		t.Helper()
		want := store.UsageTotals{NewInput: fresh, CachedInput: cached, Output: out, CacheUnknown: unknown, CachePercent: new(pct)}
		if !reflect.DeepEqual(u, want) {
			t.Fatalf("%s usage %+v, percent %v; want %+v, percent %v", scope, u, u.CachePercent, want, pct)
		}
	}
	if len(d.Pieces) != 2 || len(d.Rounds) != 2 || len(d.Roles) != 3 {
		t.Fatalf("task detail %+v", d)
	}
	check("p1", d.Pieces[0].Usage, 93, 50, 25, 0, 100.0*50/143)
	check("round 1", d.Rounds[0].Usage, 120, 71, 11, 0, 100.0*71/191)
	check("round 2", d.Rounds[1].Usage, 127, 41, 23, 1, 100.0*41/161)
	check("task", d.Summary.Usage, 247, 112, 34, 1, 100.0*112/352)
	var report struct {
		Total store.UsageTotals
		Rows  []entry
	}
	api.getJSON("/api/usage", &report)
	if len(report.Rows) != 1 || !reflect.DeepEqual(report.Total, d.Summary.Usage) || !reflect.DeepEqual(report.Rows[0].Usage, report.Total) {
		t.Fatalf("usage report %+v, task usage %+v", report, d.Summary.Usage)
	}
	roles := map[string]store.UsageTotals{}
	for _, r := range d.Roles {
		roles[r.Role] = r.Usage
	}
	check("orchestrator", roles["orchestrator"], 114, 52, 7, 1, 100.0*52/159)
	check("implementer", roles["implementer"], 41, 22, 12, 0, 100.0*22/63)
	check("reviewer", roles["reviewer"], 92, 38, 15, 0, 100.0*38/130)
	status := c.command("status", id)
	for _, want := range []string{"Task  새 입력 247 · 출력 34 · 캐시 32% · 캐시 모름 1건",
		"orchestrator  새 입력 114 · 출력 7 · 캐시 33% · 캐시 모름 1건",
		"reviewer  새 입력 92 · 출력 15 · 캐시 29%", "implementer  새 입력 41 · 출력 12 · 캐시 35%"} {
		if !strings.Contains(status, want) {
			t.Fatalf("missing %q in %s", want, status)
		}
	}
	if out := c.command("status"); !strings.Contains(out, "새 입력 247 · 출력 34 · 캐시 32% · 캐시 모름 1건") {
		t.Fatal(out)
	}
}
