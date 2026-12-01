package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

type Skill struct {
	Name, Description, Body string
}

type skillSnapshot struct {
	Skill
	Source string
}

func runFrame(ctx context.Context, spec Spec) (Spec, codex.Request, error) {
	if spec.SkillContext == nil {
		spec.SkillContext = ctx
	}
	spec, frame, err := requestFrame(spec)
	if err != nil {
		if ctx.Err() != nil {
			return spec, frame, &RunError{Failure: "interrupted", Cause: ctx.Err()}
		}
		return spec, frame, &RunError{Failure: "internal_error", Cause: err}
	}
	spec.Skills = make([]Skill, 0, len(spec.fixedSkills))
	for _, fixed := range spec.fixedSkills {
		spec.Skills = append(spec.Skills, fixed.Skill)
	}
	return spec, frame, nil
}

func selectGuidance(s Spec) (Spec, error) {
	if s.Role == "advisor" {
		s.Skills, s.fixedSkills = nil, nil
		return s, nil
	}
	ctx := s.SkillContext
	if ctx == nil {
		ctx = context.Background()
	}
	var origins map[string]skillSnapshot
	s.Skills, origins = readSkills(s)
	if s.SelectSkills != nil && len(s.Skills) > 0 {
		names, err := s.SelectSkills(ctx, append([]Skill(nil), s.Skills...))
		if err != nil {
			return s, err
		}
		selected := make(map[string]bool, len(names))
		for _, name := range names {
			selected[name] = true
		}
		filtered := make([]Skill, 0, len(names))
		for _, skill := range s.Skills {
			if selected[skill.Name] {
				filtered = append(filtered, skill)
			}
		}
		s.Skills = filtered
	}
	s.fixedSkills = make([]skillSnapshot, 0, len(s.Skills))
	for _, skill := range s.Skills {
		s.fixedSkills = append(s.fixedSkills, origins[skill.Name])
	}
	return s, nil
}

func addGuidance(s Spec) (Spec, error) {
	s, err := selectGuidance(s)
	if err != nil {
		return s, err
	}
	if len(s.Skills) > 0 {
		s.Instructions += "\n\n# Skills\n"
		for _, skill := range s.Skills {
			s.Instructions += "\n- " + skill.Name + ": " + skill.Description
		}
	}
	return s, nil
}

func guidanceWarning(s Spec, message, file string, err error) {
	logger := s.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn(message, "run", s.RunID, "role", s.Role, "file", file, "reason", err.Error())
}

func readSkills(s Spec) ([]Skill, map[string]skillSnapshot) {
	byName := make(map[string]skillSnapshot)
	base, source, root, err := s.ContractPath(filepath.Join("roles", s.Role))
	if err == nil && base != "" {
		dir := filepath.Join(base, "skills")
		if source != "theora" {
			_, err = projectContractPath(root, filepath.Join("roles", s.Role, "skills"))
		}
		if err == nil {
			readSkillDirectory(s, dir, source, root, byName)
		} else if !errors.Is(err, os.ErrNotExist) {
			guidanceWarning(s, "role skill skipped", dir, err)
		}
	}
	skills := make([]Skill, 0, len(byName))
	for _, skill := range byName {
		skills = append(skills, skill.Skill)
	}
	slices.SortFunc(skills, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return skills, byName
}

func readSkillDirectory(s Spec, dir, source, root string, byName map[string]skillSnapshot) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			guidanceWarning(s, "role skill skipped", dir, err)
		}
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		file := filepath.Join(dir, entry.Name())
		skill, err := readSelectedSkill(s, source, root, file)
		if err != nil {
			guidanceWarning(s, "role skill skipped", file, err)
			continue
		}
		if _, exists := byName[skill.Name]; !exists {
			byName[skill.Name] = skillSnapshot{Skill: skill, Source: source}
		}
	}
}

func readSelectedSkill(s Spec, source, root, file string) (Skill, error) {
	if source == "arm" || source == "project" {
		if _, err := projectContractPath(root, filepath.Join("roles", s.Role, "skills", filepath.Base(file))); err != nil {
			return Skill{}, err
		}
	}
	return readSkill(file)
}

func skillNameValid(name string) bool {
	return regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`).MatchString(name)
}

func readSkill(file string) (Skill, error) {
	name := strings.TrimSuffix(filepath.Base(file), ".md")
	if !skillNameValid(name) {
		return Skill{}, errors.New("invalid skill name")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Skill{}, err
	}
	return parseSkill(name, data)
}

func parseSkill(name string, data []byte) (Skill, error) {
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
	var args map[string]json.RawMessage
	if err := decodeArguments(raw, &args); err != nil {
		return "tool_error: " + err.Error()
	}
	for key := range args {
		if key != "name" {
			return fmt.Sprintf("tool_error: unknown argument %q", key)
		}
	}
	name, ok := editText(args["name"])
	if !ok || strings.TrimSpace(name) == "" {
		return "tool_error: name must be a nonempty string"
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
