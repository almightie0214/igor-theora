package studio

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestCodexRefreshWireRotation(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"rotated", "missing", "null", "empty", "lost"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var form map[string]string
				if json.NewDecoder(r.Body).Decode(&form) != nil || r.Header.Get("Content-Type") != "application/json" || form["grant_type"] != "refresh_token" || form["refresh_token"] != "old" || form["client_id"] != CodexProfile().ClientID {
					t.Error("wrong refresh JSON")
				}
				if mode == "lost" {
					w.WriteHeader(503)
					return
				}
				wire := map[string]any{"access_token": "new-access", "token_type": "Bearer", "id_token": signedCodexFixture(t, key, codexClaims("subject"))}
				switch mode {
				case "rotated":
					wire["refresh_token"] = "new-refresh"
				case "null":
					wire["refresh_token"] = nil
				case "empty":
					wire["refresh_token"] = ""
				}
				_ = json.NewEncoder(w).Encode(wire)
			}))
			defer server.Close()
			e := codexExchange{endpoint: server.URL, keys: map[string]*rsa.PublicKey{"fixture": &key.PublicKey}}
			g, err := e.refresh(context.Background(), []byte(`{"access_token":"old-access","refresh_token":"old"}`))
			if (err == nil) != (mode == "rotated" || mode == "missing" || mode == "null") {
				t.Fatalf("rotation policy: %v", err)
			}
			if g.payload != nil {
				var payload codexGrantPayload
				if json.Unmarshal(g.payload.value, &payload) != nil {
					t.Fatal("payload")
				}
				if mode != "rotated" && payload.Refresh != "old" {
					t.Fatal("omitted refresh not retained")
				}
				clear(g.payload.value)
			}
			if calls.Load() != 1 {
				t.Fatal("hidden retry")
			}
		})
	}
}
