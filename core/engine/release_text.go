package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// ReleaseGoal contains only the Tasks included in the release, plus whole-Goal usage.
// The caller selects Tasks by merged_commit membership in the release's rev-list.
type ReleaseGoal struct {
	Goal  graph.Goal
	Tasks []graph.Task
	Usage store.UsageRow
}

// ReleaseInput is a snapshot supplied by the release run. PriorFindings must be
// the complete ordered findings from the same PR's last changes_requested run;
// their one-based positions are their numbers, as in agent.Review.
type ReleaseInput struct {
	PR                                                               int
	URL, ReleaseBranch, Remote, RemoteCommit, Head, Branch, DiffStat string
	Goals                                                            []ReleaseGoal
	Gate                                                             gate.Report
	GateOutput                                                       string
	PriorFindings                                                    []agent.Finding
	ImplementerClaims                                                []string
}

func BuildReleasePacket(in ReleaseInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Release\n\nPR #%d %s\nRelease branch: %s\n%s/%s commit: %s\nhead: %s\n이 PR이 그대로 release 브랜치에 병합된다.\n\n# Goals\n", in.PR, in.URL, in.ReleaseBranch, in.Remote, in.ReleaseBranch, in.RemoteCommit, in.Head)
	for _, g := range in.Goals {
		fmt.Fprintf(&b, "\nGoal %s: %s\n\n%s\n", g.Goal.ID, g.Goal.Title, g.Goal.Spec)
		for _, task := range g.Tasks {
			fmt.Fprintf(&b, "\nTask %s: %s\n\n%s\nmerged_commit: %s\n", task.ID, task.Title, task.Spec, task.MergedCommit)
		}
	}
	fmt.Fprintf(&b, "\n# Repository\n\nIntegration branch: %s\nDiff statistics:\n%s\n\nGate results:\n", in.Branch, in.DiffStat)
	writeReleaseGate(&b, in.Gate)
	fmt.Fprintf(&b, "\n%s\n", releaseExcerpt(in.GateOutput))
	if len(in.PriorFindings) > 0 {
		b.WriteString("\n# Prior findings\n\n")
		writeReleaseFindings(&b, in.PriorFindings, "")
		b.WriteString("\n해결 여부를 먼저 판정하라. 거절 사유가 타당하면 닫고, 아니면 같은 번호로 다시 올려라. 새 finding은 blocking만 올린다.\n\n# Implementer claims\n\n다음 설명은 검증 대상이지 사실이 아니다. diff와 요구 사항, gate 결과에 대조하라.\n")
		for _, claim := range in.ImplementerClaims {
			fmt.Fprintf(&b, "\nsubmit.summary: %s\n", claim)
		}
	}
	b.WriteString("\n# Finish\n\n검토가 끝나면 `submit_review`를 호출한다.\n")
	return b.String()
}

func BuildReleasePRBody(in ReleaseInput) string {
	var b strings.Builder
	b.WriteString("## Goals\n\n| Goal id | Goal title | Task id | merged_commit |\n| --- | --- | --- | --- |\n")
	for _, g := range in.Goals {
		for _, task := range g.Tasks {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", releaseCell(g.Goal.ID), releaseCell(g.Goal.Title), releaseCell(task.ID), releaseCell(task.MergedCommit[:min(12, len(task.MergedCommit))]))
		}
	}
	b.WriteString("\n## Usage\n\n```text\ngoal runs failed input cached output\n")
	for _, g := range in.Goals {
		u := g.Usage
		fmt.Fprintf(&b, "%s %d %d %d %d %d\n", g.Goal.ID, u.Runs, u.Failed, u.Input, u.Cached, u.Output)
	}
	b.WriteString("```\n\n## Gate\n\n")
	writeReleaseGate(&b, in.Gate)
	fmt.Fprintf(&b, "\nhead: %s\n", in.Head)
	return b.String()
}

