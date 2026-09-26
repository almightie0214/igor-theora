//go:build theora_fixture && windows

package bridge

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/studio"
)

type productionWireFixture struct {
	workspaces      map[string]string
	t               *testing.T
	key             *rsa.PrivateKey
	mu              sync.Mutex
	paths           []string
	sends           map[string]int
	bodies          [][]byte
	block           chan struct{}
	entered         chan struct{}
	omitPercent     bool
	autoCompact     int64
	privateReplay   bool
	compactTerminal bool
}

func newProductionWireFixture(t *testing.T) *productionWireFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &productionWireFixture{t: t, key: key, sends: map[string]int{}}
}

func (f *productionWireFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.String())
	f.mu.Unlock()
	var body string
	switch r.URL.String() {
	case "https://auth.openai.com/.well-known/openid-configuration":
		body = `{"issuer":"https://auth.openai.com","jwks_uri":"https://auth.openai.com/.well-known/jwks.json","id_token_signing_alg_values_supported":["RS256"]}`
	case "https://auth.openai.com/.well-known/jwks.json":
		body = fmt.Sprintf(`{"keys":[{"kty":"RSA","kid":"fixture","use":"sig","alg":"RS256","n":"%s","e":"AQAB"}]}`, base64.RawURLEncoding.EncodeToString(f.key.N.Bytes()))
	case studio.CodexProfile().Token:
		if r.ParseForm() != nil || r.Form.Get("grant_type") != "authorization_code" || r.GetBody != nil {
			return nil, errors.New("invalid code exchange")
		}
		subject := r.Form.Get("code")
		raw, _ := json.Marshal(map[string]any{"access_token": "synthetic-" + subject, "refresh_token": "synthetic-refresh-" + subject, "id_token": f.identity(subject)})
		body = string(raw)
	case "https://chatgpt.com/backend-api/codex/models?client_version=0.153.4":
		body = `{"models":[{"slug":"fixture-model","display_name":"Fixture Model","service_tiers":[{"id":"priority","name":"Fast"}],"supported_reasoning_levels":[{"effort":"high"}],"context_window":128000,"effective_context_window_percent":90}]}`
		if f.autoCompact > 0 {
			body = strings.Replace(body, `"context_window":128000`, fmt.Sprintf(`"context_window":128000,"auto_compact_token_limit":%d`, f.autoCompact), 1)
		}
		if f.omitPercent {
			body = strings.Replace(body, `,"effective_context_window_percent":90`, "", 1)
		}
	case "https://chatgpt.com/backend-api/wham/usage":
		body = `{"rate_limit":{"primary_window":{"used_percent":12.5,"limit_window_seconds":18000,"reset_at":2000000000}}}`
	case studio.CodexProfile().Endpoint:
		var err error
		body, err = f.inference(r)
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("fixture blocked unexpected network destination")
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func (f *productionWireFixture) identity(subject string) string {
	claims, _ := json.Marshal(map[string]any{"iss": studio.CodexProfile().Issuer, "aud": studio.CodexProfile().ClientID, "sub": subject, "exp": time.Now().Add(time.Hour).Unix(), "https://api.openai.com/auth": map[string]string{"chatgpt_account_id": f.fixtureWorkspace(subject)}})
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"fixture"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		f.t.Fatal(err)
	}
	return text + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (f *productionWireFixture) inference(r *http.Request) (string, error) {
	if r.Method != "POST" || r.GetBody != nil || r.Header.Get("ChatGPT-Account-ID") != f.fixtureWorkspace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer synthetic-")) {
		return "", errors.New("invalid invocation headers")
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return "", err
	}
	account := r.Header.Get("Authorization")
	f.mu.Lock()
	f.sends[account]++
	f.bodies = append(f.bodies, raw)
	f.mu.Unlock()
	if f.block != nil {
		f.entered <- struct{}{}
		select {
		case <-r.Context().Done():
			return "", r.Context().Err()
		case <-f.block:
		}
	}
	stream := productionStream(!fixtureHasToolResults(raw))
	if f.privateReplay {
		stream = productionPrivateStream(stream, f.compactTerminal)
	}
	if err := checkFixtureNativeNames(raw); err != nil {
		return "", err
	}
	return stream, nil
}

func checkFixtureNativeNames(raw []byte) error {
	var wire struct {
		Tools []struct{ Name string }
		Input []struct{ Type, Name string }
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	allowed := map[string]bool{"workspace_read": true, "context_update": true}
	if len(wire.Tools) != len(allowed) {
		return errors.New("invalid native tool definition")
	}
	for _, tool := range wire.Tools {
		if !allowed[tool.Name] {
			return errors.New("invalid native tool definition")
		}
	}
	for _, item := range wire.Input {
		if item.Type == "function_call" && !allowed[item.Name] {
			return errors.New("invalid native history name")
		}
	}
	return nil
}

func productionStream(tool bool) string {
	item := map[string]any{"id": "item", "type": "message", "status": "completed", "content": []any{map[string]any{"type": "output_text", "text": `{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}`}}}
	added := map[string]any{"id": "item", "type": "message"}
	if tool {
		item = map[string]any{"id": "item", "type": "function_call", "status": "completed", "call_id": "read-x", "name": "workspace_read", "arguments": `{"path":"x"}`}
		added = map[string]any{"id": "item", "type": "function_call", "call_id": "read-x", "name": "workspace_read", "arguments": ""}
	}
	events := []any{map[string]any{"type": "response.created", "response": map[string]any{"id": "response", "status": "in_progress"}}, map[string]any{"type": "response.output_item.added", "output_index": 0, "item": added}, map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item}, map[string]any{"type": "response.completed", "response": map[string]any{"id": "response", "status": "completed", "output": []any{item}, "usage": map[string]int{"input_tokens": 3, "output_tokens": 7}}}}
	var out strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func fixtureHasToolResults(raw []byte) bool {
	var request struct{ Input []struct{ Type string } }
	if json.Unmarshal(raw, &request) != nil {
		return false
	}
	for _, item := range request.Input {
		if item.Type == "function_call_output" {
			return true
		}
	}
	return false
}

func (f *productionWireFixture) fixtureWorkspace(subject string) string {
	if value := f.workspaces[subject]; value != "" {
		return value
	}
	return "shared-workspace"
}
