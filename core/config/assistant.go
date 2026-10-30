package config

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Assistant struct {
	Name            string          `json:"name,omitempty"`
	Mode            string          `json:"mode"`
	Folders         []string        `json:"folders"`
	Rules           []AssistantRule `json:"rules"`
	DetectThreshold float64         `json:"detect_threshold"`
}

type AssistantRule struct {
	Kind    string   `json:"kind"`
	Target  []string `json:"target"`
	Outside bool     `json:"outside"`
	Action  string   `json:"action"`
}

func AssistantDisplayName(a *Assistant) string {
	if a != nil {
		if name := strings.TrimSpace(a.Name); name != "" {
			return name
		}
	}
	return "Theora"
}

func DefaultAssistant() *Assistant {
	a := &Assistant{Mode: "sandbox", Folders: []string{}, DetectThreshold: 0.65,
		Rules: []AssistantRule{
			{Kind: "run", Target: []string{"theora", "status"}, Outside: true, Action: "allow"},
			{Kind: "run", Target: []string{"theora", "usage"}, Outside: true, Action: "allow"},
			{Kind: "run", Target: []string{"theora", "task"}, Outside: true, Action: "ask"},
			{Kind: "run", Target: []string{"theora", "task"}, Outside: false, Action: "ask"},
		}}
	// Leaf prefixes leave flags before subcommands, aliases and unlisted operations for review.
	for _, target := range [][]string{
		{"gh", "status"},
		{"gh", "issue", "list"},
		{"gh", "issue", "view"},
		{"gh", "issue", "status"},
		{"gh", "pr", "list"},
		{"gh", "pr", "view"},
		{"gh", "pr", "status"},
		{"gh", "pr", "diff"},
		{"gh", "pr", "checks"},
		{"gh", "run", "list"},
		{"gh", "run", "view"},
		{"gh", "run", "watch"},
		{"gh", "workflow", "list"},
		{"gh", "workflow", "view"},
		{"gh", "search", "issues"},
		{"gh", "search", "prs"},
		{"gh", "search", "repos"},
		{"gh", "search", "code"},
		{"gh", "search", "commits"},
		{"gh", "repo", "view"},
		{"gh", "repo", "list"},
		{"gh", "release", "list"},
		{"gh", "release", "view"},
		{"gh", "label", "list"},
		{"gh", "extension", "list"},
		{"gh", "secret", "list"},
		{"gh", "variable", "list"},
		{"gh", "issue", "create"},
		{"gh", "issue", "comment"},
		{"gh", "issue", "edit"},
		{"gh", "issue", "close"},
		{"gh", "issue", "reopen"},
		{"gh", "pr", "create"},
		{"gh", "pr", "comment"},
		{"gh", "pr", "edit"},
		{"gh", "pr", "close"},
		{"gh", "pr", "reopen"},
		{"gh", "pr", "review"},
		{"gh", "pr", "ready"},
		{"gh", "run", "rerun"},
		{"gh", "run", "cancel"},
		{"gh", "workflow", "run"},
	} {
		for _, outside := range []bool{false, true} {
			a.Rules = append(a.Rules, AssistantRule{Kind: "run", Target: target, Outside: outside, Action: "allow"})
		}
	}
	return a
}

func validateAssistant(a *Assistant) error {
	if a == nil {
		return nil
	}
	name, err := assistantName(a.Name)
	if err != nil {
		return err
	}
	a.Name = name
	if err := ValidateAssistantScope(a.Mode, a.Folders); err != nil {
		return err
	}
	if !(a.DetectThreshold > 0 && a.DetectThreshold <= 1) {
		return fmt.Errorf("assistant.detect_threshold must be greater than 0 and at most 1")
	}
	for _, rule := range a.Rules {
		if err := validateAssistantRule(rule); err != nil {
			return err
		}
	}
	return nil
}

