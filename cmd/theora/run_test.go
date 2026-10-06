package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func gitTest(t *testing.T, dir string, args ...string) {
	argv := append([]string{"-C", dir, "-c", "core.hooksPath=" + filepath.Join(dir, ".theora", "empty-hooks"), "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", argv...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %q: %v %s", args, err, output)
	}
}

func gitProject(t *testing.T) string {
	dir := t.TempDir()
	gitTest(t, dir, "init", "-b", "main")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "initial")
	code, _, stderr := invoke(t, dir, "init")
	if code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
	// Supply and commit a gate until init's draft is implemented.
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[["go","test","./..."]]}`)
	gitTest(t, dir, "add", "theora.gate.json")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Define gate")
	return dir
}

func TestRunRequiresGateFile(t *testing.T) {
	for _, mode := range []string{"missing", "invalid", "valid-missing-checkout", "valid-invalid-checkout", "other-branch"} {
		t.Run(mode, func(t *testing.T) {
			dir := gitProject(t)
			path := filepath.Join(dir, "theora.gate.json")
			valid := `{"commands":[["go","test","./..."]]}`
			wantCode := 2
			switch mode {
			case "missing", "other-branch":
				gitTest(t, dir, "rm", "theora.gate.json")
				gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Remove gate")
				if mode == "other-branch" {
					gitTest(t, dir, "switch", "-c", "other")
				}
				writeTestFile(t, path, valid)
				if mode == "other-branch" {
					gitTest(t, dir, "add", "theora.gate.json")
					gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Other branch gate")
				}
			case "invalid":
				writeTestFile(t, path, `{"commands":[]}`)
				gitTest(t, dir, "add", "theora.gate.json")
				gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Invalid gate")
				writeTestFile(t, path, valid)
			case "valid-missing-checkout":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				wantCode = 1 // Gate is valid; the next startup check requires login.
			case "valid-invalid-checkout":
				writeTestFile(t, path, `{"commands":[]}`)
				wantCode = 1
			}
			code, _, stderr := invoke(t, dir, "run", "--child")
			if code != wantCode {
				t.Fatalf("startup exit: %d, want %d: %s", code, wantCode, stderr)
			}
			if wantCode == 2 && !strings.Contains(stderr, "theora.gate.json을 정의하라") {
				t.Fatalf("missing gate guidance: %s", stderr)
			}
			if wantCode == 1 && !strings.Contains(stderr, "theora login") {
				t.Fatalf("valid committed gate was not accepted: %s", stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
				t.Fatalf("startup check leaked lock: %v", err)
			}
		})
	}
}

func TestCodexCatalogSetsContextTokens(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(strconv.FormatBool(failed), func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if failed {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				fmtBody := `{"models":[{"slug":"gpt-6.1-sol","context_window":272000,"max_context_window":872000}]}`
				_, _ = w.Write([]byte(fmtBody))
			}))
			defer server.Close()
			auth := &codex.Auth{AccessToken: "test", AccountID: "account", ExpiresAt: time.Now().Add(time.Hour)}
			client := codex.NewClient(auth, codex.Options{CatalogURL: server.URL})
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			roles := config.Default(t.TempDir(), "").Roles
			roles.Reviewer.ContextTokens = 12345
			got, err := runRoles(context.Background(), roles, func() (*codex.Client, error) { return client, nil }, logger)
			want, source := 872000, "catalog"
			if failed {
				want, source = 1050000, "table"
			}
			if err != nil || got.Implementer.ContextTokens != want || got.Reviewer.ContextTokens != 12345 || got.Maestro.ContextTokens != want || requests != 1 {
				t.Fatalf("roles = %#v, %v; requests=%d", got, err, requests)
			}
			if strings.Contains(logs.String(), `"level":"WARN"`) || strings.Count(logs.String(), "codex catalog unavailable") != boolCount(failed) {
				t.Fatalf("fallback logs: %s", logs.String())
			}
			if !strings.Contains(logs.String(), `"source":"`+source+`"`) || !strings.Contains(logs.String(), `"source":"config"`) {
				t.Fatalf("adopted window source absent: %s", logs.String())
			}
		})
	}
}

func TestRunRolesServiceTier(t *testing.T) {
	roles := config.Default(t.TempDir(), "").Roles
	roles.Implementer.ServiceTier = "priority"
	roles.Reviewer.ServiceTier = " arbitrary value "
	roles.Maestro.ServiceTier = "priority"
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	got, err := runRoles(context.Background(), roles, func() (*codex.Client, error) {
		return nil, errors.New("catalog unavailable")
	}, logger)
	if err != nil {
		t.Fatal(err)
	}
	if got.Implementer.ServiceTier != roles.Implementer.ServiceTier || got.Reviewer.ServiceTier != roles.Reviewer.ServiceTier || got.Maestro.ServiceTier != roles.Maestro.ServiceTier {
		t.Fatalf("engine tiers = %#v; config = %#v", got, roles)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var record struct {
			Level       string `json:"level"`
			Message     string `json:"msg"`
			Role        string `json:"role"`
			ServiceTier string `json:"service_tier"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if record.Message != "role context window" {
			continue
		}
		want := roles.Implementer.ServiceTier
		if record.Role == "reviewer" {
			want = roles.Reviewer.ServiceTier
		}
		if record.Role == "maestro" {
			want = roles.Maestro.ServiceTier
		}
		if record.Level != "INFO" || record.ServiceTier != want {
			t.Fatalf("role log = %s; want INFO and tier %q", line, want)
		}
		seen[record.Role] = true
	}
	if !seen["implementer"] || !seen["reviewer"] || !seen["maestro"] {
		t.Fatalf("missing role logs: %s", logs.String())
	}
}

