package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"time"
)

type Config struct {
	Project   Project    `json:"project"`
	Roles     Roles      `json:"roles"`
	Limits    Limits     `json:"limits"`
	Tools     Tools      `json:"tools"`
	Models    Models     `json:"models"`
	Judge     *Judge     `json:"judge,omitempty"`
	Retro     Retro      `json:"retro"`
	Assistant *Assistant `json:"assistant,omitempty"`
	Cache     Cache      `json:"cache"`
	Unknown   []string   `json:"-"`
}

type Cache struct {
	KeepAlive   map[string]bool `json:"keep_alive"`
	ChatMinutes int             `json:"chat_minutes"`
}

func (c Cache) Enabled(provider string) bool {
	if enabled, ok := c.KeepAlive[provider]; ok {
		return enabled
	}
	return provider == "claude"
}

func (c Cache) validate() error {
	if c.ChatMinutes < 1 || c.ChatMinutes > 60 {
		return fmt.Errorf("cache.chat_minutes must be an integer from 1 to 60")
	}
	return c.validateKeepAlive()
}

func (c Cache) validateKeepAlive() error {
	for provider := range c.KeepAlive {
		known := false
		for _, id := range Providers {
			known = known || provider == id
		}
		if !known {
			return fmt.Errorf("cache.keep_alive: unknown provider %q", provider)
		}
	}
	return nil
}

type Project struct {
	Path            string `json:"-"`
	Branch          string `json:"branch"`
	Landing         string `json:"landing,omitempty"`
	RoleContracts   string `json:"role_contracts"`
	HarnessContract string `json:"harness_contract"`
}

type Gate struct {
	Affected []string   `json:"affected,omitempty"`
	Commands [][]string `json:"commands"`
	Timeout  Duration   `json:"timeout"`
}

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

type Role struct {
	Fallback    []Role `json:"-"`
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	ServiceTier string `json:"service_tier,omitempty"`
}

type Roles struct {
	Implementer Role `json:"implementer"`
	Reviewer    Role `json:"reviewer"`
	Maestro     Role `json:"maestro"`
	Briefer     Role `json:"briefer"`
	Curator     Role `json:"curator,omitempty"`
	Retro       Role `json:"retro,omitempty"`
	Checker     Role `json:"checker,omitempty"`
}

type Limits struct {
	SharedPaths            []string `json:"shared_paths"`
	MaxParallelTasks       int      `json:"max_parallel_tasks"`
	CompactionPercent      int      `json:"compaction_percent"`
	MaxAttempts            int      `json:"max_attempts"`
	MaxFixRounds           int      `json:"max_fix_rounds"`
	MaxTotalTokens         int      `json:"max_total_tokens"`
	MaxRunDuration         Duration `json:"max_run_duration"`
	NoProgressWindow       int      `json:"no_progress_window"`
	ProviderBackoffInitial Duration `json:"provider_backoff_initial"`
	ProviderBackoffMax     Duration `json:"provider_backoff_max"`
}

type Tools struct {
	RunAllow   [][]string `json:"run_allow"`
	RunTimeout Duration   `json:"run_timeout"`
}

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

func Default(projectPath, roleContracts string) Config {
	cache := Cache{KeepAlive: make(map[string]bool, len(Providers)), ChatMinutes: 10}
	for _, provider := range Providers {
		cache.KeepAlive[provider] = provider == "claude"
	}
	return Config{
		Project: Project{Path: projectPath, Branch: "main", Landing: "push", RoleContracts: roleContracts, HarnessContract: DefaultHarness()},
		Models:  Models{Shown: []string{}},
		Retro:   Retro{Every: "1d", At: "09:00"},
		Cache:   cache,
		Roles: Roles{
			Implementer: Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Reviewer:    Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Maestro:     Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Briefer:     Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
		},
		Limits: Limits{
			SharedPaths:      []string{"docs/"},
			MaxParallelTasks: 2, CompactionPercent: 50, MaxAttempts: 3, MaxFixRounds: 2,
			MaxTotalTokens: 1000000, MaxRunDuration: Duration(2 * time.Hour), NoProgressWindow: 4,
			ProviderBackoffInitial: Duration(time.Minute), ProviderBackoffMax: Duration(30 * time.Minute),
		},
		Tools: Tools{RunAllow: [][]string{{"go"}, {"git", "status"}, {"git", "diff"}, {"git", "log"}}, RunTimeout: Duration(15 * time.Minute)},
	}
}

func Load(path string) (Config, error) {
	own, shared, err := Sources(path)
	if err != nil {
		return Config{}, err
	}
	return ParseWith(path, own, shared)
}

// Reload callers hash and parse these same bytes to avoid verifying a different version.
func Sources(path string) (own, shared []byte, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve config path: %w", err)
	}
	own, err = os.ReadFile(abs)
	if err != nil {
		return nil, nil, fmt.Errorf("read config: %w", err)
	}
	dir, err := SettingsDir()
	if err != nil {
		return nil, nil, err
	}
	shared, err = readConfigBytes(filepath.Join(dir, "theora.json"))
	if err != nil {
		return nil, nil, err
	}
	return own, shared, nil
}

func HomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate Theora home: %w", err)
	}
	return filepath.Join(home, ".theora"), nil
}

func SettingsDir() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "config"), nil
}

func readConfigBytes(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return []byte("{}"), nil
	}
	return data, err
}

