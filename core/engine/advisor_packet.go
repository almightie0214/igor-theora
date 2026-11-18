package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
)

func (e *Engine) advisorSpec(ctx context.Context, a *attemptState, id int64, request agent.AdviceRequest, s Settings) agent.Spec {
	child := *a
	child.runID, child.stage = id, "advisor"
	spec := e.roleSpec(ctx, &child, "advisor", s)
	request.TaskNumber = int64(a.task.Seq)
	spec.AdviceRequest = &request
	if request.Kind == "failure" {
		spec.CheckAdvice = func(ctx context.Context, choice agent.Advice) (string, error) {
			if choice.Verdict != "split" {
				return "", nil
			}
			data, err := json.Marshal(choice)
			if err != nil {
				return "", err
			}
			return e.deps.Store.CheckAttemptSplit(ctx, ref(a.task), a.runID, request.Body, string(data), e.deps.Clock.Now())
		}
	}
	spec.Packet = advisorPacket(a, request)
	spec.CheckSubmit, spec.OutputDir = nil, ""
	spec.ReadOutput = func(callID string) (string, error) { return e.advisorOutput(ctx, a, id, request, callID) }
	return spec
}

// Freeze before returning the request ID: the implementer continues while advice waits.
func (e *Engine) prepareAdvisorCLI(ctx context.Context, spec *agent.Spec, id int64, a *attemptState) (func() error, error) {
	if !cliChain(spec.ProviderName, spec.Fallback) {
		return func() error { return nil }, nil
	}
	tree, _, err := e.deps.Git.SubmitTree(ctx, a.worktree, a.base)
	if err != nil {
		return nil, err
	}
	return e.prepareCLIWorkDir(ctx, spec, id, a.base, tree)
}

func advisorPacket(a *attemptState, request agent.AdviceRequest) string {
	p := a.packet
	text := fmt.Sprintf("# Goal\n\n%s\n\n%s\n\nDesign: %s\n\n# Task\n\nID: %s\nTitle: %s\n\n%s\n\n# Repository\n\nbase_commit: %s\n\n# Advisor request\n\nRequest ID: %d\nKind: %s\nParent run: %d\n\n%s\n", p.GoalTitle, p.GoalSpec, p.GoalDesign, a.task.ID, a.task.Title, a.task.Spec, a.base, request.ID, request.Kind, a.runID, request.Body)
	if request.Kind == "failure" {
		text += "\n# Original task context (read-only data)\n\n" + agent.BuildPacket(p)
		text += "\n# Failure execution history\n\n" + a.feedback
	}
	if p.Decisions != "" {
		text += "\n# Decisions\n\n" + p.Decisions + "\n"
	}
	return text + "\n# Scope\n\nGoal 설계와 Task가 가리키는 DESIGN 절을 직접 읽고 판단한다. 중간 diff 감독이나 최종 독립 검토가 아니다. 쓰기·명령·Task 분할·Goal 변경 권한은 없다.\n\n# Finish\n\nsubmit_advice로 이 요청에만 답한다.\n"
}
