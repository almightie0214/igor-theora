package config

import (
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

// pluginRules are the Markdown files under rules/ that apply to every conversation while the plugin is on.
func pluginRules(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "rules"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var rules []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".md") {
			rules = append(rules, filepath.Join(dir, "rules", e.Name()))
		}
	}
	return rules, err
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
