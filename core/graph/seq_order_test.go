package graph

import (
	"reflect"
	"testing"
)

func TestReadyOrdersBySeq(t *testing.T) {
	t.Run("registration order", func(t *testing.T) {
		tasks := []Task{
			{GoalID: "review", ID: "review-turns", Seq: 379, Status: ReadyStatus, Touches: []string{"design_chats.go"}},
			{GoalID: "retro", ID: "retro-cards", Seq: 375, Status: Pending, Touches: []string{"design_chats.go"}},
			{GoalID: "retro", ID: "retro-run", Seq: 374, Status: Done},
		}
		edges := []Edge{{GoalID: "retro", From: "retro-run", To: "retro-cards"}}
		want := []TaskRef{
			{GoalID: "retro", ID: "retro-cards", Touches: []string{"design_chats.go"}},
			{GoalID: "review", ID: "review-turns", Touches: []string{"design_chats.go"}},
		}
		if got := Ready(tasks, edges); !reflect.DeepEqual(got, want) {
			t.Fatalf("Ready = %+v; want %+v", got, want)
		}
		if got := Startable(Ready(tasks, edges), nil, nil); !reflect.DeepEqual(got, want[:1]) {
			t.Fatalf("Startable = %+v; want %+v", got, want[:1])
		}
	})

	t.Run("equal seq", func(t *testing.T) {
		for _, seq := range []int{0, 42} {
			tasks := []Task{
				{GoalID: "h", ID: "z", Seq: seq, Status: Pending},
				{GoalID: "g", ID: "a", Seq: seq, Status: ReadyStatus},
				{GoalID: "g", ID: "y", Seq: seq, Status: Pending},
				{GoalID: "g", ID: "z", Seq: seq, Status: Pending},
				{GoalID: "g", ID: "b", Seq: seq, Status: ReadyStatus},
				{GoalID: "g", ID: "d", Seq: seq, Status: Done},
				{GoalID: "g", ID: "e", Seq: seq, Status: Done},
			}
			edges := []Edge{
				{GoalID: "g", From: "d", To: "a"},
				{GoalID: "g", From: "e", To: "a"},
				{GoalID: "g", From: "d", To: "b"},
			}
			want := []TaskRef{
				{GoalID: "g", ID: "y"},
				{GoalID: "g", ID: "z"},
				{GoalID: "h", ID: "z"},
				{GoalID: "g", ID: "b"},
				{GoalID: "g", ID: "a"},
			}
			if got := Ready(tasks, edges); !reflect.DeepEqual(got, want) {
				t.Fatalf("seq %d: Ready = %+v; want %+v", seq, got, want)
			}
		}
	})
}
