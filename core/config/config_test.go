package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDefaultHarnessFollowsSource(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	want := ""
	if ok && filepath.IsAbs(source) {
		want = filepath.Clean(filepath.Join(filepath.Dir(source), "..", "..", "AGENTS.md"))
	}
	if got := DefaultHarness(); got != want {
		t.Fatalf("DefaultHarness=%q want=%q", got, want)
	}
	root := t.TempDir()
	if got := harnessFromSource(root); got != filepath.Join(root, "AGENTS.md") {
		t.Fatal(got)
	}
	if got := harnessFromSource(""); got != "" {
		t.Fatalf("missing source selected project: %q", got)
	}
}

func TestConfigHarnessContractValues(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	for _, value := range []string{DefaultHarness(), "", filepath.Join(t.TempDir(), "custom.md")} {
		data, err := json.Marshal(map[string]any{"project": map[string]string{"harness_contract": value}})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse(path, data)
		if err != nil || cfg.Project.HarnessContract != value {
			t.Fatalf("parse=%+v err=%v", cfg.Project, err)
		}
		if err := Save(path, cfg); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Project.HarnessContract != value {
			t.Fatalf("load=%+v err=%v", got.Project, err)
		}
	}
	cfg, err := Parse(path, []byte(`{}`))
	if err != nil || cfg.Project.HarnessContract != DefaultHarness() {
		t.Fatalf("omitted harness=%+v err=%v", cfg.Project, err)
	}
}

func TestConfigRoundTripAndUnknownKeyRejected(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	want := Default(root, filepath.Join(root, "roles"))
	want.Project.Branch = "core/p1"
	want.Roles.Implementer = Role{Provider: "claude", Model: "future-model", Effort: "new-effort"}
	want.Roles.Reviewer.Provider = "xai"
	want.Tools.RunTimeout = Duration(7 * time.Minute)
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %#v, %v; want %#v", got, err, want)
	}
	want.Project.Branch = "replacement"
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err = Load(path)
	if err != nil || got.Project.Branch != "replacement" {
		t.Fatalf("replacement = %#v, %v", got, err)
	}
	for _, data := range []string{`{"unknown":1}`, `{"project":{"unknown":1}}`, `{"limits":{"unknown":1}}`, `{"roles":{"reviewer":{"unknown":1}}}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("Load(%s) error = %v", data, err)
		}
	}
}

func TestConfigDefaultsMatchDesign(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "docs", "core", "design", "11-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 {
		t.Fatalf("DESIGN section 11: want one file, got %v", paths)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(data), "## 11.")
	if !ok {
		t.Fatal("DESIGN section 11 missing")
	}
	_, block, ok := strings.Cut(section, "```json\n")
	if !ok {
		t.Fatal("DESIGN config JSON missing")
	}
	block, _, _ = strings.Cut(block, "```")
	var want Config
	decoder := json.NewDecoder(strings.NewReader(block))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&want); err != nil {
		t.Fatal(err)
	}
	if want.Project.HarnessContract != "<Theora checkout의 AGENTS.md 절대 경로>" {
		t.Fatal("DESIGN must name the Theora harness file")
	}
	want.Project.HarnessContract = DefaultHarness()
	want.Roles.Designer = want.Roles.Maestro
	if want.Roles.Implementer.Provider != "codex" || want.Roles.Reviewer.Provider != "codex" {
		t.Fatal("DESIGN role providers must default to codex")
	}
	got := Default(want.Project.Path, want.Project.RoleContracts)
	if want.Models.Shown == nil || got.Models.Shown == nil {
		t.Fatal("DESIGN and Default must write models.shown as an empty array")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Default = %#v; DESIGN = %#v", got, want)
	}
	got.Tools.RunAllow[0][0] = "changed"
	if again := Default(want.Project.Path, want.Project.RoleContracts); !reflect.DeepEqual(again, want) {
		t.Fatal("Default shares mutable command arrays")
	}
}

