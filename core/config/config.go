// Package config loads the single Theora configuration file.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Config struct {
	Project Project `json:"project"`
	Roles   Roles   `json:"roles"`
	Limits  Limits  `json:"limits"`
	Tools   Tools   `json:"tools"`
	Models  Models  `json:"models"`
	Judge   *Judge  `json:"judge,omitempty"`
	Retro   Retro   `json:"retro"`
}

type Project struct {
	Path            string `json:"path"`
	Branch          string `json:"branch"`
	ReleaseBranch   string `json:"-"`
	RoleContracts   string `json:"role_contracts"`
	HarnessContract string `json:"harness_contract"`
}

type Gate struct {
	Affected []string   `json:"affected,omitempty"`
	Commands [][]string `json:"commands"`
	Timeout  Duration   `json:"timeout"`
}

// UsesAffected reports whether the command list requests package selection.
func (g Gate) UsesAffected() bool {
	for _, argv := range g.Commands {
		for _, arg := range argv {
			if arg == "{affected}" {
				return true
			}
		}
	}
	return false
}

// Role holds the first target and the remaining ordered targets.
// Entries exposes the complete list without changing single-target callers.
type Role struct {
	Fallback      []Role `json:"-"`
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	Effort        string `json:"effort"`
	ServiceTier   string `json:"service_tier,omitempty"`
	ContextTokens int    `json:"context_tokens,omitempty"`
}

type Roles struct {
	Implementer Role            `json:"implementer"`
	Reviewer    Role            `json:"reviewer"`
	Maestro     Role            `json:"maestro"`
	Briefer     Role            `json:"briefer"`
	Designer    Role            `json:"designer"`
	Babysitter  json.RawMessage `json:"babysitter,omitempty"`
	Curator     Role            `json:"curator,omitempty"`
	Retro       Role            `json:"retro,omitempty"`
}

type Limits struct {
	SharedPaths            []string `json:"shared_paths"`
	MaxParallelTasks       int      `json:"max_parallel_tasks"`
	MaxAttempts            int      `json:"max_attempts"`
	MaxFixRounds           int      `json:"max_fix_rounds"`
	MaxTotalTokens         int      `json:"max_total_tokens"`
	MaxRunDuration         Duration `json:"max_run_duration"`
	NoProgressWindow       int      `json:"no_progress_window"`
	TickInterval           Duration `json:"tick_interval"`
	ProviderBackoffInitial Duration `json:"provider_backoff_initial"`
	ProviderBackoffMax     Duration `json:"provider_backoff_max"`
}

type Tools struct {
	RunAllow   [][]string `json:"run_allow"`
	RunTimeout Duration   `json:"run_timeout"`
}

// Duration uses Go duration strings in JSON and nanoseconds in memory.
type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("decode duration string: %w", err)
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("parse duration: %w", err)
	}
	*d = Duration(parsed)
	return nil
}

// Default returns a fresh configuration; paths are supplied by the caller.
func Default(projectPath, roleContracts string) Config {
	return Config{
		Project: Project{Path: projectPath, Branch: "main", RoleContracts: roleContracts, HarnessContract: DefaultHarness()},
		Models:  Models{Shown: []string{}},
		Retro:   Retro{Every: "1d", At: "09:00"},
		Roles: Roles{
			Implementer: Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Reviewer:    Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Maestro:     Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Briefer:     Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Designer:    Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
		},
		Limits: Limits{
			SharedPaths:      []string{"docs/"},
			MaxParallelTasks: 2, MaxAttempts: 3, MaxFixRounds: 2,
			MaxTotalTokens: 1000000, MaxRunDuration: Duration(2 * time.Hour), NoProgressWindow: 4,
			TickInterval:           Duration(60 * time.Second),
			ProviderBackoffInitial: Duration(time.Minute), ProviderBackoffMax: Duration(30 * time.Minute),
		},
		Tools: Tools{RunAllow: [][]string{{"go"}, {"git", "status"}, {"git", "diff"}, {"git", "log"}}, RunTimeout: Duration(15 * time.Minute)},
	}
}

// Load infers the project from the config location and roles from this checkout.
func Load(path string) (Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Config{}, fmt.Errorf("resolve config path: %w", err)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	return Parse(path, data)
}

