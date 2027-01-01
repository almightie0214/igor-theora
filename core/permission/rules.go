// Package permission evaluates conversation tool permissions.
package permission

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type Rule struct {
	Action  string `json:"action"`
	Target  string `json:"target"`
	Effect  string `json:"effect"`
	Project string `json:"project,omitempty"`
	Locked  bool   `json:"locked,omitzero"`
	Default bool   `json:"default,omitzero"`
}

// Same reports whether both rule the same thing, wherever each came from.
func (r Rule) Same(other Rule) bool {
	r.Locked, r.Default, other.Locked, other.Default = false, false, false, false
	return r == other
}

type Decision struct {
	Effect  string
	Rule    *Rule
	Reason  error
	Outside bool
	Path    string
	// Fixed is an ask the person answers each time: a rule Theora locks asks, or the path may lead elsewhere next time.
	Fixed bool
}

func (r *Rule) decision() Decision {
	d := Decision{Effect: r.Effect, Rule: r, Fixed: r.Locked}
	if r.Locked && r.Effect == "ask" {
		switch {
		case r.Target == "schedule_add":
			d.Reason = lang.Errorf("예약을 만드는 데는 승인이 필요함")
		case r.Action != "write":
			d.Reason = lang.Errorf("Task 등록에는 승인이 필요함")
		case strings.HasPrefix(r.Target, gitTarget):
			d.Reason = lang.Errorf("Git 설정이나 훅을 바꿀 수 있는 경로")
		default:
			d.Reason = lang.Errorf("켜 두면 다음 대화부터 모델이 따르는 글과 명령")
		}
	}
	return d
}

type InvalidRule struct {
	Entry  int             `json:"entry"`
	Raw    json.RawMessage `json:"raw"`
	Reason error           `json:"-"`
}

type Rules struct {
	Invalid             []InvalidRule
	file, profile, home string
	entries             []Rule
	lockPaths           map[string]string
}

// gitTarget is the Git folder of any project.
const gitTarget = "**/.git"

func Load(home, profile string) (*Rules, error) {
	secrets, err := config.SecretsDir(profile)
	if err != nil {
		return nil, err
	}
	r := &Rules{home: home, file: filepath.Join(home, "config", "permissions.json"), profile: profile, lockPaths: make(map[string]string)}
	lock := func(effect, target string, actions ...string) {
		if real := realTarget(Absolute("", profile, target)); real != "" {
			r.lockPaths[target] = real
		}
		for _, action := range actions {
			r.entries = append(r.entries, Rule{Action: action, Target: target, Effect: effect, Locked: true})
		}
	}
	secret := []string{filepath.Join(home, "data", "sandbox-parent.id"), filepath.Join(home, "data", "sandbox-records", "**"), filepath.Join(home, "archive", "**"), filepath.Join(home, "config", "console-token"), filepath.Join(secrets, "**"), "~/.codex/auth.json", "~/.claude/.credentials.json"}
	for _, name := range config.ProfileSecrets {
		secret = append(secret, "~/"+name+"/**") // ** also matches the path itself, so files work too
	}
	for _, target := range secret {
		lock("deny", target, "read", "write")
	}
	state, err := fileio.SandboxStateParent()
	if err != nil {
		return nil, err
	}
	lock("deny", filepath.Join(state, "**"), "write")
	for _, place := range config.OwnPlaces(home) {
		lock("deny", place, "write")
	}
	for _, kind := range []config.ItemKind{config.SkillKind, config.PluginKind} {
		lock("ask", filepath.Join(kind.Dir(home), "**"), "write")
	}
	for _, tool := range []string{"task_add", "schedule_add"} {
		r.entries = append(r.entries, Rule{Action: "theora", Target: tool, Effect: "ask", Locked: true})
	}
	r.entries = append(r.entries, Rule{Action: "write", Target: gitTarget, Effect: "ask", Locked: true})
	for _, entry := range gitEntries {
		r.entries = append(r.entries, Rule{Action: "write", Target: gitTarget + "/**/" + entry, Effect: "ask", Locked: true})
	}
	if err := r.loadFile(); err != nil {
		return nil, err
	}
	return r, nil
}

// realTarget gives the target's own place when a link leads to its folder, and nothing otherwise.
func realTarget(target string) string {
	folder, _, _ := strings.Cut(target, string(filepath.Separator)+"*")
	real, err := physical(folder)
	if err != nil || folded(real) == folded(folder) {
		return ""
	}
	return real + strings.TrimPrefix(target, folder)
}

