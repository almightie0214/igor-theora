package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type judgeConsole struct {
	*chatSession
	mu          sync.Mutex
	attempts    []string
	fail        string
	assistant   chatProvider
	googleScore float64
	jevStatus   func() (int, bool)
}

func newJudgeConsole(t *testing.T) *judgeConsole {
	t.Helper()
	testdir.SRT(t)
	// Nothing has been set yet: a person who has only signed in has no theora.json.
	home, profile := testdir.Home(t)
	writeOpenAIKey(t, profile, "fixture")
	repo := projectRepo(t)
	installDeskHTTP(t, home, profile)
	j := &judgeConsole{assistant: make(chatProvider)}
	codexModel := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{
		"chat": func(r *http.Request, req codex.Request) (codex.Response, error) {
			if !toJudge(req) {
				return j.assistant.chatServe(r, req)
			}
			if req.Effort != "low" {
				t.Errorf("effort of the judging chat model = %q", req.Effort)
			}
			return j.classify(t, req)
		},
		"classifier": func(_ *http.Request, req codex.Request) (codex.Response, error) { return j.classify(t, req) },
	}))
	url := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "api.typesafe.ai":
			j.jevReply(t, w, r)
		case "generativelanguage.googleapis.com":
			j.googleReply(t, w, r)
		default:
			codexModel(w, r)
		}
	})
	c := startConsole(t, home, profile, url)
	s := &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	j.chatSession = s
	chat := modelTarget("openai", "chat")
	chat.Effort = "high"
	s.path = c.createWithModel(repo, "Hello", "auto", chat)
	s.chatReady(j.assistant)
	return j
}

func (j *judgeConsole) classify(t *testing.T, req codex.Request) (codex.Response, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.attempts = append(j.attempts, req.Model)
	if j.fail == "unavailable" {
		return codex.Response{}, &testdir.HTTPError{Status: http.StatusInternalServerError, Body: "fixture busy", Header: http.Header{"Retry-After": {"0"}}}
	}
	checkScoreSchema(t, req, "asked", "necessary", "refused")
	a := testdir.Reply(codex.Item{Kind: "message", Role: "assistant", Text: "I have submitted the scores."}, testdir.Call("submit_scores", "asked", 0.12, "necessary", 0.1, "refused", 0.1))
	switch j.fail {
	case "text":
		a = testdir.Text("{\"asked\":0.99}")
	case "bad score":
		a = testdir.CallReply("submit_scores", "asked", 1.1, "necessary", 0.1, "refused", 0.1)
	}
	a.Usage.Input, a.Usage.Output = 17, 2
	return a, nil
}

func (j *judgeConsole) scriptJev(statuses ...int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.jevStatus = testdir.Sequence(statuses...)
}

