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
	"github.com/almightie0214/igor-theora/core/fileio"
)

type Skill struct {
	Name, Description, Body string
}

type skillSnapshot struct {
	Skill
	Source, Digest string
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
	var versions map[string]string
	if s.Role == "implementer" && s.AssetRoot != "" && s.SkillVersions != nil {
		var err error
		versions, err = s.SkillVersions(ctx)
		if err != nil {
			return s, err
		}
	}
	var origins map[string]skillSnapshot
	s.Skills, origins = readSkills(s, versions)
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

func readSkills(s Spec, versions map[string]string) ([]Skill, map[string]skillSnapshot) {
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
	if s.AssetHome != "" {
		readSkillDirectory(s, filepath.Join(s.AssetHome, "skills", s.Role), "home", "", byName)
	}
	if s.Role == "implementer" && s.AssetRoot != "" {
		readCandidateSkills(s, byName, versions)
	}
	skills := make([]Skill, 0, len(byName))
	for _, skill := range byName {
		skills = append(skills, skill.Skill)
	}
	slices.SortFunc(skills, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return skills, byName
}

func readSkillDirectory(s Spec, dir, source, root string, byName map[string]skillSnapshot) {
	if source == "home" {
		if err := InspectAssetPath(dir); err != nil {
			guidanceWarning(s, "role skill skipped", dir, err)
			return
		}
	}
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
		if source == "home" {
			err = InspectAssetPath(file)
		}
		var skill Skill
		if err == nil {
			skill, err = readSelectedSkill(s, source, root, file)
		}
		if err != nil {
			guidanceWarning(s, "role skill skipped", file, err)
			err = nil
			continue
		}
		if _, exists := byName[skill.Name]; !exists {
			byName[skill.Name] = skillSnapshot{Skill: skill, Source: source}
		}
	}
}

func readCandidateSkills(s Spec, byName map[string]skillSnapshot, versions map[string]string) {
	dir := filepath.Join(s.AssetRoot, "skills", s.Role)
	if err := InspectAssetPath(dir); err != nil {
		guidanceWarning(s, "role skill skipped", dir, err)
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			guidanceWarning(s, "role skill skipped", dir, err)
		}
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !skillNameValid(entry.Name()) {
			continue
		}
		base := filepath.Join(dir, entry.Name())
		version, recorded := versions[entry.Name()]
		if versions != nil && !recorded {
			continue
		}
		skill, err := readCandidateSkill(base, entry.Name(), version)
		if err != nil {
			guidanceWarning(s, "role skill skipped", base, err)
			continue
		}
		if skill.Name != "" {
			if _, exists := byName[skill.Name]; !exists {
				byName[skill.Name] = skill
			}
		}
	}
}

func readCandidateSkill(base, name, version string) (skillSnapshot, error) {
	versions, err := assetVersions(base)
	if err != nil || len(versions) == 0 {
		return skillSnapshot{}, err
	}
	if version == "" && len(versions) == 1 {
		version = versions[0]
	}
	if !slices.Contains(versions, version) {
		return skillSnapshot{}, errors.New("recorded skill candidate is unavailable")
	}
	file := filepath.Join(base, version, name+".md")
	if err := InspectAssetPath(file); err != nil {
		return skillSnapshot{}, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return skillSnapshot{}, err
	}
	if assetDigest(map[string][]byte{name + ".md": data}) != version {
		return skillSnapshot{}, errors.New("candidate digest mismatch")
	}
	skill, err := parseSkill(name, data)
	return skillSnapshot{Skill: skill, Source: "candidate", Digest: version}, err
}

func readSelectedSkill(s Spec, source, root, file string) (Skill, error) {
	if source == "arm" || source == "project" {
		if _, err := projectContractPath(root, filepath.Join("roles", s.Role, "skills", filepath.Base(file))); err != nil {
			return Skill{}, err
		}
	}
	if source == "home" {
		return readSkillWith(file, fileio.ReadFile)
	}
	return readSkill(file)
}

func skillNameValid(name string) bool {
	return regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`).MatchString(name)
}

func readSkill(file string) (Skill, error) {
	return readSkillWith(file, os.ReadFile)
}

func readSkillWith(file string, read func(string) ([]byte, error)) (Skill, error) {
	name := strings.TrimSuffix(filepath.Base(file), ".md")
	if !skillNameValid(name) {
		return Skill{}, errors.New("invalid skill name")
	}
	data, err := read(file)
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
