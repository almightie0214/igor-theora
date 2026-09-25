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
	for i := range 40 {
		_, err = s.appendRunLogBatch(ctx, c.Lane, m.ID, fmt.Sprintf("dispatch-%d", i), publicBatch(fmt.Sprintf("invocation-%d", i), "item", fmt.Sprintf("event-%d", i), "text"))
		if err != nil {
			t.Fatal(err)
		}
	}
	full, err := s.QueryRunLogPage(ctx, c.Lane, m.ID, 0, nil, 4<<20)
	if err != nil || len(full.Batches) != 40 || full.More {
		t.Fatal(len(full.Batches), full.More, err)
	}
	var after int64
	count := 0
	for {
		page, err := s.QueryRunLogPage(ctx, c.Lane, m.ID, after, nil, 256)
		if err != nil || page.Next <= after {
			t.Fatal(page, err)
		}
		count += len(page.Batches)
		after = page.Next
		if !page.More {
			break
		}
	}
	if count != 40 || after != full.Next {
		t.Fatal(count, after, full.Next)
	}
	foreign := c.Lane
	foreign.Room.Project = "foreign"
	if _, err = s.QueryRunLogPage(ctx, foreign, m.ID, 0, nil, 1024); err == nil {
		t.Fatal("foreign lane accepted")
	}
}
