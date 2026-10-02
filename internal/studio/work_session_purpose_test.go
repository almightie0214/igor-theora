package studio

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLongFlowSessionPurposePreparationAndAdmission(t *testing.T) {
	for _, prefix := range []string{"review:", "work:"} {
		t.Run(prefix, func(t *testing.T) {
			_, s := openJournal(t, filepath.Join(t.TempDir(), "session-purpose.sqlite"))
			c := manifestFixture(t, s)
			setWorkIdentity(t, c.Origin.WorkExecution, flowPurposeWorkIdentity())
			q := c.Origin.WorkExecution
			q.SessionPurpose = prefix + q.WorkUnit
			q.ContextKey = q.SessionPurpose
			if _, err := CaptureWorkExecutionRequest(*q); err != nil {
				t.Fatal("long Flow family capture", err)
			}
			prepared := prepareLongPurposeFixture(t, s, q)
			m, err := s.Admit(t.Context(), c)
			if err != nil {
				t.Fatal("prepared Flow purpose rejected by admission", err)
			}
			if m.Admission.Session != prepared.Session || m.Admission.Origin.WorkExecution.SessionPurpose != q.SessionPurpose {
				t.Fatal("owner purpose or selected Session changed")
			}
			reopened, err := OpenStore(t.Context(), s.db)
			if err != nil {
				t.Fatal(err)
			}
			replay, err := reopened.Admit(t.Context(), c)
			if err != nil || !reflect.DeepEqual(replay, m) {
				t.Fatal("long-purpose admission replay changed", err)
			}
		})
	}
}

func prepareLongPurposeFixture(t *testing.T, s *Store, q *WorkExecutionRequest) WorkSessionPreparation {
	t.Helper()
	facts, err := json.Marshal(q.Material)
	if err != nil {
		t.Fatal(err)
	}
	command := PrepareWorkSessionCommand{Project: q.Project, CommandID: "long-purpose-preparation", WorkflowRun: q.WorkflowRun, Purpose: q.SessionPurpose, ContextKey: q.ContextKey, Handoff: WorkSessionHandoff{Goal: q.Goal, Task: q.Task, Facts: facts}}
	prepared, err := s.PrepareWorkSession(t.Context(), command)
	if err != nil {
		t.Fatal("Flow-owned long SessionPurpose rejected during preparation", err)
	}
	replay, err := s.PrepareWorkSession(t.Context(), command)
	if err != nil || !reflect.DeepEqual(replay, prepared) {
		t.Fatal("lost preparation response selected another Session", err)
	}
	command.Purpose += "-other"
	if _, err = s.PrepareWorkSession(t.Context(), command); !errors.Is(err, ErrConflict) {
		t.Fatal("same command accepted changed owner purpose", err)
	}
	bindFixtureSessionPreparation(q, prepared)
	return prepared
}

func TestLongFlowReviewPurposeKeepsExactPacketAndSelectedSession(t *testing.T) {
	s, c := reviewerFixture(t)
	setWorkIdentity(t, &c.Request, flowPurposeWorkIdentity())
	c.Request.SessionPurpose = "review:" + c.Request.WorkUnit
	c.Request.ContextKey = strings.Repeat("c", 64)
	selected := prepareLongPurposeFixture(t, s, &c.Request)
	m, err := s.AdmitReviewer(t.Context(), c)
	if err != nil {
		t.Fatal("long-purpose Reviewer could not admit exact packet", err)
	}
	if m.Admission.Session != selected.Session || m.Admission.SessionPreparation.Purpose != c.Request.SessionPurpose {
		t.Fatal("Reviewer Lane replaced the selected Session")
	}
	assertReviewerPacket(t, c, m.Admission.Review)
	replay, err := s.AdmitReviewer(t.Context(), c)
	if err != nil || !reflect.DeepEqual(replay, m) {
		t.Fatal("Reviewer admission replay changed", err)
	}
	c.Request.SessionPurpose += "-other"
	if _, err = s.AdmitReviewer(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("Reviewer rebound to another purpose", err)
	}
}

func TestFlowSessionPurposeIntegrityKeepsStudioKeyBounds(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "purpose-validation.sqlite"))
	c := PrepareWorkSessionCommand{Project: "p", CommandID: "prepare", WorkflowRun: "workflow", ContextKey: "context", Handoff: WorkSessionHandoff{Goal: "g", Task: "t", Facts: json.RawMessage(`{}`)}}
	for _, purpose := range []string{"", " padded", "padded ", "line\nfeed", "carriage\rreturn", "zero\x00byte", string([]byte{0xff})} {
		c.Purpose = purpose
		if _, err := s.PrepareWorkSession(t.Context(), c); !errors.Is(err, ErrConflict) {
			t.Fatalf("invalid purpose %q accepted: %v", purpose, err)
		}
	}
	c.Purpose = "review:" + flowPurposeWorkIdentity()
	c.ContextKey = "invalid\x00family"
	if _, err := s.PrepareWorkSession(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("ContextKey text integrity lost", err)
	}
	c.ContextKey, c.CommandID = "context", strings.Repeat("k", 257)
	if _, err := s.PrepareWorkSession(t.Context(), c); !errors.Is(err, ErrConflict) {
		t.Fatal("command length limit broadened", err)
	}
}

// Matches the four retained recovery prefixes and intake identity of Task #434.
func flowPurposeWorkIdentity() string {
	return strings.Repeat(strings.Repeat("a", 64)+"/", 4) + "intake-" + strings.Repeat("b", 64) + "-task-1-review"
}
