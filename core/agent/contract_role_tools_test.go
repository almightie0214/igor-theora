package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

func TestRoleTools(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"MaestroInvalidArgumentsAndToolBoundary", checkMaestroInvalidArgumentsAndToolBoundary},
		{"BrieferToolsAndTerminal", checkBrieferToolsAndTerminal},
		{"SubmitDigestEndsRun", checkSubmitDigestEndsRun},
		{"RetroCardsValidation", checkRetroCardsValidation},
		{"LibrarianFiles", checkLibrarianFiles},
		{"LibrarianSubmission", checkLibrarianSubmission},
		{"LibrarianInvalidSubmission", checkLibrarianInvalidSubmission},
		{"CheckerFiles", checkCheckerFiles},
		{"CheckerRun", checkCheckerRun},
		{"CheckerSubmission", checkCheckerSubmission},
		{"ReviewerHasNoWriteOrRunTools", checkReviewerHasNoWriteOrRunTools},
		{"DesignerNewChat", checkDesignerNewChat},
		{"DesignerNewChatArguments", checkDesignerNewChatArguments},
		{"hidden lane tools", checkHiddenLaneTools},
		{"fixed tools exclusion", checkExcludedTools},
		{"candidate tool roles", checkCandidateToolRoles},
		{"arm contracts", checkArmContracts},
		{"invalid arm contracts", checkInvalidArmContracts},
		{"look input boundary", checkLookInputBoundary},
		{"look image lifetime", checkLookImageLifetime},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkLibrarianFiles(t *testing.T) {
	s := Spec{Role: "librarian", Worktree: t.TempDir()}
	putSkillText(t, filepath.Join(s.Worktree, "source.txt"), "source")
	for _, name := range []string{"write_file", "edit_file", "delete_file"} {
		putSkillText(t, filepath.Join(s.Worktree, "docs/wiki/page.md"), "first")
		out, denied := invokeTool(t, s, name, ruleWriteArgs(name, "docs/wiki/page.md", "first", "next"))
		if denied || strings.HasPrefix(out, "tool_error:") {
			t.Fatalf("%s: %s denied=%v", name, out, denied)
		}
		for _, path := range []string{"source.txt", "docs/wiki/human/page.md", "docs/wiki/Human/page.md", "docs/wikimore/page.md", "docs/wiki/human./page.md", "Docs/wiki/Core.md", "docs/Wiki/Core.md", "docs/wiki./Core.md", "docs/wiki /Core.md", "docs./wiki/Core.md", "docs /wiki/Core.md"} {
			out, denied = invokeTool(t, s, name, ruleWriteArgs(name, path, "source", "changed"))
			if !denied {
				t.Fatalf("%s %s allowed: %s", name, path, out)
			}
		}
	}
	out, denied := invokeTool(t, s, "read_file", map[string]any{"path": "source.txt"})
	if denied || !strings.Contains(out, "1: source") {
		t.Fatalf("repository read: %s", out)
	}
	out, _ = invokeTool(t, s, "run", map[string]any{"argv": []string{"go", "version"}})
	if !strings.HasPrefix(out, "unknown tool:") {
		t.Fatalf("librarian run: %s", out)
	}
	t.Run("link into human", func(t *testing.T) {
		putSkillText(t, filepath.Join(s.Worktree, "docs/wiki/human/kept.md"), "human text")
		if err := os.Symlink("human", filepath.Join(s.Worktree, "docs/wiki/link")); err != nil {
			t.Skipf("cannot create directory symlink: %v", err)
		}
		for _, name := range []string{"write_file", "edit_file", "delete_file"} {
			out, denied := invokeTool(t, s, name, ruleWriteArgs(name, "docs/wiki/link/kept.md", "human text", "bad"))
			if !denied {
				t.Fatalf("%s followed human link: %s", name, out)
			}
		}
		data, err := os.ReadFile(filepath.Join(s.Worktree, "docs/wiki/human/kept.md"))
		if err != nil || string(data) != "human text" {
			t.Fatalf("human content changed: %q %v", data, err)
		}
	})
}

func checkLibrarianSubmission(t *testing.T) {
	s, p := skillRunSpec(t, "librarian", response(call("submit_wiki", `{"summary":"first"}`)), response(call("submit_wiki", `{"summary":"fixed"}`), call("write_file", `{"path":"docs/wiki/late.md","content":"bad"}`)))
	checked := 0
	s.CheckWiki = func() error {
		checked++
		if checked == 1 {
			return fmt.Errorf("broken wiki link")
		}
		return nil
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit_wiki" || r.Wiki == nil || r.Wiki.Summary != "fixed" || checked != 2 {
		t.Fatalf("wiki submission: %+v %v checked=%d", r, err, checked)
	}
	if out := skillOutput(t, p.requests[1].Items, "submit_wiki"); !strings.HasPrefix(out, "tool_error:") {
		t.Fatalf("rejection not delivered: %s", out)
	}
	var names []string
	for _, tool := range p.requests[0].Tools {
		names = append(names, tool.Name)
	}
	if strings.Join(names, ",") != "read_file,list_dir,search,write_file,edit_file,delete_file,submit_wiki" {
		t.Fatalf("librarian tools: %v", names)
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "docs/wiki/late.md")); !os.IsNotExist(err) {
		t.Fatalf("trailing call executed: %v", err)
	}
}

