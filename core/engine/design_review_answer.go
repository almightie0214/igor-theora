package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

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
