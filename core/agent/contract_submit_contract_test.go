package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSubmitContract(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"SubmitInFixRoundRequiresAllDispositions", checkSubmitInFixRoundRequiresAllDispositions},
		{"SubmitReviewConsistency", checkSubmitReviewConsistency},
		{"ReviewScope", checkReviewScope},
		{"CauseAndRule", checkCauseAndRule},
		{"ReviewFieldSchema", checkReviewFieldSchema},
		{"ValidateReviewRequiresPrior", checkValidateReviewRequiresPrior},
		{"SubmitOutsidePlannedPaths", checkSubmitOutsidePlannedPaths},
		{"SubmitAdjacentCheckOrder", checkSubmitAdjacentCheckOrder},
		{"AdjacentCommandScope", checkAdjacentCommandScope},
		{"SubmitAdjacentNoticeDropsTrailingCalls", checkSubmitAdjacentNoticeDropsTrailingCalls},
		{"CauseSubmission", checkCauseSubmission},
		{"SubmitNoticeContext", checkSubmitNoticeContext},
		{"ExecutionReferences", checkSubmitExecutionReferences},
		{"JoinedExecutionReferences", checkJoinedExecutionReferences},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkSubmitInFixRoundRequiresAllDispositions(t *testing.T) {
	t.Parallel()
	invalid := []string{
		`{"summary":"done","tests_run":[]}`,
		`{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test","cause":"guard missing at state owner"}]}`,
		`{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test","cause":"guard missing at state owner"},{"finding":1,"action":"fixed","reason":"test","cause":"guard missing at state owner"}]}`,
		`{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test","cause":"guard missing at state owner"},{"finding":2,"action":"rejected","reason":""}]}`,
	}
	for i, args := range invalid {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			s, p := testSpec(t, response(call("submit", args)), response(call("submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"test passes","cause":"guard missing at state owner"},{"finding":2,"action":"rejected","reason":"requirement contradicts claim"}]}`)))
			s.RoundMessage = BuildRoundMessage(2, "", []Finding{{Summary: "one"}, {Summary: "two"}})
			r, err := Run(context.Background(), s)
			if err != nil || len(p.requests) != 2 || len(r.Submit.Dispositions) != 2 {
				t.Fatalf("result=%+v err=%v", r, err)
			}
			if !strings.Contains(p.requests[1].Items[len(p.requests[1].Items)-1].Output, "rejected") {
				t.Fatal("missing rejection result")
			}
		})
	}
}

func checkCauseAndRule(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, role, tool, args, rejection string
	}{
		{"fixed without cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"changed"}]}`, "fixed disposition requires cause:"},
		{"fixed blank cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"changed","cause":" \n"}]}`, "fixed disposition requires cause"},
		{"fixed with cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"changed","cause":"caller assumed writes were guarded; guard moved to state owner; no other writers"}]}`, ""},
		{"rejected without cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"rejected","reason":"requirement contradicts claim"}]}`, ""},
		{"blocking without rule", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes"}]}`, "blocking finding requires rule: the rule or principle the finding comes from"},
		{"blocking blank rule", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes","rule":" \n"}]}`, "blocking finding requires rule"},
		{"blocking without trigger", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes","rule":"shared state is guarded in one place"}]}`, "blocking finding requires trigger: the allowed input or situation and the steps that expose the defect"},
		{"blocking blank trigger", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes","rule":"shared state is guarded in one place","trigger":" \n\t"}]}`, "blocking finding requires trigger"},
		{"blocking with rule and fields", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes","rule":"shared state is guarded in one place","trigger":"two callers write concurrently","fix":"guard writes at the state owner"}]}`, ""},
		{"minor without rule", "reviewer", "submit_review", `{"verdict":"pass","summary":"ok","prior":[],"findings":[{"severity":"minor","file":"x.go","summary":"wording","reason":"unclear"}]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call(tc.tool, tc.args)))
			s.Role = tc.role
			if tc.tool == "submit" {
				s.RoundMessage = BuildRoundMessage(2, "", []Finding{{Summary: "one"}})
			}
			r, err := Run(context.Background(), s)
			if tc.rejection == "" {
				if err != nil || r.Kind != tc.tool || len(p.requests) != 1 {
					t.Fatalf("result=%+v requests=%d err=%v", r, len(p.requests), err)
				}
				if tc.role == "reviewer" && r.Review.Findings[0].Severity == "blocking" {
					f := r.Review.Findings[0]
					if f.Trigger != "two callers write concurrently" || f.Fix != "guard writes at the state owner" {
						t.Fatalf("review fields lost: %+v", f)
					}
				}
				return
			}
			if err == nil || r.Kind != "" || len(p.requests) != 2 {
				t.Fatalf("invalid submission accepted: result=%+v requests=%d err=%v", r, len(p.requests), err)
			}
			items := p.requests[1].Items
			out := items[len(items)-1].Output
			if !strings.HasPrefix(out, tc.tool+" rejected: ") || !strings.Contains(out, tc.rejection) {
				t.Fatalf("rejection=%q", out)
			}
		})
	}
}

func checkReviewFieldSchema(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)))
	s.Role = "reviewer"
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	for _, tool := range p.requests[0].Tools {
		if tool.Name != "submit_review" {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Items struct {
					Properties           map[string]struct{ Type, Description string }
					AdditionalProperties *bool
					Required             []string
				}
			}
		}
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		finding := schema.Properties["findings"].Items
		for _, name := range []string{"reason", "trigger", "fix"} {
			f := finding.Properties[name]
			if f.Type != "string" || strings.TrimSpace(f.Description) == "" {
				t.Errorf("%s needs a string field and description: %+v", name, f)
			}
		}
		if finding.AdditionalProperties == nil || *finding.AdditionalProperties || strings.Join(finding.Required, " ") != "severity file summary reason" {
			t.Fatalf("finding schema boundaries changed: %s", tool.Parameters)
		}
		return
	}
	t.Fatal("review schema missing")
}

func checkSubmitReviewConsistency(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit_review", `{"verdict":"changes_requested","findings":[],"summary":"bad","prior":[]}`)), response(call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)))
	s.Role = "reviewer"
	r, err := Run(context.Background(), s)
	if err != nil || r.Review.Verdict != "pass" || !strings.Contains(p.requests[1].Items[len(p.requests[1].Items)-1].Output, "blocking") {
		t.Fatalf("%+v %v", r, err)
	}
}

func checkReviewScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, file, severity, rejection string
		inside, noScope, invalidPath    bool
	}{
		{name: "in scope minor", file: "planned/file.go", inside: true, rejection: "promote it to blocking"},
		{name: "outside minor", file: "outside/file.go"},
		{name: "no scope", file: "planned/file.go", inside: true, noScope: true},
		{name: "no scope path check", file: "/absolute.go", noScope: true},
		{name: "in scope blocking", file: "planned/file.go", inside: true, severity: "blocking"},
		{name: "absolute", file: "/absolute.go", invalidPath: true, rejection: "repository-relative"},
		{name: "parent", file: "../outside.go", invalidPath: true, rejection: "repository-relative"},
		{name: "drive", file: `C:\outside.go`, invalidPath: true, rejection: "repository-relative"},
		{name: "empty", file: "", invalidPath: true, rejection: "finding requires file"},
		{name: "blocking invalid path", file: "/absolute.go", severity: "blocking", invalidPath: true, rejection: "repository-relative"},
		{name: "backslash", file: `planned\file.go`, inside: true, rejection: "promote it to blocking"},
		{name: "case", file: "PLANNED/File.go", inside: true, rejection: "promote it to blocking"},
		{name: "dot prefix", file: "./planned/file.go", inside: true, rejection: "promote it to blocking"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			severity, verdict := "minor", "pass"
			if tc.severity != "" {
				severity, verdict = tc.severity, "changes_requested"
			}
			value := Review{Verdict: verdict, Summary: "checked", Prior: []PriorFinding{}, Findings: []Finding{{
				Severity: severity, File: tc.file, Summary: "defect", Reason: "observed behavior", Rule: "required behavior", Trigger: "allowed input",
			}}}
			args, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			s, p := testSpec(t, response(call("submit_review", string(args))))
			s.Role = "reviewer"
			if !tc.noScope {
				// The engine owns path validation and normalization. Verify delegation with the raw file.
				s.ReviewScope = func(file string) (bool, error) {
					if file != tc.file {
						t.Errorf("scope file=%q want raw %q", file, tc.file)
					}
					if tc.invalidPath {
						return false, errors.New("expected repository-relative path")
					}
					return tc.inside, nil
				}
			}
			if tc.rejection != "" {
				p.responses = append(p.responses, response(call("submit_review", `{"verdict":"pass","summary":"observation only","findings":[],"prior":[]}`)))
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Review == nil {
				t.Fatalf("result=%+v err=%v", r, err)
			}
			if tc.rejection == "" {
				if len(p.requests) != 1 || len(r.Review.Findings) != 1 || r.Review.Verdict != verdict {
					t.Fatalf("accepted review changed: requests=%d review=%+v", len(p.requests), r.Review)
				}
				return
			}
			if len(p.requests) != 2 || len(r.Review.Findings) != 0 {
				t.Fatalf("invalid review accepted: requests=%d review=%+v", len(p.requests), r.Review)
			}
			checkScopeRejection(t, p.requests[1], tc.rejection, tc.inside)
		})
	}
}

func checkScopeRejection(t *testing.T, request codex.Request, rejection string, inside bool) {
	t.Helper()
	out := skillOutput(t, request.Items, "submit_review")
	if !strings.HasPrefix(out, "submit_review rejected: ") || !strings.Contains(out, rejection) {
		t.Fatalf("rejection=%q", out)
	}
	if inside && !strings.Contains(out, "summary") {
		t.Fatalf("missing observation alternative: %q", out)
	}
}

func checkValidateReviewRequiresPrior(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		count int
		prior []PriorFinding
		valid bool
	}{
		{"none", 0, []PriorFinding{}, true},
		{"missing array", 0, nil, false},
		{"missing", 2, nil, false},
		{"partial", 2, []PriorFinding{{Finding: 1, Resolved: true, Reason: "checked"}}, false},
		{"duplicate", 2, []PriorFinding{{Finding: 1, Resolved: true, Reason: "checked"}, {Finding: 1, Resolved: true, Reason: "checked"}}, false},
		{"out of range", 2, []PriorFinding{{Finding: 1, Resolved: true, Reason: "checked"}, {Finding: 3, Resolved: true, Reason: "checked"}}, false},
		{"zero", 1, []PriorFinding{{Finding: 0, Resolved: true, Reason: "checked"}}, false},
		{"negative", 1, []PriorFinding{{Finding: -1, Resolved: true, Reason: "checked"}}, false},
		{"blank reason", 1, []PriorFinding{{Finding: 1, Resolved: true, Reason: " \n"}}, false},
		{"unexpected", 0, []PriorFinding{{Finding: 1, Resolved: true, Reason: "checked"}}, false},
		{"complete unordered", 2, []PriorFinding{{Finding: 2, Resolved: true, Reason: "checked"}, {Finding: 1, Resolved: true, Reason: "checked"}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Review{Verdict: "pass", Findings: []Finding{}, Summary: "checked", Prior: tt.prior}
			if err := validateReview(r, tt.count); (err == nil) != tt.valid {
				t.Fatalf("valid=%v error=%v", tt.valid, err)
			}
		})
	}
}

func checkSubmitOutsidePlannedPaths(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t,
		response(call("write_file", `{"path":"outside.go","content":"package sample"}`)),
		response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.Allowed = []string{"planned/"}
	s.AllowedPath = func(path string) bool { return strings.HasPrefix(path, "planned/") }
	r, err := Run(context.Background(), s)
	if err != nil || r.Submit == nil || len(r.Submit.Adjacent) != 0 {
		t.Fatalf("submit without adjacent: result=%+v err=%v", r, err)
	}
	if notices := ruleDirections(p.requests[1]); len(notices) != 1 || !strings.Contains(notices[0], "record_decision") || strings.Contains(notices[0], "아니면 되돌려라") {
		t.Fatalf("outside path notice: %v", notices)
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "outside.go"))
	if err != nil || string(data) != "package sample" {
		t.Fatalf("outside write: %q %v", data, err)
	}
}

func checkAdjacentCommandScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rule, check string
		rejected          bool
	}{
		{"allowed command", "2a", `,"check":["go","test","./core/agent"]`, false},
		{"other command", "2a", `,"check":["node","test.js"]`, false},
		{"dangerous command", "2a", `,"check":["git","-C",".","commit"]`, true},
		{"missing check", "2a", ``, false},
		{"test setup without check", "1", ``, false},
		{"declaration without check", "2b", ``, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := `{"summary":"done","tests_run":[],"adjacent":[{"file":"x.go","rule":"` + tc.rule + `","reason":"cause"` + tc.check + `}]}`
			s, p := testSpec(t, response(call("submit", args)))
			checked := false
			s.CheckSubmit = func() error { checked = true; return nil }
			r, err := Run(context.Background(), s)
			if tc.rejected {
				if err == nil || checked || r.Submit != nil || len(p.requests) != 2 {
					t.Fatalf("disallowed check accepted: result=%+v checked=%t err=%v", r, checked, err)
				}
				if out := skillOutput(t, p.requests[1].Items, "submit"); !strings.Contains(out, "direct git commit") {
					t.Fatalf("rejection=%q", out)
				}
				return
			}
			if err != nil || !checked || r.Submit == nil || len(p.requests) != 1 {
				t.Fatalf("valid submit rejected: result=%+v checked=%t err=%v", r, checked, err)
			}
			if tc.name == "allowed command" {
				data, err := json.Marshal(r.Submit.Adjacent[0])
				var wire map[string]any
				if err != nil || json.Unmarshal(data, &wire) != nil || fmt.Sprint(wire["check"]) != "[go test ./core/agent]" {
					t.Fatalf("check not retained in submit: %s, err=%v", data, err)
				}
				checkAdjacentSchema(t, p.requests[0].Tools)
			}
		})
	}
}

func checkAdjacentSchema(t *testing.T, tools []codex.ToolSpec) {
	for _, tool := range tools {
		if tool.Name != "submit" {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Items struct{ Properties map[string]json.RawMessage }
			}
		}
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		check := schema.Properties["adjacent"].Items.Properties["check"]
		if string(check) != `{"items":{"type":"string"},"type":"array"}` {
			t.Fatalf("submit schema must expose check argv: %s", check)
		}
		return
	}
	t.Fatal("submit schema missing")
}

func checkSubmitAdjacentCheckOrder(t *testing.T) {
	t.Parallel()
	const valid = `{"summary":"done","tests_run":[]}`
	cases := []struct {
		name, args, round, order, rejection string
		globalErr, adjacentErr              bool
		nilCheck                            bool
	}{
		{name: "decode", args: `null`, rejection: "JSON object"},
		{name: "adjacent", args: `{"summary":"done","tests_run":[],"adjacent":[{"file":"x.go","rule":"bad","reason":"field"}]}`, rejection: "adjacent rule"},
		{name: "dispositions", args: valid, round: "# Findings\n1. fix this", rejection: "dispositions"},
		{name: "global", args: valid, globalErr: true, order: "global", rejection: "global scope"},
		{name: "nil callback", args: valid, nilCheck: true, order: "global"},
		{name: "empty notice", args: valid, order: "global,adjacent"},
		{name: "callback error", args: valid, adjacentErr: true, order: "global,adjacent", rejection: "adjacent check failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("submit", tc.args)))
			s.RoundMessage = tc.round
			var order []string
			s.CheckSubmit = func() error {
				order = append(order, "global")
				if tc.globalErr {
					return errors.New("global scope")
				}
				return nil
			}
			if !tc.nilCheck {
				s.SubmitNotice = func(context.Context, Submit) (string, error) {
					order = append(order, "adjacent")
					if tc.adjacentErr {
						return "must not become a notice", errors.New("adjacent check failed")
					}
					return "", nil
				}
			}
			r, err := Run(context.Background(), s)
			if strings.Join(order, ",") != tc.order {
				t.Fatalf("order=%v want=%s", order, tc.order)
			}
			if tc.rejection == "" {
				if err != nil || r.Kind != "submit" || r.Submit == nil || len(p.requests) != 1 {
					t.Fatalf("result=%+v requests=%d err=%v", r, len(p.requests), err)
				}
				return
			}
			if err == nil || r.Kind != "" || r.Submit != nil || len(p.requests) != 2 {
				t.Fatalf("rejected submit accepted: result=%+v requests=%d err=%v", r, len(p.requests), err)
			}
			items := p.requests[1].Items
			out := items[len(items)-1].Output
			if !strings.HasPrefix(out, "submit rejected: ") || !strings.Contains(out, tc.rejection) {
				t.Fatalf("rejection=%q", out)
			}
		})
	}
}

func checkSubmitAdjacentNoticeDropsTrailingCalls(t *testing.T) {
	t.Parallel()
	first := call("submit", `{"summary":"first","tests_run":[]}`)
	first.CallID = "first"
	trailing := call("submit", `{"summary":"trailing","tests_run":[]}`)
	trailing.CallID = "trailing"
	write := call("write_file", `{"path":"ignored.go","content":"bad"}`)
	write.CallID = "write"
	second := call("submit", `{"summary":"next response","tests_run":[]}`)
	second.CallID = "second"
	list := call("list_dir", `{"path":"."}`)
	s, p := testSpec(t, response(first, trailing, write), response(list, second))
	checks := 0
	s.SubmitNotice = func(context.Context, Submit) (string, error) {
		checks++
		if checks == 1 {
			return "not submitted: other.go", nil
		}
		return "", nil
	}
	var executed []string
	var raw codex.Response
	s.Sink = func(kind string, data json.RawMessage) error {
		if kind == ModelResponse && len(raw.Items) == 0 {
			return json.Unmarshal(data, &raw)
		}
		if kind == ToolCall || kind == ToolResult {
			var item codex.Item
			if err := json.Unmarshal(data, &item); err != nil {
				return err
			}
			executed = append(executed, item.CallID)
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Submit == nil || r.Submit.Summary != "next response" || len(p.requests) != 2 || checks != 2 {
		t.Fatalf("result=%+v checks=%d requests=%d err=%v", r, checks, len(p.requests), err)
	}
	if strings.Join(executed, ",") != "first,first,list_dir,list_dir,second,second" || len(raw.Items) != 3 {
		t.Fatalf("executed=%v raw=%+v", executed, raw)
	}
	for _, items := range [][]codex.Item{p.requests[1].Items, r.Conversation.Items} {
		assertAnsweredCalls(t, items)
		for _, item := range items {
			if item.CallID == "trailing" || item.CallID == "write" {
				t.Fatalf("unexecuted call retained: %+v", item)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored.go")); !os.IsNotExist(err) {
		t.Fatalf("trailing write executed: %v", err)
	}
}

func checkCauseSubmission(t *testing.T) {
	t.Parallel()
	const valid = `{"prior":[{"finding":3,"resolved":false,"reason":"증상만 막음: sibling still writes"},{"finding":1,"resolved":true,"reason":"closed at owner"}]}`
	for _, tc := range []struct{ name, args string }{
		{"valid sparse unordered", valid},
		{"missing array", `{}`},
		{"null array", `{"prior":null}`},
		{"missing number", `{"prior":[{"finding":1,"resolved":true,"reason":"closed"}]}`},
		{"duplicate number", `{"prior":[{"finding":1,"resolved":true,"reason":"closed"},{"finding":1,"resolved":true,"reason":"closed"}]}`},
		{"unchecked number", `{"prior":[{"finding":1,"resolved":true,"reason":"closed"},{"finding":2,"resolved":true,"reason":"closed"}]}`},
		{"missing boolean", `{"prior":[{"finding":1,"reason":"closed"},{"finding":3,"resolved":true,"reason":"closed"}]}`},
		{"blank reason", `{"prior":[{"finding":1,"resolved":true,"reason":" "},{"finding":3,"resolved":true,"reason":"closed"}]}`},
		{"unresolved prefix", `{"prior":[{"finding":1,"resolved":false,"reason":"not closed"},{"finding":3,"resolved":true,"reason":"closed"}]}`},
		{"verdict forbidden", strings.TrimSuffix(valid, "}") + `,"verdict":"pass"}`},
		{"new findings forbidden", strings.TrimSuffix(valid, "}") + `,"findings":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := skillRunSpec(t, "cause", response(call("submit_cause", tc.args)))
			putSkillText(t, filepath.Join(s.RoleContracts, "cause", "tools.md"), "Cause tools")
			s.Cause = []int{1, 3}
			// Packet text must not override the authoritative sparse set.
			s.Packet = "Checked fixed findings: [1,2,3]"
			if tc.args != valid {
				p.responses = append(p.responses, response(call("submit_cause", valid)))
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "submit_cause" || r.Cause == nil || len(r.Cause.Prior) != 2 || r.Cause.Prior[0].Resolved {
				t.Fatalf("result=%+v err=%v", r, err)
			}
			if tc.args != valid {
				if len(p.requests) != 2 || !strings.HasPrefix(skillOutput(t, p.requests[1].Items, "submit_cause"), "submit_cause rejected:") {
					t.Fatalf("invalid cause accepted: requests=%d", len(p.requests))
				}
			} else if len(p.requests) != 1 {
				t.Fatalf("valid cause rejected: requests=%d", len(p.requests))
			}
		})
	}
}

func checkSubmitNoticeContext(t *testing.T) {
	t.Parallel()
	for _, expire := range []bool{false, true} {
		t.Run(fmt.Sprint(expire), func(t *testing.T) {
			s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.SubmitNotice = func(loopCtx context.Context, _ Submit) (string, error) {
				if expire {
					s.Clock.(*fixedClock).advance(3 * time.Hour)
					return "", loopCtx.Err()
				} else {
					cancel()
				}
				if loopCtx.Err() == nil {
					t.Error("submit hook did not receive loop context")
				}
				return "must not be accepted", loopCtx.Err()
			}
			r, err := Run(ctx, s)
			if expire {
				if err != nil || r.Kind != "submit" || len(p.requests) != 1 {
					t.Fatalf("long submit hook: result=%+v requests=%d err=%v", r, len(p.requests), err)
				}
				return
			}
			assertFailure(t, err, "interrupted")
			if r.Submit != nil || r.Kind != "" || len(p.requests) != 1 {
				t.Fatalf("context error became a rejection or accepted submit: result=%+v requests=%d", r, len(p.requests))
			}
		})
	}
}
