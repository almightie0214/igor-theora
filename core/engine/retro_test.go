package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newRetro(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)
	f.deps.Roles.Retro = Role{Provider: "codex", Model: "retro", ContextTokens: 166667}
	f.deps.Retro = config.Retro{Every: "1d", At: "09:00"}
	f.e = New(f.deps)
	f.e.reset = true
	f.transition("t1", graph.Event{Kind: graph.Close, Reason: "retro fixture"})
	f.write(".theora/roles/retro/agent.md", strings.Repeat("Inspect operational records and submit grounded cards. ", 100))
	f.provider.set("retro/retro", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("submit_cards", map[string]any{"cards": []agent.Card{}})), nil
	})
	return f
}

func retroRuns(t *testing.T, f *fixture) []store.Run {
	runs, err := f.db.Runs(f.ctx, retroRef(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}
func waitRetro(t *testing.T, f *fixture) {
	f.until(func() bool {
		runs := retroRuns(t, f)
		return len(runs) > 0 && runs[len(runs)-1].Status != "running" && f.e.retro == nil
	})
}

func TestRetroStartsOnSchedule(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"off", "role absent", "stopped", "schedule"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRetro(t)
			entered, release := make(chan struct{}), make(chan struct{})
			defer close(release)
			f.provider.set("retro/retro", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				if !strings.Contains(req.Items[0].Text, "# Metrics") {
					t.Error("metrics absent from consumed packet")
				}
				close(entered)
				select {
				case <-release:
					return response(toolCall("submit_cards", map[string]any{"cards": []agent.Card{}})), nil
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
			})
			switch name {
			case "off":
				f.e.deps.Retro.Every = "off"
			case "role absent":
				f.e.deps.Roles.Retro = Role{}
			case "stopped":
				if _, err := f.db.SetRunControl(f.ctx, store.RunControl{Mode: store.ControlStopped}, nil); err != nil {
					t.Fatal(err)
				}
			}
			f.tick()
			if name != "schedule" {
				if len(retroRuns(t, f)) != 0 {
					t.Fatal("disabled retro started")
				}
				return
			}
			<-entered
			assertRetroSchedule(t, f)
			f.tick()
			if len(retroRuns(t, f)) != 1 {
				t.Fatal("second run while active")
			}
			f.e.deps.Roles.Retro = Role{}
			f.e.retro.cancel()
			waitRetro(t, f)
		})
	}
}

func assertRetroSchedule(t *testing.T, f *fixture) {
	runs := retroRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "running" || len(f.e.active) != 0 {
		t.Fatalf("runs %+v slots %d", runs, len(f.e.active))
	}
	events, err := f.db.Events(f.ctx, runs[0].ID)
	if err != nil || len(events) == 0 || events[0].Kind != "note" {
		t.Fatalf("events %+v %v", events, err)
	}
	var trigger RetroTrigger
	if err := json.Unmarshal([]byte(events[0].Payload), &trigger); err != nil || trigger.Trigger != "schedule" || trigger.Slot.IsZero() {
		t.Fatalf("trigger %+v %v", trigger, err)
	}
}

func assertRetroCardText(t *testing.T, data string) {
	for _, text := range []string{"status: open\nissue: 0\nsynced:\nnotified:\ngoal:\nreason:\n---\n# ", "**문제.** ", "**개선.** ", "**효과.** ", "- tasks_done = 0.00 (runs [])", "## 제안\nTask 초안과 테스트"} {
		if !strings.Contains(data, text) {
			t.Fatalf("missing %q: %s", text, data)
		}
	}
}

func TestRetroRunNowFile(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	f.e.deps.Retro.Every = "off"
	path := filepath.Join(f.e.retroDir(), "run-now")
	f.write(".theora/retro/run-now", "now")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("retro/retro", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return response(toolCall("submit_cards", map[string]any{"cards": []agent.Card{}})), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	<-entered
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("request remains: %v", err)
	}
	runs := retroRuns(t, f)
	events, err := f.db.Events(f.ctx, runs[0].ID)
	if err != nil || events[0].Payload != `{"retro_trigger":"now"}` {
		t.Fatalf("manual note %+v %v", events, err)
	}
	f.write(".theora/retro/run-now", "again")
	f.tick()
	if _, err := os.Stat(path); err != nil || len(retroRuns(t, f)) != 1 {
		t.Fatalf("active request consumed: %v", err)
	}
	// Do not admit the second request while checking the first completion.
	f.e.deps.Roles.Retro = Role{}
	close(release)
	waitRetro(t, f)
	if retroRuns(t, f)[0].Status != "succeeded" {
		t.Fatal("manual failed")
	}
	if _, err := os.Stat(f.e.retroTree()); !os.IsNotExist(err) {
		t.Fatalf("tree remains %v", err)
	}
}

