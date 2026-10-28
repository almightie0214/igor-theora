package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

func TestAgentLoop(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"LoopEndsOnSubmitAndIgnoresLaterCalls", checkLoopEndsOnSubmitAndIgnoresLaterCalls},
		{"TerminalConversationCanStartNextRound", checkTerminalConversationCanStartNextRound},
		{"IncompleteConversationDropsUnexecutedCalls", checkIncompleteConversationDropsUnexecutedCalls},
		{"EventsRetainRawResponseAndSinkFailure", checkEventsRetainRawResponseAndSinkFailure},
		{"assistant exposure", checkAssistantExposure},
		{"delegate calls", checkDelegateCalls},
		{"join notices", checkJoinNotices},
		{"join errors", checkJoinErrors},
		{"close before temp removal", checkCloseBeforeTempRemoval},
		{"lane summary bounds", checkLaneSummaryBounds},
		{"cache records", checkCacheRecord},
		{"batch result counts", checkBatchResultCounts},
		{"tool refresh", checkToolRefresh},
		{"continuation frame", checkContinuationFrame},
		{"changed reads", checkChangedReads},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkDelegateCalls(t *testing.T) {
	valid := `{"lanes":[{"paths":["a"],"brief":"change a"},{"paths":["b"],"brief":"change b"}]}`
	failure := errors.New("start lane failed")
	for _, tc := range []struct {
		name, args, output string
		cause              error
		invoked            bool
	}{
		{"started", valid, "lane runs 12 and 13", nil, true},
		{"empty result", valid, "", nil, true},
		{"refused", valid, "tool_error: overlapping paths", nil, true},
		{"failed", valid, "", failure, true},
		{"bad arguments", `{}`, `tool_error: missing argument "lanes"`, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("delegate", tc.args), call("write_file", `{"path":"parent","content":"done"}`)), response(roleEnd("implementer")))
			invoked := false
			s.Delegate = func(ctx context.Context, lanes []Lane) (string, error) {
				invoked = true
				want := []Lane{{Paths: []string{"a"}, Brief: "change a"}, {Paths: []string{"b"}, Brief: "change b"}}
				if ctx.Err() != nil || !reflect.DeepEqual(lanes, want) {
					t.Fatalf("lanes=%+v ctx=%v", lanes, ctx.Err())
				}
				return tc.output, tc.cause
			}
			r, err := Run(t.Context(), s)
			loopEqual(t, invoked, tc.invoked)
			if tc.cause != nil {
				assertFailure(t, err, "internal_error")
				if !errors.Is(err, failure) || len(p.requests) != 1 {
					t.Fatalf("result=%s requests=%d err=%v", r.Kind, len(p.requests), err)
				}
				if _, err := os.Stat(filepath.Join(s.Worktree, "parent")); !os.IsNotExist(err) {
					t.Fatalf("write after failed delegate: %v", err)
				}
				return
			}
			if err != nil || r.Kind != "submit" || len(p.requests) != 2 {
				t.Fatalf("result=%s requests=%d err=%v", r.Kind, len(p.requests), err)
			}
			loopEqual(t, skillOutput(t, p.requests[1].Items, "delegate"), tc.output)
			data, err := os.ReadFile(filepath.Join(s.Worktree, "parent"))
			if err != nil || string(data) != "done" {
				t.Fatalf("parent did not continue: %q %v", data, err)
			}
			found := false
			for _, tool := range p.requests[0].Tools {
				found = found || tool.Name == "delegate"
			}
			loopEqual(t, found, true)
		})
	}
}

func checkJoinNotices(t *testing.T) {
	for _, terminal := range []codex.Item{roleEnd("implementer"), call("ask_user", `{"question":"decide"}`)} {
		t.Run(terminal.Name, func(t *testing.T) {
			s, p := testSpec(t, response(terminal, call("write_file", `{"path":"ignored","content":"bad"}`)), response(terminal))
			joins, checks := 0, 0
			notice := "## lane 1 run 12\nsubmitted\nlane summary"
			s.Join = func(context.Context) (string, error) {
				joins++
				if joins == 1 {
					return notice, nil
				}
				return "", nil
			}
			s.CheckSubmit = func() error {
				checks++
				if joins != 2 {
					t.Fatal("submit checked before joining")
				}
				return nil
			}
			r, err := Run(t.Context(), s)
			if terminal.Name == "ask_user" {
				assertFailure(t, err, "needs_input")
			} else if err != nil || checks != 1 {
				t.Fatalf("checks=%d err=%v", checks, err)
			}
			if r.Kind != terminal.Name || joins != 2 || len(p.requests) != 2 {
				t.Fatalf("result=%s joins=%d requests=%d", r.Kind, joins, len(p.requests))
			}
			loopEqual(t, skillOutput(t, p.requests[1].Items, terminal.Name), notice)
			assertAnsweredCalls(t, p.requests[1].Items)
			if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
				t.Fatalf("trailing call executed: %v", err)
			}
		})
	}
}

