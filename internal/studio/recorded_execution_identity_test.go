package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordedExecutionEvidencePreservesCanonicalBytes(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		target    any
	}{
		{"worktree", `{"Project":"p","Goal":"g","Task":"t","WorkUnit":"w","RunID":"e","Epoch":7,"ClaimToken":"old-token"}`, new(WorktreeOrigin)},
		{"call-owner", `{"AgentRun":"old-studio-id","Execution":"e","Epoch":7,"ClaimToken":"old-token"}`, new(StudioCallBinding)},
		{"explicit-zero", `{"AgentRun":"old-studio-id","Execution":"e","Epoch":0,"ClaimToken":""}`, new(StudioCallBinding)},
		{"provenance", `{"Project":"p","Goal":"g","Task":"t","WorkUnit":"w","RunID":"e","WorktreeOwner":"owner","Epoch":7,"SourceAgentRun":"old-studio-id","FinalizationWorkUnit":"f","FinalizationRunID":"ef","FinalizationEpoch":8}`, new(ImplementationProvenance)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := json.Unmarshal([]byte(tc.raw), tc.target); err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(tc.target)
			if err != nil || !bytes.Equal(got, []byte(tc.raw)) {
				t.Fatalf("historical bytes changed: %s, %v", got, err)
			}
		})
	}
}

func TestHistoricalAdmissionStoreQueryKeepsBytesAndRejectsReplay(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "recorded-admission.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	q := *a.Origin.WorkExecution
	q.RunID = "historical-execution"
	a.Origin.WorkExecution = &q
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"RunID":"historical-execution"`), []byte(`"RunID":"historical-execution","Epoch":4,"ClaimToken":"recorded-only"`), 1)
	if _, err := s.db.Exec(`INSERT INTO studio_runs VALUES(?,?,?,?,?)`, "historical-studio", "p", q.RunID, c.Lane.ID, raw); err != nil {
		t.Fatal(err)
	}
	stored, err := s.WorkExecutionManifest(t.Context(), "p", q.RunID)
	if err != nil || stored.ID != "historical-studio" || stored.Digest != sha256.Sum256(raw) {
		t.Fatal("historical query failed", err)
	}
	c.Origin = stored.Admission.Origin
	if _, err := s.Admit(t.Context(), c); err == nil {
		t.Fatal("historical claim JSON admitted again")
	}
	var after []byte
	if err := s.db.QueryRow(`SELECT admission FROM studio_runs WHERE run_id='historical-studio'`).Scan(&after); err != nil || !bytes.Equal(raw, after) {
		t.Fatal("history query or replay changed original bytes", err)
	}
}

func TestCurrentExecutionEvidenceHasNoRetiredAuthority(t *testing.T) {
	for _, v := range []any{CallBinding{Project: "p", RunID: "e"}, StudioCallBinding{AgentRun: "e", Execution: "e"}, WorktreeOrigin{Project: "p", RunID: "e"}, ImplementationProvenance{RunID: "e"}, ImplementationSubmission{WorkExecution: "e"}} {
		raw, err := json.Marshal(v)
		if err != nil || strings.Contains(string(raw), "Epoch") || strings.Contains(string(raw), "ClaimToken") {
			t.Fatalf("current evidence contains retired authority: %s %v", raw, err)
		}
	}
}

func TestRecordedCallAndSubmissionPreserveReceiptDigest(t *testing.T) {
	for _, tc := range []struct {
		name      string
		value     any
		oldFields map[string]string
	}{
		{"call", &CallBinding{Project: "p", RunID: "e", AgentRun: "old-studio"}, map[string]string{`"RunID":"e"`: `"RunID":"e","ClaimToken":"old-claim","Epoch":9`}},
		{"submission", &ImplementationSubmission{Project: "p", WorkExecution: "e", WorkspaceExecution: "w"}, map[string]string{`"WorkExecution":"e"`: `"WorkExecution":"e","Epoch":9`, `"WorkspaceExecution":"w"`: `"WorkspaceExecution":"w","WorkspaceEpoch":8`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			for key, replacement := range tc.oldFields {
				raw = bytes.Replace(raw, []byte(key), []byte(replacement), 1)
			}
			before := sha256.Sum256(raw)
			if err := json.Unmarshal(raw, tc.value); err != nil {
				t.Fatal(err)
			}
			after, err := json.Marshal(tc.value)
			if err != nil || !bytes.Equal(raw, after) || sha256.Sum256(after) != before {
				t.Fatalf("receipt changed: %s %v", after, err)
			}
		})
	}
}

func TestHistoricalAdmissionIsReadableButCannotExecute(t *testing.T) {
	raw := []byte(`{"Origin":{"Kind":"work_execution","WorkExecution":{"Project":"p","RunID":"same-project-local-id","Epoch":7,"ClaimToken":"old-token"}}}`)
	var m RunManifest
	if err := decodeManifest("old-global-studio-id", raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != "old-global-studio-id" || m.Digest != sha256.Sum256(raw) || m.Admission.Origin.WorkExecution.RunID != "same-project-local-id" {
		t.Fatal("historical identity or digest changed")
	}
	q := m.Admission.Origin.WorkExecution
	if validCapturedWorkExecutionAuthority(q) {
		t.Fatal("historical admission regained authority")
	}
	if err := new(AgentExecutor).bindExecutionClaim(t.Context(), new(LoopCommand), m); err == nil {
		t.Fatal("historical execution restarted")
	}
	unknown := bytes.Replace(raw, []byte(`"Epoch":7`), []byte(`"UnknownAuthority":7`), 1)
	if err := decodeManifest("old-global-studio-id", unknown, new(RunManifest)); err == nil {
		t.Fatal("unknown admission field was accepted")
	}
}
