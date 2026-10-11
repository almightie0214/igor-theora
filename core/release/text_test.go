package release

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func releaseTextInput() Input {
	return Input{
		PR: 42, URL: "https://example.test/pull/42", ReleaseBranch: "main", Remote: "origin",
		RemoteCommit: "remote-sha", Head: "head-sha", Branch: "core/p2", DiffStat: "core/a.go | 2 ++",
		Gate: gate.Report{Passed: true, Commands: []gate.CommandResult{
			{Argv: []string{"go", "build", "./..."}, ExitCode: 0},
			{Argv: []string{"go", "test", "./..."}, ExitCode: 0},
		}}, GateOutput: "gate passed",
		Goals: []Goal{
			{Goal: graph.Goal{ID: "g-a", Title: "Goal A", Spec: "Goal A requirements", Design: "# Design A\nDetailed Goal A contract"},
				Tasks: []graph.Task{{ID: "t-a", Title: "Task A", Spec: "Task A requirements", MergedCommit: "0123456789abcdef"}},
				Usage: store.UsageRow{Runs: 3, Failed: 1, Input: 100, Cached: 20, Output: 40}},
			{Goal: graph.Goal{ID: "g-b", Title: "Goal B", Spec: "Goal B requirements"},
				Tasks: []graph.Task{{ID: "t-b", Title: "Task B", Spec: "Task B requirements", MergedCommit: "short"}},
				Usage: store.UsageRow{Runs: 2, Input: 70, Output: 10}},
		},
	}
}

func releaseTextFindings() []agent.Finding {
	return []agent.Finding{
		{Severity: "minor", File: "core/a.go", Line: 3, Summary: "Small issue", Reason: "Minor reason"},
		{Severity: "blocking", File: "core/b.go", Line: 9, Summary: "Missing requirement", Reason: "Blocking reason"},
	}
}

func TestBuildReleasePacket(t *testing.T) {
	t.Parallel()
	in := releaseTextInput()
	in.PriorFindings, in.ImplementerClaims = releaseTextFindings(), []string{"Changed behavior", "Added test"}
	packet := Packet(in)
	last := -1
	for _, heading := range []string{"# Landing\n", "# Goal\n", "# Repository\n", "# Prior findings\n", "# Implementer claims\n", "# Finish\n"} {
		at := strings.Index(packet, heading)
		if at <= last {
			t.Fatalf("heading %q missing or out of order", heading)
		}
		last = at
	}
	for _, want := range []string{
		"PR #42 https://example.test/pull/42", "Main branch: main", "origin/main commit: remote-sha", "head: head-sha",
		"검증한 head를 main에 fast-forward push한다", "Goal g-a: Goal A", "Goal A requirements", "Goal B requirements",
		"Task t-a: Task A", "Task A requirements", "Task B requirements", "merged_commit: 0123456789abcdef",
		"Design: docs/design/g-a.md", "# Design A\nDetailed Goal A contract",
		"core/a.go | 2 ++", "Integration branch: core/p2", "gate passed", "1. [minor] core/a.go:3", "2. [blocking] core/b.go:9",
		"각 이전 finding의 해결 여부를 `prior`에 적는다. 해결되지 않았으면 새 finding에 `reraises`로 다시 올린다. 새 finding은 blocking만 올린다.",
		"검증 대상이지 사실이 아니다", "submit.summary: Changed behavior", "submit.summary: Added test", "`submit_review`",
	} {
		if !strings.Contains(packet, want) {
			t.Errorf("missing %q", want)
		}
	}
	in.PriorFindings = nil
	if got := Packet(in); strings.Contains(got, "# Prior findings") || strings.Contains(got, "# Implementer claims") {
		t.Fatal("first release includes prior context")
	}
}

func TestBuildReleasePRBody(t *testing.T) {
	t.Parallel()
	in := releaseTextInput()
	in.Goals[1].Goal.Title = "Goal | B\nnext"
	body := PRBody(in)
	for _, want := range []string{
		"| g-a | Goal A | t-a | 0123456789ab |", "| g-b | Goal \\| B<br>next | t-b | short |",
		"goal runs failed input cached output", "g-a 3 1 100 20 40", "g-b 2 0 70 0 10",
		`["go" "build" "./..."]: exit 0`, `["go" "test" "./..."]: exit 0`, "head: head-sha",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in body", want)
		}
	}
	if strings.Contains(body, "0123456789abcdef") {
		t.Fatal("merged_commit was not shortened")
	}
}

func TestBuildReleaseComment(t *testing.T) {
	t.Parallel()
	in := releaseTextInput()
	pass := agent.Review{Verdict: "pass", Findings: releaseTextFindings()[:1]}
	comment := Comment(in, pass, false)
	for _, want := range []string{"## Verdict: PASS", "### 기계 검사", "exit 0", "### Blocking findings", "### Minor (verdict에 영향 없음)", "1. [minor]", "### 범위", "- g-a: Goal A", "- g-b: Goal B"} {
		if !strings.Contains(comment, want) {
			t.Errorf("missing %q", want)
		}
	}
	review := agent.Review{Verdict: "changes_requested", Findings: releaseTextFindings()}
	comment = Comment(in, review, true)
	if !strings.Contains(comment, "## Verdict: CHANGES_REQUESTED") || !strings.Contains(comment, "2. [blocking] core/b.go:9 — Missing requirement\n   Blocking reason") || !strings.HasSuffix(comment, "fix limit reached\n") {
		t.Fatalf("unexpected review comment: %s", comment)
	}
	in.Gate.Passed, in.Gate.Commands[1].ExitCode = false, 1
	in.GateOutput = strings.Repeat("가", 30000)
	comment = Comment(in, pass, false)
	if !strings.Contains(comment, "## Verdict: CHANGES_REQUESTED") || !strings.Contains(comment, "exit 1") || !strings.Contains(comment, "1. gate 실패") {
		t.Fatal("gate failure did not override passing review")
	}
	start := strings.Index(comment, "Gate output excerpt:\n") + len("Gate output excerpt:\n")
	end := strings.Index(comment[start:], "\n\n### Minor") + start
	assertReleaseExcerpt(t, comment[start:end], in.GateOutput)
}

