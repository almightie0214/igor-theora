package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

type streamRefreshCase struct {
	name, role, mode                        string
	ticks, input                            int
	inherited, fresh, noTTL, short, compact bool
}

type streamRefreshTrial struct {
	tc            streamRefreshCase
	clock         *toolClock
	mu            sync.Mutex
	requests      []codex.Request
	events        []EventRecord
	sent          []time.Time
	recorded      []time.Time
	main, refresh int
	alarm         *toolAlarm
	signal        chan string
	stopped       chan struct{}
	cancel        context.CancelFunc
	sinkErr       error
	toolActive    bool
}

func checkStreamRefresh(t *testing.T) {
	for _, tc := range []streamRefreshCase{
		{name: "second request", ticks: 1},
		{name: "nine minutes", ticks: 2},
		{name: "designer", role: "designer", ticks: 1},
		{name: "reviewer", role: "reviewer", ticks: 1},
		{name: "short request", short: true},
		{name: "no TTL", noTTL: true},
		{name: "new run", role: "reviewer", fresh: true},
		{name: "inherited", inherited: true, ticks: 1},
		{name: "larger input", ticks: 11, input: 200000},
		{name: "generation cost cap", role: "reviewer", mode: "generation cap", ticks: 11},
		{name: "pending until next request", mode: "recovery", ticks: 1},
		{name: "smaller input after compaction", mode: "shared budget", inherited: true, compact: true, ticks: 6, input: 50000},
		{name: "provider error", mode: "error", ticks: 1},
		{name: "failed response", mode: "failed", ticks: 1},
		{name: "skipped", mode: "skipped", ticks: 1},
		{name: "main error", mode: "main error", ticks: 1},
		{name: "parent cancellation", mode: "cancel", ticks: 1},
		{name: "cancellation and sink failure", mode: "cancel sink", ticks: 1},
		{name: "canceled sink cause", mode: "cancel context sink", ticks: 1},
		{name: "error note sink failure", mode: "refresh note sink", ticks: 1},
		{name: "inflight cancellation", mode: "inflight", ticks: 1},
		{name: "request sink failure", mode: "request sink", ticks: 1},
		{name: "response sink failure", mode: "response sink", ticks: 1},
		{name: "window and sink failure", mode: "window sink", ticks: 1},
		{name: "count tried failure", mode: "tried sink", ticks: 1},
		{name: "stream finish and window", role: "designer", mode: "stream sink", ticks: 1},
		{name: "fallback target", role: "reviewer", mode: "fallback", ticks: 1},
		{name: "fallback tool budget", mode: "fallback tool", ticks: 6},
		{name: "shared budget", mode: "shared budget", ticks: 6},
		{name: "reviewer shared budget", role: "reviewer", mode: "shared budget", ticks: 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.fresh || tc.mode == "generation cap" || tc.mode == "recovery" || tc.mode == "error" || tc.mode == "failed" || tc.mode == "skipped" || (tc.role == "reviewer" && (tc.mode == "shared budget" || tc.mode == "fallback")) {
				synctest.Test(t, func(t *testing.T) { runStreamRefreshCase(t, tc, t.Context()) })
				return
			}
			runStreamRefreshCase(t, tc, loopContext(t))
		})
	}
}

