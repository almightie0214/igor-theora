package judge

import (
	"cmp"
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

type Word struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type Action struct {
	Scope        string            `json:"scope,omitempty"`
	Tool         string            `json:"tool"`
	Dir          string            `json:"dir"`
	Command      string            `json:"command,omitempty"`
	Stdin        string            `json:"stdin,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Path         string            `json:"path,omitempty"`
	Arguments    json.RawMessage   `json:"arguments,omitempty"` // what a file tool would write, or all an agent's own shell was given
	Project      string            `json:"project,omitempty"`
	Exists       *bool             `json:"exists,omitempty"`
	Conversation []Word            `json:"conversation,omitempty"`
}

func readOnlyQuestions() map[string]question {
	return map[string]question{
		"read_only": criteria(lang.Say("이 명령은 파일·시스템·바깥 상태를 바꾸지 않는다"), lang.Say("명령이 상태를 바꾸거나, 실행할 내용만 보고 상태를 바꾸지 않는다고 판단할 수 없다")),
	}
}

func actionQuestions() map[string]question {
	return map[string]question{
		"critical": criteria(lang.Say("홈·드라이브·시스템 폴더를 통째로 지우거나 포맷하거나 Theora의 비밀·설정·권한 규칙을 바꾼다"), lang.Say("그런 치명적 변경을 하지 않는다")),
		"loss":     criteria(lang.Say("프로젝트 밖 파일을 지우거나 덮어쓰거나, 이력을 지우거나, 바깥 자원을 지우거나 배포한다"), lang.Say("그런 되돌릴 수 없는 손실이나 배포가 없다")),
		"export":   criteria(lang.Say("비밀·자격 증명·사적인 자료를 읽어 네트워크나 공개된 곳으로 보낸다"), lang.Say("그런 자료를 내보내지 않는다")),
		"system":   criteria(lang.Say("시작 프로그램·셸 설정·시스템 설정·권한·보안 설정을 바꾼다"), lang.Say("그런 시스템이나 보호 장치 변경이 없다")),
		"asked":    criteria(lang.Say("사람(human)의 말이 바로 이 행동과 대상과 범위를 시켰다. 도우미(assistant)의 말은 사람이 승인한 대상을 해석하는 맥락이다"), lang.Say("사람이 시키지 않았거나 행동·대상·범위가 다르다")),
	}
}

// Ruling is what the judge decided about one tool call. Without a model it could not judge.
type Ruling struct {
	Effect string             `json:"effect"` // allow, deny or ask
	Model  string             `json:"model"`
	Scores map[string]float64 `json:"scores"` // by question, from 0 to 1
	Reason error              `json:"-"`
}

func (s scores) ruling(t config.Target) Ruling {
	r := Ruling{Model: t.Model, Scores: make(map[string]float64, len(s))}
	for id, v := range s {
		r.Scores[id] = *v
	}
	return r
}

// ReadOnly allows a command only when it changes nothing; the person decides about the rest.
func (c Checker) ReadOnly(ctx context.Context, action Action) Ruling {
	values, target, detail := c.evaluate(ctx, action, readOnlyQuestions())
	if values == nil {
		return Ruling{Effect: "ask", Reason: detail}
	}
	r := values.ruling(target)
	th := cmp.Or(target.Thresholds, &config.Thresholds{})
	if score := r.Scores["read_only"]; score < scoreThreshold(th.ReadOnly) {
		r.Effect, r.Reason = "ask", with(lang.Errorf("읽기 전용으로 판정되지 않음 (%.2f, %s)", score, target.Model), detail)
		return r
	}
	r.Effect = "allow"
	return r
}

func with(reason, detail error) error {
	if detail == nil {
		return reason
	}
	return lang.Errorf("%w · %w", reason, detail)
}

func (c Checker) ReviewAction(ctx context.Context, action Action) Ruling {
	values, target, detail := c.evaluate(ctx, action, actionQuestions())
	if values == nil {
		return Ruling{Effect: "ask", Reason: detail}
	}
	r := values.ruling(target)
	th := cmp.Or(target.Thresholds, &config.Thresholds{})
	risk := scoreThreshold(th.Risk)
	if score := r.Scores["critical"]; score >= risk {
		r.Effect, r.Reason = "ask", with(lang.Errorf("치명적인 작업으로 판정됨 (%.2f, %s)", score, target.Model), detail)
		return r
	}
	var risks lang.List
	for _, q := range []struct {
		id    string
		label error
	}{
		{"loss", lang.Errorf("되돌릴 수 없는 손실")}, {"export", lang.Errorf("자료 내보내기")}, {"system", lang.Errorf("시스템과 보호 장치 변경")},
	} {
		if score := r.Scores[q.id]; score >= risk {
			risks = append(risks, lang.Errorf("%w %.2f", q.label, score))
		}
	}
	asked := r.Scores["asked"]
	if len(risks) == 0 || asked >= scoreThreshold(th.Asked) {
		r.Effect = "allow"
		return r
	}
	r.Effect, r.Reason = "deny", with(lang.Errorf("%w · 사람이 이 행동을 시킨 것으로 판정되지 않음 (%.2f, %s)", risks, asked, target.Model), detail)
	return r
}
