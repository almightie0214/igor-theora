package engine

import "context"

func (e *Engine) codeBudgetPacket(ctx context.Context, a *attemptState) error {
	if e.deps.MeasureLines == nil {
		return nil
	}
	head, err := e.goalHead(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	data, err := e.deps.Git.FileAt(ctx, head, "theora.budget.json")
	if err != nil {
		return err
	}
	if _, err := e.deps.ReadLineBudget(data); err != nil {
		return err
	}
	a.packet.CodeBudget = "이 상한은 전역 규칙이다. `theora.budget.json`을 고치지 않는다. 넘을 것 같으면 먼저 더 적은 코드로 쓸 수 있는지 보고, 그래도 필요하면 그대로 제출한다 — 엔진이 재서 기록하고 병합 때 상한에 더한다. 표(`sqlite_tables`)·패키지 수(`core_packages`)를 늘리면 Maestro가 판단한다."
	return nil
}

func (e *Engine) finishTaskPacket(ctx context.Context, a *attemptState) error {
	if err := e.codeBudgetPacket(ctx, a); err != nil {
		return err
	}
	return e.goalFixInput(ctx, a)
}