func checkJoinErrors(t *testing.T) {
	for _, kind := range []string{"duration", "parent", "internal"} {
		t.Run(kind, func(t *testing.T) {
			s, p := testSpec(t, response(roleEnd("implementer")))
			s.Limits.MaxRunDuration = time.Minute
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()
			failure := errors.New("join failed")
			s.Join = func(ctx context.Context) (string, error) {
				switch kind {
				case "duration":
					s.Clock.(*fixedClock).advance(time.Minute)
				case "parent":
					cancel()
				default:
					return "joined report before failure", failure
				}
				<-ctx.Done()
				return "", ctx.Err()
			}
			r, err := Run(parent, s)
			want := map[string]string{"duration": "budget_exhausted", "parent": "interrupted", "internal": "internal_error"}[kind]
			assertFailure(t, err, want)
			var runErr *RunError
			errors.As(err, &runErr)
			if kind == "duration" && runErr.Budget != "limit" || kind == "internal" && !errors.Is(err, failure) {
				t.Fatal(err)
			}
			if r.Kind != "" || len(p.requests) != 1 || kind == "internal" && !strings.Contains(skillOutput(t, r.Conversation.Items, "submit"), "joined report before failure") {
				t.Fatalf("accepted terminal or lost report after join error: %+v", r)
			}
		})
	}
}

func checkCloseBeforeTempRemoval(t *testing.T) {
	for _, kind := range []string{"submit", "provider", "cancel", "prepare"} {
		t.Run(kind, func(t *testing.T) {
			s, p := testSpec(t, response(roleEnd("implementer")))
			s.TempDir = filepath.Join(t.TempDir(), "run")
			marker := filepath.Join(s.TempDir, "lane", "marker")
			putSkillText(t, marker, "still here")
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()
			var loopCtx context.Context
			s.Provider = designStreamProvider(func(ctx context.Context, req codex.Request) (codex.Response, error) {
				loopCtx = ctx
				return p.Complete(ctx, req)
			})
			switch kind {
			case "provider":
				p.err = codex.ErrProviderUnavailable
			case "cancel":
				p.before = cancel
			case "prepare":
				s.Provider = nil
			}
			closed := 0
			s.Close = func() {
				closed++
				if loopCtx != nil && loopCtx.Err() == nil {
					t.Error("loop context not canceled before Close")
				}
				if data, err := os.ReadFile(marker); err != nil || string(data) != "still here" {
					t.Errorf("temporary files removed before Close: %q %v", data, err)
				}
			}
			_, err := Run(parent, s)
			want := map[string]string{"provider": "provider_unavailable", "cancel": "interrupted", "prepare": "internal_error"}[kind]
			if want != "" {
				assertFailure(t, err, want)
			} else if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(s.TempDir); !os.IsNotExist(err) || closed != 1 {
				t.Fatalf("Close count=%d temp stat=%v", closed, err)
			}
		})
	}
}

func cacheEvent(t *testing.T, payload json.RawMessage) (cacheRecord, bool) {
	var value struct{ Cache json.RawMessage }
	var record cacheRecord
	var fields map[string]json.RawMessage
	loopEqual(t, json.Unmarshal(payload, &value), nil)
	loopEqual(t, json.Unmarshal(value.Cache, &record), nil)
	loopEqual(t, json.Unmarshal(value.Cache, &fields), nil)
	return record, fields["Result"] != nil
}