func assertReleaseExcerpt(t *testing.T, got, original string) {
	at := strings.Index(got, "\n[truncated ")
	if at < 0 || len(got) > 64*1024 || !utf8.ValidString(got) {
		t.Fatalf("invalid bounded excerpt: length=%d", len(got))
	}
	if !strings.HasPrefix(original, got[:at]) || got[at:] != fmt.Sprintf("\n[truncated %d bytes]", len(original)-at) {
		t.Fatal("truncation did not retain prefix or count discarded bytes")
	}
}

func TestBuildReleaseSkippedGate(t *testing.T) {
	t.Parallel()
	in := releaseTextInput()
	in.Gate, in.GateOutput, in.GateSkipped = gate.Report{}, "", true
	pass := agent.Review{Verdict: "pass"}
	for _, text := range []string{Packet(in), PRBody(in), Comment(in, pass, false)} {
		if !strings.Contains(text, "착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다") || strings.Contains(text, "exit 0") || strings.Contains(text, "gate 실패") {
			t.Fatal("skipped gate misrepresented", text)
		}
	}
	if text := Comment(in, pass, false); !strings.Contains(text, "## Verdict: PASS") {
		t.Fatal(text)
	}
	review := agent.Review{Verdict: "changes_requested", Findings: releaseTextFindings()}
	if text := Comment(in, review, false); !strings.Contains(text, "## Verdict: CHANGES_REQUESTED") || !strings.Contains(text, "2. [blocking]") || strings.Contains(text, "gate 실패") {
		t.Fatal("disabled gate hid review findings", text)
	}
}

func TestReleaseReviewerContract(t *testing.T) {
	t.Parallel()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(cwd)), "roles", "reviewer", "agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCount(data); n < 4000 || n > 16000 {
		t.Fatalf("contract length=%d", n)
	}
	for _, want := range []string{"## Goal landing review", "`# Landing`", "`# Goal`", "`merge-base(main, head)..head`", "fast-forward pushed unchanged to main", "Assess whether each original numbered finding is resolved", "`prior` and `reraises`", "## Sync Task review", "against both Goal head and main commit", "`# Changes outside allowed paths`", "DESIGN.md is an index", "revision: <reviewed 40-character HEAD> clean", "Design review must ask protocol §4's four questions", "the design author registers, not merges, the Goal", "Gate defaults on", "`limits.land_gate=false` records `skipped`", "Cite omission/source/head, not execution/exit 0/pass", "Task results are not Goal-head evidence", "Skipping alone is not blocking", "PASS requires no blocking findings and other required checks passing", "Task gate, Goal review and ff push continue"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing contract %q", want)
		}
	}
}

func TestLandingGateOmissionProtocol(t *testing.T) {
	t.Parallel()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(cwd)), "docs", "core", "REVIEW-PROTOCOL.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		heading string
		end     string
		wants   []string
	}{
		{"## 2. 기계 검사", "\n## 3. 범위 검사", []string{"기본적으로", "`limits.land_gate=false`의 명시적 생략", "`gate: \"skipped\"`", "생략 상태·출처·head", "`skipped`는 실행·exit 0·통과 증거가 아니며", "Task gate 결과를 동기화한 Goal head의 gate 증거로 대신 쓰지 않는다", "생략 자체는 blocking이 아니고", "Task gate는 생략하지 않는다", "그 밖의 gate 원문 누락·실패·head 불일치"}},
		{"## 5. Verdict", "\n## 6. 병합", []string{"skipped는 미실행이며 통과 아님", "Blocking findings가 0개이고 요구되는 기계 검사가 전부 통과", "명시적으로 skipped인 gate만 이 통과 요구에서 제외", "다른 검사 실패나 실제 blocking finding을 면제하지 않는다"}},
		{"## 6. 병합", "\n## 7. 리뷰 요청", []string{"착륙 gate는 기본적으로 매번 실행하되", "`limits.land_gate=false`이면 §2처럼 skipped", "gate 설정과 별개"}},
	} {
		t.Run(tc.heading, func(t *testing.T) {
			_, section, ok := strings.Cut(string(data), tc.heading)
			if !ok {
				t.Fatal("missing section", tc.heading)
			}
			section, _, ok = strings.Cut(section, tc.end)
			if !ok {
				t.Fatal("missing section end", tc.end)
			}
			for _, want := range tc.wants {
				if !strings.Contains(section, want) {
					t.Errorf("section %s missing %q", tc.heading, want)
				}
			}
		})
	}
}
