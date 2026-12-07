package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// cliStep is one provider request a test expects, in order: method and credential, and the answer.
type cliStep struct {
	want  string
	reply func(w http.ResponseWriter)
	body  []byte
}

type cliSteps struct {
	t     *testing.T
	mu    sync.Mutex
	steps []*cliStep
	next  int
}

func (s *cliSteps) add(want string, reply func(http.ResponseWriter)) *cliStep {
	step := &cliStep{want: want, reply: reply}
	s.steps = append(s.steps, step)
	return step
}

func (s *cliSteps) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && !strings.HasSuffix(r.URL.Path, "/wham/usage") {
		http.NotFound(w, r) // model lists: the settings give every context window
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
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
	testdir.SRT(t) // the second run starts the implementer's worker under srt
	c := newTaskCLI(t)
	id := c.add()
	const targets = `[{"provider":"codex","model":"m","effort":"high","context_window":100000},{"provider":"claude","model":"next","effort":"low","context_window":100000}]`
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
	s := &cliSteps{t: t}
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
		`{"type":"response.completed","response":{"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":40},"output_tokens":5}}}`))
	pinned := s.add(codex+"B", cliStatus(429, `{"error":{"code":"usage_limit_reached"}}`))
	s.add("GET chatgpt.com B", cliStatus(200, `{"rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":3600,"reset_at":`+past+`}}}`))
	moved := s.add(codex+"A", cliStream(`{"type":"response.failed","response":{"error":{"code":"insufficient_quota","message":"no credit"},"usage":{"input_tokens":7,"output_tokens":0}}}`))
	fallback := s.add(claude+"C", cliStatus(401, "denied"))
	c.fails("blocked", "run", id)
	s.done()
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
			`{"type":"response.completed","response":{"usage":{"input_tokens":50,"output_tokens":1}}}`)(w)
	})
	implementer := s.add(codex+"A", cliStatus(429, `{"error":{"code":"usage_limit_reached"}}`, full(reset)...))
	// The implementer needs the worker, so this run is the installed command.
	run := cliCommand(t.Context(), t, installed(t, "console-test"), "", append(placeEnv(c.home, c.profile), "THEORA_TEST_CLI_MODEL="+url), "run", id)
	if out, err := run.CombinedOutput(); err == nil || !strings.Contains(string(out), "blocked") {
		t.Fatalf("run 2: %v: %s", err, out)
	}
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
				Account       string
				Input, Output int
			}
		}
	}
	api.getJSON("/api/usage", &report)
	got := map[string]int{}
	for _, r := range report.Rows {
		for _, d := range r.Details {
			if r.ID == id {
				got[d.Account] += d.Input
			}
		}
	}
	if len(got) != 2 || got["codex"] != 7 || got["codex-2"] != 150 {
		t.Fatalf("usage by account %v", got)
	}
}
