# 답 뒤 대기에서 reply·close_goal 시간을 뺀다 (after-answer-split)

retro의 `maestro_after_answer_min.sum`에는 answer·retry·grant_budget 뒤 Task가 다시 시작되기까지의 시간만 남는다. reply 뒤 시간은 사람 차례(`maestro_after_escalate_min.sum`)로, close_goal 뒤 시간은 새 합계 `maestro_after_close_min.sum`으로 센다.

## 0. 결과

**처음 요청.** retro 카드 R11857.1(issue 884)의 내용이다. 하루 동안 `maestro_after_answer_min.sum`이 723.33분으로 잡혔다. 그런데 이 값에는 상태를 바꾸지 않는 reply 뒤의 시간과, close_goal 뒤 기간 끝까지의 시간도 들어 있다. 그래서 실제 재시작이 늦었는지 알 수 없다. 사용자는 "응, 그렇게 설계해보자"로 아래 결정에 동의했다.

**사람이 정한 것.**
- close_goal 뒤 시간은 새 합계 `maestro_after_close_min.sum`에 센다. 구간 정의(`waitEpisodes`)는 바꾸지 않는다. close_goal에서 구간을 닫는 방법은 고르지 않았다.
- reply 뒤 시간은 기존 `maestro_after_escalate_min.sum`(사람 차례)에 합친다. reply만 따로 세는 합계는 만들지 않는다.

**결과 (관찰할 상태).**
- `store.RetroMetrics`는 Maestro 대기를 여섯 합계로 나누고, 각 값이 0이어도 낸다. 기존 다섯 합계는 queue·run·after_answer·after_escalate·unanswered이고, 여기에 `maestro_after_close_min.sum`이 더해진다.
- 성공한 maestro run 뒤의 시간은 그 run의 action에 따라 다음과 같이 센다.
  - answer·retry·grant_budget → `maestro_after_answer_min.sum`
  - escalate·reply → `maestro_after_escalate_min.sum`
  - close_goal → `maestro_after_close_min.sum`
- 사람 기록이 없는 구간마다 여섯 값의 합은 그 구간이 `maestro_wait_min.sum`에 더하는 분과 같다.
- 구간 정의, 사람 기록 판정, `maestro_wait_min.sum`, `human_*` 값은 바뀌지 않는다.

**확인 방법.**
- 리뷰 전 필수
  - 담당: implementer
  - 환경: attempt worktree
  - 결과: `go test ./core/store -run TestRetroMetrics -count=1` 통과. 엔진의 candidate gate가 affected 패키지로 같은 테스트를 돌리고, 그 기록이 리뷰에 간다.
  - 단언하는 동작: §4 표의 reply 줄과 close_goal 줄의 여섯 값. 기존 모든 줄은 여섯째 값 0으로 그대로 통과한다. 모든 줄에서 여섯 값의 합은 `maestro_wait_min.sum`과 같다.
  - 설계자는 통합 head 1d372bf4에서 같은 명령이 exit 0임을 확인했다. 새 단언은 아직 없다.
- 착륙 뒤 운영 관찰
  - 담당: 코리스
  - 환경: 운영 엔진
  - 시점: 착륙 뒤 첫 retro run
  - 결과 1: 그 retro run 입력의 Metrics에 여섯 값이 있다.
  - 결과 2: 여섯 값의 합이 `maestro_wait_min.sum`과 0.04분 안에서 같다. 일곱 값을 각각 소수 둘째 자리에서 반올림하므로 오차를 둔다.
  - 결과 3: `maestro_after_answer_min.sum`·`maestro_after_escalate_min.sum`·`maestro_after_close_min.sum`의 값과 Runs를 기록한다. 이 값으로 reply·close_goal 꼬리가 몇 분이었는지 본다.
  - 근거: 그 retro run 기록.

## 1. 부족한 것

모든 근거는 통합 head 1d372bf4에서 직접 읽었다.

1. reply·close_goal도 답 뒤 재시작으로 센다.
   - `core/store/retro_waits.go:85-90`: 성공한 maestro run이면 state를 `after_answer`로 둔다. action이 escalate일 때만 `after_escalate`로 바꾼다.
   - 그래서 reply·close_goal 뒤 시간이 `maestro_after_answer_min.sum`에 들어간다.
2. reply 뒤는 실제로는 사람 차례다.
   - `core/agent/maestro.go:60`의 reply 설명은 "Reply to the human without changing state"이다.
   - `maestro.go:215`에서 reply는 escalate와 함께 아무 동작 없이 끝난다.
   - Task는 막힌 채로 남고, 다음은 사람 차례다. 그런데 1-1의 규칙이 이 시간을 답 뒤로 센다.