// Only nil denotes absence; an empty home source must fail rather than use defaults.
func ParseWith(path string, own, shared []byte) (Config, error) {
	if shared == nil {
		shared = []byte("{}")
	}
	ownData, dropped, err := knownJSON(own, reflect.TypeOf(struct{ Project Project }{}), "")
	if err != nil {
		return Config{}, fmt.Errorf("decode config JSON: %w", err)
	}
	sharedData, unknown, err := knownJSON(shared, reflect.TypeOf(Config{}), "")
	if err != nil {
		return Config{}, fmt.Errorf("decode shared settings: %w", err)
	}
	merged, err := mergeSettings(ownData, sharedData)
	if err != nil {
		return Config{}, fmt.Errorf("decode shared settings: %w", err)
	}
	return parseKnown(path, merged, append(dropped, unknown...))
}

// A map would discard duplicate members that the loader folds field by field.
// Preserve their order so merging does not lose accepted values.
func mergeSettings(own, shared []byte) ([]byte, error) {
	members, err := settingsMembers(shared, func(key string) bool {
		return !strings.EqualFold(key, "project")
	})
	if err != nil {
		return nil, err
	}
	ownMembers, err := settingsMembers(own, func(key string) bool {
		return strings.EqualFold(key, "project")
	})
	if err != nil {
		return nil, err
	}
	members = append(members, ownMembers...)
	return append(append([]byte{'{'}, bytes.Join(members, []byte(","))...), '}'), nil
}

func settingsMembers(data []byte, keep func(string) bool) ([][]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil {
		return nil, err
	} else if token != json.Delim('{') {
		return nil, fmt.Errorf("settings must be a JSON object")
	}
	members := [][]byte{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("settings must be a JSON object")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if !keep(key) {
			continue
		}
		label, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		members = append(members, append(append(label, ':'), value...))
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("settings must contain exactly one JSON object")
	}
	return members, nil
}

func Parse(path string, data []byte) (Config, error) {
	data, unknown, err := knownJSON(data, reflect.TypeOf(Config{}), "")
	if err != nil {
		return Config{}, fmt.Errorf("decode config JSON: %w", err)
	}
	return parseKnown(path, data, unknown)
}

func parseKnown(path string, data []byte, unknown []string) (Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Config{}, fmt.Errorf("resolve config path: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Config{}, fmt.Errorf("decode config JSON: %w", err)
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
	if cfg.Project.Landing == "" {
		cfg.Project.Landing = "push"
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	sort.Strings(unknown)
	cfg.Unknown = unknown
	return cfg, nil
}

func DefaultRoles(projectPath string) string {
	return rolesFromSource(projectPath, sourceCheckout())
}

func rolesFromSource(projectPath, root string) string {
	if root == "" {
		return filepath.Join(projectPath, "roles")
	}
	return filepath.Join(root, "roles")
}

// The target project's AGENTS.md is not Theora's harness contract.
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
	if !ok {
		return ""
	}
	return checkoutOf(source)
}

// Without the compile-time source tree the defaults are empty or project-relative.
func checkoutOf(source string) string {
	if !filepath.IsAbs(source) {
		return ""
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return ""
	}
	return root
}

// JSON null must not silently retain a default for an explicitly supplied key.
func rejectNull(data []byte) error {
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

func Save(path string, cfg Config) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	return saveBytes(path, data)
}

// Project files carry no installation-wide settings.
func SaveProject(path string, project Project) error {
	if err := (Config{Project: project}).validateProject(); err != nil {
		return err
	}
	if project.Landing == "push" {
		project.Landing = ""
	}
	data, err := json.MarshalIndent(struct {
		Project Project `json:"project"`
	}{project}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	return saveBytes(path, data)
}

func saveBytes(path string, data []byte) error {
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
	if !filepath.IsAbs(c.Project.RoleContracts) {
		return fmt.Errorf("project.role_contracts must be an absolute path")
	}
	if c.Project.HarnessContract != "" && !filepath.IsAbs(c.Project.HarnessContract) {
		return fmt.Errorf("project.harness_contract must be an absolute path")
	}
	if strings.TrimSpace(c.Project.Branch) == "" {
		return fmt.Errorf("project.branch must not be empty")
	}
	if c.Project.Landing != "" && c.Project.Landing != "push" && c.Project.Landing != "pr" {
		return fmt.Errorf("project.landing must be push or pr")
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
		{"limits.provider_backoff_initial", c.Limits.ProviderBackoffInitial},
		{"limits.provider_backoff_max", c.Limits.ProviderBackoffMax},
		{"tools.run_timeout", c.Tools.RunTimeout},
	} {
		if entry.value <= 0 {
			return fmt.Errorf("%s must be positive", entry.key)
		}
	}
	if err := validateCompactionPercent(c.Limits.CompactionPercent); err != nil {
		return err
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
	if err := validateAssistant(c.Assistant); err != nil {
		return err
	}
	if err := c.Cache.validate(); err != nil {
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
	if err := optionalRole(&roles.Curator, "curator", fields, roles.Maestro); err != nil {
		return err
	}
	if err := optionalRole(&roles.Retro, "retro", fields, roles.Maestro); err != nil {
		return err
	}
	if err := optionalRole(&roles.Checker, "checker", fields, roles.Maestro); err != nil {
		return err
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
	// A zero-valued explicit role must not be mistaken for an absent optional role.
	return validateRoleList(name, *role)
}
