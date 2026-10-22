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
		{"delegate calls", checkDelegateCalls},
		{"join notices", checkJoinNotices},
		{"join errors", checkJoinErrors},
		{"close before temp removal", checkCloseBeforeTempRemoval},
		{"lane summary bounds", checkLaneSummaryBounds},
		{"cache records", checkCacheRecord},
		{"batch result counts", checkBatchResultCounts},
		{"tool refresh", checkToolRefresh},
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
			if invoked != tc.invoked {
				t.Fatalf("callback invoked=%v", invoked)
			}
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
			if out := skillOutput(t, p.requests[1].Items, "delegate"); out != tc.output {
				t.Fatalf("delegate output=%q", out)
			}
			data, err := os.ReadFile(filepath.Join(s.Worktree, "parent"))
			if err != nil || string(data) != "done" {
				t.Fatalf("parent did not continue: %q %v", data, err)
			}
			found := false
			for _, tool := range p.requests[0].Tools {
				found = found || tool.Name == "delegate"
			}
			if !found {
				t.Fatal("delegate not advertised")
			}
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
			if out := skillOutput(t, p.requests[1].Items, terminal.Name); out != notice {
				t.Fatalf("join output=%q", out)
			}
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
					return "", failure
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
			if r.Kind != "" || len(p.requests) != 1 {
				t.Fatalf("accepted terminal after join error: %+v", r)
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
			if _, err := Run(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			if len(payloads) != 2 {
				t.Fatalf("responses=%d", len(payloads))
			}
			var first struct{ Cache *cacheRecord }
			if err := json.Unmarshal(payloads[0], &first); err != nil || first.Cache != nil {
				t.Fatalf("first response judged: %s %v", payloads[0], err)
			}
			var second struct {
				Cache  *cacheRecord
				Usage  codex.Usage
				Items  []codex.Item
				Status string
			}
			if err := json.Unmarshal(payloads[1], &second); err != nil {
				t.Fatal(err)
			}
			// The judgment is added beside the response, never in place of it.
			if !reflect.DeepEqual(second.Cache, tc.want) || second.Usage.CachedInput != tc.cached ||
				second.Status != "completed" || len(second.Items) != 1 || second.Items[0].Name != "submit" {
				t.Fatalf("cache=%+v response=%+v; want %+v", second.Cache, second, tc.want)
			}
		})
	}
	t.Run("prefix reasons", func(t *testing.T) {
		packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
		answer := codex.Item{Kind: "message", Role: "assistant", Text: "answer"}
		base := codex.Request{Instructions: "contract", Tools: []codex.ToolSpec{{Name: "read_file"}}, Items: []codex.Item{packet, answer}}
		at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
		prev := cacheNext(base, at, codex.Response{Provider: "claude", Model: "m", Account: "a", CacheTTL: "1h", Usage: codex.Usage{Input: 5000}})
		// Items stay identical in the first two cases, so only the named cause can
		// shorten the kept prefix below the previous request's item count.
		for _, changed := range []codex.Request{
			{Instructions: "amended", Tools: base.Tools, Items: base.Items},
			{Instructions: "contract", Tools: []codex.ToolSpec{{Name: "edit_file"}}, Items: base.Items},
			{Instructions: "contract", Tools: base.Tools, Items: []codex.Item{packet, {Kind: "message", Role: "assistant", Text: "other"}}},
		} {
			record, judged := prev.judge(changed, at.Add(time.Minute), codex.Response{Provider: "claude", Model: "m", Account: "a", CacheTTL: "1h"})
			if !judged || record.Result != "prefix" {
				t.Fatalf("changed prefix: record=%+v judged=%v", record, judged)
			}
		}
		// Keep is checked against the previous request's items, so a request that
		// keeps every item and only appends must not read as a shortened prefix.
		appended := codex.Request{Instructions: base.Instructions, Tools: base.Tools, Items: append(append([]codex.Item(nil), base.Items...), codex.Item{Kind: "function_call_output", CallID: "x", Output: "out"})}
		if keep := prev.kept(appended); keep != len(base.Items) {
			t.Fatalf("kept=%d want=%d", keep, len(base.Items))
		}
		record, judged := prev.judge(appended, at.Add(time.Minute), codex.Response{Provider: "claude", Model: "m", Account: "a", CacheTTL: "1h"})
		if !judged || record.Result != "unknown" {
			t.Fatalf("appended prefix: %+v %v", record, judged)
		}
	})
	t.Run("checkpoint between responses", func(t *testing.T) { checkCacheAcrossCompaction(t, t.Context()) })
}

// cacheCase is one row of the judgment table: two complete responses and the
// applied cache time, target and input each reports.
type cacheCase struct {
	primeTTL, secondTTL         string
	primeModel, secondModel     string
	primeAccount, secondAccount string
	primeInput, cached          int
}