func runStreamRefreshCase(t *testing.T, tc streamRefreshCase, parent context.Context) {
	if tc.role == "" {
		tc.role = "implementer"
	}
	if tc.input == 0 {
		tc.input = 100000
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	x := &streamRefreshTrial{tc: tc, clock: &toolClock{at: time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC), armed: make(chan toolAlarm, 128)}, signal: make(chan string, 128), stopped: make(chan struct{}), cancel: cancel, sinkErr: errors.New("stream refresh sink failure")}
	if tc.mode == "cancel context sink" {
		x.sinkErr = context.Canceled
	}
	s, _ := testSpec(t)
	if tc.compact {
		s, _ = compactionSpec(t, 100000, 400000)
	}
	s.Role, s.Clock, s.Provider, s.Sink = tc.role, x.clock, designStreamProvider(x.complete), x.sink
	s.ProviderName, s.Model, s.Effort, s.ServiceTier = "codex", "configured", "high", "priority"
	s.RunID, s.CacheKey, s.Fallback = "busy-run", "busy-cache", []codex.Target{{Provider: "codex", Model: "fallback"}}
	s.Delegate = func(ctx context.Context, _ []Lane) (string, error) { return x.toolWait(ctx) }
	waits := 0
	var waitErr error
	s.ReadOutput = func(string) (string, error) {
		waits++
		var out string
		out, waitErr = x.toolWait(ctx)
		return out, waitErr
	}
	if tc.inherited {
		s.PriorCache = &CacheBasis{At: x.clock.Now().Add(-time.Minute), Response: x.reply(nil)}
	}
	compactions := 0
	if tc.compact {
		s.PriorCache.Response.Usage.Input = 100000
		refused := false
		s.Provider = designStreamProvider(func(ctx context.Context, req codex.Request) (codex.Response, error) {
			if CheckpointRequest(req) {
				compactions++
				return deltaResponse(`{"notes":["compacted"]}`), nil
			}
			if !refused {
				refused = true
				return codex.Response{}, &codex.ErrWindowTooSmall{ContextTokens: 100000}
			}
			return x.complete(ctx, req)
		})
	}
	result, err := Run(ctx, s)
	if waitErr != nil {
		t.Fatal(waitErr)
	}
	if tc.role == "reviewer" && (tc.mode == "shared budget" || tc.mode == "fallback" || tc.mode == "generation cap") {
		loopEqual(t, waits, 1)
	}
	if tc.compact {
		loopEqual(t, compactions, 1)
	}
	x.check(t, result, err)
}

func (x *streamRefreshTrial) reply(items []codex.Item) codex.Response {
	r := response(items...)
	r.Provider, r.Model, r.Account = "claude", "actual", "account"
	r.Effort, r.ServiceTier, r.CacheTTL = "low", "auto", "5m"
	r.Usage = codex.Usage{Input: x.tc.input, CachedInput: x.tc.input, Output: 1}
	if x.main == 1 && !x.tc.inherited {
		r.Usage.Input, r.Usage.CachedInput = 100000, 100000
	}
	if x.tc.noTTL {
		r.CacheTTL = ""
	}
	return r
}

func (x *streamRefreshTrial) complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	x.mu.Lock()
	copyReq := req
	copyReq.Items = append([]codex.Item(nil), req.Items...)
	x.requests = append(x.requests, copyReq)
	if req.Refresh {
		x.refresh++
		x.sent = append(x.sent, x.clock.Now())
	}
	x.mu.Unlock()
	if req.Refresh {
		return x.refreshResponse(ctx, req)
	}
	x.main++
	if CheckpointRequest(req) {
		return codex.Response{}, errors.New("unexpected compaction")
	}
	busy := 2
	if x.tc.inherited || x.tc.fresh {
		busy = 1
	}
	if x.main != busy && !(x.tc.mode == "recovery" && x.main == 3) {
		if x.main < busy {
			return x.reply([]codex.Item{call("list_dir", `{"path":"."}`)}), nil
		}
		return x.reply([]codex.Item{roleEnd(x.tc.role)}), nil
	}
	if x.tc.fresh {
		x.clock.advance(10 * time.Minute)
		synctest.Wait() // Inspect generation before returning the first main response.
		x.mu.Lock()
		refreshes := x.refresh
		x.mu.Unlock()
		if refreshes != 0 {
			return codex.Response{}, fmt.Errorf("fresh generation sent %d refreshes without a target", refreshes)
		}
		r := x.reply([]codex.Item{roleEnd(x.tc.role)})
		// Tool retention is a separate contract; an overdue tool timer must not race this assertion.
		r.CacheTTL = ""
		return r, nil
	}
	if x.tc.short || x.tc.noTTL {
		x.clock.advance(map[bool]time.Duration{true: time.Minute, false: 10 * time.Minute}[x.tc.short])
		return x.reply([]codex.Item{roleEnd(x.tc.role)}), nil
	}
	return x.busyResponse(ctx, req)
}

