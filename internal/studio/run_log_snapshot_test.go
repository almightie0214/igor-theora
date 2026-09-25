package studio

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestRunLogSnapshotCutFreezesCandidatesAndTargets(t *testing.T) {
	s, command, manifest, first, second, cut := runLogSnapshotFixture(t)
	defer cut.Close()
	assertSnapshotCutIdentity(t, cut, second)
	third := mustAppendSnapshotBatch(t, s, command.Lane, manifest.ID, "dispatch-1", publicBatch("invocation-1", "item-1", "event-3", "after"))
	subscription, high, err := s.SubscribeProjectRunLog(t.Context(), command.Lane.Room.Project, MaxRunLogBatchBytes)
	if err != nil || high != third.Sequence {
		t.Fatal("register did not capture H", high, third.Sequence, err)
	}
	subscription.Cancel()
	subscription.Wait()
	page, err := cut.QueryRunLogPage(t.Context(), manifest.ID, 0, first.bytes)
	assertSnapshotFirstPage(t, page, first, err)
	page2, err := cut.QueryRunLogPage(t.Context(), manifest.ID, page.Next, MaxRunLogBatchBytes)
	assertSnapshotSecondPage(t, page2, second, err)
	replay, err := s.ReplayRunLogs(t.Context(), []RunLogReplaySource{{Candidate: cut.Candidates()[0], After: second.Sequence}}, high, MaxRunLogBatchBytes)
	assertSnapshotReplay(t, replay, third, err)
}

func runLogSnapshotFixture(t *testing.T) (*Store, AdmissionCommand, RunManifest, RunLogBatch, RunLogBatch, *RunLogSnapshot) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "snapshot.sqlite"))
	command := manifestFixture(t, s)
	command.Origin.NodeRun.ExecutionGraph = json.RawMessage(`{"ID":"graph","Revision":1}`)
	manifest, err := s.Admit(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	first := mustAppendSnapshotBatch(t, s, command.Lane, manifest.ID, "dispatch-1", publicBatch("invocation-1", "item-1", "event-1", "before"))
	second := mustAppendSnapshotBatch(t, s, command.Lane, manifest.ID, "dispatch-2", publicBatch("invocation-2", "item-2", "event-2", "also-before"))
	cut, err := s.OpenRunLogSnapshot(t.Context(), command.Lane.Room.Project, command.Origin.NodeRun.Goal, command.Origin.NodeRun.Task)
	if err != nil {
		t.Fatal(err)
	}
	return s, command, manifest, first, second, cut
}

func mustAppendSnapshotBatch(t *testing.T, s *Store, lane LaneRef, run AgentRunID, dispatch string, observations []RunLogPublicObservation) RunLogBatch {
	t.Helper()
	batch, err := s.appendRunLogBatch(t.Context(), lane, run, dispatch, observations)
	if err != nil {
		t.Fatal(err)
	}
	return batch
}

func assertSnapshotCutIdentity(t *testing.T, cut *RunLogSnapshot, second RunLogBatch) {
	t.Helper()
	if cut.HighWater() != second.Sequence || len(cut.Candidates()) != 1 {
		t.Fatal(cut.HighWater(), cut.Candidates())
	}
}

func assertSnapshotFirstPage(t *testing.T, page RunLogPage, first RunLogBatch, err error) {
	t.Helper()
	if err != nil || len(page.Batches) != 1 || page.Batches[0].Sequence != first.Sequence || !page.More {
		t.Fatal(page, err)
	}
}

func assertSnapshotSecondPage(t *testing.T, page2 RunLogPage, second RunLogBatch, err error) {
	t.Helper()
	if err != nil || len(page2.Batches) != 1 || page2.Batches[0].Sequence != second.Sequence || page2.CoveredThrough != second.Sequence || page2.More {
		t.Fatal(page2, err)
	}
}

func assertSnapshotReplay(t *testing.T, replay RunLogReplayPage, third RunLogBatch, err error) {
	t.Helper()
	if err != nil || len(replay.Batches) != 1 || replay.Batches[0].Sequence != third.Sequence || replay.Through != third.Sequence || replay.More {
		t.Fatal(replay, err)
	}
}

