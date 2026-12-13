package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Skill is one SKILL.md the conversation assistant may read when a task matches its description.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Path is the SKILL.md file.
	Path string `json:"path"`
}

// InstalledSkill is a folder under the home's skills; Err says why it cannot be used.
type InstalledSkill struct {
	Skill
	Err string `json:"error,omitempty"`
}

// Plugin is a folder under the home's plugins that bundles skills.
type Plugin struct {
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Dir         string  `json:"dir"`
	On          bool    `json:"on"`
	Skills      []Skill `json:"skills"`
	// Rules are files whose text every conversation gets while the plugin is on.
	Rules []string `json:"rules,omitempty"`
	// StartHooks are command lines run when a conversation starts; what they print joins its first input.
	StartHooks []string `json:"start_hooks,omitempty"`
	// Unused names the parts Theora does not load, such as MCP servers or hooks of other events.
	Unused []string `json:"unused,omitempty"`
	Err    string   `json:"error,omitempty"`
}

func SkillsDir(home string) string  { return filepath.Join(home, "skills") }
func PluginsDir(home string) string { return filepath.Join(home, "plugins") }

// PluginsFile lists the plugins the person turned off; every other installed plugin is on.
func PluginsFile(home string) string { return filepath.Join(home, "config", "plugins.json") }

var itemName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidItemName is the rule for skill and plugin names, which are also their folder names.
func ValidItemName(name string) error {
	if !itemName.MatchString(name) {
		return fmt.Errorf("이름은 영문·숫자·. _ -로 64자까지, 영문이나 숫자로 시작: %q", name)
	}
	return nil
}