func (x *streamRefreshTrial) holdBusy(ctx context.Context) error {
	for i := 0; i < x.tc.ticks; i++ {
		if err := x.tick(ctx); err != nil {
			return err
		}
	}
	if x.tc.mode == "generation cap" {
		a, err := x.next(ctx)
		if err != nil {
			return err
		}
		x.clock.advance(a.at.Sub(x.clock.Now()) + 10*time.Minute)
		synctest.Wait() // The exhausted worker must finish without recording yet.
	}
	if x.tc.mode == "error" || x.tc.mode == "failed" || x.tc.mode == "skipped" {
		x.clock.advance(10 * time.Minute)
		synctest.Wait()
		x.mu.Lock()
		count := x.refresh
		x.mu.Unlock()
		if count != 1 {
			return errors.New("failed refresh was retried during generation")
		}
	}
	return nil
}

func (x *streamRefreshTrial) busyResponse(ctx context.Context, req codex.Request) (codex.Response, error) {
	if err := x.holdBusy(ctx); err != nil {
		return codex.Response{}, err
	}
	switch x.tc.mode {
	case "cancel", "cancel sink", "cancel context sink":
		x.cancel()
		return codex.Response{}, ctx.Err()
	}
	if x.tc.mode == "stream sink" {
		if err := x.preview(req); err != nil {
			return codex.Response{}, err
		}
	}
	switch x.tc.mode {
	case "main error":
		return codex.Response{}, codex.ErrProviderUnavailable
	case "window sink", "stream sink":
		return codex.Response{}, &codex.ErrWindowTooSmall{Provider: "claude", Model: "small", ContextTokens: 50000}
	case "tried sink":
		return codex.Response{Tried: []codex.Tried{{Provider: "claude", Model: "actual", Usage: codex.Usage{Input: 7}}}}, codex.ErrProviderUnavailable
	}
	x.clock.advance(time.Minute)
	r := x.reply([]codex.Item{call("list_dir", `{"path":"."}`)})
	switch x.tc.mode {
	case "shared budget", "fallback tool", "generation cap", "fallback":
		tool := call("delegate", `{"lanes":[{"paths":["a"],"brief":"change"}]}`)
		if x.tc.role == "reviewer" {
			tool = call("read_output", `{"call_id":"waiting"}`)
		}
		r = x.reply([]codex.Item{tool})
	}
	if x.tc.mode == "recovery" && x.main == 2 {
		r = x.reply([]codex.Item{call("delegate", `{"lanes":[{"paths":["a"],"brief":"change"}]}`)})
	}
	if strings.HasPrefix(x.tc.mode, "fallback") {
		r.Model, r.Account = "other", "other-account"
	}
	return r, nil
}

func (x *streamRefreshTrial) preview(req codex.Request) error {
	if req.Observer == nil {
		return errors.New("designer observer missing")
	}
	if err := req.Observer(codex.StreamEvent{Op: "begin", Target: codex.TargetAccount{Provider: "claude", Model: "actual", Account: "account"}}); err != nil {
		return err
	}
	return req.Observer(codex.StreamEvent{Op: "append", Item: 0, Kind: "text", Text: "preview"})
}

func (x *streamRefreshTrial) refreshResponse(ctx context.Context, req codex.Request) (codex.Response, error) {
	if req.Observer != nil {
		return codex.Response{}, errors.New("refresh inherited stream observer")
	}
	if x.tc.mode == "inflight" || (x.tc.mode == "recovery" && x.main == 2) {
		x.signal <- "started"
		<-ctx.Done()
		close(x.stopped)
		return codex.Response{}, ctx.Err()
	}
	switch x.tc.mode {
	case "error", "refresh note sink":
		x.signal <- "failed"
		return codex.Response{}, errors.New("refresh unavailable")
	case "skipped":
		x.signal <- "failed"
		return codex.Response{}, codex.ErrRefreshSkipped
	}
	x.clock.advance(10 * time.Second)
	r := x.reply([]codex.Item{{Kind: "message", Role: "assistant", Text: "discard refresh"}})
	r.Usage.Input, r.Usage.CachedInput = x.tc.input, x.tc.input
	if x.tc.mode == "failed" {
		r.Status, r.Error = "failed", "refresh refused"
		x.signal <- "failed"
	} else {
		x.mu.Lock()
		toolActive := x.toolActive
		x.mu.Unlock()
		// An already-due fallback refresh can reach the provider before the tool.
		if !toolActive && req.Model != "other" {
			x.signal <- "response"
		} else {
			if strings.HasPrefix(x.tc.mode, "fallback") {
				r.Model, r.Account = "other", "other-account"
			}
			if x.tc.role != "implementer" {
				x.signal <- "tool response"
			}
		}
	}
	return r, nil
}