func TestConfigMissingKeysAndInvalidValues(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{`{}`, `{"limits":{"max_attempts":3}}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		roles, err := filepath.Abs(filepath.Join("..", "..", "roles"))
		if err != nil {
			t.Fatal(err)
		}
		want := Default(root, roles)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("defaults for %s = %#v, %v", data, got, err)
		}
	}
	invalid := []string{
		`{"roles":{"reviewer":{"provider": "openai"}}}`, `{"roles":{"implementer":{"provider": "openai"}}}`,
		`{"roles":{"implementer":{"provider":""}}}`, `{"roles":{"reviewer":{"provider":null}}}`,
		`{"limits":{"max_parallel_tasks":0}}`, `{"limits":{"max_attempts":-1}}`,
		`{"limits":{"max_fix_rounds":0}}`, `{"limits":{"max_total_tokens":0}}`,
		`{"roles":{"implementer":{"context_tokens":-1}}}`, `{"limits":{"no_progress_window":0}}`,
		`{"gate":{"timeout":"never"}}`, `{"gate":{"timeout":30}}`,
		`{"gate":{"timeout":"0s"}}`, `{"tools":{"run_timeout":"-1s"}}`,
		`{"limits":{"max_run_duration":"0s"}}`, `{"limits":{"tick_interval":"0s"}}`,
		`{"limits":{"dirty_poll_interval":"0s"}}`, `{"limits":{"dirty_wait_limit":"0s"}}`,
		`{"limits":{"provider_backoff_initial":"0s"}}`, `{"limits":{"provider_backoff_max":"0s"}}`,
		`{"limits":{"provider_backoff_initial":"31m"}}`,
		`{"project":{"path":"relative"}}`, `{"project":{"role_contracts":"roles"}}`,
		`{"project":{"harness_contract":"AGENTS.md"}}`, `{"project":{"harness_contract":null}}`,
		`{"project":{"branch":""}}`, `{"gate":{"commands":[]}}`,
		`{"gate":{"commands":[[]]}}`, `{"gate":{"commands":[[""]]}}`,
		`{"tools":{"run_allow":[[]]}}`, `{"tools":{"run_allow":[[""]]}}`,
		`{"gate":{"commands":[["go","\u0000"]]}}`, `{"tools":{"run_allow":[["git","\u0000"]]}}`,
		`null`, `{"project":null}`, `{"limits":{"max_attempts":null}}`,
		`{"roles":{"implementer":{"model":null}}}`, `{"gate":{"commands":null}}`,
		`{"gate":{"commands":[["go",null]]}}`, `{} {}`, `{"project":`,
	}
	for _, data := range invalid {
		t.Run(data, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatalf("Load(%s) succeeded", data)
			}
		})
	}
}

func TestConfigRejectsTickInterval(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, key := range []string{"tick_interval", "unknown"} {
		for _, value := range []string{`"60s"`, `"0s"`, `null`, `0`} {
			data := `{"limits":{"` + key + `":` + value + `}}`
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path)
			want := `decode config: json: unknown field "` + key + `"`
			if value == `null` {
				want = "config values must not be null"
			}
			if err == nil || err.Error() != want {
				t.Fatalf("Load(%s): %v", data, err)
			}
		}
	}
}

func TestConfigErrorsFollowFixedOrder(t *testing.T) {
	for _, test := range []struct {
		name, data, want string
	}{
		{"inherited tier", `{"roles":{"implementer":{"provider":"xai","service_tier":"priority"}}}`, "roles.implementer.service_tier는 codex provider에만 쓴다"},
		{"reviewer before maestro", `{"roles":{"maestro":{"provider":"xai","service_tier":"priority"},"reviewer":{"provider":"xai","service_tier":"priority"}}}`, "roles.reviewer.service_tier는 codex provider에만 쓴다"},
		{"paths", `{"project":{"role_contracts":"roles","path":"relative"}}`, "project.path must be an absolute path"},
		{"parallel before attempts", `{"limits":{"max_attempts":-1,"max_parallel_tasks":0}}`, "limits.max_parallel_tasks must be positive"},
		{"attempts before rounds", `{"limits":{"max_fix_rounds":0,"max_attempts":-1}}`, "limits.max_attempts must be positive"},
		{"rounds before tokens", `{"limits":{"max_total_tokens":0,"max_fix_rounds":-1}}`, "limits.max_fix_rounds must be positive"},
		{"tokens before progress", `{"limits":{"no_progress_window":0,"max_total_tokens":-1}}`, "limits.max_total_tokens must be positive"},
		{"duration before backoff", `{"limits":{"provider_backoff_initial":"0s","max_run_duration":"-1s"}}`, "limits.max_run_duration must be positive"},
		{"initial before max", `{"limits":{"provider_backoff_max":"0s","provider_backoff_initial":"-1s"}}`, "limits.provider_backoff_initial must be positive"},
		{"limits before tools", `{"tools":{"run_timeout":"0s"},"limits":{"provider_backoff_max":"-1s"}}`, "limits.provider_backoff_max must be positive"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			if err := os.WriteFile(path, []byte(test.data), 0600); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 100; i++ {
				if _, err := Load(path); err == nil || err.Error() != test.want {
					t.Fatalf("Load iteration %d: error = %v; want %q", i, err, test.want)
				}
			}
		})
	}
}

func TestConfigMissingRoleContractsUsesTheoraCheckout(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"project": map[string]string{"path": root}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs(filepath.Join("..", "..", "roles"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Project.Path != root || got.Project.RoleContracts != want {
		t.Fatalf("project = %#v; want path %q and role contracts %q", got.Project, root, want)
	}
}

func TestConfigSaveUsesPrivateFilePermissions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "theora.json")
	if err := Save(path, Default(root, filepath.Join(root, "roles"))); err != nil {
		t.Fatal(err)
	}
	// Compare native permissions with a 0600 file without assuming Unix mode bits.
	probe, err := os.CreateTemp(root, "mode-check-*")
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	want, err := probe.Stat()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode().Perm() != want.Mode().Perm() {
		t.Fatalf("config permissions = %v; private file = %v", got.Mode().Perm(), want.Mode().Perm())
	}
}

func TestConfigSaveFailureDoesNotReplaceFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "theora.json")
	want := Default(root, filepath.Join(root, "roles"))
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	bad := want
	bad.Limits.MaxAttempts = 0
	if err := Save(path, bad); err == nil {
		t.Fatal("Save accepted invalid config")
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("existing config changed: %#v, %v", got, err)
	}
	if err := Save(root, want); err == nil {
		t.Fatal("Save replaced directory")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("Save left temporary files: %v, %v", entries, err)
	}
}