// cacheProvider answers the priming request with a cacheable input and the next
// one with the case's cache use, target and applied cache time.
func cacheProvider(t *testing.T, p *queuedProvider, tc cacheCase) Provider {
	calls := 0
	return measuredProvider(func(req codex.Request) codex.Response {
		calls++
		r, err := p.Complete(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if calls == 1 {
			r.Provider, r.Model, r.Account, r.CacheTTL = "claude", tc.primeModel, tc.primeAccount, tc.primeTTL
			r.Usage = codex.Usage{Input: tc.primeInput, CachedInput: tc.primeInput}
			return r
		}
		r.Provider, r.Model, r.Account, r.CacheTTL = "claude", tc.secondModel, tc.secondAccount, tc.secondTTL
		r.Usage = codex.Usage{Input: tc.primeInput, CachedInput: tc.cached}
		return r
	})
}

// checkCacheAcrossCompaction proves the judgment's previous request and response
// are the last complete pair, not the checkpoint the compaction sent between
// them. The checkpoint reports a large input with the same cache time, so a
// checkpoint basis would judge against it and compute a shorter interval.
func checkCacheAcrossCompaction(t *testing.T, ctx context.Context) {
	s, _ := compactionSpec(t, 500000, 700000)
	s.Prior.CharsPerToken = 0
	if err := os.WriteFile(filepath.Join(s.Worktree, "large"), []byte(strings.Repeat("x", 20000)), 0600); err != nil {
		t.Fatal(err)
	}
	clock := s.Clock.(*fixedClock)
	var payloads []json.RawMessage
	tail := -1
	// prevInput is the input of the last complete response before the judged one,
	// which is the basis of its PrevInput and not the checkpoint's own input.
	prevInput := 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		var r codex.Response
		switch {
		case CheckpointRequest(req):
			r = deltaResponse(`{"notes":["summary"]}`)
			r.CacheTTL, r.Usage = "1h", codex.Usage{Input: 5000, CachedInput: 5000}
			clock.advance(10 * time.Minute)
		case tail < 0:
			tail = 0
			r = response(codex.Item{Kind: "message", Role: "assistant", Text: strings.Repeat("a", 289000)}, call("read_file", `{"path":"large"}`))
			r.CacheTTL, r.Usage = "1h", codex.Usage{Input: requestChars(req) / 4}
			r.Usage.CachedInput = r.Usage.Input
			prevInput = r.Usage.Input
			clock.advance(2 * time.Minute)
		case tail == 0:
			// The small target refuses this window, so the loop compacts for it.
			tail = 1
			return codex.Response{}, &codex.ErrWindowTooSmall{Provider: "claude", Model: "small", ContextTokens: 600000}
		default:
			r = response(call("submit", `{"summary":"done","tests_run":[]}`))
			r.CacheTTL, r.Usage = "1h", codex.Usage{Input: requestChars(req) / 4}
		}
		r.Provider, r.Model, r.Account = "claude", "m", "a"
		return r, nil
	})
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == ModelResponse {
			payloads = append(payloads, append(json.RawMessage(nil), data...))
		}
		return nil
	}
	if _, err := Run(ctx, s); err != nil {
		t.Fatal(err)
	}
	// The checkpoint response is a payload here but carries no judgment. The last
	// complete response repeats the previous complete request's beginning after
	// compaction rewrote it, and its interval starts at that request (12 minutes),
	// not at the checkpoint request (2 minutes).
	var judged []*cacheRecord
	for _, payload := range payloads {
		var value struct{ Cache *cacheRecord }
		if err := json.Unmarshal(payload, &value); err != nil {
			t.Fatal(err)
		}
		judged = append(judged, value.Cache)
	}
	want := []*cacheRecord{nil, nil, {Result: "prefix", GapSeconds: 720, TTL: "1h", PrevInput: prevInput}}
	if !reflect.DeepEqual(judged, want) {
		t.Fatalf("payloads=%d cache=%+v; want %+v", len(payloads), judged, want)
	}
}

// checkBatchResultCounts proves a batch tool_result records its item and failed
// counts, a single call records neither, and the model still receives the item
// output alone.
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
	if len(results) != 4 {
		t.Fatalf("tool results=%d", len(results))
	}
	for i, want := range []string{"2,1", "2,1"} {
		if got := string(results[i]["items"]) + "," + string(results[i]["failed"]); got != want {
			t.Fatalf("batch %d counts: %s", i, got)
		}
	}
	if results[2]["items"] != nil || results[2]["failed"] != nil {
		t.Fatalf("single call recorded batch counts: %s", results[2])
	}
	for _, key := range []string{"type", "call_id", "output"} {
		if results[0][key] == nil {
			t.Fatalf("batch result lost %s: %s", key, results[0])
		}
	}
	// The conversation and the next request carry the same item output, without
	// the recorded counts.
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
			if err != nil {
				t.Fatal(err)
			}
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
	if len(r.Conversation.Items) != 3 {
		t.Fatalf("conversation=%+v", r.Conversation)
	}
}

