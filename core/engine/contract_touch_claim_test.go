package engine

import (
	"context"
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
}

func checkTouchClaimQuestions(t *testing.T, mode string) {
	f := newFixture(t, []graph.Task{
		{ID: "t1", Touches: []string{"t1.txt"}, Allowed: []string{"t1.txt"}},
		{ID: "t2", Touches: []string{"t2.txt"}, Allowed: []string{"t2.txt"}},
	}, nil)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only this request. ", 180))
	path := "vendor/shared.js"
	paths := []string{path}
	if mode == "already allowed" {
		paths = append(paths, "t1.txt")
	}
	started := make(chan struct{}, 2)
	askA, askB := make(chan struct{}), make(chan struct{})
	outA, outB := make(chan string, 1), make(chan string, 1)
	f.provider.set("t1/implementer", touchClaimScript(started, askA, outA, paths))
	f.provider.set("t2/implementer", touchClaimScript(started, askB, outB, []string{path}))
	for _, id := range []string{"t1", "t2"} {
		f.provider.set(id+"/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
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
		f.e.settingsMu.Lock()
		f.e.deps.Limits.SharedPaths = []string{"vendor/"}
		f.e.settingsMu.Unlock()
	}
	close(askA)
	first := awaitSignal(t, f.waitCtx, outA)
	firstKind, wantA := "accepted", 1
	if mode == "already allowed" {
		firstKind, wantA = mode, 0
	}
	checkTouchClaimReply(t, first, firstKind)
	checkTouchClaimQuestionRows(t, f, "t1", wantA)
	close(askB)
	second := awaitSignal(t, f.waitCtx, outB)
	secondKind, wantB := "accepted", 1
	if mode == "held" {
		secondKind, wantB = mode, 0
	}
	checkTouchClaimReply(t, second, secondKind)
	checkTouchClaimQuestionRows(t, f, "t2", wantB)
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
		requireText(t, out, "g1/t1", "attempt", "새 base", "submit")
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
	a, b := f.task("t1"), f.task("t2")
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
				return response(toolCall("ask_reviewer", map[string]any{"question": "범위 밖 경로를 변경해도 되는가?", "paths": paths})), nil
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
	if want == 1 && (sources[0].Kind != "question" || children[0].Stage != "advisor") {
		t.Fatalf("질문과 검토자 자식 연결 누락: %+v %+v", sources, children)
	}
}

func checkTouchClaimWriteFailure(t *testing.T) {
	f := flowFixture(t)
	a := laneAttempt(t, f)
	scopeSQL(t, f, "CREATE TRIGGER reject_claim BEFORE INSERT ON task_claims BEGIN SELECT RAISE(ABORT,'claim write failed'); END")
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_reviewer", map[string]any{"question": "경로 승인", "paths": []string{"vendor/new.js"}})), nil
	})
	err := f.e.implement(f.ctx, a)
	assertDecisionFailure(t, err)
	if !strings.Contains(err.Error(), "claim write failed") || f.provider.count("t1/implementer") != 1 {
		t.Fatalf("점유 저장 오류 뒤 실행을 계속함: %v", err)
	}
	checkTouchClaimQuestionRows(t, f, "t1", 0)
	if task := f.task("t1"); len(task.Claims) != 0 || task.ClaimRestart {
		t.Fatalf("저장 실패가 점유를 남김: %+v", task)
	}
}
