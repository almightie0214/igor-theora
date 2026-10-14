package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func seedRetroRun(t *testing.T, f *fixture, started, finished time.Time, status string, trigger RetroTrigger) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", StartedAt: started})
	if err != nil {
		t.Fatal(err)
	}
	note := map[string]any{"retro_trigger": trigger.Trigger}
	if !trigger.Slot.IsZero() {
		note["slot"] = trigger.Slot.Format(time.RFC3339)
	}
	data, _ := json.Marshal(note)
	if err := f.db.AppendEvent(f.ctx, id, "note", string(data), started); err != nil {
		t.Fatal(err)
	}
	if status != "running" {
		failure := graph.Failure("")
		if status == "failed" {
			failure = graph.NoSubmit
		}
		if err := f.db.FinishRun(f.ctx, id, status, failure, `{"cards":[],"metrics":{"values":{}}}`, store.Usage{}, finished); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestRetroScheduledHistory(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"running", "failed"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			f := newRetro(t)
			f.clock.advance(4 * 24 * time.Hour)
			slot := retroSlot(f.clock.Now().Add(-24*time.Hour), time.Date(0, 1, 1, 9, 0, 0, 0, time.UTC), "1d", time.Local)
			seedRetroRun(t, f, slot.Add(time.Hour), f.clock.Now(), status, RetroTrigger{Trigger: "schedule", Slot: slot})
			if err := f.e.resetRetro(f.ctx); err != nil {
				t.Fatal(err)
			}
			if status == "failed" {
				f.tick()
				if len(retroRuns(t, f)) != 1 {
					t.Fatal("retried before one hour")
				}
				f.clock.advance(time.Hour)
			}
			f.tick()
			f.e.deps.Roles.Retro = Role{}
			waitRetro(t, f)
			history, runs, err := f.e.retroHistory(f.ctx)
			if err != nil || len(history) != 2 || runs[1].Status != "succeeded" || !history[1].Trigger.Slot.Equal(slot) {
				t.Fatalf("same slot %+v %+v %v", history, runs, err)
			}
			if status == "running" && runs[0].Status != "interrupted" {
				t.Fatalf("restart %+v", runs[0])
			}
		})
	}
}

func TestRetroConsumesRecordedPeriod(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	f.clock.advance(20 * 24 * time.Hour)
	since := f.clock.Now().Add(-10 * 24 * time.Hour)
	seedRetroRun(t, f, since, since.Add(time.Hour), "succeeded", RetroTrigger{Trigger: "now"})
	seedRetroRun(t, f, since.Add(24*time.Hour), since.Add(25*time.Hour), "failed", RetroTrigger{Trigger: "now"})
	consumed := make(chan string, 1)
	f.provider.set("retro/retro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		consumed <- req.Items[0].Text
		return response(toolCall("submit_cards", agent.Cards{Cards: []agent.Card{}})), nil
	})
	f.tick()
	waitRetro(t, f)
	packet := <-consumed
	_, raw, ok := strings.Cut(packet, "# Metrics\n")
	if !ok {
		t.Fatal("metrics absent")
	}
	raw, _, _ = strings.Cut(raw, "\n\n# Reviews")
	var metrics store.Metrics
	if err := json.Unmarshal([]byte(raw), &metrics); err != nil || !metrics.Since.Equal(since) {
		t.Fatalf("consumed %s %v", raw, err)
	}
}

func TestRetroOversizedCardPublication(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	card := agent.Card{Title: "title", Evidence: []agent.Evidence{{Metric: "huge", Value: 1}}, Proposal: "proposal"}
	result := retroResult{Cards: []agent.Card{card}, Metrics: store.Metrics{Values: map[string]store.Metric{"huge": {Value: 1, Runs: make([]int64, 40000)}}}}
	if err := f.e.writeRetroCards(99, result); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.e.retroDir(), "cards", "R99.1.md")); !os.IsNotExist(err) || !strings.Contains(f.log.String(), "exceeds 64 KiB") {
		t.Fatalf("oversized file %v log %s", err, f.log.String())
	}
}
