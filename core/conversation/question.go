package conversation

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	MultiSelect bool             `json:"multiSelect,omitzero"`
	Options     []QuestionOption `json:"options"`
}

type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview,omitempty"`
}

func (l *live) questionTool() session.HarnessTool {
	text := func(limit int) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": limit}
	}
	options := array(object(map[string]any{"label": text(40), "description": text(300), "preview": map[string]any{"type": "string", "maxLength": 4000}}, "label", "description"))
	options["minItems"], options["maxItems"] = 2, 4
	questions := array(object(map[string]any{"question": text(300), "header": text(12), "multiSelect": map[string]string{"type": "boolean"}, "options": options}, "question", "header", "options"))
	questions["minItems"], questions["maxItems"] = 1, 4
	tool := harness("ask_human", "사람이 정해야 하는 것을 카드로 묻고 답을 기다린다. 사람은 늘 직접 쓸 수 있으니 '기타'는 넣지 않는다. 추천하는 것은 맨 앞에 두고 이름 끝에 '(추천)'을 붙인다. 선택지의 preview는 마크다운 해석 없이 고정폭 글자로 그대로 보인다.", map[string]any{"questions": questions}, []string{"questions"}, l.askHuman)
	tool.Verbatim = true
	return tool
}

func (l *live) askHuman(ctx context.Context, raw json.RawMessage) (string, error) {
	var args struct{ Questions []Question }
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&args); err != nil {
		return "", err
	}
	if n := len(args.Questions); n < 1 || n > 4 {
		return "", lang.Errorf("질문은 1~4개")
	}
	seen := map[string]bool{}
	var headers []string
	for _, q := range args.Questions {
		key := strings.TrimSpace(q.Question)
		if key == "" || seen[key] {
			return "", lang.Errorf("질문은 비거나 겹치면 안 됨")
		}
		seen[key] = true
		if utf8.RuneCountInString(q.Question) > 300 {
			return "", lang.Errorf("질문은 300자 이내")
		}
		if strings.TrimSpace(q.Header) == "" || utf8.RuneCountInString(q.Header) > 12 {
			return "", lang.Errorf("머리표는 1~12자")
		}
		if err := q.checkOptions(); err != nil {
			return "", err
		}
		headers = append(headers, q.Header)
	}
	return l.ask(ctx, &Pending{Kind: "question", ID: rand.Text(), Tool: "ask_human", Questions: args.Questions, Summary: strings.Join(headers, " · ")})
}

func (q *Question) checkOptions() error {
	if len(q.Options) < 2 {
		return lang.Errorf("고르기는 2~4개. 고를 것이 하나뿐이면 묻지 말고 진행")
	}
	if len(q.Options) > 4 {
		return lang.Errorf("고르기는 2~4개. 나누어 묻기")
	}
	seen := map[string]bool{}
	for _, o := range q.Options {
		label := strings.TrimSpace(o.Label)
		if label == "" || strings.TrimSpace(o.Description) == "" || seen[label] {
			return lang.Errorf("이름과 설명이 필요하고 이름은 겹치면 안 됨")
		}
		seen[label] = true
		if label == "기타" || label == "직접 쓰기" {
			return lang.Errorf("직접 쓰기는 화면이 붙임")
		}
		if utf8.RuneCountInString(o.Label) > 40 || utf8.RuneCountInString(o.Description) > 300 || utf8.RuneCountInString(o.Preview) > 4000 {
			return lang.Errorf("이름은 40자, 설명은 300자, 미리보기는 4000자 이내")
		}
	}
	return nil
}

func questionOutput(questions []Question, answers map[string][]string) (string, error) {
	if len(answers) != len(questions) {
		return "", lang.Errorf("모든 질문에 답이 필요함")
	}
	var out strings.Builder
	out.WriteString("사람의 답:")
	for _, q := range questions {
		values := answers[q.Question]
		if len(values) == 0 {
			return "", lang.Errorf("모든 질문에 답이 필요함")
		}
		if !q.MultiSelect && len(values) != 1 {
			return "", lang.Errorf("이 질문에는 하나만 고를 수 있음")
		}
		var formatted []string
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				return "", lang.Errorf("답이 비어 있음")
			}
			if !slices.ContainsFunc(q.Options, func(o QuestionOption) bool { return o.Label == value }) {
				value = "직접 씀: " + value
			}
			formatted = append(formatted, value)
		}
		fmt.Fprintf(&out, "\n- %q = %q", q.Question, strings.Join(formatted, ", "))
	}
	return out.String(), nil
}
