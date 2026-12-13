package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// pluginRules reads rules/ the way Antigravity does: rules/AGENTS.md is always on, and any other
// Markdown file applies to every conversation only when its front matter says trigger: always_on.
// The rest (model_decision, glob, manual, or no front matter) are named as parts Theora does not use.
func pluginRules(dir string) (rules, unused []string, err error) {
	entries, err := os.ReadDir(filepath.Join(dir, "rules"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.EqualFold(filepath.Ext(name), ".md") {
			continue
		}
		path := filepath.Join(dir, "rules", name)
		if strings.EqualFold(name, "AGENTS.md") {
			rules = append(rules, path)
			continue
		}
		trigger := "앞머리 없음"
		data, readErr := fileio.ReadFile(path)
		if readErr != nil {
			return rules, unused, fmt.Errorf("rules/%s: %w", name, readErr)
		}
		if fields, fmErr := frontMatter(string(data)); fmErr == nil {
			trigger = cmp.Or(fields["trigger"], "trigger 없음")
		}
		if trigger == "always_on" {
			rules = append(rules, path)
		} else {
			unused = append(unused, "규칙 "+name+"("+trigger+")")
		}
	}
	return rules, unused, err
}

// pluginHooks reads hooks/hooks.json in the Claude Code format. It returns the command lines
// that run when a conversation starts and names the hooks Theora does not run.
func pluginHooks(dir string) (start, unused []string, err error) {
	var file struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string   `json:"type"`
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	_, err = fileio.ReadJSON(filepath.Join(dir, "hooks", "hooks.json"), &file, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("hooks/hooks.json: %w", err)
	}
	for _, event := range slices.Sorted(maps.Keys(file.Hooks)) {
		for _, group := range file.Hooks[event] {
			for _, h := range group.Hooks {
				switch {
				case event != "SessionStart":
					unused = append(unused, "훅 "+event)
				case h.Type != "command" || h.Command == "" || len(h.Args) > 0:
					unused = append(unused, "훅 SessionStart("+cmpType(h.Type, len(h.Args))+")")
				case startsHere(group.Matcher):
					start = append(start, h.Command)
				}
			}
		}
	}
	return start, slices.Compact(unused), nil
}

func cmpType(kind string, args int) string {
	if args > 0 {
		return "args"
	}
	return kind
}

// startsHere tells whether a SessionStart matcher covers a new conversation, which Claude Code calls startup.
func startsHere(matcher string) bool {
	if matcher == "" || matcher == "*" {
		return true
	}
	re, err := regexp.Compile("^(?:" + matcher + ")$")
	return err == nil && re.MatchString("startup")
}

// Usable tells a plugin that gives conversations something: a skill, a rule or a start hook.
func (p Plugin) Usable() bool { return len(p.Skills)+len(p.Rules)+len(p.StartHooks) > 0 }