func TestRunMaestroContextOverride(t *testing.T) {
	roles := config.Default(t.TempDir(), "").Roles
	roles.Maestro.ContextTokens = 34567
	roles.Maestro.Effort = "low"
	var logs bytes.Buffer
	got, err := runRoles(context.Background(), roles, func() (*codex.Client, error) {
		return nil, errors.New("catalog unavailable")
	}, slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Maestro.ContextTokens != 34567 || got.Maestro.Effort != "low" {
		t.Fatalf("maestro settings = %#v", got.Maestro)
	}
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

func TestRunContextResolutionWithoutCodex(t *testing.T) {
	roles := config.Roles{Implementer: config.Role{Provider: "xai", Model: "grok-4.7"}, Reviewer: config.Role{Provider: "claude", Model: "claude-opus-4-6"}, Maestro: config.Role{Provider: "xai", Model: "grok-4.7"}}
	var logs bytes.Buffer
	got, err := runRoles(context.Background(), roles, func() (*codex.Client, error) {
		t.Fatal("catalog client loaded without a codex role")
		return nil, nil
	}, slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil || got.Implementer.ContextTokens != 500000 || got.Reviewer.ContextTokens != 1000000 || got.Maestro.ContextTokens != 500000 {
		t.Fatalf("non-codex resolution = %#v, %v", got, err)
	}
}

func TestRunUnknownModelExitsTwo(t *testing.T) {
	dir := gitProject(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer = config.Role{Provider: "xai", Model: "new-model"}
	cfg.Roles.Reviewer = config.Role{Provider: "xai", Model: "grok-4.7"}
	cfg.Roles.Maestro = cfg.Roles.Reviewer
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	code, _, stderr := invoke(t, dir, "run", "--child")
	if code != 2 || !strings.Contains(stderr, "모델 new-model의 context_tokens를 roles.implementer에 적어라") {
		t.Fatalf("unknown model run: %d %s", code, stderr)
	}
}

func TestRunRefusesSecondInstance(t *testing.T) {
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "data", "run.lock")
	first, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	// The test process itself is the live holder.
	live := strconv.Itoa(os.Getpid()) + "\n"
	if _, err := first.WriteString(live); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := invoke(t, dir, "run", "--child")
	data, err := os.ReadFile(path)
	if code != 1 || !strings.Contains(stderr, "run lock") || err != nil || string(data) != live {
		t.Fatalf("second instance: %d %s lock=%q %v", code, stderr, data, err)
	}
	// An unreadable pid is refused rather than treated as stale.
	for _, content := range []string{"", "not-a-pid\n", "0\n"} {
		writeTestFile(t, path, content)
		code, _, stderr := invoke(t, dir, "run", "--child")
		data, err := os.ReadFile(path)
		if code != 1 || !strings.Contains(stderr, "run lock") || err != nil || string(data) != content {
			t.Fatalf("unreadable pid %q: %d %s lock=%q %v", content, code, stderr, data, err)
		}
	}
}

func TestRunReplacesStaleLock(t *testing.T) {
	dir := gitProject(t)
	// A finished child process supplies a pid that is known to be dead.
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".theora", "data", "run.lock")
	writeTestFile(t, path, strconv.Itoa(child.Process.Pid)+"\n")
	code, _, stderr := invoke(t, dir, "run", "--child")
	if code != 1 || !strings.Contains(stderr, "theora login") || strings.Contains(stderr, "run lock") {
		t.Fatalf("stale lock not replaced: %d %s", code, stderr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}

func TestRunWithoutAuthExplainsLogin(t *testing.T) {
	dir := gitProject(t)
	code, _, stderr := invoke(t, dir, "run", "--child")
	if code != 1 || !strings.Contains(stderr, "theora login") {
		t.Fatalf("missing auth: %d %s", code, stderr)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(stderr), &record); err != nil || record["level"] != "ERROR" {
		t.Fatalf("stderr is not slog JSON: %s %v", stderr, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}

func TestLoginRefusesWhenAlreadyLoggedIn(t *testing.T) {
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "config", "codex-auth.json")
	writeTestFile(t, path, "existing credentials")
	code, out, stderr := invoke(t, dir, "login")
	data, err := os.ReadFile(path)
	if code != 1 || out != "" || !strings.Contains(stderr, "logout first") || err != nil || string(data) != "existing credentials" {
		t.Fatalf("login overwrite: %d %s %q %v", code, stderr, data, err)
	}
}

func TestLogoutRemovesFile(t *testing.T) {
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "config", "codex-auth.json")
	writeTestFile(t, path, "existing credentials")
	code, _, stderr := invoke(t, dir, "logout")
	if code != 0 || stderr != "" {
		t.Fatalf("logout: %d %s", code, stderr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("auth remains: %v", err)
	}
}

func TestRunRoutesByProvider(t *testing.T) {
	dir := t.TempDir()
	p := newFileProvider(dir, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Valid clients return cancellation without contacting the network.
	for _, name := range []string{"codex", "xai", "claude"} {
		_, err := p.Complete(ctx, codex.Request{Provider: name})
		assertProviderBody(t, err, "not logged in to "+name+"; run theora login --provider "+name)
	}
	writeTestFile(t, p.files["codex"].path, `{"access_token":"codex-access","refresh_token":"codex-refresh","account_id":"account","expires_at":"2099-01-01T00:00:00Z"}`)
	writeTestFile(t, p.files["xai"].path, `{"provider":"xai","access_token":"xai-access","refresh_token":"xai-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	for _, name := range []string{"codex", "xai", "codex"} {
		_, err := p.Complete(ctx, codex.Request{Provider: name})
		if !errors.Is(err, context.Canceled) || p.files[name].current == nil {
			t.Fatalf("%s file not selected: %v", name, err)
		}
	}
	codexClient, xaiClient := p.files["codex"].current, p.files["xai"].current
	if codexClient == xaiClient {
		t.Fatal("providers share a client")
	}
	stamp := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	writeTestFile(t, p.files["xai"].path, `{"provider":"xai","access_token":"new-xai-access","refresh_token":"new-xai-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	if err := os.Chtimes(p.files["xai"].path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	_, err := p.Complete(ctx, codex.Request{Provider: "xai"})
	if !errors.Is(err, context.Canceled) || p.files["xai"].current == xaiClient || !p.files["xai"].stamp.Equal(stamp) || p.files["codex"].current != codexClient {
		t.Fatalf("provider-specific reload failed: %v", err)
	}
	writeTestFile(t, p.files["xai"].path, `{"access_token":"secret-malformed"`)
	stamp = stamp.Add(time.Hour)
	if err := os.Chtimes(p.files["xai"].path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(ctx, codex.Request{Provider: "xai"})
	assertProviderBody(t, err, "invalid xai authentication; run theora login --provider xai")
	_, err = p.Complete(ctx, codex.Request{Provider: "codex"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("invalid xai credentials affected codex: %v", err)
	}
	if err := os.Remove(p.files["xai"].path); err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(ctx, codex.Request{Provider: "xai"})
	assertProviderBody(t, err, "not logged in to xai; run theora login --provider xai")
	assertClaudeRoute(t, p, ctx, codexClient, xaiClient)
}

func assertClaudeRoute(t *testing.T, p *fileProvider, ctx context.Context, codexClient, xaiClient *codex.Client) {
	writeTestFile(t, p.files["claude"].path, `{"provider":"claude","access_token":"claude-access","refresh_token":"claude-refresh","user_agent":"claude-cli/2.0.0 (external, cli)","expires_at":"2099-01-01T00:00:00Z"}`)
	_, err := p.Complete(ctx, codex.Request{Provider: "claude"})
	claudeClient := p.files["claude"].current
	if !errors.Is(err, context.Canceled) || claudeClient == nil || claudeClient == codexClient || claudeClient == xaiClient {
		t.Fatalf("claude client not selected: %v", err)
	}
	writeTestFile(t, p.files["claude"].path, `{"provider":"claude","access_token":"new-claude-access","refresh_token":"claude-refresh","user_agent":"claude-cli/2.1.0 (external, cli)","expires_at":"2099-01-01T00:00:00Z"}`)
	stamp := time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p.files["claude"].path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(ctx, codex.Request{Provider: "claude"})
	if !errors.Is(err, context.Canceled) || p.files["claude"].current == claudeClient || p.files["codex"].current != codexClient {
		t.Fatalf("claude-specific reload failed: %v", err)
	}
}

func assertProviderBody(t *testing.T, err error, body string) {
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) || rejected.Body != body {
		t.Fatalf("provider error: %v; want %q", err, body)
	}
}

func TestRunWithOnlyXAIAuth(t *testing.T) {
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider = "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := runEngine(ctx, cfg, nil, "127.0.0.1:0"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("xai-only run: %v", err)
	}
	cfg.Roles.Reviewer.Provider = "codex"
	assertProviderBody(t, runEngine(context.Background(), cfg, nil, "127.0.0.1:0"), "not logged in to codex; run theora login --provider codex")
	cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider = "xai", "codex"
	assertProviderBody(t, runEngine(context.Background(), cfg, nil, "127.0.0.1:0"), "not logged in to codex; run theora login --provider codex")
}

func TestRunCancellationReleasesLock(t *testing.T) {
	dir := gitProject(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider = "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	// With no goals, the real engine resets and waits without contacting a provider.
	err = runEngine(ctx, cfg, nil, "127.0.0.1:0")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("run did not report cancellation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}
