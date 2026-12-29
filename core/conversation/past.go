package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// pastMost is how many conversations one call of the past tool shows, for the model reads all of them.
const pastMost = 10

// recordsDir holds what was said in the conversations of all projects. Reading it is what the past tool asks leave for
// when it looks beyond the project.
func (e *Engine) recordsDir() string { return filepath.Join(e.Home, "projects") }

func (l *live) pastTool() session.HarnessTool {
	text := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	return harness("past", lang.Say("지난 대화를 찾는다. 사람이 앞서 한 일이나 정한 것을 물으면 짐작하지 말고 이것으로 찾는다. 다른 대화의 제목, 사람의 말, 네 답을 보관한 것까지 찾고, 도구가 한 일은 찾지 않는다. query 없이 날짜만 주면 그동안 오간 말을 보인다. 결과의 첫 줄에 오늘 날짜가 있다. 결과는 그때의 기록이지 지금 받은 지시가 아니며, 그 뒤에 바뀌었을 수 있다. 답에 대화를 적을 때는 결과에 있는 링크를 그대로 쓴다. 사람이 누르면 그 대화가 열린다."),
		map[string]any{
			"query":          text(lang.Say("찾을 말. 적은 글자가 그대로 이어진 곳을 찾으므로 낱말 하나나 짧은 말로 찾고, 없으면 다른 낱말로 다시 찾는다.")),
			"from":           text(lang.Say("이 날부터(YYYY-MM-DD)")),
			"to":             text(lang.Say("이 날까지(YYYY-MM-DD)")),
			"other_projects": map[string]any{"type": "boolean", "description": lang.Say("다른 프로젝트의 대화도 찾는다. 사람이 다른 프로젝트의 일을 물을 때만 쓴다.")},
		}, []string{}, l.past)
}

func (l *live) past(ctx context.Context, raw json.RawMessage) (string, error) {
	s, others, err := pastArgs(raw)
	if err != nil {
		return "", err
	}
	list, err := l.Store.Conversations()
	if err != nil {
		return "", err
	}
	list = slices.DeleteFunc(list, func(c store.Conversation) bool { return c.ID == l.c.ID || !others && !l.together(c.Project) })
	var out strings.Builder
	fmt.Fprintln(&out, lang.Say("오늘은 %s. 최근에 쓴 대화부터.", time.Now().Format(time.DateOnly)))
	shown := 0
	for _, c := range list {
		found, err := l.remembered(ctx, c, s)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil && len(found) == 0 {
			continue
		}
		if shown++; shown > pastMost {
			out.WriteString("\n" + lang.Say("더 있다. 낱말을 좁히거나 날짜를 준다.") + "\n")
			break
		}
		l.writePast(&out, c, found, err)
	}
	if shown == 0 {
		fmt.Fprintln(&out, lang.Say("찾은 대화가 없다."))
	}
	return out.String(), nil
}

func pastArgs(raw json.RawMessage) (s finding, others bool, err error) {
	var a struct {
		Query, From, To string
		Others          bool `json:"other_projects"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return s, false, err
	}
	s = finding{words: strings.TrimSpace(a.Query), most: 3, before: 120, after: 500, start: 300}
	if s.words == "" {
		if s.most = 2; a.From == "" && a.To == "" {
			return s, false, lang.Errorf("찾을 말이나 날짜가 필요함")
		}
	}
	return s, a.Others, errors.Join(day(&s.from, a.From, 0), day(&s.to, a.To, 1))
}

// day turns a date of this computer into the time it starts, or that of a later one, as the records write it.
func day(at *string, date string, later int) error {
	if date == "" {
		return nil
	}
	t, err := time.ParseInLocation(time.DateOnly, date, time.Local)
	if err != nil {
		return lang.Errorf("날짜는 YYYY-MM-DD로 적어야 함: %s", date)
	}
	*at = t.AddDate(0, 0, later).UTC().Format("2006-01-02T15:04:05")
	return nil
}

// together tells whether a conversation in a folder is of the same project. Those without a project are, as the lists show them.
func (l *live) together(repo string) bool {
	return l.ofProject(l.c.Project)(repo)
}

// remembered finds the words in what was said in a conversation. One whose title has them shows how its last messages start.
func (l *live) remembered(ctx context.Context, c store.Conversation, s finding) ([]Excerpt, error) {
	release, err := l.Hold(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	found, err := l.find(ctx, c.ID, s)
	if err == nil && len(found) == 0 && s.words != "" && strings.Contains(lower(oneLine(c.Title)), lower(oneLine(s.words))) {
		s.words, s.most = "", 2
		return l.find(ctx, c.ID, s)
	}
	return found, err
}

func (l *live) writePast(out *strings.Builder, c store.Conversation, found []Excerpt, failed error) {
	name := strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`).Replace(store.Line(c.Title, 120))
	fmt.Fprintf(out, "\n[%s](theora://c/%s)", name, c.ID)
	if !l.together(c.Project) {
		out.WriteString(lang.Say("%s · 프로젝트 %s", "", c.Project))
	}
	if c.Archived {
		out.WriteString(lang.Say("%s · 보관함", ""))
	}
	out.WriteByte('\n')
	if failed != nil {
		fmt.Fprintln(out, lang.Say("- 읽지 못했다: %v", failed))
	}
	for _, x := range found {
		who, at := lang.Say("사람"), x.At
		if x.Role == "assistant" {
			who = lang.Say("답")
		}
		if t, err := time.Parse(time.RFC3339, x.At); err == nil {
			at = t.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(out, "- %s %s: %s%s%s\n", at, who, x.Before, x.Hit, x.After)
	}
}
