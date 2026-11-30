package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type Config struct {
	Project   Project     `json:"project"`
	Roles     Roles       `json:"roles"`
	Limits    Limits      `json:"limits"`
	Tools     Tools       `json:"tools"`
	Models    Models      `json:"models"`
	Judge     *Judge      `json:"judge,omitempty"`
	Retrieval *Retrieval  `json:"retrieval,omitempty"`
	Retro     Retro       `json:"retro"`
	Assistant *Assistant  `json:"assistant,omitempty"`
	Cache     Cache       `json:"cache"`
	Ignored   IgnoredKeys `json:"-"`
}

// IgnoredKeys holds unknown setting locations, split by the file that supplied them.
type IgnoredKeys struct {
	Home    []string
	Project []string
}

type Cache struct {
	ChatMinutes int `json:"chat_minutes"`
}

func (c Cache) validate() error {
	if c.ChatMinutes < 1 || c.ChatMinutes > 60 {
		return fmt.Errorf("cache.chat_minutes must be an integer from 1 to 60")
	}
	return nil
}

type Project struct {
	Path            string `json:"-"`
	Branch          string `json:"branch"`
	RoleContracts   string `json:"role_contracts"`
	HarnessContract string `json:"harness_contract"`
}

type Gate struct {
	Sources  *GateSources  `json:"sources,omitempty"`
	Prepare  []GatePrepare `json:"prepare,omitempty"`
	Tests    []GateTest    `json:"tests,omitempty"`
	Commands []GateCommand `json:"commands,omitempty"`
	Ignored  []string      `json:"-"`
}

type GateJUnit struct {
	Path string `json:"path"`
	Root string `json:"root,omitempty"`
}

func (j *GateJUnit) Equal(other *GateJUnit) bool {
	if j == nil || other == nil {
		return j == other
	}
	return *j == *other
}

type GateCommand struct {
	Argv       []string   `json:"argv"`
	Paths      []string   `json:"paths,omitempty"`
	JUnit      *GateJUnit `json:"junit,omitempty"`
	AfterTests bool       `json:"after_tests,omitempty"`
}

func (c GateCommand) UsesChangedFile() bool {
	return slices.Contains(c.Argv, "{changed-file}")
}

func (c GateCommand) UsesInput() bool {
	return c.UsesChangedFile() || len(c.Paths) > 0
}

func (c GateCommand) Equal(other GateCommand) bool {
	return slices.Equal(c.Argv, other.Argv) && slices.Equal(c.Paths, other.Paths) && c.JUnit.Equal(other.JUnit) && c.AfterTests == other.AfterTests
}

func (g Gate) UsesChangedFile() bool {
	return slices.ContainsFunc(g.Commands, GateCommand.UsesChangedFile)
}

func (g Gate) UsesChanges() bool {
	return len(g.Tests) > 0 || slices.ContainsFunc(g.Commands, GateCommand.UsesInput)
}

func (g Gate) CommandArgvs() [][]string {
	argvs := make([][]string, len(g.Commands))
	for i, cmd := range g.Commands {
		argvs[i] = cmd.Argv
	}
	return argvs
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
	Retro       Role `json:"retro,omitempty"`
	Checker     Role `json:"checker,omitempty"`
	Librarian   Role `json:"librarian,omitempty"`
}

type Limits struct {
	SharedPaths            []string `json:"shared_paths"`
	MaxParallelTasks       int      `json:"max_parallel_tasks"`
	CompactionPercent      int      `json:"compaction_percent"`
	HumanWait              Duration `json:"human_wait"`
	NoProgressWindow       int      `json:"no_progress_window"`
	ProviderBackoffInitial Duration `json:"provider_backoff_initial"`
	ProviderBackoffMax     Duration `json:"provider_backoff_max"`
}

