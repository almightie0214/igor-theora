// Package config loads the single Theora configuration file.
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

// Cache is the provider cache choice from the configuration (§11.3).
type Cache struct {
	ClaudeTTL string `json:"claude_ttl"`
}

// Project is the project block. Path is never read from or written to the
// file: the location of the configuration file is the single source (§11.1).
type Project struct {
	Path            string `json:"-"`
	Branch          string `json:"branch"`
	RoleContracts   string `json:"role_contracts"`
	HarnessContract string `json:"harness_contract"`
	// Settings is the absolute directory whose theora.json supplies every key
	// outside project; empty means the project's own settings directory (§4).
	Settings string `json:"settings,omitempty"`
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
}

type Limits struct {
	SharedPaths            []string `json:"shared_paths"`
	MaxParallelTasks       int      `json:"max_parallel_tasks"`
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
		Cache:   Cache{ClaudeTTL: "1h"},
		Roles: Roles{
			Implementer: Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Reviewer:    Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Maestro:     Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
			Briefer:     Role{Provider: "codex", Model: "gpt-6.1-sol", Effort: "high"},
		},
		Limits: Limits{
			SharedPaths:      []string{"docs/"},
			MaxParallelTasks: 2, MaxAttempts: 3, MaxFixRounds: 2,
			MaxTotalTokens: 1000000, MaxRunDuration: Duration(2 * time.Hour), NoProgressWindow: 4,
			ProviderBackoffInitial: Duration(time.Minute), ProviderBackoffMax: Duration(30 * time.Minute),
		},
		Tools: Tools{RunAllow: [][]string{{"go"}, {"git", "status"}, {"git", "diff"}, {"git", "log"}}, RunTimeout: Duration(15 * time.Minute)},
	}
}

// Load infers the project from the config location and roles from this checkout.
// It reads the own file and, when that file names project.settings, the shared
// file once each and merges the two (§4).
func Load(path string) (Config, error) {
	own, shared, err := Sources(path)
	if err != nil {
		return Config{}, err
	}
	return ParseWith(path, own, shared)
}

// Sources reads one settings version: the own file's bytes and the shared
// file's bytes when the own file names a settings directory. The shared bytes
// are nil only when no shared source is named, so a named but empty source is
// not mistaken for absence. A caller that judges a change hashes these bytes
// and hands them to ParseWith, so one version is read and verified once (§4).
func Sources(path string) (own, shared []byte, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve config path: %w", err)
	}
	own, err = os.ReadFile(abs)
	if err != nil {
		return nil, nil, fmt.Errorf("read config: %w", err)
	}
	shared, err = sharedBytes(abs, own)
	if err != nil {
		return nil, nil, err
	}
	return own, shared, nil
}

// sharedBytes reads the shared settings file the own bytes name, or nil when
// they name none, a relative one, or the own directory. The file's bytes are
// returned as they are — even when empty — so the merge can refuse them as a
// settings error instead of reading absence (§11.1).
func sharedBytes(ownPath string, own []byte) ([]byte, error) {
	dir, err := settingsTarget(own)
	if err != nil || !filepath.IsAbs(dir) {
		return nil, nil
	}
	path := filepath.Join(dir, "theora.json")
	if filepath.Clean(path) == ownPath {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read shared settings: %w", err)
	}
	return data, nil
}

// SettingsDir is the directory a project's settings files live in: the
// project.settings target when the file names one, else the file's own
// directory (§4). A missing or unreadable file keeps the own directory, so a
// writer reports its own read error instead of guessing another place.
func SettingsDir(projectFile string) string {
	own := filepath.Dir(projectFile)
	data, err := os.ReadFile(projectFile)
	if err != nil {
		return own
	}
	dir, err := settingsTarget(data)
	if err != nil || !filepath.IsAbs(dir) {
		return own
	}
	return dir
}

// settingsTarget reads only project.settings from these bytes. The key is
// matched like the rest of the loader, case-insensitively (§11.1).
func settingsTarget(data []byte) (string, error) {
	var fields struct {
		Project struct {
			Settings string `json:"settings"`
		} `json:"project"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	return strings.TrimSpace(fields.Project.Settings), nil
}

// ParseWith interprets one settings version from the two files that supply it:
// own supplies the project block, and shared every other key. Own keys outside
// project are dropped as unknown, because a project that shares settings reads
// them from the shared file only. A nil shared source means the own file names
// none, which is Parse; a named source must be exactly one JSON object and is
// merged member by member, so an empty or null shared file is a settings error
// rather than a fallback to the defaults (§11.1).
func ParseWith(path string, own, shared []byte) (Config, error) {
	if shared == nil {
		return Parse(path, own)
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

// mergeSettings joins the shared members with the own project block; a shared
// project block is never read (§4). The merge copies members in document order
// and keeps every duplicate, because the loader decodes duplicates by folding
// them field by field (§11.1 duplicate objects). Compacting them into a map
// would drop values the loader accepts — a second limits object, or a second
// project object that only repeats other fields. Keys are matched
// case-insensitively like the rest of the loader, so a PROJECT block in the own
// file is kept and every spelling of it in the shared file is left out.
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

// settingsMembers copies one JSON object's top-level members in document order,
// keeping every duplicate, and reports the members keep accepts. The source must
// be one JSON object, so an empty or null shared file is refused here.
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

// Parse interprets exactly these bytes; the project path always comes from
// the location of path, and a file value for it is dropped like any unknown key.
func Parse(path string, data []byte) (Config, error) {
	data, unknown, err := knownJSON(data, reflect.TypeOf(Config{}), "")
	if err != nil {
		return Config{}, fmt.Errorf("decode config JSON: %w", err)
	}
	return parseKnown(path, data, unknown)
}

// parseKnown decodes bytes whose unknown keys are already removed.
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
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	sort.Strings(unknown)
	cfg.Unknown = unknown
	return cfg, nil
}

// DefaultRoles locates roles in the source checkout, or projectPath when no checkout is present.
func DefaultRoles(projectPath string) string {
	return rolesFromSource(projectPath, sourceCheckout())
}

func rolesFromSource(projectPath, root string) string {
	if root == "" {
		return filepath.Join(projectPath, "roles")
	}
	return filepath.Join(root, "roles")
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
	if !ok {
		return ""
	}
	return checkoutOf(source)
}

// checkoutOf drops a source path whose checkout no longer exists: an automatic
// rebuild compiles in a worktree that is removed right afterwards.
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

// Save atomically replaces path with a validated configuration, using mode 0600.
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

// SaveProject writes only the project block: a project that shares another
// project's settings reads its other keys there, so writing defaults here would
// only be dropped as unknown on every read (§4).
func SaveProject(path string, project Project) error {
	if err := (Config{Project: project}).validateProject(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct {
		Project Project `json:"project"`
	}{project}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	return saveBytes(path, data)
}

// saveBytes atomically replaces path with validated configuration bytes.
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
	if c.Project.Settings != "" && !filepath.IsAbs(c.Project.Settings) {
		return fmt.Errorf("project.settings must be an absolute path")
	}
	if strings.TrimSpace(c.Project.Branch) == "" {
		return fmt.Errorf("project.branch must not be empty")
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
	if c.Cache.ClaudeTTL != "5m" && c.Cache.ClaudeTTL != "1h" {
		return fmt.Errorf("cache.claude_ttl must be 5m or 1h")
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
