package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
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
	code, _, stderr := invoke(t, dir, "project", "add", dir)
	if code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
	// Supply and commit a gate until init's draft is implemented.
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[["go","test","./..."]]}`)
	gitTest(t, dir, "add", "theora.gate.json")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Define gate")
	return dir
}

// readyRunProject satisfies landing prerequisites without contacting a remote.
func readyRunProject(t *testing.T) string {
	dir := gitProject(t)
	gitTest(t, dir, "remote", "add", "fixture", t.TempDir())
	gitTest(t, dir, "update-ref", "refs/remotes/fixture/main", "main")
	gitTest(t, dir, "branch", "--set-upstream-to=fixture/main", "main")
	if err := os.MkdirAll(filepath.Join(dir, ".theora", "data"), 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRunRequiresGateFile(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "invalid", "valid-missing-checkout", "valid-invalid-checkout", "other-branch"} {
		t.Run(mode, func(t *testing.T) {
			dir := readyRunProject(t)
			path := filepath.Join(dir, "theora.gate.json")
			valid := `{"commands":[["go","test","./..."]]}`
			wantCode := 2
			switch mode {
			case "missing", "other-branch":
				wantCode = 1 // Absent committed gate is allowed; login is checked next.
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

func TestRunRequiresHarnessContract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, mode := range []string{"absent", "project"} {
		t.Run(mode, func(t *testing.T) {
			dir := readyRunProject(t)
			path := filepath.Join(dir, ".theora", "config", "theora.json")
			cfg := config.Default(dir, config.DefaultRoles(dir))
			cfg.Project.HarnessContract = ""
			wantFile := filepath.Join(dir, ".theora", "AGENTS.md")
			if err := config.Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			if mode == "absent" {
				// A target AGENTS.md is not sufficient to start a trimmed build.
				writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "Target rules")
				code, _, stderr := invoke(t, dir, "run", "--child")
				if code != 2 || !strings.Contains(stderr, "project.harness_contract를 적어라") {
					t.Fatalf("startup=%d %s", code, stderr)
				}
				return
			}
			writeTestFile(t, wantFile, "Harness rules")
			cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
			writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			build := func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
				deps, closeDeps, err := localRunDeps(t, ctx, cfg, logger)
				if err == nil && deps.HarnessContract != wantFile {
					t.Errorf("harness dependency=%q want=%q", deps.HarnessContract, wantFile)
				}
				deps.Clock = gateStartClock{cancel: cancel}
				return deps, closeDeps, err
			}
			code, err := runChild(ctx, dir, runEngine(ctx, cfg, logger, build, "127.0.0.1:0"))
			if code != 0 || err != nil || !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatalf("startup=%d err=%v logs=%s", code, err, logs.String())
			}
		})
	}
}

type gateStartClock struct {
	clock
	cancel context.CancelFunc
}

func (c gateStartClock) Wait(ctx context.Context, _ time.Duration) error {
	c.cancel()
	return ctx.Err()
}

func TestRunStartAllowsAbsentGate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, mode := range []string{"absent", "go", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			dir := readyRunProject(t)
			gitTest(t, dir, "rm", "theora.gate.json")
			if mode == "go" {
				writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.org/empty\n\ngo 1.26\n")
				gitTest(t, dir, "add", "go.mod")
			} else if mode == "invalid" {
				writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[]}`)
				gitTest(t, dir, "add", "theora.gate.json")
			}
			gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Gate startup input")
			if mode == "invalid" {
				code, _, stderr := invoke(t, dir, "run", "--child")
				if code != 2 || !strings.Contains(stderr, "theora.gate.json을 정의하라") {
					t.Fatalf("invalid gate accepted: %d %s", code, stderr)
				}
				return
			}
			cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
			if err != nil {
				t.Fatal(err)
			}
			cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
			if err := config.Save(filepath.Join(dir, ".theora", "config", "theora.json"), cfg); err != nil {
				t.Fatal(err)
			}
			gitTest(t, dir, "update-ref", "refs/remotes/fixture/main", "main")
			writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// The first engine wait occurs after reset and its first tick; stop there
			// rather than imposing an elapsed startup deadline on Git processes.
			build := func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
				deps, closeDeps, err := localRunDeps(t, ctx, cfg, logger)
				deps.Clock = gateStartClock{cancel: cancel}
				return deps, closeDeps, err
			}
			err = runEngine(ctx, cfg, logger, build, "127.0.0.1:0")
			if err != nil || !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatalf("absent gate prevented startup: %v %s", err, logs.String())
			}
			checkGateStartLogs(t, mode, logs.String())
			if _, err := os.Stat(filepath.Join(dir, "theora.gate.json")); !os.IsNotExist(err) {
				t.Fatalf("startup generated gate: %v", err)
			}
		})
	}
}

