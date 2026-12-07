// Package permission evaluates conversation tool permissions.
package permission

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

type Rule struct {
	Action  string `json:"action"`
	Target  string `json:"target"`
	Effect  string `json:"effect"`
	Project string `json:"project,omitempty"`
	Locked  bool   `json:"locked,omitzero"`
	Default bool   `json:"default,omitzero"`
}

type Decision struct {
	Effect string `json:"effect"`
	Rule   *Rule  `json:"rule,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Unjudged: the ask comes only from a command line the rules cannot judge.
	Unjudged bool `json:"unjudged,omitzero"`
}

func (r *Rule) decision() Decision {
	d := Decision{Effect: r.Effect, Rule: r}
	if r.Locked && r.Effect == "ask" {
		if r.Action == "write" {
			d.Reason = "Git 설정이나 훅을 바꿀 수 있는 경로"
		} else {
			d.Reason = "Task 등록에는 승인이 필요함"
		}
	}
	return d
}

type Rules struct {
	file, profile string
	entries       []Rule
	lockPaths     map[string]string
}

func Load(home string) (*Rules, error) {
	secrets, err := config.SecretsDir()
	if err != nil {
		return nil, err
	}
	profile, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	r := &Rules{file: filepath.Join(home, "config", "permissions.json"), profile: profile, lockPaths: make(map[string]string)}
	targets := []string{filepath.Join(home, "config", "console-token"), filepath.Join(secrets, "**"), "~/.codex/auth.json", "~/.claude/.credentials.json"}
	for _, name := range config.ProfileSecrets {
		targets = append(targets, "~/"+name+"/**") // ** also matches the path itself, so files work too
	}
	for _, target := range targets {
		name := Absolute("", profile, target)
		root, tree := strings.CutSuffix(folded(name), "/**")
		if real, err := physical(filepath.FromSlash(root)); err == nil && folded(real) != root {
			if tree {
				real = filepath.Join(real, "**")
			}
			r.lockPaths[target] = real
		}
		for _, action := range []string{"read", "write"} {
			r.entries = append(r.entries, Rule{Action: action, Target: target, Effect: "deny", Locked: true})
		}
	}
	readers := filepath.Join("projects", "*", "conversations", "*", "readers", "**")
	locked := filepath.Join(home, readers)
	r.entries = append(r.entries, Rule{Action: "read", Target: locked, Effect: "deny", Locked: true})
	if real, err := physical(home); err == nil {
		r.lockPaths[locked] = filepath.Join(real, readers)
	}
	r.entries = append(r.entries, Rule{Action: "theora", Target: "task_add", Effect: "ask", Locked: true})
	for _, target := range []string{"**/.git", "**/.git/**/config", "**/.git/**/config.worktree", "**/.git/**/hooks/**"} {
		r.entries = append(r.entries, Rule{Action: "write", Target: target, Effect: "ask", Locked: true})
	}
	if err := r.loadFile(home); err != nil {
		return nil, err
	}
	return r, nil
}

func defaults(home string) []Rule {
	var rules []Rule
	add := func(action, effect string, targets ...string) {
		for _, target := range targets {
			rules = append(rules, Rule{Action: action, Target: target, Effect: effect, Default: true})
		}
	}
	add("shell", "ask", "git push", "gh", "curl", "Invoke-WebRequest", "Invoke-RestMethod", "iwr", "irm", "ssh", "scp", "npm publish")
	add("theora", "ask", "task_stop", "task_run")
	add("theora", "allow", "task_status", "task_record", "tell", "todo")
	add("mcp", "ask", "*")
	add("web", "allow", "web_search")
	add("web", "ask", "*")
	add("write", "allow", filepath.Join(home, "memory", "user.md"), filepath.Join(home, "projects", "*", "memory.md"))
	return rules
}

func (r *Rules) loadFile(home string) error {
	base := defaults(home)
	data, err := fileio.ReadFile(r.file)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(r.file), 0700); err != nil {
			return err
		}
		bytes, err := encodeRules(base)
		if err != nil {
			return err
		}
		err = fileio.WriteNewFile(r.file, bytes, 0600)
		if err == nil {
			r.entries = append(r.entries, base...)
			return nil
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		data, err = fileio.ReadFile(r.file)
	}
	if err != nil {
		return err
	}
	var saved []Rule
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	for _, rule := range saved {
		rule.Locked, rule.Default = false, true
		rule.Default = slices.Contains(base, rule)
		if err := r.append(rule); err != nil {
			return err
		}
	}
	return nil
}

func (r *Rules) List() []Rule { return slices.Clone(r.entries) }

func (r *Rules) Add(rule Rule) error {
	rule.Locked, rule.Default = false, false
	return r.append(rule)
}

func (r *Rules) append(rule Rule) error {
	if !slices.Contains([]string{"read", "write", "shell", "web", "mcp", "theora"}, rule.Action) ||
		priority(rule.Effect) == 0 || strings.TrimSpace(rule.Target) == "" {
		return errors.New("권한 규칙의 동작, 대상, 효과를 확인하세요")
	}
	if rule.Project != "" && !filepath.IsAbs(rule.Project) {
		return errors.New("규칙의 프로젝트는 절대 경로여야 합니다")
	}
	if err := rule.normalizeHost(); err != nil {
		return err
	}
	for _, lock := range r.entries {
		if lock.Locked && r.conflict(lock, rule) {
			return fmt.Errorf("잠금 규칙과 충돌합니다: %s %s", lock.Action, lock.Target)
		}
	}
	r.entries = append(r.entries, rule)
	return nil
}

func (r *Rules) Delete(index int, expected Rule) error {
	if index < 0 || index >= len(r.entries) {
		return errors.New("없는 규칙 번호입니다")
	}
	if r.entries[index].Locked {
		return errors.New("잠금 규칙은 지울 수 없습니다")
	}
	if r.entries[index] != expected {
		return errors.New("규칙이 바뀌었습니다. 목록을 다시 확인하세요")
	}
	r.entries = slices.Delete(r.entries, index, index+1)
	return nil
}

func encodeRules(entries []Rule) ([]byte, error) {
	saved := []Rule{}
	for _, rule := range entries {
		if !rule.Locked {
			rule.Default = false
			saved = append(saved, rule)
		}
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	return append(data, '\n'), err
}

func (r *Rules) Save() error {
	data, err := encodeRules(r.entries)
	if err != nil {
		return err
	}
	return fileio.WriteFile(r.file, data, 0600)
}
