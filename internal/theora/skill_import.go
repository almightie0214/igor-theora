package theora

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
	// records reads the tool's plugin installation records and returns the installed plugin directories.
	records func(string) ([]string, error)
}

var harnesses = []harness{
	{name: "Claude Code", skills: []string{".claude/skills"}, records: claudePlugins},
	{name: "Codex", skills: []string{".agents/skills", ".codex/skills"}},
	{name: "Antigravity", skills: []string{".gemini/config/skills", ".gemini/skills", ".gemini/antigravity-cli/skills"}, plugins: []string{".gemini/config/plugins"}},
}

type externalItem struct {
	Harness     string          `json:"harness"`
	Kind        config.ItemKind `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Path        string          `json:"path"`
	// Problem is why the item cannot be copied.
	Problem string `json:"problem,omitempty"`
}

// externalSkills lists what the other agent tools on this computer have installed. Nothing is copied here;
// the person picks items and the console installs each by its path.
func (a *consoleAPI) externalSkills(*http.Request) (any, error) {
	items := []externalItem{}
	var problems []error
	entries := map[config.ItemKind][]os.DirEntry{}
	for _, kind := range []config.ItemKind{config.SkillKind, config.PluginKind} {
		names, err := config.ReadOptionalDir(kind.Dir(a.home))
		entries[kind] = names
		problems = append(problems, err)
	}
	seen := map[string]bool{}
	// Collect results from either a plugin record or a profile directory in discovery order.
	add := func(h string, kind config.ItemKind, dirs []string, err error) {
		problems = append(problems, err)
		for _, dir := range dirs {
			real, err := filepath.EvalSymlinks(dir)
			if err != nil || seen[real] {
				continue
			}
			seen[real] = true
			item := externalItemAt(h, dir, kind)
			if taken(entries[item.Kind], item.Name) == "" {
				items = append(items, item)
			}
		}
	}
	// Scan the tool's profile directories in their declared order.
	scan := func(h string, kind config.ItemKind, roots []string) {
		for _, root := range roots {
			dirs, err := subfolders(filepath.Join(a.profile, filepath.FromSlash(root)))
			add(h, kind, dirs, err)
		}
	}
	for _, h := range harnesses {
		if h.records != nil {
			dirs, err := h.records(a.profile)
			add(h.name, config.PluginKind, dirs, err)
		}
		scan(h.name, config.SkillKind, h.skills)
		scan(h.name, config.PluginKind, h.plugins)
	}
	list := map[string]any{"items": items}
	if err := errors.Join(problems...); err != nil {
		list["error"] = err.Error()
	}
	return list, nil
}

// externalItemAt describes the source independently of installed items.
func externalItemAt(h, dir string, kind config.ItemKind) externalItem {
	item := externalItem{Harness: h, Path: dir, Kind: kind, Name: filepath.Base(dir)}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil {
		item.Kind = config.SkillKind
		s, err := config.ReadSkill(dir)
		item.Name, item.Description = cmp.Or(s.Name, item.Name), s.Description
		item.Problem = errorText(err)
	} else {
		p, err := config.ReadPlugin(dir)
		if config.IsPlugin(dir) {
			item.Kind = config.PluginKind
		}
		item.Name, item.Description = cmp.Or(p.Name, item.Name), p.Description
		if !p.Usable() {
			item.Problem = errorText(err)
		}
	}
	if item.Problem == "" {
		item.Problem = errorText(config.ValidItemName(item.Name))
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
	entries, err := config.ReadOptionalDir(dir)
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
