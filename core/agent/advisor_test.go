//theora:reads roles/advisor/**

package agent

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

func advisorSpec(t *testing.T, kind string, replies ...codex.Response) (Spec, *queuedProvider) {
	s, p := skillRunSpec(t, "advisor", replies...)
	putSkillText(t, filepath.Join(s.RoleContracts, "advisor", "tools.md"), "Advisor tool marker")
	s.AdviceRequest = &AdviceRequest{ID: 7, Kind: kind, Body: "current request", TaskNumber: 12}
	return s, p
}

// validSplitAdvice is a failure submission the advisor contract accepts.
const validSplitAdvice = `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{"title":"t","spec":"s","touches":["source"]}],"integration_spec":"integrate the original outcome"}}`

func checkAdvisorTools(t *testing.T) {
	s, p := advisorSpec(t, "decision", response(
		call("read_file", `{"path":"source.txt"}`), call("list_dir", `{"path":"."}`),
		call("search", `{"pattern":"source"}`), call("read_output", `{"call_id":"earlier"}`),
		call("write_file", `{"path":"source.txt","content":"bad"}`), call("run", `{"argv":["go","test"]}`),
		call("diff", `{}`), call("submit_review", `{}`),
		call("look", `{"evidence":"look-1.png"}`), call("skill", `{"name":"check"}`), call("mcp__arm__hidden", `{}`)),
		response(call("submit_advice", `{"request_id":7,"verdict":"ok"}`), call("read_file", `{"path":"missing.txt"}`)))
	putSkillText(t, filepath.Join(s.Worktree, "source.txt"), "advisor source marker")
	s.executor = &scriptedExecutor{git: func(argv []string) (string, error) {
		if strings.Contains(strings.Join(argv, " "), "--ignored") {
			return "", nil
		}
		return "H source.txt\x00", nil
	}}
	s.ReadOutput = func(string) (string, error) { return "advisor output marker", nil }
	s.Look = func(context.Context, LookRequest) (string, codex.Image, error) {
		t.Fatal("advisor invoked look")
		return "", codex.Image{}, nil
	}
	putSkillText(t, filepath.Join(s.RoleContracts, "advisor", "skills", "check.md"), skillFileText("Check", "Not an advisor tool"))
	s.MCP = &MCPSession{tools: map[string]mcpTool{"mcp__arm__hidden": {spec: codex.ToolSpec{Name: "mcp__arm__hidden"}}}}
	result, err := Run(t.Context(), s)
	if err != nil || result.Advice == nil || result.Advice.Verdict != "ok" || len(p.requests) != 2 {
		t.Fatalf("result=%+v requests=%d err=%v", result, len(p.requests), err)
	}
	var names []string
	for _, tool := range p.requests[0].Tools {
		names = append(names, tool.Name)
	}
	if strings.Join(names, ",") != "read_file,read_output,list_dir,search,submit_advice" {
		t.Fatalf("advisor tools: %v", names)
	}
	for name, want := range map[string]string{
		"read_file": "advisor source marker", "list_dir": "source.txt", "search": "source.txt:1:advisor source marker", "read_output": "advisor output marker",
		"write_file": "unknown tool: write_file", "run": "unknown tool: run", "diff": "unknown tool: diff",
		"submit_review": "unknown tool: submit_review", "look": "unknown tool: look", "skill": "unknown tool: skill", "mcp__arm__hidden": "unknown tool: mcp__arm__hidden",
	} {
		if out := skillOutput(t, p.requests[1].Items, name); !strings.Contains(out, want) {
			t.Errorf("%s: %q want %q", name, out, want)
		}
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "source.txt"))
	if err != nil || string(data) != "advisor source marker" {
		t.Fatalf("advisor changed source: %q %v", data, err)
	}
	assertAnsweredCalls(t, result.Conversation.Items)
}