func (x *streamRefreshTrial) next(ctx context.Context) (toolAlarm, error) {
	if x.alarm != nil {
		a := *x.alarm
		x.alarm = nil
		return a, nil
	}
	for {
		a, err := x.clock.next(ctx)
		if err != nil {
			return a, err
		}
		if a.ctx.Err() == nil {
			return a, nil
		}
	}
}

func (x *streamRefreshTrial) tick(ctx context.Context) error {
	a, err := x.next(ctx)
	if err != nil {
		return err
	}
	left := a.at.Sub(x.clock.Now())
	if left <= 0 || left > cacheRefreshInterval {
		return fmt.Errorf("invalid refresh deadline %v", left)
	}
	x.clock.advance(left - time.Nanosecond)
	select {
	case <-x.signal:
		return errors.New("refresh before deadline")
	default:
	}
	x.clock.advance(time.Nanosecond)
	var signal string
	select {
	case signal = <-x.signal:
	case <-ctx.Done():
		return ctx.Err()
	}
	if signal == "response" {
		next, err := x.next(ctx)
		if err != nil {
			return err
		}
		x.alarm = &next
	}
	// While Complete is still executing, refresh records must remain private.
	x.mu.Lock()
	defer x.mu.Unlock()
	for i := len(x.events) - 1; i >= 0; i-- {
		e := x.events[i]
		if strings.Contains(e.Payload, `"Refresh":true`) {
			return errors.New("refresh recorded before main response")
		}
		if e.Kind == ModelRequest {
			break
		}
	}
	return nil
}

func (x *streamRefreshTrial) sink(kind string, raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	refresh := string(fields["Refresh"]) == "true"
	if x.failRecord(kind, fields, raw) {
		return x.sinkErr
	}
	if (x.tc.mode == "inflight" || x.tc.mode == "recovery") && refresh {
		select {
		case <-x.stopped:
		default:
			return errors.New("refresh recorded before goroutine joined")
		}
	}
	x.mu.Lock()
	x.events = append(x.events, EventRecord{Kind: kind, Payload: string(raw)})
	if kind == ModelResponse && refresh {
		x.recorded = append(x.recorded, x.clock.Now())
	}
	toolActive := x.toolActive || string(fields["Model"]) == `"other"`
	x.mu.Unlock()
	if kind == Note && strings.Contains(string(raw), "cost cap") {
		x.signal <- "cap"
	}
	if kind == ModelResponse && refresh && toolActive {
		x.signal <- "tool recorded"
	}
	return nil
}

func (x *streamRefreshTrial) failRecord(kind string, fields map[string]json.RawMessage, raw json.RawMessage) bool {
	switch x.tc.mode {
	case "request sink", "window sink":
		return kind == ModelRequest && string(fields["Refresh"]) == "true"
	case "response sink", "cancel sink", "cancel context sink":
		return kind == ModelResponse && string(fields["Refresh"]) == "true"
	case "refresh note sink":
		return kind == Note && fields["cache_refresh_error"] != nil
	case "tried sink":
		return fields["provider_tried"] != nil
	case "stream sink":
		return kind == Note && strings.Contains(string(raw), `"op":"reset"`)
	}
	return false
}

