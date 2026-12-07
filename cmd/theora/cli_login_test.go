package main_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// D34, D35: `theora login` reads keys from its input. A new key adds an account after the others,
// the same key or the same service account replaces its credential in place, and a number freed
// by logout is never given out again. A run tries accounts in that order.
func TestCLILogin(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	id := c.add()
	const target = `[{"provider":"coral","model":"test-model","effort":"high","context_window":100000},{"provider":"vertex","model":"test-model","effort":"high","context_window":100000}]`
	writeFile(t, filepath.Join(c.home, "config", "theora.json"), fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, target))
	var mu sync.Mutex
	var posts []string
	c.client, _ = cliServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "oauth2.googleapis.com" && r.URL.Path == "/token":
			// The access token names the service account whose signed assertion asked for it.
			var claims struct{ Iss string }
			parts := strings.Split(r.FormValue("assertion"), ".")
			payload, err := base64.RawURLEncoding.DecodeString(parts[min(1, len(parts)-1)])
			if err != nil || json.Unmarshal(payload, &claims) != nil {
				t.Errorf("token assertion %q: %v", r.FormValue("assertion"), err)
			}
			fmt.Fprintf(w, `{"access_token":"token-%s","expires_in":3600}`, claims.Iss)
		case r.Method == "POST":
			mu.Lock()
			posts = append(posts, r.Host+" "+r.Header.Get("Authorization"))
			mu.Unlock()
			http.Error(w, "denied", http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	})
	login := func(provider, input string) {
		t.Helper()
		if out, err := cliStart(t, placeEnv(c.home, c.profile), input, "login", provider)(); err != nil {
			t.Fatalf("login %s: %s %v", provider, out, err)
		}
	}
	for _, key := range []string{"first", "second", "first"} {
		login("coral", key+"\n")
	}
	key := cliRSAKey(t)
	login("vertex", cliServiceAccount(t, key, "test@example.invalid", "1"))
	login("vertex", cliServiceAccount(t, key, "other@example.invalid", "2"))
	if runtime.GOOS == "windows" {
		// Login makes the secrets folder private: it inherits nothing from the open profile above it.
		secrets := filepath.Join(c.profile, ".theora", "secrets")
		if out, err := exec.CommandContext(t.Context(), "icacls", secrets).CombinedOutput(); err != nil || strings.Contains(string(out), "(I)") {
			t.Fatalf("secrets folder ACL: %s %v", out, err)
		}
	}
	api := startHomeConsole(t, c.home, c.profile)
	accounts := func(want ...string) {
		t.Helper()
		var rows []struct{ Provider, Account, Email string }
		api.getJSON("/api/accounts", &rows)
		var got []string
		for _, r := range rows {
			got = append(got, strings.TrimSuffix(r.Account+" "+r.Email, " "))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("accounts %v, want %v", got, want)
		}
	}
	accounts("coral", "coral-2", "vertex test@example.invalid", "vertex-2 other@example.invalid")
	run := func(want ...string) {
		t.Helper()
		posts = nil
		c.fails("blocked", "run", id)
		if got := slices.Compact(posts); !reflect.DeepEqual(got, want) {
			t.Fatalf("requests %q, want %q", got, want)
		}
	}
	const vertex = "aiplatform.googleapis.com Bearer token-"
	run("inference.coralbricks.ai Bearer first", "inference.coralbricks.ai Bearer second", vertex+"test@example.invalid", vertex+"other@example.invalid")
	// The same service account key (client_email and private_key_id) replaces the rejected
	// credential in place, so only that account is tried again.
	login("vertex", cliServiceAccount(t, cliRSAKey(t), "test@example.invalid", "1"))
	accounts("coral", "coral-2", "vertex test@example.invalid", "vertex-2 other@example.invalid")
	run(vertex + "test@example.invalid")

	if out := c.command("logout", "coral-2"); !strings.Contains(out, "coral-2 로그아웃함") {
		t.Fatal(out)
	}
	login("coral", "third\n")
	accounts("coral", "coral-3", "vertex test@example.invalid", "vertex-2 other@example.invalid")
}

func cliRSAKey(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))
}

func cliServiceAccount(t *testing.T, key, email, keyID string) string {
	t.Helper()
	data, err := json.Marshal(map[string]string{"type": "service_account", "project_id": "test-project", "private_key_id": keyID, "client_email": email, "private_key": key})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