func checkLibrarianInvalidSubmission(t *testing.T) {
	for _, raw := range []string{`{}`, `{"summary":" "}`, `{"summary":null}`, `{"summary":4}`, `{"summary":"ok","extra":1}`} {
		l := loop{spec: Spec{CheckWiki: func() error { t.Fatal("invalid input reached validator"); return nil }}}
		done, out, err := l.wikiCall(call("submit_wiki", raw))
		if done || err != nil || !strings.HasPrefix(out, "tool_error:") {
			t.Fatalf("invalid submit %s: done=%v out=%s err=%v", raw, done, out, err)
		}
	}
	l := loop{}
	if done, out, _ := l.wikiCall(call("submit_wiki", `{"summary":"ok"}`)); done || !strings.HasPrefix(out, "tool_error:") {
		t.Fatalf("missing validator: done=%v out=%s", done, out)
	}
}

func checkDesignerNewChat(t *testing.T) {
	s, p := testSpec(t, response(call("reply", `{"text":"done"}`)))
	s.Role = "designer"
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, tool := range p.requests[0].Tools {
		if tool.Name != "new_chat" {
			continue
		}
		var schema struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				Type  string `json:"type"`
				Items struct {
					Type string `json:"type"`
				} `json:"items"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(schema.Required, []string{"text"}) || schema.Properties["text"].Type != "string" || schema.Properties["attachments"].Type != "array" || schema.Properties["attachments"].Items.Type != "string" {
			t.Fatalf("new_chat schema: %s", tool.Parameters)
		}
		return
	}
	t.Fatal("designer did not advertise new_chat")
}

func checkDesignerNewChatArguments(t *testing.T) {
	l := newAssistantLoop(t, t.TempDir())
	l.spec.Design = &draftRecorder{out: "unexpected"}
	for _, raw := range []string{`{}`, `null`, `{"text":null}`, `{"text":" "}`, `{"text":4}`, `{"text":"topic","extra":1}`, `{"text":"topic"} {}`, `{"text":"topic","attachments":"memo.txt"}`, `{"text":"topic","attachments":[4]}`, `{"text":"topic","attachments":[null]}`, `{"text":"topic","attachments":null}`} {
		t.Run(raw, func(t *testing.T) {
			done, out, err := l.assistantCall(t.Context(), call("new_chat", raw))
			if err != nil || done || !strings.HasPrefix(out, "tool_error: ") || strings.Contains(out, "extra") {
				t.Fatalf("invalid new_chat: done=%v out=%q err=%v", done, out, err)
			}
		})
	}
}

func checkCheckerFiles(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "checker", Worktree: t.TempDir(), TempDir: t.TempDir()}
	putSkillText(t, filepath.Join(s.Worktree, "app.txt"), "landed app")
	putSkillText(t, filepath.Join(s.Worktree, "{tmp}", "literal.txt"), "worktree literal")
	s.executor = &scriptedExecutor{git: func(argv []string) (string, error) {
		if strings.Contains(strings.Join(argv, " "), "--ignored") {
			return "", nil
		}
		if argv[len(argv)-1] == "{tmp}" {
			return "{tmp}/literal.txt\x00", nil
		}
		return "app.txt\x00", nil
	}}
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"read_file", map[string]any{"path": "app.txt"}, "1: landed app"},
		{"list_dir", map[string]any{"path": "."}, "app.txt"},
		{"search", map[string]any{"pattern": "landed"}, "app.txt:1:landed app"},
		{"write_file", map[string]any{"path": "{tmp}/capture.js", "content": "first"}, "ok"},
		{"read_file", map[string]any{"path": "{tmp}/capture.js"}, "1: first"},
		{"list_dir", map[string]any{"path": "{tmp}"}, "capture.js"},
		{"edit_file", map[string]any{"path": "{tmp}/capture.js", "old": "first", "new": "next"}, "1: next"},
		{"search", map[string]any{"path": "{tmp}", "pattern": "worktree"}, "{tmp}/literal.txt:1:worktree literal"},
		{"delete_file", map[string]any{"path": "{tmp}/capture.js"}, "ok"},
	} {
		out, denied := invokeTool(t, s, tc.name, tc.args)
		if denied || !strings.Contains(out, tc.want) {
			t.Fatalf("%s: %q denied=%v", tc.name, out, denied)
		}
	}
	for _, name := range []string{"write_file", "edit_file", "delete_file"} {
		out, denied := invokeTool(t, s, name, ruleWriteArgs(name, "app.txt", "landed app", "changed"))
		if !denied || !strings.HasPrefix(out, "tool_denied:") {
			t.Fatalf("%s allowed worktree write: %q", name, out)
		}
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "app.txt"))
	if err != nil || string(data) != "landed app" {
		t.Fatalf("worktree changed: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(s.TempDir, "capture.js")); !os.IsNotExist(err) {
		t.Fatalf("temporary deletion failed: %v", err)
	}
}

func checkCheckerRun(t *testing.T) {
	t.Parallel()
	s, p := skillRunSpec(t, "checker", response(call("submit", `{"summary":"bad","tests_run":[]}`), call("ask_user", `{"question":"bad"}`)), response(call("submit_check", `{"items":[]}`)))
	s.TempDir, s.RunAllow = t.TempDir(), [][]string{{"node", "{tmp}/capture.js"}}
	s.CheckItems = func([]CheckItem) error { return nil }
	ran := false
	s.executor = &scriptedExecutor{run: func(_ context.Context, cwd string, argv []string, opts gate.Options) (gate.CommandResult, error) {
		ran = true
		if cwd != s.Worktree || !reflect.DeepEqual(argv, []string{"node", s.TempDir + "/capture.js"}) || opts.Env["TMPDIR"] != s.TempDir {
			t.Fatalf("cwd=%s argv=%v env=%v", cwd, argv, opts.Env)
		}
		return gate.CommandResult{Stdout: []byte("captured"), ExitCode: 0}, nil
	}}
	out, denied := invokeTool(t, s, "run", map[string]any{"argv": []string{"node", filepath.Join(s.TempDir, "capture.js")}})
	if !denied || ran {
		t.Fatalf("prefix checked after expansion: %q ran=%v", out, ran)
	}
	out, denied = invokeTool(t, s, "run", map[string]any{"argv": []string{"node", "{tmp}/capture.js"}})
	if denied || !ran || !strings.Contains(out, "captured\n[exit 0]") {
		t.Fatalf("allowed command: %q ran=%v", out, ran)
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Check == nil || len(r.Check.Items) != 0 || r.Kind != "submit_check" {
		t.Fatalf("empty check: %+v %v", r, err)
	}
	for _, name := range []string{"submit", "ask_user"} {
		if out := skillOutput(t, p.requests[1].Items, name); !strings.HasPrefix(out, "unknown tool:") {
			t.Fatalf("checker accepted %s: %q", name, out)
		}
	}
	var names []string
	for _, tool := range p.requests[0].Tools {
		names = append(names, tool.Name)
	}
	if strings.Join(names, ",") != "read_file,list_dir,search,write_file,edit_file,delete_file,run,submit_check" {
		t.Fatalf("checker tools: %v", names)
	}
}

func checkCheckerSubmission(t *testing.T) {
	t.Parallel()
	valid := CheckItem{Item: strings.Repeat("항", 200), Result: "pass", Reason: strings.Repeat("이", 600), Evidence: []string{"look-1.png"}}
	for name, change := range map[string]func(*CheckItem){
		"empty item":       func(c *CheckItem) { c.Item = " " },
		"long item":        func(c *CheckItem) { c.Item += "항" },
		"empty reason":     func(c *CheckItem) { c.Reason = "" },
		"long reason":      func(c *CheckItem) { c.Reason += "이" },
		"unknown result":   func(c *CheckItem) { c.Result = "ok" },
		"missing evidence": func(c *CheckItem) { c.Evidence = nil },
		"unknown evidence": func(c *CheckItem) { c.Evidence = []string{"another-run.png"} },
	} {
		t.Run(name, func(t *testing.T) {
			bad := valid
			change(&bad)
			raw, err := json.Marshal(Check{Items: []CheckItem{bad}})
			if err != nil {
				t.Fatal(err)
			}
			checkCheckerSubmissionInput(t, string(raw), valid)
		})
	}
	for _, raw := range []string{`{}`, `{"items":{}}`, `{"items":[{"item":"a","result":"fail","reason":"b","evidence":[],"extra":true}]}`, `{"items":[` + strings.TrimSuffix(strings.Repeat(`{"item":"a","result":"pass","reason":"b","evidence":[]},`, 21), ",") + `]}`} {
		checkCheckerSubmissionInput(t, raw, valid)
	}
}

func checkCheckerSubmissionInput(t *testing.T, invalid string, valid CheckItem) {
	items := make([]CheckItem, 20)
	for i := range items {
		items[i] = valid
		items[i].Result = []string{"pass", "fail", "manual"}[i%3]
	}
	raw, err := json.Marshal(Check{Items: items})
	if err != nil {
		t.Fatal(err)
	}
	s, p := skillRunSpec(t, "checker", response(call("submit_check", invalid)), response(call("submit_check", string(raw)), call("run", `{"argv":["must-not-run"]}`)))
	s.RunAllow = [][]string{{"must-not-run"}}
	s.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		t.Fatal("executed call after terminal")
		return gate.CommandResult{}, nil
	}}
	s.CheckItems = func(items []CheckItem) error {
		for _, item := range items {
			for _, name := range item.Evidence {
				if name != "look-1.png" {
					return fmt.Errorf("unknown run evidence %q", name)
				}
			}
		}
		return nil
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit_check" || r.Check == nil || !reflect.DeepEqual(r.Check.Items, items) || len(p.requests) != 2 {
		t.Fatalf("submission: %+v err=%v requests=%d", r, err, len(p.requests))
	}
	if out := skillOutput(t, p.requests[1].Items, "submit_check"); !strings.HasPrefix(out, "tool_error:") {
		t.Fatalf("invalid submission accepted: %q", out)
	}
}

func checkHiddenLaneTools(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		lane       bool
	}{
		{"delegate", `{"lanes":[{"paths":["a"],"brief":"work"}]}`, false},
		{"ask_user", `{"question":"decide"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t)
			s.Lane = tc.lane
			s.Limits.NoProgressWindow = 100
			for i := 0; i < 10; i++ {
				p.responses = append(p.responses, response(call(tc.name, tc.args)))
			}
			r, err := Run(t.Context(), s)
			assertFailure(t, err, "tool_denied")
			if len(p.requests) != 10 || r.Kind != "" {
				t.Fatalf("requests=%d result=%s", len(p.requests), r.Kind)
			}
			for _, tool := range p.requests[0].Tools {
				if tool.Name == "delegate" || tc.lane && tool.Name == "ask_user" {
					t.Fatalf("hidden tool advertised: %s", tool.Name)
				}
			}
			for _, req := range p.requests[1:] {
				out := req.Items[len(req.Items)-1].Output
				if !strings.HasPrefix(out, "unknown tool:") {
					t.Fatalf("hidden tool not denied: %q", out)
				}
			}
		})
	}
}