func (x *streamRefreshTrial) toolWait(ctx context.Context) (string, error) {
	if x.tc.mode == "recovery" {
		x.alarm = nil
		x.clock.advance(10 * time.Minute)
		synctest.Wait() // Tool retention has observed the unanswered transmission.
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.refresh != 1 {
			return "", errors.New("pending generation refresh did not block tool retention")
		}
		return "pending refresh blocked", nil
	}
	if x.tc.role != "implementer" {
		return x.bufferedToolWait(ctx)
	}
	// Six generation refreshes and five tool refreshes exhaust one shared budget.
	x.alarm = nil
	x.mu.Lock()
	x.toolActive = true
	x.mu.Unlock()
	limit := 6
	if x.tc.mode == "fallback tool" {
		limit = 12
	}
	for i := 0; i < limit; i++ {
		a, err := x.toolAlarm(ctx, i)
		if err != nil {
			return "", err
		}
		if remaining := a.at.Sub(x.clock.Now()); remaining > 0 {
			x.clock.advance(remaining)
		}
		var signal string
		select {
		case signal = <-x.signal:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if signal == "cap" {
			return "tool done", nil
		}
		if signal != "tool recorded" {
			return "", fmt.Errorf("tool signal %s", signal)
		}
	}
	return "", errors.New("shared budget was not enforced")
}

func (x *streamRefreshTrial) bufferedToolWait(ctx context.Context) (string, error) {
	x.alarm = nil
	x.mu.Lock()
	x.toolActive = true
	before, records := x.tc.ticks, len(x.events)
	x.mu.Unlock()
	remaining := 5
	if x.tc.mode == "fallback" {
		remaining = 11
	} else if x.tc.mode == "generation cap" {
		remaining = 0
	}
	for i := 0; i <= remaining; i++ {
		a, err := x.toolAlarm(ctx, i)
		if err != nil {
			return "", err
		}
		if wait := a.at.Sub(x.clock.Now()); wait > 0 {
			x.clock.advance(wait)
		}
		if i < remaining {
			select {
			case signal := <-x.signal:
				if signal != "tool response" {
					return "", fmt.Errorf("unexpected provider signal %s", signal)
				}
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		synctest.Wait() // Includes the cap check, which cannot publish a note yet.
		x.mu.Lock()
		count, recorded := x.refresh, len(x.events)
		x.mu.Unlock()
		if count != before+min(i+1, remaining) || recorded != records {
			return "", fmt.Errorf("buffered tool refreshes=%d records=%d", count-before, recorded-records)
		}
	}
	return "tool done", nil
}

func (x *streamRefreshTrial) toolAlarm(ctx context.Context, index int) (toolAlarm, error) {
	if index != 0 || (!strings.HasPrefix(x.tc.mode, "fallback") && x.tc.mode != "generation cap") {
		return x.next(ctx)
	}
	// Fallback and exhausted generation retention can leave the tool's first
	// deadline in the past; those already-fired alarms still need to be observed.
	a, err := x.clock.next(ctx)
	if err != nil {
		return a, err
	}
	start := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	if strings.HasPrefix(x.tc.mode, "fallback") && !a.at.Equal(start.Add(cacheRefreshInterval)) {
		return a, fmt.Errorf("fallback refresh moved tool deadline: %s", a.at)
	}
	return a, nil
}

func (x *streamRefreshTrial) check(t *testing.T, result Result, err error) {
	t.Helper()
	sinkFailure := strings.HasSuffix(x.tc.mode, "sink")
	switch {
	case sinkFailure:
		assertFailure(t, err, "internal_error")
		if !errors.Is(err, x.sinkErr) {
			t.Fatalf("sink cause lost: %v", err)
		}
		var small *codex.ErrWindowTooSmall
		if errors.As(err, &small) {
			t.Fatalf("record error retained retry sentinel: %v", err)
		}
		loopEqual(t, x.main, 2)
	case x.tc.mode == "main error":
		assertFailure(t, err, "provider_unavailable")
	case x.tc.mode == "cancel":
		assertFailure(t, err, "interrupted")
	default:
		if err != nil {
			t.Fatal(err)
		}
		loopEqual(t, result.Kind, roleEnd(x.tc.role).Name)
	}
	want := x.tc.ticks
	if x.tc.mode == "recovery" {
		want = 2
	}
	if x.tc.mode == "shared budget" {
		want = 11
	}
	if strings.HasPrefix(x.tc.mode, "fallback") {
		want = x.tc.ticks + 11
	}
	loopEqual(t, x.refresh, want)
	for _, a := range x.clock.timers {
		if a.ctx.Err() == nil {
			t.Fatal("unjoined refresh timer")
		}
	}
	x.checkRequests(t)
	if sinkFailure && x.tc.mode != "tried sink" && x.tc.mode != "stream sink" {
		return
	}
	x.checkRecords(t, result)
	x.checkNotes(t)
}

func (x *streamRefreshTrial) checkRequests(t *testing.T) {
	t.Helper()
	var busy codex.Request
	n, refreshes := 0, 0
	for _, req := range x.requests {
		if !req.Refresh {
			n++
			if n == 2 || x.tc.inherited || (x.tc.mode == "recovery" && n == 3) {
				busy = req
			}
			continue
		}
		expected := busy
		// Function fields are not comparable; the sent refresh must have no observer.
		expected.Observer = nil
		expected.Provider, expected.Model, expected.Effort, expected.ServiceTier = "claude", "actual", "low", "auto"
		if strings.HasPrefix(x.tc.mode, "fallback") && refreshes >= x.tc.ticks {
			expected.Model = "other"
		}
		expected.CacheTTL, expected.Fallback, expected.Refresh = "5m", nil, true
		loopEqual(t, reflect.DeepEqual(req, expected), true)
		refreshes++
	}
}

func (x *streamRefreshTrial) checkRecords(t *testing.T, result Result) {
	t.Helper()
	requests, responses := 0, 0
	mainResponse := false
	refreshInput := 0
	var judgments []cacheRecord
	for _, e := range x.events {
		fields := usageObject(t, json.RawMessage(e.Payload))
		isRefresh := fields["Refresh"] == true
		if e.Kind == ModelRequest && !isRefresh {
			mainResponse = false
		}
		if e.Kind == ModelResponse && !isRefresh {
			if fields["Cache"] == nil {
				continue // Checkpoint deltas do not belong to the main-response chain.
			}
			mainResponse = true
			c, _ := cacheEvent(t, json.RawMessage(e.Payload))
			judgments = append(judgments, c)
		}
		if !isRefresh {
			continue
		}
		if !x.mainFailed() && !mainResponse {
			t.Fatal("refresh before main response")
		}
		switch e.Kind {
		case ModelRequest:
			requests++
		case ModelResponse:
			refreshInput += x.checkRefreshRecord(t, e, responses)
			responses++
		}
	}
	loopEqual(t, requests, x.refresh)
	expectedResponses := x.refresh
	switch x.tc.mode {
	case "error", "skipped", "inflight":
		expectedResponses = 0
	case "recovery":
		expectedResponses = 1
	}
	loopEqual(t, responses, expectedResponses)
	x.checkAccounted(t, result, judgments, refreshInput, expectedResponses)
}

func (x *streamRefreshTrial) checkRefreshRecord(t *testing.T, event EventRecord, index int) int {
	t.Helper()
	var r struct {
		codex.Response
		Sent time.Time
	}
	loopEqual(t, json.Unmarshal([]byte(event.Payload), &r), nil)
	sentIndex := index
	if x.tc.mode == "recovery" {
		sentIndex++
	}
	loopEqual(t, r.Sent, x.sent[sentIndex])
	if !x.recorded[index].After(r.Sent) {
		t.Fatal("Sent must precede deferred recording")
	}
	loopEqual(t, len(r.Items), 0)
	return r.Usage.Input
}

func (x *streamRefreshTrial) mainFailed() bool {
	switch x.tc.mode {
	case "main error", "cancel", "tried sink", "stream sink":
		return true
	}
	return false
}

func (x *streamRefreshTrial) checkNotes(t *testing.T) {
	t.Helper()
	caps, refreshErrors := 0, 0
	for _, event := range x.events {
		if event.Kind != Note {
			continue
		}
		fields := usageObject(t, json.RawMessage(event.Payload))
		if fields["cache_refresh_error"] != nil {
			refreshErrors++
		}
		if fields["message"] != "cache refresh stopped: cost cap" {
			continue
		}
		caps++
		loopEqual(t, fields["refreshes"], float64(x.refresh))
		read, write, _ := codex.CacheRates("claude", "actual")
		spent, budget := fields["spent"].(float64), fields["budget"].(float64)
		wantBudget := (write - read) * float64(x.tc.input)
		if spent > budget || math.Abs(spent-11*read*float64(x.tc.input)) > 1e-6 || budget != wantBudget {
			t.Fatalf("cost cap spent=%v budget=%v want budget=%v", spent, budget, wantBudget)
		}
	}
	wantCaps, wantErrors := 0, 0
	switch x.tc.mode {
	case "shared budget", "fallback tool", "fallback":
		wantCaps = 1
	case "generation cap":
		wantCaps = 2
	case "error", "failed", "inflight", "recovery":
		wantErrors = 1
	}
	loopEqual(t, []int{caps, refreshErrors}, []int{wantCaps, wantErrors})
}

func (x *streamRefreshTrial) checkAccounted(t *testing.T, result Result, judgments []cacheRecord, refreshInput, expectedResponses int) {
	t.Helper()
	if x.mainFailed() {
		want := 100000 + refreshInput
		if x.tc.mode == "tried sink" {
			want += 7
		}
		loopEqual(t, result.Usage.Input, want)
		return
	}
	if strings.HasPrefix(x.tc.mode, "fallback") || x.tc.mode == "generation cap" {
		loopEqual(t, judgments[len(judgments)-1].Kept, false)
	} else if x.tc.ticks > 0 && expectedResponses > 0 && x.tc.mode != "failed" {
		last := judgments[len(judgments)-1]
		if !last.Kept || last.Result != "hit_5_60" {
			t.Fatalf("next request cache=%+v", last)
		}
	}
	mainInput := 0
	for i := 1; i <= x.main; i++ {
		if i == 1 && !x.tc.inherited {
			mainInput += 100000
		} else {
			mainInput += x.tc.input
		}
	}
	loopEqual(t, result.Usage.Input, mainInput+refreshInput)
	for _, item := range result.Conversation.Items {
		if item.Text == "discard refresh" {
			t.Fatal("refresh output leaked")
		}
	}
}

func checkBufferedToolRefresh(t *testing.T) {
	for _, role := range []string{"designer", "reviewer"} {
		for _, mode := range []string{"ten minutes", "short", "empty ttl claude", "no sink", "error", "failed", "skipped", "inflight", "parent cancel", "model_request sink", "model_response sink", "note sink", "note"} {
			if mode == "note" && role != "designer" {
				continue
			}
			t.Run(role+"/"+mode, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) { runBufferedToolRefresh(t, role, mode) })
			})
		}
	}
}

