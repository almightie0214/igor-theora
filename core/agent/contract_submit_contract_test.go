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
)

func TestSubmitContract(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"SubmitInFixRoundRequiresAllDispositions", checkSubmitInFixRoundRequiresAllDispositions},
		{"SubmitReviewConsistency", checkSubmitReviewConsistency},
		{"CauseAndRule", checkCauseAndRule},
		{"ValidateReviewRequiresPrior", checkValidateReviewRequiresPrior},
		{"DesignPriorFix", checkDesignPriorFix},
		{"SubmitAdjacentCheckOrder", checkSubmitAdjacentCheckOrder},
		{"SubmitAdjacentNoticeDropsTrailingCalls", checkSubmitAdjacentNoticeDropsTrailingCalls},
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
		{"fixed without cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"changed"}]}`, "fixed disposition requires cause: the broken rule or assumption, where it lives, and whether the same cause exists elsewhere"},
		{"fixed blank cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"changed","cause":" \n"}]}`, "fixed disposition requires cause"},
		{"fixed with cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"changed","cause":"caller assumed writes were guarded; guard moved to state owner; no other writers"}]}`, ""},
		{"rejected without cause", "implementer", "submit", `{"summary":"done","tests_run":[],"dispositions":[{"finding":1,"action":"rejected","reason":"requirement contradicts claim"}]}`, ""},
		{"blocking without rule", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes"}]}`, "blocking finding requires rule: the rule or principle the finding comes from"},
		{"blocking blank rule", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes","rule":" \n"}]}`, "blocking finding requires rule"},
		{"blocking with rule", "reviewer", "submit_review", `{"verdict":"changes_requested","summary":"bad","prior":[],"findings":[{"severity":"blocking","file":"x.go","summary":"race","reason":"unguarded writes","rule":"shared state is guarded in one place"}]}`, ""},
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

func checkSubmitReviewConsistency(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit_review", `{"verdict":"changes_requested","findings":[],"summary":"bad","prior":[]}`)), response(call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)))
	s.Role = "reviewer"
	r, err := Run(context.Background(), s)
	if err != nil || r.Review.Verdict != "pass" || !strings.Contains(p.requests[1].Items[len(p.requests[1].Items)-1].Output, "blocking") {
		t.Fatalf("%+v %v", r, err)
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

func checkDesignPriorFix(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, fix, rejection string
		priorFix, resolved   bool
	}{
		{"design missing", "", "requires fix", true, true},
		{"design invalid", "other", "cause or symptom", true, true},
		{"design unresolved with fix", "cause", "forbids fix", true, false},
		{"design cause", "cause", "", true, true},
		{"design symptom", "symptom", "", true, true},
		{"design unresolved", "", "", true, false},
		{"task missing", "", "", false, true},
		{"task cause", "cause", "", false, true},
		{"task unresolved with fix", "symptom", "", false, false},
		{"task invalid", "other", "cause or symptom", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := Review{Verdict: "pass", Summary: "checked", Findings: []Finding{}, Prior: []PriorFinding{{Finding: 1, Resolved: tc.resolved, Reason: "changed design", Fix: tc.fix}}}
			if !tc.resolved {
				want.Findings = []Finding{{Reraises: 1, Severity: "minor", File: "design.md", Summary: "still open", Reason: "rule remains violated"}}
			}
			data, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			s, p := testSpec(t, response(call("submit_review", string(data))))
			s.Role, s.PriorFindings, s.PriorFix = "reviewer", 1, tc.priorFix
			r, err := Run(context.Background(), s)
			if tc.rejection == "" {
				if err != nil || r.Review == nil || len(p.requests) != 1 {
					t.Fatalf("result=%+v requests=%d error=%v", r, len(p.requests), err)
				}
				if got := r.Review.Prior[0]; got != want.Prior[0] || r.Review.Verdict != want.Verdict {
					t.Fatalf("roundtrip prior=%+v verdict=%s", got, r.Review.Verdict)
				}
				return
			}
			if err == nil || r.Review != nil || len(p.requests) != 2 {
				t.Fatalf("invalid review accepted: result=%+v requests=%d error=%v", r, len(p.requests), err)
			}
			items := p.requests[1].Items
			if out := items[len(items)-1].Output; !strings.Contains(out, "submit_review rejected: ") || !strings.Contains(out, tc.rejection) {
				t.Fatalf("rejection=%q", out)
			}
		})
	}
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
				s.CheckAdjacent = func(Submit) (string, error) {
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
	s.CheckAdjacent = func(Submit) (string, error) {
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