func checkExcludedTools(t *testing.T) {
	hidden := []codex.Item{
		call("write_file", `{"path":"hidden.txt","content":"bad"}`),
		call("delegate", `{"lanes":[{"paths":["a"],"brief":"work"}]}`),
		call("ask_user", `{"question":"must not end"}`),
		call("look", `{"evidence":"look-1.png"}`),
		call("skill", `{"name":"check"}`),
		call("mcp__arm__hidden", `{}`),
		call("save_skill", `{"role":"reviewer","name":"hidden","description":"x","body":"x"}`),
		call("save_tool", `{"name":"hidden","description":"x","files":[{"path":"x","content":"x"}]}`),
	}
	s, p := testSpec(t, response(hidden...), response(roleEnd("implementer")))
	s.Delegate = func(context.Context, []Lane) (string, error) {
		t.Fatal("hidden delegate called")
		return "", nil
	}
	s.Look = func(context.Context, LookRequest) (string, codex.Image, error) {
		t.Fatal("hidden look called")
		return "", codex.Image{}, nil
	}
	putSkillText(t, filepath.Join(s.RoleContracts, "implementer", "skills", "check.md"), skillFileText("Check", "Hidden body"))
	s.MCP = &MCPSession{tools: map[string]mcpTool{"mcp__arm__hidden": {spec: codex.ToolSpec{Name: "mcp__arm__hidden"}}}}
	for _, item := range hidden {
		s.Without = append(s.Without, item.Name)
	}
	frame, err := RequestFrame(&s)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range frame.Tools {
		for _, item := range hidden {
			if tool.Name == item.Name {
				t.Fatalf("excluded tool advertised: %s", tool.Name)
			}
		}
	}
	// Execution must use the fixed frame, not reassemble tools from this field.
	s.Without = nil
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit" || len(p.requests) != 2 {
		t.Fatalf("excluded calls: result=%+v err=%v requests=%d", r, err, len(p.requests))
	}
	for _, item := range hidden {
		if out := skillOutput(t, p.requests[1].Items, item.CallID); out != "unknown tool: "+item.Name {
			t.Fatalf("excluded %s: %s", item.Name, out)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "hidden.txt")); !os.IsNotExist(err) {
		t.Fatalf("excluded write executed: %v", err)
	}
}

