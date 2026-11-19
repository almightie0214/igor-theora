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
		{"CommonAndProjectLayersForEveryRole", checkCommonAndProjectLayersForEveryRole},
		{"CommonContractUnreadableFails", checkCommonContractUnreadableFails},
		{"ProjectContractUnreadableFails", checkProjectContractUnreadableFails},
		{"TheoraRulesInstructionOrder", checkTheoraRulesInstructionOrder},
		{"LessonsExcludedRoles", checkLessonsExcludedRoles},
		{"SharedToolsForRepositoryRoles", checkSharedToolsForRepositoryRoles},
		{"CheckerContractAndConstantTools", checkCheckerContractAndConstantTools},
		{"RetroStageContracts", checkRetroStageContracts},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkRetroStageContracts(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"curate", "retro"} {
		for _, source := range []string{"theora", "project", "arm"} {
			t.Run(stage+"/"+source, func(t *testing.T) {
				s, _ := skillRunSpec(t, "retro")
				s.Stage = stage
				s.ProjectContracts, s.ArmContracts = t.TempDir(), t.TempDir()
				for _, entry := range []struct{ root, name string }{
					{s.RoleContracts, "theora"}, {filepath.Join(s.ProjectContracts, "roles"), "project"}, {filepath.Join(s.ArmContracts, "roles"), "arm"},
				} {
					for _, file := range []string{"agent.md", "digest.md"} {
						putSkillText(t, filepath.Join(entry.root, "retro", file), strings.Repeat(entry.name+"/"+file+" marker. ", 300))
					}
					if entry.name == source {
						break
					}
				}
				frame, err := RequestFrame(&s)
				if err != nil {
					t.Fatal(err)
				}
				file, other := "agent.md", "digest.md"
				if stage == "curate" {
					file, other = other, file
				}
				if !strings.HasPrefix(frame.Instructions, repositoryInstructions+"\n\nTest harness marker\n\n"+source+"/"+file+" marker.") || strings.Contains(frame.Instructions, other+" marker.") {
					t.Fatal("wrong stage contract", frame.Instructions)
				}
			})
		}
	}
	for _, stage := range []string{"curate", "retro"} {
		s, _ := skillRunSpec(t, "retro")
		s.Stage, s.ProjectContracts = stage, t.TempDir()
		other := "agent.md"
		if stage == "retro" {
			other = "digest.md"
		}
		putSkillText(t, filepath.Join(s.ProjectContracts, "roles", "retro", other), s.Instructions)
		if _, err := RequestFrame(&s); err == nil {
			t.Fatal("missing stage contract fell back", stage)
		}
	}
}

func checkCheckerContractAndConstantTools(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"theora", "project"} {
		t.Run(source, func(t *testing.T) {
			s, p := skillRunSpec(t, "checker", response(call("submit_check", `{"items":[]}`)))
			contract := toolAsset(t, "checker/agent.md")
			putSkillText(t, filepath.Join(s.RoleContracts, "checker", "agent.md"), contract)
			s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
			putSkillText(t, s.HarnessContract, "Checker harness marker")
			s.ProjectContracts = t.TempDir()
			putSkillText(t, filepath.Join(s.ProjectContracts, "AGENTS.md"), "Checker project marker")
			putSkillText(t, filepath.Join(s.Worktree, "AGENTS.md"), "Must not attach worktree harness")
			if source == "project" {
				contract = strings.Repeat("Project checker contract. ", 200)
				putSkillText(t, filepath.Join(s.ProjectContracts, "roles", "checker", "agent.md"), contract)
			}
			if err := os.Remove(filepath.Join(s.RoleContracts, "tools.md")); err != nil {
				t.Fatal(err)
			}
			s.CheckItems = func([]CheckItem) error { return nil }
			if _, err := Run(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			want := repositoryInstructions + "\n\nChecker harness marker\n\n# Project rules (.theora/AGENTS.md)\n\nChecker project marker\n\n" + contract + "\n\n" + checkerToolInstructions + languageSection()
			if len(p.requests) != 1 || p.requests[0].Instructions != want {
				t.Fatal("checker must receive common and project rules before its own contract and constant tools")
			}
		})
	}
}

