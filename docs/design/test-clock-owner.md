# 엔진 테스트는 시간 상한이 없음을 시계를 밀지 않고 남은 시간으로 확인한다 (test-clock-owner)

엔진 테스트가 "진행 중인 요청에 시간 상한이 없다"를 확인할 때, 공용 가짜 시계(`testClock`)를 몇 시간씩 밀지 않는다. 대신 fixture 시계에게 그 요청 context의 남은 시간을 묻는다. 시계를 미는 것은 대상 기한의 만료나 흐른 시간 자체가 검사 대상일 때만 남긴다. 그래서 한 요청에 상한이 없음을 보이려다가 같은 시계를 쓰는 다른 job의 기한을 함께 끊는 일이 없다.

## 0. 결과

2026-11-02 engine-test-stall 초안을 쓰려고 main 482aec3e4에서 `core/engine` 전체를 측정하다가 `TestHumanAnswerWait/restored_duration_budget/answer`가 혼자 돌려도 실패하는 것을 발견했다. 이대로 두면 `core/engine`을 건드리는 모든 Task의 gate가 이 실패에 막힌다.

사용자 결정(2026-11-03): 사용자는 먼저 이렇게 물었다. "테스트에 가짜시계가 있는건 좋은데, 그걸 왜 움직이게 하는거야? 목업으로 처리하면 되잖아." 이어서 "목업 만드는데 많은 리소스를 넣어서 테스트 한 번 할 때마다 리소스를 엄청 땡겨오는 그런짓은 안하겠지?"라고 물었다. 기한별 목업(이름으로 기한을 골라 끝내는 장치) 초안이 독립 설계 검토에서 두 번 FAIL했다. 그 뒤 사용자는 방향을 이렇게 정했다. "그냥 현재시각 대신 리메이닝으로 가져가면?" 상한이 없음은 시계를 움직이지 않고 남은 시간으로 확인한다. 이 문서는 미등록 Goal 초안이다. 등록은 독립 설계 검토 PASS 뒤에 상위 세션이 한다.

완료 후 관찰 가능한 결과:

1. `go test ./core/engine -run '^TestHumanAnswerWait$/^restored_duration_budget$' -count=20`이 20회 모두 통과한다. 지금은 12회 중 11회 실패한다(§1-1).
2. fixture 시계에 `remaining(ctx)`가 있다. ctx가 fixture 시계 기한 아래 있으면, 그 ctx를 실제로 끊는 가장 이른 마감까지 남은 시간과 `true`를 돌려준다. 바깥 기한이 더 이르면 바깥 기한이 나온다. 기한 아래 있지 않으면 `false`다. 진행 중인 요청에 시간 상한이 없음을 확인하는 테스트는 그 요청 context에서 이 값을 읽어 단언한다.
3. §1-7의 "부재" 6곳과 "무효과" 1곳에서 시계 전진이 사라진다. 그래서 provider 스크립트 같은 엔진 goroutine 안에서 시계를 미는 곳이 남지 않는다. 남는 전진은 모두 테스트 goroutine에서 부르고, 대상 기한의 만료나 흐른 시간 자체를 확인한다.
4. 장치는 `testClock.WithTimeout`의 context에 값 하나를 다는 것(기한에 실효 마감 필드 하나)과 `remaining` 함수 하나다. 새 타입·목업 계층·goroutine·대기·파일·store·서버는 생기지 않는다. 엔진 패키지 테스트 시간은 바꾸기 전과 같거나 짧다.
5. `roles/implementer/skills/engine-tests.md`에 이 규칙과 그 이유가 있다.

검증 담당:

- 리뷰 전: Task checks와 gate, 독립 리뷰. 구현자는 같은 PC에서 base와 후보의 `go test ./core/engine -count=1` 실행 시간을 각각 재서 원문을 submit에 적는다. 참고로 2026-11-03 main 65670dc16에서는 228.372초였다(이 결함 때문에 FAIL). 3은 리뷰어가 diff에서 §1-7의 7곳과 남은 `clock.advance` 호출 위치로 확인한다.
- 착륙 뒤: 운영 관찰은 없다.

