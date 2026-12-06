package provider_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func serviceAccount(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]string{"type": "service_account", "project_id": "test-project", "client_email": "test@example.invalid", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAPIProviders(t *testing.T) {
	for _, tc := range []struct{ id, host, stream string }{
		{"codex", "chatgpt.com", completed}, {"claude", "api.anthropic.com", claudeCompleted}, {"xai", "api.x.ai", completed},
		{"coral", "inference.coralbricks.ai", completed}, {"tokenharbor", "tokenharbor.ai", completed},
		{"hive", "api-cdn.thehive.ai", "data: {\"choices\":[{\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"},
		{"vertex", "aiplatform.googleapis.com", "data: {\"candidates\":[{\"finishReason\":\"STOP\"}]}\n\n"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			home := testdir.Home(t)
			list := fmt.Sprintf(`[{"provider":%q,"model":"test-model","effort":"high"}]`, tc.id)
			put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, list))
			switch tc.id {
			case "codex", "xai", "claude":
				put(t, profileHome(), "secrets/"+tc.id+"-auth.json", fmt.Sprintf(`{"provider":%q,"access_token":"access","refresh_token":"refresh","account_id":"sample","user_agent":"fixture","expires_at":%q}`, tc.id, time.Now().Add(time.Hour).Format(time.RFC3339)))
			default:
				input := "test-key"
				if tc.id == "vertex" {
					input = serviceAccount(t)
				}
				if err := provider.Login(t.Context(), filepath.Join(profileHome(), "secrets"), tc.id, strings.NewReader(input), io.Discard); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			send := transport(func(r *http.Request) *http.Response {
				if tc.id == "vertex" && r.URL.Host == "oauth2.googleapis.com" {
					return reply(200, `{"access_token":"test-token","expires_in":3600}`)
				}
				calls++
				if r.URL.Host != tc.host || r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
					t.Fatalf("unexpected %s %s", r.Method, r.URL)
				}
				if tc.id == "vertex" && !strings.Contains(r.URL.Path, "projects/test-project/locations/global/publishers/google/models/test-model:streamGenerateContent") {
					t.Fatal(r.URL)
				}
				return reply(200, tc.stream)
			})
			roles, err := provider.Load(home, io.Discard, &http.Client{Transport: send}, openStore(t, home))
			if err != nil {
				t.Fatal(err)
			}
			res, err := roles.Implementer.Complete(t.Context(), codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "test"}}})
			if err != nil || calls != 1 || res.Status != "completed" || res.Provider != tc.id {
				t.Fatalf("calls=%d result=%+v err=%v", calls, res, err)
			}
		})
	}
}

func TestLoginAddsDistinctAccounts(t *testing.T) {
	home := testdir.Home(t)
	dir := filepath.Join(profileHome(), "secrets")
	for _, key := range []string{"first", "second", "first"} {
		if err := provider.Login(t.Context(), dir, "coral", strings.NewReader(key+"\n"), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	const target = `[{"provider":"coral","model":"test-model","effort":"high"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, target))
	var calls []string
	role := loadImplementer(t, home, openStore(t, home), func(r *http.Request) *http.Response {
		calls = append(calls, r.Header.Get("Authorization"))
		return reply(http.StatusUnauthorized, "denied")
	})
	_, err := role.Complete(t.Context(), codex.Request{})
	if err == nil || !slices.Equal(calls, []string{"Bearer first", "Bearer second"}) {
		t.Fatalf("account attempts %v, err %v", calls, err)
	}
}

func TestReloginReplacesAccount(t *testing.T) {
	home := testdir.Home(t)
	dir := filepath.Join(profileHome(), "secrets")
	login := func(account string) {
		t.Helper()
		if err := provider.Login(t.Context(), dir, "vertex", strings.NewReader(account), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	login(serviceAccount(t))
	login(strings.Replace(serviceAccount(t), "test@", "other@", 1))
	const target = `[{"provider":"vertex","model":"test-model","effort":"high"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, target))
	db := openStore(t, home)
	status := http.StatusUnauthorized
	send := transport(func(r *http.Request) *http.Response {
		if r.URL.Host == "oauth2.googleapis.com" {
			return reply(200, `{"access_token":"test-token","expires_in":3600}`)
		}
		return reply(status, "data: {\"candidates\":[{\"finishReason\":\"STOP\"}]}\n\n")
	})
	if _, err := loadImplementer(t, home, db, send).Complete(t.Context(), codex.Request{}); err == nil {
		t.Fatal("rejected accounts completed")
	}
	if _, s, _ := db.Load("vertex", "vertex"); s.RejectedRevision == "" {
		t.Fatalf("missing rejection: %+v", s)
	}

	login(serviceAccount(t)) // same client email: replaces vertex-auth.json in place
	names, err := filepath.Glob(filepath.Join(dir, "vertex-auth*.json"))
	if err != nil || len(names) != 2 {
		t.Fatalf("account files %v, err %v", names, err)
	}
	order, err := os.ReadFile(filepath.Join(dir, "accounts.json"))
	if err != nil || strings.TrimSpace(string(order)) != `{"vertex":["vertex","vertex-2"]}` {
		t.Fatalf("order %s, err %v", order, err)
	}
	status = http.StatusOK
	res, err := loadImplementer(t, home, db, send).Complete(t.Context(), codex.Request{})
	if err != nil || res.Account != "vertex" {
		t.Fatalf("account %q, err %v", res.Account, err)
	}
}