func checkProjectRoleContractOverridesTheora(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"reviewer", "implementer"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			s, p := skillRunSpec(t, role, response(call("skill", `{"name":"check"}`)), response(roleEnd(role)))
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
			if !strings.HasPrefix(p.requests[0].Instructions, repositoryInstructions+"\n\nTest harness marker\n\n"+want) || strings.Contains(p.requests[0].Instructions, absent) {
				t.Fatal("wrong contract source", p.requests[0].Instructions)
			}
			if got := skillOutput(t, p.requests[1].Items, "skill"); got != body {
				t.Fatalf("skill=%q want=%q", got, body)
			}
		})
	}
}

func checkCommonAndProjectLayersForEveryRole(t *testing.T) {
	t.Parallel()
	for _, entry := range []struct{ role, stage string }{
		{"implementer", "implement"}, {"reviewer", "review"}, {"cause", "cause"}, {"advisor", "advisor"}, {"designer", "design"}, {"retro", "curate"}, {"retro", "retro"}, {"checker", "check"}, {"librarian", "wiki"},
	} {
		role := entry.role
		t.Run(entry.stage, func(t *testing.T) {
			for _, present := range []bool{false, true} {
				s, _ := skillRunSpec(t, role)
				s.Stage = entry.stage
				if role == "advisor" {
					s, _ = advisorSpec(t, "decision")
				}
				if role == "cause" {
					putSkillText(t, filepath.Join(s.RoleContracts, role, "tools.md"), "Cause tools")
				}
				s.ProjectContracts = t.TempDir()
				putSkillText(t, s.HarnessContract, "Common marker")
				putSkillText(t, filepath.Join(s.Worktree, "AGENTS.md"), "Target instructions must not enter")
				putSkillText(t, filepath.Join(s.Worktree, "CLAUDE.md"), "Target instructions must not enter")
				want := repositoryInstructions + "\n\nCommon marker\n\n"
				if present {
					putSkillText(t, filepath.Join(s.ProjectContracts, "AGENTS.md"), "Project marker")
					want += "# Project rules (.theora/AGENTS.md)\n\nProject marker\n\n"
				}
				want += s.Instructions
				frame, err := RequestFrame(&s)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.HasPrefix(frame.Instructions, want) || strings.Contains(frame.Instructions, "Target instructions must not enter") {
					t.Fatal("wrong contract layers", frame.Instructions)
				}
			}
		})
	}
}

func checkCommonContractUnreadableFails(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"empty-path", "missing", "directory", "binary", "harness-limit", "project-limit", "limits-independent"} {
		t.Run(mode, func(t *testing.T) {
			s, p := testSpec(t)
			s.ProjectContracts = t.TempDir()
			project := filepath.Join(s.ProjectContracts, "AGENTS.md")
			putSkillText(t, project, "Project rules cannot replace the common contract")
			switch mode {
			case "empty-path":
				s.HarnessContract = ""
			case "missing":
				s.HarnessContract += ".missing"
			case "directory":
				s.HarnessContract = t.TempDir()
			case "binary":
				putSkillText(t, s.HarnessContract, "binary\x00contract")
			case "harness-limit":
				putSkillText(t, s.HarnessContract, strings.Repeat("가", 16001))
			case "project-limit":
				putSkillText(t, project, strings.Repeat("가", 16001))
			case "limits-independent":
				putSkillText(t, s.HarnessContract, strings.Repeat("가", 16000))
				putSkillText(t, project, strings.Repeat("나", 16000))
			}
			_, err := RequestFrame(&s)
			if mode == "limits-independent" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "role contract unreadable") {
				t.Fatalf("invalid contract prepared: %v", err)
			}
			if len(p.requests) != 0 {
				t.Fatal("preparation called provider")
			}
		})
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
	for _, role := range []string{"implementer", "reviewer"} {
		t.Run(role, func(t *testing.T) {
			s, p, contract := theoraRuleSpec(t, role, "enabled")
			s.Lessons = "# Lessons\nFinal lesson marker."
			putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "skills", "check.md"), skillFileText("Check the change", "Check body"))
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			want := repositoryInstructions + "\n\nHarness marker\n\n" + contract +
				"\n\n# Theora repository rules\n\n" + theoraRuleText +
				"\n\n" + roleToolText(s.Role) + "\n\n# Skills\n\n- check: Check the change" +
				languageSection() + "\n\n" + s.Lessons
			if len(p.requests) != 1 || p.requests[0].Instructions != want {
				t.Fatal("expected harness, contract, Theora rules, tool guidance, skills, lessons")
			}
		})
	}
}

