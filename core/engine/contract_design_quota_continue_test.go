package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignQuotaContinue(t *testing.T) {
	t.Run("first request quota", checkDesignQuotaFirstRequest)
	t.Run("predecessor selection", checkDesignQuotaPrevious)
	t.Run("reset text", checkDesignQuotaResetText)
}

func checkDesignQuotaFirstRequest(t *testing.T) {
	for _, source := range []string{"events", "boundary", "no measure"} {
		t.Run(source, func(t *testing.T) {
			earlier := source != "no measure"
			t.Parallel()
			f := newDesignFixture(t, nil)
			f.moveMain(f.commit(map[string]string{"read.txt": "earlier file contents"}))
			requests := make(chan codex.Request, 10)
			quotaCall := 0
			if earlier {
				quotaCall = 2
			}
			f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				requests <- req
				if n == quotaCall {
					return codex.Response{}, &codex.ErrQuotaReached{}
				}
				if earlier && n == 0 {
					return response(toolCall("read_file", map[string]any{"path": "read.txt"})), nil
				}
				return response(toolCall("reply", map[string]any{"text": "answer"})), nil
			})
			chat, ratio := designQuotaAnswer(t, f, requests, source)
			b := queueDesign(t, f, chat, "B unanswered input")
			f.tick()
			finishDesigner(t, f)
			last := awaitSignal(t, f.waitCtx, requests)
			b = readDesignTurn(t, f, b)
			prior, _, _, reason := f.e.designPrior(f.ctx, b)
			if reason != "" || prior.CharsPerToken != 0 {
				t.Fatal("B must end at its first request without a measure", prior, reason, b)
			}
			f.clock.advance(f.e.settings().Limits.ProviderBackoffInitial)
			c := queueDesign(t, f, b.ChatID, "C arbitrary next input")
			f.tick()
			finishDesigner(t, f)
			next := awaitSignal(t, f.waitCtx, requests)
			c = readDesignTurn(t, f, c)
			events, err := f.db.Events(f.ctx, c.RunID)
			if err != nil {
				t.Fatal(err)
			}
			text := briefJSON(next.Items)
			requireText(t, text, "B unanswered input", "C arbitrary next input")
			if strings.Contains(text, b.Error) {
				t.Fatal("display error entered model context", text)
			}
			if earlier {
				if continuedNote(events) != b.RunID || strings.Contains(text, "## 답하지 못한 메시지") || briefJSON(next.Items[:len(last.Items)]) != briefJSON(last.Items) {
					t.Fatal("C did not continue B's request using A's measure", text, events)
				}
				requireText(t, text, "earlier file contents")
				spec := agent.Spec{ContextTokens: 166667}
				if err := f.e.designContinue(f.ctx, &attemptState{runID: c.RunID, base: f.head()}, c, &spec); err != nil {
					t.Fatal(err)
				}
				if spec.Prior.CharsPerToken != ratio {
					t.Fatal("C did not use A's exact measure", spec.Prior.CharsPerToken, ratio)
				}
			} else if continuedNote(events) != 0 || !strings.Contains(f.log.String(), "continuation input does not fit") {
				t.Fatal("unmeasured conversation did not start fresh", events, f.log.String())
			}
		})
	}
}

func designQuotaAnswer(t *testing.T, f *fixture, requests <-chan codex.Request, source string) (int64, float64) {
	if source == "no measure" {
		return 0, 0
	}
	a := queueDesign(t, f, 0, "A successful input")
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	awaitSignal(t, f.waitCtx, requests)
	a = readDesignTurn(t, f, a)
	prior, _, _, reason := f.e.designPrior(f.ctx, a)
	if reason != "" || prior.CharsPerToken <= 0 {
		t.Fatal("A has no input measure", prior, reason)
	}
	if source == "boundary" {
		prior.CharsPerToken *= 2
		if err := f.db.AppendEvent(f.ctx, a.RunID, agent.Note, briefJSON(map[string]any{"design_boundary": prior}), f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return a.ChatID, prior.CharsPerToken
}

func checkDesignQuotaPrevious(t *testing.T) {
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected, graph.InternalError, ""} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			rows := []store.DesignDelivery{
				{DesignTurn: store.DesignTurn{ID: 1, RunID: 1, Answer: "answered"}},
				{DesignTurn: store.DesignTurn{ID: 2, RunID: 2, Text: "failed", Error: "display only"}, PreviousTurnID: new(int64)},
				{DesignTurn: store.DesignTurn{ID: 3, Text: "later missed", Error: "another error"}, PreviousTurnID: new(int64)},
				{DesignTurn: store.DesignTurn{ID: 4}, PreviousTurnID: new(int64)},
			}
			*rows[1].PreviousTurnID, *rows[2].PreviousTurnID, *rows[3].PreviousTurnID = 1, 2, 3
			prior, missed := designPrevious(rows, 4, []store.Run{{ID: 2, Failure: kind}})
			if kind == graph.ProviderUnavailable {
				if prior.ID != 2 || len(missed) != 1 || missed[0].ID != 3 {
					t.Fatal(prior, missed)
				}
			} else if prior.ID != 1 || len(missed) != 2 {
				t.Fatal("conversation-caused failure was continued", prior, missed)
			}
		})
	}
}

func checkDesignQuotaResetText(t *testing.T) {
	f := newDesignFixture(t, nil)
	now := f.clock.Now()
	future := now.Add(2 * time.Hour).In(time.FixedZone("quota", 9*60*60))
	full := codex.QuotaWindow{UsedPercent: 100, ResetsAt: future}
	for _, tc := range []struct {
		name    string
		windows []codex.QuotaWindow
		reset   string
	}{
		{name: "absent"},
		{name: "overfull", windows: []codex.QuotaWindow{{UsedPercent: 120, ResetsAt: future}}, reset: future.Local().Format("01-02 15:04") + " 리셋 · "},
		{name: "earliest full future", windows: []codex.QuotaWindow{{UsedPercent: 100, ResetsAt: future.Add(time.Hour)}, full, {UsedPercent: 120, ResetsAt: future.Add(time.Minute)}}, reset: future.Local().Format("01-02 15:04") + " 리셋 · "},
		{name: "ineligible", windows: []codex.QuotaWindow{{UsedPercent: 100, ResetsAt: now}, {UsedPercent: 100, ResetsAt: now.Add(-time.Hour)}, {UsedPercent: 99, ResetsAt: now.Add(time.Minute)}, {UsedPercent: 100}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := queueDesign(t, f, 0, "quota input")
			err := f.e.finishDesignTurn(f.ctx, turn, 0, nil, store.DesignTurnMeta{}, &agent.RunError{Cause: &codex.ErrQuotaReached{Quota: codex.Quota{Windows: tc.windows}}})
			if err != nil {
				t.Fatal(err)
			}
			want := "사용량 부족 · codex / designer · " + tc.reset + "한도가 풀리거나 모델을 바꾼 뒤 이어서 보내세요"
			if got := readDesignTurn(t, f, turn).Error; got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