func checkAdvisorSubmission(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := lang.Save(home, "ko"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ kind, raw string }{
		{"decision", `{"request_id":7,"verdict":"ok"}`},
		{"decision", `{"request_id":7,"verdict":"redirect","instruction":"use existing owner"}`},
		{"question", `{"request_id":7,"verdict":"answer","summary":"existing rule applies","instruction":"use existing owner"}`},
		{"question", `{"request_id":7,"verdict":"human","category":"login","need":"credentials absent","recommendation":"log in","reason":"requires human credentials"}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"separate concerns","instruction":"add a prerequisite","split":{"tasks":[{"title":"Extract boundary","spec":"Keep the original tests","deps":[],"touches":["core/source.go"],"allowed":["core/"],"checks":[],"brief":{"why":"source boundary","what":"extract source","how":"reuse owner"}}],"integration_spec":"Integrate while keeping the original outcome"}}`},
	} {
		t.Run(tc.kind+tc.raw, func(t *testing.T) {
			submission := call("submit_advice", tc.raw)
			submission.CallID = "advice-actual-42"
			s, _ := advisorSpec(t, tc.kind, response(submission))
			result, err := Run(t.Context(), s)
			var want Advice
			if err := decodeArguments(tc.raw, &want); err != nil {
				t.Fatal(err)
			}
			want.CallID = "advice-actual-42"
			if want.Verdict == "human" {
				want.Display = "T-12 · 필요: " + want.Need + "\n이유: " + want.Reason + "\n추천: " + want.Recommendation
			}
			if err != nil || result.Kind != "submit_advice" || !reflect.DeepEqual(result.Advice, &want) {
				t.Fatalf("advice=%+v err=%v want=%+v", result.Advice, err, want)
			}
		})
	}
	checkAdvisorRejectedSubmissions(t)
	t.Run("missing call identity", checkAdvisorCallIdentity)
}

func checkAdvisorCallIdentity(t *testing.T) {
	first := call("submit_advice", validSplitAdvice)
	first.CallID = ""
	last := first
	last.CallID = "actual-advice-call"
	s, p := advisorSpec(t, "failure", response(first), response(last))
	result, err := Run(t.Context(), s)
	if err != nil || result.Advice == nil || result.Advice.CallID != last.CallID || len(p.requests) != 2 {
		t.Fatalf("missing identity accepted: advice=%+v requests=%d err=%v", result.Advice, len(p.requests), err)
	}
	if out := skillOutput(t, p.requests[1].Items, first.CallID); !strings.Contains(out, "call ID is required") {
		t.Fatalf("missing identity not rejected: %q", out)
	}
}

func checkAdvisorRejectedSubmissions(t *testing.T) {
	for _, tc := range []struct{ kind, raw string }{
		{"decision", `null`}, {"decision", `[]`}, {"decision", `{}`},
		{"decision", `{"request_id":7,"verdict":"ok"} {}`},
		{"decision", `{"request_id":8,"verdict":"ok"}`},
		{"decision", `{"request_id":null,"verdict":"ok"}`},
		{"decision", `{"request_id":7,"verdict":null}`},
		{"decision", `{"request_id":7,"verdict":"ok","summary":null}`},
		{"decision", `{"request_id":7,"verdict":"ok","instruction":null}`},
		{"decision", `{"request_id":7,"verdict":"ok","reason":null}`},
		{"decision", `{"request_id":"7","verdict":"ok"}`},
		{"decision", `{"request_id":7,"verdict":"ok","extra":1}`},
		{"decision", `{"Request_id":7,"verdict":"ok"}`},
		{"decision", `{"request_id":7,"verdict":"answer","summary":"s","instruction":"i"}`},
		{"decision", `{"request_id":7,"verdict":"redirect","instruction":" \t"}`},
		{"question", `{"request_id":7,"verdict":"ok"}`},
		{"question", `{"request_id":7,"verdict":"unknown","summary":"s","instruction":"i"}`},
		{"question", `{"request_id":7,"verdict":"answer","summary":" ","instruction":"i"}`},
		{"question", `{"request_id":7,"verdict":"answer","summary":"s","instruction":" "}`},
		{"question", `{"request_id":7,"verdict":"human","summary":"s","instruction":"i","reason":" "}`},
		{"failure", `{"request_id":8,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{"id":"a","title":"t","spec":"s","touches":["x"]}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"ok"}`},
		{"failure", `{"request_id":7,"verdict":"answer","summary":"s","instruction":"i"}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":" ","instruction":"i","split":{"tasks":[{"id":"a","title":"t","spec":"s","touches":["x"]}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":" ","split":{"tasks":[{"id":"a","title":"t","spec":"s","touches":["x"]}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","call_id":"forged","split":{"tasks":[{"id":"a","title":"t","spec":"s","touches":["x"]}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i"}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":null}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":[]}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{"id":"a","title":"t","spec":"s","touches":["a"]}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{"title":"t","spec":"s","touches":["a"]}],"integration_spec":" "}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{"title":"t","spec":"s","touches":[null]}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{"title":"t","spec":"s","touches":["a"],"deps":"a"}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{"tasks":[{"title":"t","spec":"s","touches":["a"],"goal":"other"}],"integration_spec":"i"}}`},
		{"failure", `{"request_id":7,"verdict":"continue","reason":"r","instruction":"i"}`},
		{"failure", `{"request_id":7,"verdict":"human","category":"outcome","need":"n","reason":"r","recommendation":"x"}`},
		{"decision", `{"request_id":7,"verdict":"split","reason":"r","instruction":"i","split":{}}`},
	} {
		t.Run(tc.kind+tc.raw, func(t *testing.T) {
			valid := `{"request_id":7,"verdict":"ok"}`
			if tc.kind == "question" {
				valid = `{"request_id":7,"verdict":"answer","summary":"s","instruction":"i"}`
			}
			if tc.kind == "failure" {
				valid = validSplitAdvice
			}
			s, p := advisorSpec(t, tc.kind, response(call("submit_advice", tc.raw)), response(call("submit_advice", valid)))
			result, err := Run(t.Context(), s)
			if err != nil || result.Advice == nil || len(p.requests) != 2 {
				t.Fatalf("rejected submission did not continue: %+v err=%v requests=%d", result, err, len(p.requests))
			}
			if out := skillOutput(t, p.requests[1].Items, "submit_advice"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatalf("invalid submission accepted: %s", out)
			}
		})
	}
}