func checkLessonsExcludedRoles(t *testing.T) {
	for _, entry := range []struct{ role, stage string }{{"cause", "cause"}, {"designer", "design"}, {"retro", "curate"}, {"retro", "retro"}} {
		role := entry.role
		t.Run(entry.stage, func(t *testing.T) {
			end := roleEnd(role)
			if role == "cause" {
				end = call("submit_cause", `{"prior":[]}`)
			} else if entry.stage == "curate" {
				end = call("submit_digest", `{"content":"done"}`)
			}
			s, p := skillRunSpec(t, role, response(end))
			s.Stage = entry.stage
			if role == "cause" {
				putSkillText(t, filepath.Join(s.RoleContracts, role, "tools.md"), toolAsset(t, role+"/tools.md"))
			}
			s.Lessons = "# Lessons\nMust not enter this role."
			if _, err := Run(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			if len(p.requests) != 1 || strings.Contains(p.requests[0].Instructions, s.Lessons) {
				t.Fatal("lessons entered a role without independent code review or implementation")
			}
		})
	}
}

func checkSharedToolsForRepositoryRoles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"implementer", "reviewer", "designer"} {
		for _, mode := range []string{"theora", "other-target", "project"} {
			t.Run(name+"/"+mode, func(t *testing.T) { sharedToolsRun(t, name, mode) })
		}
	}
	t.Run("other-roles", sharedToolsOtherRoles)
	t.Run("unreadable", sharedToolsUnreadable)
}

