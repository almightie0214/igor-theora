package studio

import (
	"reflect"
	"testing"
)

func scopeReplayResponse(t *testing.T, s *Store, m RunManifest, dispatch string) {
	t.Helper()
	raw := []byte(`{"retained":"original response"}`)
	if _, err := s.db.Exec(`INSERT INTO studio_http_intents(dispatch,owner,selection,evidence) VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?)`, dispatch, m.ID, "scope-selection", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO studio_http_responses(call_id,dispatch,record_id,sequence,kind,evidence,digest) VALUES((SELECT selection FROM studio_http_intents WHERE dispatch=?1),?1,'response',0,'response',?,?)`, dispatch, raw, responseDigest(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestSubmissionScopeCompletedCheckpointPersistsCurrentCorrection(t *testing.T) {
	for _, shape := range []string{"missing-current-fields", "omitted-new-source"} {
		t.Run(shape, func(t *testing.T) {
			output := &LoopOutput{Contract: "implementation_result", Summary: "retained original work", SubmittedPaths: []string{}}
			s, _, m, _, _ := submissionResultSourceWithOutput(t, func(_ *Store, m RunManifest) {
				candidateWrite(t, m.Admission.Execution.Workspace, "required.go", "package required\n")
			}, output)
			const dispatch = "retained-checkpoint-response"
			scopeReplayResponse(t, s, m, dispatch)
			command := LoopCommand{Lane: m.Admission.Lane, Run: m.ID}
			request := InvocationRequest{ID: "retained-invocation", OutputContract: output.Contract}
			var first InvocationTurn
			var complete bool
			var err error
			if shape == "missing-current-fields" {
				output.SubmittedPaths = nil
				inspection := nativeTurnInspection{Submission: validateLoopOutput(output, output.Contract)}
				first, complete, err = s.completedCheckpointCorrection(t.Context(), command, dispatch, request, inspection, InvocationTurn{})
			} else {
				first, complete, err = s.completedCheckpointOutput(t.Context(), command, dispatch, request, output, InvocationTurn{})
			}
			if err != nil || !complete || first.Output != nil || len(first.Content) != 1 {
				t.Fatal("completed output bypassed current scope correction", first, complete, err)
			}
			reopened, err := OpenStore(t.Context(), s.db)
			if err != nil {
				t.Fatal(err)
			}
			second, complete, err := reopened.completedCheckpointOutput(t.Context(), command, dispatch, request, output, InvocationTurn{})
			if err != nil || !complete || !reflect.DeepEqual(first, second) {
				t.Fatal("reopen did not replay exact durable correction", first, second, err)
			}
			var count int
			if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE kind='submission_processing'`).Scan(&count); err != nil || count != 1 {
				t.Fatal("correction duplicated", count, err)
			}
		})
	}
}