func defaults() []Rule {
	var rules []Rule
	add := func(action, effect string, targets ...string) {
		for _, target := range targets {
			rules = append(rules, Rule{Action: action, Target: target, Effect: effect, Default: true})
		}
	}
	add("theora", "ask", "task_stop", "task_run")
	add("theora", "allow", "task_status", "task_record", "tell", "todo")
	add("web", "allow", "web_search", "registry.npmjs.org", "proxy.golang.org", "sum.golang.org", "pypi.org", "files.pythonhosted.org", "crates.io", "static.crates.io", "index.crates.io", "github.com", "codeload.github.com", "objects.githubusercontent.com")
	add("web", "ask", "*")
	return rules
}

func (r *Rules) loadFile() error {
	base := defaults()
	var saved []json.RawMessage
	_, err := fileio.ReadJSON(r.file, &saved, false)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(r.file), 0700); err != nil {
			return err
		}
		bytes, encodeErr := encodeRules(base, nil)
		if encodeErr != nil {
			return encodeErr
		}
		created, writeErr := fileio.WriteNewFile(r.file, bytes, 0600)
		if writeErr != nil {
			return writeErr
		}
		if created {
			r.entries = append(r.entries, base...)
			return nil
		}
		_, err = fileio.ReadJSON(r.file, &saved, false)
	}
	if err != nil {
		return err
	}
	for i, raw := range saved {
		var rule Rule
		err := json.Unmarshal(raw, &rule)
		if err == nil {
			rule.Locked, rule.Default = false, true
			rule.Default = slices.Contains(base, rule)
			err = r.append(rule)
		}
		if err != nil {
			r.Invalid = append(r.Invalid, InvalidRule{i + 1, raw, err})
		}
	}
	return nil
}

func (r *Rules) List() []Rule { return slices.Clone(r.entries) }

func (r *Rules) Add(rule Rule) error {
	rule.Locked, rule.Default = false, false
	return r.append(rule)
}

// tooWide refuses what a rule cannot let through once and for all.
func (r Rule) tooWide() error {
	switch {
	case r.Action == "mcp" && r.Effect != "deny":
		return lang.Errorf("MCP는 거부 규칙만 저장할 수 있습니다")
	case r.Action == "computer" && r.Effect != "deny":
		return lang.Errorf("PC의 앱은 거부 규칙만 저장할 수 있습니다")
	case r.Action == "write" && r.Effect == "allow":
		return lang.Errorf("쓰기 허용은 저장할 수 없습니다")
	case r.Action == "theora" && r.Target == "git_push" && r.Effect == "allow":
		return lang.Errorf("git_push 허용은 저장할 수 없습니다")
	}
	return nil
}

func (r *Rules) append(rule Rule) error {
	if !slices.Contains([]string{"read", "write", "web", "mcp", "computer", "theora"}, rule.Action) ||
		priority(rule.Effect) == 0 || strings.TrimSpace(rule.Target) == "" {
		return lang.Errorf("권한 규칙의 동작, 대상, 효과를 확인하세요")
	}
	if err := rule.tooWide(); err != nil {
		return err
	}
	if rule.Project != "" && !filepath.IsAbs(rule.Project) {
		return lang.Errorf("규칙의 프로젝트는 절대 경로여야 합니다")
	}
	if err := rule.normalizeHost(); err != nil {
		return err
	}
	for _, lock := range r.entries {
		if lock.Locked && r.conflict(lock, rule) {
			return lang.Errorf("잠금 규칙과 충돌합니다: %s %s", lock.Action, lock.Target)
		}
	}
	r.entries = append(r.entries, rule)
	return nil
}

func (r *Rules) Delete(index int, expected Rule) error {
	if index < 0 || index >= len(r.entries) {
		return lang.Errorf("없는 규칙 번호입니다")
	}
	if r.entries[index].Locked {
		return lang.Errorf("잠금 규칙은 지울 수 없습니다")
	}
	if r.entries[index] != expected {
		return lang.Errorf("규칙이 바뀌었습니다. 목록을 다시 확인하세요")
	}
	entry := 1
	for _, rule := range r.entries[:index] {
		if !rule.Locked {
			entry++
		}
	}
	for i, invalid := range r.Invalid {
		if invalid.Entry <= entry {
			entry++
		} else {
			r.Invalid[i].Entry--
		}
	}
	r.entries = slices.Delete(r.entries, index, index+1)
	return nil
}

func encodeRules(entries []Rule, invalid []InvalidRule) ([]byte, error) {
	saved := []any{}
	for _, rule := range entries {
		if !rule.Locked {
			rule.Default = false
			saved = append(saved, rule)
		}
	}
	for _, row := range invalid {
		saved = slices.Insert(saved, row.Entry-1, any(row.Raw))
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	return append(data, '\n'), err
}

func (r *Rules) Save() error {
	data, err := encodeRules(r.entries, r.Invalid)
	if err != nil {
		return err
	}
	return fileio.WriteFile(r.file, data, 0600)
}
