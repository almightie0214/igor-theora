package agent

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const theoraRuleText = "Repository rules marker.\n원문 그대로.\n"

func TestTheoraRulesOnlyForTheora(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"implementer", "reviewer", "designer"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			for _, mode := range []string{"enabled", "disabled", "project", "missing", "directory", "link", "disabled-directory"} {
				t.Run(mode, func(t *testing.T) { theoraRuleRun(t, role, mode) })
			}
		})
	}
}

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

func theoraRuleRun(t *testing.T, role, mode string) {
	s, p, contract := theoraRuleSpec(t, role, mode)
	_, err := Run(context.Background(), s)
	if mode == "directory" || mode == "link" {
		if err == nil || !strings.Contains(err.Error(), "role contract unreadable") || len(p.requests) != 0 {
			t.Fatalf("error=%v requests=%d", err, len(p.requests))
		}
		return
	}
	if err != nil || len(p.requests) != 1 {
		t.Fatalf("error=%v requests=%d", err, len(p.requests))
	}
	want := repositoryInstructions + "\n\nHarness marker\n\n" + contract
	if mode == "enabled" {
		want += "\n\n# Theora repository rules\n\n" + theoraRuleText
	}
	want += "\n\n" + roleToolText(role)
	if got := p.requests[0].Instructions; got != want {
		t.Fatalf("instructions=%q want=%q", got, want)
	}
}

func TestTheoraRulesInstructionOrder(t *testing.T) {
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

func TestContractLengthBeforeAppend(t *testing.T) {
	t.Parallel()
	for _, size := range []int{3999, (64 << 10) - 1, (64 << 10) + 1} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			s, p := skillRunSpec(t, "implementer", response(call("submit", `{"summary":"done","tests_run":[]}`)))
			s.TheoraRules = true
			contract := strings.Repeat("x", size)
			rules := strings.Repeat("Long rules. ", 1000)
			putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "agent.md"), contract)
			putSkillText(t, filepath.Join(s.RoleContracts, s.Role, "theora.md"), rules)
			_, err := Run(context.Background(), s)
			if size < 4000 || size > 64<<10 {
				if err == nil || !strings.Contains(err.Error(), "role contract must contain") || len(p.requests) != 0 {
					t.Fatalf("size=%d error=%v requests=%d", size, err, len(p.requests))
				}
				return
			}
			if err != nil || len(p.requests) != 1 {
				t.Fatalf("size=%d error=%v requests=%d", size, err, len(p.requests))
			}
			want := contract + "\n\n# Theora repository rules\n\n" + rules + "\n\n" + roleToolText(s.Role)
			if p.requests[0].Instructions != want {
				t.Fatal("large valid contract or appended rules changed")
			}
		})
	}
}

func TestBaseContractsLackTheoraRules(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"implementer", "reviewer", "designer"} {
		text := toolAsset(t, role+"/agent.md")
		for _, word := range []string{"structurecheck", "core/policy", "t.Helper", "REVIEW-PROTOCOL", "OPERATOR-BRIEF", "7470", "recover, recovery", "## Direction check", "submit scope notice:", "Previous attempt findings are context", "read_file uses", "read_file starts", "Use search to locate", "Use write_file", "The run tool accepts", "Your tools are read_file", "The available tools are read_file", "Use reply(text, draft_action)", "When reply schema offers decision"} {
			if strings.Contains(text, word) {
				t.Errorf("%s base contract retains moved rule %q", role, word)
			}
		}
		if toolGuidance(role) != "" {
			t.Errorf("%s retains code tool guidance", role)
		}
	}
	for file, name := range map[string]string{"loop.go": "toolInstructions", "designer.go": "designerToolInstructions", "maestro.go": "consultToolInstructions"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), name) {
			t.Errorf("%s retains %s", file, name)
		}
	}
}

func roleContractContent(t *testing.T, role, base string) string {
	if !strings.Contains(" "+repositoryRoles+" ", " "+role+" ") {
		return base
	}
	rules := toolAsset(t, role+"/theora.md")
	if n := len([]rune(base + rules)); n > 20000 {
		t.Errorf("%s agent.md + theora.md has %d characters; want at most 20000", role, n)
	}
	spec, _ := testSpec(t)
	spec.Role, spec.RoleContracts, spec.TheoraRules = role, filepath.Join("..", "..", "roles"), true
	s, err := prepareSpec(spec)
	if err != nil {
		t.Fatal(err)
	}
	return s.Instructions
}

func TestReviewerCodeBudgetInstructions(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{true, false} {
		s, p := testSpec(t, response(roleEnd("reviewer")))
		s.Role, s.RoleContracts, s.TheoraRules = "reviewer", filepath.Join("..", "..", "roles"), enabled
		if _, err := Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		if len(p.requests) != 1 {
			t.Fatalf("requests=%d", len(p.requests))
		}
		count := 0
		if enabled {
			count = 1
		}
		for _, text := range []string{
			"Read the packet's `# Code size budget` and flag excessive growth.",
			"Review code quality; the engine automatically approves and records line counts; Maestro judges `sqlite_tables`/`core_packages` overruns.",
		} {
			if got := strings.Count(p.requests[0].Instructions, text); got != count {
				t.Errorf("TheoraRules=%t instruction %q count=%d want=%d", enabled, text, got, count)
			}
		}
	}
}

func TestRoleContractsTheoraContent(t *testing.T) {
	t.Parallel()
	for role, words := range map[string][]string{
		"implementer": {"DESIGN is the Phase 1 authority", "Rules the Theora gate checks mechanically", "t.Helper()", "600", "900", "structurecheck", "core/policy", "Do not import the retired core"},
		"reviewer":    {"Read the packet's `# Code size budget` and flag excessive growth.", "Review code quality; the engine automatically approves and records line counts; Maestro judges `sqlite_tables`/`core_packages` overruns.", "Read docs/core/REVIEW-PROTOCOL.md and follow it", "revision: <reviewed 40-character HEAD> clean", "REVIEW-PROTOCOL §0", "OPERATOR-BRIEF §2", "7470", "external races", "self-changing engine activation", "operational transition", "other Goals' spec/allowed/touches conflicts", "Check the design's import directions"},
		"designer":    {"Then read the sections relevant to this request and section 3 for budgets and rules; do not read DESIGN from beginning to end.", "DESIGN is the Phase 1 authority", "UI design standard", "UI/UX principles", "REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자", "Never list `theora.budget.json`", "Maestro judges table", "including section 3", "t.Helper()"},
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", "roles", role, "theora.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, word := range words {
			if !strings.Contains(text, word) {
				t.Errorf("%s rules missing %q", role, word)
			}
		}
		if strings.Contains(text, "When the target is Theora") || strings.Contains(text, "For Theora,") {
			t.Errorf("%s rules retain the target condition", role)
		}
	}
}
