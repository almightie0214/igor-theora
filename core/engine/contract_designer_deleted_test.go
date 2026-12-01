package engine

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func caseDesignerDeletedChat(t *testing.T) {

	t.Run("closed job before collection", checkDeletedDesignerJob)
	t.Run("deleted before claim", checkDeletedDesignerClaim)
}

func checkDeletedDesignerJob(t *testing.T) { synctest.Test(t, bubblecheckDeletedDesignerJob) }

func bubblecheckDeletedDesignerJob(t *testing.T) {

	f, turns, releases, cancelled := newParallelDesigns(t)
	job := f.e.chat.designers[turns[0].ChatID]
	stopDesign(t, f, turns[0])
	// Run just the tick's stop phase so collection cannot race the deletion.
	designOK(t, f.e.stopDesigner(f.ctx))
	awaitSignal(t, f.waitCtx, cancelled[0])
	err := waitDesigner(t, f, job)
	job.done <- err
	designOK(t, err)
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	designOK(t, err)
	if len(runs) != 2 || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted || runs[1].Status != "running" {
		t.Fatal(runs)
	}
	designOK(t, f.db.DeleteDesignChat(f.ctx, turns[0].ChatID))
	if f.e.chat.designers[turns[0].ChatID] != job {
		t.Fatal("job collected before deletion")
	}
	if _, _, err := f.db.DesignChat(f.ctx, turns[0].ChatID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("chat not deleted", err)
	}
	f.tick()
	if f.e.chat.designers[turns[0].ChatID] != nil || f.e.chat.designers[turns[1].ChatID] == nil {
		t.Fatal("tick did not collect only the deleted chat")
	}
	select {
	case <-cancelled[1]:
		t.Fatal("other chat cancelled")
	default:
	}
	close(releases[1])
	finishDesignerChat(t, f, turns[1].ChatID)
	checkParallelDesignFinished(t, f, turns)
}

func checkDeletedDesignerClaim(t *testing.T) { synctest.Test(t, bubblecheckDeletedDesignerClaim) }

func bubblecheckDeletedDesignerClaim(t *testing.T) {

	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "delete before claim")
	deliveries, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	if len(deliveries) != 1 {
		t.Fatal(deliveries)
	}
	if stopped, err := f.e.designStopped(f.ctx, turn.ChatID, -1); stopped || err != nil {
		t.Fatal("missing turn is not stopped", stopped, err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := f.e.designStopped(ctx, turn.ChatID, turn.ID); !errors.Is(err, context.Canceled) {
		t.Fatal("read error lost", err)
	}
	a, err := f.e.openDesignTurn(f.ctx, turn)
	designOK(t, err)
	runID := a.runID
	designOK(t, f.db.DeleteDesignChat(f.ctx, turn.ChatID))
	linked, err := f.e.linkDesigner(f.ctx, a, deliveries[0])
	if linked || err != nil {
		t.Fatal("deleted chat claim was not skipped", linked, err)
	}
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	designOK(t, err)
	if len(runs) != 1 || runs[0].ID != runID || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted {
		t.Fatal("unclaimed run not closed", runs)
	}
}
