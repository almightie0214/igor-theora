package agent

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestPacket(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"PacketLayout", checkPacketLayout},
		{"ReviewEvidence", checkPacketReviewEvidence},
		{"AssetManifest", checkPacketAssets},
		{"TaskChecks", checkPacketTaskChecks},
		{"AdjacentChecks", checkPacketAdjacentChecks},
		{"AdjacentCheckScope", checkPacketAdjacentCheckScope},
		{"PreviousFindingsAreReference", checkPreviousFindingsAreReference},
		{"FixedCauseContext", checkFixedCauseContext},
		{"CausePacketBoundary", checkCausePacketBoundary},
		{"OutsideAllowed", func(t *testing.T) {
			packet := BuildPacket(PacketInput{
				Role: "reviewer", Allowed: []string{"cmd/theora/console/views.js"},
				OutsideAllowed: []string{
					"cmd/theora/console_x_test.mjs", "cmd/theora/y_test.js",
					"cmd/theora/rows_dom.mjs", "cmd/theora/console/table.js", "core/a_test.go",
				},
				Adjacent:  []Adjacent{{File: "cmd/theora/console_x_test.mjs", Rule: "1", Reason: "adapt DOM setup"}},
				Decisions: "D17: 필요한 범위 확장",
			})
			for _, want := range []string{
				"allowed는 계획 범위다", "경로 밖이라는 사실만으로 blocking이 아니다", "D17: 필요한 범위 확장",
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
			if strings.Contains(packet, "이 목록의 파일은 §3에 따라 blocking이다") {
				t.Fatalf("planned scope treated as automatic blocking: %s", packet)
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
		Previous: &PreviousAttempt{Failure: "gate_failed", Summary: "prior summary",
			SalvagePath:  "/salvage/g1--task-6--a1.patch",
			SalvageFiles: []PatchFile{{Path: "x.go", Added: 3, Deleted: 1}},
			GateOutput:   "gate error", Findings: []Finding{{Severity: "blocking", File: "x.go", Line: 7, Summary: "old finding", Reason: "old reason"}}},
	}
	packet := BuildPacket(in)
	last := -1
	for _, heading := range []string{"# Goal\n", "# Task\n", "# Repository\n", "# Previous attempt\n", "# Finish\n"} {
		at := strings.Index(packet, heading)
		if at <= last {
			t.Fatalf("heading %q missing or out of order: %s", heading, packet)
		}
		last = at
	}
	for _, want := range []string{"goal title", "goal spec", "task-6", "task title", "task spec", "dependency", "abc123", "base123", "core/p1", `["go","test","./..."]`, "gate_failed", "prior summary", "Path: /salvage/g1--task-6--a1.patch", "Changed files (1):\n- x.go (+3 -1)\n", "`read_file`", "gate error", "1. {", "old finding", "old reason", "submit", "ask_reviewer", "wait_answer"} {
		if !strings.Contains(packet, want) {
			t.Errorf("packet missing %q", want)
		}
	}
	in.Role, in.Round = "reviewer", 2
	in.CandidateCommit, in.DiffStat, in.ChecksSummary = "candidate456", "x.go | 3 ++-", "candidate checks passed\n"
	in.ImplementerChecks = "- 12/check · r1 · [\"go\",\"test\"] · exit 0 · 시작 tree · 끝 tree · 다른 쓰기 run 없음 · 후보와 같음\n"
	in.ImplementerSummary, in.OutsideTouches = "all complete", []string{"outside.go"}
	in.PriorFindings = in.Previous.Findings
	in.Dispositions = []Disposition{{Finding: 1, Action: "rejected", Reason: "evidence here"}}
	packet = BuildPacket(in)
	for _, want := range []string{"base123..candidate456", "x.go | 3 ++-", "# Changes outside declared touches", "outside.go", "# Implementer claims", "all complete", "검증 대상이지 사실이 아니다", "# Prior findings", "1. {", "1. rejected", "evidence here", "해결 기준은 reviewer 계약의 Prior findings and dispositions 절을 따른다.", "submit_review"} {
		if !strings.Contains(packet, want) {
			t.Errorf("reviewer packet missing %q: %s", want, packet)
		}
	}
	for _, input := range []PacketInput{{Role: "implementer"}, {Role: "reviewer", Round: 1}} {
		packet = BuildPacket(input)
		for _, absent := range []string{"# Previous attempt", "# Changes outside declared touches", "# Prior findings", "Task checks:"} {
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

func checkPacketReviewEvidence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, checks, wantChecks, wantTests string
		tests                               string
	}{
		{"with results", "candidate checks passed\n", "Candidate checks:\ncandidate checks passed\n", "# Implementer checks\n\n- 12/check · r1 · [\"go\",\"test\"] · exit 0 · 시작 tree · 끝 tree · 다른 쓰기 run 없음 · 후보와 같음\n- 13/check · r2 · [\"node\",\"test.mjs\"] · exit 1 · 시작 old · 끝 new · 다른 쓰기 run 14 · 후보와 다름\n", "- 12/check · r1 · [\"go\",\"test\"] · exit 0 · 시작 tree · 끝 tree · 다른 쓰기 run 없음 · 후보와 같음\n- 13/check · r2 · [\"node\",\"test.mjs\"] · exit 1 · 시작 old · 끝 new · 다른 쓰기 run 14 · 후보와 다름\n"},
		{"empty", "", "Candidate checks:\n(없음: 이 후보에서 실행한 후보 전용 검사가 없다)\n", "# Implementer checks\n\n(없음)\n", ""},
		{"blank", " \n\t", "Candidate checks:\n(없음: 이 후보에서 실행한 후보 전용 검사가 없다)\n", "# Implementer checks\n\n(없음)\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			packet := BuildPacket(PacketInput{
				Role: "reviewer", ChecksSummary: tc.checks, ImplementerChecks: tc.tests,
				ImplementerSummary: "all complete", Previous: &PreviousAttempt{GateOutput: "old gate evidence"},
			})
			for _, want := range []string{tc.wantChecks, tc.wantTests} {
				if !strings.Contains(packet, want) {
					t.Errorf("review evidence missing %q: %s", want, packet)
				}
			}
			for _, absent := range []string{"# Implementer tests_run", "Gate results:", "Last gate output:", "old gate evidence", "gate 결과"} {
				if strings.Contains(packet, absent) {
					t.Errorf("review packet has gate evidence %q: %s", absent, packet)
				}
			}
		})
	}
}

