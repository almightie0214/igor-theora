package briefer

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"time"
)

func TestBriefInboxStructure(t *testing.T) {
	t.Parallel()
	s := newTaskStore(t)
	ctx := context.Background()
	now := time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "merge", Attempt: 1, StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "g1", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	for i, band := range [][2]int{{10000, 12000}, {12000, 12000}, {12000, 10000}} {
		note := map[string]any{"line_step": map[string]any{"commit": string(rune('A' + i)), "package": "core/engine", "task": map[string]string{"goal": "g1", "id": "t1"}, "keys": map[string]any{"core_package_lines": map[string]int{"lines": 12010, "from": band[0], "to": band[1]}}}}
		data, err := json.Marshal(note)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, "note", string(data), now); err != nil {
			t.Fatal(err)
		}
		packet, err := Packet(ctx, s, PacketInput{Now: now})
		if err != nil {
			t.Fatal(err)
		}
		want := "structure\tg1/t1\tcore/engine 12010줄 — 12000 단계를 넘음"
		if strings.Contains(packet, want) != (i < 2) {
			t.Fatal(packet)
		}
	}
}
