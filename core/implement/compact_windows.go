package implement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type conversation struct {
	idle int
	Session
	initial codex.Request
	facts   sessionFacts
	images  []codex.Item
}

type sessionFacts struct {
	Files    []string      `json:"changed_files"`
	Commands []commandFact `json:"shell_commands"`
}

type commandFact struct {
	Command string `json:"command"`
	ID      uint64 `json:"background_id,omitzero"`
	Exit    *int   `json:"exit_code,omitempty"`
	Stopped string `json:"stopped,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (c *commandFact) finish(res sandbox.Result, err error) {
	c.Exit = new(res.Exit)
	c.Stopped = res.Stopped
	if err != nil {
		c.Error = err.Error()
	}
}

func (s *conversation) shell(ctx context.Context, a arguments) (string, *Report) {
	c := sandbox.Command{Line: a.text["command"], Dir: a.text["dir"], Env: a.env, Timeout: a.timeout, Stall: s.Stall}
	fact := commandFact{Command: c.Line}
	if a.background {
		id, err := s.Executor.Background(c)
		if err != nil {
			return "error: " + err.Error(), nil
		}
		fact.ID = id
		s.facts.Commands = append(s.facts.Commands, fact)
		return fmt.Sprintf("id=%d", id), nil
	}
	res, err := s.Executor.Run(ctx, c)
	fact.finish(res, err)
	s.facts.Commands = append(s.facts.Commands, fact)
	return shellResult(res, true, err), nil
}

func (s *conversation) shellOutput(id uint64) string {
	res, done, err := s.Executor.Output(id)
	if done {
		for i := range s.facts.Commands {
			if s.facts.Commands[i].ID == id {
				s.facts.Commands[i].finish(res, err)
				break
			}
		}
	}
	return shellResult(res, done, err)
}

func (s *conversation) factsMessage() (codex.Item, error) {
	for i := range s.facts.Commands {
		cmd := &s.facts.Commands[i]
		if cmd.ID == 0 || cmd.Exit != nil {
			continue
		}
		res, done, err := s.Executor.Status(cmd.ID)
		if done {
			cmd.finish(res, err)
		} else if err != nil {
			return codex.Item{}, err
		}
	}
	data, err := json.Marshal(s.facts)
	return message("# 하네스 사실 (종료 코드가 없는 백그라운드 명령은 실행 중)\n" + string(data)), err
}

type Compaction struct {
	InputTokens  int `json:"input_tokens"`
	SummaryBytes int `json:"summary_bytes"`
}

func (s *conversation) shouldCompact(ctx context.Context, resp codex.Response) (bool, error) {
	window, err := s.Provider.Window(ctx, resp.Provider, resp.Model)
	if err != nil {
		return false, err
	}
	threshold := window/100*s.Compact + window%100*s.Compact/100
	return resp.Usage.Input > threshold, nil
}

func (s *conversation) compact(ctx context.Context, req *codex.Request, input int, usage *codex.Usage, first *bool) (Reason, error) {
	summaryReq := *req
	summaryReq.Tools = nil
	summaryReq.Items = append(slices.Clip(req.Items), message("지금까지의 대화를 이어 갈 모델을 위해 목표, 결정과 근거, 실패한 접근, 남은 일과 다음 행동을 간결하게 요약하세요. 도구를 호출하지 말고 요약만 답하세요."))
	summary, reason, err := s.complete(ctx, summaryReq, usage, first)
	if reason != "" {
		return reason, err
	}
	var parts []string
	for _, item := range summary.Items {
		if item.Kind == "message" && item.Role == "assistant" {
			parts = append(parts, item.Text)
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" || summary.Status != "completed" {
		return Failed, errors.New("compaction returned no complete summary")
	}
	facts, err := s.factsMessage()
	if err != nil {
		return Failed, err
	}
	req.Items = append(slices.Clip(s.initial.Items), facts, message("# 대화 요약\n"+text))
	s.record(Event{Compaction: &Compaction{InputTokens: input, SummaryBytes: len(text)}})
	return "", nil
}
