package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestUsageRecording(t *testing.T) {
	t.Run("response and tried", checkUsageResponse)
	t.Run("observed zero", checkUsageZero)
	t.Run("failed tried note", checkUsageTriedNote)
	t.Run("refresh", checkUsageRefresh)
	t.Run("compaction", checkUsageCompaction)
	t.Run("previous input", checkUsagePreviousInput)
	t.Run("cache kept", checkUsageCacheKept)
}

func recordingUsage() codex.Usage {
	return codex.Usage{Input: 5000, Output: 2, CachedInput: 4000, CacheWrite1h: 3,
		Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite1h: true}}
}

func usageObject(t *testing.T, raw json.RawMessage) map[string]any {
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func checkRecordedUsage(t *testing.T, value any) {
	want := map[string]any{
		"Input": float64(5000), "Output": float64(2), "CachedInput": float64(4000),
		"CacheWrite5m": float64(0), "CacheWrite1h": float64(3),
		"Known": map[string]any{"Input": true, "CachedInput": true, "Output": true, "CacheWrite5m": false, "CacheWrite1h": true},
	}
	if !reflect.DeepEqual(value, want) {
		t.Fatalf("recorded usage=%v want=%v", value, want)
	}
}

func checkUsageResponse(t *testing.T) {
	r := response(roleEnd("implementer"))
	r.Usage = recordingUsage()
	r.Tried = []codex.Tried{{Provider: "claude", Model: "failed", Account: "a", Usage: recordingUsage()}}
	s, _ := testSpec(t, r)
	var payload json.RawMessage
	s.Sink = func(kind string, raw json.RawMessage) error {
		if kind == ModelResponse {
			payload = append(json.RawMessage(nil), raw...)
		}
		return nil
	}
	_, err := Run(t.Context(), s)
	loopEqual(t, err, nil)
	value := usageObject(t, payload)
	checkRecordedUsage(t, value["Usage"])
	tried := value["Tried"].([]any)[0].(map[string]any)
	checkRecordedUsage(t, tried["Usage"])
	loopEqual(t, tried["Model"], "failed")
}

func checkUsageZero(t *testing.T) {
	r := response(roleEnd("implementer"))
	r.Usage = codex.Usage{Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
	s, _ := testSpec(t, r)
	var payload json.RawMessage
	s.Sink = func(kind string, raw json.RawMessage) error {
		if kind == ModelResponse {
			payload = append(json.RawMessage(nil), raw...)
		}
		return nil
	}
	_, err := Run(t.Context(), s)
	loopEqual(t, err, nil)
	u := usageObject(t, payload)["Usage"].(map[string]any)
	loopEqual(t, u["Known"], map[string]any{"Input": true, "CachedInput": true, "Output": true, "CacheWrite5m": false, "CacheWrite1h": false})
}

func checkUsageTriedNote(t *testing.T) {
	s, _ := testSpec(t)
	s.Provider = designStreamProvider(func(context.Context, codex.Request) (codex.Response, error) {
		return codex.Response{Tried: []codex.Tried{{Provider: "claude", Model: "failed", Usage: recordingUsage()}}}, codex.ErrProviderUnavailable
	})
	var notes []json.RawMessage
	s.Sink = func(kind string, raw json.RawMessage) error {
		if kind == Note {
			notes = append(notes, append(json.RawMessage(nil), raw...))
		}
		return nil
	}
	_, err := Run(t.Context(), s)
	assertFailure(t, err, "provider_unavailable")
	loopEqual(t, len(notes), 2)
	value := usageObject(t, notes[0])
	tried := value["provider_tried"].([]any)[0].(map[string]any)
	checkRecordedUsage(t, tried["Usage"])
}

func checkUsageRefresh(t *testing.T) {
	ctx := loopContext(t)
	x := &toolRefreshTrial{mode: "delegate", clock: &toolClock{armed: make(chan toolAlarm, 16)}, signal: make(chan string, 16)}
	s, _ := testSpec(t)
	s.Clock, s.Sink = x.clock, x.sink
	s.Delegate = func(ctx context.Context, _ []Lane) (string, error) { return x.block(ctx) }
	s.Provider = designStreamProvider(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		r, err := x.complete(ctx, req)
		if req.Refresh {
			r.Usage = recordingUsage()
		}
		return r, err
	})
	_, err := Run(ctx, s)
	loopEqual(t, err, nil)
	found, compared := 0, 0
	for _, event := range x.events {
		if event.Kind != ModelResponse {
			continue
		}
		value := usageObject(t, json.RawMessage(event.Payload))
		if value["Refresh"] == true {
			found++
			checkRecordedUsage(t, value["Usage"])
			loopEqual(t, value["Sent"], time.Time{}.Add(cacheRefreshInterval).Format(time.RFC3339Nano))
		} else if cache := value["Cache"].(map[string]any); cache["PrevInput"] != nil {
			compared++
			loopEqual(t, cache["PrevInputKnown"], false)
		}
	}
	loopEqual(t, found, 1)
	loopEqual(t, compared, 2)
}

func checkUsageCompaction(t *testing.T) {
	s, p := compactionSpec(t, 30000, 50000, deltaResponse(`{"notes":["summary"]}`), response(roleEnd("implementer")))
	s.Provider = designStreamProvider(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		r, err := p.Complete(ctx, req)
		if CheckpointRequest(req) {
			r.Usage = recordingUsage()
		}
		return r, err
	})
	var payloads []json.RawMessage
	s.Sink = func(kind string, raw json.RawMessage) error {
		if kind == ModelResponse {
			payloads = append(payloads, append(json.RawMessage(nil), raw...))
		}
		return nil
	}
	_, err := Run(t.Context(), s)
	loopEqual(t, err, nil)
	loopEqual(t, len(payloads), 2)
	checkRecordedUsage(t, usageObject(t, payloads[0])["Usage"])
}

