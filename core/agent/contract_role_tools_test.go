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
		{"CheckerFiles", checkCheckerFiles},
		{"CheckerRun", checkCheckerRun},
		{"CheckerSubmission", checkCheckerSubmission},
		{"ReviewerHasNoWriteOrRunTools", checkReviewerHasNoWriteOrRunTools},
		{"hidden lane tools", checkHiddenLaneTools},
	} {
		t.Run(scenario.name, scenario.check)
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
				if !strings.HasPrefix(out, "tool_denied:") {
					t.Fatalf("hidden tool not denied: %q", out)
				}
			}
		})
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
