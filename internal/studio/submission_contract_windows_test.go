package studio

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestSubmissionContractObservationWithoutRecoveryOrContext(t *testing.T) {
	s, c, _ := submissionContinuationFixture(t, false)
	r, _, err := s.beginLoop(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	cheap, err := s.tokenObservation(t.Context(), c, &r, false)
	if err != nil {
		t.Fatal(err)
	}
	detailed, err := s.tokenObservation(t.Context(), c, &r, true)
	if err != nil || cheap.Work != detailed.Work {
		t.Fatal("cheap/detailed observation differs", err)
	}
	var evidence map[string]json.RawMessage
	if err = json.Unmarshal(detailed.Evidence, &evidence); err != nil {
		t.Fatal(err)
	}
	if string(evidence["ContextHead"]) != `""` || len(evidence["SubmissionRecovery"]) != 0 {
		t.Fatal("fixture unexpectedly has a worker view or recovery proof")
	}
	var contract map[string]any
	if err = json.Unmarshal(evidence["SubmissionContract"], &contract); err != nil {
		t.Fatal("supervisor lacks current submission contract before worker preparation", err)
	}
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	request := InvocationRequest{OutputContract: "implementation_result"}
	if err = appendSubmissionContractContext(&request, m); err != nil {
		t.Fatal(err)
	}
	var worker struct{ SubmissionContract map[string]any }
	if err = json.Unmarshal([]byte(request.Content[0].Text), &worker); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(worker.SubmissionContract, contract) {
		t.Fatal("worker and supervisor have different current submission rules")
	}
}

func TestSubmissionContractProcedureFencesGrant(t *testing.T) {
	s, c, _ := submissionContinuationFixture(t, false)
	r, _, err := s.beginLoop(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := s.tokenObservation(t.Context(), c, &r, true)
	if err != nil {
		t.Fatal(err)
	}
	var work tokenWorkEvidence
	if err = json.Unmarshal(observation.Evidence, &work); err != nil {
		t.Fatal(err)
	}
	work.Task = nil // Detailed task prose is already covered by the admission digest.
	if budgetplan.Digest(work) != observation.Work {
		t.Fatal("Work digest excludes part of the current submission descriptor")
	}
	request := budgetplan.Request{Observation: observation}
	request.ID = request.Identity()
	committed := false
	commit := func() error { committed = true; return nil }
	if err = s.guardTokenObservation(t.Context(), c, &r, request, commit); err != nil || !committed {
		t.Fatal("unchanged current observation cannot grant", err)
	}
	work.SubmissionContract.Procedure += " different correction meaning"
	changed := request
	changed.Observation.Work = budgetplan.Digest(work)
	if changed.Observation.Work == observation.Work || changed.Identity() == request.ID {
		t.Fatal("Procedure meaning did not affect Work and request identity")
	}
	committed = false
	if err = s.guardTokenObservation(t.Context(), c, &r, changed, commit); !errors.Is(err, budgetplan.ErrStale) || committed {
		t.Fatal("mismatched Procedure semantics passed the grant fence", err)
	}
}

func TestSubmissionContractUsesWorkerCrewOutput(t *testing.T) {
	for _, contract := range []string{"implementation_result", "revised_artifact", "findings_and_verdict"} {
		t.Run(contract, func(t *testing.T) {
			s, c, _ := submissionContinuationFixture(t, false, func(a *AdmissionCommand) {
				setSubmissionContractCrew(t, a, contract)
			})
			r, _, err := s.beginLoop(t.Context(), c)
			if err != nil {
				t.Fatal(err)
			}
			observation, err := s.tokenObservation(t.Context(), c, &r, true)
			if err != nil {
				t.Fatal(err)
			}
			var work tokenWorkEvidence
			if err = json.Unmarshal(observation.Evidence, &work); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(work.SubmissionContract, currentSubmissionContract(contract)) {
				t.Fatal("supervisor used its own output or imposed scope on Reviewer")
			}
		})
	}
}

func setSubmissionContractCrew(t *testing.T, a *AdmissionCommand, contract string) {
	t.Helper()
	var crew map[string]any
	if err := json.Unmarshal([]byte(a.Crew.content), &crew); err != nil {
		t.Fatal(err)
	}
	crew["Role"].(map[string]any)["Output"] = contract
	raw, _ := json.Marshal(crew)
	var err error
	a.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
}

func TestSubmissionContractFreshRecoveryHasNoProof(t *testing.T) {
	s, fix, old, _ := fixFixture(t, "original_implementer_resume")
	a := recoveryCommand(t, old, fix.Crew)
	setSubmissionContractCrew(t, &a, "implementation_result")
	m, err := s.AdmitFreshWork(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	c := LoopCommand{Lane: m.Admission.Lane, Run: m.ID}
	r, _, err := s.beginLoop(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := s.tokenObservation(t.Context(), c, &r, true)
	if err != nil {
		t.Fatal(err)
	}
	var work tokenWorkEvidence
	if err = json.Unmarshal(observation.Evidence, &work); err != nil {
		t.Fatal(err)
	}
	if m.Admission.Origin.WorkExecution.FreshRecovery == nil || work.SubmissionContract == nil || work.SubmissionRecovery != nil || work.ContextHead != "" {
		t.Fatal("fresh recovery still needs a submission proof or worker context")
	}
}

func TestSubmissionContractProofAbsenceAndInvalidProofDiffer(t *testing.T) {
	s, c, _, _ := tokenSubmissionRecoveryFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	q := *m.Admission.Origin.WorkExecution
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		absent := q
		absent.SubmissionRecovery = nil
		if proof, err := readTokenSubmissionRecovery(t.Context(), tx, &absent); err != nil || proof != nil {
			t.Fatal("proof absence was treated as damaged proof", err)
		}
		q.Task = "unrelated-task"
		if proof, err := readTokenSubmissionRecovery(t.Context(), tx, &q); !errors.Is(err, ErrConflict) || proof != nil {
			t.Fatal("cross-task proof became optional absence", err)
		}
		q.SubmissionRecovery = new(*q.SubmissionRecovery)
		q.SubmissionRecovery.SourceRun = "missing-source"
		if proof, err := readTokenSubmissionRecovery(t.Context(), tx, &q); err == nil || proof != nil {
			t.Fatal("missing historical owner was treated as no proof")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSubmissionContractSupervisorReplayPreservesRequestAndCrew(t *testing.T) {
	route := admittedRoute{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", RequiredCapabilities: []Capability{Text, NativeTools}}
	s, c, _ := submissionContinuationFixture(t, false, func(a *AdmissionCommand) { tokenPolicyFixture(t, a, &route) })
	observedAccount(t, s, "submission-supervisor")
	if _, err := s.PublishRotation(t.Context(), PolicyCaller{"admin", true}, RotationCommand{Command: "submission-supervisor", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	r, _, err := s.beginLoop(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := s.tokenObservation(t.Context(), c, &r, true)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	request := budgetplan.Request{Observation: observation, Allocation: budgetplan.Allocation{Policy: *m.Admission.Budget.Allocation}}
	request.ID = request.Identity()
	request, err = s.prepareTokenAssessment(t.Context(), c, request)
	if err != nil {
		t.Fatal(err)
	}
	id := "supervisor-" + request.ID
	selected, _, err := s.SelectCall(t.Context(), SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: id, Dispatch: id + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	input, err := s.prepareTokenRequest(t.Context(), c, request, selected, id)
	if err != nil || input.OutputContract != "token_assessment" || len(input.Tools) != 0 {
		t.Fatal("worker descriptor altered supervisor output or Tools", err)
	}
	var assessed budgetplan.Request
	if err = json.Unmarshal([]byte(input.Content[0].Text), &assessed); err != nil || !bytes.Equal(assessed.Observation.Evidence, observation.Evidence) {
		t.Fatal("supervisor request lost current worker submission evidence", err)
	}
	assertSubmissionSupervisorReplay(t, s, c, request, selected, input)
}

func assertSubmissionSupervisorReplay(t *testing.T, s *Store, c LoopCommand, request budgetplan.Request, selected SelectionReceipt, input InvocationRequest) {
	t.Helper()
	var beforeRequest, beforeCrew, beforeWire []byte
	if err := s.db.QueryRow(`SELECT a.request,a.crew,r.request FROM studio_token_assessments a JOIN studio_token_requests r ON r.invocation=a.invocation WHERE a.event=?`, request.ID).Scan(&beforeRequest, &beforeCrew, &beforeWire); err != nil {
		t.Fatal(err)
	}
	changed := request
	changed.Observation.Evidence = json.RawMessage(`{"changed_current_contract":true}`)
	replayed, err := s.prepareTokenAssessment(t.Context(), c, changed)
	if err != nil || !reflect.DeepEqual(replayed, request) {
		t.Fatal("saved assessment refreshed current contract during replay", err)
	}
	replayInput, err := s.prepareTokenRequest(t.Context(), c, changed, selected, input.ID)
	if err != nil || !reflect.DeepEqual(replayInput, input) {
		t.Fatal("saved supervisor request changed on replay", err)
	}
	var afterRequest, afterCrew, afterWire []byte
	if err = s.db.QueryRow(`SELECT a.request,a.crew,r.request FROM studio_token_assessments a JOIN studio_token_requests r ON r.invocation=a.invocation WHERE a.event=?`, request.ID).Scan(&afterRequest, &afterCrew, &afterWire); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeRequest, afterRequest) || !bytes.Equal(beforeCrew, afterCrew) || !bytes.Equal(beforeWire, afterWire) {
		t.Fatal("replay changed stored request bytes or Crew")
	}
}
