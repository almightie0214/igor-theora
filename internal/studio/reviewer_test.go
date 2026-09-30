package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func reviewerFixture(t *testing.T) (*Store, ReviewerCommand) {
	t.Helper()
	return reviewerFixtureSource(t, gateFixtureSource)
}

func reviewerFixtureSource(t *testing.T, source string) (*Store, ReviewerCommand) {
	t.Helper()
	requireStructuralGateCheckerExecution(t)
	s, gate, authority := structuralGateFixture(t, source)
	ref, err := s.ExecuteStructuralGate(context.Background(), gate, authority)
	if err != nil {
		t.Fatal(err)
	}
	admission := manifestFixture(t, s)
	var material map[string]any
	if err = json.Unmarshal([]byte(admission.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = []string{"workspace.read"}
	raw, _ := json.Marshal(material)
	admission.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(context.Background(), AppendCommand{Lane: admission.Lane, Command: "private", Visibility: Private, Body: "implementer-private"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(context.Background(), AppendCommand{Lane: admission.Lane, Command: "shared", Visibility: Shared, Body: "self-report"}); err != nil {
		t.Fatal(err)
	}
	admission.Origin.WorkExecution.Task = gate.Workspace.Origin.Task
	admission.Origin.WorkExecution.Checkpoint = []byte("resolver-private")
	admission.Origin.WorkExecution.Material.TaskObjective = "implementer-rationale"
	admission.Origin.WorkExecution.Material.WorkUnit = json.RawMessage(`{"ID":"n","private":"implementer-private"}`)
	q := admission.Origin.WorkExecution
	q.ContextKey = q.SessionPurpose
	facts, _ := json.Marshal(q.Material)
	prepared, err := s.PrepareWorkSession(t.Context(), PrepareWorkSessionCommand{Project: q.Project, CommandID: "prepare-review-fixture", WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Facts: facts}})
	if err != nil {
		t.Fatal(err)
	}
	bindFixtureSessionPreparation(q, prepared)
	return s, ReviewerCommand{Request: *admission.Origin.WorkExecution, Crew: admission.Crew, Budget: admission.Budget,
		Repository: gate.Workspace.GitRepository, Candidate: gate.Candidate, Gate: ref,
		Specification: "review task", Acceptance: "preserve source", SourcePaths: []string{"source.txt"}, Scratch: candidateTempDir(t)}
}

func TestReviewerPacketIsolationAndReplay(t *testing.T) {
	s, c := reviewerFixture(t)
	ctx := context.Background()
	m, err := s.AdmitReviewer(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	assertReviewerPacket(t, c, m.Admission.Review)
	frozen, _ := json.Marshal(m.Admission.Origin.WorkExecution)
	requested, _ := json.Marshal(c.Request)
	if string(frozen) != string(requested) {
		t.Fatal("review projection changed frozen owner evidence")
	}
	oldRoom, _ := s.CreateRoom(ctx, "p", "room")
	if m.Admission.Lane.Room == oldRoom {
		t.Fatal("review reused implementer Room")
	}
	entries, err := s.Query(ctx, JournalQuery{Lane: m.Admission.Lane, Limit: 100})
	if err != nil || len(entries) != 0 {
		t.Fatal("private journal leaked", entries, err)
	}
	var view ContextView
	if err = s.composeProtected(ctx, ContextCommand{Lane: m.Admission.Lane, Run: m.ID}, m, &view); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view.messages)
	for _, forbidden := range []string{"implementer-rationale", "implementer-private", "resolver-private"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatal("private context leaked", forbidden)
		}
	}
	assertReadableReviewerContext(t, view, m.Admission.Review)
	again, err := s.AdmitReviewer(ctx, c)
	if err != nil || !reflect.DeepEqual(m, again) {
		t.Fatal("replay", err)
	}
	c.Specification = "changed"
	if _, err = s.AdmitReviewer(ctx, c); err == nil {
		t.Fatal("rebound review Run")
	}
	reopened, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(m, reopened) {
		t.Fatal("manifest readback", err)
	}
}

func TestReviewerExactReplayDoesNotReopenExternalPacketSources(t *testing.T) {
	s, c := reviewerFixture(t)
	first, err := s.AdmitReviewer(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(c.Gate.Path); err != nil {
		t.Fatal(err)
	}
	replay, err := s.AdmitReviewer(t.Context(), c)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatal("exact replay rebuilt mutable packet sources", replay, err)
	}
}

func assertReadableReviewerContext(t *testing.T, view ContextView, packet *ReviewerPacket) {
	t.Helper()
	var projected struct {
		Diff    reviewerEvidence
		Sources map[string]reviewerEvidence
		Report  reviewerReportContext
	}
	if view.messages[2].Role != "user" || json.Unmarshal([]byte(view.messages[2].Content), &projected) != nil {
		t.Fatal("missing user evidence projection")
	}
	if projected.Diff.Text != string(packet.Diff) || projected.Sources["source.txt"].Text != "implementation" || projected.Report.Stdout.Text != string(packet.Report.Stdout) {
		t.Fatal("diff, source, or gate report not readable as exact text")
	}
	if strings.Contains(view.messages[0].Content, "+implementation") || projected.Diff.Encoding != "utf-8" {
		t.Fatal("evidence promoted to authority or encoding missing")
	}
}

func assertReviewerPacket(t *testing.T, c ReviewerCommand, p *ReviewerPacket) {
	t.Helper()
	if p == nil || p.Candidate != c.Candidate || p.Gate != c.Gate || string(p.Sources["source.txt"]) != "implementation" || !strings.Contains(string(p.Diff), "+implementation") || p.Report.SoftWarnings != 1 {
		t.Fatal("incomplete exact packet", p)
	}
	if p.ExecutionGuarantee != reviewerGuarantee {
		t.Fatal("missing honest profile guarantee")
	}
}

func TestReviewerBrokerReadsObjectsAndDeniesEffects(t *testing.T) {
	s, c := reviewerFixture(t)
	ctx := context.Background()
	m, err := s.AdmitReviewer(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, c.Repository, "source.txt", "host mutation")
	call := ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "inv", ID: "read", Tool: "workspace.read", Path: "source.txt"}
	r, err := s.DispatchTool(ctx, call)
	if err != nil || r.Status != ToolSucceeded || string(r.Output) != "implementation" {
		t.Fatal("read mutable checkout", r, err)
	}
	for _, tool := range []string{"workspace.write", "process.run", "git.commit", "git.update-ref"} {
		call.ID, call.Tool, call.Path, call.Content = tool, tool, "created", []byte("bad")
		if _, err = s.DispatchTool(ctx, call); err == nil {
			t.Fatal("review effect allowed", tool)
		}
	}
	if _, err = os.Stat(filepath.Join(c.Repository, "created")); !os.IsNotExist(err) {
		t.Fatal("source write occurred", err)
	}
	if _, err = os.Stat(filepath.Join(c.Scratch, "created")); !os.IsNotExist(err) {
		t.Fatal("scratch write occurred", err)
	}
	if _, err = s.authorizeProcess(ctx, processRequest{Lane: m.Admission.Lane, Run: m.ID, Invocation: "inv", Call: "spawn", Executable: os.Args[0]}, func(context.Context, ProcessApproval) error { return nil }); err == nil {
		t.Fatal("process allowed")
	}
	s.Shutdown()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || !reflect.DeepEqual(m, again) {
		t.Fatal("reopen lost packet", err)
	}
}

func TestReviewerRejectsStaleGateAndScratch(t *testing.T) {
	s, c := reviewerFixture(t)
	original := c
	c.Candidate.Digest[0]++
	if _, err := s.AdmitReviewer(context.Background(), c); err == nil {
		t.Fatal("wrong candidate accepted")
	}
	c = original
	c.Scratch = filepath.Join(c.Repository, ".git")
	if _, err := s.AdmitReviewer(context.Background(), c); err == nil {
		t.Fatal("repository scratch accepted")
	}
	c = original
	c.Scratch = filepath.Join(c.Repository, "docs", "reviewer-scratch")
	if err := os.MkdirAll(c.Scratch, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdmitReviewer(context.Background(), c); err == nil {
		t.Fatal("ordinary source scratch accepted")
	}
	c = original
	c.SourcePaths = []string{"../private"}
	if _, err := s.AdmitReviewer(context.Background(), c); err == nil {
		t.Fatal("source escape accepted")
	}
}

func TestReviewerAllowsReservedRepositoryScratch(t *testing.T) {
	s, c := reviewerFixture(t)
	c.Scratch = filepath.Join(c.Repository, ".theora", "scratch", "reviewer-run")
	if err := os.MkdirAll(c.Scratch, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdmitReviewer(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}