func sharedToolsUnreadable(t *testing.T) {
	for _, name := range []string{"implementer", "reviewer", "designer"} {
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

func sharedToolsFailure(t *testing.T, role, source, relative, mode string) {
	s, p := skillRunSpec(t, role, response(roleEnd(role)))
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
	if role == "designer" && relative == "tools.md" {
		if err != nil || len(p.requests) != 1 {
			t.Fatalf("unused worktree guidance blocked a chat: error=%v requests=%d", err, len(p.requests))
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), "role contract unreadable") || len(p.requests) != 0 {
		t.Fatalf("error=%v requests=%d", err, len(p.requests))
	}
}

func sharedToolsOtherRoles(t *testing.T) {
	for _, stage := range []string{"retro", "curate"} {
		t.Run(stage, func(t *testing.T) {
			end := call("submit_cards", `{"cards":[]}`)
			if stage == "curate" {
				end = call("submit_digest", `{"content":"done"}`)
			}
			s, p := skillRunSpec(t, "retro", response(end))
			s.Stage = stage
			putSkillText(t, filepath.Join(s.RoleContracts, "retro", "digest.md"), s.Instructions)
			s.CheckCards = func(cards []Card) error { return ValidateCards(cards, nil) }
			if err := os.Remove(filepath.Join(s.RoleContracts, "tools.md")); err != nil {
				t.Fatal(err)
			}
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			if len(p.requests) != 1 || p.requests[0].Instructions != repositoryInstructions+"\n\nTest harness marker\n\n"+s.Instructions+"\n\n"+toolGuidance(s)+languageSection() {
				t.Fatal("tools changed a non-repository role")
			}
		})
	}
}

func sharedToolsRun(t *testing.T, role, mode string) {
	s, p, planning := sharedToolsSpec(t, role, mode)
	s.TheoraRules = mode != "other-target"
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, s.HarnessContract, "Harness marker")
	rules := toolAsset(t, role+"/theora.md")
	putSkillText(t, filepath.Join(s.RoleContracts, role, "theora.md"), rules)
	bodies := map[string]string{}
	for _, relative := range []string{"tools.md", filepath.Join("implementer", "tools.md"), filepath.Join("reviewer", "tools.md"), filepath.Join("designer", "tools.md")} {
		bodies[relative] = toolAsset(t, relative)
		putSkillText(t, filepath.Join(s.RoleContracts, relative), bodies[relative])
	}
	contract := toolAsset(t, role+"/agent.md")
	putSkillText(t, filepath.Join(s.RoleContracts, role, "agent.md"), contract)
	skillDir := filepath.Join(s.RoleContracts, role, "skills")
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
	checkSharedToolsRequests(t, p, planning)
	want := repositoryInstructions + "\n\nHarness marker\n\n" + contract
	if mode == "theora" {
		want += "\n\n# Theora repository rules\n\n" + rules
	}
	want += "\n\n# Tools"
	if role != "designer" {
		want += "\n\n" + bodies["tools.md"]
	}
	want += "\n\n" + bodies[filepath.Join(role, "tools.md")]
	want += "\n\n# Skills\n\n- check: Check marker"
	for _, entry := range planning {
		want += "\n- " + entry.Name + ": " + entry.Description
	}
	want += languageSection()
	got := p.requests[0].Instructions
	if got != want || strings.Count(got, "# Tools\n") != 1 || strings.Contains(got, "Project tools") || strings.Contains(got, "Project shared tools") {
		t.Fatalf("wrong assembly: %q", got)
	}
	assertSharedToolBodies(t, got, role, bodies)
}

func sharedToolsSpec(t *testing.T, role, mode string) (Spec, *queuedProvider, []Skill) {
	if role != "designer" || mode != "theora" {
		s, p := skillRunSpec(t, role, response(roleEnd(role)))
		return s, p, nil
	}
	draft := call("skill", `{"name":"draft"}`)
	draft.CallID = "draft"
	check := call("skill", `{"name":"sketch-review"}`)
	check.CallID = "sketch-review"
	s, p := skillRunSpec(t, role, response(draft), response(check), response(roleEnd(role)))
	var planning []Skill
	for _, name := range []string{"draft", "sketch-review"} {
		text := toolAsset(t, role+"/skills/"+name+".md")
		entry, err := parseSkill(name, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		putSkillText(t, filepath.Join(s.RoleContracts, role, "skills", name+".md"), text)
		planning = append(planning, entry)
	}
	return s, p, planning
}

func checkSharedToolsRequests(t *testing.T, p *queuedProvider, planning []Skill) {
	if len(p.requests) != 1+len(planning) {
		t.Fatalf("requests=%d", len(p.requests))
	}
	for i, entry := range planning {
		if got := skillOutput(t, p.requests[i+1].Items, entry.Name); got != entry.Body {
			t.Fatalf("%s guidance did not reach the next provider request: %q", entry.Name, got)
		}
	}
}

func assertSharedToolBodies(t *testing.T, got, role string, bodies map[string]string) {
	for relative, body := range bodies {
		count := 0
		if (role != "designer" && relative == "tools.md") || relative == filepath.Join(role, "tools.md") {
			count = 1
		}
		if strings.Count(got, body) != count {
			t.Errorf("%s body count=%d want=%d", relative, strings.Count(got, body), count)
		}
	}
}

const theoraRuleText = "Repository rules marker.\n원문 그대로.\n"

func theoraRuleSpec(t *testing.T, role, mode string) (Spec, *queuedProvider, string) {
	s, p := skillRunSpec(t, role, response(roleEnd(role)))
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
		putSkillText(t, filepath.Join(s.ProjectContracts, "roles", role, "theora.md"), "Project rules must not enter")
	}
	return s, p, contract
}
