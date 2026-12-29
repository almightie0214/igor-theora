package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// scheduleArgs is a schedule as the assistant puts it to the person: something to say, or a Task.
type scheduleArgs struct {
	Name  string          `json:"name"`
	Every store.Every     `json:"every"`
	Repo  string          `json:"repo"`
	Say   string          `json:"say"`
	Task  json.RawMessage `json:"task"`
}

func (l *live) scheduleTool() session.HarnessTool {
	str := map[string]string{"type": "string"}
	return harness("schedule_add", lang.Say("정한 때마다 스스로 도는 예약을 만든다. 사람이 되풀이하거나 나중에 하라고 했을 때만 쓴다. say와 task 가운데 하나를 준다. say는 차례마다 새 대화에 보낼 말이고 그 대화는 사람 없이 돌며 읽기만 한다. task는 차례마다 새로 등록해 실행할 Task이고 검사를 통과하면 반영하고 origin이 있으면 push한다. 반영 전에 사람이 검토하도록 설정했으면 검토를 기다린다. 이 대화를 모르는 모델이 읽으므로 필요한 것을 말과 명세에 모두 적는다. 사람이 카드에서 확인한다."), map[string]any{
		"name": map[string]any{"type": "string", "description": lang.Say("사람이 목록에서 볼 짧은 이름")},
		"every": object(map[string]any{
			"unit":    map[string]any{"type": "string", "enum": []string{"day", "weekday", "week", "minutes", "once"}},
			"clock":   map[string]any{"type": "string", "description": lang.Say("day·weekday·week의 시각. 09:00 모양이고 이 PC의 시각이다.")},
			"days":    map[string]any{"type": "array", "items": map[string]string{"type": "integer"}, "description": lang.Say("week의 요일. 일요일이 0이다.")},
			"minutes": map[string]any{"type": "integer", "enum": []int{15, 30, 60, 120, 180, 360, 720}, "description": lang.Say("minutes의 간격")},
			"at":      map[string]any{"type": "string", "description": lang.Say("once의 때. 2026-12-25T09:00:00+09:00 모양이다.")},
		}, "unit"),
		"repo": map[string]any{"type": "string", "description": lang.Say("프로젝트 폴더. 생략하면 이 대화의 프로젝트다. 프로젝트 없이 시작한 대화에서는 생략할 수 없다.")},
		"say":  str,
		"task": map[string]any{"type": "object", "description": lang.Say("task_add의 tasks 하나와 같은 모양. repo와 human_words는 넣지 않는다.")},
	}, []string{"name", "every"}, l.addSchedule)
}

func (l *live) addSchedule(ctx context.Context, _ json.RawMessage) (string, error) {
	s := l.approvedPlan
	l.approvedPlan = nil
	if s == nil {
		return "", lang.Errorf("승인된 예약이 없음")
	}
	if _, err := l.SaveSchedule(ctx, *s); err != nil {
		return "", err
	}
	return lang.Say("예약을 만듦. 사람은 현황의 예약에서 고치거나 멈출 수 있다."), nil
}

// permitSchedule has the person look at the whole schedule, whatever the conversation is let do: nobody is there when it runs.
func (l *live) permitSchedule(ctx context.Context, p Pending, args json.RawMessage) (string, error) {
	l.approvedPlan = nil
	s, err := l.previewSchedule(ctx, &p, args)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	if out, err := l.permitCall(ctx, p); out != "" || err != nil {
		return out, err
	}
	if len(p.Tasks) > 0 {
		if err := l.confirmTask(ctx, p.Tasks[0]); err != nil {
			return "error: " + err.Error(), nil
		}
		spec, err := json.Marshal(p.Tasks[0].Spec.StoredSpec())
		if err != nil {
			return "", err
		}
		s.Body = string(spec)
	}
	l.approvedPlan = &s
	return "", nil
}

func (l *live) previewSchedule(ctx context.Context, p *Pending, raw json.RawMessage) (s store.Schedule, err error) {
	var a scheduleArgs
	if err := decodeOnly(raw, &a); err != nil {
		return s, err
	}
	if a.Name = store.Line(a.Name, 80); a.Name == "" {
		return s, lang.Errorf("name에 사람이 볼 이름을 적어야 함")
	}
	if (strings.TrimSpace(a.Say) == "") == (len(a.Task) == 0) {
		return s, lang.Errorf("say와 task 가운데 하나만 줌")
	}
	if a.Repo == "" && config.IsPlayground(l.Profile, l.c.Project) {
		return s, lang.Errorf("프로젝트 없이 시작한 대화라 repo에 프로젝트 폴더를 적어야 함")
	}
	repo := cmp.Or(a.Repo, l.c.Project)
	if !filepath.IsAbs(repo) {
		repo = filepath.Join(l.c.Project, repo)
	}
	l.mu.Lock()
	model := l.model
	l.mu.Unlock()
	s = store.Schedule{Kind: "ask", Name: a.Name, Project: repo, Body: a.Say, Model: model, Every: a.Every}
	if len(a.Task) > 0 {
		var task taskArgs
		if err := decodeOnly(a.Task, &task); err != nil {
			return s, err
		}
		if task.Repo != "" || len(task.Words) > 0 {
			return s, lang.Errorf("task에 repo와 human_words를 넣지 않음. 프로젝트는 repo에 적는다")
		}
		task.Repo = repo
		p.Tasks = l.previewTasks(ctx, []taskArgs{task})
		if err := p.Tasks[0].refused; err != nil {
			return s, err
		}
		s.Kind, s.Project, s.Model = "task", p.Tasks[0].Spec.Repo, config.ChatTarget{}
	}
	next, err := l.checkSchedule(ctx, &s)
	p.Schedule = &Schedule{Schedule: s, Next: next}
	return s, err
}
