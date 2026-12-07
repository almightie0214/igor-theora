package main_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func verifyPush(t *testing.T, r *http.Request, public, origin string) {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil || len(body) != 0 || r.Method != "POST" || r.URL.Path != "/signal" || r.ContentLength != 0 || r.Header.Get("Content-Length") != "0" {
		t.Errorf("push %s %s, length %d, body %q: %v", r.Method, r.URL.Path, r.ContentLength, body, err)
	}
	if r.Header.Get("TTL") != "86400" || r.Header.Get("Urgency") != "high" {
		t.Error("push TTL or urgency")
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "vapid t=")
	jwt, k, _ := strings.Cut(token, ", k=")
	parts := strings.Split(jwt, ".")
	if !ok || k != public || len(parts) != 3 {
		t.Error("invalid VAPID authorization")
		return
	}
	verifyClaims(t, parts, "https://"+r.Host, origin)
	verifySignature(t, parts, public)
}

func verifyClaims(t *testing.T, parts []string, audience, origin string) {
	t.Helper()
	raw := base64.RawURLEncoding
	h, hErr := raw.DecodeString(parts[0])
	var header struct{ Typ, Alg string }
	if hErr != nil || json.Unmarshal(h, &header) != nil || header.Typ != "JWT" || header.Alg != "ES256" {
		t.Error("invalid JWT header")
	}
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	b, err := raw.DecodeString(parts[1])
	if err != nil || json.Unmarshal(b, &claims) != nil || claims.Aud != audience || claims.Sub != origin || time.Until(time.Unix(claims.Exp, 0)) <= 0 || time.Until(time.Unix(claims.Exp, 0)) > 24*time.Hour {
		t.Errorf("claims %s: %v", b, err)
	}
}

func verifySignature(t *testing.T, parts []string, public string) {
	t.Helper()
	raw := base64.RawURLEncoding
	p, err := raw.DecodeString(public)
	if err != nil {
		t.Error(err)
		return
	}
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), p)
	if err != nil {
		t.Error(err)
		return
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	sig, err := raw.DecodeString(parts[2])
	if err != nil || len(sig) != 64 || !ecdsa.Verify(key, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("invalid JWT signature")
	}
}

func TestConsolePush(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	const origin = "https://node.ts.net"
	var public atomic.Value
	var status atomic.Int32
	received := make(chan struct{}, 8)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, _ := public.Load().(string)
		verifyPush(t, r, key, origin)
		w.WriteHeader(int(status.Load()))
		received <- struct{}{}
	}))
	defer srv.Close()
	status.Store(201)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id, err := db.AddTask("repo", "base", nil)
	if err != nil {
		t.Fatal(err)
	}
	decide := func(kind string) {
		t.Helper()
		if err := db.Decision(id, store.Decision{Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	decide("stop")
	c := startHomeConsole(t, home, profile, "THEORA_TEST_PUSH_CERT="+base64.StdEncoding.EncodeToString(srv.Certificate().Raw))
	path := filepath.Join(profile, ".theora", "secrets", "console-vapid.json")
	var key struct {
		Public string `json:"public_key"`
	}
	if err := json.Unmarshal([]byte(c.check("GET", "/api/push/key", "", "", nil, 200)), &key); err != nil {
		t.Fatal(err)
	}
	public.Store(key.Public)
	file, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(file), key.Public) || key.Public == "" {
		t.Fatalf("VAPID file: %v", err)
	}
	body := `{"endpoint":"` + srv.URL + `/signal","expirationTime":null,"keys":{"auth":"unused","p256dh":"unused"}}`
	headers := map[string]string{"Origin": origin}
	c.check("POST", "/api/push/subscribe", `{"endpoint":"http://localhost"}`, "node.ts.net", headers, 400)
	c.check("POST", "/api/push/subscribe", body, "", map[string]string{"Origin": c.url}, 200)
	c.check("POST", "/api/push/subscribe", body, "node.ts.net", headers, 200)
	decide("intervention")
	select {
	case <-received:
		t.Fatal("old stop or intervention triggered push")
	case <-time.After(300 * time.Millisecond):
	}
	expect := func() {
		t.Helper()
		select {
		case <-received:
		case <-time.After(5 * time.Second):
			t.Fatal("missing push")
		}
	}
	c.checkPermissionPush(expect, received)
	decide("stop")
	expect()
	status.Store(503)
	decide("landing")
	expect()
	eventually(t, func() bool {
		var h struct {
			Failure struct {
				Host, At string
				Status   int
			} `json:"last_push_failure"`
		}
		data := c.check("GET", "/api/health", "", "", nil, 200)
		return json.Unmarshal([]byte(data), &h) == nil && h.Failure.Status == 503 && h.Failure.Host == strings.TrimPrefix(srv.URL, "https://") && h.Failure.At != ""
	})
	status.Store(410)
	decide("stop")
	expect()
	eventually(t, func() bool {
		subs, err := db.PushSubscriptions()
		if err != nil {
			t.Fatal(err)
		}
		return len(subs) == 0
	})
	select {
	case <-received:
		t.Fatal("duplicate push")
	default:
	}
	c.check("POST", "/api/push/subscribe", body, "node.ts.net", headers, 200)
	c.check("POST", "/api/push/unsubscribe", body, "node.ts.net", headers, 200)
	if subs, err := db.PushSubscriptions(); err != nil || len(subs) != 0 {
		t.Fatal(subs, err)
	}
}

func (c *consoleTest) checkPermissionPush(expect func(), received <-chan struct{}) {
	t := c.t
	t.Helper()
	conv, err := c.db.CreateConversation(c.home, "", c.home, "default", config.Target{}, store.HumanWord{Body: "대화"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.db.ConversationEvent(conv.ID, "ask", "permission", "허락 기다림", map[string]string{"id": "ask1"}); err != nil {
		t.Fatal(err)
	}
	expect()
	if err := c.db.ConversationEvent(conv.ID, "answer", "permission", "권한 답", map[string]string{"id": "ask1"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-received:
		t.Fatal("같은 묻기에 두 번째 신호")
	case <-time.After(300 * time.Millisecond):
	}
}

func eventually(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("console result timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestInvalidVAPIDPreserved(t *testing.T) {
	t.Parallel()
	c := startConsole(t)
	dir := filepath.Join(c.profile, ".theora", "secrets")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "console-vapid.json")
	const invalid = `{"public_key":"broken","private_key":"AA"}`
	if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	c.check("GET", "/api/push/key", "", "", nil, 500)
	got, err := os.ReadFile(path)
	if err != nil || string(got) != invalid {
		t.Fatal("invalid VAPID was replaced", err)
	}
}