func assistantName(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	if strings.ContainsFunc(name, unicode.IsControl) || !utf8.ValidString(name) {
		return "", fmt.Errorf("assistant.name must not contain control characters or invalid UTF-8")
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 20 {
		return "", fmt.Errorf("assistant.name must contain 1–20 characters")
	}
	return name, nil
}

func validateAssistantRule(rule AssistantRule) error {
	switch rule.Kind {
	case "run":
		if err := validateCommands("assistant.rules.target", [][]string{rule.Target}); err != nil {
			return err
		}
	case "send":
		if len(rule.Target) != 1 || strings.TrimSpace(rule.Target[0]) == "" || strings.ContainsRune(rule.Target[0], 0) || rule.Outside {
			return fmt.Errorf("assistant send rule needs one tool name and no outside flag")
		}
	default:
		return fmt.Errorf("assistant rule kind must be run or send")
	}
	if rule.Action != "allow" && rule.Action != "ask" && rule.Action != "deny" {
		return fmt.Errorf("assistant rule action must be allow, ask or deny")
	}
	return nil
}

// Keep the callback under the write lock so publication and its effects cannot interleave.
func SaveAssistantSettings(path string, name, mode string, folders []string, threshold float64, after func(old, next *Assistant) error, revision *string) error {
	return changeAssistant(path, func(old *Assistant) (*Assistant, error) {
		if old == nil {
			old = DefaultAssistant()
		}
		next := *old
		next.Name = name
		next.Mode, next.Folders, next.DetectThreshold = mode, slices.Clone(folders), threshold
		return &next, nil
	}, after, revision)
}

func AddAssistantRule(path string, rule AssistantRule, revision *string) error {
	return changeAssistant(path, func(a *Assistant) (*Assistant, error) {
		if a == nil {
			a = DefaultAssistant()
		}
		if err := validateAssistantRule(rule); err != nil {
			return nil, err
		}
		if slices.IndexFunc(a.Rules, func(r AssistantRule) bool { return assistantRuleEqual(r, rule) }) < 0 {
			a.Rules = append(a.Rules, rule)
		}
		return a, nil
	}, nil, revision)
}

func DeleteAssistantRule(path string, rule AssistantRule, revision *string) error {
	return changeAssistant(path, func(a *Assistant) (*Assistant, error) {
		if a == nil {
			a = DefaultAssistant()
		}
		i := slices.IndexFunc(a.Rules, func(r AssistantRule) bool { return assistantRuleEqual(r, rule) })
		if i < 0 {
			return nil, fmt.Errorf("assistant rule not found")
		}
		a.Rules = slices.Delete(a.Rules, i, i+1)
		return a, nil
	}, nil, revision)
}

func assistantRuleEqual(a, b AssistantRule) bool {
	return a.Kind == b.Kind && a.Outside == b.Outside && a.Action == b.Action && slices.Equal(a.Target, b.Target)
}

func changeAssistant(path string, change func(*Assistant) (*Assistant, error), after func(*Assistant, *Assistant) error, revision *string) error {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := readConfigBytes(path)
	if err != nil {
		return err
	}
	if revision != nil && rolesRevision(data) != *revision {
		return ErrConfigChanged
	}
	cfg, err := Parse(path, data)
	if err != nil {
		return err
	}
	fields, err := configFields(data)
	if err != nil {
		return err
	}
	next, err := change(cfg.Assistant)
	if err != nil {
		return err
	}
	if err := validateAssistant(next); err != nil {
		return err
	}
	if next.Folders == nil {
		next.Folders = []string{}
	}
	if next.Rules == nil {
		next.Rules = []AssistantRule{}
	}
	fields["assistant"], err = json.Marshal(next)
	if err != nil {
		return err
	}
	published, err := writeConfig(path, rawConfig(fields))
	if err != nil {
		return err
	}
	if after != nil {
		if err := after(cfg.Assistant, next); err != nil {
			return err
		}
	}
	if revision != nil {
		*revision = published
	}
	return nil
}

func ValidateAssistantScope(mode string, folders []string) error {
	if mode != "sandbox" && mode != "unrestricted" {
		return fmt.Errorf("assistant.mode must be sandbox or unrestricted")
	}
	seen := map[string]bool{}
	for _, folder := range folders {
		key := strings.ToLower(filepath.Clean(folder))
		if !filepath.IsAbs(folder) || strings.ContainsRune(folder, 0) || seen[key] {
			return fmt.Errorf("assistant.folders must contain distinct absolute paths: %q", folder)
		}
		seen[key] = true
	}
	return nil
}
