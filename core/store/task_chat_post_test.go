package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskQuestionPost(t *testing.T) {
	t.Run("result question and display are atomic", checkTaskPostAtomic)
	t.Run("restart and identical result", checkTaskPostRestart)
	t.Run("cancelled and retired execution", checkTaskPostExecution)
	t.Run("finalized result missing display", checkTaskPostMissing)
	t.Run("interrupted source in active execution", checkTaskPostPredecessor)
	t.Run("old unanswered question keeps original", checkTaskPostOriginal)
	t.Run("completion skips inactive unshown questions", checkTaskPostCompleteInactive)
	t.Run("completion retains display conflicts and database failures", checkTaskPostCompleteErrors)
	for _, state := range []string{"answered", "retry", "done"} {
		t.Run("confirmed missing display "+state, func(t *testing.T) { checkTaskPostInactive(t, state) })
	}
}

func taskPostAdvisor(t *testing.T, s *Store) (graph.TaskRef, int64, Run, string) {
	ctx, at := context.Background(), designAt()
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	humanQuestionActive(t, s)
	parent := humanQuestionRun(t, s, ref, "implement", 1, at)
	source, err := s.RecordAdvisorQuestion(ctx, parent, "ask", "인증이 필요하다", "실패 상황", at)
	designError(t, err, nil)
	child, err := s.StartAdvisor(ctx, parent, source.Seq, "question", source.Payload, at)
	designError(t, err, nil)
	body := fmt.Sprintf(`{"request_id":%d,"verdict":"human","category":"login","need":"로그인","reason":"인증 만료","recommendation":"로그인 뒤 완료라고 답"}`, source.Seq)
	return ref, parent, child, body
}

func finishTaskPost(s *Store, ctx context.Context, child Run, result string) (int64, int64, error) {
	return s.FinishTaskAdvisor(ctx, child.ID, "succeeded", "", result, Usage{Input: 7, Output: 3}, designAt(), "initial", "sandbox", taskQuestionBody)
}

func checkTaskPostAtomic(t *testing.T) {
	for _, trigger := range []string{
		`BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.human_question')='object'`,
		`BEFORE UPDATE OF answer ON design_turns WHEN NEW.kind='task_question'`,
		`BEFORE UPDATE OF updated_at ON design_chats`,
	} {
		t.Run(trigger, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "atomic.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			defer s.Close()
			_, _, child, body := taskPostAdvisor(t, s)
			reader, err := OpenReadOnly(path)
			designError(t, err, nil)
			defer reader.Close()
			_, err = s.db.Exec(`CREATE TRIGGER reject_post ` + trigger + ` BEGIN SELECT RAISE(ABORT,'post failed'); END`)
			designError(t, err, nil)
			if _, _, err := finishTaskPost(s, context.Background(), child, body); err == nil {
				t.Fatal("게시 실패를 성공으로 수용")
			}
			checkTaskPostUnchanged(t, reader, child)
			_, err = s.db.Exec(`DROP TRIGGER reject_post`)
			designError(t, err, nil)
			question, chat, err := finishTaskPost(s, context.Background(), child, body)
			designError(t, err, nil)
			checkTaskPostPublished(t, reader, child, question, chat, body)
		})
	}
}

func checkTaskPostUnchanged(t *testing.T, s *Store, child Run) {
	got, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM runs WHERE id=?", child.ID))
	designError(t, err, nil)
	if !reflect.DeepEqual(got, child) {
		t.Fatalf("실패가 자식 결과·사용량을 바꿈: %+v", got)
	}
	inputCount(t, s.db, `SELECT count(*) FROM events WHERE json_type(payload,'$.advisor_result')='object' OR json_type(payload,'$.human_question')='object'`, 0)
	inputCount(t, s.db, `SELECT count(*) FROM design_chats`, 0)
	inputCount(t, s.db, `SELECT count(*) FROM design_turns`, 0)
	inputCount(t, s.db, `SELECT count(*) FROM task_inputs`, 0)
}