func checkTerminalConversationCanStartNextRound(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`), call("write_file", `{"path":"ignored","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
		t.Fatal("later tool executed")
	}
	p := &queuedProvider{responses: []codex.Response{response(call("submit", `{"summary":"done again","tests_run":[]}`))}}
	s.Provider = p
	s.Prior = &r.Conversation
	s.RoundMessage = BuildRoundMessage(2, "gate failed", nil)
	_, err = Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	assertAnsweredCalls(t, p.requests[0].Items)
}

func checkIncompleteConversationDropsUnexecutedCalls(t *testing.T) {
	t.Parallel()
	partial := response(call("write_file", `{"path":"ignored","content":"bad"}`), codex.Item{Kind: "message", Role: "assistant", Text: "partial answer"})
	partial.Status = "incomplete"
	s, p := testSpec(t, partial, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	_, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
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
	if strings.Join(kinds, ",") != "model_request,model_response,tool_call,tool_result" {
		t.Fatal(kinds)
	}
	s, p := testSpec(t, response())
	failure := errors.New("event sink unavailable")
	s.Sink = func(string, json.RawMessage) error { return failure }
	_, err = Run(context.Background(), s)
	assertFailure(t, err, "internal_error")
	if !errors.Is(err, failure) || len(p.requests) != 0 {
		t.Fatalf("provider ran after sink failure: %v", err)
	}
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
}

func checkToolRefresh(t *testing.T) {
	for _, mode := range []string{"run twice", "delegate", "submit join", "ask_user join", "error", "failed", "skipped", "tool error", "inflight", "parent cancel", "codex", "designer"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			if deadline, ok := t.Deadline(); ok {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, deadline)
				defer cancel()
			}
			ctx, stop := context.WithCancel(ctx)
			defer stop()
			x := &toolRefreshTrial{mode: mode, clock: &toolClock{armed: make(chan toolAlarm, 16)}, signal: make(chan string, 16), stopped: make(chan struct{}), cancel: stop}
			s, _ := testSpec(t)
			s.Clock, s.Provider, s.Sink = x.clock, designStreamProvider(x.complete), x.sink
			s.ProviderName, s.Model, s.Effort, s.ServiceTier = "codex", "configured", "high", "priority"
			s.RunID, s.CacheKey, s.Fallback = "run", "cache", []codex.Target{{Provider: "codex", Model: "fallback"}}
			s.Limits.MaxTotalTokens = 6
			block := func(ctx context.Context) (string, error) { return x.block(ctx) }
			s.Delegate = func(ctx context.Context, _ []Lane) (string, error) { return block(ctx) }
			joined := false
			s.Join = func(ctx context.Context) (string, error) {
				if joined || !strings.HasSuffix(mode, "join") {
					return "", nil
				}
				joined = true
				return block(ctx)
			}
			s.RunAllow = [][]string{{"go"}}
			s.executor = &scriptedExecutor{run: func(ctx context.Context, _ string, _ []string, _ gate.Options) (gate.CommandResult, error) {
				out, err := block(ctx)
				return gate.CommandResult{Stdout: []byte(out)}, err
			}}
			if mode == "codex" {
				s.ProviderName = "claude"
			}
			if mode == "designer" {
				s.Role = "designer"
				s.Assistant = &Assistant{ProjectDir: s.Worktree, Ask: func(ctx context.Context, _ AssistantAsk) string {
					_, _ = block(ctx)
					return "allow"
				}}
			}
			r, err := Run(ctx, s)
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
		case "error":
			return codex.Response{}, errors.New("refresh unavailable")
		case "skipped":
			return codex.Response{}, codex.ErrRefreshSkipped
		}
		x.clock.advance(10 * time.Second)
		r := codex.Response{Status: "incomplete", Provider: "claude", Model: "ignored", Account: "other", Usage: codex.Usage{Input: 200000, Output: 7}, Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "discard refresh"}}, Tried: []codex.Tried{{Usage: codex.Usage{Input: 999999}}}}
		if x.mode == "failed" {
			r.Status, r.Error = "failed", "refresh refused"
		}
		return r, nil
	}
	x.main++
	r := response(call("list_dir", `{"path":"."}`))
	if x.main == 1 {
		r = response(call("delegate", `{"lanes":[{"paths":["a"],"brief":"change"}]}`))
		switch x.mode {
		case "run twice", "codex", "designer":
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
	if x.mode == "codex" {
		r.Provider = "codex"
	}
	r.Effort, r.ServiceTier, r.CacheTTL = "low", "auto", "5m"
	r.Usage = codex.Usage{Input: 5000, CachedInput: 4999, Output: 1}
	x.clock.advance(30 * time.Second)
	return r, nil
}

func (x *toolRefreshTrial) sink(kind string, data json.RawMessage) error {
	x.events = append(x.events, EventRecord{Kind: kind, Payload: string(data)})
	if kind == ModelResponse && strings.Contains(string(data), `"Refresh":true`) {
		x.signal <- "response"
	}
	if kind == Note && strings.Contains(string(data), `"cache_refresh_error"`) {
		x.signal <- "note"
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
	if x.mode == "codex" || x.mode == "designer" {
		x.clock.advance(10 * time.Minute)
		return "tool done", nil
	}
	rounds := 1
	if x.mode == "run twice" {
		rounds = 2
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
		if x.failed() {
			x.clock.advance(10 * time.Minute)
			return "tool done", nil
		}
	}
	// Wait for the worker's next timer so ending the tool really cancels
	// an active worker rather than racing its startup.
	if _, err := x.clock.next(ctx); err != nil {
		return "", err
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
	want := 1
	if x.mode == "run twice" {
		want = 2
	}
	if x.mode == "codex" || x.mode == "designer" {
		want = 0
	}
	if x.refresh != want {
		t.Fatalf("refresh=%d want=%d", x.refresh, want)
	}
	charged := want
	if x.failed() && x.mode != "failed" {
		charged = 0
	}
	wantUsage := codex.Usage{Input: x.main*5000 + charged*200000, Output: x.main + charged*7, CachedInput: x.main * 4999}
	if r.Usage != wantUsage {
		t.Fatalf("usage=%+v want=%+v", r.Usage, wantUsage)
	}
	if r.Last.Input != 5000 || r.Last.Model != "actual" {
		t.Fatalf("last=%+v", r.Last)
	}
	for _, item := range r.Conversation.Items {
		if item.Text == "discard refresh" {
			t.Fatal("refresh changed conversation")
		}
	}
	x.checkRequests(t)
	x.checkEvents(t, want)
}

func (x *toolRefreshTrial) checkRequests(t *testing.T) {
	for _, req := range x.requests {
		if !req.Refresh {
			continue
		}
		first := x.requests[0]
		first.Provider, first.Model, first.Effort, first.ServiceTier, first.CacheTTL = "claude", "actual", "low", "auto", "5m"
		first.Fallback, first.Refresh = nil, true
		if !reflect.DeepEqual(req, first) {
			t.Fatal("refresh differs from main prefix and actual response settings")
		}
	}
	for _, alarm := range x.clock.timers {
		if alarm.ctx.Err() == nil {
			t.Fatal("timer survives Run")
		}
	}
}

func (x *toolRefreshTrial) failed() bool {
	return map[string]bool{"error": true, "failed": true, "skipped": true, "inflight": true, "parent cancel": true}[x.mode]
}

func (x *toolRefreshTrial) canceling() bool { return x.mode == "inflight" || x.mode == "parent cancel" }

func (x *toolRefreshTrial) checkEvents(t *testing.T, want int) {
	notes, results := 0, 0
	var judgments []bool
	success := !x.failed() && want > 0
	for _, event := range x.events {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(event.Payload), &fields); err != nil {
			t.Fatal(err)
		}
		refresh := string(fields["Refresh"]) == "true"
		if refresh {
			if results != 0 {
				t.Fatal("refresh recorded after tool result")
			}
			checkToolRefreshEvent(t, event.Kind, fields)
			continue
		}
		switch event.Kind {
		case Note:
			if fields["cache_refresh_error"] != nil {
				notes++
			}
		case ToolResult:
			results++
		case ModelResponse:
			judgments = append(judgments, fields["Cache"] != nil)
		}
	}
	wantJudgments := []bool{false, !success, true}
	if !reflect.DeepEqual(judgments, wantJudgments[:x.main]) {
		t.Fatalf("cache judgments=%v", judgments)
	}
	wantNotes := 0
	if x.failed() {
		wantNotes = 1
	}
	if notes != wantNotes {
		t.Fatalf("refresh notes=%d want=%d", notes, wantNotes)
	}
}

func checkToolRefreshEvent(t *testing.T, kind string, fields map[string]json.RawMessage) {
	switch kind {
	case ModelRequest:
		if got := []string{string(fields["Keep"]), string(fields["Append"])}; !reflect.DeepEqual(got, []string{"1", "[]"}) {
			t.Fatalf("refresh request not compressed: %s", fields)
		}
	case ModelResponse:
		if got := []string{string(fields["Items"]), string(fields["Cache"])}; !reflect.DeepEqual(got, []string{"null", ""}) {
			t.Fatalf("refresh response not stripped: %s", fields)
		}
	}
}
