package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// One mixed-status goal and one waiting goal, so the board shows every status the questions ask about. The reserved id prefix keeps the store from appending a whole-Goal review task.
const uicheckBoardSpec = `{"id":"theora-uicheck-board","title":"실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture","spec":"uicheck fixture board","tasks":[
{"id":"board-states","title":"보드에 실행 중 행과 상태 점 라벨을 함께 보여 주는 첫 번째 Task 제목","spec":"board rows","touches":["cmd/theora/"]},
{"id":"merged-row","title":"병합을 마친 행이 완료 상태로 보이는지 확인하는 두 번째 Task 제목","spec":"merged row","touches":["cmd/theora/"]},
{"id":"failed-row","title":"gate 실패로 막힌 행이 실패 사유와 함께 보이는 세 번째 Task 제목","spec":"failed row","touches":["cmd/theora/"]},
{"id":"waiting-row","title":"선행이 끝나기를 기다리는 행이 대기 상태로 보이는 네 번째 Task 제목","spec":"waiting row","touches":["cmd/theora/"],"deps":["board-states"]}]}`

const uicheckWaitSpec = `{"id":"theora-uicheck-wait","title":"선행을 기다리는 Task만 있는 대기 Goal 화면 판정 fixture","spec":"uicheck fixture waiting goal","tasks":[
{"id":"wait-first","title":"대기 Goal에서 시작을 기다리는 첫 번째 Task 제목","spec":"waiting task","touches":["cmd/theora/"]},
{"id":"wait-next","title":"첫 번째 Task가 끝나기를 기다리는 두 번째 Task 제목","spec":"waiting task","touches":["cmd/theora/"],"deps":["wait-first"]}]}`

const uicheckGoal = "theora-uicheck-board"

type uicheckFixture struct {
	taskPath, designPath string
}

// A fixed fixture, so every machine captures the same screens.
func uicheckProject(dir string) (*store.Store, uicheckFixture, error) {
	data, err := json.Marshal(struct {
		Project config.Project `json:"project"`
	}{Project: config.Default(dir, config.DefaultRoles(dir)).Project})
	if err != nil {
		return nil, uicheckFixture{}, err
	}
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, uicheckFixture{}, err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return nil, uicheckFixture{}, err
	}
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return nil, uicheckFixture{}, err
	}
	fixture, err := uicheckSeed(context.Background(), s, dir)
	if err != nil {
		return nil, uicheckFixture{}, errors.Join(err, s.Close())
	}
	return s, fixture, nil
}

func uicheckSeed(ctx context.Context, s *store.Store, project string) (uicheckFixture, error) {
	now := time.Now()
	for _, spec := range []string{uicheckBoardSpec, uicheckWaitSpec} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(spec))
		if err != nil {
			return uicheckFixture{}, err
		}
		if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
			return uicheckFixture{}, err
		}
	}
	for _, step := range []struct {
		ref   graph.TaskRef
		event graph.Event
		at    time.Duration
	}{
		{graph.TaskRef{GoalID: uicheckGoal, ID: "board-states"}, graph.Event{Kind: graph.AttemptStarted}, -55 * time.Minute},
		{graph.TaskRef{GoalID: uicheckGoal, ID: "merged-row"}, graph.Event{Kind: graph.AttemptStarted}, -2 * time.Hour},
		{graph.TaskRef{GoalID: uicheckGoal, ID: "merged-row"}, graph.Event{Kind: graph.AttemptMerged, Commit: strings.Repeat("c", 40)}, -90 * time.Minute},
		{graph.TaskRef{GoalID: uicheckGoal, ID: "failed-row"}, graph.Event{Kind: graph.AttemptStarted}, -80 * time.Minute},
	} {
		if err := uicheckTransition(ctx, s, step.ref, step.event, now.Add(step.at)); err != nil {
			return uicheckFixture{}, err
		}
	}
	failed, err := s.StartRun(ctx, store.Run{GoalID: uicheckGoal, TaskID: "failed-row", Attempt: 1, Round: 1, Stage: "gate", StartedAt: now.Add(-75 * time.Minute)})
	if err != nil {
		return uicheckFixture{}, err
	}
	if err := s.FinishRun(ctx, failed, "failed", graph.GateFailed, `{"attempt_end":{"loop":"gate","evidence":[{"kind":"command","argv":["go","build"],"key":"fixture"}]}}`, now.Add(-70*time.Minute)); err != nil {
		return uicheckFixture{}, err
	}
	run, err := uicheckRuns(ctx, s, graph.TaskRef{GoalID: uicheckGoal, ID: "board-states"}, now)
	if err != nil {
		return uicheckFixture{}, err
	}
	chat, err := uicheckChat(ctx, s, project, now)
	if err != nil {
		return uicheckFixture{}, err
	}
	if err := uicheckChoiceChats(ctx, s, project, now); err != nil {
		return uicheckFixture{}, err
	}
	return uicheckFixture{
		taskPath:   "/task/" + uicheckGoal + "/board-states?run=" + strconv.FormatInt(run, 10),
		designPath: "/design/" + strconv.FormatInt(chat, 10),
	}, nil
}

func uicheckTransition(ctx context.Context, s *store.Store, ref graph.TaskRef, event graph.Event, at time.Time) error {
	task, err := s.Task(ctx, ref)
	if err != nil {
		return err
	}
	tr, err := graph.Next(task, event)
	if err != nil {
		return err
	}
	return s.ApplyTransition(ctx, ref, tr, at)
}

