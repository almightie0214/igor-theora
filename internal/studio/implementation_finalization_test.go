package studio

import (
	"context"
	"database/sql"
	"testing"
)

func TestImplementationFinalizationReceiptRetriesAndChargesOnce(t *testing.T) {
	f := prepareFinalizationRetry(t)
	assertFinalizationReplay(t, f, false)
	third, err := f.store.BeginImplementationFinalization(context.Background(), f.submission, f.finalization)
	if err != nil || third.Attempt != 3 {
		t.Fatal(third, err)
	}
	completed, err := f.store.CompleteImplementationFinalization(context.Background(), f.submission, f.finalization, 7, f.reference)
	if err != nil || completed.Attempt != 3 || !completed.PriorWallUnknown || completed.Replayed {
		t.Fatal(completed, err)
	}
	charged := finalizationBudget(t, f.store, f.source)
	if charged != f.before+7 {
		t.Fatal("finalization wall charge", charged, f.before)
	}
	replay, err := f.store.BeginImplementationFinalization(context.Background(), f.submission, f.finalization)
	if err != nil || !replay.Replayed || replay.Reference != f.reference || replay.Attempt != 3 {
		t.Fatal(replay, err)
	}
	if _, err = f.store.CompleteImplementationFinalization(context.Background(), f.submission, f.finalization, 99, f.reference); err != nil {
		t.Fatal(err)
	}
	if got := finalizationBudget(t, f.store, f.source); got != charged {
		t.Fatal("receipt replay double charged", got, charged)
	}
	assertFinalizationReplay(t, f, true)
}

func assertFinalizationReplay(t *testing.T, f finalizationRetryFixture, want bool) {
	t.Helper()
	receipt, found, err := f.store.ReplayImplementationFinalization(t.Context(), f.submission, f.finalization)
	if err != nil || found != want || found && (!receipt.Replayed || receipt.Reference != f.reference) {
		t.Fatal("finalization replay state", receipt, found, err)
	}
}

type finalizationRetryFixture struct {
	store        *Store
	submission   ImplementationSubmission
	finalization ImplementationFinalization
	reference    ImplementationReference
	source       AgentRunID
	before       uint64
}

func prepareFinalizationRetry(t *testing.T) finalizationRetryFixture {
	t.Helper()
	s, _, source, _ := fixFixture(t, "original_implementer_resume")
	submission := ImplementationSubmission{AgentRun: source.ID, WorkExecution: source.Admission.Origin.WorkExecution.RunID}
	finalization := ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 2}
	first, err := s.BeginImplementationFinalization(context.Background(), submission, finalization)
	if err != nil || first.Attempt != 1 {
		t.Fatal(first, err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	second, err := reopened.BeginImplementationFinalization(context.Background(), submission, finalization)
	if err != nil || second.Attempt != 2 {
		t.Fatal(second, err)
	}
	before := finalizationBudget(t, reopened, source.ID)
	if _, err = reopened.db.Exec(`CREATE TRIGGER fail_finalization BEFORE UPDATE OF state ON studio_implementation_finalizations BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	ref := ImplementationReference{Object: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Digest: [32]byte{1}}
	if _, err = reopened.CompleteImplementationFinalization(context.Background(), submission, finalization, 7, ref); err == nil {
		t.Fatal("persistence failure accepted")
	}
	if got := finalizationBudget(t, reopened, source.ID); got != before {
		t.Fatal("rolled-back finalization charged budget", got, before)
	}
	if _, err = reopened.db.Exec(`DROP TRIGGER fail_finalization`); err != nil {
		t.Fatal(err)
	}
	return finalizationRetryFixture{store: reopened, submission: submission, finalization: finalization, reference: ref, source: source.ID, before: before}
}

func finalizationBudget(t *testing.T, s *Store, run AgentRunID) uint64 {
	t.Helper()
	var wall uint64
	err := s.transaction(context.Background(), func(tx *sql.Tx) error {
		budget, err := loadRunBudget(context.Background(), tx, run)
		if err == nil {
			wall = budget.WallMilliseconds
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return wall
}