func checkCandidateToolRoles(t *testing.T) {
	for _, role := range []string{"reviewer", "cause", "maestro", "briefer", "curator", "designer", "retro", "checker", "librarian"} {
		for _, tool := range specTools(Spec{Role: role}) {
			if tool.Name == "save_skill" || tool.Name == "save_tool" {
				t.Fatalf("%s advertises %s", role, tool.Name)
			}
		}
	}
	for _, lane := range []bool{false, true} {
		names := map[string]bool{}
		for _, tool := range specTools(Spec{Role: "implementer", Lane: lane}) {
			names[tool.Name] = true
		}
		if !names["save_skill"] || !names["save_tool"] {
			t.Fatalf("lane=%v tools=%v", lane, names)
		}
	}
}

func checkArmContracts(t *testing.T) {
	for _, source := range []string{"arm", "project", "theora"} {
		for _, projectHarness := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/harness=%t", source, projectHarness), func(t *testing.T) {
				armContractRun(t, source, projectHarness)
			})
		}
	}
}

func armContractRun(t *testing.T, source string, projectHarness bool) {
	s, p := skillRunSpec(t, "reviewer", response(call("skill", `{"name":"check"}`)), response(roleEnd("reviewer")))
	s.ArmContracts, s.ProjectContracts = t.TempDir(), t.TempDir()
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	s.TheoraRules = true
	putSkillText(t, s.HarnessContract, "Theora harness")
	putSkillText(t, filepath.Join(s.ArmContracts, "AGENTS.md"), "Arm harness must not enter")
	if source == "arm" {
		putSkillText(t, filepath.Join(s.ArmContracts, "roles", "reviewer", "tools.md"), "Arm tools must not enter")
	}
	harness := "Theora harness"
	if projectHarness {
		harness = "Project harness"
		putSkillText(t, filepath.Join(s.ProjectContracts, "AGENTS.md"), harness)
	}
	selected := map[string]string{"arm": s.ArmContracts, "project": s.ProjectContracts, "theora": s.RoleContracts}[source]
	contract := strings.Repeat(source+" role contract. ", 300)
	for _, entry := range []struct{ dir, name string }{
		{filepath.Join(s.RoleContracts, "reviewer"), "theora"},
		{filepath.Join(s.ProjectContracts, "roles", "reviewer"), "project"},
		{filepath.Join(s.ArmContracts, "roles", "reviewer"), "arm"},
	} {
		putSkillText(t, filepath.Join(entry.dir, "agent.md"), strings.Repeat(entry.name+" role contract. ", 300))
		putSkillText(t, filepath.Join(entry.dir, "skills", "check.md"), skillFileText("Check", entry.name+" skill body"))
		if entry.name == source {
			break
		}
	}
	path, origin, root, err := s.ContractPath(filepath.Join("roles", "reviewer"))
	if err != nil || path == "" || origin != source || root != selected {
		t.Fatalf("selected path=%s source=%s root=%s err=%v", path, origin, root, err)
	}
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	text := p.requests[0].Instructions
	if !strings.HasPrefix(text, repositoryInstructions+"\n\n"+harness+"\n\n"+contract) || !strings.Contains(text, sharedToolBlock("reviewer")) || strings.Contains(text, "Arm harness must not enter") || strings.Contains(text, "Arm tools must not enter") {
		t.Fatalf("wrong contract assembly: %s", text)
	}
	if out := skillOutput(t, p.requests[1].Items, "skill"); out != source+" skill body" {
		t.Fatalf("wrong selected skill body: %s", out)
	}
}