func checkCacheRecord(t *testing.T) {
	for _, tc := range []struct {
		name, primeTTL, secondTTL   string
		primeModel, secondModel     string
		primeAccount, secondAccount string
		primeInput, cached          int
		gap                         time.Duration
		want                        *cacheRecord
	}{
		{"break unknown", "1h", "1h", "m", "m", "a", "a", 5000, 10, time.Minute, &cacheRecord{Result: "unknown", GapSeconds: 60, TTL: "1h", PrevInput: 5000}},
		{"break inside five minutes", "1h", "1h", "m", "m", "a", "a", 5000, 0, 0, &cacheRecord{Result: "unknown", TTL: "1h", PrevInput: 5000}},
		{"break five to sixty minutes", "1h", "1h", "m", "m", "a", "a", 5000, 0, 10 * time.Minute, &cacheRecord{Result: "gap_5_60", GapSeconds: 600, TTL: "1h", PrevInput: 5000}},
		{"break after sixty minutes", "1h", "1h", "m", "m", "a", "a", 5000, 0, 61 * time.Minute, &cacheRecord{Result: "gap_60", GapSeconds: 3660, TTL: "1h", PrevInput: 5000}},
		{"break on model change", "1h", "1h", "m", "n", "a", "a", 5000, 0, time.Minute, &cacheRecord{Result: "target", GapSeconds: 60, TTL: "1h", PrevInput: 5000}},
		{"break on account change", "1h", "1h", "m", "m", "a", "b", 5000, 0, time.Minute, &cacheRecord{Result: "target", GapSeconds: 60, TTL: "1h", PrevInput: 5000}},
		{"hit five to sixty minutes", "1h", "1h", "m", "m", "a", "a", 5000, 4999, 10 * time.Minute, &cacheRecord{Result: "hit_5_60", GapSeconds: 600, TTL: "1h", PrevInput: 5000}},
		{"hit after sixty minutes", "1h", "1h", "m", "m", "a", "a", 5000, 4999, 61 * time.Minute, &cacheRecord{Result: "hit_60", GapSeconds: 3660, TTL: "1h", PrevInput: 5000}},
		{"hit inside five minutes", "1h", "1h", "m", "m", "a", "a", 5000, 4999, time.Minute, &cacheRecord{GapSeconds: 60, TTL: "1h", PrevInput: 5000}},
		{"small previous input", "1h", "1h", "m", "m", "a", "a", 4095, 0, 10 * time.Minute, nil},
		{"changed cache time to five minutes", "1h", "5m", "m", "m", "a", "a", 5000, 0, time.Minute, nil},
		{"changed cache time to one hour", "5m", "1h", "m", "m", "a", "a", 5000, 0, time.Minute, nil},
		{"absent cache time", "", "", "m", "m", "a", "a", 5000, 0, time.Minute, &cacheRecord{Result: "unknown", GapSeconds: 60, PrevInput: 5000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("list_dir", `{"path":"."}`)), response(roleEnd("implementer")))
			clock := s.Clock.(*fixedClock)
			s.Provider = cacheProvider(t, p, cacheCase{
				primeTTL: tc.primeTTL, secondTTL: tc.secondTTL, primeModel: tc.primeModel, secondModel: tc.secondModel,
				primeAccount: tc.primeAccount, secondAccount: tc.secondAccount, primeInput: tc.primeInput, cached: tc.cached,
			})
			var payloads []json.RawMessage
			s.Sink = func(kind string, data json.RawMessage) error {
				if kind == ToolResult && len(payloads) == 1 {
					clock.advance(tc.gap)
				}
				if kind == ModelResponse {
					payloads = append(payloads, append(json.RawMessage(nil), data...))
				}
				return nil
			}
			_, err := Run(t.Context(), s)
			loopEqual(t, err, nil)
			loopEqual(t, len(payloads), 2)
			first, judged := cacheEvent(t, payloads[0])
			loopEqual(t, []any{judged, first.Add}, []any{false, map[string]int{"input": tc.primeInput, "cached": tc.primeInput - 5, "write": 5}})
			second, judged := cacheEvent(t, payloads[1])
			want := cacheRecord{Add: map[string]int{"input": tc.primeInput, "cached": tc.cached, "write": 0}}
			if tc.want != nil {
				want = *tc.want
				want.Add = map[string]int{"input": tc.primeInput, "cached": tc.cached, "write": 0}
				if want.Result != "" && !strings.HasPrefix(want.Result, "hit_") {
					want.Add["reinput"] = tc.primeInput - tc.cached
				}
			}
			if judged != (tc.want != nil) || !reflect.DeepEqual(second, want) {
				t.Fatalf("second response: %s; want %+v", payloads[1], want)
			}
		})
	}
	t.Run("prefix reasons", func(t *testing.T) {
		packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
		answer := codex.Item{Kind: "message", Role: "assistant", Text: "answer"}
		base := codex.Request{Instructions: "contract", Tools: []codex.ToolSpec{{Name: "read_file"}}, Items: []codex.Item{packet, answer}}
		at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
		prev := cacheNext(base, at, codex.Response{Provider: "claude", Model: "m", Account: "a", CacheTTL: "1h", Usage: codex.Usage{Input: 5000}})
		ref := prev
		ref.sent = at.Add(9 * time.Minute)
		prev.refresh = &ref
		// Identical items isolate instruction and tool changes as prefix-break causes.
		for _, changed := range []codex.Request{
			{Instructions: "amended", Tools: base.Tools, Items: base.Items},
			{Instructions: "contract", Tools: []codex.ToolSpec{{Name: "edit_file"}}, Items: base.Items},
			{Instructions: "contract", Tools: base.Tools, Items: []codex.Item{packet, {Kind: "message", Role: "assistant", Text: "other"}}},
		} {
			record, judged := prev.judge(changed, at.Add(time.Minute), codex.Response{Provider: "claude", Model: "m", Account: "a", CacheTTL: "1h"})
			loopEqual(t, []any{judged, record.Result}, []any{true, "prefix"})
			loopEqual(t, prev.keptTokens(changed, at.Add(10*time.Minute), codex.Response{Provider: "claude", Model: "m", Account: "a", CacheTTL: "5m", Usage: codex.Usage{CachedInput: 5000}}), 0)
		}
		appended := codex.Request{Instructions: base.Instructions, Tools: base.Tools, Items: append(append([]codex.Item(nil), base.Items...), codex.Item{Kind: "function_call_output", CallID: "x", Output: "out"})}
		loopEqual(t, prev.kept(appended), len(base.Items))
		record, judged := prev.judge(appended, at.Add(time.Minute), codex.Response{Provider: "claude", Model: "m", Account: "a", CacheTTL: "1h"})
		loopEqual(t, []any{judged, record.Result}, []any{true, "unknown"})
	})
	t.Run("checkpoint between responses", func(t *testing.T) { checkCacheAcrossCompaction(t, loopContext(t)) })
}