func BuildReleaseComment(in ReleaseInput, review agent.Review, fixLimit bool) string {
	var b strings.Builder
	verdict := "PASS"
	if !in.Gate.Passed || review.Verdict != "pass" || releaseHasBlocking(review.Findings) {
		verdict = "CHANGES_REQUESTED"
	}
	fmt.Fprintf(&b, "## Verdict: %s\n\n### 기계 검사\n", verdict)
	writeReleaseGate(&b, in.Gate)
	b.WriteString("\n### Blocking findings\n")
	if !in.Gate.Passed {
		fmt.Fprintf(&b, "1. gate 실패 — head %s\n\nGate output excerpt:\n%s\n", in.Head, releaseExcerpt(in.GateOutput))
	} else {
		writeReleaseFindings(&b, review.Findings, "blocking")
	}
	b.WriteString("\n### Minor (verdict에 영향 없음)\n")
	writeReleaseFindings(&b, review.Findings, "minor")
	b.WriteString("\n### 범위\n")
	for _, g := range in.Goals {
		fmt.Fprintf(&b, "- %s: %s\n", g.Goal.ID, g.Goal.Title)
	}
	fmt.Fprintf(&b, "\nhead: %s\n", in.Head)
	if fixLimit {
		b.WriteString("\nfix limit reached\n")
	}
	return b.String()
}

// BuildReleaseFixGoal returns goal-add JSON; registration and the three-Goal
// limit belong to the caller. Registered IDs may include unrelated prefixes.
func BuildReleaseFixGoal(in ReleaseInput, findings []agent.Finding, registeredIDs []string) ([]byte, error) {
	if in.PR <= 0 {
		return nil, fmt.Errorf("release fix requires a positive PR number")
	}
	used := make(map[string]bool, len(registeredIDs))
	for _, id := range registeredIDs {
		used[id] = true
	}
	n := 1
	for used[fmt.Sprintf("fix-%d-%d", in.PR, n)] {
		n++
	}
	ids := make([]string, 0, len(in.Goals))
	for _, g := range in.Goals {
		ids = append(ids, g.Goal.ID)
	}
	var taskSpec strings.Builder
	if !in.Gate.Passed {
		taskSpec.WriteString("# Gate output\n\n")
		taskSpec.WriteString(in.GateOutput)
	} else {
		if len(findings) == 0 {
			return nil, fmt.Errorf("release fix requires findings after a passed gate")
		}
		taskSpec.WriteString("# Findings\n\n")
		writeReleaseFindings(&taskSpec, findings, "")
	}
	data, err := json.Marshal(map[string]any{
		"id":    fmt.Sprintf("fix-%d-%d", in.PR, n),
		"title": fmt.Sprintf("release fix %d: PR #%d", n, in.PR),
		"spec":  fmt.Sprintf("PR: %s\nhead: %s\nGoals: %s\nfindings를 통합 브랜치에서 고친다. 읽을 DESIGN 절은 finding이 가리키는 파일이 속한 절과 §3이다", in.URL, in.Head, strings.Join(ids, ", ")),
		"tasks": []map[string]string{{"id": "fix", "title": "blocking findings를 고친다", "spec": releaseExcerpt(taskSpec.String())}},
	})
	if err != nil {
		return nil, err
	}
	if _, _, _, err := graph.ParseGoalSpec(data); err != nil {
		return nil, fmt.Errorf("release fix Goal: %w", err)
	}
	return data, nil
}

func releaseExcerpt(text string) string {
	var out gateText
	out.write(text)
	return out.string()
}

func writeReleaseGate(b *strings.Builder, report gate.Report) {
	for _, command := range report.Commands {
		fmt.Fprintf(b, "- %q: exit %d\n", command.Argv, command.ExitCode)
	}
}

func writeReleaseFindings(b *strings.Builder, findings []agent.Finding, severity string) {
	for i, f := range findings {
		if severity == "" || f.Severity == severity {
			fmt.Fprintf(b, "%d. [%s] %s:%d — %s\n   %s\n", i+1, f.Severity, f.File, f.Line, f.Summary, f.Reason)
		}
	}
}

func releaseHasBlocking(findings []agent.Finding) bool {
	for _, f := range findings {
		if f.Severity == "blocking" {
			return true
		}
	}
	return false
}

func releaseCell(text string) string {
	return strings.NewReplacer("|", "\\|", "\r", "", "\n", "<br>").Replace(text)
}
