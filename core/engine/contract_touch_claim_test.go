package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTouchClaims(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"held", "shared", "already allowed"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkTouchClaimQuestions(t, mode) }))
	}
	t.Run("claim write failure", parallelFixtureBubble(checkTouchClaimWriteFailure))
	t.Run("reattached approval paths", parallelFixtureBubble(checkTouchClaimReattachedPaths))
}

func checkTouchClaimQuestions(t *testing.T, mode string) {
	f := newFixture(t, []graph.Task{
		{ID: "T-1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}},
		{ID: "T-2", Touches: []string{"t2.txt"}, Allowed: []string{"t2.txt"}},
	}, nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only this request. ", 180))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	path := "vendor/shared.js"
	paths := []string{path}
	if mode == "already allowed" {
		paths = append(paths, "t1.txt")
	}
	started := make(chan struct{}, 2)
	askA, askB := make(chan struct{}), make(chan struct{})
	outA, outB := make(chan string, 1), make(chan string, 1)
	f.provider.set("T-1/implementer", touchClaimScript(started, askA, outA, paths))
	f.provider.set("T-2/implementer", touchClaimScript(started, askB, outB, []string{path}))
	advice := make(chan codex.Request, 2)
	for _, id := range []string{"T-1", "T-2"} {
		f.provider.set(id+"/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
			advice <- req
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
	}
	f.tick()
	for range 2 {
		awaitSignal(t, f.waitCtx, started)
	}
	if mode == "shared" {
		// 이미 시작한 run의 설정이 아니라 요청 시점의 shared_paths를 쓴다.
		f.e.settingsState.mu.Lock()
		f.e.deps.Limits.SharedPaths = []string{"vendor/"}
		f.e.settingsState.mu.Unlock()
	}
	close(askA)
	first := awaitSignal(t, f.waitCtx, outA)
	firstKind, wantA := "accepted", 1
	if mode == "already allowed" {
		firstKind, wantA = mode, 0
	}
	checkTouchClaimReply(t, first, firstKind)
	checkTouchClaimQuestionRows(t, f, "T-1", wantA)
	if wantA == 1 {
		checkTouchClaimRequestBody(t, awaitSignal(t, f.waitCtx, advice), paths)
	}
	close(askB)
	second := awaitSignal(t, f.waitCtx, outB)
	secondKind, wantB := "accepted", 1
	if mode == "held" {
		secondKind, wantB = mode, 0
	}
	checkTouchClaimReply(t, second, secondKind)
	checkTouchClaimQuestionRows(t, f, "T-2", wantB)
	if wantB == 1 {
		checkTouchClaimRequestBody(t, awaitSignal(t, f.waitCtx, advice), []string{path})
	}
	checkTouchClaimTaskState(t, f, mode, path)
}

func checkTouchClaimReply(t *testing.T, out, kind string) {
	t.Helper()
	switch kind {
	case "already allowed":
		if !strings.HasPrefix(out, "tool_error:") || !strings.Contains(out, "already allowed: t1.txt") {
			t.Fatalf("allowed 경로 거부가 없음: %q", out)
		}
	case "held":
		requireText(t, out, "G-1/T-1", "attempt", "새 base", "submit")
		if strings.HasPrefix(out, "tool_error:") || strings.Contains(out, "접수") {
			t.Fatalf("점유 충돌을 질문 접수나 도구 오류로 처리함: %q", out)
		}
	default:
		if strings.HasPrefix(out, "tool_error:") || !strings.Contains(out, "접수") {
			t.Fatalf("충돌 없는 질문을 접수하지 않음: %q", out)
		}
	}
}

func checkTouchClaimTaskState(t *testing.T, f *fixture, mode, path string) {
	t.Helper()
	a, b := f.task("T-1"), f.task("T-2")
	wantPathsA := []string{path}
	if mode == "already allowed" {
		wantPathsA = nil
	}
	if !reflect.DeepEqual(a.Claims, wantPathsA) || !reflect.DeepEqual(b.Claims, []string{path}) || a.ClaimRestart || b.ClaimRestart != (mode == "held") {
		t.Fatalf("점유·재시작 상태가 다름: A=%+v B=%+v", a, b)
	}
	if a.Status != graph.Running || b.Status != graph.Running || a.Attempt != 1 || b.Attempt != 1 {
		t.Fatalf("질문 처리에서 attempt를 직접 전이함: A=%+v B=%+v", a, b)
	}
}

func touchClaimScript(started chan<- struct{}, ask <-chan struct{}, out chan<- string, paths []string) script {
	return func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			started <- struct{}{}
			select {
			case <-ask:
				return response(toolCall("ask_reviewer", map[string]any{"question": "범위 밖 경로를 변경해도 되는가?", "context": "공용 등록에 소비자를 추가한다.", "paths": paths})), nil
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		out <- producerOutput(req, "ask_reviewer")
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	}
}

func checkTouchClaimQuestionRows(t *testing.T, f *fixture, id string, want int) {
	t.Helper()
	runs := runsAt(f.runs(id), "implement")
	if len(runs) != 1 {
		t.Fatalf("구현 run: %+v", runs)
	}
	sources, err := f.db.AdvisorSources(f.ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	children := laneRows(t, f, runs[0].ID)
	if len(sources) != want || len(children) != want {
		t.Fatalf("%s 질문/검토자 요청 수: sources=%+v children=%+v want=%d", id, sources, children, want)
	}
	if want == 1 && (sources[0].Kind != "question" || children[0].Stage != "advisor" || children[0].Status != "running") {
		t.Fatalf("질문과 검토자 자식 연결 누락: %+v %+v", sources, children)
	}
}

func checkTouchClaimRequestBody(t *testing.T, req codex.Request, paths []string) {
	t.Helper()
	_, body, found := strings.Cut(req.Items[0].Text, "# Advisor request\n\n")
	if !found {
		t.Fatal("검토자 요청 본문 누락")
	}
	_, body, _ = strings.Cut(body, "\n\n")
	var question struct {
		Question string `json:"advisor_question"`
		Context  string `json:"context"`
	}
	if err := json.NewDecoder(strings.NewReader(body)).Decode(&question); err != nil {
		t.Fatal(err)
	}
	if question.Question != "범위 밖 경로를 변경해도 되는가?" {
		t.Fatalf("승인 질문 변경: %+v", question)
	}
	requireText(t, question.Context, "공용 등록에 소비자를 추가한다.")
	for _, path := range paths {
		requireText(t, question.Context, path)
	}
}

func checkTouchClaimReattachedPaths(t *testing.T) {
	f := flowFixture(t)
	a := laneAttempt(t, f)
	paths := []string{"vendor/new.js", "registry/imports.js"}
	scopeSQL(t, f, "CREATE TRIGGER reject_approval_request BEFORE INSERT ON advisor_requests BEGIN SELECT RAISE(ABORT,'request interrupted'); END")
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_reviewer", map[string]any{"question": "범위 밖 경로를 변경해도 되는가?", "context": "공용 등록에 소비자를 추가한다.", "paths": paths})), nil
	})
	assertDecisionFailure(t, f.e.implement(f.ctx, a))
	sources, err := f.db.AdvisorSources(f.ctx, a.runID)
	if err != nil || len(sources) != 1 || len(laneRows(t, f, a.runID)) != 0 {
		t.Fatalf("질문 저장 뒤 요청 생성 중단 경계: %+v %v", sources, err)
	}
	scopeSQL(t, f, "DROP TRIGGER reject_approval_request")
	advice := make(chan codex.Request, 1)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			advice <- req
			return advisorReply(id, "answer"), nil
		}
		return passReview(), nil
	})
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "승인 질문 복원 뒤 구현"), nil
	})
	f.done()
	checkTouchClaimRequestBody(t, awaitSignal(t, f.waitCtx, advice), paths)
	if children := laneRows(t, f, a.runID); len(children) != 1 || children[0].Status != "succeeded" {
		t.Fatalf("저장 질문의 검토자 재부착 누락·중복: %+v", children)
	}
}

func checkTouchClaimWriteFailure(t *testing.T) {
	f := flowFixture(t)
	a := laneAttempt(t, f)
	scopeSQL(t, f, "CREATE TRIGGER reject_claim BEFORE INSERT ON task_claims BEGIN SELECT RAISE(ABORT,'claim write failed'); END")
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_reviewer", map[string]any{"question": "경로 승인", "paths": []string{"vendor/new.js"}})), nil
	})
	err := f.e.implement(f.ctx, a)
	assertDecisionFailure(t, err)
	if !strings.Contains(err.Error(), "claim write failed") || f.provider.count("T-1/implementer") != 1 {
		t.Fatalf("점유 저장 오류 뒤 실행을 계속함: %v", err)
	}
	checkTouchClaimQuestionRows(t, f, "T-1", 0)
	if task := f.task("T-1"); len(task.Claims) != 0 || task.ClaimRestart {
		t.Fatalf("저장 실패가 점유를 남김: %+v", task)
	}
}
