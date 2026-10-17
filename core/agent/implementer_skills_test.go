package agent

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestImplementerSkillsContent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		description string
		terms       []string
	}{
		{
			name:        "gate-failure",
			description: "Use in a fix round whose Round message contains gate output.",
			terms: []string{
				"theora.gate.json", "--- FAIL", "-count=1",
				"first command with a nonzero exit", "-run '^TestX$'", "cmd/affected", "in summary", "# Code size budget",
				"TestPolicyForbiddenIdentifiers", "structurecheck",
			},
		},
		{
			name:        "engine-tests",
			description: "Use when writing or fixing tests in core/engine.",
			terms: []string{
				"newFixture", "newGitFixture", "fake_git_contract_test.go", "until",
				"TestRealGitFixtureCount", "testClock", "t.Parallel", "waitProgress",
				"engine condition timed out", "tasks=", "logs=",
				"no progress for", "wait limit", "last progress",
			},
		},
		{
			name:        "store-and-config",
			description: "Use when the Task adds or changes a SQLite table, column, trigger, or a config key.",
			terms: []string{
				"schema.sql", "TestSchemaMatchesDesign", "TestConfigDefaultsMatchDesign",
				"sqlite_tables", "§17.46", "SaveRoles", "dirty_poll_interval", "dirty_wait_limit", "# Code size budget",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join("..", "..", "roles", "implementer", "skills", tc.name+".md")
			skill, err := readSkill(file)
			if err != nil {
				t.Fatal(err)
			}
			if skill.Name != tc.name || skill.Description != tc.description {
				t.Errorf("skill metadata = %q, %q; want %q, %q", skill.Name, skill.Description, tc.name, tc.description)
			}
			for _, term := range tc.terms {
				if !strings.Contains(skill.Body, term) {
					t.Errorf("%s body missing %q", file, term)
				}
			}
		})
	}
}
