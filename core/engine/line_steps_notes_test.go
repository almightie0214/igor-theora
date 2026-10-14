package engine

import (
	"encoding/json"
	"testing"
)

func assertGrowthRetired(t *testing.T, f *fixture, run int64, want int) {
	events, err := f.db.Events(f.ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	retired := 0
	for _, event := range events {
		var note struct {
			Step *struct {
				ValidationSeq int64          `json:"validation_seq"`
				Keys          map[string]any `json:"keys"`
			} `json:"line_step"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			t.Fatal(err)
		}
		if note.Step != nil && note.Step.ValidationSeq > 0 {
			if len(note.Step.Keys) != 0 {
				t.Fatal(note)
			}
			retired++
		}
	}
	if retired != want {
		t.Fatal(events)
	}
}

func TestLineStepUnmeasuredLanding(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	for _, run := range runsAt(f.runs("t1"), "merge") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		values, err := readMergeValidated(events)
		if err != nil {
			t.Fatal(err)
		}
		if len(values) == 0 {
			t.Fatal("missing validation")
		}
		for _, v := range values {
			if v.Measure != nil {
				t.Fatal(v)
			}
		}
	}
	if len(growthRows(t, f)) != 0 || len(f.calls("FirstParents")) != 0 {
		t.Fatal("unmeasured landing published steps")
	}
}
