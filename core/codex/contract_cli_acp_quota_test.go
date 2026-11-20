package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const acpObservedQuotaNotice = "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h45m22s."

func checkACPQuota(t *testing.T) {
	t.Run("notice", checkACPQuotaNotice)
	t.Run("nonQuota", checkACPQuotaFalsePositives)
	t.Run("split", checkACPQuotaSplit)
	t.Run("noSessionReuse", checkACPQuotaNoSessionReuse)
	t.Run("errorPriority", checkACPQuotaErrorPriority)
}

func checkACPQuotaNotice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		chunks []string
		want   string
		tool   bool
	}{
		{
			name:   "chunkedObserved",
			chunks: []string{"\n  ⚠ Individual quota ", "reached. Please upgrade your subscription ", "to increase your limits. Resets in 4h45m22s. \t\n"},
			want:   acpObservedQuotaNotice,
		},
		{
			name:   "daysAndVariationSelector",
			chunks: []string{"⚠️ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 1d2h3m4s."},
			want:   "⚠️ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 1d2h3m4s.",
		},
		{
			name:   "minutesOnlyAfterTool",
			chunks: []string{"⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 45m."},
			want:   "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 45m.",
			tool:   true,
		},
		{
			name:   "secondsOnly",
			chunks: []string{"⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 12s."},
			want:   "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 12s.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := acpRequest(t)
			var events []StreamEvent
			req.CLI.Tool = func(event StreamEvent) error { events = append(events, event); return nil }
			fixture := acpFixture(t, func(p *cliPeer) error {
				prompt, err := acpStartPrompt(p, "session/new", false)
				if err != nil {
					return err
				}
				if tc.tool {
					if err := acpEmitQuotaTool(p); err != nil {
						return err
					}
				}
				for _, chunk := range tc.chunks {
					if err := acpChunk(p, chunk); err != nil {
						return err
					}
				}
				return acpReply(p, prompt, `{"stopReason":"end_turn","usage":`+acpTurnUsage+`}`, false)
			})
			resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(t.Context(), req)
			cliAssertStopped(t, fixture)
			assertACPQuotaFailure(t, resp, err, tc.want)
			wantUsage := Usage{Input: 9077, CachedInput: 4050, Output: 30, Known: UsageKnown{Input: true, CachedInput: true, Output: true}}
			if resp.Usage != wantUsage || !reflect.DeepEqual(resp.Served, []string{"flash"}) {
				t.Fatalf("usage/served %+v", resp)
			}
			if tc.tool && len(events) != 2 {
				t.Fatalf("tool progress lost: %+v", events)
			}
		})
	}
}

func acpEmitQuotaTool(p *cliPeer) error {
	if err := acpChunk(p, "working before quota"); err != nil {
		return err
	}
	if err := acpNotify(p, `{"sessionUpdate":"tool_call","toolCallId":"t1","name":"read_file","rawInput":{"Path":"a.txt"}}`); err != nil {
		return err
	}
	return acpNotify(p, `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed","rawOutput":{"ok":true}}`)
}

func assertACPQuotaFailure(t *testing.T, resp Response, err error, wantBody string) {
	t.Helper()
	var reached *ErrQuotaReached
	if !errors.As(err, &reached) || !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("want ErrQuotaReached, got %T %v", err, err)
	}
	if reached.Body != wantBody || resp.Status != "failed" || len(resp.Items) != 0 {
		t.Fatalf("response %+v quota %+v want %q", resp, reached, wantBody)
	}
}