func checkInvalidArmContracts(t *testing.T) {
	for _, mode := range []string{"missing-agent", "agent-directory", "root-link", "short-agent", "skill-link"} {
		t.Run(mode, func(t *testing.T) {
			invalidArmContractRun(t, mode)
		})
	}
}

func invalidArmContractRun(t *testing.T, mode string) {
	s, p := skillRunSpec(t, "reviewer", response(roleEnd("reviewer")))
	s.ArmContracts = t.TempDir()
	dir := filepath.Join(s.ArmContracts, "roles", "reviewer")
	putSkillText(t, filepath.Join(dir, "agent.md"), s.Instructions)
	putSkillText(t, filepath.Join(s.RoleContracts, "reviewer", "skills", "check.md"), skillFileText("Check", "Must not mix"))
	switch mode {
	case "missing-agent", "agent-directory":
		if err := os.Remove(filepath.Join(dir, "agent.md")); err != nil {
			t.Fatal(err)
		}
		if mode == "agent-directory" {
			if err := os.Mkdir(filepath.Join(dir, "agent.md"), 0700); err != nil {
				t.Fatal(err)
			}
		}
	case "root-link":
		link := filepath.Join(t.TempDir(), "contracts")
		toolDirectoryLink(t, s.ArmContracts, link)
		s.ArmContracts = link
	case "short-agent":
		putSkillText(t, filepath.Join(dir, "agent.md"), "short")
	case "skill-link":
		toolDirectoryLink(t, filepath.Join(s.RoleContracts, "reviewer", "skills"), filepath.Join(dir, "skills"))
	}
	_, err := Run(t.Context(), s)
	if mode == "skill-link" {
		if err != nil || len(p.requests) != 1 || strings.Contains(p.requests[0].Instructions, "# Skills") {
			t.Fatalf("invalid skill followed: err=%v requests=%d", err, len(p.requests))
		}
	} else if err == nil || len(p.requests) != 0 {
		t.Fatalf("invalid arm started: err=%v requests=%d", err, len(p.requests))
	}
}

func checkMaestroInvalidArgumentsAndToolBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, args string }{
		{"answer", `{}`}, {"answer", `{"text":null}`}, {"answer", `{"text":42}`}, {"reply", `{"text":" "}`},
		{"escalate", `{"reason":"ok","extra":true}`},
		{"escalate", `{"reason":"design","to":"designer"}`}, {"escalate", `{"reason":"bad","to":null}`},
		{"escalate", `{"reason":"bad","to":42}`}, {"escalate", `{"reason":"bad","to":""}`}, {"retry", `{"text":"bad"}`},
		{"add_goal", `{"goal":[]}`}, {"add_goal", `{"goal":null}`}, {"update_goal", `{"goal":"bad"}`},
		{"retry", `null`}, {"retry", `[]`}, {"retry", `{} {}`},
		{"request_run", `{"argv":[42],"reason":"check"}`}, {"request_run", `{"argv":["go"],"reason":"check","extra":true}`},
		{"request_run", `null`}, {"request_run", `{"argv":["go"],"reason":null}`},
		{"run", `{"argv":["go","version"]}`}, {"write_file", `{"path":"bad","content":"bad"}`},
		{"edit_file", `{}`}, {"delete_file", `{}`}, {"read_output", `{"call_id":"old"}`}, {"diff", `{}`},
		{"submit", `{"summary":"bad","tests_run":[]}`}, {"ask_user", `{"question":"bad"}`},
	} {
		t.Run(tc.name+tc.args, func(t *testing.T) {
			s, p := testSpec(t, response(call(tc.name, tc.args)), response(call("escalate", `{"reason":"done"}`)))
			a := &recordedActions{}
			s.Role, s.Actions = "maestro", a
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "escalate" || r.Maestro.To != "human" || len(a.calls) != 0 {
				t.Fatalf("result=%+v actions=%+v err=%v", r, a, err)
			}
			out := p.requests[1].Items[len(p.requests[1].Items)-1].Output
			if !strings.HasPrefix(out, "tool_error:") && !strings.HasPrefix(out, "unknown tool:") {
				t.Fatalf("not rejected: %s", out)
			}
		})
	}
}

func checkBrieferToolsAndTerminal(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("task", `{"ref":"g/t"}`), call("log", `{"ref":"g/t"}`), call("usage", `{}`), call("tell", `{"ref":"g/t","text":"unchanged"}`), call("reply", `{"text":"sent"}`), call("tell", `{"ref":"g/u","text":"ignored"}`)))
	b := &briefRecorder{}
	s.Role, s.Brief, s.Worktree = "briefer", b, ""
	result, err := Run(context.Background(), s)
	if err != nil || result.Kind != "reply" || result.Maestro.Text != "sent" {
		t.Fatal(result, err)
	}
	if !reflect.DeepEqual(b.calls, []string{"task g/t", "log g/t 30", "usage ", "tell g/t unchanged"}) {
		t.Fatal(b.calls)
	}
	names := []string{}
	for _, tool := range p.requests[0].Tools {
		names = append(names, tool.Name)
	}
	if !reflect.DeepEqual(names, []string{"task", "log", "usage", "tell", "reply"}) {
		t.Fatal(names)
	}
}

func checkSubmitDigestEndsRun(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit_digest", `{"content":"<!-- theora-lessons through=20 -->\n# Lessons\nNew digest\n"}`), call("write_file", `{"path":"bad","content":"bad"}`)))
	s.Role = "curator"
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit_digest" || r.Digest == nil || !strings.Contains(r.Digest.Content, "through=20") || r.Submit != nil || len(p.requests) != 1 {
		t.Fatalf("digest result: %+v %v", r, err)
	}
	if len(p.requests[0].Tools) != 1 || p.requests[0].Tools[0].Name != "submit_digest" || strings.Contains(p.requests[0].Instructions, "End with submit (implementer)") {
		t.Fatal("wrong digest tools or instructions")
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "bad")); !os.IsNotExist(err) {
		t.Fatalf("executed trailing call: %v", err)
	}
}

func checkRetroCardsValidation(t *testing.T) {
	t.Parallel()
	valid := Card{Title: "Waiting is visible", Problem: "Wait 12 minutes", Improvement: "Show pending answers", Effect: "Reduce waiting minutes", Proposal: "Task: show pending answers with tests", Evidence: []Evidence{{Metric: "wait", Value: 12.34}}}
	values := map[string]float64{"wait": 12.34}
	for name, change := range map[string]func(*Card){
		"unknown metric": func(c *Card) { c.Evidence = []Evidence{{Metric: "absent", Value: 12.34}} },
		"wrong value":    func(c *Card) { c.Evidence = []Evidence{{Metric: "wait", Value: 12.35}} },
		"empty evidence": func(c *Card) { c.Evidence = []Evidence{} },
		"long title":     func(c *Card) { c.Title = strings.Repeat("제", 81) },
		"empty problem":  func(c *Card) { c.Problem = "" },
		"long proposal":  func(c *Card) { c.Proposal = strings.Repeat("가", 6001) },
	} {
		t.Run(name, func(t *testing.T) {
			c := valid
			change(&c)
			s, p := testSpec(t, response(call("submit_cards", cardJSON(Cards{Cards: []Card{c}}))), response(call("submit_cards", cardJSON(Cards{Cards: []Card{valid}}))))
			s.Role = "retro"
			s.CheckCards = func(cards []Card) error { return ValidateCards(cards, values) }
			r, err := Run(t.Context(), s)
			if err != nil || r.Cards == nil || len(r.Cards.Cards) != 1 || len(p.requests) != 2 {
				t.Fatalf("result %+v %v requests %d", r, err, len(p.requests))
			}
			out := p.requests[1].Items[len(p.requests[1].Items)-1].Output
			if !strings.HasPrefix(out, "tool_error:") {
				t.Fatalf("no validation error: %s", out)
			}
			tools := p.requests[0].Tools
			if len(tools) != 4 || tools[3].Name != "submit_cards" {
				t.Fatalf("tools %+v", tools)
			}
		})
	}
	if err := ValidateCards([]Card{valid, valid, valid, valid, valid, valid}, values); err == nil {
		t.Fatal("accepted six")
	}
	s, p := testSpec(t, response(call("submit_cards", `{"cards":[]}`)))
	s.Role = "retro"
	s.CheckCards = func(cards []Card) error { return ValidateCards(cards, values) }
	r, err := Run(t.Context(), s)
	if err != nil || r.Cards == nil || len(r.Cards.Cards) != 0 || len(p.requests) != 1 {
		t.Fatalf("empty %+v %v", r, err)
	}
	for _, name := range []string{"write_file", "edit_file", "delete_file", "run", "read_output", "submit", "ask_user", "reply"} {
		if toolAvailable("retro", name) {
			t.Fatalf("retro has %s", name)
		}
	}
}

