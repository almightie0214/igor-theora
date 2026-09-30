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
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		_, err = s.appendRunLogBatch(ctx, c.Lane, m.ID, fmt.Sprintf("dispatch-%d", i), publicBatch(fmt.Sprintf("invocation-%d", i), "item", fmt.Sprintf("event-%d", i), "text"))
		if err != nil {
			t.Fatal(err)
		}
	}
	cut := selectedRunLogSnapshot(t, s, c.Lane, m.ID)
	full := flattenRunLogPages(drainRunLogSnapshot(t, cut, 4<<20))
	paged := flattenRunLogPages(drainRunLogSnapshot(t, cut, 256))
	if len(full) != 40 || len(paged) != len(full) {
		t.Fatal(len(full), len(paged))
	}
	foreign := c.Lane
	foreign.Room.Project = "foreign"
	if _, err = s.Manifest(ctx, foreign, m.ID); err == nil {
		t.Fatal("foreign lane accepted")
	}
}

func selectedRunLogSnapshot(t testing.TB, s *Store, lane LaneRef, run AgentRunID) *RunLogSnapshot {
	t.Helper()
	manifest, err := s.Manifest(t.Context(), lane, run)
	if err != nil || manifest.Admission.Origin.WorkExecution == nil {
		t.Fatal(manifest, err)
	}
	origin := manifest.Admission.Origin.WorkExecution
	cut, err := s.OpenRunLogSnapshot(t.Context(), lane.Room.Project, origin.Goal, origin.Task)
	if err != nil {
		t.Fatal(err)
	}
	var selected []RunLogCandidate
	for _, candidate := range cut.Candidates() {
		if candidate.Manifest.ID == run {
			selected = append(selected, candidate)
		}
	}
	if len(selected) != 1 || cut.SelectCandidates(selected) != nil {
		t.Fatal("exact Run missing from snapshot", selected)
	}
	return cut
}

func drainRunLogSnapshot(t testing.TB, cut *RunLogSnapshot, budget int) []RunLogPage {
	t.Helper()
	var pages []RunLogPage
	var position RunLogSnapshotPosition
	for {
		page, err := cut.QueryPage(t.Context(), position, budget)
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, page.Pages...)
		if !page.More {
			return pages
		}
		position = page.Next
	}
}

func flattenRunLogPages(pages []RunLogPage) []RunLogBatch {
	var batches []RunLogBatch
	for _, page := range pages {
		batches = append(batches, page.Batches...)
	}
	return batches
}
