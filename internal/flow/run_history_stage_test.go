package flow

import (
	"context"
	"testing"
)

func TestRunHistoryStageMatchesHistoricalDetail(t *testing.T) {
	b := developmentSettlementBundle()
	r, result := startDevelopmentSettlement(t, b)
	ctx := context.Background()
	detail, err := r.QueryRunDetail(ctx, b.Project, b.ID, result.RunID)
	if err != nil {
		t.Fatal(err)
	}
	history, err := r.QueryExecution(ctx, b.Project, b.ID, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range history.Runs {
		if run.Run != result.RunID {
			continue
		}
		if run.Stage != string(DevelopmentReview) || detail.Run.Stage != run.Stage {
			t.Fatal(run.Stage, detail.Run.Stage)
		}
		return
	}
	t.Fatal("historical run missing")
}
