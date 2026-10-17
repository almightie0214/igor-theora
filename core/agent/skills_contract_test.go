package agent

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillsCarryNoContractRules(t *testing.T) {
	t.Parallel()
	for _, file := range []string{
		"roles/implementer/skills/gate-failure.md",
		"roles/implementer/skills/engine-tests.md",
		"roles/implementer/skills/store-and-config.md",
		"roles/designer/skills/grill.md",
		"roles/designer/skills/sketch-review.md",
	} {
		t.Run(file, func(t *testing.T) {
			skill, err := readSkill(filepath.Join("..", "..", file))
			if err != nil {
				t.Fatal(err)
			}
			text := skill.Description + "\n" + skill.Body
			for _, rule := range []string{
				"adds no tools, permissions", "role contract", "run_allow", "t.Helper",
				"600", "whole-repository", "초안으로 작성할까요?", "automatically approves",
				"Only the person can register", "submit notes", "raise the affected value", "raising the budget",
			} {
				if strings.Contains(text, rule) {
					t.Errorf("%s repeats contract rule %q", file, rule)
				}
			}
			if skill.Name == "sketch-review" && strings.Contains(skill.Description, "registration") {
				t.Errorf("%s description triggers on registration", file)
			}
		})
	}
}