type cacheCase struct {
	primeTTL, secondTTL         string
	primeModel, secondModel     string
	primeAccount, secondAccount string
	primeInput, cached          int
}

func cacheProvider(t *testing.T, p *queuedProvider, tc cacheCase) Provider {
	calls := 0
	return measuredProvider(func(req codex.Request) codex.Response {
		calls++
		r, err := p.Complete(t.Context(), req)
		loopEqual(t, err, nil)
		if calls == 1 {
			r.Provider, r.Model, r.Account, r.CacheTTL = "claude", tc.primeModel, tc.primeAccount, tc.primeTTL
			r.Usage = codex.Usage{Input: tc.primeInput, CachedInput: tc.primeInput - 5, CacheWrite5m: 2, CacheWrite1h: 3}
			return r
		}
		r.Provider, r.Model, r.Account, r.CacheTTL = "claude", tc.secondModel, tc.secondAccount, tc.secondTTL
		r.Usage = codex.Usage{Input: tc.primeInput, CachedInput: tc.cached}
		return r
	})
}

// A large checkpoint input with the same cache time exposes an accidental checkpoint basis.
func checkCacheAcrossCompaction(t *testing.T, ctx context.Context) {
	s, _ := compactionSpec(t, 500000, 700000)
	s.Prior.CharsPerToken = 0
	x := &toolRefreshTrial{mode: "delegate", clock: &toolClock{armed: make(chan toolAlarm, 16)}, signal: make(chan string, 16)}
	s.Clock, s.Sink = x.clock, x.sink
	s.Delegate = func(ctx context.Context, _ []Lane) (string, error) {
		_, err := x.block(ctx)
		return strings.Repeat("x", 20000), err
	}
	tail, prevInput := -1, 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		var r codex.Response
		switch {
		case req.Refresh:
			return x.complete(ctx, req)
		case CheckpointRequest(req):
			r = deltaResponse(`{"notes":["summary"]}`)
			r.CacheTTL, r.Usage = "1h", codex.Usage{Input: 5000, CachedInput: 5000}
			x.clock.advance(10 * time.Minute)
		case tail < 0:
			tail = 0
			r = response(codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("a", 289000)}, call("delegate", `{"lanes":[{"paths":["a"],"brief":"change"}]}`))
			r.CacheTTL, r.Usage = "1h", codex.Usage{Input: requestChars(req) / 4}
			r.Usage.CachedInput, prevInput = r.Usage.Input, r.Usage.Input
			x.clock.advance(30 * time.Second)
		case tail == 0:
			tail = 1
			return codex.Response{}, &codex.ErrWindowTooSmall{Provider: "claude", Model: "small", ContextTokens: 600000}
		default:
			r = response(call("submit", `{"summary":"done","tests_run":[]}`))
			r.CacheTTL, r.Usage = "1h", codex.Usage{Input: requestChars(req) / 4, CachedInput: prevInput / 4}
		}
		r.Provider, r.Model, r.Account = "claude", "actual", "account"
		return r, nil
	})
	_, err := Run(ctx, s)
	loopEqual(t, err, nil)
	loopEqual(t, x.refresh, 1)
	judged, cached := []*cacheRecord{}, 0
	for _, event := range x.events {
		if event.Kind != ModelResponse {
			continue
		}
		var value struct{ Cache *cacheRecord }
		loopEqual(t, json.Unmarshal([]byte(event.Payload), &value), nil)
		if value.Cache != nil {
			cached = value.Cache.Add["cached"]
			_, credited := value.Cache.Add["ka_kept_tokens"]
			loopEqual(t, credited, false)
			value.Cache.Add = nil
		}
		judged = append(judged, value.Cache)
	}
	loopEqual(t, cached, prevInput/4)
	want := []*cacheRecord{{}, {}, nil, {Result: "compaction", GapSeconds: 880, TTL: "1h", PrevInput: prevInput}}
	loopEqual(t, judged, want)
}