// Parse interprets exactly these bytes, using path for project defaults.
func Parse(path string, data []byte) (Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Config{}, fmt.Errorf("resolve config path: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Config{}, fmt.Errorf("decode config JSON: %w", err)
	}
	if err := rejectLandGate(fields); err != nil {
		return Config{}, err
	}
	var project map[string]json.RawMessage
	if err := json.Unmarshal(fields["project"], &project); len(fields["project"]) > 0 && err != nil {
		return Config{}, err
	}
	if _, exists := project["release_branch"]; exists {
		return Config{}, fmt.Errorf("release_branch는 Goal 착륙(p2-goal-branch)으로 대체됐다: project.branch를 main으로 바꾸고 release_branch를 지운다")
	}
	if err := rejectMovedKeys(fields); err != nil {
		return Config{}, err
	}
	if err := rejectNull(data); err != nil {
		return Config{}, err
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(abs)))
	cfg := Default(root, DefaultRoles(root))
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return Config{}, fmt.Errorf("config must contain exactly one JSON object")
	}
	if err := inheritRoles(&cfg.Roles, fields["roles"]); err != nil {
		return Config{}, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func rejectLandGate(fields map[string]json.RawMessage) error {
	for key, raw := range fields {
		if !strings.EqualFold(key, "limits") {
			continue
		}
		var limits map[string]json.RawMessage
		if err := json.Unmarshal(raw, &limits); err != nil {
			return err
		}
		for key := range limits {
			if strings.EqualFold(key, "land_gate") {
				return fmt.Errorf("land_gate는 task-to-main으로 없어졌다: limits에서 지운다")
			}
		}
	}
	return nil
}

// DefaultRoles locates roles in the source checkout, or projectPath for trimmed builds.
func DefaultRoles(projectPath string) string {
	if root := sourceCheckout(); root != "" {
		return filepath.Join(root, "roles")
	}
	return filepath.Join(projectPath, "roles")
}

// DefaultHarness never substitutes the target project for the Theora checkout.
func DefaultHarness() string {
	return harnessFromSource(sourceCheckout())
}

func harnessFromSource(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Join(root, "AGENTS.md")
}

func sourceCheckout() string {
	_, source, _, ok := runtime.Caller(0)
	if ok && filepath.IsAbs(source) {
		return filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
	}
	return ""
}

// JSON null must not silently retain a default for an explicitly supplied key.
func rejectNull(data []byte) error {
	// The ignored role's payload is opaque, including nulls in old settings.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for key, raw := range fields {
		if !strings.EqualFold(key, "roles") {
			continue
		}
		var roles map[string]json.RawMessage
		if err := json.Unmarshal(raw, &roles); err != nil {
			return err
		}
		for name := range roles {
			if strings.EqualFold(name, "babysitter") {
				delete(roles, name)
			}
		}
		if roles != nil {
			fields[key], _ = json.Marshal(roles)
		}
	}
	data, _ = json.Marshal(fields)
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("decode config JSON: %w", err)
		}
		if token == nil {
			return fmt.Errorf("config values must not be null")
		}
	}
}

