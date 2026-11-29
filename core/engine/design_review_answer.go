package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	designReviseGuidance = "같은 round 지적은 먼저 공통 원인으로 묶고, 원인에서 나온 한 문장 찾기 기준으로 설계 Markdown 전 절과 Goal 카드 전 Task(title·spec·touches·allowed·deps·checks) 및 width 줄을 전수 점검하라. 지적마다 특수 예외를 덧붙이지 말고 문제를 만든 주인 구조 한 곳에서 고친다. reply에는 공통 원인 묶음별 원인·주인·찾기 기준·찾은 자리와 각 지적 번호의 처리를 적는다."
	designPriorGuidance  = "\n`# Designer reply`의 원인·주인·찾기 기준 주장은 검증 대상이지 사실이 아니다. `# Design` 전 절과 `# Goal card` 전 Task에 대조하고, 해결 기준은 reviewer 계약의 Prior findings and dispositions 절(증상만 막음 포함)을 따른다.\n"
)

func designRevisePrompt(action string, revision, runID int64, body string) string {
	return fmt.Sprintf("# Review findings\n반영한 판본은 draft_action %s으로 다시 제안한다.\n설계 검토 r%d (run %d)의 지적을 반영한다.\n%s\n\n%s", action, revision, runID, designReviseGuidance, body)
}

func designReviewStalledNotice(revision int64, chains []string) string {
	return fmt.Sprintf(lang.Text(lang.Current(), "r%d 설계 검토에서 같은 지적이 두 번 연달아 해결되지 않아(%s) 자동 수정을 멈췄습니다. 방향을 정해 메시지를 보내면 이어서 진행합니다."), revision, strings.Join(chains, ", "))
}

func countReviewFindings(findings []agent.Finding) (blocking, minor int) {
	for _, finding := range findings {
		if finding.Severity == "blocking" {
			blocking++
		} else {
			minor++
		}
	}
	return blocking, minor
}

func (e *Engine) designReviewRunResults(ctx context.Context) (map[int64]string, error) {
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return nil, err
	}
	results := make(map[int64]string)
	for _, run := range runs {
		if run.Stage == "design_review" {
			results[run.ID] = run.Result
		}
	}
	return results, nil
}

func decodeDesignReviewResult(results map[int64]string, runID int64, draft string) (*designReviewResult, error) {
	data := results[runID]
	if data == "" || data == "null" {
		return nil, nil
	}
	var value designReviewResult
	if err := json.Unmarshal([]byte(data), &value); err != nil {
		return nil, fmt.Errorf("read design review %d: %w", runID, err)
	}
	if value.Draft != draft || value.Review == nil || value.Reused != 0 {
		return nil, nil
	}
	return &value, nil
}

func designReviewRoundsFrom(results map[int64]string, turns []store.DesignTurn, draft string) ([]designReviewResult, error) {
	var rounds []designReviewResult
	for _, turn := range turns {
		if turn.Kind != "review" {
			continue
		}
		value, err := decodeDesignReviewResult(results, turn.RunID, draft)
		if err != nil {
			return nil, err
		}
		if value != nil {
			rounds = append(rounds, *value)
		}
	}
	return rounds, nil
}

func designReviewLatestFrom(results map[int64]string, turns []store.DesignTurn, before int64, draft string) (*designReviewResult, error) {
	if before > 0 {
		for i, turn := range turns {
			if turn.ID >= before {
				turns = turns[:i]
				break
			}
		}
	}
	rounds, err := designReviewRoundsFrom(results, turns, draft)
	if err != nil || len(rounds) == 0 {
		return nil, err
	}
	return &rounds[len(rounds)-1], nil
}

func (e *Engine) designReviewPriorAndRuns(ctx context.Context, turns []store.DesignTurn, before int64, draft string) (map[int64]string, []agent.Finding, error) {
	results, err := e.designReviewRunResults(ctx)
	if err != nil {
		return nil, nil, err
	}
	latest, err := designReviewLatestFrom(results, turns, before, draft)
	if err != nil || latest == nil || latest.Review == nil || latest.Review.Verdict != "changes_requested" {
		return results, nil, err
	}
	return results, latest.Review.Findings, nil
}

func designReviewParent(results map[int64]string, deliveries []store.DesignDelivery, request store.DesignTurn, draft string) (store.DesignDelivery, *designReviewResult, error) {
	if request.Kind != "revise" {
		return store.DesignDelivery{}, nil, nil
	}
	source := designDeliveryAt(deliveries, request.ID)
	if source.ID == 0 || source.SourceTurnID == nil {
		return store.DesignDelivery{}, nil, nil
	}
	prevTurn := designDeliveryAt(deliveries, *source.SourceTurnID)
	if prevTurn.ID == 0 || prevTurn.Kind != "review" || prevTurn.RunID <= 0 {
		return store.DesignDelivery{}, nil, nil
	}
	prev, err := decodeDesignReviewResult(results, prevTurn.RunID, draft)
	if err != nil || prev == nil || prev.Review.Verdict != "changes_requested" {
		return store.DesignDelivery{}, nil, err
	}
	return prevTurn, prev, nil
}

