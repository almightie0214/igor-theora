package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunDetailCheckpointPages(t *testing.T) {
	ctx := context.Background()
	s, c, _ := loopFixture(t)
	if _, _, err := s.beginLoop(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.savePreparationProgress(ctx, c.Lane, c.Run, ProgressCheckpoint{Step: 0, Action: "suspend", Signal: "context_limit"}); err != nil {
		t.Fatal(err)
	}
	zero, err := s.QueryRunCheckpoints(ctx, c.Lane, c.Run, nil, 10)
	if err != nil || len(zero.Entries) != 1 || zero.Entries[0].Action != "suspend" || zero.Entries[0].Signal != "context_limit" {
		t.Fatal("step zero missing", zero, err)
	}
	end, err := s.QueryRunCheckpoints(ctx, c.Lane, c.Run, zero.Next, 10)
	if err != nil || len(end.Entries) != 0 || end.More {
		t.Fatal("step zero replayed", end, err)
	}
	for _, step := range []uint64{1, 2} {
		if err := s.saveProgress(ctx, c.Lane, c.Run, ProgressCheckpoint{Step: step, Action: "observe", ContextView: "private-context", Guidance: "private-guidance"}); err != nil {
			t.Fatal(err)
		}
	}
	assertCheckpointPages(t, s, c)
}

func assertCheckpointPages(t *testing.T, s *Store, c LoopCommand) {
	t.Helper()
	ctx := context.Background()
	var cursor *uint64
	for _, step := range []uint64{0, 1, 2} {
		page, err := s.QueryRunCheckpoints(ctx, c.Lane, c.Run, cursor, 1)
		if err != nil || !page.More || page.Next == nil || *page.Next != step || len(page.Entries) != 1 || page.Entries[0].Step != step {
			t.Fatal(page, err)
		}
		cursor = page.Next
		raw, _ := json.Marshal(page)
		if strings.Contains(string(raw), "private-") {
			t.Fatal("private checkpoint leaked")
		}
	}
	end, err := s.QueryRunCheckpoints(ctx, c.Lane, c.Run, cursor, 1)
	if err != nil || end.More || len(end.Entries) != 0 {
		t.Fatal(end, err)
	}
	if _, err := s.QueryRunCheckpoints(ctx, c.Lane, "foreign", nil, 10); err == nil {
		t.Fatal("foreign Run accepted")
	}
}
