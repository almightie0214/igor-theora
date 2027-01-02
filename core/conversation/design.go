package conversation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

var designContract = lang.Load("design.md")

// reviewDesign has a model look for what the specification leaves open. Its folder is its own, for several are looked at together.
func (l *live) reviewDesign(ctx context.Context, folder string, a *taskArgs) error {
	if !slices.ContainsFunc(a.OutOfScope, func(s string) bool { return strings.TrimSpace(s) != "" }) {
		return lang.Errorf("out_of_scope에 하지 않을 일을 하나 이상 적어야 함")
	}
	judge := l.judge()
	if judge == nil {
		return lang.Errorf("검토 모델이 비어 있음 · 설정 → 모델에서 정해야 함")
	}
	words, err := l.designWords(a.Words)
	if err != nil {
		return err
	}
	a.Words = make([]int, len(words))
	bodies := make([]string, len(words))
	for i, word := range words {
		a.Words[i], bodies[i] = word.Seq, word.Body
	}
	spec := map[string]any{"title": a.Title, "outcome": a.Outcome, "criteria": a.Criteria, "out_of_scope": a.OutOfScope, "constraints": a.Constraints, "human_words": bodies}
	if len(a.Design) > 0 {
		spec["design"] = a.StoredSpec().Design
	}
	brief, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	var missing []string
	s := session.Session{Provider: judge, Contract: designContract.Text(), Brief: string(brief), Tools: session.Tools{Harness: []session.HarnessTool{verdictTool(&missing)}}}
	if err := l.runIsolated(ctx, "design-review", filepath.Join(l.c.Dir, "readers", "judges", folder), s); err != nil {
		return lang.Errorf("설계 판정 실패: %w", err)
	}
	if len(missing) > 0 {
		return lang.Errorf("설계 미완\n%s\n사람에게 물어 정한 뒤 다시 등록", strings.Join(missing, "\n"))
	}
	return nil
}

func (l *live) designWords(seq []int) ([]store.HumanWord, error) {
	if len(seq) == 0 {
		return l.Store.RegistrationWords(l.c.ID)
	}
	slices.Sort(seq)
	var words []store.HumanWord
	for _, n := range slices.Compact(seq) {
		w, err := l.Store.HumanWord(l.c.ID, n)
		if err == nil && w.Delivery != "delivered" {
			err = lang.Errorf("도우미가 받지 않은 말")
		}
		if err != nil {
			return nil, lang.Errorf("사람 원문 %d를 확인할 수 없음: %w", n, err)
		}
		words = append(words, w)
	}
	return words, nil
}

func verdictTool(missing *[]string) session.HarnessTool {
	const schema = `{"type":"object","properties":{"missing":{"type":"array","maxItems":16,"items":{"type":"string","maxLength":300}}},"required":["missing"],"additionalProperties":false}`
	return session.HarnessTool{ToolSpec: codex.ToolSpec{Name: "verdict", Description: lang.Say("빠진 기준의 번호와 질문을 보고한다. 통과면 missing은 빈 배열이다."), Parameters: json.RawMessage(schema)}, Run: func(_ context.Context, raw json.RawMessage) (session.ToolResult, error) {
		var args map[string][]string
		if json.Unmarshal(raw, &args) != nil || len(args) != 1 || args["missing"] == nil || len(args["missing"]) > 16 {
			return session.ToolResult{Failed: true, Text: "error: " + lang.Say("missing에 최대 16개의 질문을 배열로 보고해야 함")}, nil
		}
		for _, question := range args["missing"] {
			number, body, ok := strings.Cut(question, ". ")
			if !ok || len(number) != 1 || number < "1" || number > "4" || strings.TrimSpace(body) == "" || strings.ContainsAny(question, "\r\n") || utf8.RuneCountInString(question) > 300 {
				return session.ToolResult{Failed: true, Text: "error: " + lang.Say("질문마다 1~4번 번호와 마침표를 붙여 300자 이내 한 줄로 적어야 함")}, nil
			}
		}
		*missing = args["missing"]
		return session.ToolResult{Text: "ok", End: session.Reported}, nil
	}}
}