func checkPacketAssets(t *testing.T) {
	t.Parallel()
	manifest := "owner 42\n{assets}/snap/42/tool.txt sha256:abc\n"
	packet := BuildPacket(PacketInput{Role: "reviewer", AssetManifest: manifest})
	if !strings.Contains(packet, "# Asset manifest\n\n"+manifest) {
		t.Fatalf("review packet missing manifest: %s", packet)
	}
	for _, role := range []string{"implementer", "cause"} {
		if strings.Contains(BuildPacket(PacketInput{Role: role, AssetManifest: manifest}), manifest) {
			t.Fatalf("%s received review manifest", role)
		}
	}
	if strings.Contains(BuildPacket(PacketInput{Role: "reviewer"}), "# Asset manifest") {
		t.Fatal("empty manifest has a heading")
	}
	s := Spec{Role: "reviewer", Worktree: t.TempDir(), AssetRoot: t.TempDir()}
	putSkillText(t, filepath.Join(s.AssetRoot, "snap", "42", "tool.txt"), "fixed bytes\n")
	for _, tc := range []struct{ tool, path, want string }{
		{"list_dir", "{assets}/snap/42", "tool.txt"},
		{"read_file", "{assets}/snap/42/tool.txt", "1: fixed bytes"},
	} {
		out, denied := invokeTool(t, s, tc.tool, map[string]any{"path": tc.path})
		if denied || !strings.Contains(out, tc.want) {
			t.Fatalf("%s %s: %q", tc.tool, tc.path, out)
		}
	}
	for _, path := range []string{"{assets}/../secret", "{assets}/tools/name/.asset-staging/file"} {
		out, denied := invokeTool(t, s, "read_file", map[string]any{"path": path})
		if !denied {
			t.Fatalf("reviewer escape %s: %q", path, out)
		}
	}
	for _, name := range []string{"write_file", "edit_file", "delete_file", "run"} {
		out, _ := invokeTool(t, s, name, map[string]any{"path": "{assets}/snap/42/tool.txt", "content": "changed", "argv": []string{"node", "{assets}/snap/42/tool.txt"}})
		if !strings.HasPrefix(out, "unknown tool:") {
			t.Fatalf("reviewer %s: %q", name, out)
		}
	}
	s.AssetRoot = ""
	out, _ := invokeTool(t, s, "read_file", map[string]any{"path": "{assets}/snap/42/tool.txt"})
	if !strings.Contains(out, "asset root is unavailable") {
		t.Fatalf("unbound review root: %q", out)
	}
}

func checkPacketAdjacentChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, role string
		absent     bool
	}{
		{"review", "reviewer", false},
		{"without gate", "reviewer", true},
		{"implement", "implementer", false},
		{"implement without gate", "implementer", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			packet := BuildPacket(PacketInput{
				Role: tc.role, GateAbsent: tc.absent,
				Adjacent: []Adjacent{
					{File: "x.go", Rule: "2a", Reason: "cause", Check: []string{"go", "test", "./x"}},
					{File: "y.go", Rule: "2b", Reason: "declaration"},
					{File: "z.go", Rule: "2a", Reason: "missing check"},
				},
			})
			want := "Adjacent base checks:\n- x.go: [\"go\",\"test\",\"./x\"]\n"
			if tc.role == "reviewer" && !strings.Contains(packet, want) {
				t.Fatalf("missing adjacent repository checks %q:\n%s", want, packet)
			}
			if strings.Contains(packet, "gate 없음: 실행하지 않음") {
				t.Fatalf("gate absence suppresses candidate checks:\n%s", packet)
			}
			if tc.role == "implementer" && strings.Contains(packet, "Adjacent base checks:") {
				t.Fatalf("review-only checks in implementer packet:\n%s", packet)
			}
		})
	}
}

func checkPacketAdjacentCheckScope(t *testing.T) {
	t.Parallel()
	argv := []string{"go", "test", "./core/agent"}
	allowed := []string{"core/agent/packet.go"}
	for _, tc := range []struct {
		name, file, rule, want string
		check, partner         []string
		valid                  bool
	}{
		{"production check", "core/agent/extra.go", "2a", "[same-dir] — rule 2a: cause", argv, nil, true},
		{"production missing check", "core/agent/extra.go", "2a", "[same-dir] — §3.5 밖", nil, nil, false},
		{"paired test", "core/agent/extra_test.go", "2a", "[test] — rule 2a: cause", argv, argv, true},
		{"test missing check", "core/agent/extra_test.go", "2a", "[test] — §3.5 밖", nil, argv, false},
		{"partner missing check", "core/agent/extra_test.go", "2a", "[test] — §3.5 밖", argv, nil, false},
		{"other directory", "core/else/extra.go", "2a", "[other] — §3.5 밖", argv, nil, false},
		{"production test rule", "core/agent/extra.go", "1", "[same-dir] — §3.5 밖", nil, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := []Adjacent{{File: tc.file, Rule: tc.rule, Reason: "cause", Check: tc.check}}
			if tc.rule == "2a" && strings.HasSuffix(tc.file, "_test.go") {
				entries = append(entries, Adjacent{File: "core/agent/extra.go", Rule: "2a", Reason: "cause", Check: tc.partner})
			}
			scope, valid := AdjacentScope(tc.file, allowed, entries)
			if scope != tc.want || valid != tc.valid {
				t.Errorf("adjacent scope = %q, %t; want %q, %t", scope, valid, tc.want, tc.valid)
			}
			packet := BuildPacket(PacketInput{
				Role: "reviewer", Allowed: allowed,
				OutsideAllowed: []string{tc.file}, Adjacent: entries,
			})
			if !strings.Contains(packet, "- "+tc.file+" "+tc.want+"\n") {
				t.Fatalf("wrong adjacent match; want %q:\n%s", tc.want, packet)
			}
		})
	}
}

func checkPacketTaskChecks(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		role   string
		absent bool
	}{
		{"implementer", false},
		{"reviewer", false},
		{"implementer", true},
		{"reviewer", true},
	} {
		t.Run(fmt.Sprintf("%s/gateAbsent=%t", scenario.role, scenario.absent), func(t *testing.T) {
			packet := BuildPacket(PacketInput{
				Role: scenario.role, GateAbsent: scenario.absent,
				GateCommands: [][]string{{"go", "build", "./..."}},
				TaskChecks:   [][]string{{"go", "test", "./core/engine", "-run", "TestGateTaskChecks", "-count=1"}},
			})
			gateLine := "- [\"go\",\"build\",\"./...\"]\n"
			checksLine := "Task checks:\n"
			if scenario.absent {
				gateLine = "(없음: theora.gate.json이 base에 없다)\n"
			}
			want := "Gate commands:\n" + gateLine + "\n" + checksLine +
				"- [\"go\",\"test\",\"./core/engine\",\"-run\",\"TestGateTaskChecks\",\"-count=1\"]\n"
			want += map[bool]string{
				true:  "Task checks는 엔진이 이 후보에서 리뷰 전에 실행하므로 직접 돌리지 않아도 된다. 프로젝트 gate는 리뷰 PASS 뒤에 실행된다.\n",
				false: "Task checks는 엔진이 이 후보에서 리뷰 전에 실행한다. 아래 Candidate checks가 그 결과다. 프로젝트 gate는 리뷰 PASS 뒤에 실행된다.\n",
			}[scenario.role != "reviewer"]
			if !strings.Contains(packet, want) {
				t.Errorf("packet missing repository checks %q:\n%s", want, packet)
			}
			for _, absent := range []string{"gate 없음: 실행하지 않음", "Gate results:", "실제 명령으로 충족될 수 있다"} {
				if strings.Contains(packet, absent) {
					t.Errorf("packet has obsolete check execution %q:\n%s", absent, packet)
				}
			}
		})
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
		"해결 기준은 reviewer 계약의 Prior findings and dispositions 절을 따른다.",
	} {
		if !strings.Contains(packet, want) {
			t.Errorf("reviewer packet missing %q: %s", want, packet)
		}
	}
}

