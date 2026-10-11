package release

import (
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Goal contains only the Tasks included in the release, plus whole-Goal usage.
// The caller selects Tasks by merged_commit membership in the release's rev-list.
type Goal struct {
	Goal  graph.Goal
	Tasks []graph.Task
	Usage store.UsageRow
}

// Input is a snapshot supplied by the release run. PriorFindings must be
// the complete ordered findings from the same PR's last changes_requested run;
// their one-based positions are their numbers, as in agent.Review.
type Input struct {
	PR                                                               int
	URL, ReleaseBranch, Remote, RemoteCommit, Head, Branch, DiffStat string
	Goals                                                            []Goal
	Gate                                                             gate.Report
	GateSkipped                                                      bool
	GateOutput                                                       string
	PriorFindings                                                    []agent.Finding
	ImplementerClaims                                                []string
}

func Packet(in Input) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Landing\n\nPR #%d %s\nMain branch: %s\n%s/%s commit: %s\nhead: %s\n검증한 head를 main에 fast-forward push한다.\n\n# Goal\n", in.PR, in.URL, in.ReleaseBranch, in.Remote, in.ReleaseBranch, in.RemoteCommit, in.Head)
	for _, g := range in.Goals {
		fmt.Fprintf(&b, "\nGoal %s: %s\n\n%s\n", g.Goal.ID, g.Goal.Title, g.Goal.Spec)
		if g.Goal.Design != "" {
			fmt.Fprintf(&b, "\nDesign: docs/design/%s.md\n\n%s\n", g.Goal.ID, g.Goal.Design)
		}
		for _, task := range g.Tasks {
			fmt.Fprintf(&b, "\nTask %s: %s\n\n%s\nmerged_commit: %s\n", task.ID, task.Title, task.Spec, task.MergedCommit)
		}
	}
	fmt.Fprintf(&b, "\n# Repository\n\nIntegration branch: %s\nDiff statistics:\n%s\n\nGate results:\n", in.Branch, in.DiffStat)
	writeReleaseGate(&b, in)
	fmt.Fprintf(&b, "\n%s\n", releaseExcerpt(in.GateOutput))
	if len(in.PriorFindings) > 0 {
		b.WriteString("\n# Prior findings\n\n")
		writeReleaseFindings(&b, in.PriorFindings, "")
		b.WriteString("\n각 이전 finding의 해결 여부를 `prior`에 적는다. 해결되지 않았으면 새 finding에 `reraises`로 다시 올린다. 새 finding은 blocking만 올린다.\n\n# Implementer claims\n\n다음 설명은 검증 대상이지 사실이 아니다. diff와 요구 사항, gate 결과에 대조하라.\n")
		for _, claim := range in.ImplementerClaims {
			fmt.Fprintf(&b, "\nsubmit.summary: %s\n", claim)
		}
	}
	b.WriteString("\n# Finish\n\n검토가 끝나면 `submit_review`를 호출한다.\n")
	return b.String()
}

func PRBody(in Input) string {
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
	writeReleaseGate(&b, in)
	fmt.Fprintf(&b, "\nhead: %s\n", in.Head)
	return b.String()
}

func Comment(in Input, review agent.Review, fixLimit bool) string {
	var b strings.Builder
	verdict := "PASS"
	if (!in.GateSkipped && !in.Gate.Passed) || review.Verdict != "pass" || releaseHasBlocking(review.Findings) {
		verdict = "CHANGES_REQUESTED"
	}
	fmt.Fprintf(&b, "## Verdict: %s\n\n### 기계 검사\n", verdict)
	writeReleaseGate(&b, in)
	b.WriteString("\n### Blocking findings\n")
	if !in.GateSkipped && !in.Gate.Passed {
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

func releaseExcerpt(text string) string {
	var out gate.Text
	out.Add(text)
	return out.String()
}

func writeReleaseGate(b *strings.Builder, in Input) {
	if in.GateSkipped {
		b.WriteString("착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다\n")
		return
	}
	for _, command := range in.Gate.Commands {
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
