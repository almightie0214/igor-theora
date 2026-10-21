package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestPacket(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"PacketLayout", checkPacketLayout},
		{"PreviousFindingsAreReference", checkPreviousFindingsAreReference},
		{"FixedCauseContext", checkFixedCauseContext},
		{"OutsideAllowed", func(t *testing.T) {
			packet := BuildPacket(PacketInput{
				Role: "reviewer", Allowed: []string{"cmd/theora/console/views.js"},
				OutsideAllowed: []string{
					"cmd/theora/console_x_test.mjs", "cmd/theora/y_test.js",
					"cmd/theora/rows_dom.mjs", "cmd/theora/console/table.js", "core/a_test.go",
				},
				Adjacent: []Adjacent{{File: "cmd/theora/console_x_test.mjs", Rule: "1", Reason: "adapt DOM setup"}},
			})
			for _, want := range []string{
				"- cmd/theora/console_x_test.mjs [test] — rule 1: adapt DOM setup\n",
				"- cmd/theora/y_test.js [test] — 근거 없음\n",
				"- cmd/theora/rows_dom.mjs [other] — 근거 없음\n",
				"- cmd/theora/console/table.js [same-dir] — 근거 없음\n",
				"- core/a_test.go [test] — 근거 없음\n",
			} {
				if !strings.Contains(packet, want) {
					t.Errorf("reviewer packet missing %q: %s", want, packet)
				}
			}
			packet = BuildPacket(PacketInput{
				Role: "reviewer", Allowed: []string{"cmd/theora/console_x_test.mjs", "cmd/theora/y_test.js"},
				OutsideAllowed: []string{"cmd/theora/z.go"},
			})
			if !strings.Contains(packet, "- cmd/theora/z.go [other] — 근거 없음\n") {
				t.Errorf("allowed test files counted as production: %s", packet)
			}
		}},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkPacketLayout(t *testing.T) {
	t.Parallel()
	in := PacketInput{
		Role: "implementer", GoalTitle: "goal title", GoalSpec: "goal spec",
		TaskID: "task-6", TaskTitle: "task title", TaskSpec: "task spec",
		Dependencies: []PacketDependency{{Title: "dependency", MergedCommit: "abc123"}},
		BaseCommit:   "base123", Branch: "core/p1", GateCommands: [][]string{{"go", "test", "./..."}},
		RunAllow: [][]string{{"go"}, {"git", "diff"}},
		Previous: &PreviousAttempt{Failure: "gate_failed", Summary: "prior summary", SalvagePatch: "patch content",
			GateOutput: "gate error", Findings: []Finding{{Severity: "blocking", File: "x.go", Line: 7, Summary: "old finding", Reason: "old reason"}}},
		Operator: &OperatorAnswer{Question: "which option?", Answer: "option A"},
	}
	packet := BuildPacket(in)
	last := -1
	for _, heading := range []string{"# Goal\n", "# Task\n", "# Repository\n", "# Previous attempt\n", "# Operator answer\n", "# Finish\n"} {
		at := strings.Index(packet, heading)
		if at <= last {
			t.Fatalf("heading %q missing or out of order: %s", heading, packet)
		}
		last = at
	}
	for _, want := range []string{"goal title", "goal spec", "task-6", "task title", "task spec", "dependency", "abc123", "base123", "core/p1", `["go","test","./..."]`, `["git","diff"]`, "gate_failed", "prior summary", "patch content", "gate error", "1. {", "old finding", "old reason", "which option?", "option A", "submit", "ask_user"} {
		if !strings.Contains(packet, want) {
			t.Errorf("packet missing %q", want)
		}
	}
	in.Role, in.Round = "reviewer", 2
	in.CandidateCommit, in.DiffStat, in.GateSummary = "candidate456", "x.go | 3 ++-", "gate passed"
	in.ImplementerSummary, in.OutsideTouches = "all complete", []string{"outside.go"}
	in.PriorFindings = in.Previous.Findings
	in.Dispositions = []Disposition{{Finding: 1, Action: "rejected", Reason: "evidence here"}}
	packet = BuildPacket(in)
	for _, want := range []string{"base123..candidate456", "x.go | 3 ++-", "gate passed", "# Changes outside declared touches", "outside.go", "# Implementer claims", "all complete", "검증 대상이지 사실이 아니다", "# Prior findings", "1. {", "1. rejected", "evidence here", "새 finding은 blocking만", "submit_review"} {
		if !strings.Contains(packet, want) {
			t.Errorf("reviewer packet missing %q: %s", want, packet)
		}
	}
	for _, input := range []PacketInput{{Role: "implementer"}, {Role: "reviewer", Round: 1}} {
		packet = BuildPacket(input)
		for _, absent := range []string{"# Previous attempt", "# Operator answer", "# Changes outside declared touches", "# Prior findings"} {
			if strings.Contains(packet, absent) {
				t.Errorf("empty packet has optional heading %q", absent)
			}
		}
	}
	round := BuildRoundMessage(3, "test failed", in.PriorFindings)
	for _, want := range []string{"# Round 3\n", "test failed", "1. {", "old finding", "old reason", "submit.dispositions", "전부 보고하라", "fixed에는 cause("} {
		if !strings.Contains(round, want) {
			t.Errorf("round message missing %q: %s", want, round)
		}
	}
}

func checkFixedCauseContext(t *testing.T) {
	t.Parallel()
	packet := BuildPacket(PacketInput{
		Role: "reviewer", Round: 2,
		PriorFindings: []Finding{{Severity: "blocking", File: "x.go", Summary: "state race", Reason: "unguarded writes", Rule: "shared state is guarded in one place"}},
		Dispositions:  []Disposition{{Finding: 1, Action: "fixed", Reason: "changed at source", Cause: "shared state was guarded only at the caller"}},
	})
	for _, want := range []string{
		"1. fixed: changed at source\n   cause: shared state was guarded only at the caller\n",
		`"rule":"shared state is guarded in one place"`,
		"fixed는 disposition의 cause와 원래 finding의 rule이 코드에서 닫혔을 때만 resolved다",
		"resolved:false", "증상만 막음", "reraises", "rejected는 거절 근거가 타당하면 resolved다",
	} {
		if !strings.Contains(packet, want) {
			t.Errorf("reviewer packet missing %q: %s", want, packet)
		}
	}
}

func checkPreviousFindingsAreReference(t *testing.T) {
	t.Parallel()
	findings := []Finding{
		{Severity: "blocking", File: "a.go", Line: 3, Summary: "first", Reason: "because"},
		{Severity: "minor", File: "b.go", Summary: "second", Reason: "note"},
	}
	packet := BuildPacket(PacketInput{Previous: &PreviousAttempt{
		Failure: "review_rejected", Summary: "prior", Findings: findings,
	}})
	label := `Last findings (reference only; not findings of this round. If this round's RoundMessage has no "# Findings" section, submit.dispositions is []):`
	if !strings.Contains(packet, "# Previous attempt\n") || !strings.Contains(packet, label+"\n") {
		t.Fatalf("packet missing reference label:\n%s", packet)
	}
	if strings.Contains(packet, "\nLast findings:\n") {
		t.Fatal("old findings label remains")
	}
	section := packet[strings.Index(packet, label):]
	for i, finding := range findings {
		data, err := json.Marshal(finding)
		if err != nil {
			t.Fatal(err)
		}
		line := fmt.Sprintf("%d. %s\n", i+1, data)
		if !strings.Contains(section, line) {
			t.Errorf("missing numbered finding %s", line)
		}
	}
}
