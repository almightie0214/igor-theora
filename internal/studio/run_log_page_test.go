package studio

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestRunLogPageUsesBytesNotEventCount(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "logs.sqlite"))
	c := manifestFixture(t, s)
	m, err := s.Admit(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 650; i++ {
		_, err = s.appendEvidence(ctx, EvidenceCommand{Lane: c.Lane, Run: m.ID, Command: fmt.Sprint(i), Kind: EvidenceSelectionFailure, Reference: "waiting", Digest: [32]byte{1}})
		if err != nil {
			t.Fatal(err)
		}
	}
	full, err := s.QueryRunLogPage(ctx, c.Lane, m.ID, 0, nil, 4<<20)
	if err != nil || len(full.Events) != 650 || full.More {
		t.Fatal(len(full.Events), full.More, err)
	}
	var after int64
	count := 0
	for {
		page, err := s.QueryRunLogPage(ctx, c.Lane, m.ID, after, nil, 1024)
		if err != nil || page.Next <= after {
			t.Fatal(page, err)
		}
		count += len(page.Events)
		after = page.Next
		if !page.More {
			break
		}
	}
	if count != 650 || after != full.Next {
		t.Fatal(count, after, full.Next)
	}
	foreign := c.Lane
	foreign.Room.Project = "foreign"
	if _, err = s.QueryRunLogPage(ctx, foreign, m.ID, 0, nil, 1024); err == nil {
		t.Fatal("foreign lane accepted")
	}
}