## 1. 부족한 것

1-1. 현상과 측정. 재현 명령은 `go test ./core/engine -run '^TestHumanAnswerWait$/restored_duration_budget' -count=1`이다. 실패 원문은 `contract_designer_continue_test.go:70: read run 44 status: context canceled`이다. 보고 위치가 `designOK`인 것은 f984f0469(2026-11-01)에서 `t.Helper()`가 지워졌기 때문이다. 실제 호출은 `answerTaskInChat`의 `startDesigner` 뒤 `finishDesigner`다.

커밋별 실패율(같은 PC에서 순차 실행한 테스트 바이너리, 2026-11-02~03):

| 커밋 | 내용 | 실패 |
| --- | --- | --- |
| e214d6bbb | c41275cbf의 부모 | 0/10 |
| c41275cbf | 공용 run의 토큰·누적시간 종료 제거 | 0/10 |
| b15f57056 | store 도메인 파일 분리 | 0/10 |
| 15dff4fb4 | a87bb1e9f의 부모 | 0/6, 1/12 |
| a87bb1e9f | 요청 기록의 전체 재조립 검증 제거 | 5/6, 11/12 |
| 90cdc2bc5 | 이후 merge | 8/8 |
| 29903c190 | 이후 merge | 10/10 |
| 482aec3e4 | 2026-11-02 main | 3/4 |

`git bisect run`(6회 중 2회 이상 실패하면 bad)은 b15f57056..68c103294 구간에서 a87bb1e9f를 첫 bad로 냈다. 실행 위치와는 상관이 없다. C: 드라이브 worktree, main 체크아웃, `.theora/tmp/` 아래 worktree에서 모두 실패했다. 통과와 실패는 타이밍이 정한다. 같은 HEAD 65670dc16에서 R3 리뷰어가 돌린 `-count=20`은 통과했다(16.0초). 실패가 드문 실행도 있다.

1-2. 실패 경로. `checkHumanBudgetCase`의 answer 경우는 사람의 답을 `humanAnswer` → `answerTaskInChat`으로 전달한다.

1. 디자이너 run이 `answer_task` 도구를 부른다. `bindTaskAnswer`가 묶은 `AnswerTask`는 `Store.AnswerTaskChat`으로 답을 저장하고 바로 `Engine.Wake`를 부른다.
2. `waitHumanAnswer`에서 기다리던 구현자 attempt가 디자이너 run이 끝나기 전에 다음 요청을 보낸다.
3. 구현자 provider 스크립트가 `f.clock.advance(20 * time.Minute)`를 부르고 `ctx.Err()`를 본다. 목적은 "이어 받은 요청에 시간 상한이 없다"를 보이는 것이다.
4. `testClock.advance`는 등록된 기한 가운데 지난 것을 job과 상관없이 모두 취소한다. 디자이너 `runDesigner`의 기록용 context(`writeCtx`, `finalCtx`, 둘 다 `Clock.WithTimeout(..., 30*time.Second)`)도 여기에 들어간다.
5. 디자이너의 `closeStage` → `Store.FinishRun` → `finishRun`의 상태 조회가 `read run N status: context canceled`로 실패한다.

1-3. 언제 깨졌나.

- c41275cbf(2026-10-30, unbounded-runs/open-run)가 경합을 만들었다. 공용 run의 토큰·누적시간 종료를 지우면서, 그 전 테스트(한도가 요청을 끊는다)를 "이어 받은 요청에 시간 상한이 없다"로 바꿨다. 상한 부재를 보이려고 20분 전진을 provider 스크립트 안, 곧 다른 job이 돌 수 있는 엔진 goroutine으로 옮겼다. 이때 실패율은 낮았다.
- a87bb1e9f(2026-11-02, cleanup-engine/request-log-delta)가 경합을 드러냈다. 요청 기록의 전체 재조립 검증을 지워 재개된 구현자 요청이 더 빨리 provider에 닿는다. 이 변경 자체는 옳다.
- 디자이너 도구가 run 도중 답을 넣고 깨우는 구조는 8c57b4fc5(2026-10-29)부터다. 이것도 의도된 동작이다.

