package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2ERecordsLastResponseModel(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	for stage, model := range map[string]string{"implement": "codex/implementer", "review": "codex/reviewer", "prepare": ""} {
		runs := runsAt(f.runs("t1"), stage)
		if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].Model != model {
			t.Fatalf("%s runs = %+v; want one succeeded run with model %q", stage, runs, model)
		}
	}
}

func TestE2ERecordsCachedInputTokens(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	want := store.Usage{Input: 5, Output: 3, CachedInput: 2}
	if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].Usage != want {
		t.Fatalf("implement runs = %+v; want one succeeded run with usage %+v", runs, want)
	}
}