func checkBatchResultCounts(t *testing.T) {
	s, p := testSpec(t,
		response(call("read_file", `{"paths":["a","missing"]}`), call("edit_file", `{"edits":[{"path":"gi","old":"none","new":"x"},{"path":"a","old":"one","new":"two"}]}`)),
		response(call("read_file", `{"path":"a"}`)),
		response(roleEnd("implementer")),
	)
	for path, text := range map[string]string{"a": "one\n", "gi": "two\n"} {
		putSkillText(t, filepath.Join(s.Worktree, path), text)
	}
	var results []map[string]json.RawMessage
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind != ToolResult {
			return nil
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return err
		}
		results = append(results, fields)
		return nil
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit" {
		t.Fatalf("result=%s err=%v", r.Kind, err)
	}
	loopEqual(t, len(results), 4)
	for i, want := range []string{"2,1", "2,1"} {
		loopEqual(t, string(results[i]["items"])+","+string(results[i]["failed"]), want)
	}
	if results[2]["items"] != nil || results[2]["failed"] != nil {
		t.Fatalf("single call recorded batch counts: %s", results[2])
	}
	for _, key := range []string{"type", "call_id", "output"} {
		if results[0][key] == nil {
			t.Fatalf("batch result lost %s: %s", key, results[0])
		}
	}
	for _, items := range [][]codex.Item{r.Conversation.Items, p.requests[2].Items} {
		for _, item := range items {
			if strings.Contains(item.Output, "\"items\"") || strings.Contains(item.Output, "\"failed\"") {
				t.Fatalf("counts reached the model: %q", item.Output)
			}
		}
	}
}

func checkLaneSummaryBounds(t *testing.T) {
	for _, tc := range []struct {
		name string
		lane bool
		size int
	}{
		{"lane oversized", true, 2001},
		{"lane boundary", true, 2000},
		{"parent unrestricted", false, 2001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := Submit{Summary: "done\n" + strings.Repeat("界", tc.size-5), TestsRun: []string{}}
			if tc.lane {
				value.Adjacent = []Adjacent{{File: "ignored", Rule: "ignored"}}
			}
			raw, err := json.Marshal(value)
			loopEqual(t, err, nil)
			s, p := testSpec(t, response(call("submit", string(raw))), response(roleEnd("implementer")))
			s.Lane = tc.lane
			if tc.lane {
				s.RoundMessage = "# Findings\n1. parent finding"
			}
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "submit" {
				t.Fatalf("result=%s err=%v", r.Kind, err)
			}
			if tc.lane && tc.size > 2000 {
				if len(p.requests) != 2 || !strings.HasPrefix(skillOutput(t, p.requests[1].Items, "submit"), "submit rejected: lane summary") {
					t.Fatal("oversized summary was not rejected")
				}
			} else if len(p.requests) != 1 || r.Submit.Summary != value.Summary {
				t.Fatalf("valid summary not accepted: requests=%d", len(p.requests))
			}
		})
	}
}

func checkLoopEndsOnSubmitAndIgnoresLaterCalls(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":["go test"]}`), call("write_file", `{"path":"bad","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || r.Submit.Summary != "done" || len(p.requests) != 1 {
		t.Fatalf("result=%+v error=%v", r, err)
	}
	loopEqual(t, len(r.Conversation.Items), 3)
}

func checkTerminalConversationCanStartNextRound(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`), call("write_file", `{"path":"ignored","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	loopEqual(t, err, nil)
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
		t.Fatal("later tool executed")
	}
	p := &queuedProvider{responses: []codex.Response{response(call("submit", `{"summary":"done again","tests_run":[]}`))}}
	s.Provider = p
	s.Prior = &r.Conversation
	s.RoundMessage = BuildRoundMessage(2, "gate failed", nil)
	_, err = Run(context.Background(), s)
	loopEqual(t, err, nil)
	assertAnsweredCalls(t, p.requests[0].Items)
}