func checkACPQuotaFalsePositives(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		toolOutput       bool
	}{
		{"proseQuote", "The CLI printed: " + acpObservedQuotaNotice, "The CLI printed: " + acpObservedQuotaNotice, false},
		{"blockquote", "> " + acpObservedQuotaNotice, "> " + acpObservedQuotaNotice, false},
		{"codeFence", "```\n" + acpObservedQuotaNotice + "\n```", acpObservedQuotaNotice, false},
		{"generic429", "HTTP 429: Individual quota reached, retry later.", "HTTP 429: Individual quota reached, retry later.", false},
		{"missingSymbol", "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h45m22s.", "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h45m22s.", false},
		{"wordDuration", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in soon.", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in soon.", false},
		{"emptyDuration", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in .", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in .", false},
		{"missingPeriod", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h45m22s", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h45m22s", false},
		{"trailingText", acpObservedQuotaNotice + " Extra.", acpObservedQuotaNotice + " Extra.", false},
		{"negativeDuration", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in -5m.", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in -5m.", false},
		{"reversedUnits", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 22s4h.", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 22s4h.", false},
		{"duplicateUnits", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 1h2h.", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 1h2h.", false},
		{"spacedUnits", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h 45m.", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h 45m.", false},
		{"toolOutputNotice", "tool done", "tool done", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := acpFixture(t, func(p *cliPeer) error {
				prompt, err := acpStartPrompt(p, "session/new", false)
				if err != nil {
					return err
				}
				if tc.toolOutput {
					raw, _ := json.Marshal(acpObservedQuotaNotice)
					if err := acpNotify(p, `{"sessionUpdate":"tool_call","toolCallId":"t1","name":"run","rawInput":{}}`); err != nil {
						return err
					}
					if err := acpNotify(p, `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed","rawOutput":`+string(raw)+`}`); err != nil {
						return err
					}
				}
				return acpFinish(p, prompt, tc.text)
			})
			resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(t.Context(), acpRequest(t))
			cliAssertStopped(t, fixture)
			checkACPAnswer(t, resp, err, tc.want)
		})
	}
}

func checkACPQuotaSplit(t *testing.T) {
	line := strings.Repeat("x", 60_000) + "\n"
	for _, failPart := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("part%d", failPart+1), func(t *testing.T) {
			req := acpRequest(t)
			req.Items[0].Text = strings.Repeat(line, 7) + "last line"
			var events []StreamEvent
			req.CLI.Tool = func(e StreamEvent) error { events = append(events, e); return nil }
			var calls []map[string]any
			steps := acpQuotaSplitSteps(failPart)
			fixture := acpFixture(t, acpCaptureTurn("session/new", &calls, steps...))
			resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(t.Context(), req)
			cliAssertStopped(t, fixture)
			assertACPQuotaFailure(t, resp, err, acpObservedQuotaNotice)
			if len(calls) != failPart+1 || len(fixture.launches) != 1 {
				t.Fatalf("prompts %d launches %d want %d/1", len(calls), len(fixture.launches), failPart+1)
			}
			wantUsage := Usage{
				Input:       9077*failPart + 10,
				CachedInput: 4050*failPart + 3,
				Output:      30*failPart + 7,
				Known:       UsageKnown{Input: true, CachedInput: true, Output: true},
			}
			if resp.Usage != wantUsage {
				t.Fatalf("usage %+v want %+v", resp.Usage, wantUsage)
			}
			if failPart > 0 && len(events) != 1 {
				t.Fatalf("earlier tool event lost: %+v", events)
			}
		})
	}
}

func acpQuotaSplitSteps(failPart int) []func(*cliPeer, map[string]any) error {
	var steps []func(*cliPeer, map[string]any) error
	for i := 0; i < failPart; i++ {
		if i == 0 {
			steps = append(steps, acpSplitFirst)
		} else {
			steps = append(steps, acpPartAnswer("ok", acpTurnUsage))
		}
	}
	steps = append(steps, func(p *cliPeer, call map[string]any) error {
		if err := acpChunk(p, "⚠ Individual quota reached. "); err != nil {
			return err
		}
		if err := acpChunk(p, "Please upgrade your subscription to increase your limits. Resets in 4h45m22s."); err != nil {
			return err
		}
		return acpReply(p, call, `{"stopReason":"end_turn","usage":{"inputTokens":2,"cachedReadTokens":3,"cachedWriteTokens":5,"outputTokens":7}}`, false)
	})
	return steps
}