1-4. 깨진 가정. 테스트는 "시계를 밀어 아무것도 끊기지 않으면, 이 요청에 시간 상한이 없다"고 가정했다. 그러나 `testClock`(`fixture_test.go`)은 fixture의 모든 job이 나눠 쓰는 시계 하나다. 상한 부재를 보이려고 시계를 밀면, 그 순간 기한을 쥔 다른 job도 함께 잘린다. 어떤 job이 걸리는지는 타이밍이 정한다. 실제 세계로 옮기면 다른 job의 수 ms짜리 DB 기록이 20분 걸린 상황이다. 확인하려던 것은 "이 요청 context에 기한이 붙어 있지 않다"는 한 가지 사실이다. 시간이 흐를 필요가 없는 사실을 시간을 흘려서 확인했다.

같은 원인은 이미 한 번 국소 수정됐다. 66a7c4010(2026-11-01, cleanup-store/drop-activation-flags)은 `caseSettingsReloadNextRun`의 3시간 전진이 t2의 30초 기록 context를 끊는 경합을 만났다. 그때 전진 앞에 "t2가 done이 될 때까지 기다린다"를 덧댔다. 전진은 그대로 남았고, 같은 형태의 전진이 다른 테스트에서 이번 결함을 냈다.

1-5. 처음부터 왜 이렇게 했나.

- `testClock`은 첫 엔진 커밋 d3c5f86a6(2026-10-06)에서 엔진 전체를 위한 가상 시간 하나로 만들어졌다. 밀면 `Now()`가 바뀌고, `Wait` 잠이 끝나고, 지난 기한이 모두 취소된다. 기한을 밀어서 끝내는 쪽(백오프·사람 답 기한 만료)이 먼저 필요했고, 그 도구로 할 수 있는 확인이 시계 밀기뿐이었다.
- `testClock.WithTimeout`이 돌려주는 context는 `context.WithCancel`이다. 그래서 테스트가 요청 context를 받아도 거기에 fixture 기한이 붙었는지, 남은 시간이 얼마인지 읽을 길이 없었다. 상한이 없음을 보이려면 "밀어도 안 끊긴다"를 보는 수밖에 없었다. 같은 unbounded-runs Goal에서 c41275cbf가 `checkCauseParentLimit`·`checkChatCheckpointTriedUsage`에, 70f8730bb(2026-10-31, drop-run-allowance)가 `caseRestartContinuesImplement`·`checkLaneCancel`·`caseSettingsReloadNextRun`에 3시간 전진을 같은 이유로 넣었다. 옛 한도(2시간 등)보다 오래 흘러도 끊기지 않음을 보이려는 것이다.

1-6. 남은 시간을 `ctx.Deadline()`이 아니라 fixture 함수로 읽는 이유. `Deadline()`은 실제 시각으로 읽는 계약이다. 표준 라이브러리와 드라이버는 그 값을 실제 `time.Now()`와 비교한다(예: `net.Dialer`). 가짜 시계의 마감(2026-10-06 기준)을 거기에 내보이면 이미 지난 마감으로 읽힐 수 있다. 그래서 가상 마감은 실제 시각 계약에 내보이지 않는다. context 값으로만 달고, 테스트가 부르는 `f.clock.remaining(ctx)` 하나로 읽는다. production은 이 값을 읽지 않는다.

1-7. `clock.advance` 호출 82곳 측정(2026-11-03, main 65670dc16). 일시 계측을 넣은 테스트 바이너리를 썼고 커밋하지 않았다. 계측 원문과 스크립트는 리뷰 자료 `evidence/noop/`에 있다.

- 기록: 최상위 테스트 82개를 하나씩 돌렸다. `advance`마다 부른 위치, 엔진 goroutine 여부, 끝낸 기한을 만든 함수, 그 fixture에서 진행 중이던 provider 스크립트를 기록했다.
- no-op 실험: 실행된 80곳마다 그 호출 하나만 아무 일도 하지 않게 바꾸고, 그 위치를 지나는 최상위 테스트를 다시 돌렸다(90쌍).

