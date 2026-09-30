package studio

import (
	"context"
	"crypto/sha256"
	"path/filepath"
	"testing"
	"time"
)

func TestLogTimePreservedAcrossReplayAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "log.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	e := EvidenceCommand{Lane: c.Lane, Run: m.ID, Command: "log", Kind: EvidenceInvocation, Invocation: "call", Reference: "dispatch/call/intent", Digest: sha256.Sum256([]byte("log"))}
	first, err := s.appendEvidence(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = time.Parse(time.RFC3339Nano, first.RecordedAt); err != nil {
		t.Fatal(first, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	replayed, err := s.appendEvidence(ctx, e)
	if err != nil || replayed != first {
		t.Fatal("timestamp changed on replay", replayed, err)
	}
	page, err := s.QueryEvidence(ctx, c.Lane, m.ID, 0, 100)
	if err != nil || len(page) != 1 {
		t.Fatal(page, err)
	}
	if page[0] != first {
		t.Fatal("query lost timestamp", page)
	}
}

func TestLogTimeInitializesWithoutBackfill(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "existing.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	// Emulate a database made before timestamp recording, without rewriting rows.
	_, err = db.Exec(`DROP TRIGGER studio_run_log_record_time; DROP TABLE studio_run_log_times;
INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?, 'old','invocation','old','dispatch/old/response',?)`, m.ID, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	page, err := s.QueryEvidence(ctx, c.Lane, m.ID, 0, 100)
	if err != nil || len(page) != 1 {
		t.Fatal(page, err)
	}
	if page[0].RecordedAt != "" {
		t.Fatal("fabricated historical timestamp", page)
	}
}
