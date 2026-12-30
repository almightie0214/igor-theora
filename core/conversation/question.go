package conversation

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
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

// The screen adds its own field for writing an answer, so an option may carry neither name.
func otherOption(l lang.Language) string { return l.Say("기타") }
func writeOwn(l lang.Language) string    { return l.Say("직접 쓰기") }
func recommended() string                { return lang.Say("(추천)") }

func (l *live) questionTool() session.HarnessTool {
	text := func(limit int) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": limit}
	}
	options := array(object(map[string]any{"label": text(40), "description": text(300), "preview": map[string]any{"type": "string", "maxLength": 4000}}, "label", "description"))
	options["maxItems"] = 4
	questions := array(object(map[string]any{"question": text(300), "header": text(12), "multiSelect": map[string]string{"type": "boolean"}, "options": options}, "question", "header", "options"))
	questions["minItems"], questions["maxItems"] = 1, 4
	tool := harness("ask_human", lang.Say("사람이 정해야 하는 것을 카드로 묻고 답을 기다린다. 사람은 늘 직접 쓸 수 있으니 '%s'나 '%s'는 넣지 않는다. 선택지는 고를 것이 있으면 2~4개를 주고, 없으면 비워 직접 쓰게 한다. 추천하는 것은 맨 앞에 두고 이름 끝에 '%s'을 붙인다. 선택지의 preview는 마크다운 해석 없이 고정폭 글자로 그대로 보인다.", otherOption(lang.Current()), writeOwn(lang.Current()), recommended()), map[string]any{"questions": questions}, []string{"questions"}, l.askHuman)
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
	for i := range args.Questions {
		q := &args.Questions[i]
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
	if len(q.Options) == 0 { // The person writes the answer.
		q.Options = []QuestionOption{}
	}
	if len(q.Options) == 1 {
		return lang.Errorf("고르기는 2~4개이거나 없음. 고를 것이 하나뿐이면 묻지 말고 진행")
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
		if slices.ContainsFunc(lang.Languages(), func(l lang.Language) bool { return label == otherOption(l) || label == writeOwn(l) }) {
			return lang.Errorf("직접 쓰기는 화면이 붙임")
		}
		if utf8.RuneCountInString(o.Label) > 40 || utf8.RuneCountInString(o.Description) > 300 || utf8.RuneCountInString(o.Preview) > 4000 {
			return lang.Errorf("이름은 40자, 설명은 300자, 미리보기는 4000자 이내")
		}
	}
	return nil
}

// AttachToAsk keeps a file for the answer to an open question. It goes when the question closes, whether sent or not.
func (e *Engine) AttachToAsk(ctx context.Context, id, pid, name string, data []byte) (store.WordFile, error) {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil {
		return store.WordFile{}, lang.Errorf("기다리는 물음이 없음")
	}
	f, err := e.AttachFile(ctx, id, name, data)
	if err != nil {
		return f, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if p := l.pending; p != nil && p.ID == pid && p.Kind == "question" {
		p.attached = append(p.attached, f)
		return f, nil
	}
	e.dropDraftFiles(filepath.Join(l.c.Dir, draftFolder), store.HumanWord{Files: []store.WordFile{f}})
	return store.WordFile{}, lang.Errorf("기다리는 물음이 없음")
}

// answerQuestion hands the answers to the model. Attached files follow as the person's next words: a tool's output
// carries only text to some providers, and words stay when the context is compacted.
func (l *live) answerQuestion(p *Pending, a Answer) error {
	if a.Decision == "deny" {
		return l.finishAsk(a.Decision, map[string]any{"reason": a.Reason}, askResult{text: "error: " + lang.Say("사람이 거부함: %s", a.Reason)})
	}
	if a.Decision != "answer" {
		return lang.Errorf("질문에 대한 답이 필요함")
	}
	output, names, files, err := questionOutput(p.Questions, a)
	if err != nil {
		return err
	}
	if len(files) > 0 {
		w, err := prepareWord(nil, "", "", files)
		if err != nil {
			return err
		}
		made, err := saveWord(l.c.Dir, w, filepath.Join(l.c.Dir, draftFolder))
		if err != nil {
			return err
		}
		if _, err := l.Store.AddWord(l.c.ID, w); err != nil {
			return errors.Join(err, discardWord(l.c.Dir, made))
		}
	}
	// A file name is display data, never an answer the person selected or typed.
	data := map[string]any{"answers": a.Answers}
	if len(names) != 0 {
		data["file_names"] = names
	}
	return l.finishAsk(a.Decision, data, askResult{text: output})
}

// questionOutput gives the text the model sees, file names for the screen, and the attached files.
func questionOutput(questions []Question, a Answer) (output string, names map[string][]string, files []store.WordFile, err error) {
	if len(a.Answers) != len(questions) {
		return "", nil, nil, lang.Errorf("모든 질문에 답이 필요함")
	}
	var out strings.Builder
	out.WriteString(lang.Say("사람의 답:"))
	names = map[string][]string{}
	for _, q := range questions {
		formatted, err := q.answered(a.Answers[q.Question], len(a.Files[q.Question]) > 0)
		if err != nil {
			return "", nil, nil, err
		}
		for _, f := range a.Files[q.Question] {
			names[q.Question] = append(names[q.Question], f.Name)
			formatted = append(formatted, lang.Say("붙인 파일 %s", f.Name))
		}
		files = append(files, a.Files[q.Question]...)
		fmt.Fprintf(&out, "\n- %q = %q", q.Question, strings.Join(formatted, ", "))
	}
	if len(files) > 0 {
		out.WriteString(lang.Say("\n붙인 파일은 적은 순서대로 바로 뒤의 사람 말에 있다."))
	}
	return out.String(), names, files, nil
}

func (q *Question) answered(values []string, attached bool) ([]string, error) {
	if len(values) == 0 && !attached {
		return nil, lang.Errorf("모든 질문에 답이 필요함")
	}
	if !q.MultiSelect && len(values) > 1 {
		return nil, lang.Errorf("이 질문에는 하나만 고를 수 있음")
	}
	var formatted []string
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return nil, lang.Errorf("답이 비어 있음")
		}
		if !slices.ContainsFunc(q.Options, func(o QuestionOption) bool { return o.Label == value }) {
			value = lang.Say("직접 씀: %s", value)
		}
		formatted = append(formatted, value)
	}
	return formatted, nil
}