func runBufferedToolRefresh(t *testing.T, role, mode string) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	x := &toolRefreshTrial{mode: mode, role: role, clock: &toolClock{armed: make(chan toolAlarm, 32)}, signal: make(chan string, 32), stopped: make(chan struct{}), cancel: cancel, sinkErr: errors.New("buffered sink failure"), note: make(chan struct{})}
	s, _ := testSpec(t)
	s.Role, s.Clock, s.Provider, s.Sink = role, x.clock, designStreamProvider(x.complete), x.sink
	s.ProviderName, s.Model, s.Effort, s.ServiceTier = "codex", "configured", "high", "priority"
	s.Fallback = []codex.Target{{Provider: "codex", Model: "fallback"}}
	if mode == "no sink" {
		s.Sink = nil
	}
	waits := 0
	var waitErr error
	s.ReadOutput = func(string) (string, error) {
		waits++
		waitErr = x.bufferedWait(ctx)
		return "tool done", waitErr
	}
	if mode == "note" {
		s.Sink = func(kind string, data json.RawMessage) error {
			err := x.sink(kind, data)
			if kind == Note && strings.Contains(string(data), "assistant_detect") {
				close(x.note)
				synctest.Wait() // Finish the response before the tool can cancel retention.
			}
			return err
		}
	}
	if role == "designer" {
		s.Assistant = &Assistant{Policy: AssistantPolicy{Rules: []AssistantRule{{Kind: "run", Target: []string{"go", "test"}, Action: "ask"}}}, ProjectDir: s.Worktree, Ask: func(ctx context.Context, _ AssistantAsk) string {
			waits++
			waitErr = x.bufferedWait(ctx)
			return "allow"
		}, Command: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
			return gate.CommandResult{}, nil
		}}
	}
	r, err := Run(ctx, s)
	loopEqual(t, waits, 1)
	if waitErr != nil {
		t.Fatal(waitErr)
	}
	synctest.Wait()
	if mode == "no sink" {
		loopEqual(t, err, nil)
		loopEqual(t, x.refresh, 0)
		return
	}
	if strings.HasSuffix(mode, " sink") {
		assertFailure(t, err, "internal_error")
		if !errors.Is(err, x.sinkErr) {
			t.Fatalf("recording cause lost: %v", err)
		}
		for _, e := range x.events {
			if e.Kind == ToolResult {
				t.Fatalf("tool result recorded after refresh sink failure: %+v", x.events)
			}
		}
		loopEqual(t, x.main, 1)
		x.checkRequests(t)
		return
	}
	if mode == "parent cancel" {
		assertFailure(t, err, "interrupted")
	} else {
		loopEqual(t, err, nil)
		loopEqual(t, r.Kind, roleEnd(role).Name)
	}
	x.check(t, r)
	x.checkBufferedRecords(t)
}

