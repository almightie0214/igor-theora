package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type usageWireCase struct {
	name, provider, cached                          string
	unknown, split, refresh, switched, failed, past bool
}

func TestUsageWire(t *testing.T) {
	for _, provider := range []string{"codex", "hive"} {
		for _, cached := range []string{"missing", "null", "0", "4000"} {
			row := usageWireCase{name: provider + "/" + cached, provider: provider, cached: cached, past: cached == "0"}
			t.Run(row.name, func(t *testing.T) { checkUsageWire(t, row) })
		}
	}
	for _, row := range []usageWireCase{
		{name: "messages/aggregate", provider: "claude", cached: "4000"},
		{name: "messages/split_zero", provider: "claude", cached: "4000", split: true},
		{name: "messages/unknown_previous", provider: "claude", cached: "4000", unknown: true},
		{name: "messages/refresh", provider: "claude", cached: "4000", refresh: true},
		{name: "switch/response_tried", provider: "codex", cached: "4000", switched: true},
		{name: "switch/messages_tried", provider: "claude", cached: "4000", switched: true},
		{name: "switch/error_note", provider: "codex", cached: "null", failed: true},
	} {
		t.Run(row.name, func(t *testing.T) { checkUsageWire(t, row) })
	}
}

type usageWireClock struct {
	mu      sync.Mutex
	at      time.Time
	end     time.Time
	waits   chan time.Duration
	advance chan struct{}
}

func (c *usageWireClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}
func (c *usageWireClock) WithTimeout(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	if c.end.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, c.end)
}
func (c *usageWireClock) Wait(ctx context.Context, d time.Duration) error {
	select {
	case c.waits <- d:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-c.advance:
		c.mu.Lock()
		c.at = c.at.Add(d)
		c.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func checkUsageWire(t *testing.T, row usageWireCase) {
	ctx := contractContext(t)
	home := projectHome(t)
	project, s := projectStore(t)
	clock := &usageWireClock{at: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), waits: make(chan time.Duration), advance: make(chan struct{})}
	clock.end, _ = contractDeadline(t)
	frames := usageWireFrames(row, project)
	calls := 0
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/model" {
			t.Errorf("unexpected provider request %s", r.URL.Path)
			http.Error(w, "not a model fixture", 500)
			return
		}
		if calls >= len(frames) {
			t.Error("unexpected extra model request")
			http.Error(w, "fixture exhausted", 400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, frames[calls])
		calls++
	}))
	defer server.Close()
	p := usageWireProvider(t, row.provider, server.URL, clock)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: project, Prefix: "W"}})
	run := usageWireRun(t, ctx, s, project, p, clock, row)
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	compareEqual(t, gotCalls, len(frames))
	if row.past {
		const old = `{"Provider":"codex","Model":"test","Status":"completed","Usage":{"Input":10000,"CachedInput":0,"Output":7,"CacheWrite5m":0,"CacheWrite1h":0},"Cache":{"PrevInput":8000}}`
		designOK(t, s.AppendEvent(ctx, run, "model_response", old, clock.Now()))
	}
	designOK(t, s.Close())
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	checkUsageWireRecords(t, ctx, s, run, row)
	checkUsageWireAnalysis(t, ctx, s, project, row)
	checkUsageWireLog(t, s, project, run, row)
}

func usageWireProvider(t *testing.T, name, endpoint string, clock *usageWireClock) *fileProvider {
	p := newFileProviderAt(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)), clock.Now)
	p.wake = "invalid-test-address"
	for _, number := range []int{1, 2} {
		key := accountKey(name, number)
		path := filepath.Join(p.dir, accountFileName(name, number, ".json"))
		if name == "hive" {
			writeTestFile(t, path, `{"provider":"hive","api_key":"fixture-api-key"}`)
		} else {
			writeProviderLogin(t, path, name, key, clock.Now().Add(24*time.Hour), clock.Now())
		}
		file := &providerFile{path: path, checked: clock.Now()}
		p.files[key] = file
		_, err := p.loadClient(name, file)
		designOK(t, err)
		opts := providerOptions(name, file.auth)
		opts.URL, opts.QuotaURL, opts.TokenURL = endpoint+"/model", "", endpoint+"/token"
		opts.Now = clock.Now
		file.current = codex.NewClient(file.auth, opts)
	}
	return p
}

