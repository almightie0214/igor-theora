package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestDispatchStoredResponseLogSurvivesReopen(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(codecStream()))
	}))
	defer server.Close()
	e := NewCodexExecutor(s)
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	before := storedDispatchBytes(t, s, out.Dispatch, true)
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	log, err := s.QueryRunLog(t.Context(), c.Lane, c.Run, out.Dispatch)
	if err != nil || !reflect.DeepEqual(log.Events, out.Invocation.Events) || log.Result == nil || !reflect.DeepEqual(*log.Result, out.Invocation.Result) || log.OutputContract != c.Request.OutputContract {
		t.Fatal("stored response lost its public detail", log, err)
	}
	if calls != 1 || !bytes.Equal(before, storedDispatchBytes(t, s, out.Dispatch, true)) {
		t.Fatal("history read rewrote evidence or resent the call")
	}
}

func TestDispatchStoredIntentConfirmationPreservesBytesAndUnknownUsage(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	wire, err := EncodeCodexInvocation(c.Request, c.Mappings, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := s.beginOAuthDispatch(t.Context(), c, wire)
	if err != nil {
		t.Fatal(err)
	}
	before := storedDispatchBytes(t, s, out.Dispatch, false)
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	e := NewCodexExecutor(s)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	e.transport.endpoint = server.URL
	confirmation := CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: out.Dispatch, RecordID: "provider-confirmed", RequestDigest: out.RequestDigest, EvidenceReference: "provider-receipt", Source: "provider_receipt", ObservedAt: time.Now(), ReceiptDigest: sha256.Sum256([]byte("receipt")), Effect: "ended"}
	for range 2 {
		if err = e.ConfirmCall(t.Context(), confirmation); err != nil {
			t.Fatal("original pending effect cannot be confirmed", err)
		}
	}
	operation := requireCallOperationEvidence(t, s, c.Lane, c.Run, out.Dispatch)
	if operation.Outcome != "terminated" || operation.Response || operation.Usage == nil || operation.Usage.Input.Value != nil || operation.Usage.Output.Value != nil {
		t.Fatal("confirmation invented response or known usage", operation)
	}
	var records int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='confirmation'`, out.Dispatch).Scan(&records); err != nil || records != 1 || calls != 0 {
		t.Fatal("confirmation duplicated effect", records, calls, err)
	}
	assertOAuthBudgetReceipt(t, s, c, true, false)
	if !bytes.Equal(before, storedDispatchBytes(t, s, out.Dispatch, false)) {
		t.Fatal("confirmation rewrote the original intent")
	}
}

func storedDispatchBytes(t *testing.T, s *Store, dispatch string, response bool) []byte {
	t.Helper()
	query := `SELECT evidence FROM studio_http_intents WHERE dispatch=?`
	if response {
		query = `SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='response'`
	}
	var raw []byte
	if err := s.db.QueryRow(query, dispatch).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var layout map[string]json.RawMessage
	if err := json.Unmarshal(raw, &layout); err != nil || layout["OAuth"] == nil || layout["Invocation"] != nil {
		t.Fatal("durable evidence payload location changed", err)
	}
	return raw
}