// LoadSkills reads the installed skills and plugins. A broken entry carries its problem
// and the rest stay usable; err is only for a list that cannot be read at all.
func LoadSkills(home string) ([]InstalledSkill, []Plugin, error) {
	off, err := PluginsOff(home)
	var skills []InstalledSkill
	names, listErr := folders(SkillsDir(home))
	for _, name := range names {
		s, err := ReadSkill(filepath.Join(SkillsDir(home), name))
		s.Name = name
		skills = append(skills, InstalledSkill{Skill: s, Err: errorText(err)})
	}
	var plugins []Plugin
	names, pluginErr := folders(PluginsDir(home))
	for _, name := range names {
		p, err := ReadPlugin(filepath.Join(PluginsDir(home), name))
		p.Name, p.On, p.Err = name, !slices.Contains(off, name), errorText(err)
		plugins = append(plugins, p)
	}
	return skills, plugins, errors.Join(err, listErr, pluginErr)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func folders(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	return names, err
}

// PluginsOff reads the names of the plugins turned off.
func PluginsOff(home string) ([]string, error) {
	var file struct {
		Off []string `json:"off"`
	}
	_, err := fileio.ReadJSON(PluginsFile(home), &file, true)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return file.Off, err
}

// SavePluginsOff writes the plugins turned off; with none left it removes the file.
func SavePluginsOff(home string, off []string) error {
	path := PluginsFile(home)
	if len(off) == 0 {
		return fileio.RemoveAll(path)
	}
	slices.Sort(off)
	data, err := json.MarshalIndent(map[string][]string{"off": slices.Compact(off)}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

// ReadSkill reads the front matter of dir/SKILL.md. Name is the front matter's name, if any.
func ReadSkill(dir string) (Skill, error) {
	s := Skill{Path: filepath.Join(dir, "SKILL.md")}
	data, err := fileio.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return s, errors.New("SKILL.md가 없음")
	}
	if err != nil {
		return s, err
	}
	fields, err := frontMatter(string(data))
	if err != nil {
		return s, err
	}
	s.Name, s.Description = fields["name"], strings.TrimSpace(fields["description"])
	if s.Description == "" {
		return s, errors.New("SKILL.md 앞머리에 description이 없음")
	}
	return s, nil
}

// pluginManifests are where Claude Code, Codex and Antigravity keep a plugin's name.
var pluginManifests = []string{".claude-plugin/plugin.json", ".codex-plugin/plugin.json", ".antigravity-plugin/plugin.json", "plugin.json"}

// pluginParts are plugin components Theora does not load, named as the console shows them.
var pluginParts = []struct{ path, name string }{
	{"agents", "에이전트"}, {"commands", "명령"}, {".mcp.json", "MCP"}, {"mcp.json", "MCP"},
}

// IsPlugin tells a plugin folder: one with a manifest or a skills, rules or hooks folder.
func IsPlugin(dir string) bool {
	for _, name := range append(slices.Clone(pluginManifests), "skills", "rules", "hooks") {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err == nil {
			return true
		}
	}
	return false
}

// ReadPlugin reads a plugin's manifest, its skills/<name>/SKILL.md, rules/*.md and hooks/hooks.json.
// A plugin with nothing Theora uses is an error.
func ReadPlugin(dir string) (Plugin, error) {
	p := Plugin{Dir: dir, Skills: []Skill{}}
	for _, name := range pluginManifests {
		var m struct{ Name, Description string }
		_, err := fileio.ReadJSON(filepath.Join(dir, filepath.FromSlash(name)), &m, false)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return p, fmt.Errorf("%s: %w", name, err)
		}
		p.Name, p.Description = m.Name, m.Description
		break
	}
	for _, part := range pluginParts {
		if _, err := os.Stat(filepath.Join(dir, part.path)); err == nil && !slices.Contains(p.Unused, part.name) {
			p.Unused = append(p.Unused, part.name)
		}
	}
	var problems []string
	rules, offRules, ruleErr := pluginRules(dir)
	start, hooks, hookErr := pluginHooks(dir)
	p.Rules, p.StartHooks, p.Unused = rules, start, slices.Concat(p.Unused, offRules, hooks)
	for _, err := range []error{ruleErr, hookErr} {
		if err != nil {
			problems = append(problems, err.Error())
		}
	}
	names, err := folders(filepath.Join(dir, "skills"))
	for _, name := range names {
		s, err := ReadSkill(filepath.Join(dir, "skills", name))
		if err != nil {
			problems = append(problems, name+": "+err.Error())
			continue
		}
		s.Name = name
		p.Skills = append(p.Skills, s)
	}
	if err == nil && !p.Usable() && len(problems) == 0 {
		err = errors.New("Theora가 쓸 스킬·규칙·시작 훅이 없음")
	}
	if len(problems) > 0 {
		err = errors.Join(err, errors.New(strings.Join(problems, " · ")))
	}
	return p, err
}

// frontMatter reads the top-level scalar fields of the YAML front matter between --- lines:
// plain, quoted, and | or > block values. Nested values are skipped.
func frontMatter(text string) (map[string]string, error) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil, errors.New("SKILL.md가 --- 앞머리로 시작하지 않음")
	}
	lines := strings.Split(rest, "\n")
	end := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, " \t") == "---" })
	if end < 0 {
		return nil, errors.New("SKILL.md 앞머리가 ---로 닫히지 않음")
	}
	lines = lines[:end]
	fields := map[string]string{}
	for i := 0; i < len(lines); i++ {
		key, value, ok := strings.Cut(lines[i], ":")
		if !ok || key == "" || strings.ContainsAny(key[:1], " \t#-") {
			continue
		}
		var block []string
		for i+1 < len(lines) && (strings.TrimSpace(lines[i+1]) == "" || strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t")) {
			i++
			block = append(block, strings.TrimSpace(lines[i]))
		}
		fields[strings.TrimSpace(key)] = scalar(strings.TrimSpace(value), block)
	}
	return fields, nil
}

func scalar(value string, block []string) string {
	switch {
	case strings.HasPrefix(value, "|"):
		return strings.TrimSpace(strings.Join(block, "\n"))
	case strings.HasPrefix(value, ">"), value == "":
		return strings.Join(strings.Fields(strings.Join(block, " ")), " ")
	case strings.HasPrefix(value, `"`):
		if s, err := strconv.Unquote(value); err == nil {
			return s
		}
	case strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'") && len(value) > 1:
		return strings.ReplaceAll(value[1:len(value)-1], "''", "'")
	}
	// A plain value may continue on indented lines.
	return strings.Join(strings.Fields(strings.Join(append([]string{value}, block...), " ")), " ")
}