func checkAdvisorInvalidRequest(t *testing.T) {
	for _, request := range []*AdviceRequest{nil, {ID: 0, Kind: "decision", Body: "body"}, {ID: 7, Kind: "wrong", Body: "body"}, {ID: 7, Kind: "question", Body: " "}} {
		s, p := advisorSpec(t, "decision")
		s.AdviceRequest = request
		if _, err := Run(t.Context(), s); err == nil || len(p.requests) != 0 {
			t.Fatalf("invalid request started provider: %+v err=%v requests=%d", request, err, len(p.requests))
		}
	}
}

func checkAdvisorInstructions(t *testing.T) {
	for _, source := range []string{"arm", "project", "theora", "short", "missing-tools"} {
		t.Run(source, func(t *testing.T) { checkAdvisorContractSource(t, source) })
	}
}

func checkAdvisorContractSource(t *testing.T, source string) {
	s, p := advisorSpec(t, "decision", response(call("submit_advice", `{"request_id":7,"verdict":"ok"}`)))
	s.RoleContracts = filepath.Join(repoRoot(), "roles")
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, s.HarnessContract, "Advisor harness marker")
	s.ProjectContracts, s.ArmContracts = t.TempDir(), t.TempDir()
	contract := toolAsset(t, "advisor/agent.md")
	if source == "arm" || source == "project" || source == "short" {
		root := s.ProjectContracts
		if source == "arm" {
			root = s.ArmContracts
		}
		contract = strings.Repeat(source+" advisor contract. ", 300)
		if source == "short" {
			contract = "short advisor contract"
		}
		putSkillText(t, filepath.Join(root, "roles", "advisor", "agent.md"), contract)
		putSkillText(t, filepath.Join(root, "roles", "advisor", "tools.md"), "Must not enter instructions")
	}
	if source == "missing-tools" {
		s.RoleContracts = t.TempDir()
		putSkillText(t, filepath.Join(s.RoleContracts, "advisor", "agent.md"), contract)
	}
	_, err := Run(t.Context(), s)
	if source == "short" || source == "missing-tools" {
		if err == nil || len(p.requests) != 0 {
			t.Fatalf("invalid contract started: err=%v requests=%d", err, len(p.requests))
		}
		return
	}
	if err != nil || len(p.requests) != 1 {
		t.Fatalf("advisor contract run: %v requests=%d", err, len(p.requests))
	}
	want := repositoryInstructions + "\n\nAdvisor harness marker\n\n" + contract + "\n\n# Tools\n\n" + toolAsset(t, "advisor/tools.md") + languageSection()
	if p.requests[0].Instructions != want {
		t.Fatalf("advisor must use its own selected contract and engine tools only: %s", p.requests[0].Instructions)
	}
}