func usageWireRun(t *testing.T, ctx context.Context, s *store.Store, project string, p *fileProvider, clock *usageWireClock, row usageWireCase) int64 {
	t.Helper()
	roles := filepath.Join(project, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "AGENTS.md"), "Common harness instructions.")
	writeTestFile(t, filepath.Join(roles, "designer", "agent.md"), strings.Repeat("Read the directory and reply. ", 200))
	writeTestFile(t, filepath.Join(roles, "designer", "tools.md"), "Use list_dir and reply.")
	cfg := config.Default(project, roles)
	wake := make(chan struct{}, 32)
	role := engine.Role{Provider: row.provider, Model: "test", ContextTokens: 200000}
	e := engine.New(engine.Deps{Store: s, ProjectPath: project, Branch: "main", RoleContractsDir: roles, HarnessContract: filepath.Join(roles, "AGENTS.md"),
		Git: chatWriteGit{dir: project}, Provider: p, Clock: clock, Limits: engineLimits(cfg),
		Roles:    engine.Roles{Implementer: role, Reviewer: role},
		Revision: func() string { return "" }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		ChatKeepMinutes: func() int { return 10 }, AfterWake: func() { wake <- struct{}{} },
	})
	defer e.Leave(ctx)
	model := fmt.Sprintf(`{"provider":%q,"model":"test","context_tokens":200000}`, row.provider)
	chat, _, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "Read the directory then answer", Model: model, ScopeMode: "sandbox"}, clock.Now())
	designOK(t, err)
	designOK(t, e.Tick(ctx))
	var turns []store.DesignTurn
	for {
		select {
		case <-wake:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		_, turns, err = s.DesignChat(ctx, chat)
		designOK(t, err)
		last, err := s.LastRun(ctx, graph.TaskRef{GoalID: store.DesignGoal, ID: store.DesignTask}, "design")
		designOK(t, err)
		if last.Status != "running" {
			break
		}
	}
	if !row.failed && turns[0].Answer != "answer" {
		t.Fatalf("wire turn failed: %+v", turns)
	}
	err = e.Tick(ctx)
	if !row.failed {
		designOK(t, err)
	}
	if row.refresh {
		for waiting := true; waiting; {
			select {
			case d := <-clock.waits:
				compareEqual(t, d, 4*time.Minute+30*time.Second)
				waiting = false
			case <-wake:
				designOK(t, e.Tick(ctx))
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		select {
		case clock.advance <- struct{}{}:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		// The next wait is reached only after RefreshResponse and its usage commit.
		usageWireWait(t, ctx, clock.waits)
	}
	designOK(t, e.Leave(ctx))
	return turns[0].RunID
}

func usageWireWait(t *testing.T, ctx context.Context, waits <-chan time.Duration) {
	t.Helper()
	select {
	case d := <-waits:
		compareEqual(t, d, 4*time.Minute+30*time.Second)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func usageWireFrames(row usageWireCase, project string) []string {
	first := `{"input_tokens":8000,"output_tokens":2,"input_tokens_details":{"cached_tokens":0}}`
	current := `{"input_tokens":10000,"output_tokens":7}`
	if row.cached != "missing" {
		current = fmt.Sprintf(`{"input_tokens":10000,"output_tokens":7,"input_tokens_details":{"cached_tokens":%s}}`, row.cached)
	}
	if row.provider == "claude" {
		first = `{"input_tokens":7800,"cache_read_input_tokens":0,"cache_creation_input_tokens":200,"output_tokens":2}`
		current = `{"input_tokens":5800,"cache_read_input_tokens":4000,"cache_creation_input_tokens":200,"output_tokens":7}`
		if row.unknown {
			first = `{"input_tokens":8000,"cache_read_input_tokens":0,"output_tokens":2}`
		}
		if row.split {
			first = `{"input_tokens":8000,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":2,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}}`
			current = `{"input_tokens":6000,"cache_read_input_tokens":4000,"cache_creation_input_tokens":0,"output_tokens":7,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}}`
		}
	}
	args, _ := json.Marshal(map[string]string{"path": project})
	frames := []string{usageWireFrame(row.provider, first, "list_dir", string(args), "")}
	if row.switched || row.failed {
		zero := `{"input_tokens":10000,"output_tokens":7,"input_tokens_details":{"cached_tokens":0}}`
		if row.provider == "claude" {
			zero = `{"input_tokens":9800,"cache_read_input_tokens":0,"cache_creation_input_tokens":200,"output_tokens":7}`
		}
		frames = append(frames, usageWireFrame(row.provider, zero, "", "", "usage_limit_reached"))
	}
	code := ""
	if row.failed {
		code = "usage_limit_reached"
	}
	frames = append(frames, usageWireFrame(row.provider, current, "reply", `{"text":"answer"}`, code))
	if row.refresh {
		frames = append(frames, usageWireFrame(row.provider, `{"input_tokens":0,"cache_read_input_tokens":10000,"cache_creation_input_tokens":0,"output_tokens":0,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}}`, "", "", ""))
	}
	return frames
}

func usageWireFrame(provider, usage, tool, args, code string) string {
	item, _ := json.Marshal(map[string]string{"type": "function_call", "call_id": tool, "name": tool, "arguments": args})
	if provider == "codex" {
		prefix := ""
		if tool != "" {
			prefix = "data: {\"type\":\"response.output_item.done\",\"item\":" + string(item) + "}\n\n"
		}
		status := "completed"
		if code != "" {
			status = "failed"
		}
		return prefix + fmt.Sprintf("data: {\"type\":\"response.%s\",\"response\":{\"usage\":%s,\"error\":{\"code\":%q,\"message\":%q}}}\n\n", status, usage, code, code)
	}
	if provider == "hive" {
		usage = strings.NewReplacer("input_tokens", "prompt_tokens", "output_tokens", "completion_tokens").Replace(usage)
		call, _ := json.Marshal(map[string]any{"index": 0, "id": tool, "type": "function", "function": map[string]string{"name": tool, "arguments": args}})
		return fmt.Sprintf("data: {\"usage\":%s,\"choices\":[{\"delta\":{\"tool_calls\":[%s]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", usage, call)
	}
	prefix := "event: message_start\ndata: {\"message\":{\"usage\":" + usage + "}}\n\n"
	if code != "" {
		return prefix + "event: error\ndata: {\"error\":{\"type\":\"authentication_error\",\"message\":\"fixture denied\"}}\n\n"
	}
	if tool != "" {
		block, _ := json.Marshal(map[string]string{"type": "tool_use", "id": tool, "name": tool})
		delta, _ := json.Marshal(map[string]string{"type": "input_json_delta", "partial_json": args})
		prefix += fmt.Sprintf("event: content_block_start\ndata: {\"index\":0,\"content_block\":%s}\n\nevent: content_block_delta\ndata: {\"index\":0,\"delta\":%s}\n\nevent: content_block_stop\ndata: {\"index\":0}\n\n", block, delta)
	}
	return prefix + "event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {}\n\n"
}

func checkUsageWireRecords(t *testing.T, ctx context.Context, s *store.Store, run int64, row usageWireCase) {
	events, err := s.Events(ctx, run)
	designOK(t, err)
	responses, tried := 0, 0
	for _, event := range events {
		var raw map[string]any
		designOK(t, json.Unmarshal([]byte(event.Payload), &raw))
		if event.Kind == "model_response" {
			responses++
			checkUsageWireResponse(t, raw, row, responses)
		}
		for _, key := range []string{"Tried", "provider_tried"} {
			entries, _ := raw[key].([]any)
			for i, entry := range entries {
				tried++
				checkUsageWireJSON(t, entry.(map[string]any)["Usage"], true, true, !row.failed || i == 0, row, 2)
			}
		}
	}
	wantResponses, wantTried := 2, 0
	if row.refresh || row.past {
		wantResponses++
	}
	if row.switched {
		wantTried = 1
	}
	if row.failed {
		wantResponses, wantTried = 1, 2
	}
	compareEqual(t, []int{responses, tried}, []int{wantResponses, wantTried})
	checkUsageWireSamples(t, ctx, s, row, wantResponses+wantTried)
}

func checkUsageWireResponse(t *testing.T, raw map[string]any, row usageWireCase, response int) {
	old := row.past && response == 3
	cached := response == 1 || row.cached != "missing" && row.cached != "null"
	checkUsageWireJSON(t, raw["Usage"], !old, !row.unknown || response > 1, cached, row, response)
	if response == 2 && !row.failed {
		cache := raw["Cache"].(map[string]any)
		compareEqual(t, cache["PrevInput"], float64(8000))
		compareEqual(t, cache["PrevInputKnown"], !row.unknown)
	}
}

func checkUsageWireSamples(t *testing.T, ctx context.Context, s *store.Store, row usageWireCase, count int) {
	var samples []store.UsageSample
	designOK(t, s.UsageSamples(ctx, nil, nil, func(sample store.UsageSample) error { samples = append(samples, sample); return nil }))
	compareEqual(t, len(samples), count)
	for _, sample := range samples {
		if sample.RequestKind == "response" && sample.Usage.Input != nil && *sample.Usage.Input == 10000 {
			// An unprovided previous input is stored as absent, not as a known zero.
			want := new(int64(8000))
			if row.unknown {
				want = nil
			}
			compareEqual(t, sample.PrevInput, want)
		}
		if sample.RequestKind == "tried" {
			if sample.Account == nil || (*sample.Account != accountKey(row.provider, 1) && *sample.Account != accountKey(row.provider, 2)) || sample.Usage.Input == nil {
				t.Fatalf("tried identity or markers lost: %+v", sample)
			}
		}
		if sample.RequestKind == "refresh" {
			compareEqual(t, sample.PrevInput, (*int64)(nil))
		}
	}
}

func checkUsageWireJSON(t *testing.T, value any, known, input, cached bool, row usageWireCase, response int) {
	u := value.(map[string]any)
	want := any(map[string]any{"Input": input, "CachedInput": cached, "Output": true, "CacheWrite5m": row.split || row.refresh && response == 3, "CacheWrite1h": row.split || row.refresh && response == 3})
	if !known {
		want = nil
	}
	if !reflect.DeepEqual(u["Known"], want) {
		t.Fatalf("reopened Usage.Known=%v want=%v; usage=%v", u["Known"], want, u)
	}
}

func checkUsageWireAnalysis(t *testing.T, ctx context.Context, s *store.Store, project string, row usageWireCase) {
	rollup, err := s.UsageRollups(ctx, store.UsageRollupQuery{})
	designOK(t, err)
	wantM, hitN, reuseN, input, cached, output := int64(2), int64(2), int64(1), int64(18000), int64(0), int64(9)
	if row.cached == "missing" || row.cached == "null" {
		hitN, reuseN = 1, 0
	}
	if row.cached == "4000" {
		cached = 4000
	}
	if row.unknown {
		// A response without an input token count stores none, so only the other row counts.
		hitN, reuseN = 1, 0
		input = 10000
	}
	if row.switched {
		wantM, hitN, input, output = 3, 3, 28000, 16
	}
	if row.failed {
		wantM, hitN, reuseN, input, output = 3, 2, 0, 28000, 16
	}
	if row.refresh {
		wantM, hitN, input, cached = 3, 3, 28000, 14000
	}
	if row.past {
		// A record without availability flags stores no counts.
		wantM = 3
	}
	c := rollup.Total.Cache
	compareEqual(t, []int64{c.Total, c.HitCount, c.ReuseCount}, []int64{wantM, hitN, reuseN})
	compareEqual(t, []int64{rollup.Total.Tokens["input"].Recorded, rollup.Total.Tokens["cached"].Recorded, rollup.Total.Tokens["output"].Recorded}, []int64{input, cached, output})
	page := analysisRead(t, s, project, analysisPath)
	compareEqual(t, page.Partial, false)
	var coverage map[string]any
	designOK(t, json.Unmarshal(page.Coverage, &coverage))
	compareEqual(t, []any{coverage["hit_m"], coverage["reuse_m"]}, []any{float64(wantM), float64(wantM)})
	compareEqual(t, []int64{page.Total.Coverage.Total, page.Total.Coverage.HitN, page.Total.Coverage.ReuseN}, []int64{wantM, hitN, reuseN})
	for _, key := range []string{"input", "cached", "output", "write", "write_5m", "write_1h"} {
		m := rollup.Total.Tokens[key]
		compareEqual(t, page.Total.Tokens[key], analysisMetric{Recorded: m.Recorded, Confirmed: m.Confirmed, ConfirmedN: m.ConfirmedN, MissingN: m.MissingN})
	}
	checkUsageWireRates(t, page.Total, row, cached, reuseN)
	checkUsageWireMeasures(t, page.Total, row)
	checkUsageWireWrites(t, page.Total, row)
}

func checkUsageWireRates(t *testing.T, total *analysisTotal, row usageWireCase, cached, reuseN int64) {
	wantHit := float64(cached) / 18000
	if row.unknown {
		wantHit = .4
	}
	if row.switched || row.refresh {
		wantHit = float64(cached) / 28000
	}
	if total.Hit == nil || math.Abs(*total.Hit-wantHit) > 1e-12 {
		t.Fatalf("wire hit=%v want=%g", total.Hit, wantHit)
	}
	if reuseN == 0 {
		compareEqual(t, total.Reuse, (*float64)(nil))
	} else {
		want := 0.0
		if row.cached == "4000" {
			want = .5
		}
		if total.Reuse == nil || *total.Reuse != want {
			t.Fatalf("wire reuse=%v want=%g", total.Reuse, want)
		}
	}
}

func checkUsageWireWrites(t *testing.T, total *analysisTotal, row usageWireCase) {
	if row.provider != "claude" {
		return
	}
	// "write" is 5m+1h, so it is recorded only where both split counts were observed.
	splitN := int64(0)
	if row.split {
		splitN = 2
	}
	if row.refresh {
		splitN = 1
	}
	for _, key := range []string{"write", "write_5m", "write_1h"} {
		compareEqual(t, total.Tokens[key], analysisMetric{ConfirmedN: splitN, MissingN: total.Coverage.Total - splitN})
	}
}

func checkUsageWireMeasures(t *testing.T, total *analysisTotal, row usageWireCase) {
	// Each row's counts are what the provider reported, so an unreported count is absent.
	cached := analysisMetric{Recorded: total.Tokens["cached"].Recorded, Confirmed: total.Tokens["cached"].Recorded, ConfirmedN: total.Coverage.Total}
	if row.cached == "missing" || row.cached == "null" {
		cached.Recorded, cached.Confirmed = 0, 0
		cached.ConfirmedN--
		cached.MissingN++
	}
	if row.past {
		cached.Recorded, cached.Confirmed = 0, 0
		cached.ConfirmedN--
		cached.MissingN++
	}
	compareEqual(t, total.Tokens["cached"], cached)
	input, output := total.Tokens["input"], total.Tokens["output"]
	in := analysisMetric{Recorded: input.Recorded, Confirmed: input.Recorded, ConfirmedN: total.Coverage.Total}
	out := analysisMetric{Recorded: output.Recorded, Confirmed: output.Recorded, ConfirmedN: total.Coverage.Total}
	if row.unknown {
		in.Recorded, in.Confirmed, in.ConfirmedN, in.MissingN = 10000, 10000, 1, 1
	}
	if row.past {
		in.Recorded, in.Confirmed, in.ConfirmedN, in.MissingN = 18000, 18000, 2, 1
		out.Recorded, out.Confirmed, out.ConfirmedN, out.MissingN = 9, 9, 2, 1
	}
	compareEqual(t, input, in)
	compareEqual(t, output, out)
}

func checkUsageWireLog(t *testing.T, s *store.Store, project string, run int64, row usageWireCase) {
	var logs []struct{ Events []consoleRow }
	path := fmt.Sprintf("/api/log/theora-designer/designer?run=%d", run)
	designOK(t, json.Unmarshal([]byte(consoleGet(t, s, project, path)), &logs))
	var responses []consoleRow
	for _, log := range logs {
		for _, event := range log.Events {
			if event["kind"] == "model_response" {
				responses = append(responses, event)
			}
		}
	}
	if row.failed {
		return
	}
	want := "입력 10k · 히트 — · 재사용 — · 출력 7"
	if row.cached == "0" {
		want = "입력 10k · 히트 0.0% · 재사용 0% · 출력 7"
	}
	if row.cached == "4000" {
		want = "입력 10k · 히트 40.0% · 재사용 50% · 출력 7"
	}
	if row.unknown {
		want = "입력 10k · 히트 40.0% · 재사용 — · 출력 7"
	}
	compareEqual(t, responses[1]["usage"], want)
	if row.past {
		compareEqual(t, responses[2]["usage"], "입력 — · 히트 — · 재사용 — · 출력 —")
		if !strings.Contains(fmt.Sprint(responses[2]["usage_title"]), "제공 여부 미확인") {
			t.Fatal(responses[2])
		}
	}
	if row.refresh {
		compareEqual(t, responses[2]["usage"], "입력 10k · 히트 100.0% · 재사용 — · 출력 0")
		compareEqual(t, responses[2]["refresh"], true)
	}
}