no-op 결과만으로는 분류하지 않는다. "한 시간 뒤에도 아무 일도 일어나지 않는다" 같은 부정 확인은 시계를 밀지 않아도 통과하기 때문이다. 그래서 각 위치의 단언을 읽어 분류했고, 기록과 no-op 결과는 근거로 붙였다.

| 분류 | 곳 | 위치(함수) | 근거 |
| --- | --- | --- | --- |
| 부재: 진행 중인 요청 context의 상한 부재를 시계로 확인 | 6 | `checkHumanBudgetCase` 구현자 스크립트(20분), `checkCauseParentLimit`의 자식 원인 판정(3시간), `checkChatCheckpointTriedUsage` 디자이너 스크립트(3시간), `checkLaneCancel`의 두 번째 lane(3시간), `caseSettingsReloadNextRun`의 t1 요청(3시간), `caseRestartContinuesImplement` 구현자 첫 요청(3시간) | 테스트가 그 요청 context를 손에 쥐고 있다. 엔진 goroutine 안 3곳, 테스트 goroutine 3곳이다. no-op에서 4곳 통과. `checkCauseParentLimit`은 뒤 만료 전진(1시간)이 이 3시간을 전제해서 멈췄고, `caseRestartContinuesImplement`는 같은 전진이 run 경과 시간 단언(3시간)도 겸해서 실패했다. |
| 무효과 | 1 | `checkCauseParentLimit` 구현자 두 번째 요청 스크립트(1분) | 엔진 goroutine. no-op 통과. 뒤 전진만으로 부모 기한 4시간에 닿는다. cf9896b8c에서 들어왔고 지금 단언 가운데 이 1분에 기대는 것이 없다. |
| 만료 | 22 | 사람 답 기한(`waitHumanAnswer`), 캐시(`keepCache`·`startCache`·agent `refreshLoop`), `waitCheckServe`, `lessonScores`, `selectRelevant`, 테스트가 만든 기한 | 끝낸 기한은 모두 그 테스트가 끝내려던 기한이다. 다른 job의 기한을 끝낸 경우는 이번 결함(`checkHumanBudgetCase` 스크립트, `runDesigner`) 하나뿐이고, 그 전진은 "부재"에 들어 있다. |
| 흐른 시간·이후 시각 | 51 | 백오프·재시도 시각, 대기 예산 소비(20→17→15분), 캐시 TTL 간격, auth 정지 유지, rebuild 대기, 저장 시각 등 | 시간이 흐른 결과나 "그 시각이 지나도 하지 않는다"를 단언한다. 시계를 미는 것이 정답이다. |
| 실행되지 않음 | 2 | `checkAttemptReturnSame`(223e27a6d에서 등록이 지워짐), `answeredInputStage`(368b9fc63에서 호출이 지워짐) | 죽은 테스트 코드 |

"만료"와 "흐른 시간·이후 시각" 73곳은 모두 테스트 goroutine에서 부른다. 그중 10곳은 전진하는 동안 같은 fixture의 provider 스크립트가 진행 중이었다. 10곳 모두 그 스크립트는 테스트 채널이나 `ctx.Done()`에서 멈춰 있었다. 테스트가 쥔 상태다. 예를 들면 `checkHumanReviewerCase`의 reviewer, `checkProjectLeave`의 구현자, rebuild 대기의 구현자다.

이 중 `checkHumanReviewerCase`(21분)와 `checkProjectLeave`(31초)는 성격이 "부재"에 가깝다. 하지만 대상이 요청 context가 아니라 엔진 안의 대기(reviewer 답 대기에 사람 기한이 붙지 않음, `Leave`의 작업 회수에 30초 한도가 없음)다. 테스트가 그 context를 받을 길이 없으므로 `remaining`으로 바꿀 수 없다. 두 테스트는 job이 하나뿐이고, 진행 중 요청은 테스트가 쥐고 있으며, 기록에서 끝낸 기한이 없었다. 그래서 남긴다.