func checkGateStartLogs(t *testing.T, mode, logs string) {
	if !strings.Contains(logs, `"level":"INFO","msg":"gate: none"`) {
		t.Fatalf("missing gate startup info: %s", logs)
	}
	wantWarnings := 0
	if mode == "go" {
		wantWarnings = 1
	}
	if strings.Count(logs, `"level":"WARN"`) != wantWarnings || mode == "go" && !strings.Contains(logs, "gate 없음: go.mod가 있다. theora.gate.json을 두라") {
		t.Fatalf("gate warnings: %s", logs)
	}
}

func TestRunAbsentGateMarkers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, test := range []struct {
		files  map[string]string
		marker string
	}{
		{map[string]string{"Cargo.toml": "", "go.mod": ""}, "go.mod"},
		{map[string]string{"Cargo.toml": "", "package.json": `{"scripts":{"test":""}}`}, "Cargo.toml"},
		{map[string]string{"package.json": `{"scripts":{"test":""}}`}, "package.json"},
		{map[string]string{"package.json": `{"scripts":{}}`, "pyproject.toml": ""}, "pyproject.toml"},
		{map[string]string{"package.json": `{"scripts":{}}`}, ""},
	} {
		t.Run(test.marker+"-"+fmt.Sprint(len(test.files)), func(t *testing.T) {
			dir := gitProject(t)
			gitTest(t, dir, "rm", "theora.gate.json")
			for name, data := range test.files {
				writeTestFile(t, filepath.Join(dir, name), data)
				gitTest(t, dir, "add", name)
			}
			gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Markers without gate")
			// Checkout-only files must not affect the committed-head decision.
			writeTestFile(t, filepath.Join(dir, "go.mod"), "module checkout.invalid\n")
			writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[]}`)
			repo, err := gitops.Open(context.Background(), dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			err = requireRunGate(context.Background(), repo, slog.New(slog.NewJSONHandler(&logs, nil)))
			if err != nil || strings.Count(logs.String(), "gate: none") != 1 {
				t.Fatalf("head gate not accepted: %v %s", err, logs.String())
			}
			want := 0
			if test.marker != "" {
				want = 1
				if !strings.Contains(logs.String(), "gate 없음: "+test.marker+"가 있다.") {
					t.Fatal(logs.String())
				}
			}
			if strings.Count(logs.String(), `"level":"WARN"`) != want {
				t.Fatalf("expected one selected marker warning: %s", logs.String())
			}
		})
	}
}

func TestCodexCatalogSetsContextTokens(t *testing.T) {
	t.Parallel()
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
			got, err := runRoles(context.Background(), roles, func(string) (*codex.Client, error) { return client, nil }, logger)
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
	t.Parallel()
	roles := config.Default(t.TempDir(), "").Roles
	roles.Implementer.ServiceTier = "priority"
	roles.Reviewer.ServiceTier = " arbitrary value "
	roles.Maestro.ServiceTier = "priority"
	roles.Briefer.ServiceTier = "default"
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	got, err := runRoles(context.Background(), roles, func(string) (*codex.Client, error) {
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
		want := map[string]string{"implementer": roles.Implementer.ServiceTier, "reviewer": roles.Reviewer.ServiceTier, "maestro": roles.Maestro.ServiceTier, "briefer": roles.Briefer.ServiceTier}[record.Role]
		if record.Level != "INFO" || record.ServiceTier != want {
			t.Fatalf("role log = %s; want INFO and tier %q", line, want)
		}
		seen[record.Role] = true
	}
	if !seen["implementer"] || !seen["reviewer"] || !seen["maestro"] || !seen["briefer"] {
		t.Fatalf("missing role logs: %s", logs.String())
	}
}

func TestRunMaestroContextOverride(t *testing.T) {
	t.Parallel()
	roles := config.Default(t.TempDir(), "").Roles
	roles.Maestro.ContextTokens = 34567
	roles.Maestro.Effort = "low"
	var logs bytes.Buffer
	got, err := runRoles(context.Background(), roles, func(string) (*codex.Client, error) {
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
	t.Parallel()
	roles := config.Roles{Implementer: config.Role{Provider: "xai", Model: "grok-4.7"}, Reviewer: config.Role{Provider: "claude", Model: "claude-opus-4-6"}, Maestro: config.Role{Provider: "xai", Model: "grok-4.7"}, Briefer: config.Role{Provider: "xai", Model: "grok-4.7"}, Designer: config.Role{Provider: "xai", Model: "grok-4.7"}}
	var logs bytes.Buffer
	got, err := runRoles(context.Background(), roles, func(provider string) (*codex.Client, error) {
		if provider == "codex" {
			t.Fatal("codex client loaded without a codex role")
		}
		return nil, errors.New("catalog unavailable")
	}, slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil || got.Implementer.ContextTokens != 500000 || got.Reviewer.ContextTokens != 1000000 || got.Maestro.ContextTokens != 500000 {
		t.Fatalf("non-codex resolution = %#v, %v", got, err)
	}
}

func TestRunUnknownModelExitsTwo(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer = config.Role{Provider: "xai", Model: "new-model"}
	cfg.Roles.Reviewer = config.Role{Provider: "xai", Model: "grok-4.7"}
	cfg.Roles.Maestro = cfg.Roles.Reviewer
	cfg.Roles.Briefer = cfg.Roles.Maestro
	cfg.Roles.Designer = cfg.Roles.Maestro
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	ctx := context.Background()
	code, err := runChild(ctx, dir, runEngine(ctx, cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), localDeps(t), "127.0.0.1:0"))
	if code != 2 || err == nil || !strings.Contains(err.Error(), "모델 new-model의 context_tokens를 roles.implementer에 적어라") {
		t.Fatalf("unknown model run: %d %v", code, err)
	}
}

func TestRunRefusesSecondInstance(t *testing.T) {
	t.Parallel()
	dir := readyRunProject(t)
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
	t.Parallel()
	dir := readyRunProject(t)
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
	t.Parallel()
	dir := readyRunProject(t)
	code, _, stderr := invoke(t, dir, "run", "--child")
	if code != 1 || !strings.Contains(stderr, "theora login") {
		t.Fatalf("missing auth: %d %s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 3 {
		t.Fatalf("want startup INFO, missing-provider INFO and run ERROR: %s", stderr)
	}
	for i, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("stderr is not slog JSONL: %s %v", stderr, err)
		}
		level := "INFO"
		if i == len(lines)-1 {
			level = "ERROR"
		}
		if record["level"] != level {
			t.Fatalf("wrong log level: %s", line)
		}
		if i == 0 && record["msg"] != "upstream: fixture; hosting: on" {
			t.Fatalf("missing startup modes: %s", line)
		}
		if i == 1 && (record["msg"] != "role provider unavailable at start" || record["provider"] != "codex") {
			t.Fatalf("missing provider not logged: %s", line)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}

func TestLoginAddsAccountLeavesExistingFile(t *testing.T) {
	t.Parallel()
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "config", "codex-auth.json")
	writeTestFile(t, path, "existing credentials")
	err := addAccount(context.Background(), "codex", dir, loginWriter("codex", "added", "added@example.com"))
	data, readErr := os.ReadFile(path)
	if err != nil || readErr != nil || string(data) != "existing credentials" {
		t.Fatalf("existing file changed: %v %v %q", err, readErr, data)
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "config", "codex-auth-2.json")); err != nil {
		t.Fatal(err)
	}
}

func TestLogoutRemovesFile(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	dir := t.TempDir()
	p := newFileProvider(dir, nil)
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Valid clients return cancellation without contacting the network.
	for _, name := range []string{"codex", "xai", "claude"} {
		_, err := p.Complete(context.Background(), codex.Request{Provider: name})
		assertProviderBody(t, err, "not logged in to "+name+"; run theora login --provider "+name)
	}
	writeTestFile(t, p.files["codex"].path, `{"access_token":"codex-access","refresh_token":"codex-refresh","account_id":"account","expires_at":"2099-01-01T00:00:00Z"}`)
	writeTestFile(t, p.files["xai"].path, `{"provider":"xai","access_token":"xai-access","refresh_token":"xai-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	for _, name := range []string{"codex", "xai", "codex"} {
		if _, err := p.client(ctx, name); err != nil {
			t.Fatal(err)
		}
		_, err := p.Complete(ctx, codex.Request{Provider: name})
		if !errors.Is(err, context.Canceled) || p.files[name].current == nil {
			t.Fatalf("%s file not selected: %v", name, err)
		}
	}
	codexClient, xaiClient := p.files["codex"].current, p.files["xai"].current
	if codexClient == xaiClient {
		t.Fatal("providers share a client")
	}
	checkXAIAuthRoute(t, p, ctx, codexClient, xaiClient)
	assertClaudeRoute(t, p, ctx, codexClient, xaiClient)
}

func checkXAIAuthRoute(t *testing.T, p *fileProvider, ctx context.Context, codexClient, xaiClient *codex.Client) {
	stamp := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	writeTestFile(t, p.files["xai"].path, `{"provider":"xai","access_token":"new-xai-access","refresh_token":"new-xai-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	if err := os.Chtimes(p.files["xai"].path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := p.client(ctx, "xai"); err != nil {
		t.Fatal(err)
	}
	_, err := p.Complete(ctx, codex.Request{Provider: "xai"})
	if !errors.Is(err, context.Canceled) || p.files["xai"].current != xaiClient || !p.files["xai"].stamp.Equal(stamp) || p.files["codex"].current != codexClient {
		t.Fatalf("provider-specific reload failed: %v", err)
	}
	writeTestFile(t, p.files["xai"].path, `{"access_token":"secret-malformed"`)
	stamp = stamp.Add(time.Hour)
	if err := os.Chtimes(p.files["xai"].path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(context.Background(), codex.Request{Provider: "xai"})
	assertProviderBody(t, err, "invalid xai authentication; run theora login --provider xai")
	_, err = p.Complete(ctx, codex.Request{Provider: "codex"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("invalid xai credentials affected codex: %v", err)
	}
	if err := os.Remove(p.files["xai"].path); err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(context.Background(), codex.Request{Provider: "xai"})
	assertProviderBody(t, err, "not logged in to xai; run theora login --provider xai")
}

func assertClaudeRoute(t *testing.T, p *fileProvider, ctx context.Context, codexClient, xaiClient *codex.Client) {
	writeTestFile(t, p.files["claude"].path, `{"provider":"claude","access_token":"claude-access","refresh_token":"claude-refresh","user_agent":"claude-cli/2.0.0 (external, cli)","expires_at":"2099-01-01T00:00:00Z"}`)
	if _, err := p.client(ctx, "claude"); err != nil {
		t.Fatal(err)
	}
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
	if _, err := p.client(ctx, "claude"); err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(ctx, codex.Request{Provider: "claude"})
	if !errors.Is(err, context.Canceled) || p.files["claude"].current != claudeClient || p.files["codex"].current != codexClient {
		t.Fatalf("claude-specific reload failed: %v", err)
	}
}

func newQuotaProvider(t *testing.T, name, endpoint string) *fileProvider {
	p := newFileProvider(t.TempDir(), nil)
	writeProviderLogin(t, p.files[name].path, name, "old", time.Now().Add(time.Hour), time.Now())
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	if _, err := p.client(context.Background(), name); err != nil {
		t.Fatal(err)
	}
	a := p.files[name].auth
	opts := codex.CodexOptions(a)
	if name == "claude" {
		opts = claude.Options(a)
	}
	opts.URL, opts.TokenURL, opts.QuotaURL = endpoint, endpoint+"/token", endpoint
	opts.Decode = func(r io.Reader) (codex.Response, error) {
		_, err := io.Copy(io.Discard, r)
		return codex.Response{Status: "completed"}, err
	}
	p.files[name].current = codex.NewClient(a, opts)
	return p
}

func writeProviderLogin(t *testing.T, path, name, tag string, expires, stamp time.Time) {
	data, err := json.Marshal(codex.Auth{Provider: name, AccessToken: tag + "-access", RefreshToken: tag + "-refresh", AccountID: tag + "-account", UserAgent: "claude-cli/" + tag, ExpiresAt: expires})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(data))
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func TestFileProviderMergesQuotaAndWakes(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-codex-primary-used-percent", "1")
		w.Header().Set("x-codex-primary-window-minutes", "10080")
	}))
	defer srv.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	p := newQuotaProvider(t, "codex", srv.URL)
	p.wake = listener.Addr().String()
	p.store, err = store.Open(filepath.Join(t.TempDir(), "quota.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.store.Close()
	ctx := context.Background()
	first, err := p.Complete(ctx, codex.Request{})
	if err != nil || first.Status != "completed" {
		t.Fatal(first, err)
	}
	if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal("quota did not wake", err)
	}
	conn.Close()
	rows, err := p.store.Quotas(ctx)
	if err != nil || len(rows) != 1 || rows[0].Windows[0].Label != "1주" {
		t.Fatal(rows, err)
	}
	if _, err := p.Complete(ctx, codex.Request{}); err != nil {
		t.Fatal(err)
	}
	listener.(*net.TCPListener).SetDeadline(time.Now().Add(40 * time.Millisecond))
	if conn, err := listener.Accept(); err == nil {
		conn.Close()
		t.Fatal("unchanged quota woke twice")
	}
	listener.Close()
	checkQuotaWriteFailures(t, p)
}

// Storage and wake failures must not change the successful model response.
func checkQuotaWriteFailures(t *testing.T, p *fileProvider) {
	ctx := context.Background()
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	if err := p.store.SaveQuota(ctx, "codex", store.Quota{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Complete(ctx, codex.Request{}); err != nil {
		t.Fatal(err)
	}
	p.store.Close()
	if _, err := p.Complete(ctx, codex.Request{}); err != nil {
		t.Fatal(err)
	}
	if strings.Count(logs.String(), `"level":"WARN"`) != 2 {
		t.Fatal(logs.String())
	}
}

func TestFileProviderKeepsOneAuth(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"codex", "claude"} {
		t.Run(name, func(t *testing.T) {
			t.Run("complete", func(t *testing.T) { checkFileProviderLoginRace(t, name, false) })
			t.Run("quota", func(t *testing.T) { checkFileProviderLoginRace(t, name, true) })
		})
	}
	t.Run("expiry", checkFileProviderExpiry)
}

func checkFileProviderLoginRace(t *testing.T, name string, query bool) {
	oldStarted, oldRelease := make(chan struct{}), make(chan struct{})
	loginStarted, loginRequests := make(chan struct{}), make(chan struct{}, 1)
	tokenStarted, tokenRelease := make(chan struct{}), make(chan struct{})
	tokens := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			tokens <- body["refresh_token"]
			select {
			case <-tokenStarted:
			default:
				close(tokenStarted)
			}
			<-tokenRelease
			fmt.Fprint(w, `{"access_token":"fresh-access","refresh_token":"fresh-refresh","expires_in":3600}`)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer old-access":
			close(oldStarted)
			<-oldRelease
			w.WriteHeader(401)
		case "Bearer login-access":
			select {
			case loginRequests <- struct{}{}:
				// A has retried with the new login before B starts refreshing.
				close(loginStarted)
				<-tokenStarted
			default:
			}
			if name == "codex" && r.Header.Get("ChatGPT-Account-ID") != "login-account" {
				t.Error("stale account")
			}
			if name == "claude" && r.Header.Get("User-Agent") != "claude-cli/login" {
				t.Error("stale user agent")
			}
			w.WriteHeader(401)
		case "Bearer fresh-access":
			fmt.Fprint(w, `{"rate_limit":{"primary_window":null,"secondary_window":null},"limits":[]}`)
		default:
			t.Error("unexpected token")
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	p := newQuotaProvider(t, name, srv.URL)
	file := p.files[name]
	first, auth := file.current, file.auth
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 2)
	go func() { done <- fileQuotaRequest(ctx, p, name, query) }()
	<-oldStarted
	writeProviderLogin(t, file.path, name, "login", time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	same, err := p.client(ctx, name)
	if err != nil || same != first || file.auth != auth {
		close(oldRelease)
		close(tokenRelease)
		t.Fatal("new login replaced objects", err)
	}
	close(oldRelease)
	<-loginStarted
	go func() { done <- fileQuotaRequest(ctx, p, name, query) }()
	<-tokenStarted
	close(tokenRelease)
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if len(tokens) != 1 || <-tokens != "login-refresh" {
		t.Fatal("refresh was duplicated or used old login")
	}
	same, err = p.client(ctx, name)
	if err != nil || same != first || file.auth != auth || auth.AccessToken != "fresh-access" {
		t.Fatal("self refresh replaced objects", err)
	}
	checkFileProviderReconnect(t, p, name)
}

func fileQuotaRequest(ctx context.Context, p *fileProvider, name string, query bool) error {
	if !query {
		_, err := p.Complete(ctx, codex.Request{Provider: name})
		return err
	}
	client, err := p.client(ctx, name)
	if err != nil {
		return err
	}
	_, err = client.Quota(ctx)
	return err
}

func checkFileProviderReconnect(t *testing.T, p *fileProvider, name string) {
	file := p.files[name]
	first, auth := file.current, file.auth
	if err := codex.Logout(file.path); err != nil {
		t.Fatal(err)
	}
	if _, err := p.client(context.Background(), name); err == nil {
		t.Fatal("logout still connected")
	}
	writeProviderLogin(t, file.path, name, "again", time.Now().Add(time.Hour), time.Now().Add(2*time.Hour))
	same, err := p.client(context.Background(), name)
	if err != nil || same != first || file.auth != auth || auth.AccessToken != "again-access" {
		t.Fatal("reconnect replaced objects", err)
	}
}

func checkFileProviderExpiry(t *testing.T) {
	tokens := make(chan struct{}, 4)
	started, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			return
		}
		tokens <- struct{}{}
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		fmt.Fprint(w, `{"access_token":"fresh-access","refresh_token":"fresh-refresh","expires_in":3600}`)
	}))
	defer srv.Close()
	p := newQuotaProvider(t, "codex", srv.URL)
	file := p.files["codex"]
	first, auth := file.current, file.auth
	writeProviderLogin(t, file.path, "codex", "old", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if _, err := p.client(context.Background(), "codex"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 2)
	go func() { _, err := p.Complete(ctx, codex.Request{}); done <- err }()
	<-started
	secondStarted := make(chan struct{})
	go func() { close(secondStarted); _, err := p.Complete(ctx, codex.Request{}); done <- err }()
	<-secondStarted
	close(release)
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	same, err := p.client(ctx, "codex")
	if err != nil || len(tokens) != 1 || same != first || file.auth != auth {
		t.Fatal("expiry refresh not coalesced", err)
	}
}

func assertProviderBody(t *testing.T, err error, body string) {
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) || rejected.Body != body {
		t.Fatalf("provider error: %v; want %q", err, body)
	}
}

func TestRunWithOnlyXAIAuth(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := runEngine(ctx, cfg, nil, localDeps(t), "127.0.0.1:0"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("xai-only run: %v", err)
	}
	cfg.Roles.Reviewer.Provider = "codex"
	assertProviderBody(t, runEngine(context.Background(), cfg, nil, localDeps(t), "127.0.0.1:0"), "not logged in to codex; run theora login --provider codex")
	cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider = "xai", "codex"
	assertProviderBody(t, runEngine(context.Background(), cfg, nil, localDeps(t), "127.0.0.1:0"), "not logged in to codex; run theora login --provider codex")
}

func TestRunCancellationReleasesLock(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	// With no goals, the real engine resets and waits; startup catalogs use fixtures.
	err = runEngine(ctx, cfg, nil, localDeps(t), "127.0.0.1:0")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("run did not report cancellation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("run lock leaked: %v", err)
	}
}