func TestRunLogSnapshotDoesNotDecodeUnrelatedTaskBodies(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "isolation.sqlite"))
	selected := manifestFixture(t, s)
	selected.Origin.NodeRun.ExecutionGraph = json.RawMessage(`{"ID":"graph","Revision":1}`)
	selectedManifest, err := s.Admit(t.Context(), selected)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.appendRunLogBatch(t.Context(), selected.Lane, selectedManifest.ID, "selected", publicBatch("selected-invocation", "item", "selected-event", "selected")); err != nil {
		t.Fatal(err)
	}
	unrelated := selected
	unrelated.Origin.NodeRun = new(NodeRunRequest(*selected.Origin.NodeRun))
	unrelated.Origin.NodeRun.Task, unrelated.Origin.NodeRun.RunID = "other-task", "other-node-run"
	unrelatedManifest, err := s.Admit(t.Context(), unrelated)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := s.appendRunLogBatch(t.Context(), unrelated.Lane, unrelatedManifest.ID, "unrelated", publicBatch("unrelated-invocation", "item", "unrelated-event", "unrelated"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TRIGGER studio_run_log_observations_no_update; UPDATE studio_run_log_observations SET payload='not-json',payload_bytes=8 WHERE sequence=?`, bad.Sequence); err != nil {
		t.Fatal(err)
	}
	cut, err := s.OpenRunLogSnapshot(t.Context(), selected.Lane.Room.Project, selected.Origin.NodeRun.Goal, selected.Origin.NodeRun.Task)
	if err != nil || len(cut.Candidates()) != 1 || cut.Candidates()[0].Manifest.ID != selectedManifest.ID {
		t.Fatal(cut, err)
	}
	if err = cut.SelectCandidates(cut.Candidates()); err != nil {
		t.Fatal(err)
	}
	pages := drainRunLogSnapshotPages(t, cut)
	var batches []RunLogBatch
	for _, page := range pages {
		batches = append(batches, page.Batches...)
	}
	if len(batches) != 1 || batches[0].Run != selectedManifest.ID || batches[0].Dispatch != "selected" {
		t.Fatal("unrelated Task affected selected snapshot", batches)
	}
}

func drainRunLogSnapshotPages(t *testing.T, cut *RunLogSnapshot) []RunLogPage {
	t.Helper()
	var pages []RunLogPage
	var position RunLogSnapshotPosition
	for {
		page, err := cut.QueryPage(t.Context(), position, 1024)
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

func TestRunLogReplayVerifiesEmptyThroughAndRejectsPositions(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "replay.sqlite"))
	command := manifestFixture(t, s)
	command.Origin.NodeRun.ExecutionGraph = json.RawMessage(`{"ID":"graph","Revision":1}`)
	manifest, err := s.Admit(t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	cut, err := s.OpenRunLogSnapshot(t.Context(), command.Lane.Room.Project, command.Origin.NodeRun.Goal, command.Origin.NodeRun.Task)
	if err != nil {
		t.Fatal(err)
	}
	candidate := cut.Candidates()[0]
	cut.Close()
	if _, err = s.appendEvidence(t.Context(), EvidenceCommand{Lane: command.Lane, Run: manifest.ID, Command: "legacy", Kind: EvidenceSelectionFailure, Reference: "legacy", Digest: [32]byte{1}}); err != nil {
		t.Fatal(err)
	}
	var high int64
	if err = s.db.QueryRow(`SELECT MAX(sequence) FROM studio_run_evidence`).Scan(&high); err != nil {
		t.Fatal(err)
	}
	page, err := s.ReplayRunLogs(t.Context(), []RunLogReplaySource{{Candidate: candidate}}, high, 1024)
	if err != nil || len(page.Batches) != 0 || page.Through != high || page.More {
		t.Fatal(page, err)
	}
	for _, source := range []RunLogReplaySource{{Candidate: candidate, After: -1}, {Candidate: candidate, After: high + 1}} {
		if _, err = s.ReplayRunLogs(t.Context(), []RunLogReplaySource{source}, high, 1024); err == nil {
			t.Fatal("invalid position accepted", source)
		}
	}
	if _, err = s.ReplayRunLogs(t.Context(), []RunLogReplaySource{{Candidate: candidate}}, high+1, 1024); err == nil {
		t.Fatal("future through accepted")
	}
}
