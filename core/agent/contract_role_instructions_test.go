package agent

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRoleInstructions(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ProjectRoleContractOverridesTheora", checkProjectRoleContractOverridesTheora},
		{"ProjectHarnessInstructionsOverrideTheora", checkProjectHarnessInstructionsOverrideTheora},
		{"ProjectContractUnreadableFails", checkProjectContractUnreadableFails},
		{"TheoraRulesInstructionOrder", checkTheoraRulesInstructionOrder},
		{"DocumentationRuleInstructions", checkDocumentationRuleInstructions},
		{"SharedToolsForRepositoryRoles", checkSharedToolsForRepositoryRoles},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkProjectRoleContractOverridesTheora(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"reviewer", "implementer"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			end := call("submit", `{"summary":"done","tests_run":[]}`)
			if role == "reviewer" {
				end = call("submit_review", `{"verdict":"pass","summary":"ok","findings":[],"prior":[]}`)
			}
			s, p := skillRunSpec(t, role, response(call("skill", `{"name":"check"}`)), response(end))
			s.ProjectContracts = t.TempDir()
			theora := strings.Repeat("Theora role. ", 400)
			project := strings.Repeat("Project reviewer. ", 300)
			putSkillText(t, filepath.Join(s.RoleContracts, role, "agent.md"), theora)
			putSkillText(t, filepath.Join(s.RoleContracts, role, "skills", "check.md"), skillFileText("Theora skill", "Theora body"))
			putSkillText(t, filepath.Join(s.RoleContracts, role, "skills", "only-theora.md"), skillFileText("Must not mix", "Other body"))
			putSkillText(t, filepath.Join(s.ProjectContracts, "roles", "reviewer", "agent.md"), project)
			putSkillText(t, filepath.Join(s.ProjectContracts, "roles", "reviewer", "skills", "check.md"), skillFileText("Project skill", "Project body"))
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			want, absent, body := theora, project, "Theora body"
			if role == "reviewer" {
				want, absent, body = project, theora, "Project body"
				tools := p.requests[0].Tools
				if !reflect.DeepEqual(tools[len(tools)-1], skillSchema([]Skill{{Name: "check"}})) {
					t.Fatal("project skills mixed with Theora skills", tools)
				}
			}
			if !strings.HasPrefix(p.requests[0].Instructions, want) || strings.Contains(p.requests[0].Instructions, absent) {
				t.Fatal("wrong contract source", p.requests[0].Instructions)
			}
			if got := skillOutput(t, p.requests[1].Items, "skill"); got != body {
				t.Fatalf("skill=%q want=%q", got, body)
			}
		})
	}
}

func checkProjectHarnessInstructionsOverrideTheora(t *testing.T) {
	t.Parallel()
	for _, present := range []bool{false, true} {
		s, p := skillRunSpec(t, "implementer", response(call("submit", `{"summary":"done","tests_run":[]}`)))
		s.ProjectContracts = t.TempDir()
		s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
		putSkillText(t, s.HarnessContract, "Theora harness marker")
		putSkillText(t, filepath.Join(s.Worktree, "AGENTS.md"), "Target instructions must not enter")
		want, absent := "Theora harness marker", "Project harness marker"
		if present {
			putSkillText(t, filepath.Join(s.ProjectContracts, "AGENTS.md"), "Project harness marker")
			want, absent = absent, want
		}
		if _, err := Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		text := p.requests[0].Instructions
		if !strings.HasPrefix(text, repositoryInstructions+"\n\n"+want) || strings.Contains(text, absent) || strings.Contains(text, "Target instructions must not enter") {
			t.Fatal("wrong harness instructions", text)
		}
	}
}

func checkProjectContractUnreadableFails(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing-agent", "agent-directory", "agent-link", "role-link", "harness-directory", "harness-link", "root-link"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s, p := skillRunSpec(t, "reviewer")
			s.ProjectContracts = t.TempDir()
			dir := filepath.Join(s.ProjectContracts, "roles", "reviewer")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "agent-directory":
				if err := os.Mkdir(filepath.Join(dir, "agent.md"), 0700); err != nil {
					t.Fatal(err)
				}
			case "agent-link":
				toolDirectoryLink(t, t.TempDir(), filepath.Join(dir, "agent.md"))
			case "role-link":
				if err := os.Remove(dir); err != nil {
					t.Fatal(err)
				}
				toolDirectoryLink(t, t.TempDir(), dir)
			case "harness-directory", "harness-link":
				putSkillText(t, filepath.Join(dir, "agent.md"), s.Instructions)
				file := filepath.Join(s.ProjectContracts, "AGENTS.md")
				if mode == "harness-link" {
					toolDirectoryLink(t, t.TempDir(), file)
				} else if err := os.Mkdir(file, 0700); err != nil {
					t.Fatal(err)
				}
			case "root-link":
				link := filepath.Join(t.TempDir(), "contracts")
				toolDirectoryLink(t, s.ProjectContracts, link)
				s.ProjectContracts = link
			}
			_, err := Run(context.Background(), s)
			if err == nil || !strings.Contains(err.Error(), "role contract unreadable") || len(p.requests) != 0 {
				t.Fatalf("error=%v requests=%d", err, len(p.requests))
			}
		})
	}
}

