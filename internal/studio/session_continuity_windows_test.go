package studio

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sessionAttempt(t *testing.T, s *Store, previous RunManifest, node, purpose string) RunManifest {
	t.Helper()
	crew, err := CaptureCrewMaterial(previous.Admission.Crew, previous.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	origin := previous.Admission.Origin
	request := *origin.WorkExecution
	request.RunID, request.SessionPurpose = node, purpose
	if purpose == previous.Admission.Origin.WorkExecution.SessionPurpose {
		request.ContextSourceRun = previous.Admission.Origin.WorkExecution.RunID
	} else {
		request.ContextSourceRun = ""
		request.ContextKey = purpose
	}
	origin.WorkExecution = &request
	budget := previous.Admission.Budget
	budget.PreviousRun = previous.ID
	next, err := admitSessionFixture(s, t.Context(), AdmissionCommand{Lane: previous.Admission.Lane, Origin: origin, Crew: crew, Execution: previous.Admission.Execution, ContextView: previous.Admission.ContextView, Budget: budget})
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func TestSessionPagingGenerationArchiveAndWriterFence(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "session-archive.sqlite"))
	first := admitSourceTools(t, s, "session-archive", []string{"source.read"})
	head, policy := contextPagingHead(t, s, first)
	candidate, err := buildContextPagingCandidate(first.Admission.Lane, head, policy, nil)
	if err != nil {
		t.Fatal(err)
	}
	paged, err := s.publishContextPaging(t.Context(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	next := sessionAttempt(t, s, first, "next-attempt", first.Admission.Origin.WorkExecution.SessionPurpose)
	stale := sessionAttempt(t, s, first, "stale-attempt", first.Admission.Origin.WorkExecution.SessionPurpose)
	work, generation, archive, err := s.inheritedContextState(t.Context(), InvocationContextCommand{Lane: next.Admission.Lane, Run: next.ID})
	if err != nil || generation != paged.PagingGeneration || archive != paged.ArchiveHead || !reflect.DeepEqual(work, paged.ActiveWork) {
		t.Fatal("committed generation not inherited", err)
	}
	current := paged
	current.Run, current.ID, current.Previous, current.ManifestDigest = next.ID, "", "", next.Digest
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &current); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO studio_context_heads VALUES(?,?)`, next.ID, current.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	assertContextArchiveRead(t, s, next, *candidate.archive)
	oldHead, err := s.SessionRunHead(t.Context(), first.Admission.Lane.Room.Project, first.ID)
	if err != nil || oldHead.View != paged.ID {
		t.Fatal("later attempt changed checkpoint position", err)
	}
	loser := current
	loser.Run, loser.ID, loser.ManifestDigest = stale.ID, "", stale.Digest
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return saveContextView(t.Context(), tx, &loser) }); !errors.Is(err, ErrConflict) {
		t.Fatal("stale Session writer advanced head", err)
	}
}

func TestSessionImplementationReviewFixRestoresNativeHistory(t *testing.T) {
	s, command, _ := privateReplayFixture(t)
	first, err := s.Manifest(t.Context(), command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}
	review := sessionAttempt(t, s, first, "independent-review-attempt", "review:new-candidate")
	if review.Admission.Session == first.Admission.Session || review.Admission.SessionSource != nil {
		t.Fatal("independent review inherited implementation conversation")
	}
	next := sessionAttempt(t, s, first, "fix-attempt", first.Admission.Origin.WorkExecution.SessionPurpose)
	if next.Admission.Session != first.Admission.Session || next.Admission.SessionSource == nil {
		t.Fatal("fix did not return to original Session")
	}
	head, err := s.ContextHead(t.Context(), command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := s.sessionHistory(t.Context(), next)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(head.Invocation.Content, restored.Invocation.Content[:len(head.Invocation.Content)]) || len(restored.Invocation.Content) <= len(head.Invocation.Content) {
		t.Fatal("exact history or final response lost")
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if !strings.Contains(string(raw), "synthetic-private") || !strings.Contains(string(raw), "reviewed") {
			t.Errorf("native private=%t final response=%t", strings.Contains(string(raw), "synthetic-private"), strings.Contains(string(raw), "reviewed"))
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	output, err := NewAgentExecutor(s).ExecuteCodex(t.Context(), LoopCommand{Lane: next.Admission.Lane, Run: next.ID, Progress: ProgressPolicy{Revision: "session-fix", WindowSteps: 10}}, executor)
	if err != nil || output.Outcome != "completed" || calls != 1 {
		t.Fatalf("fix outcome=%s calls=%d err=%v", output.Outcome, calls, err)
	}
	delivered, err := s.DispatchEvidence(t.Context(), next.Admission.Lane, next.ID, output.Dispatches[0])
	if err != nil || !reflect.DeepEqual(delivered.Invocation.Request.Instructions, head.Invocation.Instructions) {
		t.Fatal("same execution settings rewrote P", err)
	}
}