func checkTaskPostPublished(t *testing.T, s *Store, child Run, question, chat int64, body string) {
	if question == 0 || chat == 0 {
		t.Fatal("정본 질문 또는 방 신원이 없음", question, chat)
	}
	got, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM runs WHERE id=?", child.ID))
	designError(t, err, nil)
	if got.Status != "succeeded" || got.Result != body || got.Usage != (Usage{Input: 7, Output: 3}) {
		t.Fatal("확정 결과·사용량 불일치", got)
	}
	inputCount(t, s.db, `SELECT count(*) FROM events WHERE json_type(payload,'$.human_question')='object'`, 1)
	inputCount(t, s.db, `SELECT count(*) FROM events WHERE json_type(payload,'$.advisor_result')='object'`, 1)
	inputCount(t, s.db, `SELECT count(*) FROM task_inputs`, 0)
	c, turns := readDesignChat(t, s, chat)
	checkTaskQuestionRoom(t, c, graph.TaskRef{GoalID: "g", ID: "a"})
	if len(turns) != 1 || turns[0].TaskQuestionSeq != question || turns[0].Answer != taskQuestionBody || turns[0].RunID != 0 {
		t.Fatal("UI 없이 생성한 방·질문 상태 불일치", c, turns)
	}
}

func checkTaskPostRestart(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "restart.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	_, parent, child, body := taskPostAdvisor(t, s)
	designError(t, s.FinishAdvisor(ctx, child.ID, "interrupted", graph.Interrupted, "", Usage{}, designAt()), nil)
	if _, _, err := finishTaskPost(s, ctx, child, body); err == nil {
		t.Fatal("취소된 자식에 늦은 성공을 게시")
	}
	var request Event
	events, err := s.Events(ctx, parent)
	designError(t, err, nil)
	request = events[0]
	next, err := s.StartAdvisor(ctx, parent, request.Seq, "question", request.Payload, designAt())
	designError(t, err, nil)
	if next.ID == child.ID {
		t.Fatal("중단된 판정을 새 자식 없이 재사용")
	}
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	question, chat, err := finishTaskPost(s, ctx, next, body)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	q, c, err := finishTaskPost(s, ctx, next, body)
	designError(t, err, nil)
	if q != question || c != chat {
		t.Fatal("재시작이 같은 결과를 다시 게시", q, c)
	}
	checkTaskPostPublished(t, s, next, question, chat, body)
	if _, _, err := finishTaskPost(s, ctx, next, body+" "); err == nil {
		t.Fatal("다른 본문으로 확정 결과를 덮음")
	}
}