// Save atomically replaces path with a validated configuration, using mode 0600.
func Save(path string, cfg Config) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".theora-config-*")
	if err != nil {
		return fmt.Errorf("create config temporary file: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0600); err != nil {
		return fmt.Errorf("set config permissions: %w", err)
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync config: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close config: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

func (c Config) validateProject() error {
	for _, entry := range []struct {
		key, value string
	}{
		{"project.path", c.Project.Path},
		{"project.role_contracts", c.Project.RoleContracts},
	} {
		if !filepath.IsAbs(entry.value) {
			return fmt.Errorf("%s must be an absolute path", entry.key)
		}
	}
	if c.Project.HarnessContract != "" && !filepath.IsAbs(c.Project.HarnessContract) {
		return fmt.Errorf("project.harness_contract must be an absolute path")
	}
	if strings.TrimSpace(c.Project.Branch) == "" {
		return fmt.Errorf("project.branch must not be empty")
	}
	if c.Project.ReleaseBranch != "" {
		return fmt.Errorf("release_branch는 Goal 착륙(p2-goal-branch)으로 대체됐다: project.branch를 main으로 바꾸고 release_branch를 지운다")
	}
	return nil
}

func (c Config) validate() error {
	if err := c.validateProject(); err != nil {
		return err
	}
	if err := validateRoles(c.Roles); err != nil {
		return err
	}
	for _, entry := range []struct {
		key   string
		value int
	}{
		{"max_parallel_tasks", c.Limits.MaxParallelTasks},
		{"max_attempts", c.Limits.MaxAttempts},
		{"max_fix_rounds", c.Limits.MaxFixRounds},
		{"max_total_tokens", c.Limits.MaxTotalTokens},
		{"no_progress_window", c.Limits.NoProgressWindow},
	} {
		if entry.value <= 0 {
			return fmt.Errorf("limits.%s must be positive", entry.key)
		}
	}
	for _, entry := range []struct {
		key   string
		value Duration
	}{
		{"limits.max_run_duration", c.Limits.MaxRunDuration},
		{"limits.tick_interval", c.Limits.TickInterval},
		{"limits.provider_backoff_initial", c.Limits.ProviderBackoffInitial},
		{"limits.provider_backoff_max", c.Limits.ProviderBackoffMax},
		{"tools.run_timeout", c.Tools.RunTimeout},
	} {
		if entry.value <= 0 {
			return fmt.Errorf("%s must be positive", entry.key)
		}
	}
	if c.Limits.ProviderBackoffMax < c.Limits.ProviderBackoffInitial {
		return fmt.Errorf("limits.provider_backoff_max must be at least provider_backoff_initial")
	}
	if err := validateSharedPaths(c.Limits.SharedPaths); err != nil {
		return err
	}
	if err := validateModelSettings(c); err != nil {
		return err
	}
	if err := c.Retro.Validate(); err != nil {
		return err
	}
	return validateCommands("tools.run_allow", c.Tools.RunAllow)
}

func validateSharedPaths(paths []string) error {
	if len(paths) > 50 {
		return fmt.Errorf("limits.shared_paths: maximum 50 paths")
	}
	for i, value := range paths {
		value = strings.ReplaceAll(value, `\`, "/")
		if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, ":\x00") {
			return fmt.Errorf("limits.shared_paths[%d]: expected relative path without ..", i)
		}
		for _, part := range strings.Split(value, "/") {
			if part == ".." {
				return fmt.Errorf("limits.shared_paths[%d]: expected relative path without ..", i)
			}
		}
	}
	return nil
}

func validateCommands(key string, commands [][]string) error {
	for i, argv := range commands {
		if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
			return fmt.Errorf("%s[%d] must contain an executable", key, i)
		}
		for _, arg := range argv {
			if strings.ContainsRune(arg, 0) {
				return fmt.Errorf("%s[%d] must not contain NUL", key, i)
			}
		}
	}
	return nil
}

func inheritRoles(roles *Roles, raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
	}
	roles.Maestro = roles.Implementer
	roles.Maestro.Fallback = append([]Role(nil), roles.Implementer.Fallback...)
	if data, ok := fields["maestro"]; ok {
		if err := json.Unmarshal(data, &roles.Maestro); err != nil {
			return err
		}
	}
	if len(roles.Babysitter) > 0 {
		slog.Warn("roles.babysitter는 더 이상 쓰이지 않는다")
	}
	if err := optionalRole(&roles.Curator, "curator", fields, roles.Maestro); err != nil {
		return err
	}
	if err := optionalRole(&roles.Retro, "retro", fields, roles.Maestro); err != nil {
		return err
	}
	roles.Designer = roles.Maestro
	roles.Designer.Fallback = append([]Role(nil), roles.Maestro.Fallback...)
	if data, ok := fields["designer"]; ok {
		if err := json.Unmarshal(data, &roles.Designer); err != nil {
			return err
		}
	}
	roles.Briefer = roles.Maestro
	roles.Briefer.Fallback = append([]Role(nil), roles.Maestro.Fallback...)
	if data, ok := fields["briefer"]; ok {
		if err := json.Unmarshal(data, &roles.Briefer); err != nil {
			return err
		}
	}
	return nil
}

// optionalRole leaves an absent key off. An object inherits the parent's first
// entry key by key; an array stands alone (DESIGN 17.35-4).
func optionalRole(role *Role, name string, fields map[string]json.RawMessage, parent Role) error {
	*role = Role{}
	data, ok := fields[name]
	if !ok {
		return nil
	}
	*role = parent
	if err := json.Unmarshal(data, role); err != nil {
		return err
	}
	// An explicit key must be valid, even when all its fields are zero.
	return validateRoleList(name, *role)
}
