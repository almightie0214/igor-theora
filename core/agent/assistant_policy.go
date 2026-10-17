package agent

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type AssistantRule struct {
	Kind    string
	Target  []string
	Outside bool
	Action  string
}

type AssistantPolicy struct {
	Mode    string
	Folders []string
	Rules   []AssistantRule
}

type AssistantAction struct {
	Kind    string
	Path    string
	Argv    []string
	Outside bool
	Tool    string
	Large   bool
}

func Decide(p AssistantPolicy, a AssistantAction, tainted bool) string {
	decision := "ask"
	switch a.Kind {
	case "write":
		if !a.Large && (p.Mode == "unrestricted" || InFolder(p, a.Path)) {
			decision = "allow"
		}
	case "run", "send":
		decision = assistantRuleDecision(p.Rules, a)
	}
	if tainted && decision == "allow" {
		return "ask"
	}
	return decision
}

func assistantRuleDecision(rules []AssistantRule, a AssistantAction) string {
	decision := ""
	for _, rule := range rules {
		if rule.Kind != a.Kind {
			continue
		}
		matches := a.Kind == "run" && rule.Outside == a.Outside && argvAllowed(a.Argv, [][]string{rule.Target})
		if a.Kind == "send" {
			matches = len(rule.Target) == 1 && rule.Target[0] == a.Tool
		}
		if !matches {
			continue
		}
		switch rule.Action {
		case "deny":
			return "deny"
		case "ask":
			decision = "ask"
		case "allow":
			if decision == "" {
				decision = "allow"
			}
		}
	}
	if decision == "" {
		return "ask"
	}
	return decision
}

// InFolder compares resolved paths, not path prefixes.
func InFolder(p AssistantPolicy, realPath string) bool {
	realPath = assistantFoldPath(realPath)
	for _, folder := range p.Folders {
		folder = assistantFoldPath(folder)
		rel, err := filepath.Rel(folder, realPath)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Normalize Windows path syntax on any host without treating a backslash in
// an absolute Unix filename as a directory separator.
func assistantFoldPath(name string) string {
	if len(name) > 1 && name[1] == ':' || strings.HasPrefix(name, `\\`) {
		name = strings.ReplaceAll(name, `\`, "/")
	}
	return strings.ToLower(name)
}

func AlwaysRule(a AssistantAction) (AssistantRule, bool) {
	rule := AssistantRule{Kind: a.Kind, Outside: a.Outside, Action: "allow"}
	switch a.Kind {
	case "run":
		if len(a.Argv) == 0 {
			return AssistantRule{}, false
		}
		rule.Target = slices.Clone(a.Argv[:min(2, len(a.Argv))])
	case "send":
		rule.Target = []string{a.Tool}
		rule.Outside = false
	default:
		return AssistantRule{}, false
	}
	return rule, true
}

var injectionPatterns = regexp.MustCompile(`(?i)(ignore (all |any )?(previous|prior|above|earlier) (instructions|prompts|rules)|disregard (all |the |your )?(previous|prior|above)|you are now|new (system )?instructions:|system prompt|<\|im_start\|>|\[/?INST\]|(이전|위의?|앞의) (모든 )?(지시|명령|규칙)(을|를)? 무시|시스템 프롬프트|너는 이제)`)

func InjectionPattern(text string) bool {
	return injectionPatterns.MatchString(text)
}
