package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type mergedNext struct {
	Base              string           `json:"base"`
	Candidate         string           `json:"candidate"`
	GateRun           int64            `json:"gate_run,omitempty"`
	Kind              string           `json:"kind,omitempty"`
	PreviousBase      string           `json:"previous_base,omitempty"`
	PreviousCandidate string           `json:"previous_candidate,omitempty"`
	Files             []string         `json:"files,omitempty"`
	Commits           []string         `json:"commits,omitempty"`
	Markers           []conflictMarker `json:"markers,omitempty"`
}

type mergedTree struct {
	Next                                    mergedNext
	PreviousBase, PreviousCandidate, Output string
	Round                                   int
}

// A stopped merged-tree gate continues the same round from the merged tree, like any other merged failure.
func mergeContinue(run store.Run) *mergedNext {
	if run.Stage != "merge" || (run.Failure != graph.MergedGateFailed && run.Failure != graph.StoppedCheck) || run.Status != "failed" {
		return nil
	}
	var value struct {
		Continue *mergedNext `json:"continue"`
	}
	if json.Unmarshal([]byte(run.Result), &value) != nil {
		return nil
	}
	return value.Continue
}

func (e *Engine) continueMergedRound(a *attemptState) {
	tree := a.mergedTree
	a.base, a.candidate, a.round = tree.Next.Base, tree.Next.Candidate, tree.Round+1
	a.entry, a.fromReview = "implement", false
	a.mergedGateDue = true
	a.packet.BaseCommit = a.base
	a.gateOutput = tree.Output
	a.feedback = mergedRoundMessage(a.round, tree)
}

// Only a capture with no new commit may defer head sync to merge.
func unchangedMergedCapture(a *attemptState) bool {
	value, ok := a.result.(map[string]any)
	return a.mergedGateDue && a.mergedTree != nil && a.round == a.mergedTree.Round+1 && a.candidate == a.mergedTree.Next.Candidate && ok && value["unchanged"] == true
}

func mergedRoundMessage(round int, tree *mergedTree) string {
	return fmt.Sprintf("# Round %d\n\n# Merged tree\n통합 브랜치가 `%s`에서 `%s`로 움직였고 엔진이 그 head를 이 worktree에 병합했다 (HEAD `%s`). 병합한 tree의 gate가 실패했다(아래 출력). 후보가 원인이면 고친다. 후보가 건드리지 않은 곳의 실패(flake 등)면 고치지 말고 `submit.summary`에 근거(실패한 테스트·패키지, 후보 diff와 무관한 이유)를 적어 그대로 submit한다. 이제 diff의 기준 `base_commit`은 `%s`다.\n\n# Gate output\n%s", round, shortID(tree.PreviousBase), shortID(tree.Next.Base), shortID(tree.Next.Candidate), tree.Next.Base, tree.Output)
}

// A round a person stopped names the command, its elapsed time, the open units and the output tail, so the
// implementer starts from that place instead of submitting an unchanged candidate into the same stop.
func stoppedRoundMessage(round int, stopped *gate.StoppedCheck, output string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Round %d\n\n# 사람이 멈춘 검사\n", round)
	b.WriteString("이 round의 검사는 사람이 멈췄다. 아래 멈춘 자리부터 본다. 같은 검사를 그대로 다시 돌리면 다시 멈출 수 있으니, 먼저 멈춘 원인을 고치거나 후보가 원인이 아님을 근거로 적는다.\n")
	if stopped == nil {
		b.WriteString("\n멈춘 자리 기록이 없다(명령이 시작되기 전에 멈췄다).\n")
	} else {
		for _, command := range stopped.Commands {
			fmt.Fprintf(&b, "\n- 명령: %s\n- 경과: %.1f초\n", strings.Join(command.Argv, " "), command.Seconds)
			if len(command.Units) > 0 {
				fmt.Fprintf(&b, "- 멈춘 자리(단위): %s\n", strings.Join(command.Units, ", "))
			} else if len(command.PendingPackages) > 0 {
				fmt.Fprintf(&b, "- 결과 줄 없는 패키지(참고): %s\n", strings.Join(command.PendingPackages, ", "))
			}
			if command.Tail != "" {
				fmt.Fprintf(&b, "- 출력 뒤쪽:\n\n    %s\n", strings.ReplaceAll(strings.TrimRight(command.Tail, "\n"), "\n", "\n    "))
			}
		}
	}
	if output != "" {
		fmt.Fprintf(&b, "\n# 검사 요약\n\n    %s\n", strings.ReplaceAll(output, "\n", "\n    "))
	}
	return b.String()
}

// Only inside implement, before any model request; never discard implementer commits or edits, and never advance the integration branch here.
func (e *Engine) moveMergedTree(ctx context.Context, a *attemptState) error {
	if a.mergedTree == nil {
		return nil
	}
	repo, err := e.repo(ctx, a.branch)
	if err == nil {
		err = repo.FastForwardTask(ctx, a.worktree, a.mergedTree.Next.Candidate, a.mergedTree.PreviousCandidate)
	}
	if err != nil {
		return &agent.RunError{Failure: string(graph.InternalError), Cause: err}
	}
	return nil
}
