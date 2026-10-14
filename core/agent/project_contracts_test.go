package agent

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProjectRoleContractOverridesTheora(t *testing.T) {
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

func TestProjectHarnessInstructionsOverrideTheora(t *testing.T) {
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

func TestProjectContractUnreadableFails(t *testing.T) {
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

func TestProjectRoleContractShortFails(t *testing.T) {
	t.Parallel()
	s, p := skillRunSpec(t, "reviewer")
	s.ProjectContracts = t.TempDir()
	putSkillText(t, filepath.Join(s.ProjectContracts, "roles", s.Role, "agent.md"), strings.Repeat("가", 3999))
	_, err := Run(context.Background(), s)
	if err == nil || !strings.Contains(err.Error(), "role contract must contain at least 4000 characters and at most 64 KiB") || len(p.requests) != 0 {
		t.Fatalf("error=%v requests=%d", err, len(p.requests))
	}
}

func TestProjectRoleContractSizeLimit(t *testing.T) {
	t.Parallel()
	s, p := skillRunSpec(t, "reviewer")
	s.ProjectContracts = t.TempDir()
	putSkillText(t, filepath.Join(s.ProjectContracts, "roles", s.Role, "agent.md"), strings.Repeat("x", (64<<10)+1))
	_, err := Run(context.Background(), s)
	if err == nil || !strings.Contains(err.Error(), "role contract must contain at least 4000 characters and at most 64 KiB") || len(p.requests) != 0 {
		t.Fatalf("error=%v requests=%d", err, len(p.requests))
	}
}

func TestProjectHarnessTooLongSkipped(t *testing.T) {
	t.Parallel()
	s, p := skillRunSpec(t, "implementer", response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.ProjectContracts = t.TempDir()
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, s.HarnessContract, "Theora fallback must not enter")
	putSkillText(t, filepath.Join(s.ProjectContracts, "AGENTS.md"), strings.Repeat("가", 16001))
	var logs bytes.Buffer
	s.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if text := p.requests[0].Instructions; strings.Contains(text, repositoryInstructions) || strings.Contains(text, "Theora fallback must not enter") || strings.Contains(text, "가") {
		t.Fatal("oversized project harness or fallback entered", text)
	}
	if strings.Count(logs.String(), `"level":"WARN"`) != 1 || !strings.Contains(logs.String(), "harness instructions skipped") || !strings.Contains(logs.String(), "more than 16000 characters") {
		t.Fatal(logs.String())
	}
}
