package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
)

// harness is another agent tool whose skills and plugins the console offers to copy.
// Paths are under the user profile.
type harness struct {
	name            string
	skills, plugins []string
}

var harnesses = []harness{
	{name: "Claude Code", skills: []string{".claude/skills"}},
	{name: "Codex", skills: []string{".agents/skills", ".codex/skills"}},
	{name: "Antigravity", skills: []string{".gemini/config/skills", ".gemini/skills", ".gemini/antigravity-cli/skills"}, plugins: []string{".gemini/config/plugins"}},
}

type externalItem struct {
	Harness     string `json:"harness"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	// Problem is why the item cannot be copied, such as a name already installed.
	Problem string `json:"problem,omitempty"`
}

// externalSkills lists what the other agent tools on this computer have installed. Nothing is copied here;
// the person picks items and the console installs each by its path.
func (a *consoleAPI) externalSkills(*http.Request) (any, error) {
	items := []externalItem{}
	var problems []error
	seen := map[string]bool{}
	add := func(h, dir string) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil || seen[real] {
			return
		}
		seen[real] = true
		items = append(items, a.externalItem(h, dir))
	}
	for _, h := range harnesses {
		for _, root := range h.skills {
			dirs, err := subfolders(filepath.Join(a.profile, filepath.FromSlash(root)))
			problems = append(problems, err)
			for _, dir := range dirs {
				add(h.name, dir)
			}
		}
		for _, root := range h.plugins {
			dirs, err := subfolders(filepath.Join(a.profile, filepath.FromSlash(root)))
			problems = append(problems, err)
			for _, dir := range dirs {
				add(h.name, dir)
			}
		}
	}
	dirs, err := claudePlugins(a.profile)
	for _, dir := range dirs {
		add("Claude Code", dir)
	}
	list := map[string]any{"items": items}
	if err := errors.Join(append(problems, err)...); err != nil {
		list["error"] = err.Error()
	}
	return list, nil
}

func (a *consoleAPI) externalItem(h, dir string) externalItem {
	item := externalItem{Harness: h, Path: dir, Kind: "skill", Name: filepath.Base(dir)}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil {
		s, err := config.ReadSkill(dir)
		item.Name, item.Description = cmp.Or(s.Name, item.Name), s.Description
		item.Problem = errorText(err)
	} else {
		p, err := config.ReadPlugin(dir)
		item.Kind, item.Name, item.Description = "plugin", cmp.Or(p.Name, item.Name), p.Description
		if len(p.Skills) == 0 {
			item.Problem = errorText(err)
		}
	}
	parent := config.SkillsDir(a.home)
	if item.Kind == "plugin" {
		parent = config.PluginsDir(a.home)
	}
	if item.Problem == "" {
		if err := config.ValidItemName(item.Name); err != nil {
			item.Problem = err.Error()
		} else if err := taken(parent, item.Name); err != nil {
			item.Problem = "이미 설치됨"
		}
	}
	return item
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// subfolders lists the folders, or links to folders, directly in dir. Dot folders hold a tool's own
// built-in items, such as Codex's .system.
func subfolders(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var dirs []string
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if info, err := os.Stat(path); err == nil && info.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, path)
		}
	}
	return dirs, err
}

// claudePlugins reads the install folders Claude Code records for its plugins. Its marketplace
// folders also hold plugins that were never installed, so they are not scanned.
func claudePlugins(profile string) ([]string, error) {
	path := filepath.Join(profile, ".claude", "plugins", "installed_plugins.json")
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var doc any
	if err == nil {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil {
		return nil, fmt.Errorf("Claude Code 플러그인 목록을 읽지 못함 (%s): %w", path, err)
	}
	var dirs []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if path, ok := v["installPath"].(string); ok && filepath.IsAbs(path) && !slices.Contains(dirs, path) {
				dirs = append(dirs, path)
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(doc)
	slices.Sort(dirs)
	return dirs, nil
}
