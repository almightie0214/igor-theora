package briefer

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newTaskStore(t *testing.T) *store.Store {
	s, err := store.Open(filepath.Join(t.TempDir(), "briefer.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	task := graph.Task{GoalID: "g1", ID: "t1", Title: "Work", Spec: "Do work", Status: graph.ReadyStatus}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "g1", Title: "Goal", Spec: "Goal spec"}, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPacketWithoutEngine(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	now := time.Date(2026, 10, 10, 12, 34, 56, 0, time.FixedZone("fixture", 9*60*60))
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","reason":"Ask human"}`, store.Usage{}, now); err != nil {
		t.Fatal(err)
	}
	calls := 0
	in := PacketInput{Briefing: store.Briefing{ChatID: 42, Text: "Question"}, Now: now, State: `{"x":1}`}
	in.HandedOver = func(gotCtx context.Context, task graph.Task) (bool, error) {
		calls++
		if gotCtx != ctx || task.GoalID != "g1" || task.ID != "t1" {
			t.Fatalf("handover arguments: %v %+v", gotCtx, task)
		}
		return true, nil
	}
	packet, err := Packet(ctx, s, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Briefing\nQuestion", "Now: 2026-10-10T03:34:56Z", `run.state: {"x":1}`, "g1/t1\tready\t0\t-\t\"\"\t\"\"\n", "g1/t1 escalate Ask human limit=false\n", "# Finish"} {
		if !strings.Contains(packet, want) {
			t.Fatalf("packet missing %q:\n%s", want, packet)
		}
	}
	if calls != 1 {
		t.Fatalf("handover calls = %d; want 1", calls)
	}
	in.HandedOver = func(context.Context, graph.Task) (bool, error) { return false, nil }
	packet, err = Packet(ctx, s, in)
	if err != nil || strings.Contains(packet, "Ask human") {
		t.Fatalf("hidden handover: %s, %v", packet, err)
	}
	cause := errors.New("handover unavailable")
	in.HandedOver = func(context.Context, graph.Task) (bool, error) { return false, cause }
	if packet, err := Packet(ctx, s, in); packet != "" || !errors.Is(err, cause) {
		t.Fatalf("handover error: %q, %v", packet, err)
	}
}
