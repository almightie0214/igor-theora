package engine

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func answeredInputStage(t *testing.T) (*fixture, *attemptState) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.clock.advance(20 * time.Minute)
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
		t.Fatal("human wait did not return its slot", task)
	}
	if err := f.db.Tell(f.ctx, ref(f.task("t1")), "큐 답 원문", "human"); err != nil {
		t.Fatal(err)
	}
	runs := runsAt(f.runs("t1"), "implement")
	run := runs[len(runs)-1]
	return f, &attemptState{task: f.task("t1"), runID: run.ID, round: run.Round, worktree: run.Worktree}
}

func checkAnsweredInputRequest(t *testing.T, f *fixture, req codex.Request) {
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(f.task("t1")))
	if err != nil {
		t.Error(err)
		return
	}
	var id int64
	for _, input := range inputs {
		if input.Kind == "human_answer" && strings.HasSuffix(input.Body, "\nHuman answer:\n큐 답 원문") {
			id = input.ID
			break
		}
	}
	if id == 0 {
		t.Error("저장 답 입력 신원 없음")
		return
	}
	prefix := fmt.Sprintf("# Task input %d (human_answer)\n\n", id)
	count := 0
	for _, item := range req.Items {
		if item.Kind != "message" || item.Role != "user" {
			continue
		}
		if strings.HasPrefix(item.Text, prefix) {
			count++
			if answer := answeredInputBody(t, strings.TrimPrefix(item.Text, prefix)); answer != "큐 답 원문" {
				t.Errorf("Task 답: %q", answer)
			}
		} else if strings.Contains(item.Text, "큐 답 원문") {
			t.Errorf("큐 밖 user packet/feedback의 저장 답 재주입: %s", item.Text)
		}
	}
	if count != 1 {
		t.Errorf("입력 %d user message 개수=%d", id, count)
	}
}

func answeredInputBody(t *testing.T, body string) string {
	source, answer, ok := strings.Cut(body, "\nHuman answer:\n")
	if !ok || !strings.HasPrefix(source, "Human question ") || !strings.Contains(source, "사람 판단") || !strings.Contains(source, "Answer source event ") {
		t.Errorf("저장 질문/답 출처 누락: %s", body)
	}
	return answer
}

func storedBlockedFixture(t *testing.T) (*fixture, int64) {
	f, _ := answeredInputStage(t)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	first := f.provider.count("t1/implementer")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		checkAnsweredInputRequest(t, f, req)
		if n > first {
			return codex.Response{}, &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "limit"}
		}
		return response(toolCall("list_dir", map[string]string{"path": "."})), nil
	})
	if err := f.e.startPaused(f.ctx, f.task("t1")); err != nil {
		t.Fatal(err)
	}
	j := f.e.active[taskKey{"g1", "t1"}]
	if j == nil {
		t.Fatal("저장 답 이후 구현이 시작되지 않음")
	}
	awaitAttempt(f, j)
	if err := f.e.collectCompleted(f.ctx); err != nil {
		t.Fatal(err)
	}
	runs := runsAt(f.runs("t1"), "implement")
	blocking := runs[len(runs)-1]
	if f.task("t1").Status != graph.Blocked || blocking.Failure != graph.BudgetExhausted || len(runs) != 2 {
		t.Fatal("과거 저장 질문과 현재 한도 막힘이 구별되지 않음", runs, f.task("t1"))
	}
	if questions, err := f.db.HumanQuestions(f.ctx, ref(f.task("t1"))); err != nil || len(questions) != 0 {
		t.Fatal("이미 답한 저장 질문이 다시 열림", questions, err)
	}
	if inputs, err := f.db.PendingTaskInputs(f.ctx, blocking.ID); err != nil || len(inputs) != 0 {
		t.Fatal("과거 질문의 답을 소비하지 않은 fixture", inputs, err)
	}
	return f, blocking.ID
}

func tellBlockedReader(t *testing.T, f *fixture, body string) {
	writer, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := writer.PingContext(f.waitCtx); err != nil {
		t.Fatal(err)
	}
	resetBlockedStore(t, f)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	before := f.task("t1")
	selection, err := f.db.TaskExecution(f.ctx, ref(before))
	if err != nil {
		t.Fatal(err)
	}
	result, err := writer.ExecContext(f.waitCtx, `INSERT INTO events(run_id,at,kind,payload)
 SELECT MAX(id),'2026-10-06T00:00:00Z','note',json_object('operator_message',json_object('text',?))
 FROM runs WHERE goal_id='g1' AND task_id='t1'`, body)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	var kind string
	var question sql.NullInt64
	if err := writer.QueryRowContext(f.waitCtx, `SELECT kind,source_question FROM task_inputs WHERE source_event=?`, seq).Scan(&kind, &question); err != nil {
		t.Fatal(err)
	}
	if kind != "tell" || question.Valid {
		t.Fatal("현재 막힘의 답이 과거 저장 질문에 연결됨", kind, question)
	}
	afterSelection, err := f.db.TaskExecution(f.ctx, ref(before))
	if err != nil || selection != afterSelection || !reflect.DeepEqual(before, f.task("t1")) {
		t.Fatal("구 writer tell이 상태나 선택을 변경함", selection, afterSelection, err)
	}
	if processed, delivered := blockedInputPositions(t, f); processed != 0 || delivered != 0 {
		t.Fatal("tell만으로 처리됨", processed, delivered)
	}
}

func checkBlockedReaderAction(t *testing.T, f *fixture) {
	before := f.provider.count("t1/implementer")
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.waitJobs()
	if err := collectBackground(&f.e.maestro); err != nil {
		t.Fatal(err)
	}
	processed, delivered := blockedInputPositions(t, f)
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) == 0 || processed != runs[len(runs)-1].ID || delivered != 0 || f.provider.count("t1/implementer") != before {
		t.Fatal("조율자 처리와 구현 전달이 분리되지 않음", processed, delivered, runs)
	}
	if task := f.task("t1"); task.Status != graph.ReadyStatus {
		t.Fatal("실제 조율자 action이 막힘을 풀지 않음", task)
	}
}
