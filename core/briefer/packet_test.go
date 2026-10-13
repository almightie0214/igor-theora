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

func TestBriefPacketGoalOutcomes(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	now := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	for _, goal := range []graph.Goal{
		{ID: "g2", Title: "결과 있는 Goal", Spec: "Goal spec", Summary: "원하는 결과가 성립한다"},
		{ID: "g3", Title: "Finished Goal", Spec: "Goal spec", Summary: "Finished result"},
		{ID: "g4", Title: "Closed Goal", Spec: "Goal spec", Summary: "Closed result"},
	} {
		task := graph.Task{GoalID: goal.ID, ID: "t1", Title: "Work", Spec: "Do work", Status: graph.ReadyStatus}
		if err := s.AddGoal(ctx, goal, []graph.Task{task}, nil); err != nil {
			t.Fatal(err)
		}
	}
	task := graph.Task{GoalID: "g3", ID: "t1", Status: graph.ReadyStatus}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "commit"}} {
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, tr, now); err != nil {
			t.Fatal(err)
		}
		task.Status, task.Attempt = tr.To, tr.Attempt
	}
	if _, err := s.CloseGoal(ctx, "g4", "No longer needed", "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Task(ctx, graph.TaskRef{GoalID: store.BriefGoal, ID: "briefer"}); err != nil {
		t.Fatal("reserved Goal fixture:", err)
	}
	packet, err := Packet(ctx, s, PacketInput{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	start, end := strings.Index(packet, "# Goal outcomes\n"), strings.Index(packet, "# Snapshot\n")
	if start < 0 || end <= start {
		t.Fatalf("Goal outcomes must precede Snapshot:\n%s", packet)
	}
	want := "# Goal outcomes\ng1\tGoal\t-\ng2\t결과 있는 Goal\t원하는 결과가 성립한다\n\n"
	if got := packet[start:end]; got != want {
		t.Fatalf("Goal outcomes = %q; want %q", got, want)
	}
	for _, absent := range []string{"g3", "g4", "theora-briefer", "theora-babysitter", "theora-designer"} {
		if strings.Contains(packet, absent) {
			t.Errorf("packet contains excluded Goal %q:\n%s", absent, packet)
		}
	}
	wantSnapshot := "# Snapshot\nID\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT\n" +
		"g1\topen\t-\t-\t-\t-\ng1/t1\tready\t0\t-\t\"\"\t\"\"\n" +
		"g2\topen\t-\t-\t-\t-\ng2/t1\tready\t0\t-\t\"\"\t\"\"\n"
	if !strings.HasPrefix(packet[end:], wantSnapshot) {
		t.Fatalf("Snapshot format changed:\n%s", packet[end:])
	}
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
