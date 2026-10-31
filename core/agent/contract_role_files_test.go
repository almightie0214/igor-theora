package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "theora-agent-home-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func TestRoleFiles(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RoleContractsLength", checkRoleContractsLength},
		{"RoleSkillFilesValid", checkRoleSkillFilesValid},
		{"CauseInstructions", checkCauseInstructions},
		{"AdvisorInstructions", checkAdvisorInstructions},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkRoleContractsLength(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "..", "roles", "*", "agent.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("role contracts: %v %d", err, len(files))
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if n := utf8.RuneCount(data); n < 4000 || len(data) > 64<<10 {
			t.Errorf("%s contract has %d characters; want 4000 to 64 KiB", file, n)
		}
	}
}

func checkRoleSkillFilesValid(t *testing.T) {
	t.Parallel()
	// Literal role directories let affected select this package for new skill files.
	for _, role := range []string{"curator", "reviewer", "implementer", "designer"} {
		files, err := filepath.Glob(filepath.Join("..", "..", "roles", role, "skills", "*.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if _, err := readSkill(file); err != nil {
				t.Errorf("%s: %v", file, err)
			}
		}
	}
}

func checkCauseInstructions(t *testing.T) {
	t.Parallel()
	end := call("submit_cause", `{"prior":[{"finding":1,"resolved":true,"reason":"closed at owner"}]}`)
	s, p := skillRunSpec(t, "cause", response(
		call("read_file", `{"path":"source.go"}`), call("diff", `{}`), call("read_output", `{"call_id":"earlier"}`),
		call("run", `{"argv":["go","test"]}`), call("submit_review", `{"prior":[]}`)), response(end))
	s.RoleContracts = filepath.Join("..", "..", "roles")
	s.TheoraRules, s.Cause = true, []int{1}
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, s.HarnessContract, "Cause harness marker")
	putSkillText(t, filepath.Join(s.Worktree, "source.go"), "cause source marker")
	s.BaseCommit, s.CandidateCommit = "base", "tree"
	s.ReadOutput = func(string) (string, error) { return "cause output marker", nil }
	s.executor = &scriptedExecutor{git: func([]string) (string, error) { return "cause diff marker", nil }}
	r, err := Run(context.Background(), s)
	if err != nil || r.Cause == nil || len(p.requests) != 2 {
		t.Fatalf("cause result=%+v requests=%d err=%v", r, len(p.requests), err)
	}
	want := repositoryInstructions + "\n\nCause harness marker\n\n" + toolAsset(t, "cause/agent.md") +
		"\n\n# Tools\n\n" + toolAsset(t, "tools.md") + "\n\n" + toolAsset(t, "cause/tools.md") +
		languageSection()
	if p.requests[0].Instructions != want {
		t.Fatalf("cause instructions contain non-cause contracts or omit harness/tools: %s", p.requests[0].Instructions)
	}
	_, section, _ := strings.Cut(toolAsset(t, "reviewer/agent.md"), "## Prior findings and dispositions\n\n")
	_, fixed, _ := strings.Cut(section, "\n\nA fixed finding ")
	fixed, _, _ = strings.Cut(fixed, "\n\n")
	if strings.Count(p.requests[0].Instructions, "\n\nA fixed finding "+fixed+"\n\n") != 1 {
		t.Fatal("cause request must carry the reviewer fixed criterion paragraph unchanged")
	}
	for name, want := range map[string]string{"read_file": "cause source marker", "diff": "cause diff marker", "read_output": "cause output marker", "run": "unknown tool: run", "submit_review": "unknown tool: submit_review"} {
		if out := skillOutput(t, p.requests[1].Items, name); !strings.Contains(out, want) {
			t.Errorf("%s output=%q want=%q", name, out, want)
		}
	}
	names := []string{}
	for _, tool := range p.requests[0].Tools {
		names = append(names, tool.Name)
		if tool.Name == "submit_cause" {
			var schema struct {
				Properties map[string]json.RawMessage
				Required   []string
			}
			if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
				t.Fatal(err)
			}
			if len(schema.Properties) != 1 || schema.Properties["prior"] == nil || strings.Join(schema.Required, ",") != "prior" {
				t.Fatalf("cause schema=%s", tool.Parameters)
			}
		}
	}
	if strings.Join(names, ",") != "read_file,read_output,list_dir,search,diff,submit_cause" {
		t.Fatalf("cause tools=%v", names)
	}
}
