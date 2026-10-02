package studio

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSubmissionContractSessionHistoryKeepsOnlyCurrentProjection(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "submission-session.sqlite"))
	c := manifestFixture(t, s)
	setSubmissionContractCrew(t, &c, "implementation_result")
	current, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	request, mappings, private := exactPrivateFixture()
	request.ID, request.Session, request.OutputContract = "historical-submission", current.Admission.Session, "implementation_result"
	evidence := "retained delivered evidence"
	request.Retrieval = []InvocationRetrievalBinding{{ContentID: "delivered-retrieval", Source: "source-" + strings.Repeat("a", 32), Observation: "retained", Revision: [32]byte{1}, ProjectionDigest: sha256.Sum256([]byte(evidence)), DeliveredDigest: sha256.Sum256([]byte(evidence)), End: len(evidence)}}
	retrieved, err := encodeInvocationRetrieval(request.Retrieval[0], evidence)
	if err != nil {
		t.Fatal(err)
	}
	request.Content = append(request.Content, InvocationContent{ID: "protected-context-task", Kind: "text", Role: "user", Text: "retained task"}, InvocationContent{ID: "delivered-retrieval", Kind: InvocationContentRetrieval, Role: "user", Text: retrieved})
	retained := append([]InvocationContent(nil), request.Content...)
	if err = appendSubmissionContractContext(&request, current); err != nil {
		t.Fatal(err)
	}
	request.Content[len(request.Content)-1].Text = `{"SubmissionContract":{"Procedure":"obsolete compiled rule"}}`
	request.Content = append(request.Content, InvocationContent{ID: "protected-context-submission-contract-earlier-run", Kind: "text", Role: "user", Text: "even older owner projection"})
	view := saveSubmissionSessionView(t, s, current, request, mappings, private)
	for attempt := 1; attempt <= 3; attempt++ {
		before := submissionSessionStoredView(t, s, view)
		next := sessionAttempt(t, s, current, fmt.Sprintf("submission-session-%d", attempt), current.Admission.Origin.WorkExecution.SessionPurpose)
		if next.Admission.Session != current.Admission.Session || next.Admission.SessionSource == nil {
			t.Fatal("regression did not continue an authenticated Session")
		}
		history, gotMappings, err := s.workContinuationHistory(t.Context(), next)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(history.Content, retained) || !reflect.DeepEqual(history.Retrieval, request.Retrieval) || !reflect.DeepEqual(gotMappings, mappings) {
			t.Fatal("inherited history retained an obsolete descriptor or lost task/private/retrieval evidence")
		}
		request = cloneInvocationRequest(*view.Invocation)
		request.ID, request.Content, request.Retrieval = fmt.Sprintf("%s-inv-1", next.ID), history.Content, history.Retrieval
		if err = appendSubmissionContractContext(&request, next); err != nil {
			t.Fatal(err)
		}
		assertSingleCurrentSubmissionContract(t, request, next)
		viewNext := saveSubmissionSessionView(t, s, next, request, gotMappings, private)
		if after := submissionSessionStoredView(t, s, view); !bytes.Equal(before, after) {
			t.Fatal("new Session attempt rewrote the prior prepared request")
		}
		current, view = next, viewNext
	}
}

func saveSubmissionSessionView(t *testing.T, s *Store, m RunManifest, request InvocationRequest, mappings []NativeCallMapping, private []CodexPrivateMaterial) ContextView {
	t.Helper()
	wire, err := EncodeCodexInvocation(request, mappings, private)
	if err != nil {
		t.Fatal("encode stored Session request", err)
	}
	view := ContextView{Run: m.ID, ManifestDigest: m.Digest, Checkpoint: "preserved work", RemainingWork: "submit", State: "ready", Resumable: true, Invocation: &request, Mappings: mappings, CommonDigest: &wire.CommonDigest, EnvelopeDigest: wire.WireDigest}
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		if err := saveContextView(t.Context(), tx, &view); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO studio_context_heads VALUES(?,?)`, m.ID, view.ID)
		return err
	})
	if err != nil {
		t.Fatal("publish stored Session view", err)
	}
	return view
}

func submissionSessionStoredView(t *testing.T, s *Store, view ContextView) []byte {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT evidence FROM studio_context_views WHERE run_id=? AND view_id=?`, view.Run, view.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertSingleCurrentSubmissionContract(t *testing.T, request InvocationRequest, m RunManifest) {
	t.Helper()
	count := 0
	for _, item := range request.Content {
		if !strings.HasPrefix(item.ID, "protected-context-submission-contract-") {
			continue
		}
		count++
		var value struct{ SubmissionContract *submissionContract }
		if err := json.Unmarshal([]byte(item.Text), &value); err != nil || item.ID != "protected-context-submission-contract-"+string(m.ID) || !reflect.DeepEqual(value.SubmissionContract, currentSubmissionContract(request.OutputContract)) {
			t.Fatal("new request retained obsolete submission rules", err)
		}
	}
	if count != 1 {
		t.Fatalf("new request has %d submission descriptors, want one", count)
	}
}

func TestSubmissionContractRejectsScopeOnStopAndReviewer(t *testing.T) {
	for _, role := range []string{"implementation_result", "revised_artifact", "findings_and_verdict"} {
		for _, field := range []string{"submitted_paths", "excluded_inventory"} {
			t.Run(role+"/"+field, func(t *testing.T) {
				fields := map[string]any{"contract": role, "summary": "role output"}
				if role == "findings_and_verdict" {
					fields["verdict"], fields["findings"] = "pass", []any{}
				} else {
					fields["stop"] = workStopFixture()
				}
				raw, _ := json.Marshal(fields)
				valid, err := decodeRoleSubmission(raw, role)
				if err != nil || validateLoopOutput(valid, role) != nil {
					t.Fatal("scope-free control output is not valid", err)
				}
				fields[field] = []string{}
				if field == "excluded_inventory" {
					fields[field] = map[string]any{"count": 0, "digest": strings.Repeat("0", 64)}
				}
				raw, _ = json.Marshal(fields)
				output, err := decodeRoleSubmission(raw, role)
				if err == nil {
					err = validateLoopOutput(output, role)
				}
				failure := submissionValidation(err)
				if err == nil || len(failure.Issues) != 1 || failure.Issues[0].Expected != "implementation scope only on successful implementation output" {
					t.Fatal("scope was not rejected by the stopped-output/Role boundary", err)
				}
			})
		}
	}
}

func TestSubmissionContractRefreshRejectsForgedAncestorProjection(t *testing.T) {
	previous := InvocationRequest{ID: "prepared", Content: []InvocationContent{{ID: "protected-context-submission-contract-ancestor", Kind: "text", Role: "user", Text: "owner-produced old projection"}}}
	request := cloneInvocationRequest(previous)
	request.ID, request.OutputContract = "new-call", "implementation_result"
	request.Content[0].Text = "caller supplied ancestor projection"
	before := cloneInvocationRequest(request)
	if err := refreshSubmissionContractContext(&request, RunManifest{ID: "current-run"}, previous); err != ErrConflict || !reflect.DeepEqual(request, before) {
		t.Fatal("unauthenticated ancestor collision was silently removed", err)
	}
}