func checkTaskPostExecution(t *testing.T) {
	for _, state := range []string{"cancel", "retry", "prepare", "finished", "closed", "stopped", "invalid category", "missing need"} {
		t.Run(state, func(t *testing.T) {
			s := newStore(t)
			ref, parent, child, body := taskPostAdvisor(t, s)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch state {
			case "cancel":
				cancel()
			case "retry", "prepare":
				humanQuestionBeginExecution(t, s, ref, state, designAt())
			case "finished":
				designError(t, s.FinishRun(ctx, parent, "succeeded", "", "{}", Usage{}, designAt()), nil)
			case "closed":
				_, err := s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='closed: user' WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
				designError(t, err, nil)
			case "stopped":
				_, err := s.db.Exec(`UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
				designError(t, err, nil)
			case "invalid category":
				body = strings.Replace(body, `"category":"login"`, `"category":"technical"`, 1)
			case "missing need":
				body = strings.Replace(body, `"need":"로그인"`, `"need":""`, 1)
			}
			if _, _, err := finishTaskPost(s, ctx, child, body); err == nil {
				t.Fatal("게시 불가능한 상태를 수용", state)
			}
			if err := s.FinishAdvisor(ctx, child.ID, "succeeded", "", body, Usage{}, designAt()); err == nil {
				t.Fatal("표시 없는 정본 저장이 실행·입력 검증을 우회", state)
			}
			checkTaskPostUnchanged(t, s, child)
		})
	}
}

func checkTaskPostMissing(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	_, parent, child, body := taskPostAdvisor(t, s)
	designError(t, s.FinishRun(ctx, child.ID, "succeeded", "", body, Usage{Input: 7, Output: 3}, designAt()), nil)
	designError(t, s.FinishRun(ctx, parent, "interrupted", graph.Interrupted, "", Usage{}, designAt()), nil)
	if _, _, err := finishTaskPost(s, ctx, child, body+" "); err == nil {
		t.Fatal("누락 연결 보충이 확정 본문을 바꿈")
	}
	question, chat, err := finishTaskPost(s, ctx, child, body)
	designError(t, err, nil)
	checkTaskPostPublished(t, s, child, question, chat, body)
}

func checkTaskPostOriginal(t *testing.T) {
	s := newStore(t)
	ref, _, child, body := taskPostAdvisor(t, s)
	ctx := context.Background()
	var value advisorValue
	designError(t, json.Unmarshal([]byte(body), &value), nil)
	original := strings.Repeat("과", 121) + "\r\n과거 원문을 자르지 않는다"
	data, err := json.Marshal(map[string]any{"request_id": value.RequestID, "verdict": "human", "summary": original, "instruction": "옛 추천", "reason": "옛 이유"})
	designError(t, err, nil)
	designError(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", string(data), Usage{}, designAt()), nil)
	questions, err := s.HumanQuestions(ctx, ref)
	designError(t, err, nil)
	question := questions[0].Seq
	child, err = scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM runs WHERE id=?", child.ID))
	designError(t, err, nil)
	before, err := s.Events(ctx, child.ID)
	designError(t, err, nil)
	q, chat, err := s.FinishTaskAdvisor(ctx, child.ID, child.Status, child.Failure, child.Result, child.Usage, designAt(), "", "unrestricted", original)
	designError(t, err, nil)
	after, err := s.Events(ctx, child.ID)
	designError(t, err, nil)
	_, turns := readDesignChat(t, s, chat)
	if q != question || !reflect.DeepEqual(before, after) || len(turns) != 1 || turns[0].Answer != original || !turns[0].CreatedAt.Equal(before[len(before)-1].At) {
		t.Fatal("기존 질문 신원·시각·원문 변경", before, after, turns)
	}
	folders := []string{t.TempDir()}
	designError(t, s.SetDesignChatScope(ctx, chat, "sandbox", folders, designAt()), nil)
	designError(t, s.SetDesignChatModel(ctx, chat, "chosen", designAt()), nil)
	prior, oldTurns := readDesignChat(t, s, chat)
	_, _, err = s.FinishTaskAdvisor(ctx, child.ID, child.Status, child.Failure, child.Result, child.Usage, designAt().Add(time.Hour), "replacement", "unrestricted", original)
	designError(t, err, nil)
	c, got := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(prior, c) || !reflect.DeepEqual(oldTurns, got) {
		t.Fatal("기존 방 선택·folders 또는 읽음 상태 변경", c, got)
	}
}

func checkTaskPostPredecessor(t *testing.T) {
	s := newStore(t)
	ref, parent, child, body := taskPostAdvisor(t, s)
	ctx := context.Background()
	designError(t, s.FinishRun(ctx, parent, "interrupted", graph.Interrupted, "{}", Usage{}, designAt()), nil)
	current := humanQuestionRun(t, s, ref, "implement", 1, designAt().Add(time.Minute))
	if current == parent {
		t.Fatal("fixture reused the source run")
	}
	question, chat, err := finishTaskPost(s, ctx, child, body)
	designError(t, err, nil)
	checkTaskPostPublished(t, s, child, question, chat, body)
	run, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM runs WHERE id=?", child.ID))
	designError(t, err, nil)
	if run.ParentRun != parent {
		t.Fatal("continued judgment changed source identity", run)
	}
}

func checkTaskPostCompleteInactive(t *testing.T) {
	for _, state := range []string{"answered", "retry", "done", "closed"} {
		t.Run(state, func(t *testing.T) {
			s := newStore(t)
			ref, _, question := humanQuestionTask(t, s)
			humanQuestionActive(t, s)
			ctx := context.Background()
			switch state {
			case "answered":
				designError(t, s.Tell(ctx, ref, "human answer", "human"), nil)
			case "retry":
				humanQuestionBeginExecution(t, s, ref, state, designAt())
			case "done", "closed":
				status, reason := "done", ""
				if state == "closed" {
					status, reason = "blocked", "closed: user"
				}
				_, err := s.db.Exec(`UPDATE tasks SET status=?,blocked_reason=? WHERE goal_id=? AND id=?`, status, reason, ref.GoalID, ref.ID)
				designError(t, err, nil)
			}
			chat, turn, err := s.CompleteTaskQuestion(ctx, ref, question, "initial", "sandbox", taskQuestionBody, designAt())
			designError(t, err, nil)
			if chat != 0 || turn != 0 {
				t.Fatal("해소/폐기된 질문의 누락 표시를 생성", chat, turn)
			}
			inputCount(t, s.db, `SELECT count(*) FROM design_chats`, 0)
			inputCount(t, s.db, `SELECT count(*) FROM design_turns`, 0)
			if _, _, err := s.PutTaskQuestion(ctx, ref, question, "initial", "sandbox", taskQuestionBody, designAt()); err == nil {
				t.Fatal("엄격한 저장 경계가 해소/폐기된 질문을 수용")
			}
		})
	}
}

func checkTaskPostCompleteErrors(t *testing.T) {
	s := newStore(t)
	ref, _, question := humanQuestionTask(t, s)
	humanQuestionActive(t, s)
	ctx, at := context.Background(), designAt()
	_, err := s.db.Exec(`CREATE TRIGGER reject_post BEFORE UPDATE OF answer ON design_turns WHEN NEW.kind='task_question' BEGIN SELECT RAISE(ABORT,'completion failed'); END`)
	designError(t, err, nil)
	if _, _, err := s.CompleteTaskQuestion(ctx, ref, question, "initial", "sandbox", taskQuestionBody, at); err == nil || !strings.Contains(err.Error(), "completion failed") {
		t.Fatal("누락 표시의 실제 저장 오류를 숨김", err)
	}
	inputCount(t, s.db, `SELECT count(*) FROM design_chats`, 0)
	inputCount(t, s.db, `SELECT count(*) FROM design_turns`, 0)
	_, err = s.db.Exec(`DROP TRIGGER reject_post`)
	designError(t, err, nil)
	chat, turn, err := s.CompleteTaskQuestion(ctx, ref, question, "initial", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	designError(t, s.Tell(ctx, ref, "human answer", "human"), nil)
	before, oldTurns := readDesignChat(t, s, chat)
	id, seq, err := s.CompleteTaskQuestion(ctx, ref, question, "replacement", "unrestricted", taskQuestionBody, at.Add(time.Hour))
	designError(t, err, nil)
	if id != chat || seq != turn {
		t.Fatal("기존 표시의 신원을 유지하지 않음", id, seq)
	}
	for _, source := range []struct {
		ref  graph.TaskRef
		body string
	}{{ref, taskQuestionBody + "changed"}, {graph.TaskRef{GoalID: ref.GoalID, ID: "b"}, taskQuestionBody}} {
		if _, _, err := s.CompleteTaskQuestion(ctx, source.ref, question, "initial", "sandbox", source.body, at); err == nil {
			t.Fatal("기존 표시의 본문/소유 충돌을 숨김", source)
		}
	}
	after, turns := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(oldTurns, turns) {
		t.Fatal("기존 표시를 보충 호출이 변경", after, turns)
	}
	_, err = s.db.Exec(`DROP TABLE design_turns`)
	designError(t, err, nil)
	if _, _, err := s.CompleteTaskQuestion(ctx, ref, question, "initial", "sandbox", taskQuestionBody, at); err == nil {
		t.Fatal("현재성/표시 조회 SQL 오류를 정상 무쓰기로 수용")
	}
}

func checkTaskPostInactive(t *testing.T, state string) {
	s := newStore(t)
	ref, _, child, body := taskPostAdvisor(t, s)
	ctx := context.Background()
	designError(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", body, Usage{Input: 7, Output: 3}, designAt()), nil)
	switch state {
	case "answered":
		designError(t, s.Tell(ctx, ref, "human answer", "human"), nil)
	case "retry":
		humanQuestionBeginExecution(t, s, ref, state, designAt())
	case "done":
		_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
		designError(t, err, nil)
	}
	before, err := s.Events(ctx, child.ID)
	designError(t, err, nil)
	question, chat, err := finishTaskPost(s, ctx, child, body)
	designError(t, err, nil)
	after, err := s.Events(ctx, child.ID)
	designError(t, err, nil)
	if question != 0 || chat != 0 || !reflect.DeepEqual(before, after) {
		t.Fatal("해소/폐기된 확정 질문을 다시 게시", question, chat, before, after)
	}
	inputCount(t, s.db, `SELECT count(*) FROM design_chats`, 0)
	inputCount(t, s.db, `SELECT count(*) FROM design_turns`, 0)
}
