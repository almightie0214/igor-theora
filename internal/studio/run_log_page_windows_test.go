package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunLogPageBundlesBodyAndRefreshesReceipts(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	first := flattenRunLogPages(drainRunLogSnapshot(t, selectedRunLogSnapshot(t, s, c.Lane, c.Run), 4<<20))
	if len(first) != 1 || first[0].Observations[0].Status != "pending" {
		t.Fatal(first)
	}
	intent.OAuth.ProtectedPrivate = []byte("private-wire")
	intent.Invocation.Request.Instructions = []string{"private-instruction"}
	intent.Invocation.Result = InvocationResult{Invocation: intent.Dispatch, Content: []InvocationContent{{Role: "assistant", Text: strings.Repeat("public output", 1000)}}}
	if err = s.saveDispatch(ctx, intent); err != nil {
		t.Fatal(err)
	}
	// The first cut stays immutable; the response is delivered only by the next
	// durable position, never by rereading the mutable dispatch body.
	currentCut := selectedRunLogSnapshot(t, s, c.Lane, c.Run)
	page := flattenRunLogPages(drainRunLogSnapshot(t, currentCut, 64))
	if len(page) != 2 || page[1].Observations[0].Status == "pending" || page[1].Sequence <= first[0].Sequence {
		t.Fatal(page)
	}
	if _, err = currentCut.QueryPage(ctx, RunLogSnapshotPosition{Phase: runLogSnapshotJournal, Sequence: currentCut.HighWater() + 1}, 4<<20); err == nil {
		t.Fatal("future position accepted")
	}
}

func TestRunLogSnapshotSynthesizesPreFeatureCanonicalOnceWithoutBackfill(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(t.Context(), c, wire)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TRIGGER studio_run_log_observations_no_delete; DELETE FROM studio_run_log_observations`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.appendRunLogBatch(t.Context(), c.Lane, c.Run, intent.Dispatch, []RunLogPublicObservation{publicRunLogUpdate("record/legacy/new", c.Request.ID, "record", intent.Dispatch+"/late", "call_confirmation", "", "ended")}); err != nil {
		t.Fatal(err)
	}
	pages := drainRunLogSnapshot(t, selectedRunLogSnapshot(t, s, c.Lane, c.Run), 4<<20)
	batches := flattenRunLogPages(pages)
	if len(batches) != 2 || batches[0].Sequence != 0 || batches[0].Target != "dispatch" || batches[1].Target != "record" {
		t.Fatal(batches)
	}
	raw, _ := json.Marshal(pages)
	assertPrivateInstructionsAbsent(t, raw, c.Request.Instructions)
	var rows int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_run_log_observations`).Scan(&rows); err != nil || rows != 1 {
		t.Fatal("snapshot backfilled old evidence", rows, err)
	}
}

func assertPrivateInstructionsAbsent(t *testing.T, raw []byte, instructions []string) {
	t.Helper()
	for _, instruction := range instructions {
		if instruction != "" && strings.Contains(string(raw), instruction) {
			t.Fatal("pre-feature synthesis exposed private request material")
		}
	}
}

func TestRunLogSnapshotPageKeepsPreFeatureResponseAfterSCatchUpOnly(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(t.Context(), c, wire)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TRIGGER studio_run_log_observations_no_delete; DELETE FROM studio_run_log_observations`); err != nil {
		t.Fatal(err)
	}
	manifest, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	origin := manifest.Admission.Origin.WorkExecution
	cut, err := s.OpenRunLogSnapshot(t.Context(), c.Lane.Room.Project, origin.Goal, origin.Task)
	if err != nil {
		t.Fatal(err)
	}
	if err = cut.SelectCandidates(cut.Candidates()); err != nil {
		t.Fatal(err)
	}
	snapshotThrough := cut.HighWater()
	intent.Invocation.Result = InvocationResult{Invocation: intent.Dispatch, Terminal: InvocationTerminal{Reason: "completed"}}
	if err = s.saveDispatch(t.Context(), intent); err != nil {
		t.Fatal(err)
	}
	pages := drainStudioRunLogSnapshot(t, cut)
	var batches []RunLogBatch
	for _, page := range pages {
		batches = append(batches, page.Batches...)
	}
	if len(batches) != 1 || batches[0].Sequence != 0 || batches[0].Observations[0].Status != "pending" {
		t.Fatal("post-S response entered snapshot", batches)
	}
	high := runLogHighWater(t, s)
	replay, err := s.ReplayRunLogs(t.Context(), []RunLogReplaySource{{Candidate: cut.Candidates()[0], After: snapshotThrough}}, high, MaxRunLogBatchBytes)
	if err != nil || len(replay.Batches) != 1 || replay.Batches[0].Observations[0].Status != "completed" {
		t.Fatal("post-S response missing from catch-up", replay, err)
	}
}

func drainStudioRunLogSnapshot(t *testing.T, cut *RunLogSnapshot) []RunLogPage {
	t.Helper()
	var pages []RunLogPage
	var position RunLogSnapshotPosition
	for {
		page, err := cut.QueryPage(t.Context(), position, 1)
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