func checkUsageCacheKept(t *testing.T) {
	at := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	target := codex.TargetAccount{Provider: "claude", Model: "m", Account: "a"}
	req := codex.Request{Instructions: "contract", Items: []codex.Item{{Kind: "message", Role: "user", Text: "packet"}}}
	resp := codex.Response{Provider: target.Provider, Model: target.Model, Account: target.Account,
		CacheTTL: "5m", Usage: codex.Usage{Input: 5000, CachedInput: 4000, Known: codex.UsageKnown{Input: true, CachedInput: true}}}
	for _, tc := range []struct {
		name   string
		ttl    string
		judged bool
	}{
		{"judged", "5m", true},
		{"unjudged", "1h", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prev := cacheNext(req, at.Add(-10*time.Minute), codex.Response{Provider: target.Provider, Model: target.Model, Account: target.Account,
				CacheTTL: tc.ttl, Usage: codex.Usage{Input: 5000}})
			refreshData, err := json.Marshal(RefreshResponse(resp, at))
			loopEqual(t, err, nil)
			var refreshRecord struct {
				codex.Response
				Sent time.Time
			}
			loopEqual(t, json.Unmarshal(refreshData, &refreshRecord), nil)
			refresh := cacheNext(req, refreshRecord.Sent, refreshRecord.Response)
			refresh.target = target
			prev.refresh = &refresh
			record, judged := prev.judge(req, at.Add(time.Minute), resp)
			loopEqual(t, []any{judged, record.Kept}, []any{tc.judged, true})
			stored, err := json.Marshal(storedResponse(resp, record, judged))
			loopEqual(t, err, nil)
			loopEqual(t, usageObject(t, stored)["Cache"].(map[string]any)["Kept"], true)
		})
	}
}

func checkUsagePreviousInput(t *testing.T) {
	for _, inherited := range []bool{false, true} {
		for _, observed := range []bool{true, false} {
			t.Run(map[bool]string{true: "basis/", false: "live/"}[inherited]+map[bool]string{true: "known", false: "unknown"}[observed], func(t *testing.T) {
				first := response(call("list_dir", `{"path":"."}`))
				first.Usage = recordingUsage()
				first.Usage.Known = codex.UsageKnown{Input: observed}
				second := response(roleEnd("implementer"))
				second.Usage = recordingUsage()
				s, p := testSpec(t, first, second)
				if inherited {
					s.PriorCache = &CacheBasis{At: time.Time{}, Response: first}
					p.responses = []codex.Response{second}
				}
				var payloads []json.RawMessage
				s.Sink = func(kind string, raw json.RawMessage) error {
					if kind == ModelResponse {
						payloads = append(payloads, append(json.RawMessage(nil), raw...))
					}
					return nil
				}
				_, err := Run(t.Context(), s)
				loopEqual(t, err, nil)
				loopEqual(t, len(payloads), map[bool]int{true: 1, false: 2}[inherited])
				value := usageObject(t, payloads[len(payloads)-1])
				cache := value["Cache"].(map[string]any)
				loopEqual(t, cache["PrevInput"], float64(5000))
				loopEqual(t, cache["PrevInputKnown"], observed)
				if !inherited {
					firstCache := usageObject(t, payloads[0])["Cache"].(map[string]any)
					loopEqual(t, firstCache["PrevInputKnown"], nil)
				}
			})
		}
	}
}