func applyDesignReviewConvergence(value *designReviewResult, results map[int64]string, deliveries []store.DesignDelivery, request store.DesignTurn) error {
	prevTurn, prev, err := designReviewParent(results, deliveries, request, value.Draft)
	if err != nil || prev == nil {
		return err
	}
	_, orig, err := designReviewParent(results, deliveries, designReviewSource(deliveries, prevTurn.ID), value.Draft)
	if err != nil || orig == nil {
		return err
	}
	var chains []string
	for i, finding := range value.Review.Findings {
		j := finding.Reraises
		if finding.Severity != "blocking" || !blockingFinding(prev.Review.Findings, j) {
			continue
		}
		k := prev.Review.Findings[j-1].Reraises
		if blockingFinding(orig.Review.Findings, k) {
			chains = append(chains, fmt.Sprintf("r%d-%d → r%d-%d → r%d-%d", orig.Revision, k, prev.Revision, j, value.Revision, i+1))
		}
	}
	if len(chains) > 0 {
		value.Stalled = true
		value.StalledChains = chains
	}
	return nil
}

func finishDesignReviewResult(chat store.DesignChat, action string, result agent.Result, reviewRuns map[int64]string, deliveries []store.DesignDelivery, request store.DesignTurn, err error) (any, error) {
	if result.Kind == "steered" {
		return designSteeredResult(), err
	}
	value := &designReviewResult{Revision: chat.Revision, Draft: chat.DraftID, Review: result.Review, action: action}
	if err != nil {
		return value, err
	}
	if result.Review == nil {
		return value, &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if result.Review.Verdict == "changes_requested" {
		err = applyDesignReviewConvergence(value, reviewRuns, deliveries, request)
	}
	return value, err
}

func designReviewFindings(findings []agent.Finding) string {
	code := lang.Current()
	line := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	var out strings.Builder
	for i, finding := range findings {
		file := finding.File
		if finding.Line > 0 {
			file += fmt.Sprintf(":%d", finding.Line)
		}
		fmt.Fprintf(&out, "%d. [%s] %s — %s\n", i+1, line.Replace(finding.Severity), line.Replace(file), line.Replace(finding.Summary))
		for _, field := range []struct{ name, text string }{
			{lang.Text(code, "규칙"), finding.Rule},
			{lang.Text(code, "근거"), finding.Reason},
			{lang.Text(code, "경위"), finding.Trigger},
			{lang.Text(code, "제안"), finding.Fix},
		} {
			if field.text != "" {
				fmt.Fprintf(&out, "   - **%s**: %s\n", field.name, line.Replace(field.text))
			}
		}
	}
	return out.String()
}

func (e *Engine) designChangesBody(ctx context.Context, turn store.DesignTurn, value *designReviewResult) (string, error) {
	code := lang.Current()
	var out strings.Builder
	out.WriteString(designReviewFindings(value.Review.Findings))
	if len(value.Review.Prior) > 0 {
		_, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
		if err != nil {
			return "", err
		}
		latest, err := e.designReviewLatest(ctx, turns, turn.ID, value.Draft)
		if err != nil {
			return "", err
		}
		if latest != nil {
			var table strings.Builder
			designReviewRows(&table, *latest, value)
			fmt.Fprintf(&out, "\n**%s**\n\n%s", lang.Text(code, "이전 지적 판정"), table.String())
		}
	}
	fmt.Fprintf(&out, "\n**%s**: %s", lang.Text(code, "검토 요약"), value.Review.Summary)
	return out.String(), nil
}

func designReviewTable(rounds []designReviewResult) string {
	var out strings.Builder
	for i, round := range rounds {
		var next *designReviewResult
		if i+1 < len(rounds) {
			next = &rounds[i+1]
		}
		designReviewRows(&out, round, next)
	}
	if out.Len() == 0 {
		return lang.Text(lang.Current(), "지적 없이 PASS")
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func designReviewRows(out *strings.Builder, round designReviewResult, next *designReviewResult) {
	code := lang.Current()
	cell := strings.NewReplacer("|", "\\|", "\r\n", " ", "\n", " ", "\r", " ")
	for n, finding := range round.Review.Findings {
		if out.Len() == 0 {
			out.WriteString(lang.Text(code, "| 지적 | 심각도 | 내용 | 대응 | 결과 |\n| --- | --- | --- | --- | --- |\n"))
		}
		reason, fix := lang.Text(code, "다음 검토가 판정하지 않음"), ""
		if round.Review.Verdict == "pass" {
			reason, fix = finding.Reason, lang.Text(code, "미해결 (PASS minor)")
		} else if next != nil {
			reason, fix = designFindingResponse(*next, n+1)
		}
		fmt.Fprintf(out, "| r%d-%d | %s | %s | %s | %s |\n", round.Revision, n+1, cell.Replace(finding.Severity), cell.Replace(finding.Summary), cell.Replace(reason), fix)
	}
}

func designFindingResponse(next designReviewResult, index int) (string, string) {
	code := lang.Current()
	for _, prior := range next.Review.Prior {
		if prior.Finding != index {
			continue
		}
		if !prior.Resolved {
			for n, finding := range next.Review.Findings {
				if finding.Reraises == index {
					return prior.Reason, fmt.Sprintf(lang.Text(code, "미해결 (r%d-%d 재지적)"), next.Revision, n+1)
				}
			}
			return prior.Reason, lang.Text(code, "미해결")
		}
		return prior.Reason, lang.Text(code, "해결")
	}
	return lang.Text(code, "다음 검토가 판정하지 않음"), ""
}
