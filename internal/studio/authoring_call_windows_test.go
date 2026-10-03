package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func authoringCallFixture(t *testing.T) (*Store, AuthoringCallRequest) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "authoring-call.sqlite"))
	observedAccount(t, s, "one")
	admission := manifestFixture(t, s) // Room/Crew material only; no Run admission.
	var source crew.SnapshotMaterial
	if err := json.Unmarshal([]byte(admission.Crew.content), &source); err != nil {
		t.Fatal(err)
	}
	source.Tools = []crew.ToolID{}
	source.Route = crew.RoleRoutePreference{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority"}
	raw, _ := json.Marshal(source)
	assignment := crew.AuthoringAssignment{Source: source, SourceDigest: sha256.Sum256(raw), Purpose: "goal_authoring", Output: "authoring_proposal", Instructions: "fixture: propose a Goal and Tasks as JSON"}
	raw, _ = json.Marshal(assignment)
	assignment.Digest = sha256.Sum256(raw)
	edit := authoringEditFixture()
	edit.Project = string(source.Project)
	revision, err := s.SaveAuthoringDraft(t.Context(), edit)
	if err != nil {
		t.Fatal(err)
	}
	return s, AuthoringCallRequest{Project: revision.Project, Case: revision.Case, Revision: revision.Revision, Digest: revision.Digest, Principal: revision.Principal, Authority: "authority", Request: "generate", Assignment: assignment}
}

func allowAuthoringFixture(context.Context, *sql.Tx) error { return nil }

func authoringFixtureStream() string {
	old := `{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}`
	proposal := `{"Goal":{"Title":"Proposed goal","Description":"From the input"},"Tasks":[{"Key":"a","Title":"A","Content":"Implement A","Predecessors":[]},{"Key":"b","Title":"B","Content":"Implement B","Predecessors":["a"]}],"Dependencies":[{"From":"a","To":"b","Evidence":"Input says A then B","Uncertainty":""}],"Questions":[]}`
	before, _ := json.Marshal(old)
	after, _ := json.Marshal(proposal)
	return strings.ReplaceAll(nativeFinalStream(), string(before), string(after))
}

func TestAuthoringModelCallReplayAndNoRun(t *testing.T) {
	s, c := authoringCallFixture(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var request struct {
			Tools        []json.RawMessage
			Instructions string
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if len(request.Tools) != 0 {
			t.Error("authoring Tool authority expanded")
		}
		_, _ = w.Write([]byte(authoringFixtureStream()))
	}))
	defer server.Close()
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	first, err := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture)
	if err != nil || first.State != "completed" {
		t.Fatalf("generation: %+v %v", first, err)
	}
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = reopened
	replay, err := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture)
	if err != nil || replay.CallID != first.CallID || calls.Load() != 1 {
		t.Fatalf("replay: %+v %v calls=%d", replay, err, calls.Load())
	}
	if replay.Proposal.Tasks[1].Predecessors[0] != "a" || replay.Usage.Output.Value == nil {
		t.Fatal("proposal/usage lost")
	}
	var runs int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_runs`).Scan(&runs); err != nil || runs != 0 {
		t.Fatal("authoring admitted a Run", runs, err)
	}
	c.Digest[0]++
	if _, err := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture); !errors.Is(err, ErrConflict) {
		t.Fatal("different bytes replayed", err)
	}
}

func TestAuthoringCompletedAllowsNextExplicitRequest(t *testing.T) {
	s, c := authoringCallFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(authoringFixtureStream())) }))
	defer server.Close()
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	first, err := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture)
	if err != nil || first.State != "completed" {
		t.Fatal(first, err)
	}
	c.Request = "next-explicit-request"
	next, err := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture)
	if err != nil || next.State != "completed" || next.CallID == first.CallID {
		t.Fatal("settled call blocked next explicit request", next, err)
	}
}

func TestAuthoringUnknownBlocksNewRequest(t *testing.T) {
	s, c := authoringCallFixture(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(200) }))
	defer server.Close()
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	first, _ := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture)
	if first.State != "response_unknown" {
		t.Fatalf("lost result: %+v", first)
	}
	replay, err := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture)
	if err != nil || replay.State != "response_unknown" || calls.Load() != 1 {
		t.Fatal("unknown resent", replay, err)
	}
	c.Request = "bypass"
	if _, err := executor.GenerateAuthoring(t.Context(), c, allowAuthoringFixture); !errors.Is(err, ErrConflict) {
		t.Fatal("new key bypassed unknown", err)
	}
	if calls.Load() != 1 {
		t.Fatal("unknown call duplicated")
	}
}

func TestAuthoringHeadChangesBeforeIntent(t *testing.T) {
	s, c := authoringCallFixture(t)
	revision, err := s.recordAuthoringCall(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	owner, route, input, err := authoringCallInput(c, revision)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := s.selectAuthoringCall(t.Context(), c, owner, route, allowAuthoringFixture)
	if err != nil {
		t.Fatal(err)
	}
	edit := authoringEditFixture()
	edit.Project = c.Project
	edit.Command = "edit"
	edit.ExpectedRevision = 1
	edit.Draft.Tasks[0].Content = "Changed"
	if _, err := s.SaveAuthoringDraft(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	_, first, _, err := NewCodexExecutor(s).prepareAuthoringDispatch(t.Context(), c, owner, selected, input, allowAuthoringFixture)
	if !errors.Is(err, ErrConflict) || first {
		t.Fatal("stale head admitted", err)
	}
}
