# internal_error로 끝난 run에 원인 오류를 남긴다 (failure-cause)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적.** 사용자 백로그 2026-10-11 (run 2576): `internal_error`로 끝난 run은 무엇이 잘못됐는지 어디에도 남지 않아 운영 세션이 원인을 찾을 수 없다. 모든 `internal_error` run은 원인 오류 원문을 run 결과와 엔진 로그 한 줄에 남긴다.

**관측.** 운영 DB, 2026-10-13.

- `failure='internal_error'` run 93건: `curate` 89, `review` 3, `capture` 1.
- `curate` 89건은 결과에 `reason`(`invalid digest: exceeds 12000 runes`)이 있고 엔진 로그에 `curator failed` WARN이 있다 (`core/engine/curator_spec.go:35`).
- 나머지 4건은 원인이 없다. run 2576·2598·2620(p2-git-concurrency/sync-1 `review`, 1–3 s)의 결과는 `{"salvage_patch":…}`뿐이고 events가 0개다. run 3218(budget-merge `capture`, 2 s)은 `candidate_commit`·`salvage_patch`뿐이다. engine.log에도 해당 오류 줄이 없다.
- 원인: Task stage의 실패는 `fail` → `closeStage`(`core/engine/attempt.go:234`)가 `FinishRun`으로 닫는다. `closeStage`는 `failure(cause)`로 종류만 정하고(`attempt.go:252`) `cause`의 문자열은 결과(`stageResult`)에도 로그에도 쓰지 않는다. 엔진 로그에는 `stage started`(`attempt.go:213`)만 있고 실패 줄은 없다. `failure`(`attempt.go:352`)는 분류되지 않은 모든 오류를 `internal_error`로 보낸다.
- Goal 리뷰 run은 `runGoalReview`(`core/engine/goal_review.go:151`)가 직접 닫는다. 실패 때 WARN `Goal review failed`(오류 포함)를 남기지만 결과는 빈 문자열이다.

**결정.**
1. `internal_error`로 닫히는 run은 결과 JSON에 `error` 문자열(원인 `cause.Error()`, 2,000 rune까지)을 남긴다. 다른 실패 종류의 결과는 바꾸지 않는다 (이미 종류별 결과·note가 있다).
2. 같은 때 엔진 로그에 WARN 한 줄 `stage failed`(`task`·`run`·`stage`·`failure`·`error`)을 남긴다. Goal 리뷰는 이미 WARN이 있으므로 결과만 더한다.
3. 실패 분류(`failure`)와 상태 전이는 바꾸지 않는다. 원인이 쌓이면 그 원인을 보고 분류나 수정을 따로 정한다.

## 1. 원인 오류를 결과와 로그에 남긴다 (`failure-cause`)

1. `closeStage`(`core/engine/attempt.go:234`): `kind == graph.InternalError`이면 `stageResult`가 만든 결과 JSON에 `"error": cutRunes(cause.Error(), 2000)`을 더하고(`withBoolField`·`mergeResultFields`와 같은 map 방식, 기존 필드 유지), `FinishRun` 앞에서 `e.deps.Logger.Warn("stage failed", "task", <goal/task>, "run", a.runID, "stage", a.stage, "failure", kind, "error", cause.Error())`를 남긴다. `cutRunes`(`core/engine/curator_spec.go:112`, rune 단위로 자르고 표시를 붙이지 않는다)를 쓴다. `clipRunes`(`inherit.go:541`)는 byte로 자르고 `[truncated]`를 붙이므로 쓰지 않는다.
2. `runGoalReview`(`core/engine/goal_review.go:151`): 실패 종류가 `internal_error`이면 `data`를 `{"error": <같은 clip>}`으로 둔다. 다른 실패는 지금처럼 빈 결과다.
3. 문서: `docs/core/design/04-execution.md` 74행의 실패 종류 목록 뒤에 한 문장: `internal_error`로 끝난 run의 결과에는 원인 오류 `error`(2,000자까지)가 남고, Task stage는 엔진 로그에 WARN `stage failed`를 남긴다.
4. 테스트 (`core/engine/failure_cause_test.go`, 새 파일, `t.Parallel()`):
   - `TestInternalErrorRecordsCause`: fixture로 run 하나를 `StartRun`하고 `attemptState`(그 `runID`, `salvage` 없는 결과)로 `closeStage(ctx, a, errors.New("boom"), "")`를 부른다. run은 `failed`·`internal_error`이고 결과의 `error`가 `boom`이며 fixture 로그에 `stage failed`·`boom` 줄이 있다. 결과 JSON에 원래 필드(`salvage_patch`를 준 경우 그것)가 남는다.
   - 같은 테스트에서 `gitops.ErrNothingToCommit`(→ `empty_candidate`)로 닫으면 결과에 `error`가 없고 `stage failed` 로그도 없다.
   - 같은 테스트에서 2,500자 ASCII 오류와 2,500자 한글 오류는 각각 정확히 2,000 rune으로 잘린다.
   - `TestGoalReviewInternalErrorRecordsCause`: 기존 Goal 리뷰 테스트 fixture(`goal_review_test.go`)로 provider가 분류되지 않는 오류를 내게 해 Goal 리뷰 run이 `internal_error`로 끝나면 결과의 `error`가 그 오류다. fixture가 이 경로를 만들기 어렵다면 구현자가 `runGoalReview`의 결과 조립을 작은 함수로 빼서 그 함수를 직접 시험한다.

**완료 조건.** gate exit 0. 위 테스트 통과. 변경 허용 경로: `core/engine/attempt.go`, `core/engine/goal_review.go`, `core/engine/failure_cause_test.go`, `core/engine/goal_review_test.go`, `docs/core/design/04-execution.md`. touches: `core/engine/attempt.go`, `core/engine/goal_review.go`. deps: 없음.

## 2. 하지 않는 것

- run 2576·2598·2620·3218의 원인 추적. 원인이 남지 않아 지금은 알 수 없다. 이 Goal 뒤 다음 `internal_error`가 생기면 운영 세션이 결과의 `error`로 본다.
- 다른 실패 종류의 결과에 `error`를 더하기. 종류별로 이미 결과(`gate` 출력, findings, conflict 등)가 있다.
- 콘솔에 `error` 표시. 운영 세션은 DB와 엔진 로그로 본다. 필요하면 다음 콘솔 Goal에서 한다.
- `failure`의 분류 규칙 변경.

## 3. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `failure-cause` | 엔진 | 약 15 | — |

- `failure-cause` brief — 왜: `internal_error`로 끝난 Task run은 원인 오류를 결과에도 로그에도 남기지 않아 (run 2576 등 4건) 운영 세션이 원인을 찾을 수 없다. 무엇을: `internal_error` run의 결과에 `error`(2,000 rune까지)를 남기고 엔진 로그에 WARN `stage failed` 한 줄을 남긴다. 어떻게: `closeStage`의 결과 조립과 로그 한 줄, `runGoalReview`의 실패 결과, 테스트 두 개.