func checkTheoraRulesInstructionOrder(t *testing.T) {
	t.Parallel()
	s, p, contract := theoraRuleSpec(t, "implementer", "enabled")
	s.Lessons = "# Lessons\nFinal lesson marker."
	putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "skills", "check.md"), skillFileText("Check the change", "Check body"))
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	want := repositoryInstructions + "\n\nHarness marker\n\n" + contract +
		"\n\n# Theora repository rules\n\n" + theoraRuleText +
		"\n\n" + roleToolText(s.Role) + "\n\n" + skillInstructions + "\n\n- check: Check the change\n\n" + s.Lessons
	if len(p.requests) != 1 || p.requests[0].Instructions != want {
		t.Fatal("expected harness, contract, Theora rules, tool guidance, skills, lessons")
	}
}

func checkDocumentationRuleInstructions(t *testing.T) {
	for _, row := range []struct {
		role string
		want []string
	}{
		{"designer", []string{
			"DESIGN describes only current behavior and its reasons.",
			"put each section in both allowed and touches of the Task that changes that behavior; that same Task must rewrite the section in place.",
			"Do not make DESIGN point to a Goal design file:",
			"Do not add dates, observations, decision history or old behavior to DESIGN.",
		}},
		{"implementer", []string{
			"rewrite that section in this same Task to describe the new behavior and its reasons",
			"without dates, history or Goal design links; if the section is outside the allowed paths, call ask_user.",
		}},
		{"reviewer", []string{
			"It is blocking if a Task changes behavior without updating the corresponding DESIGN section in that same Task",
			"or adds dates, history or `docs/design/<goal>.md` links to DESIGN.",
		}},
	} {
		for _, mode := range []string{"theora", "disabled", "project"} {
			t.Run(row.role+"/"+mode, func(t *testing.T) {
				s, p := testSpec(t, response(roleEnd(row.role)))
				s.Role, s.RoleContracts = row.role, filepath.Join("..", "..", "roles")
				s.TheoraRules = mode != "disabled"
				if mode == "project" {
					s.ProjectContracts = t.TempDir()
					putSkillText(t, filepath.Join(s.ProjectContracts, "roles", row.role, "agent.md"), strings.Repeat("Project contract. ", 400))
				}
				if _, err := Run(context.Background(), s); err != nil {
					t.Fatal(err)
				}
				if len(p.requests) != 1 {
					t.Fatalf("requests=%d", len(p.requests))
				}
				count := 0
				if mode == "theora" {
					count = 1
				}
				for _, text := range row.want {
					if got := strings.Count(p.requests[0].Instructions, text); got != count {
						t.Errorf("instruction %q count=%d want=%d", text, got, count)
					}
				}
			})
		}
	}
}

func checkSharedToolsForRepositoryRoles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"implementer", "reviewer", "designer", "designer-consult"} {
		for _, mode := range []string{"theora", "other-target", "project"} {
			t.Run(name+"/"+mode, func(t *testing.T) { sharedToolsRun(t, name, mode) })
		}
	}
	t.Run("other-roles", sharedToolsOtherRoles)
	t.Run("unreadable", sharedToolsUnreadable)
}

func sharedToolsUnreadable(t *testing.T) {
	for _, name := range []string{"implementer", "reviewer", "designer", "designer-consult"} {
		for _, issue := range []struct{ file, mode string }{
			{"tools.md", "missing"}, {"tools.md", "directory"}, {"tools.md", "link"},
			{"role", "missing"}, {"role", "directory"}, {"role", "link"},
		} {
			for _, source := range []string{"theora", "project"} {
				t.Run(name+"/"+source+"/"+issue.file+"/"+issue.mode, func(t *testing.T) {
					sharedToolsFailure(t, name, source, issue.file, issue.mode)
				})
			}
		}
	}
}

func sharedToolsFailure(t *testing.T, name, source, relative, mode string) {
	role := strings.TrimSuffix(name, "-consult")
	s, p := skillRunSpec(t, role, response(roleEnd(role)))
	s.Consult = name == "designer-consult"
	if source == "project" {
		s.ProjectContracts = t.TempDir()
		putSkillText(t, filepath.Join(s.ProjectContracts, "roles", role, "agent.md"), s.Instructions)
		putSkillText(t, filepath.Join(s.ProjectContracts, "roles", role, "tools.md"), "Not a substitute")
	}
	if relative == "role" {
		relative = filepath.Join(role, "tools.md")
	}
	file := filepath.Join(s.RoleContracts, relative)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if mode == "directory" {
		if err := os.Mkdir(file, 0700); err != nil {
			t.Fatal(err)
		}
	} else if mode == "link" {
		toolDirectoryLink(t, t.TempDir(), file)
	}
	_, err := Run(context.Background(), s)
	if err == nil || !strings.Contains(err.Error(), "role contract unreadable") || len(p.requests) != 0 {
		t.Fatalf("error=%v requests=%d", err, len(p.requests))
	}
}