func checkACPQuotaNoSessionReuse(t *testing.T) {
	for _, resumed := range []bool{false, true} {
		t.Run(fmt.Sprintf("resumed=%v", resumed), func(t *testing.T) {
			var scripts []func(*cliPeer) error
			if resumed {
				scripts = append(scripts, acpSimple("session/new", false, "first answer", nil))
			}
			method := "session/new"
			if resumed {
				method = "session/load"
			}
			scripts = append(scripts,
				acpSimple(method, false, acpObservedQuotaNotice, nil),
				acpSimple("session/new", false, "fresh answer", func(prompt map[string]any) error {
					data, _ := json.Marshal(prompt)
					if !strings.Contains(string(data), "first user text") {
						return fmt.Errorf("fresh turn missing history %s", data)
					}
					return nil
				}),
			)
			fixture := acpFixture(t, scripts...)
			client := &CLIClient{Provider: "agy", StartAgent: fixture.start}
			req := acpRequest(t)
			if resumed {
				first, err := client.Complete(t.Context(), req)
				if err != nil {
					t.Fatal(err)
				}
				req.Items = append(req.Items, first.Items...)
				req.Items = append(req.Items, Item{Kind: "message", Role: "user", Text: "second"})
			}
			resp, err := client.Complete(t.Context(), req)
			assertACPQuotaFailure(t, resp, err, acpObservedQuotaNotice)
			resp, err = client.Complete(t.Context(), req)
			checkACPAnswer(t, resp, err, "fresh answer")
			if len(fixture.launches) != len(scripts) {
				t.Fatalf("launches %d want %d", len(fixture.launches), len(scripts))
			}
			cliAssertStopped(t, fixture)
		})
	}
}

func checkACPQuotaErrorPriority(t *testing.T) {
	for _, mode := range []string{"eof", "rpc", "missingStop", "badUsage", "observer", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := authTestContext(t)
			defer cancel()
			sentChunk := make(chan struct{})
			fixture := acpFixture(t, func(p *cliPeer) error {
				prompt, err := acpStartPrompt(p, "session/new", false)
				if err != nil {
					return err
				}
				if err := acpChunk(p, acpObservedQuotaNotice); err != nil {
					return err
				}
				return acpQuotaPriorityOutcome(ctx, p, prompt, mode, sentChunk)
			})
			req := acpRequest(t)
			if mode == "observer" {
				req.CLI.Tool = func(StreamEvent) error { return errors.New("sink failed") }
			}
			if mode == "cancel" {
				go func() {
					<-sentChunk
					cancel()
				}()
			}
			resp, err := (&CLIClient{Provider: "agy", StartAgent: fixture.start}).Complete(ctx, req)
			cliAssertStopped(t, fixture)
			assertACPQuotaPriorityError(t, mode, resp, err)
		})
	}
}

func acpQuotaPriorityOutcome(ctx context.Context, p *cliPeer, prompt map[string]any, mode string, sentChunk chan struct{}) error {
	switch mode {
	case "eof":
		return nil
	case "rpc":
		return acpReply(p, prompt, `{"code":-32000,"message":"prompt failed"}`, true)
	case "missingStop":
		return acpReply(p, prompt, `{"usage":`+acpTurnUsage+`}`, false)
	case "badUsage":
		return acpReply(p, prompt, `{"stopReason":"end_turn","usage":{"inputTokens":"invalid"}}`, false)
	case "observer":
		// tool_call_update preserves s.text so the quota text is still buffered when the observer fails.
		return acpNotify(p, `{"sessionUpdate":"tool_call_update","toolCallId":"id","status":"completed","rawOutput":{}}`)
	case "cancel":
		close(sentChunk)
		<-ctx.Done()
		_ = acpReply(p, prompt, `{"stopReason":"end_turn","usage":`+acpTurnUsage+`}`, false)
		return nil
	default:
		return fmt.Errorf("unknown mode %s", mode)
	}
}

func assertACPQuotaPriorityError(t *testing.T, mode string, resp Response, err error) {
	t.Helper()
	var reached *ErrQuotaReached
	if err == nil || resp.Status != "failed" || len(resp.Items) != 0 || errors.As(err, &reached) {
		t.Fatalf("mode %s unexpectedly classified as quota: resp %+v err %v", mode, resp, err)
	}
	var observer *ErrStreamObserver
	switch mode {
	case "cancel":
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel error %v", err)
		}
	case "observer":
		if !errors.As(err, &observer) || errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("observer error %v", err)
		}
	default:
		if !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("mode %s error %v", mode, err)
		}
	}
}