3. close_goal 뒤 시간을 따로 셀 합계가 없다.
   - close_goal 뒤에는 그 Task의 다음 비-maestro run이 없다. 그래서 구간 끝이 until이 되고(`retro_waits.go:178-184`), 닫은 시각부터 기간 끝까지가 1-1 규칙에 따라 after_answer에 더해진다.
   - 처음에 0으로 두는 이름 목록(`retro_waits.go:17-23`)에 이 시간을 받을 이름이 없다.
4. 테스트가 이 두 경우를 구별하지 않는다.
   - `core/store/contract_retro_metrics_test.go:110-115`의 `checkRetroWaitEpisodes` 표에는 answer·escalate 줄만 있고, reply·close_goal 줄이 없다.
   - 값 배열은 `[5]float64`이다(`:100`).
   - `retroWaitSegments`(`:222-242`)는 다섯 이름만 확인하고 그 합을 `maestro_wait_min.sum`과 비교한다.
5. DESIGN §12.8 운영 지표 표의 "사람/Maestro 대기" 행(`docs/core/design/12-roles.md:183`)이 낡았다.
   - `maestro_after_answer_min.sum`을 "성공한 비-escalate 결정 뒤"로 정의한다.
   - 합계를 다섯으로 적는다.

**재사용할 기존 동작 (관측).**
- 구간 정의: `waitEpisodes`(`retro_waits.go:145-188`). 이 Goal은 바꾸지 않는다.
- run의 action 읽기: `h.results[r.ID].Action`(`retro_waits.go:87`).
- 합계 이름과 근거 run 붙이기: `maestroWaitMetrics` 안의 `add`(`retro_waits.go:67-71`). `"maestro_"+state+"_min.sum"`으로 이름을 만든다.
- 이 다섯 이름을 쓰는 production Go 파일은 `core/store/retro_waits.go` 하나다(저장소 검색). retro packet은 Metrics 값을 그대로 넘기므로 새 이름 때문에 따로 고칠 소비자가 없다.

**확인하지 못한 것.**
- 이번 723.33분 가운데 reply·close_goal 뒤 시간이 얼마인지는 확인하지 못했다. 근거 run의 action을 보지 못했다. 착륙 뒤 첫 retro(§0)에서 드러난다.

## 2. 상태 규칙

`maestroWaitMetrics`가 성공한 run 뒤의 state를 정하는 부분만 바꾼다.

| run 종료 | 다음 state | 합계 |
| --- | --- | --- |
| succeeded, action answer·retry·grant_budget (그 밖의 action·빈 action 포함) | after_answer | `maestro_after_answer_min.sum` |
| succeeded, action escalate·reply | after_escalate | `maestro_after_escalate_min.sum` |
| succeeded, action close_goal | after_close | `maestro_after_close_min.sum` |
| failed·interrupted 등 succeeded 아님 | queue | `maestro_queue_min.sum` (그대로) |

- 처음에 0으로 두는 이름 목록(`retro_waits.go:17-23`)에 `maestro_after_close_min.sum`을 더한다.
- 구간 첫 state(unanswered·queue, escalate로 시작한 구간의 after_escalate), 커서 진행, 포함·끝 같음 run 처리는 그대로다.
- 이름은 기존 `add`가 `"maestro_"+state+"_min.sum"`으로 만든다. 그래서 새 state 이름은 `after_close`이고, 근거 run도 기존 방식대로 붙는다.
- 불변식: 여섯 값의 합은 `maestro_wait_min.sum`과 같다. 각 분은 정확히 한 state에 들어가고, state의 종류만 하나 늘기 때문이다.

## 3. DESIGN §12.8 갱신

`docs/core/design/12-roles.md`의 "사람/Maestro 대기" 행을 그 자리에서 고쳐 쓴다.
- "다섯 합계"와 "다섯 값"을 "여섯"으로 바꾼다.
- `maestro_after_answer_min.sum`의 정의를 "answer·retry·grant_budget 등 성공한 결정 뒤 다음 실행이나 구간 끝까지"로 고친다. 이때 escalate·reply·close_goal은 빠진다.
- `maestro_after_escalate_min.sum`의 정의를 "성공한 escalate·reply 뒤 같은 대기, 그리고 escalate로 시작한 구간의 첫 실행 전"으로 고친다.
- 새 정의를 더한다: `maestro_after_close_min.sum`은 성공한 close_goal 뒤 다음 실행이나 구간 끝까지다.
- 행 끝의 구별 목록에 '닫은 뒤'를 더한다.
- 날짜, 관찰, 결정 이력, 옛 정의는 적지 않는다.