func sharedToolsOtherRoles(t *testing.T) {
	for _, role := range []string{"maestro", "briefer", "retro", "curator"} {
		t.Run(role, func(t *testing.T) {
			end := roleEnd(role)
			if role == "retro" {
				end = call("submit_cards", `{"cards":[]}`)
			}
			s, p := skillRunSpec(t, role, response(end))
			s.CheckCards = func(cards []Card) error { return ValidateCards(cards, nil) }
			if err := os.Remove(filepath.Join(s.RoleContracts, "tools.md")); err != nil {
				t.Fatal(err)
			}
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			if len(p.requests) != 1 || p.requests[0].Instructions != s.Instructions+"\n\n"+toolGuidance(role) {
				t.Fatal("tools changed a non-repository role")
			}
		})
	}
}

func sharedToolsRun(t *testing.T, name, mode string) {
	role := strings.TrimSuffix(name, "-consult")
	s, p := skillRunSpec(t, role, response(roleEnd(role)))
	s.Consult = name == "designer-consult"
	s.TheoraRules = mode != "other-target"
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, s.HarnessContract, "Harness marker")
	putSkillText(t, filepath.Join(s.RoleContracts, role, "theora.md"), "Theora rule marker")
	bodies := map[string]string{"tools.md": toolAsset(t, "tools.md")}
	for _, r := range []string{"implementer", "reviewer", "designer"} {
		relative := filepath.Join(r, "tools.md")
		bodies[relative] = toolAsset(t, relative)
	}
	for relative, body := range bodies {
		putSkillText(t, filepath.Join(s.RoleContracts, relative), body)
	}
	contract, skillDir := s.Instructions, filepath.Join(s.RoleContracts, role, "skills")
	if mode == "project" {
		s.ProjectContracts = t.TempDir()
		contract = strings.Repeat("Project contract marker. ", 200)
		dir := filepath.Join(s.ProjectContracts, "roles", role)
		putSkillText(t, filepath.Join(dir, "agent.md"), contract)
		putSkillText(t, filepath.Join(dir, "tools.md"), "Project tools must not enter")
		putSkillText(t, filepath.Join(s.ProjectContracts, "roles", "tools.md"), "Project shared tools must not enter")
		skillDir = filepath.Join(dir, "skills")
	}
	putSkillText(t, filepath.Join(skillDir, "check.md"), skillFileText("Check marker", "Skill body"))
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if len(p.requests) != 1 {
		t.Fatalf("requests=%d", len(p.requests))
	}
	want := repositoryInstructions + "\n\nHarness marker\n\n" + contract
	if mode == "theora" {
		want += "\n\n# Theora repository rules\n\nTheora rule marker"
	}
	want += "\n\n# Tools\n\n" + bodies["tools.md"] + "\n\n" + bodies[filepath.Join(role, "tools.md")]
	if !s.Consult {
		want += "\n\n" + skillInstructions + "\n\n- check: Check marker"
	}
	got := p.requests[0].Instructions
	if got != want || strings.Count(got, "# Tools\n") != 1 || strings.Contains(got, "Project tools") || strings.Contains(got, "Project shared tools") {
		t.Fatalf("wrong assembly: %q", got)
	}
	assertSharedToolBodies(t, got, role, bodies)
}

func assertSharedToolBodies(t *testing.T, got, role string, bodies map[string]string) {
	for relative, body := range bodies {
		count := 0
		if relative == "tools.md" || relative == filepath.Join(role, "tools.md") {
			count = 1
		}
		if strings.Count(got, body) != count {
			t.Errorf("%s body count=%d want=%d", relative, strings.Count(got, body), count)
		}
	}
}

const theoraRuleText = "Repository rules marker.\n원문 그대로.\n"

func theoraRuleSpec(t *testing.T, role, mode string) (Spec, *queuedProvider, string) {
	end := call("submit", `{"summary":"done","tests_run":[]}`)
	if role == "reviewer" {
		end = call("submit_review", `{"verdict":"pass","summary":"ok","findings":[],"prior":[]}`)
	} else if role == "designer" {
		end = call("reply", `{"text":"done"}`)
	}
	s, p := skillRunSpec(t, role, response(end))
	s.TheoraRules = mode != "disabled" && mode != "disabled-directory"
	contract := s.Instructions
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, s.HarnessContract, "Harness marker")
	file := filepath.Join(s.RoleContracts, role, "theora.md")
	switch mode {
	case "missing":
	case "directory", "disabled-directory":
		if err := os.Mkdir(file, 0700); err != nil {
			t.Fatal(err)
		}
	case "link":
		toolDirectoryLink(t, t.TempDir(), file)
	default:
		putSkillText(t, file, theoraRuleText)
	}
	if mode == "project" {
		s.ProjectContracts = t.TempDir()
		contract = strings.Repeat("Project role. ", 400)
		putSkillText(t, filepath.Join(s.ProjectContracts, "roles", role, "agent.md"), contract)
		// Neither the Theora file nor a project's own rules may be appended.
		putSkillText(t, filepath.Join(s.ProjectContracts, "roles", role, "theora.md"), "Project rules must not enter")
	}
	return s, p, contract
}