func checkIncompleteConversationDropsUnexecutedCalls(t *testing.T) {
	t.Parallel()
	partial := response(call("write_file", `{"path":"ignored","content":"bad"}`), codex.Item{Kind: "message", Role: "assistant", Text: "partial answer"})
	partial.Status = "incomplete"
	s, p := testSpec(t, partial, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	_, err := Run(context.Background(), s)
	loopEqual(t, err, nil)
	assertAnsweredCalls(t, p.requests[1].Items)
	for _, item := range p.requests[1].Items {
		if item.Text == "partial answer" {
			t.Fatal("partial answer retained")
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
		t.Fatal("incomplete tool executed")
	}
}

func checkEventsRetainRawResponseAndSinkFailure(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`), call("list_dir", `{"path":"."}`)))
	var kinds []string
	var raw codex.Response
	s.Sink = func(kind string, payload json.RawMessage) error {
		kinds = append(kinds, kind)
		if kind == ModelResponse {
			return json.Unmarshal(payload, &raw)
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || len(raw.Items) != 2 || len(r.Conversation.Items) != 3 {
		t.Fatalf("%+v raw=%+v error=%v", r, raw, err)
	}
	loopEqual(t, strings.Join(kinds, ","), "model_request,model_response,tool_call,tool_result")
	s, p := testSpec(t, response())
	failure := errors.New("event sink unavailable")
	s.Sink = func(string, json.RawMessage) error { return failure }
	_, err = Run(context.Background(), s)
	assertFailure(t, err, "internal_error")
	loopEqual(t, errors.Is(err, failure), true)
	loopEqual(t, len(p.requests), 0)
}

// Multiple contexts and concurrent Now calls are required by the tool worker;
// the single-deadline fixedClock deliberately does not model that boundary.
type toolClock struct {
	mu     sync.Mutex
	at     time.Time
	timers []toolAlarm
	armed  chan toolAlarm
}

type toolAlarm struct {
	at     time.Time
	ctx    context.Context
	cancel context.CancelFunc
}

func (c *toolClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *toolClock) WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	c.mu.Lock()
	a := toolAlarm{at: c.at.Add(d), ctx: ctx, cancel: cancel}
	c.timers = append(c.timers, a)
	if d <= 0 {
		cancel()
	}
	c.mu.Unlock()
	if d < time.Hour {
		c.armed <- a
	}
	return ctx, cancel
}

func (c *toolClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
	for _, a := range c.timers {
		if !c.at.Before(a.at) {
			a.cancel()
		}
	}
}

func (c *toolClock) next(ctx context.Context) (toolAlarm, error) {
	select {
	case a := <-c.armed:
		return a, nil
	case <-ctx.Done():
		return toolAlarm{}, ctx.Err()
	}
}

type toolRefreshTrial struct {
	mode          string
	clock         *toolClock
	events        []EventRecord
	requests      []codex.Request
	main, refresh int
	signal        chan string
	stopped       chan struct{}
	cancel        context.CancelFunc
	sinkErr       error
}

func checkToolRefresh(t *testing.T) {
	for _, mode := range []string{"cost cap", "rewrite cap", "empty usage cap", "delegate", "submit join", "ask_user join", "error", "failed", "skipped", "tool error", "inflight", "parent cancel", "ttl codex", "changed account", "empty ttl claude", "designer", "kept six minutes", "expired refresh", "empty next ttl", "one hour ttl", "model_request sink", "model_response sink", "note sink"} {
		t.Run(mode, func(t *testing.T) {
			ctx := loopContext(t)
			ctx, stop := context.WithCancel(ctx)
			defer stop()
			x := &toolRefreshTrial{mode: mode, clock: &toolClock{armed: make(chan toolAlarm, 16)}, signal: make(chan string, 16), stopped: make(chan struct{}), cancel: stop, sinkErr: errors.New("refresh sink failed")}
			s, _ := testSpec(t)
			s.Clock, s.Provider, s.Sink = x.clock, designStreamProvider(x.complete), x.sink
			s.ProviderName, s.Model, s.Effort, s.ServiceTier = map[bool]string{true: "claude", false: "codex"}[mode == "ttl codex"], "configured", "high", "priority"
			s.RunID, s.CacheKey, s.Fallback = "run", "cache", []codex.Target{{Provider: "codex", Model: "fallback"}}
			s.Limits.MaxTotalTokens = 6
			s.Delegate = func(ctx context.Context, _ []Lane) (string, error) { return x.block(ctx) }
			joined := false
			s.Join = func(ctx context.Context) (string, error) {
				if joined || !strings.HasSuffix(mode, "join") {
					return "", nil
				}
				joined = true
				return x.block(ctx)
			}
			s.RunAllow = [][]string{{"go"}}
			s.executor = &scriptedExecutor{run: func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
				out, err := x.block(ctx)
				return gate.CommandResult{Stdout: []byte(out)}, err
			}}
			if mode == "designer" {
				s.Role = "designer"
				s.Assistant = &Assistant{ProjectDir: s.Worktree, Ask: func(ctx context.Context, _ AssistantAsk) string {
					_, _ = x.block(ctx)
					return "allow"
				}}
			}
			r, err := Run(ctx, s)
			if strings.HasSuffix(mode, " sink") {
				assertFailure(t, err, "internal_error")
				if !errors.Is(err, x.sinkErr) || x.main != 1 || r.Kind != "" {
					t.Fatalf("kind=%s main=%d err=%v", r.Kind, x.main, err)
				}
				x.checkRequests(t)
				return
			}
			if failure := map[string]string{"tool error": "internal_error", "parent cancel": "interrupted"}[mode]; failure != "" {
				assertFailure(t, err, failure)
			} else if err != nil || r.Kind != map[bool]string{true: "reply", false: "submit"}[mode == "designer"] {
				t.Fatalf("kind=%s err=%v", r.Kind, err)
			}
			x.check(t, r)
		})
	}
}

func (x *toolRefreshTrial) complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	req.Items = append([]codex.Item(nil), req.Items...)
	x.requests = append(x.requests, req)
	if req.Refresh {
		x.refresh++
		if x.canceling() {
			x.signal <- "started"
			<-ctx.Done()
			close(x.stopped)
			return codex.Response{}, ctx.Err()
		}
		switch x.mode {
		case "error", "note sink":
			return codex.Response{}, errors.New("refresh unavailable")
		case "skipped":
			return codex.Response{}, codex.ErrRefreshSkipped
		}
		x.clock.advance(10 * time.Second)
		r := codex.Response{Status: "incomplete", Provider: req.Provider, Model: "actual", Account: "account", Usage: codex.Usage{Input: 5000, Output: 7, CachedInput: 4995, CacheWrite5m: 2, CacheWrite1h: 3}, Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "discard refresh"}}, Tried: []codex.Tried{{Usage: codex.Usage{Input: 999999}}}}
		switch x.mode {
		case "failed":
			r.Status, r.Error = "failed", "refresh refused"
		case "rewrite cap":
			r.Usage.CachedInput, r.Usage.CacheWrite5m, r.Usage.CacheWrite1h = 0, 5000, 0
		case "empty usage cap":
			r.Usage = codex.Usage{}
		}
		return r, nil
	}
	return x.mainResponse(), nil
}

func (x *toolRefreshTrial) mainResponse() codex.Response {
	x.main++
	r := response(call("list_dir", `{"path":"."}`))
	if x.main == 1 {
		r = response(call("delegate", `{"lanes":[{"paths":["a"],"brief":"change"}]}`))
		switch x.mode {
		case "cost cap", "ttl codex", "empty ttl claude", "designer":
			r = response(call("run", `{"argv":["go","test"]}`))
		case "submit join":
			r = response(roleEnd("implementer"))
		case "ask_user join":
			r = response(call("ask_user", `{"question":"decide"}`))
		}
	} else if x.main == 3 {
		r = response(roleEnd("implementer"))
		if x.mode == "designer" {
			r = response(roleEnd("designer"))
		}
	}
	r.Provider, r.Model, r.Account = "claude", "actual", "account"
	if strings.Contains(x.mode, "codex") {
		r.Provider = "codex"
	}
	if x.mode == "changed account" && x.main > 1 {
		r.Account = "changed"
	}
	r.Effort, r.ServiceTier, r.CacheTTL = "low", "auto", "5m"
	if x.mode == "empty ttl claude" || x.mode == "empty next ttl" && x.main > 1 {
		r.CacheTTL = ""
	}
	if x.mode == "one hour ttl" {
		r.CacheTTL = "1h"
	}
	r.Usage = codex.Usage{Input: 5000, CachedInput: 4999, Output: 1}
	x.clock.advance(30 * time.Second)
	return r
}

func (x *toolRefreshTrial) sink(kind string, data json.RawMessage) error {
	if x.mode == kind+" sink" && (kind == Note || strings.Contains(string(data), `"Refresh":true`)) {
		x.signal <- "sink"
		return x.sinkErr
	}
	x.events = append(x.events, EventRecord{Kind: kind, Payload: string(data)})
	if kind == ModelResponse && strings.Contains(string(data), `"Refresh":true`) {
		x.signal <- "response"
	}
	if kind == Note && strings.Contains(string(data), "cache") {
		x.signal <- "note"
	}
	if kind == ToolResult && x.main == 1 {
		switch x.mode {
		case "kept six minutes", "empty next ttl", "one hour ttl":
			x.clock.advance(6*time.Minute - x.clock.Now().Sub(time.Time{}))
		case "expired refresh":
			x.clock.advance(10*time.Minute - x.clock.Now().Sub(time.Time{}))
		}
	}
	if kind == ToolResult && x.canceling() {
		select {
		case <-x.stopped:
		default:
			return errors.New("tool result recorded before refresh joined")
		}
	}
	return nil
}

func (x *toolRefreshTrial) block(ctx context.Context) (string, error) {
	if x.mode == "empty ttl claude" || x.mode == "designer" {
		x.clock.advance(10 * time.Minute)
		return "tool done", nil
	}
	rounds := map[string]int{"cost cap": 12, "rewrite cap": 2, "empty usage cap": 2}[x.mode]
	if rounds == 0 {
		rounds = 1
	}
	for range rounds {
		if err := x.tick(ctx); err != nil {
			return "", err
		}
		if x.canceling() {
			if x.mode == "parent cancel" {
				x.cancel()
				return "", ctx.Err()
			}
			return "tool done", nil
		}
		if x.failed() || strings.HasSuffix(x.mode, " sink") {
			x.clock.advance(10 * time.Minute)
			return "tool done", nil
		}
	}
	if strings.HasSuffix(x.mode, " cap") {
		return "tool done", nil
	}
	// Wait for the worker's next timer so ending the tool really cancels
	// an active worker rather than racing its startup.
	if _, err := x.clock.next(ctx); err != nil {
		return "", err
	}
	if x.mode == "ttl codex" || x.mode == "changed account" {
		x.clock.advance(30 * time.Second)
	}
	if x.mode == "tool error" {
		return "", errors.New("lane tool failed")
	}
	return "tool done", nil
}

func (x *toolRefreshTrial) tick(ctx context.Context) error {
	a, err := x.clock.next(ctx)
	if err != nil {
		return err
	}
	// Timers start at request send, before the main response's 30s or the
	// refresh response's 10s elapsed time.
	want := 240 * time.Second
	if x.refresh > 0 {
		want = 260 * time.Second
	}
	if got := a.at.Sub(x.clock.Now()); got != want {
		return errors.New("refresh not scheduled from request start")
	}
	x.clock.advance(want - time.Nanosecond)
	select {
	case <-x.signal:
		return errors.New("refresh before interval")
	default:
	}
	x.clock.advance(time.Nanosecond)
	select {
	case <-x.signal:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (x *toolRefreshTrial) check(t *testing.T, r Result) {
	want, named := map[string]int{"cost cap": 11, "empty ttl claude": 0, "designer": 0}[x.mode]
	if !named {
		want = 1
	}
	loopEqual(t, x.refresh, want)
	charged := want
	if x.failed() && x.mode != "failed" || x.mode == "empty usage cap" {
		charged = 0
	}
	wantUsage := codex.Usage{Input: (x.main + charged) * 5000, Output: x.main + charged*7, CachedInput: x.main*4999 + charged*4995}
	if x.mode == "rewrite cap" {
		wantUsage.CachedInput = x.main * 4999
	}
	loopEqual(t, r.Usage, wantUsage)
	loopEqual(t, []any{r.Last.Input, r.Last.Model}, []any{5000, "actual"})
	for _, item := range r.Conversation.Items {
		loopEqual(t, item.Text == "discard refresh", false)
	}
	x.checkRequests(t)
	x.checkEvents(t, want)
}

func (x *toolRefreshTrial) checkRequests(t *testing.T) {
	if x.mode == "empty ttl claude" && len(x.clock.armed) != 0 {
		t.Fatal("empty TTL scheduled a cache refresh")
	}
	for _, req := range x.requests {
		if !req.Refresh {
			continue
		}
		first := x.requests[0]
		first.Provider, first.Model, first.Effort, first.ServiceTier = map[bool]string{true: "codex", false: "claude"}[x.mode == "ttl codex"], "actual", "low", "auto"
		first.CacheTTL = map[bool]string{true: "1h", false: "5m"}[x.mode == "one hour ttl"]
		first.Fallback, first.Refresh = nil, true
		loopEqual(t, req, first)
	}
	for _, alarm := range x.clock.timers {
		loopEqual(t, alarm.ctx.Err() != nil, true)
	}
}

func (x *toolRefreshTrial) failed() bool {
	return map[string]bool{"error": true, "failed": true, "skipped": true, "inflight": true, "parent cancel": true}[x.mode]
}

func (x *toolRefreshTrial) canceling() bool { return x.mode == "inflight" || x.mode == "parent cancel" }

func (x *toolRefreshTrial) checkEvents(t *testing.T, want int) {
	notes, results := 0, 0
	var judgments []bool
	for _, event := range x.events {
		var fields map[string]json.RawMessage
		loopEqual(t, json.Unmarshal([]byte(event.Payload), &fields), nil)
		refresh := string(fields["Refresh"]) == "true"
		if refresh {
			if results != 0 {
				t.Fatal("refresh recorded after tool result")
			}
			if x.mode != "rewrite cap" && x.mode != "empty usage cap" {
				checkToolRefreshEvent(t, event, fields)
			}
			continue
		}
		switch event.Kind {
		case Note:
			if fields["cache_refresh_error"] != nil || strings.Contains(string(fields["message"]), "cost cap") {
				notes++
			}
		case ToolResult:
			results++
		case ModelResponse:
			cache, judged := cacheEvent(t, json.RawMessage(event.Payload))
			if results == 1 {
				kept := map[string]int{"ttl codex": 4999, "cost cap": 4999, "rewrite cap": 4999, "empty usage cap": 4999, "kept six minutes": 4999}[x.mode]
				loopEqual(t, cache.Add["ka_kept_tokens"], kept)
			}
			judgments = append(judgments, judged)
		}
	}
	wantJudgments := []bool{false, x.mode != "empty next ttl", true}
	loopEqual(t, judgments, wantJudgments[:x.main])
	loopEqual(t, notes, map[bool]int{true: 1, false: 0}[x.failed() || strings.HasSuffix(x.mode, " cap")])
}

func checkToolRefreshEvent(t *testing.T, event EventRecord, fields map[string]json.RawMessage) {
	switch event.Kind {
	case ModelRequest:
		loopEqual(t, []string{string(fields["Keep"]), string(fields["Append"])}, []string{"1", "[]"})
	case ModelResponse:
		cache, judged := cacheEvent(t, json.RawMessage(event.Payload))
		want := map[string]int{"ka_reads": 1, "ka_input": 5000, "ka_cached": 4995, "ka_write": 5}
		loopEqual(t, []any{string(fields["Items"]), judged, cache.Add}, []any{"null", false, want})
	}
}

func loopContext(t *testing.T) context.Context {
	ctx := t.Context()
	if at, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, at)
		t.Cleanup(cancel)
	}
	return ctx
}