type Tools struct {
	RunIdleTimeout Duration `json:"run_idle_timeout"`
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
	return Config{
		Project:   Project{Path: projectPath, Branch: "main", RoleContracts: roleContracts, HarnessContract: DefaultHarness()},
		Models:    Models{Shown: []string{}},
		Judge:     &Judge{Provider: "typesafe", Model: "jev-preview", MonthlyUSDCap: DefaultJudgeMonthlyUSDCap},
		Retrieval: &Retrieval{Method: "decision"},
		Retro:     Retro{Every: "1d", At: "09:00"},
		Cache:     Cache{ChatMinutes: 10},
		Limits: Limits{
			SharedPaths:      []string{"docs/"},
			MaxParallelTasks: 2, CompactionPercent: 50,
			NoProgressWindow:       4,
			ProviderBackoffInitial: Duration(time.Minute), ProviderBackoffMax: Duration(30 * time.Minute),
			HumanWait: Duration(20 * time.Minute),
		},
		Tools: Tools{RunIdleTimeout: Duration(30 * time.Minute)},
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
	own, err = fileio.ReadFile(abs)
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

func SecretsIn(home string) string {
	return filepath.Join(home, "secrets")
}

func SecretsDir() (string, error) {
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return SecretsIn(home), nil
}

func readConfigBytes(path string) ([]byte, error) {
	data, err := fileio.ReadFile(path)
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
	if err := ownSettings(own); err != nil {
		return Config{}, fmt.Errorf("decode config JSON: %w", err)
	}
	merged, err := mergeSettings(own, shared)
	if err != nil {
		return Config{}, fmt.Errorf("decode shared settings: %w", err)
	}
	cfg, err := parseKnown(path, merged)
	if err != nil {
		return Config{}, err
	}
	// Merged project members come from the project file alone, so its own scan keeps its document order.
	cfg.Ignored.Project = unknownKeys(own, reflect.TypeOf(projectFile{}))
	return cfg, nil
}

type projectFile struct {
	Project Project `json:"project"`
}

// A project file is one JSON object; members other than project are ignored but still follow the null rule.
func ownSettings(own []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(own))
	var fields struct {
		Project json.RawMessage `json:"project"`
	}
	if err := decoder.Decode(&fields); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("config must contain exactly one JSON object")
	}
	return rejectNull(own)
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
	return parseKnown(path, data)
}

func parseKnown(path string, data []byte) (Config, error) {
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
	roleContracts, contractsErr := contractPath(sourceCheckout(), "roles")
	cfg := Default(root, roleContracts)
	for key := range fields {
		if strings.EqualFold(key, "judge") {
			cfg.Judge = &Judge{MonthlyUSDCap: DefaultJudgeMonthlyUSDCap}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return Config{}, fmt.Errorf("config must contain exactly one JSON object")
	}
	if contractsErr != nil {
		var supplied struct {
			Project struct {
				RoleContracts   *string `json:"role_contracts"`
				HarnessContract *string `json:"harness_contract"`
			} `json:"project"`
		}
		if err := json.Unmarshal(data, &supplied); err != nil {
			return Config{}, err
		}
		if supplied.Project.RoleContracts == nil || supplied.Project.HarnessContract == nil {
			return Config{}, fmt.Errorf("resolve default contracts: %w", contractsErr)
		}
	}
	if err := inheritRoles(&cfg.Roles, fields["roles"]); err != nil {
		return Config{}, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	cfg.Ignored = splitIgnored(unknownKeys(data, reflect.TypeOf(Config{})))
	return cfg, nil
}

// A location whose first name folds to project came from the project member; the rest from the home file.
func splitIgnored(keys []string) IgnoredKeys {
	var ignored IgnoredKeys
	for _, key := range keys {
		first := key
		if i := strings.IndexAny(key, ".["); i >= 0 {
			first = key[:i]
		}
		if strings.EqualFold(first, "project") {
			ignored.Project = append(ignored.Project, key)
		} else {
			ignored.Home = append(ignored.Home, key)
		}
	}
	return ignored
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
		{"limits.human_wait", c.Limits.HumanWait},
		{"limits.provider_backoff_initial", c.Limits.ProviderBackoffInitial},
		{"limits.provider_backoff_max", c.Limits.ProviderBackoffMax},
		{"tools.run_idle_timeout", c.Tools.RunIdleTimeout},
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
	if err := validateRetrieval(c.Retrieval); err != nil {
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
	return nil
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
	if err := optionalRole(&roles.Retro, "retro", fields, roles.Reviewer); err != nil {
		return err
	}
	if err := optionalRole(&roles.Checker, "checker", fields, roles.Reviewer); err != nil {
		return err
	}
	if err := optionalRole(&roles.Librarian, "librarian", fields, roles.Reviewer); err != nil {
		return err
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
	if err := json.Unmarshal(data, (*fileRole)(role)); err != nil {
		return err
	}
	// A zero-valued explicit role must not be mistaken for an absent optional role.
	return validateRoleList(name, *role)
}