func TestRetroWritesCardFiles(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	card := agent.Card{Title: "대기 줄이기", Problem: "대기가 0분이다", Improvement: "대기를 보인다", Effect: "분을 줄인다", Evidence: []agent.Evidence{{Metric: "tasks_done", Value: 0}}, Proposal: "Task 초안과 테스트"}
	f.provider.set("retro/retro", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("submit_cards", agent.Cards{Cards: []agent.Card{card}})), nil
	})
	f.tick()
	waitRetro(t, f)
	run := retroRuns(t, f)[0]
	if run.Status != "succeeded" {
		t.Fatalf("run %+v", run)
	}
	heads, err := f.e.readRetroCards()
	if err != nil || len(heads) != 1 || heads[0].Title != card.Title {
		t.Fatalf("heads %+v %v", heads, err)
	}
	path := filepath.Join(f.e.retroDir(), "cards", heads[0].ID+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	assertRetroCardText(t, string(data))
	// Publication is durable even if a process ends between success and file rename.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	fresh := New(f.e.deps)
	if err := fresh.resetRetro(f.ctx); err != nil {
		t.Fatal(err)
	}
	recreated, err := os.ReadFile(path)
	if err != nil || string(recreated) != string(data) {
		t.Fatalf("publication %v", err)
	}
	changed := strings.Replace(string(data), "status: open", "status: dropped", 1)
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err := fresh.resetRetro(f.ctx); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := os.ReadFile(path)
	if string(unchanged) != changed {
		t.Fatal("reset overwrote card decision")
	}
	assertRetroInvalidFiles(t, f, fresh)
}

func assertRetroInvalidFiles(t *testing.T, f *fixture, fresh *Engine) {
	f.write(".theora/retro/cards/R999.1.md", strings.Repeat("x", (64<<10)+1))
	f.write(".theora/retro/cards/R999.2.md", "status: open\n---\n# invalid")
	heads, err := fresh.readRetroCards()
	if err != nil || len(heads) != 1 || strings.Count(f.log.String(), "ignore invalid retro card") != 2 {
		t.Fatalf("invalid files %+v %v logs %s", heads, err, f.log.String())
	}
}

func TestRetroPacketPeriod(t *testing.T) {
	t.Parallel()
	f := newRetro(t)
	f.clock.advance(20 * 24 * time.Hour)
	last := f.clock.Now().Add(-10 * 24 * time.Hour)
	runs := []store.Run{{Status: "succeeded", StartedAt: last}, {Status: "failed", StartedAt: last.Add(24 * time.Hour)}}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "review", StartedAt: last.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	findings := make([]agent.Finding, 100)
	for i := range findings {
		findings[i] = agent.Finding{File: "core/a.go", Severity: "blocking", Summary: strings.Repeat("old", 300), Reraises: 1}
	}
	findings[99].Summary = "newest finding"
	data, _ := json.Marshal(agent.Review{Verdict: "changes_requested", Findings: findings})
	if err := f.db.FinishRun(f.ctx, id, "failed", graph.ReviewRejected, string(data), store.Usage{}, last.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	f.write(".theora/lessons/digest.md", "lesson digest")
	packet, metrics, err := f.e.retroPacket(f.ctx, runs, nil)
	if err != nil || !metrics.Since.Equal(last) || !metrics.Until.Equal(f.clock.Now()) {
		t.Fatalf("period %+v %v", metrics, err)
	}
	_, reviews, _ := strings.Cut(packet, "# Reviews\n")
	reviews, _, _ = strings.Cut(reviews, "\n# Lessons")
	if utf8.RuneCountInString(reviews) > 60000 || !strings.Contains(reviews, "older findings") || !strings.Contains(reviews, "newest finding") || !strings.Contains(packet, "lesson digest") || !strings.Contains(packet, "g1: Fixture") {
		t.Fatalf("packet %s", packet)
	}
	_, first, err := f.e.retroPacket(f.ctx, nil, nil)
	if err != nil || !first.Since.Equal(f.clock.Now().AddDate(0, 0, -7)) {
		t.Fatalf("first %+v %v", first, err)
	}
}
