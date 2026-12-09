package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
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
	profile  string
	mu       sync.Mutex
	attempts []string
	fail     string
}

func newJudgeConsole(t *testing.T) *judgeConsole {
	t.Helper()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	roles := allRoles(modelTarget("codex", "chat"))
	testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), map[string]any{"roles": map[string][]config.Target{"orchestrator": roles.Orchestrator, "implementer": roles.Implementer, "reviewer": roles.Reviewer, "assistant": roles.Assistant}})
	installDeskHTTP(t, profile)
	j := &judgeConsole{profile: profile}
	url := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) { j.reply(t, w, r) })
	c := startConsole(t, home, profile, url)
	c.call("PUT", "/api/conversations/mode", map[string]string{"mode": "auto"}, 200)
	s := &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	j.chatSession = s
	s.path = c.createConversation(repo, "Hello")
	s.chatFinish("Hello")
	return j
}

func (j *judgeConsole) reply(t *testing.T, w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if r.Host == "api.typesafe.ai" {
		j.jevReply(t, w, r)
		return
	}
	req, err := testdir.ReadModelRequest(r)
	if err != nil {
		t.Error(err)
		http.Error(w, "model request", 400)
		return
	}
	if req.Model != "chat" {
		j.attempts = append(j.attempts, req.Model)
		if j.fail == "unavailable" {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "fixture busy", 500)
			return
		}
		checkScoreSchema(t, req, "asked")
		a := testdir.Reply(codex.Item{Kind: "message", Role: "assistant", Text: "I have submitted the scores."}, testdir.Call("submit_scores", "asked", 0.12))
		switch j.fail {
		case "text":
			a = testdir.Text(`{"asked":0.99}`)
		case "bad score":
			a = testdir.CallReply("submit_scores", "asked", 1.1)
		}
		a.Usage.Input, a.Usage.Output = 17, 2
		testdir.WriteModelResponse(t, w, a)
		return
	}
	last := testdir.LastItem(req)
	switch {
	case last.Kind == "function_call_output":
		testdir.WriteModelResponse(t, w, testdir.Text(last.Output))
	case strings.HasPrefix(last.Text, "Lookup"):
		testdir.WriteModelResponse(t, w, testdir.CallReply("mcp__desk__lookup", "subject", last.Text))
	default:
		testdir.WriteModelResponse(t, w, testdir.Text("Ready."))
	}
}

func (j *judgeConsole) jevReply(t *testing.T, w http.ResponseWriter, r *http.Request) {
	var input struct {
		Model     string
		Questions map[string]any
		State     struct{ Request, Tool string }
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Questions["asked"] == nil || input.State.Tool != "desk/lookup" || !strings.Contains(input.State.Request, "Lookup") || r.URL.Path != "/v1/systemone" || r.Header.Get("Authorization") != "Bearer fixture-jev-key" {
		t.Errorf("invalid Jev request: %+v, %v", input, err)
	}
	j.attempts = append(j.attempts, input.Model)
	switch {
	case j.fail == "auth":
		http.Error(w, "fixture-jev-key", 401)
	case j.fail == "unavailable" || j.fail == "retry" && input.Model != "jev-latest":
		http.Error(w, "fixture-jev-key", 500)
	default:
		io.WriteString(w, `{"answers":{"asked":{"noul":0.12}},"usage":{"input_tokens":23,"output_tokens":3}}`)
	}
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
	j.chatAnswer(q, append([]string{"MCP 호출 막힘: desk/lookup"}, output...)...)
	j.mu.Lock()
	defer j.mu.Unlock()
	if !slices.Equal(j.attempts, models) {
		j.t.Fatalf("judge attempts = %v, want %v", j.attempts, models)
	}
}

var jevTarget = config.Target{Provider: "typesafe", Model: "jev-preview"}

// Behavior F5: missing and rejected keys fall back, a transient error retries once, and exhausted targets deny the action.
func TestSRTJudgeTargetFailures(t *testing.T) {
	t.Parallel()
	j := newJudgeConsole(t)
	j.setTargets(jevTarget, modelTarget("codex", "classifier"))
	j.check("Lookup missing key", "", []string{"typesafe 키 없음", "0.12, classifier"}, "classifier")
	testdir.Write(t, filepath.Join(j.profile, ".theora", "secrets", "typesafe-auth.json"), `{"api_key":"fixture-jev-key"}`)
	j.check("Lookup rejected key", "auth", []string{"typesafe 키가 거부됨", "0.12, classifier"}, "jev-preview", "classifier")
	var settings struct {
		Problems map[string]string `json:"judge_problems"`
	}
	j.get("/api/settings/roles", &settings)
	if got := settings.Problems["typesafe/jev-preview"]; got != "typesafe 키가 거부됨" {
		t.Fatalf("Jev status = %q", got)
	}
	j.check("Lookup retry", "retry", []string{"0.12, Jev"}, "jev-preview", "jev-latest")
	j.check("Lookup all unavailable", "unavailable", []string{"판정 실패: typesafe HTTP 500 · codex HTTP 500"}, "jev-preview", "jev-latest", "classifier", "classifier", "classifier", "classifier", "classifier", "classifier")
	j.setTargets(modelTarget("codex", "classifier"))
	j.check("Lookup with text only", "text", []string{"판정 도구 호출 없음"}, "classifier")
	j.check("Lookup with bad score", "bad score", []string{"판정 응답 형식 오류"}, "classifier")
}

// Behavior F6: changing the judge order applies to the next call in this conversation and both providers report usage.
func TestSRTJudgeOrderAndUsage(t *testing.T) {
	t.Parallel()
	j := newJudgeConsole(t)
	var defaults struct{ Roles config.Roles }
	j.get("/api/settings/roles", &defaults)
	if got := defaults.Roles.Judge; len(got) != 2 || got[0] != jevTarget || got[1] != (config.Target{Provider: "claude", Model: "claude-sonnet-5-5", Effort: "low"}) {
		t.Fatalf("default judges = %+v", got)
	}
	testdir.Write(t, filepath.Join(j.profile, ".theora", "secrets", "typesafe-auth.json"), `{"api_key":"fixture-jev-key"}`)
	chat := modelTarget("codex", "classifier")
	j.setTargets(jevTarget, chat)
	j.check("Lookup with Jev first", "", []string{"0.12, Jev"}, "jev-preview")
	j.setTargets(chat, jevTarget)
	j.check("Lookup with chat first", "", []string{"0.12, classifier"}, "classifier")
	j.setTargets([]config.Target{}...)
	j.check("Lookup with no targets", "", []string{"판정 실패: 판정 대상 없음"})
	var report struct {
		Rows []struct {
			Details []struct {
				Role, Model string
				Usage       store.UsageTotals
			}
		}
	}
	j.get("/api/usage", &report)
	seen := map[string]string{}
	for _, r := range report.Rows {
		for _, d := range r.Details {
			if d.Role == "judge" {
				seen[d.Model] = fmt.Sprintf("%d/%d", d.Usage.NewInput, d.Usage.Output)
			}
		}
	}
	if seen["jev-preview"] != "23/3" || seen["classifier"] != "17/2" {
		t.Fatalf("judge usage = %v", seen)
	}
}
