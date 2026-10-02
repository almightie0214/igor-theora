package studio

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRunLogJournalReplaysCommittedBatchOnce(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "journal.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	observations := publicBatch("invocation-1", "item-1", "event-1", "hello")
	first, err := s.appendRunLogBatch(ctx, c.Lane, m.ID, "dispatch-1", observations)
	if err != nil || first.Sequence == 0 || first.RecordedAt == "" {
		t.Fatal(first, err)
	}
	if _, err := time.Parse(time.RFC3339Nano, first.RecordedAt); err != nil {
		t.Fatal("invalid batch timestamp", first.RecordedAt, err)
	}
	replayed, err := s.appendRunLogBatch(ctx, c.Lane, m.ID, "dispatch-1", observations)
	if err != nil || replayed.Sequence != first.Sequence {
		t.Fatal(replayed, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	page, err := s.ReplayRunLog(ctx, c.Lane, m.ID, 0, first.Sequence, 1)
	if err != nil || len(page) != 1 || page[0].Sequence != first.Sequence || page[0].RecordedAt != first.RecordedAt || len(page[0].Observations) != 1 {
		t.Fatal(page, err)
	}
	changed := publicBatch("invocation-1", "item-1", "event-1", "changed")
	if _, err = s.appendRunLogBatch(ctx, c.Lane, m.ID, "dispatch-1", changed); !errors.Is(err, ErrConflict) {
		t.Fatal("divergent replay", err)
	}
}

func TestRunLogUpdatePreparationFailureDisablesOnlyProjection(t *testing.T) {
	call := strings.Repeat("c", 250)
	prepared, err := prepareRunLogUpdate("run", "dispatch", publicRunLogUpdate("call/"+call+"/receipt", "invocation", "call", call, "call_receipt", "workspace.read", "succeeded"))
	if err != nil || !prepared.disabled {
		t.Fatal("public preparation failure remained authoritative", prepared.disabled, err)
	}
	var publication runLogCommit
	db, _ := openJournal(t, filepath.Join(t.TempDir(), "disabled.sqlite"))
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = publication.appendPreparedTx(t.Context(), tx, prepared); err != nil || len(publication) != 0 {
		t.Fatal("disabled public projection affected authoritative transaction", len(publication), err)
	}
}

func TestRunLogJournalLeavesPreFeatureEvidenceWithoutCompanion(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "old.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	observations := publicBatch("invocation-1", "item-1", "event-1", "old")
	prepared, err := prepareRunLogBatch(m.ID, "dispatch-1", observations)
	if err != nil {
		t.Fatal(err)
	}
	prepared.evidence.Lane = c.Lane
	old, err := s.appendEvidence(ctx, prepared.evidence)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.appendRunLogBatch(ctx, c.Lane, m.ID, "dispatch-1", observations)
	if err != nil || got.Sequence != 0 {
		t.Fatal("old evidence gained a companion", got, err)
	}
	page, err := s.ReplayRunLog(ctx, c.Lane, m.ID, 0, old.Sequence, 1024)
	if err != nil || len(page) != 0 {
		t.Fatal(page, err)
	}
	later, err := s.appendRunLogBatch(ctx, c.Lane, m.ID, "dispatch-1", publicBatch("invocation-1", "item-1", "event-2", "new"))
	if err != nil || later.Sequence <= old.Sequence {
		t.Fatal(later, old, err)
	}
}

func TestRunLogReplayStopsAtByteBudget(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "bounded-replay.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	var batches []RunLogBatch
	for i := range 100 {
		batch, err := s.appendRunLogBatch(ctx, c.Lane, m.ID, fmt.Sprintf("bounded-%d", i), publicBatch("invocation", "item", fmt.Sprintf("bounded-event-%d", i), strings.Repeat("x", 1024)))
		if err != nil {
			t.Fatal(err)
		}
		batches = append(batches, batch)
	}
	candidate := selectedRunLogSnapshot(t, s, c.Lane, m.ID).Candidates()[0]
	page, err := s.ReplayRunLogs(ctx, []RunLogReplaySource{{Candidate: candidate}}, batches[len(batches)-1].Sequence, batches[0].bytes*2)
	if err != nil || !page.More || len(page.Batches) != 2 || page.Through != batches[1].Sequence {
		t.Fatal("replay did not stop at its byte budget", len(page.Batches), page.Through, page.More, err)
	}
}

func TestRunLogSubscribersObserveCommitOrderAndLocalOverflow(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "subscription.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	fast, high, err := s.SubscribeProjectRunLog(ctx, c.Lane.Room.Project, 64<<10)
	if err != nil || high != 0 {
		t.Fatal(high, err)
	}
	defer fast.Cancel()
	slow, _, err := s.SubscribeProjectRunLog(ctx, c.Lane.Room.Project, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Cancel()

	const writes = 8
	appendConcurrentPublicBatches(t, s, c.Lane, m.ID, writes)
	last := collectRunLogPublications(t, fast, writes)
	replay, err := s.ReplayRunLog(ctx, c.Lane, m.ID, 0, last, 1<<20)
	if err != nil || len(replay) != writes {
		t.Fatal("overflow affected durable replay", len(replay), err)
	}
	canonical, err := s.QueryEvidence(ctx, c.Lane, m.ID, 0, 100)
	if err != nil || len(canonical) != 0 {
		t.Fatal("public subscribers changed canonical evidence", canonical, err)
	}
	assertRunLogCatchUpRequired(t, slow)
	fast.Cancel()
	fast.Wait()
	s.Shutdown()
	slow.Wait()
}

func TestRunLogOneMiBEventReplaysAfterLiveQueueOverflow(t *testing.T) {
	ctx := t.Context()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "large-replay.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	slow, _, err := s.SubscribeProjectRunLog(ctx, c.Lane.Room.Project, MaxRunLogBatchBytes-1)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := s.appendRunLogBatch(ctx, c.Lane, m.ID, "large-dispatch", exactOneMiBPublicBatch(t))
	if err != nil || batch.bytes != MaxRunLogBatchBytes {
		t.Fatal(batch.bytes, err)
	}
	assertRunLogCatchUpRequired(t, slow)
	slow.Wait()
	if slow.MaxRetainedBytes() != 0 {
		t.Fatal("oversized live event entered the subscriber queue", slow.MaxRetainedBytes())
	}
	started := time.Now()
	replay, err := s.ReplayRunLog(ctx, c.Lane, m.ID, 0, batch.Sequence, MaxRunLogBatchBytes)
	if err != nil || len(replay) != 1 || replay[0].Sequence != batch.Sequence || replay[0].bytes != MaxRunLogBatchBytes {
		t.Fatal(replay, err)
	}
	t.Logf("direct replay bytes=%d duration=%s live_queue_high_water=%d", replay[0].bytes, time.Since(started), slow.MaxRetainedBytes())
}

func exactOneMiBPublicBatch(t testing.TB) []RunLogPublicObservation {
	t.Helper()
	one := publicBatch("large-invocation", "large-item", "large-event", "x")
	textBytes := MaxRunLogBatchBytes - runLogObservationBytes(one) + 1
	batch := publicBatch("large-invocation", "large-item", "large-event", strings.Repeat("x", textBytes))
	if size := runLogObservationBytes(batch); size != MaxRunLogBatchBytes {
		t.Fatalf("large event is %d bytes, want %d", size, MaxRunLogBatchBytes)
	}
	return batch
}

func appendConcurrentPublicBatches(t *testing.T, s *Store, lane LaneRef, run AgentRunID, writes int) {
	t.Helper()
	var wg sync.WaitGroup
	for i := range writes {
		wg.Go(func() {
			_, err := s.appendRunLogBatch(t.Context(), lane, run, fmt.Sprintf("dispatch-%d", i), publicBatch(fmt.Sprintf("invocation-%d", i), "item", fmt.Sprintf("event-%d", i), "text"))
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func collectRunLogPublications(t *testing.T, subscription *RunLogSubscription, count int) int64 {
	t.Helper()
	previous := int64(0)
	for range count {
		select {
		case publication := <-subscription.Events():
			if publication.CatchUpRequired || publication.Batch.Sequence <= previous || publication.Batch.RecordedAt == "" {
				t.Fatal("invalid publication", previous, publication)
			}
			previous = publication.Batch.Sequence
		case <-time.After(time.Second):
			t.Fatal("publication timeout")
		}
	}
	return previous
}

func assertRunLogCatchUpRequired(t *testing.T, subscription *RunLogSubscription) {
	t.Helper()
	select {
	case publication := <-subscription.Events():
		if !publication.CatchUpRequired || publication.Batch.Sequence != 0 {
			t.Fatal("slow subscriber did not overflow locally", publication)
		}
	case <-time.After(time.Second):
		t.Fatal("overflow timeout")
	}
}

func TestRunLogSchemaInitializesExistingDatabaseWithoutBackfill(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "existing.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.appendEvidence(ctx, EvidenceCommand{Lane: c.Lane, Run: m.ID, Command: "old", Kind: EvidenceInvocation, Invocation: "old", Reference: "dispatch/old/response", Digest: sha256.Sum256([]byte("old"))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`DROP TRIGGER studio_run_log_observations_no_update; DROP TRIGGER studio_run_log_observations_no_delete; DROP TABLE studio_run_log_observations`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	page, err := s.ReplayRunLog(ctx, c.Lane, m.ID, 0, old.Sequence, 1024)
	if err != nil || len(page) != 0 {
		t.Fatal("historical evidence backfilled", page, err)
	}
}

func TestRunLogSchemaRejectsMalformedCompanionWithoutMutation(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "malformed.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.appendEvidence(ctx, EvidenceCommand{Lane: c.Lane, Run: m.ID, Command: "old", Kind: EvidenceInvocation, Invocation: "old", Reference: "dispatch/old/response", Digest: sha256.Sum256([]byte("old"))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`DROP TRIGGER studio_run_log_observations_no_update; DROP TRIGGER studio_run_log_observations_no_delete; DROP TABLE studio_run_log_observations; CREATE TABLE studio_run_log_observations(sequence INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite", sqliteTestURL(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = OpenStore(ctx, db); err == nil {
		t.Fatal("malformed companion opened", err)
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM studio_run_evidence WHERE sequence=?`, old.Sequence).Scan(&count); err != nil || count != 1 {
		t.Fatal("existing row changed", count, err)
	}
}

func TestRunLogBatcherFlushesFirstBoundaryAndJoins(t *testing.T) {
	var mu sync.Mutex
	var batches [][]RunLogPublicObservation
	b := newRunLogBatcher(func(batch []RunLogPublicObservation) error {
		mu.Lock()
		defer mu.Unlock()
		batches = append(batches, append([]RunLogPublicObservation(nil), batch...))
		return nil
	})
	if err := b.Add(publicBatch("invocation", "item", "event-1", "first")); err != nil {
		t.Fatal(err)
	}
	if err := b.Add(publicBatch("invocation", "item", "event-2", "second")); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(batches) != 2 || batches[0][0].Text != "first" || batches[1][0].Text != "second" {
		t.Fatal(batches)
	}
}

func TestRunLogBatcherFlushesDeltaDeadline(t *testing.T) {
	flushed := make(chan []RunLogPublicObservation, 2)
	b := newRunLogBatcher(func(batch []RunLogPublicObservation) error {
		flushed <- append([]RunLogPublicObservation(nil), batch...)
		return nil
	})
	defer b.Close()
	if err := b.Add(publicBatch("invocation", "item", "event-1", "first")); err != nil {
		t.Fatal(err)
	}
	<-flushed
	if err := b.Add(publicBatch("invocation", "item", "event-2", "second")); err != nil {
		t.Fatal(err)
	}
	select {
	case batch := <-flushed:
		if len(batch) != 1 || batch[0].Text != "second" {
			t.Fatal(batch)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("delta batch missed flush deadline")
	}
}

func publicBatch(invocation, target, constituent, text string) []RunLogPublicObservation {
	return []RunLogPublicObservation{{Constituent: constituent, Invocation: invocation, Sequence: 1, Target: "item", TargetID: target, Kind: "text_append", Text: text, TextSource: "assistant_commentary"}}
}

func sqliteTestURL(path string) string {
	p := filepath.ToSlash(path)
	if v := filepath.VolumeName(path); len(v) == 2 && v[1] == ':' {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}