func checkReviewerHasNoWriteOrRunTools(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "reviewer", Worktree: t.TempDir()}
	for _, name := range []string{"write_file", "edit_file", "delete_file", "run"} {
		out, _ := invokeTool(t, spec, name, map[string]any{"path": "file.txt", "content": "bad", "argv": []string{"go", "version"}})
		if !strings.Contains(out, "unknown tool") {
			t.Fatalf("%s: %s", name, out)
		}
	}
}

func (b *briefRecorder) Task(ref string) (string, error) {
	b.calls = append(b.calls, "task "+ref)
	return "task", nil
}

func (b *briefRecorder) Log(ref string, n int) (string, error) {
	b.calls = append(b.calls, fmt.Sprintf("log %s %d", ref, n))
	return "log", nil
}

func (b *briefRecorder) Usage(goal string) (string, error) {
	b.calls = append(b.calls, "usage "+goal)
	return "usage", nil
}

func (b *briefRecorder) Tell(ref, text string) (string, error) {
	b.calls = append(b.calls, "tell "+ref+" "+text)
	return "delivered", nil
}

type briefRecorder struct{ calls []string }

func (a *recordedActions) record(name, value string) error {
	a.calls = append(a.calls, name)
	a.values = append(a.values, value)
	return a.err
}

func (a *recordedActions) Answer(text string) error { return a.record("answer", text) }

func (a *recordedActions) Retry(reason string) error { return a.record("retry", reason) }

func (a *recordedActions) GrantBudget(reason string) error { return a.record("grant_budget", reason) }

func (a *recordedActions) CloseGoal(reason string) error { return a.record("close_goal", reason) }

func (a *recordedActions) AddGoal(data []byte) error { return a.record("add_goal", string(data)) }

func (a *recordedActions) UpdateGoal(data []byte) error { return a.record("update_goal", string(data)) }

func (a *recordedActions) RequestRun(argv []string, reason string) error {
	data, err := json.Marshal(argv)
	if err != nil {
		return err
	}
	return a.record("request_run", string(data)+"\n"+reason)
}

type recordedActions struct {
	calls  []string
	values []string
	err    error
}

func cardJSON(cards Cards) string { data, _ := json.Marshal(cards); return string(data) }

func checkLookInputBoundary(t *testing.T) {
	for _, role := range []string{"implementer", "reviewer", "cause", "maestro", "briefer", "curator", "designer", "retro", "checker"} {
		for _, enabled := range []bool{false, true} {
			s := Spec{Role: role}
			if enabled {
				s.Look = func(context.Context, LookRequest) (string, codex.Image, error) { return "", codex.Image{}, nil }
			}
			found := false
			for _, tool := range specTools(s) {
				found = found || tool.Name == "look"
			}
			if found != enabled {
				t.Fatalf("%s look enabled=%v advertised=%v", role, enabled, found)
			}
		}
	}
	out, denied := executeTool(t.Context(), Spec{}, call("look", `{"evidence":"look-1.png"}`))
	if !denied || !strings.HasPrefix(out, "tool_denied:") {
		t.Fatalf("unavailable look: %s denied=%v", out, denied)
	}
	for _, raw := range []string{`{}`, `null`, `[]`, `{} {}`, `{"path":null}`, `{"path":" "}`, `{"path":42}`, `{"path":"a","url":"b"}`, `{"path":"a","evidence":"b"}`, `{"url":"a","evidence":"b"}`, `{"path":"a","url":""}`, `{"path":"a","other":1}`, `{"url":"a","width":null}`, `{"url":"a","height":"1"}`, `{"path":"screen.png","URL":"http://localhost/"}`, `{"path":"","Evidence":"look-1.png"}`, `{"path":"screen.png","Width":1440}`} {
		t.Run(raw, func(t *testing.T) {
			s := Spec{Look: func(context.Context, LookRequest) (string, codex.Image, error) {
				t.Fatal("invalid input reached callback")
				return "", codex.Image{}, nil
			}}
			out, denied := executeTool(t.Context(), s, call("look", raw))
			if denied || !strings.HasPrefix(out, "tool_error:") {
				t.Fatalf("invalid look: %s denied=%v", out, denied)
			}
		})
	}
	for _, blocked := range []bool{false, true} {
		s := Spec{Look: func(context.Context, LookRequest) (string, codex.Image, error) {
			var err error = fmt.Errorf("capture unavailable")
			if blocked {
				err = pathDenial("outside evidence")
			}
			return "", codex.Image{}, err
		}}
		out, denied, stats := executeToolObserved(t.Context(), s, call("look", `{"evidence":"look-1.png"}`), nil)
		prefix := "tool_error:"
		if blocked {
			prefix = "tool_denied:"
		}
		if denied != blocked || !strings.HasPrefix(out, prefix) || stats.look != nil {
			t.Fatalf("callback error: %s denied=%v image=%v", out, denied, stats.look)
		}
	}
}