// Keeps the implement run so the detail screen can select it.
func uicheckRuns(ctx context.Context, s *store.Store, ref graph.TaskRef, now time.Time) (int64, error) {
	long := strings.Repeat("cmd/theora/console.css:264 .task-table td { overflow: hidden; white-space: nowrap } ", 12)
	implement, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: now.Add(-55 * time.Minute)})
	if err != nil {
		return 0, err
	}
	for _, event := range []struct{ kind, payload string }{
		{"tool_call", `{"call_id":"call-1","name":"read_file","arguments":{"path":"cmd/theora/console.css"}}`},
		{"tool_result", `{"call_id":"call-1","output":"` + long + `"}`},
		{"model_response", `{"Provider":"codex","Model":"gpt-6.1-sol","Account":"main","Items":[{"Kind":"message","Text":"보드 행의 상태 점과 라벨을 확인했다."}],"Usage":{"Known":{"Input":true,"CachedInput":true,"Output":true},"Input":18400,"CachedInput":12000,"Output":2100}}`},
	} {
		if err := s.AppendEvent(ctx, implement, event.kind, event.payload, now.Add(-50*time.Minute)); err != nil {
			return 0, err
		}
	}
	if err := s.FinishRun(ctx, implement, "succeeded", "", `{"summary":"implementation done"}`, now.Add(-45*time.Minute)); err != nil {
		return 0, err
	}
	review, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "review", StartedAt: now.Add(-44 * time.Minute)})
	if err != nil {
		return 0, err
	}
	for _, event := range []struct{ kind, payload string }{
		{"tool_call", `{"call_id":"call-2","name":"search","arguments":{"pattern":"status-tag","path":"cmd/theora/console"}}`},
		{"tool_result", `{"call_id":"call-2","output":"cmd/theora/console/console.css:327 .status-tag{display:inline-flex;align-items:center;gap:4px}"}`},
		{"model_response", `{"Provider":"codex","Model":"gpt-6.1-sol","Account":"main","Items":[{"Kind":"message","Text":"행 높이와 상태 라벨이 고르다."}],"Usage":{"Known":{"Input":true,"CachedInput":true,"Output":true},"Input":9200,"CachedInput":7000,"Output":640}}`},
	} {
		if err := s.AppendEvent(ctx, review, event.kind, event.payload, now.Add(-40*time.Minute)); err != nil {
			return 0, err
		}
	}
	err = s.FinishRun(ctx, review, "succeeded", "", `{"verdict":"pass"}`, now.Add(-35*time.Minute))
	return implement, err
}

func uicheckChat(ctx context.Context, s *store.Store, project string, now time.Time) (int64, error) {
	chat, err := s.AddDesignChat(ctx, "sandbox", []string{project}, now.Add(-3*time.Hour))
	if err != nil {
		return 0, err
	}
	if _, _, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "보드 화면에서 상태 점만 있는 행과 두 줄로 꺾인 헤더를 확인해 달라."}, now.Add(-2*time.Hour)); err != nil {
		return 0, err
	}
	_, _, err = s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "설정 화면의 이모지 아이콘 자리도 같은 기준으로 봐 달라.", Mode: "queue", RequestID: "uicheck-chat-2"}, now.Add(-90*time.Minute))
	return chat, err
}

const (
	uicheckChoiceModel          = `{"provider":"codex","model":"gpt-6.1-sol","context_tokens":200000}`
	uicheckChoiceAnswerDecision = `{"questions":[{"title":"어떻게 진행할까요?","description":"첫 질문 설명","recommended":"a","options":[{"id":"b","label":"둘째","description":"둘째 설명"},{"id":"a","label":"첫째","description":"첫째 설명"}]},{"title":"두 번째 질문","recommended":"x","options":[{"id":"y","label":"나중"},{"id":"x","label":"지금"}]}]}`
	uicheckChoiceCloseDecision  = `{"questions":[{"title":"닫을 결정","options":[{"id":"a","label":"하나"}]}]}`
)

func uicheckChoiceChats(ctx context.Context, s *store.Store, project string, now time.Time) error {
	for i, item := range []struct {
		prompt, answer, decision string
		at                       time.Duration
	}{
		{"설계 방향을 정해 주세요.", "아래 선택지에서 골라 주세요.", uicheckChoiceAnswerDecision, -80 * time.Minute},
		{"닫을 질문입니다.", "선택해 주세요.", uicheckChoiceCloseDecision, -70 * time.Minute},
	} {
		chat, err := s.AddDesignChat(ctx, "sandbox", []string{project}, now.Add(item.at))
		if err != nil {
			return err
		}
		_, turn, err := s.AddDesignTurn(ctx, chat, store.DesignTurnInput{
			Text:           item.prompt,
			Model:          uicheckChoiceModel,
			RequestID:      "uicheck-choice-" + strconv.Itoa(i+1),
			AcceptsChoices: true,
		}, now.Add(item.at+time.Minute))
		if err != nil {
			return err
		}
		if err := s.AnswerDesignTurn(ctx, turn, 0, item.answer, store.DesignTurnMeta{Decision: json.RawMessage(item.decision)}, now.Add(item.at+2*time.Minute)); err != nil {
			return err
		}
	}
	return nil
}