func (x *toolRefreshTrial) bufferedWait(ctx context.Context) error {
	end := x.clock.Now().Add(10 * time.Minute)
	if x.mode == "short" || x.mode == "empty ttl claude" || x.mode == "no sink" {
		x.clock.advance(map[bool]time.Duration{true: time.Minute, false: 10 * time.Minute}[x.mode == "short"])
		synctest.Wait()
		return nil
	}
	rounds := 2
	if x.failed() && !x.canceling() || strings.HasSuffix(x.mode, " sink") {
		rounds = 1
	}
	for i := 0; i < rounds; i++ {
		if err := x.tick(ctx); err != nil {
			return err
		}
		synctest.Wait() // The provider has returned, or the inflight request is blocked.
		for _, e := range x.events {
			if strings.Contains(e.Payload, `"Refresh":true`) {
				return errors.New("refresh recorded while tool is waiting")
			}
		}
	}
	x.clock.advance(end.Sub(x.clock.Now()))
	synctest.Wait()
	if x.mode == "parent cancel" {
		x.cancel()
	}
	return nil
}

func (x *toolRefreshTrial) checkBufferedRecords(t *testing.T) {
	t.Helper()
	n := 0
	pending := false
	for _, e := range x.events {
		if !strings.Contains(e.Payload, `"Refresh":true`) {
			continue
		}
		if e.Kind == ModelRequest {
			if pending {
				t.Fatal("refresh request recorded before the preceding response")
			}
			pending = true
			continue
		}
		if !pending || e.Kind != ModelResponse {
			t.Fatal("refresh response recorded without its request")
		}
		pending = false
		var r struct {
			codex.Response
			Sent time.Time
		}
		loopEqual(t, json.Unmarshal([]byte(e.Payload), &r), nil)
		loopEqual(t, r.Sent, x.sent[n])
		loopEqual(t, r.Sent, time.Time{}.Add(time.Duration(n+1)*cacheRefreshInterval))
		if !x.recorded[n].After(r.Sent) {
			t.Fatal("refresh was not deferred")
		}
		n++
	}
	want := x.refresh
	if x.canceling() || x.mode == "error" || x.mode == "skipped" {
		want--
	}
	loopEqual(t, n, want)
}
