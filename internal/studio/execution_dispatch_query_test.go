package studio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecutionDispatchDiagnosticsExactIdentityAndPrivacy(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "diagnostics.sqlite"))
	defer db.Close()
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	evidence := DispatchEvidence{Dispatch: "auth-response", Status: 401, OAuth: &OAuthDispatchEvidence{HTTPError: &CodexHTTPError{Type: "authentication_error", Code: "invalid_api_key"}}}
	raw, _ := json.Marshal(evidence)
	seedCallParent(t, db, m.ID, "private-selection", evidence.Dispatch)
	if _, err = db.Exec(`INSERT INTO studio_http_intents VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?)`, evidence.Dispatch, m.ID, "private-selection", []byte("private-request")); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO studio_http_responses(call_id,dispatch,record_id,sequence,kind,evidence,digest) VALUES((SELECT selection FROM studio_http_intents WHERE dispatch=?1),?1,'response',0,'response',?,zeroblob(32))`, evidence.Dispatch, raw); err != nil {
		t.Fatal(err)
	}
	page, err := s.QueryExecution(ctx, "p", 0, 100)
	if err != nil || len(page.Runs) != 1 || len(page.Runs[0].Diagnostics) != 1 {
		t.Fatal(page, err)
	}
	d := page.Runs[0].Diagnostics[0]
	if d.Dispatch != evidence.Dispatch || d.Status != 401 || d.ErrorType != "authentication_error" || d.ErrorCode != "invalid_api_key" {
		t.Fatal(d)
	}
	assertDispatchProjectionPrivacy(t, page)
	other, err := s.QueryExecution(ctx, "foreign", 0, 100)
	if err != nil || len(other.Runs) != 0 {
		t.Fatal(other, err)
	}
	next, err := s.QueryExecution(ctx, "p", page.Next, 100)
	if err != nil || next.Revision != page.Revision {
		t.Fatal("unstable observation", next, err)
	}
}

func assertDispatchProjectionPrivacy(t *testing.T, page ExecutionQuery) {
	t.Helper()
	raw, _ := json.Marshal(page)
	for _, secret := range []string{"private-selection", "private-request", "ClaimToken", "Grant"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private dispatch leaked")
		}
	}
}
