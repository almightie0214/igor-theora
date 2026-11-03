package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignQuotaContinue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	t.Run("failed input not continued", checkDesignQuotaFreshStart)
	t.Run("reset text", checkDesignQuotaResetText)
}

// A quota-failed input keeps its words in the next packet as an unanswered message, never its error line, and the next turn starts a fresh packet.
func checkDesignQuotaFreshStart(t *testing.T) {
	synctest.Test(t, bubbleCheckDesignQuotaFreshStart)
}

func bubbleCheckDesignQuotaFreshStart(t *testing.T) {

	f := newDesignFixture(t, nil)
	f.moveMain(f.commit(map[string]string{"read.txt": "unfinished tool result"}))
	f.write("read.txt", "unfinished tool result")
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 1 {
			return response(toolCall("read_file", map[string]any{"path": filepath.Join(f.dir, "read.txt")})), nil
		}
		if n == 2 {
			requireText(t, briefJSON(req.Items), "unfinished tool result")
			return codex.Response{}, &codex.ErrQuotaReached{}
		}
		return response(toolCall("reply", map[string]any{"text": "answer"})), nil
	})
	a := queueDesign(t, f, 0, "A successful input")
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	b := queueDesign(t, f, a.ChatID, "B unanswered input")
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	awaitSignal(t, f.waitCtx, requests)
	b = readDesignTurn(t, f, b)
	if b.Error == "" || b.Answer != "" {
		t.Fatal("quota failure was not recorded on its turn", b)
	}
	f.clock.advance(f.e.settings().Limits.ProviderBackoffInitial)
	c := queueDesign(t, f, b.ChatID, "C arbitrary next input")
	f.tick()
	finishDesigner(t, f)
	next := awaitSignal(t, f.waitCtx, requests)
	if len(next.Items) != 1 {
		t.Fatalf("a chat packet is one user item: %d", len(next.Items))
	}
	text := next.Items[0].Text
	requireText(t, text, "A successful input", "B unanswered input", "C arbitrary next input")
	if !strings.Contains(text, "## 답하지 못한 메시지") || !strings.Contains(text, "B unanswered input") {
		t.Fatal("the unanswered input is not under its own heading", text)
	}
	if strings.Contains(text, b.Error) || strings.Contains(text, "unfinished tool result") || strings.Contains(text, `"function_call"`) {
		t.Fatal("quota error or earlier tool result entered the packet", text)
	}
	events, err := f.db.Events(f.ctx, readDesignTurn(t, f, c).RunID)
	if err != nil || continuedNote(events) != 0 {
		t.Fatal("a chat turn linked an earlier run", events, err)
	}
}

func checkDesignQuotaResetText(t *testing.T) {
	for _, name := range []string{"absent", "overfull", "earliest full future", "ineligible"} {
		testBody := func(t *testing.T) {
			f := newDesignFixture(t, nil)
			now := f.clock.Now()
			future := now.Add(2 * time.Hour).In(time.FixedZone("quota", 9*60*60))
			full := codex.QuotaWindow{UsedPercent: 100, ResetsAt: future}
			tc := map[string]struct {
				windows []codex.QuotaWindow
				reset   string
			}{
				"absent":               {},
				"overfull":             {windows: []codex.QuotaWindow{{UsedPercent: 120, ResetsAt: future}}, reset: future.Local().Format("01-02 15:04") + " 리셋 · "},
				"earliest full future": {windows: []codex.QuotaWindow{{UsedPercent: 100, ResetsAt: future.Add(time.Hour)}, full, {UsedPercent: 120, ResetsAt: future.Add(time.Minute)}}, reset: future.Local().Format("01-02 15:04") + " 리셋 · "},
				"ineligible":           {windows: []codex.QuotaWindow{{UsedPercent: 100, ResetsAt: now}, {UsedPercent: 100, ResetsAt: now.Add(-time.Hour)}, {UsedPercent: 99, ResetsAt: now.Add(time.Minute)}, {UsedPercent: 100}}},
			}[name]
			turn := queueDesign(t, f, 0, "quota input")
			err := f.e.finishDesignTurn(f.ctx, turn, 0, nil, store.DesignTurnMeta{}, &agent.RunError{Cause: &codex.ErrQuotaReached{Quota: codex.Quota{Windows: tc.windows}}})
			if err != nil {
				t.Fatal(err)
			}
			want := "사용량 부족 · codex / designer · " + tc.reset + "한도가 풀리거나 모델을 바꾼 뒤 이어서 보내세요"
			if got := readDesignTurn(t, f, turn).Error; got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		}
		t.Run(name, func(t *testing.T) { synctest.Test(t, testBody) })
	}
}
