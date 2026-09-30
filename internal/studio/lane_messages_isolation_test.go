package studio

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

func TestLaneMessageConcurrentReplay(t *testing.T) {
	s, c := messageFixture(t)
	var wg sync.WaitGroup
	receipts := make(chan LaneMessageReceipt, 12)
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := s.SubmitLaneMessage(context.Background(), c)
			if err != nil {
				t.Error(err)
			}
			receipts <- r
		}()
	}
	wg.Wait()
	close(receipts)
	var first LaneMessageReceipt
	for r := range receipts {
		if first.Sequence == 0 {
			first = r
		}
		if r != first {
			t.Fatal("duplicate receipt", r)
		}
	}
}

func TestLaneMessageSeparateRunInbox(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "runs.sqlite"))
	a := manifestFixture(t, s)
	first, err := admitSessionFixture(s, ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	a.Origin.WorkExecution.RunID = "retry-run"
	second, err := admitSessionFixture(s, ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SubmitLaneMessage(ctx, LaneMessageCommand{Lane: a.Lane, Run: first.ID, Command: "old", Kind: "note", Body: "old run note"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO studio_loops(run_id,request) VALUES(?, '{}')`, second.ID); err != nil {
		t.Fatal(err)
	}
	batch, err := s.bindLaneMessages(ctx, a.Lane, second.ID, "retry-inv")
	if err != nil || len(batch) != 0 {
		t.Fatal("old message crossed Run", batch, err)
	}
}