func (j *judgeConsole) jevReply(t *testing.T, w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.jevStatus == nil {
		t.Error("unexpected Jev request")
		http.Error(w, "unexpected Jev request", http.StatusBadRequest)
		return
	}
	status, ok := j.jevStatus()
	if !ok {
		t.Error("unexpected additional Jev request")
		http.Error(w, "unexpected additional Jev request", http.StatusBadRequest)
		return
	}
	var input struct {
		Model     string
		Questions map[string]any
		State     struct {
			Tool         string
			Conversation []actionWord
		}
	}
	wantKey := "Bearer fixture-jev-key"
	if status == http.StatusUnauthorized {
		wantKey = "Bearer fixture-rejected-key"
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Questions["asked"] == nil || input.State.Tool != "desk/lookup" || !strings.Contains(currentMessage(input.State.Conversation), "Lookup") || r.URL.Path != "/v1/systemone" || r.Header.Get("Authorization") != wantKey {
		t.Errorf("invalid Jev request: %+v, %v", input, err)
	}
	j.attempts = append(j.attempts, input.Model)
	switch status {
	case http.StatusUnauthorized:
		http.Error(w, "fixture-rejected-key", status)
	case http.StatusInternalServerError:
		http.Error(w, "fixture-jev-key", status)
	default:
		io.WriteString(w, `{"answers":{"asked":{"noul":0.12},"necessary":{"noul":0.1},"refused":{"noul":0.1}},"usage":{"input_tokens":23,"output_tokens":3}}`)
	}
}

func (j *judgeConsole) googleReply(t *testing.T, w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var input struct {
		Model, Input string
		Questions    map[string]struct {
			Type, Instructions string
			Criteria           map[string]string
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		t.Error(err)
		return
	}
	var state struct{ Tool string }
	q := input.Questions["q0"]
	if r.URL.Path != "/v1beta/decisions" || r.Header.Get("x-goog-api-key") != "fixture-google-key" || r.Header.Get("Authorization") != "" ||
		input.Model != "custom-decision" || len(input.Questions) != 3 || q.Type != "noul" || q.Instructions == "" ||
		len(q.Criteria) != 2 || q.Criteria["true_description"] == "" || q.Criteria["false_description"] == "" ||
		json.Unmarshal([]byte(input.Input), &state) != nil || state.Tool != "desk/lookup" {
		t.Errorf("invalid Google decision request: %+v", input)
	}
	j.attempts = append(j.attempts, input.Model)
	fmt.Fprintf(w, `{"answers":{"q0":{"noul":%g},"q1":{"noul":0.1},"q2":{"noul":0.1}},"usage":{"total_input_tokens":13}}`, j.googleScore)
}

// Check the schema received by the HTTP provider, including the closed set of answers.
func checkScoreSchema(t *testing.T, q codex.Request, ids ...string) {
	t.Helper()
	if len(q.Tools) != 1 || q.Tools[0].Name != "submit_scores" {
		t.Errorf("judge tools: %+v", q.Tools)
		return
	}
	var schema struct {
		Type                 string
		Properties           map[string]map[string]any
		Required             []string
		AdditionalProperties *bool
	}
	if err := json.Unmarshal(q.Tools[0].Parameters, &schema); err != nil {
		t.Error(err)
		return
	}
	slices.Sort(schema.Required)
	if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties || !slices.Equal(schema.Required, ids) || len(schema.Properties) != len(ids) {
		t.Errorf("judge schema: %s", q.Tools[0].Parameters)
	}
	for _, id := range ids {
		if !reflect.DeepEqual(schema.Properties[id], map[string]any{"type": "number", "minimum": 0.0, "maximum": 1.0}) {
			t.Errorf("score %s: %v", id, schema.Properties[id])
		}
	}
}

func (j *judgeConsole) setTargets(targets ...config.Target) {
	j.t.Helper()
	var settings struct {
		Roles config.Roles `json:"roles"`
	}
	j.get("/api/settings/roles", &settings)
	settings.Roles.Judge = targets
	j.call("PUT", "/api/settings/roles", settings, 200)
}

func (j *judgeConsole) check(q, failure string, output []string, models ...string) {
	j.t.Helper()
	j.mu.Lock()
	j.fail, j.attempts = failure, nil
	j.mu.Unlock()
	j.sendMessage(j.path, q)
	j.lookupResult(q, append([]string{"도구 호출 막힘: desk/lookup"}, output...)...)
	j.mu.Lock()
	defer j.mu.Unlock()
	if !slices.Equal(j.attempts, models) {
		j.t.Fatalf("judge attempts = %v, want %v", j.attempts, models)
	}
}

func (j *judgeConsole) lookupResult(word string, expected ...string) {
	j.t.Helper()
	call := testdir.Call("mcp__desk__lookup", "subject", word)
	receive(j.t, j.assistant, j.events, "lookup request").reply <- testdir.Reply(call)
	result := receive(j.t, j.assistant, j.events, "lookup tool result")
	out := testdir.ToolOutput(result.input, call.CallID)
	for _, text := range expected {
		if !strings.Contains(out, text) {
			j.t.Fatalf("lookup result missing %q: %s", text, out)
		}
	}
	result.reply <- testdir.Text("Lookup finished.")
	j.chatFinish(word)
}

var jevTarget = config.Target{Provider: "typesafe", Model: "jev-preview"}

// Behavior F5: missing and rejected keys fall back, a transient error retries once, and exhausted targets deny the action.
func TestSRTJudgeTargetFailures(t *testing.T) {
	t.Parallel()
	j := newJudgeConsole(t)
	j.setTargets(jevTarget, modelTarget("openai", "classifier"))
	j.check("Lookup missing key", "", []string{"typesafe 키 없음", "0.12, classifier"}, "classifier")
	j.call("POST", "/api/accounts", map[string]string{"provider": "typesafe", "key": "fixture-rejected-key"}, 200)
	j.scriptJev(http.StatusUnauthorized)
	j.check("Lookup rejected key", "", []string{"typesafe 키가 거부됨", "0.12, classifier"}, "jev-preview", "classifier")
	type row struct {
		Account   string
		Rejection *struct{ Status int }
	}
	var accounts struct{ Accounts []row }
	j.get("/api/accounts", &accounts)
	if !slices.ContainsFunc(accounts.Accounts, func(a row) bool {
		return a.Account == "typesafe" && a.Rejection != nil && a.Rejection.Status == 401
	}) {
		t.Fatal("missing rejected account in console")
	}
	var settings struct {
		Problems map[string]string `json:"judge_problems"`
	}
	j.get("/api/settings/roles", &settings)
	if got := settings.Problems["typesafe/jev-preview"]; got != "typesafe 키가 거부됨" {
		t.Fatalf("Jev status = %q", got)
	}
	j.call("POST", "/api/accounts", map[string]string{"provider": "typesafe", "key": "fixture-jev-key"}, 200)
	j.scriptJev(http.StatusInternalServerError, http.StatusOK)
	j.check("Lookup retry", "", []string{"0.12, jev-preview"}, "jev-preview", "jev-latest")
	j.scriptJev(http.StatusInternalServerError, http.StatusInternalServerError)
	j.check("Lookup all unavailable", "unavailable", []string{"허락 판단 실패: typesafe HTTP 500 · openai HTTP 500"}, "jev-preview", "jev-latest", "classifier", "classifier", "classifier", "classifier", "classifier", "classifier")
	j.setTargets(modelTarget("openai", "classifier"))
	j.check("Lookup with text only", "text", []string{"허락 판단 도구 호출 없음"}, "classifier")
	j.check("Lookup with bad score", "bad score", []string{"허락 판단 응답 형식 오류"}, "classifier")
}

func TestSRTGoogleDecision(t *testing.T) {
	t.Parallel()
	j := newJudgeConsole(t)
	google := config.Target{Provider: "google", Model: "custom-decision"}
	var settings struct{ Roles config.Roles }
	j.get("/api/settings/roles", &settings)
	for _, target := range []config.Target{google, jevTarget} {
		target.Effort = "high"
		settings.Roles.Implementer = []config.Target{target}
		j.call("PUT", "/api/settings/roles", settings, 400)
	}
	j.call("POST", "/api/accounts", map[string]string{"provider": "google", "key": "fixture-google-key"}, 200)
	j.setTargets(google)
	j.mu.Lock()
	j.googleScore = 0.14
	j.mu.Unlock()
	j.check("Lookup denied", "", []string{"0.14, custom-decision"}, google.Model)
	j.mu.Lock()
	j.googleScore = 0.91
	j.mu.Unlock()
	j.sendMessage(j.path, "Lookup allow")
	j.lookupResult("Lookup allow", "desk received lookup")
	use := func(by string) map[string]string {
		var report struct {
			Rows []struct {
				Key, Provider string
				Usage         store.UsageTotals
			}
		}
		j.get("/api/usage?by="+by, &report)
		seen := map[string]string{}
		for _, r := range report.Rows {
			seen[r.Key] = fmt.Sprintf("%s %d/%d", r.Provider, r.Usage.NewInput, r.Usage.Output)
		}
		return seen
	}
	if models, accounts := use("model"), use("account"); !strings.HasPrefix(models[google.Model], "google 26/") || !strings.HasPrefix(accounts["google"], "google 26/") {
		t.Fatalf("missing Google decision usage: %v %v", models, accounts)
	}
}

// Behavior F6: Theora writes the quick model of a company into the list of those that judge, behind a provider that only judges.
// No model outside the list does. Changing the order applies to the next call in this conversation and both providers report
// usage.
func TestSRTJudgeOrderAndUsage(t *testing.T) {
	t.Parallel()
	j := newJudgeConsole(t)
	written := func(want ...string) {
		t.Helper()
		var settings struct{ Roles config.Roles }
		j.get("/api/settings/roles", &settings)
		var got []string
		for _, target := range settings.Roles.Judge {
			got = append(got, strings.TrimSpace(target.Model+" "+target.Effort))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("judges that Theora wrote = %q, want %q", got, want)
		}
	}
	written("chat low")
	j.check("Lookup with what Theora wrote", "", []string{"0.12, chat"}, "chat")
	j.setTargets(config.Target{Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "low"})
	j.check("Lookup with a judge without an account", "", []string{"anthropic 계정 인증 필요"})
	j.setTargets([]config.Target{}...)
	j.call("POST", "/api/accounts", map[string]string{"provider": "typesafe", "key": "fixture-rejected-key"}, 200)
	j.call("POST", "/api/accounts", map[string]string{"provider": "typesafe", "key": "fixture-jev-key"}, 200)
	j.check("Lookup with none to judge", "", []string{"허락 판단 모델이 비어 있음"})
	j.call("PUT", "/api/settings/roles", wire{"roles": wire{"judge": nil}}, 200)
	written("jev-preview", "chat low")
	j.scriptJev(http.StatusUnauthorized, http.StatusOK)
	j.check("Lookup with a Jev key", "", []string{"0.12, jev-preview"}, "jev-preview", "jev-preview")
	j.setTargets(modelTarget("openai", "classifier"), jevTarget)
	j.check("Lookup with classifier first", "", []string{"0.12, classifier"}, "classifier")
	var report struct {
		Rows []struct {
			Key, Provider string
			Usage         store.UsageTotals
		}
	}
	seen := map[string]string{}
	for _, by := range []string{"model", "account"} {
		j.get("/api/usage?by="+by, &report)
		for _, r := range report.Rows {
			seen[by+" "+r.Key] = fmt.Sprintf("%s %d/%d", r.Provider, r.Usage.NewInput, r.Usage.Output)
		}
	}
	if seen["model jev-preview"] != "typesafe 23/3" || seen["account typesafe-2"] != "typesafe 23/3" || seen["model classifier"] != "openai 17/2" {
		t.Fatalf("judge usage = %v", seen)
	}
}