## 2. Task

### 1. `clock-remaining` — 시간 상한이 없음은 남은 시간으로 확인하고, 그것만 보이던 시계 전진을 지운다

규모: production 0줄. fixture 몇 줄, 작은 fixture 테스트 하나, 테스트 7곳. 읽기: 이 설계 §0~§1, `roles/implementer/skills/engine-tests.md`, `core/engine/fixture_test.go`의 `testClock`.

- `testClock.WithTimeout`은 돌려주는 context에 `context.WithValue`로 그 기한(`*clockDeadline`)을 단다. 키는 그 `*testClock` 자신이다. 새 키 타입은 만들지 않는다.
- `clockDeadline`은 만들 때 실효 마감을 함께 적는다. 실효 마감은 자기 마감과, 부모 ctx에 이미 달린 fixture 기한의 실효 마감 가운데 이른 쪽이다. context 취소는 부모에서 자식으로 전파되므로, 자식을 실제로 끊는 시각은 이 값이다.
- `func (c *testClock) remaining(ctx context.Context) (time.Duration, bool)`: ctx에서 가장 가까운 fixture 기한을 찾아 `실효 마감 - Now()`와 `true`를 돌려준다. 없으면 `false`다. 그래서 바깥 4시간 → 중간 1시간 → 안쪽 4시간처럼 겹치면 1시간이 나온다. fixture 테스트 하나를 더해 이 중첩 사례와 기한 없음(`false`)을 확인한다.
- `context.WithoutCancel` 아래에서도 값은 남는다. 그래서 실제로는 끊기지 않는 ctx도 "상한 있음"이나 더 이른 마감으로 나온다. 이 쪽은 단언을 실패시킬 뿐 거짓 통과를 만들지 않으므로 그대로 둔다. 그런 경로가 나오면 그 테스트와 경로를 보고한다.
- `advance`·`Wait`·`Now`는 바꾸지 않는다.
- `causeDeadlineContext.Value`는 지금 모든 키에 `nil`을 돌려준다. 하위 context가 안쪽 취소 대신 이 감싸기의 `Err()`를 보게 하려는 것이다. fixture 시계 키만 안쪽 context로 넘기고 나머지 키에는 계속 `nil`을 돌려준다. 그래야 `checkCauseParentLimit`의 자식 요청에서 부모 기한의 남은 시간이 보인다.
- §1-7의 "부재" 6곳은 그 요청 context에서 `f.clock.remaining`을 단언하고 전진을 지운다.
  - 상한이 없어야 하면 `false`여야 한다.
  - `checkCauseParentLimit`에서 테스트가 부모 기한을 준 경우는 남은 시간이 그 부모 기한(4시간)과 같아야 하고, 주지 않은 경우는 `false`여야 한다. 뒤 만료 전진은 1시간에서 4시간으로 늘린다.
  - `caseRestartContinuesImplement`는 run 경과 시간(3시간) 단언을 위해 전진을 테스트 goroutine으로 옮긴다. 두 번째 요청이 `blocked`를 알린 뒤 테스트가 3시간을 민다. 첫 요청 스크립트에서는 상한 부재만 단언한다.
  - `checkLaneCancel`은 두 번째 lane 요청 context와 `spec.Join` 감싸기가 받는 context에서 단언한다.
  - 66a7c4010이 `caseSettingsReloadNextRun`에 덧댄 "t2 done까지 기다림"은 3시간 전진이 없어지면 이유가 없으므로 함께 지운다. 그 줄이 다른 확인에 필요하면 남기고 이유를 주석에 적는다.
  - 스크립트 안에서는 `t.Fatal` 대신 오류를 돌려주거나 `t.Error`를 쓴다.
