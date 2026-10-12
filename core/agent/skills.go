package agent

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

const repositoryRoles = "implementer reviewer babysitter designer"

const repositoryInstructions = "# Repository instructions (AGENTS.md)\n\nThis is the repository's AGENTS.md at the start of this run; do not read it again. Parts addressed to human sessions (pull requests, Goal registration, pushing) do not apply to you; your role contract below governs your actions."

const skillInstructions = "# Skills\n\nEach skill below is guidance for one situation. When your current step matches a description, call skill with that name; the guidance returns as the tool result. Skills add no tools or permissions, and the role contract above takes precedence."

// Skill is guidance read once at the start of a run.
type Skill struct {
	Name, Description, Body string
}

func addGuidance(s Spec) Spec {
	s.Skills = nil
	if s.RoleContracts != "" {
		s.Skills = readSkills(s)
	}
	if len(s.Skills) > 0 {
		s.Instructions += "\n\n" + skillInstructions + "\n"
		for _, skill := range s.Skills {
			s.Instructions += "\n- " + skill.Name + ": " + skill.Description
		}
	}
	if text := readRepositoryInstructions(s); text != "" {
		s.Instructions = text + "\n\n" + s.Instructions
	}
	return s
}

func guidanceWarning(s Spec, message, file string, err error) {
	logger := s.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn(message, "run", s.RunID, "role", s.Role, "file", file, "reason", err.Error())
}

func readRepositoryInstructions(s Spec) string {
	if s.Worktree == "" || !strings.Contains(" "+repositoryRoles+" ", " "+s.Role+" ") {
		return ""
	}
	data, err := readRepositoryFile(s.Worktree)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err == nil && utf8.RuneCount(data) > 16000 {
		err = errors.New("more than 16000 characters")
	}
	if err != nil {
		guidanceWarning(s, "repository instructions skipped", "AGENTS.md", err)
		return ""
	}
	return repositoryInstructions + "\n\n" + string(data)
}

func readRepositoryFile(worktree string) ([]byte, error) {
	root, path, err := checkedPath(worktree, "AGENTS.md")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readText(root, path)
}

func readSkills(s Spec) []Skill {
	dir := filepath.Join(s.RoleContracts, s.Role, "skills")
	entries, err := os.ReadDir(dir) // ReadDir sorts by file name.
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			guidanceWarning(s, "role skill skipped", dir, err)
		}
		return nil
	}
	var skills []Skill
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		count++
		file := filepath.Join(dir, entry.Name())
		if count > 20 {
			guidanceWarning(s, "role skill skipped", file, errors.New("more than 20 skill files"))
			continue
		}
		skill, err := readSkill(file)
		if err != nil {
			guidanceWarning(s, "role skill skipped", file, err)
			continue
		}
		skills = append(skills, skill)
	}
	return skills
}

func readSkill(file string) (Skill, error) {
	name := strings.TrimSuffix(filepath.Base(file), ".md")
	if !regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`).MatchString(name) {
		return Skill{}, errors.New("invalid skill name")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Skill{}, err
	}
	lines := strings.SplitN(string(data), "\n", 4)
	if len(lines) != 4 || lines[0] != "---" || !strings.HasPrefix(lines[1], "description: ") || lines[2] != "---" {
		return Skill{}, errors.New("expected three-line skill header")
	}
	description := strings.TrimPrefix(lines[1], "description: ")
	if n := utf8.RuneCountInString(description); n < 1 || n > 200 || strings.ContainsAny(description, "\r\n") {
		return Skill{}, errors.New("description must be one line of 1–200 characters")
	}
	if n := utf8.RuneCountInString(lines[3]); n < 1 || n > 16000 {
		return Skill{}, errors.New("body must contain 1–16000 characters")
	}
	return Skill{Name: name, Description: description, Body: lines[3]}, nil
}

func skillSchema(skills []Skill) codex.ToolSpec {
	names := make([]string, 0, len(skills))
	for _, skill := range skills {
		names = append(names, skill.Name)
	}
	return toolSchema("skill", "Load one listed skill's guidance by name; the text returns as the tool result.", "name", map[string]any{
		"name": map[string]any{"type": "string", "enum": names},
	})
}

func loadSkill(skills []Skill, raw string) string {
	name, err := parseMaestroArgument(raw, "name")
	if err != nil {
		return "tool_error: " + err.Error()
	}
	names := make([]string, 0, len(skills))
	for _, skill := range skills {
		if skill.Name == name {
			return skill.Body
		}
		names = append(names, skill.Name)
	}
	return fmt.Sprintf("tool_error: unknown skill %q; available: %s", name, strings.Join(names, ", "))
}
