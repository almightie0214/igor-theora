package briefer

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestPacketShowsLandingGoal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "brief.sqlite3")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	task := graph.Task{GoalID: "g", ID: "t", Title: "Task", Spec: "Task", Status: graph.ReadyStatus}
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "Goal", Spec: "Goal"}, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	finishSource(t, s, graph.TaskRef{GoalID: "g", ID: "t"})
	in := PacketInput{Briefing: store.Briefing{Text: "Status"}, Now: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)}
	packet, err := Packet(ctx, s, in)
	if err != nil || !strings.Contains(packet, "g\tlanding\t-\t-\t-\t-\n") {
		t.Fatalf("landing missing: packet=%s err=%v", packet, err)
	}
	if strings.Contains(packet, "g/t\tdone") {
		t.Fatal("completed task rows must remain hidden")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "UPDATE goals SET landed_commit='merged' WHERE id='g'"); err != nil {
		t.Fatal(err)
	}
	packet, err = Packet(ctx, s, in)
	if err != nil || strings.Contains(packet, "g\t") {
		t.Fatalf("landed goal must be hidden: packet=%s err=%v", packet, err)
	}
}