func checkCausePacketBoundary(t *testing.T) {
	t.Parallel()
	packet := BuildPacket(PacketInput{
		Role: "cause", GoalTitle: "cause goal", GoalSpec: "cause outcome", GoalDesign: "# Cause design\n\nKeep state ownership explicit.",
		TaskID: "fix", TaskTitle: "fix title", TaskSpec: "fix spec", Allowed: []string{"core/agent/packet.go"},
		BaseCommit: "prior-candidate", CandidateCommit: "submit-tree", DiffStat: "packet.go | 2 ++",
		PriorFindings: []Finding{{Summary: "fixed finding", Rule: "state owner"}, {Summary: "rejected finding", Rule: "scope"}},
		Dispositions:  []Disposition{{Finding: 1, Action: "fixed", Reason: "moved guard", Cause: "owner lacked guard"}, {Finding: 2, Action: "rejected", Reason: "documented exception"}},
		Cause:         []int{1}, OutsideAllowed: []string{"core/agent/other.go"},
		Adjacent: []Adjacent{{File: "core/agent/other.go", Rule: "2b", Reason: "required declaration"}},
		Branch:   "excluded-branch", ChecksSummary: "excluded-check-result", ImplementerSummary: "excluded-claims",
		ImplementerChecks: "excluded-test-command",
		Dependencies:      []PacketDependency{{Title: "excluded-dependency", MergedCommit: "excluded-merge"}},
		GateCommands:      [][]string{{"excluded-gate-command"}},
		Previous:          &PreviousAttempt{Failure: "excluded-failure", Summary: "excluded-summary", SalvagePath: "excluded-patch", SalvageFiles: []PatchFile{{Path: "excluded-file.go", Added: 1}}, GateOutput: "excluded-old-gate"},
		SyncReview:        "excluded-sync", RelevantFiles: "excluded-files", OutsideTouches: []string{"excluded-touches"},
		Round: 2, UnchangedFix: true, Lane: &LanePacket{Brief: "excluded-lane"},
	})
	for _, want := range []string{
		"# Goal\n\ncause goal\n\ncause outcome", "Design: # Cause design\n\nKeep state ownership explicit.", "ID: fix\nTitle: fix title\n\nfix spec",
		`Allowed paths: ["core/agent/packet.go"]`, "Diff: prior-candidate..submit-tree", "packet.go | 2 ++",
		"core/agent/other.go [same-dir] — rule 2b: required declaration", "fixed finding", "rejected finding",
		"1. fixed: moved guard\n   cause: owner lacked guard", "2. rejected: documented exception", "Checked fixed findings: [1]",
		"해결 기준은 reviewer 계약의 Prior findings and dispositions 절을 따른다.",
	} {
		if !strings.Contains(packet, want) {
			t.Errorf("cause packet missing %q: %s", want, packet)
		}
	}
	for _, absent := range []string{"excluded-", "blocking이다", "reraises", "submit_review", "각 이전 finding", "# Finish", "# Implementer claims", "# Repository", "Candidate checks", "# Implementer checks"} {
		if strings.Contains(packet, absent) {
			t.Errorf("cause packet leaked general review input %q: %s", absent, packet)
		}
	}
}

func checkPreviousFindingsAreReference(t *testing.T) {
	t.Parallel()
	findings := []Finding{
		{Severity: "blocking", File: "a.go", Line: 3, Summary: "first", Reason: "because", Trigger: "concurrent writes", Fix: "guard the owner"},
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
		if i == 0 {
			for _, want := range []string{`"trigger":"concurrent writes"`, `"fix":"guard the owner"`} {
				if !strings.Contains(line, want) {
					t.Errorf("finding JSON missing %s: %s", want, line)
				}
			}
		} else if strings.Contains(line, `"fix"`) {
			t.Errorf("empty fix must be omitted: %s", line)
		}
	}
}
