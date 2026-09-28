package studio

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestConfirmationAdvancesStudioOperationEvidence(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer server.Close()
	e := NewCodexExecutor(s)
	e.transport.endpoint = server.URL
	original, _ := e.Dispatch(context.Background(), c)
	before, err := s.CallOperationEvidence(context.Background(), c.Lane, c.Run, original.Dispatch)
	if err != nil || before.Outcome != "effect_unknown" {
		t.Fatal(before, err)
	}
	confirmation := CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: original.Dispatch, RecordID: "termination", RequestDigest: original.RequestDigest, EvidenceReference: "verified-receipt", Source: "provider_receipt", ObservedAt: time.Now(), ReceiptDigest: sha256.Sum256([]byte("verified")), Effect: "ended"}
	if err := e.ConfirmCall(context.Background(), confirmation); err != nil {
		t.Fatal(err)
	}
	after, err := s.CallOperationEvidence(context.Background(), c.Lane, c.Run, original.Dispatch)
	if err != nil || after.Outcome != "terminated" || after.Digest == before.Digest {
		t.Fatal(after, err)
	}
}