- §1-7의 "무효과" 1곳(`checkCauseParentLimit` 구현자 스크립트의 1분)을 지운다.
- 죽은 테스트 코드 `checkAttemptReturnSame`과 `answeredInputStage`를 지운다.
- `roles/implementer/skills/engine-tests.md`의 "Wait for events" 절에서 `f.clock.advance` 문장을 고친다. 담을 내용은 다음과 같다.
  - 시계 전진은 대상 기한의 만료나 흐른 시간 자체를 확인할 때만, 테스트 goroutine에서 쓴다.
  - 진행 중인 요청에 시간 상한이 없음은 `f.clock.remaining(ctx)`로 확인한다.
  - 이유: 공유 시계를 밀면 같은 시계를 쓰는 다른 job의 기한도 타이밍에 따라 함께 끝난다.

장치는 가볍게 만든다. 새 타입·목업 계층·goroutine·대기·파일·store·서버를 더하지 않는다. 같은 PC에서 base와 후보의 `go test ./core/engine -count=1` 시간을 재서 submit에 적는다. 후보가 길면 원인을 찾아 고친다.

고치다가 다른 원인의 실패가 드러나면 그 원인을 고친다. 단언을 약하게 하거나 검사를 지워 피하지 않는다. production 코드에서 원인이 나오면 고치지 말고 그 테스트와 원인을 보고한다. 전체 검사는 gate가 한다.

checks: `go vet ./core/engine`, `go test ./core/engine -run '^TestHumanAnswerWait$/^restored_duration_budget$' -count=20`, `go test ./core/engine -count=1`.

allowed: `core/engine/`(`_test.go` 파일만), `roles/implementer/skills/engine-tests.md`.

touches: `core/engine/`, `roles/implementer/skills/engine-tests.md`.

deps: 없음.

## 3. 남는 전진의 범위와 이 Goal이 보장하지 않는 것

이 Goal이 없애는 원인은 "진행 중인 요청에 상한이 없음을 공용 시계를 밀어 확인한다"이다. 남는 전진은 시간이 흐르는 것 자체가 검사 대상이다. 이런 전진은 시계를 미는 것이 정답이고, 남은 시간으로 바꿀 수 없다.

남는 전진도 그 순간 살아 있는 다른 job의 기한을 끝내거나, 다른 job이 다음에 읽는 `Now()`를 바꿀 수 있다. 이 Goal은 그런 영향이 없다고 보장하지 않는다. 다음 측정을 근거로 이 Goal에 넣지 않는다.

- 남는 전진이 끝낸 기한은 모두 그 테스트의 대상 기한이었다(§1-7 "만료").
- 남는 전진은 모두 테스트 goroutine에서 부른다. 전진하는 동안 진행 중이던 요청은 모두 테스트가 쥐고 있었다.
- 검토 R2가 든 엔진 `Now()` 판정 전체 전환과 `synctest` 정지 상태 보장에는 다른 실패 근거가 없다. 그런 실패가 관측되면 그때 원인으로 다룬다.

## 4. 순서와 선행 조건

- 등록하면 바로 시작한다. `core/engine` 테스트를 gate에서 돌리는 모든 Task가 이 실패에 막힐 수 있다. G-515(cleanup-engine-restart) Task와의 순서는 touches 대기가 정한다.
- engine-test-stall 초안(미등록)은 이 Goal이 done이 된 뒤 등록한다. 두 Goal 모두 `roles/implementer/skills/engine-tests.md`의 "Wait for events" 절을 고친다.

## 5. 제외

- production 엔진의 기한(`runDesigner`의 30초 `Clock.WithTimeout` 등)이나 `Clock` 인터페이스 변경.
- `testClock.advance`가 지난 기한을 모두 취소하는 동작. 만료가 대상인 테스트는 이 동작에 기댄다.
- 기한별 목업(이름으로 기한을 골라 끝내기, 기한을 만든 함수 추적). 남은 시간으로 확인하면 필요 없다.
- 엔진 `Now()` 판정 일괄 전환과 `synctest` 정지 상태 보장(§3).
- 디자이너 `answer_task`가 run 도중 `Wake`하는 동작 변경. 의도된 동작이다(8c57b4fc5).
- a87bb1e9f의 요청 기록 변경 되돌리기.
- `cmd/theora`·`core/agent`·`core/store` 테스트의 가짜 시계.