func checkLookImageLifetime(t *testing.T) {
	for _, tc := range []struct{ role, terminal, args string }{
		{"implementer", "submit", `{"summary":"done","tests_run":[]}`},
		{"reviewer", "submit_review", `{"verdict":"pass","summary":"done","findings":[],"prior":[]}`},
		{"designer", "reply", `{"text":"done"}`},
		{"curator", "submit_digest", `{"content":"done"}`},
		{"briefer", "reply", `{"text":"done"}`},
	} {
		t.Run(tc.role, func(t *testing.T) {
			first := call("look", `{"path":"screen.png"}`)
			second := call("look", `{"evidence":"look-1.png"}`)
			second.CallID = "look-again"
			s, p := testSpec(t, response(first), response(second), response(call(tc.terminal, tc.args)))
			s.Role = tc.role
			s.Sink = func(string, json.RawMessage) error { return nil }
			image := codex.Image{Mime: "image/png", Data: []byte("exact stored bytes")}
			var seen []LookRequest
			s.Look = func(_ context.Context, args LookRequest) (string, codex.Image, error) {
				seen = append(seen, args)
				return "look-1.png", image, nil
			}
			result, err := Run(t.Context(), s)
			if err != nil || result.Kind != tc.terminal || len(p.requests) != 3 {
				t.Fatalf("kind=%s requests=%d err=%v", result.Kind, len(p.requests), err)
			}
			if !reflect.DeepEqual(seen, []LookRequest{{Path: "screen.png"}, {Evidence: "look-1.png"}}) {
				t.Fatalf("callback arguments: %+v", seen)
			}
			assertLookMessage(t, p.requests[1].Items, first.CallID, image)
			assertLookMessage(t, p.requests[2].Items, second.CallID, image)
			for _, item := range result.Conversation.Items {
				if len(item.Images) != 0 {
					t.Fatal("delivered image retained in conversation")
				}
			}
			text := "look-1.png을 보였다. 다시 보려면 look{evidence}를 부른다"
			if p.requests[2].Items[3].Text != text || result.Conversation.Items[6].Text != text {
				t.Fatal("delivered image did not become an evidence-name reminder")
			}
		})
	}
	t.Run("url dimensions", func(t *testing.T) {
		s := Spec{Look: func(_ context.Context, args LookRequest) (string, codex.Image, error) {
			if args != (LookRequest{URL: "http://localhost/", Width: 1440, Height: 900}) {
				t.Fatalf("capture args: %+v", args)
			}
			return "look-2.png", codex.Image{}, nil
		}}
		out, denied := executeTool(t.Context(), s, call("look", `{"url":"http://localhost/","width":1440,"height":900}`))
		if denied || out != "look-2.png" {
			t.Fatalf("capture: %s denied=%v", out, denied)
		}
	})
	t.Run("incomplete retains image", checkLookIncomplete)
}

func assertLookMessage(t *testing.T, items []codex.Item, id string, image codex.Image) {
	for index, item := range items {
		if item.Kind == "function_call_output" && item.CallID == id {
			if item.Output != "look-1.png" || index+1 >= len(items) {
				t.Fatalf("look result: %+v", item)
			}
			message := items[index+1]
			if message.Kind != "message" || message.Role != "user" || !reflect.DeepEqual(message.Images, []codex.Image{image}) {
				t.Fatalf("look result not followed by exact image: %+v", message)
			}
			return
		}
	}
	t.Fatalf("look output %s absent", id)
}

func checkLookIncomplete(t *testing.T) {
	partial := response(codex.Item{Kind: "message", Role: "assistant", Text: "cut off"})
	partial.Status = "incomplete"
	s, p := testSpec(t, response(call("look", `{"path":"screen.png"}`)), partial, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	image := codex.Image{Mime: "image/jpeg", Data: []byte("same bytes after incomplete")}
	s.Look = func(context.Context, LookRequest) (string, codex.Image, error) { return "look-1.png", image, nil }
	result, err := Run(t.Context(), s)
	if err != nil || result.Kind != "submit" || len(p.requests) != 3 {
		t.Fatalf("kind=%s requests=%d err=%v", result.Kind, len(p.requests), err)
	}
	assertLookMessage(t, p.requests[1].Items, "look", image)
	assertLookMessage(t, p.requests[2].Items, "look", image)
}
