package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPacketLayout(t *testing.T) {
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
	for _, want := range []string{"# Round 3\n", "test failed", "1. {", "old finding", "old reason", "submit.dispositions", "전부 보고하라"} {
		if !strings.Contains(round, want) {
			t.Errorf("round message missing %q: %s", want, round)
		}
	}
}

func TestRoleContractsLengthAndContent(t *testing.T) {
	for role, words := range map[string][]string{
		"implementer": {"submit", "ask_user", "dispositions"},
		"reviewer":    {"submit_review", "blocking", "Prior findings"},
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", "roles", role, "agent.md"))
		if err != nil {
			t.Fatal(err)
		}
		if n := utf8.RuneCount(data); n < 4000 || n > 16000 {
			t.Errorf("%s contract has %d characters; want 4000–16000", role, n)
		}
		for _, word := range words {
			if !strings.Contains(string(data), word) {
				t.Errorf("%s contract missing %q", role, word)
			}
		}
	}
}

func TestPacketSalvageLimit(t *testing.T) {
	patch := strings.Repeat("한", 100000)
	packet := BuildPacket(PacketInput{Previous: &PreviousAttempt{SalvagePatch: patch}})
	if strings.Contains(packet, patch) || !strings.Contains(packet, "[truncated ") {
		t.Fatal("oversized salvage patch was not truncated")
	}
	if !utf8.ValidString(packet) || len(packet) > 201*1024 {
		t.Fatalf("packet must contain valid UTF-8 and at most 200 KiB of patch; got %d bytes", len(packet))
	}
}
