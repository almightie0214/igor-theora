package store

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreAnswerSelectsLatestQuestionStage(t *testing.T) {
	for _, stages := range [][]string{{"implement", "merge"}, {"merge", "implement"}} {
		t.Run(stages[1], func(t *testing.T) {
			s := newStore(t)
			ref, first := askedTask(t, s)
			earlier := actionRun(t, s, ref, stages[0], graph.NeedsInput)
			latest := actionRun(t, s, ref, stages[1], graph.NeedsInput)
			unrelated := actionRun(t, s, ref, "maestro", "")
			if err := s.Answer(context.Background(), ref, "done", "human"); err != nil {
				t.Fatal(err)
			}
			checkActionNote(t, s, latest, "operator_answer", map[string]any{"Question": "Choose?", "Answer": "done", "by": "human"}, 1)
			for _, id := range []int64{first, earlier, unrelated} {
				events, err := s.Events(context.Background(), id)
				if err != nil || len(events) != 0 {
					t.Fatalf("wrong answer target: %+v %v", events, err)
				}
			}
		})
	}
}

func TestStoreAnswerStashRequiresHuman(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	latest := actionRun(t, s, ref, "merge", graph.NeedsInput)
	before := goalUpdateSnapshot(t, s)
	for _, text := range []string{"stash", " StAsH \n"} {
		if err := s.Answer(context.Background(), ref, text, "maestro"); !errors.Is(err, ErrStashBy) || before != goalUpdateSnapshot(t, s) {
			t.Fatalf("non-human stash: %v", err)
		}
	}
	if err := s.Answer(context.Background(), ref, " StAsH ", "human"); err != nil {
		t.Fatal(err)
	}
	checkActionNote(t, s, latest, "operator_answer", map[string]any{"Answer": " StAsH ", "by": "human"}, 1)
}
