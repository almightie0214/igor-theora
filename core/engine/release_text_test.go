package engine

import (
	"encoding/json"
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

func releaseTextInput() ReleaseInput {
	return ReleaseInput{
		PR: 42, URL: "https://example.test/pull/42", ReleaseBranch: "main", Remote: "origin",
		RemoteCommit: "remote-sha", Head: "head-sha", Branch: "core/p2", DiffStat: "core/a.go | 2 ++",
		Gate: gate.Report{Passed: true, Commands: []gate.CommandResult{
			{Argv: []string{"go", "build", "./..."}, ExitCode: 0},
			{Argv: []string{"go", "test", "./..."}, ExitCode: 0},
		}}, GateOutput: "gate passed",
		Goals: []ReleaseGoal{
			{Goal: graph.Goal{ID: "g-a", Title: "Goal A", Spec: "Goal A requirements"},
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
	packet := BuildReleasePacket(in)
	last := -1
	for _, heading := range []string{"# Release\n", "# Goals\n", "# Repository\n", "# Prior findings\n", "# Implementer claims\n", "# Finish\n"} {
		at := strings.Index(packet, heading)
		if at <= last {
			t.Fatalf("heading %q missing or out of order", heading)
		}
		last = at
	}
	for _, want := range []string{
		"PR #42 https://example.test/pull/42", "Release branch: main", "origin/main commit: remote-sha", "head: head-sha",
		"이 PR이 그대로 release 브랜치에 병합된다", "Goal g-a: Goal A", "Goal A requirements", "Goal B requirements",
		"Task t-a: Task A", "Task A requirements", "Task B requirements", "merged_commit: 0123456789abcdef",
		"core/a.go | 2 ++", "Integration branch: core/p2", "gate passed", "1. [minor] core/a.go:3", "2. [blocking] core/b.go:9",
		"해결 여부를 먼저 판정하라. 거절 사유가 타당하면 닫고, 아니면 같은 번호로 다시 올려라. 새 finding은 blocking만 올린다.",
		"검증 대상이지 사실이 아니다", "submit.summary: Changed behavior", "submit.summary: Added test", "`submit_review`",
	} {
		if !strings.Contains(packet, want) {
			t.Errorf("missing %q", want)
		}
	}
	in.PriorFindings = nil
	if got := BuildReleasePacket(in); strings.Contains(got, "# Prior findings") || strings.Contains(got, "# Implementer claims") {
		t.Fatal("first release includes prior context")
	}
}

func TestBuildReleasePRBody(t *testing.T) {
	t.Parallel()
	in := releaseTextInput()
	in.Goals[1].Goal.Title = "Goal | B\nnext"
	body := BuildReleasePRBody(in)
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
	comment := BuildReleaseComment(in, pass, false)
	for _, want := range []string{"## Verdict: PASS", "### 기계 검사", "exit 0", "### Blocking findings", "### Minor (verdict에 영향 없음)", "1. [minor]", "### 범위", "- g-a: Goal A", "- g-b: Goal B"} {
		if !strings.Contains(comment, want) {
			t.Errorf("missing %q", want)
		}
	}
	review := agent.Review{Verdict: "changes_requested", Findings: releaseTextFindings()}
	comment = BuildReleaseComment(in, review, true)
	if !strings.Contains(comment, "## Verdict: CHANGES_REQUESTED") || !strings.Contains(comment, "2. [blocking] core/b.go:9 — Missing requirement\n   Blocking reason") || !strings.HasSuffix(comment, "fix limit reached\n") {
		t.Fatalf("unexpected review comment: %s", comment)
	}
	in.Gate.Passed, in.Gate.Commands[1].ExitCode = false, 1
	in.GateOutput = strings.Repeat("가", 30000)
	comment = BuildReleaseComment(in, pass, false)
	if !strings.Contains(comment, "## Verdict: CHANGES_REQUESTED") || !strings.Contains(comment, "exit 1") || !strings.Contains(comment, "1. gate 실패") {
		t.Fatal("gate failure did not override passing review")
	}
	start := strings.Index(comment, "Gate output excerpt:\n") + len("Gate output excerpt:\n")
	end := strings.Index(comment[start:], "\n\n### Minor") + start
	assertReleaseExcerpt(t, comment[start:end], in.GateOutput)
}

func TestBuildReleaseFixGoal(t *testing.T) {
	t.Parallel()
	in := releaseTextInput()
	for _, test := range []struct {
		ids  []string
		want string
	}{
		{nil, "fix-42-1"},
		{[]string{"fix-42-3", "fix-43-2", "fix-42-1", "fix-42-note"}, "fix-42-2"},
		{[]string{"fix-42-1", "fix-42-2"}, "fix-42-3"},
	} {
		data, err := BuildReleaseFixGoal(in, releaseTextFindings(), test.ids)
		if err != nil {
			t.Fatal(err)
		}
		goal, tasks, edges, err := graph.ParseGoalSpec(data)
		if err != nil {
			t.Fatal(err)
		}
		if goal.ID != test.want || len(tasks) != 1 || tasks[0].ID != "fix" || tasks[0].Title != "blocking findings를 고친다" || len(tasks[0].Touches) != 0 || len(edges) != 0 {
			t.Fatalf("wrong fix definition: %s", data)
		}
		n := strings.TrimPrefix(test.want, "fix-42-")
		if goal.Title != "release fix "+n+": PR #42" {
			t.Fatal(goal.Title)
		}
		for _, want := range []string{in.URL, in.Head, "g-a, g-b", "findings를 통합 브랜치에서 고친다", "§3"} {
			if !strings.Contains(goal.Spec, want) {
				t.Errorf("missing Goal spec %q", want)
			}
		}
		if !strings.Contains(tasks[0].Spec, "2. [blocking] core/b.go:9 — Missing requirement\n   Blocking reason") {
			t.Fatal(tasks[0].Spec)
		}
	}
}

func TestReleaseFixGoalOmitsDepsAndTouches(t *testing.T) {
	t.Parallel()
	data, err := BuildReleaseFixGoal(releaseTextInput(), releaseTextFindings(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fields["tasks"], &entries); err != nil {
		t.Fatal(err)
	}
	if _, ok := entries[0]["deps"]; ok {
		t.Fatal("deps must be absent")
	}
	if _, ok := entries[0]["touches"]; ok {
		t.Fatal("touches must be absent")
	}
}

func TestReleaseFixGoalBoundsAndInvalidInput(t *testing.T) {
	t.Parallel()
	in := releaseTextInput()
	in.Gate.Passed = false
	in.GateOutput = strings.Repeat("가", 30000)
	data, err := BuildReleaseFixGoal(in, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, tasks, _, err := graph.ParseGoalSpec(data)
	if err != nil {
		t.Fatal(err)
	}
	assertReleaseExcerpt(t, tasks[0].Spec, "# Gate output\n\n"+in.GateOutput)
	in.Gate.Passed = true
	findings := releaseTextFindings()
	findings[1].Reason = strings.Repeat("나", 30000)
	data, err = BuildReleaseFixGoal(in, findings, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, tasks, _, err = graph.ParseGoalSpec(data)
	if err != nil || len(tasks[0].Spec) > 64*1024 || !utf8.ValidString(tasks[0].Spec) || !strings.Contains(tasks[0].Spec, "[truncated ") {
		t.Fatalf("findings were not bounded: %v", err)
	}
	if _, err := BuildReleaseFixGoal(in, nil, nil); err == nil {
		t.Fatal("accepted missing findings")
	}
	in.PR = 0
	if _, err := BuildReleaseFixGoal(in, findings, nil); err == nil {
		t.Fatal("accepted invalid PR")
	}
	in = releaseTextInput()
	in.Goals[0].Goal.ID = strings.Repeat("x", 64*1024)
	if _, err := BuildReleaseFixGoal(in, findings, nil); err == nil {
		t.Fatal("accepted oversized Goal spec")
	}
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
	for _, want := range []string{"## Release review", "`# Release`", "`# Goals`", "merged unchanged into the release branch", "assess whether each original numbered finding is resolved"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing contract %q", want)
		}
	}
}