## 4. 테스트

`checkRetroWaitEpisodes` 표의 값 배열을 `[6]float64`로 늘린다. 순서는 queue, run, after_answer, after_escalate, unanswered, after_close이다. 기존 줄에는 여섯째 값으로 0을 둔다. `retroWaitSegments`는 여섯 이름을 확인하고, 그 합을 `maestro_wait_min.sum`과 비교한다.

새 줄(모두 needs_input 종료 20, maestro 30–35):

| 줄 | 입력 | 기대 (queue / run / after_answer / after_escalate / unanswered / after_close) |
| --- | --- | --- |
| reply | maestro 30–35 reply, prepare 55 | 10 / 5 / 0 / 20 / 0 / 0, 합 35 |
| close goal | maestro 30–35 close_goal, 다음 run 없음(until 600) | 10 / 5 / 0 / 0 / 0 / 565, 합 580 |

- reply 줄은 지금 코드에서 after_answer 20이 되므로 실패한다.
- close goal 줄은 지금 코드에서 after_answer 565가 되고 after_close 이름이 없으므로 실패한다.
- 기존 "maestro answer" 줄(after_answer 20)과 "escalate" 줄은 그대로 통과해야 한다. 그래야 answer는 계속 after_answer로 남는다는 것이 확인된다.
- 두 줄은 서로 다른 분기를 본다. 기존 RetroMetrics 계약 표에 넣고, 새 최상위 테스트는 두지 않는다(DESIGN §3.3).
- TESTS.md의 RetroMetrics 문장(`docs/core/TESTS.md:245`)은 그대로 맞으므로 고치지 않는다.

## 5. 경계

- 새 표, 질의, 설정, 콘솔 변경이 없다. 이미 읽고 있는 `h.results`만 쓴다.
- 운영 DB의 과거 run도 같은 규칙으로 다시 계산된다. retro는 기간마다 지표를 새로 계산하므로 저장된 값을 옮길 일이 없다.

## 6. 제외

1. 구간 정의(`waitEpisodes`)는 바꾸지 않는다. close_goal에서 구간을 닫는 방법은 사람이 고르지 않았다.
2. reply만 따로 세는 합계는 만들지 않는다.
3. 실제 재시작 지연의 원인 후보는 다루지 않는다. 카드의 가설은 교체 빌드 대기 중 admit 중단(`core/engine/scheduler.go`의 Switch.Pending)이다. 착륙 뒤 after_answer가 여전히 수백 분이면 그때 따로 다룬다.
4. 사람 기록 판정, `human_*` 지표, 콘솔 표시는 바꾸지 않는다.
5. 처음 설계 기록 `docs/design/retro-wait-split.md`는 고치지 않는다. 그 Goal의 결정 기록이고, 현재 규칙은 DESIGN §12.8이 가진다.

## 7. Task

1. **`action-states` — 답 뒤 대기를 action별로 나눈다** (~40) — 본 설계 §0·§1·§2·§3·§4, DESIGN §3.1·§3.2·§3.3·§12.8. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: `go test ./core/store -run TestRetroMetrics -count=1` 통과. `RetroWaitEpisodes` 표의 값 배열을 여섯으로 늘리고, 두 줄을 더한다. reply 줄은 needs_input 종료 20, maestro 30–35 reply, prepare 55이고, 기대값은 queue 10 / run 5 / after_answer 0 / after_escalate 20 / after_close 0이다. close goal 줄은 needs_input 종료 20, maestro 30–35 close_goal, 다음 run 없음이고, 기대값은 queue 10 / run 5 / after_answer 0 / after_close 565이다. 기존 모든 줄은 after_close 0으로 그대로 통과한다. 모든 줄에서 여섯 값의 합은 `maestro_wait_min.sum`과 같다. 변경 허용 경로: `core/store/retro_waits.go`, `core/store/contract_retro_metrics_test.go`, `docs/core/design/12-roles.md`. touches: `core/store/retro_waits.go`, `docs/core/design/12-roles.md`. deps: 없음.

   brief — why: reply·close_goal 뒤 시간이 '답 뒤 재시작'에 섞여 723분의 뜻을 알 수 없다. what: answer·retry·grant_budget 뒤만 after_answer로 남고, reply 뒤는 after_escalate로, close_goal 뒤는 새 `maestro_after_close_min.sum`으로 간다. how: `maestroWaitMetrics`의 성공 run 상태 결정과 처음 0으로 두는 이름 목록만 바꾸고, 기존 `add`와 구간 정의를 재사용한다.
