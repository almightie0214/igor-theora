# Maestro 대기를 다섯 구간으로 나눈다 (retro-wait-split)

retro 지표가 사람 기록 없이 풀린 대기(`maestro_wait_min.sum`)를 maestro 차례 대기·maestro 실행·답 뒤 재시작 대기·escalate 뒤 대기·maestro 없음의 다섯 값으로 나눠 보인다. 다섯 값의 합은 기존 합계와 같다.

## 0. 결과

**요청 (retro 카드 R9201.2, issue 808).** 한 기간 동안 사람 메모 없이 풀린 질문 대기가 380.33분(`maestro_wait_min.sum`)이었다. 사람이 답한 대기 41.8분보다 훨씬 크다. 그런데 지금 지표로는 이 시간이 maestro 차례를 기다린 시간인지, maestro 실행 시간인지, 답 뒤 재시작을 기다린 시간인지 구분되지 않는다. 대기를 나눠 보여서 다음 개선 대상을 숫자로 정한다.

**사용자 결정 (코리스).**
- 대기를 줄이는 작업보다 측정을 먼저 한다.
- 카드의 세 구간 대신 다섯 구간으로 나눈다. maestro가 escalate한 뒤 남은 시간(사람 차례)과 maestro가 아예 돌지 않은 시간을 따로 뗀다. 그래야 사람 차례 시간이 재시작 대기에 섞이지 않는다.

**카드와 다르게 정한 것 (설계자 관측).**
- 사람이 재시도 버튼(`operator_action` retry)으로 푼 구간은 이미 사람 대기로 센다(`core/store/retro_metrics.go:190`, 테스트 `core/store/contract_retro_metrics_test.go:97`). 그러므로 카드의 "메모 없이 재시도로 푼 경우"는 380분의 후보가 아니다. Maestro 대기로 들어가는 사람 행동은 tell(`operator_message`)과 update_goal뿐이다(`contract_retro_metrics_test.go:100-101`).
- 카드가 제안한 이름 `maestro_resume_min.sum`은 금지 어휘 `resume`(DESIGN §3.2)을 포함한다. 그래서 `maestro_after_answer_min.sum`으로 부른다.

**결과 (관찰할 상태).** `store.RetroMetrics`는 다음 다섯 값을 0이어도 항상 낸다. 사람 기록이 없는 대기 구간마다 그 구간의 분을 빠짐없이, 겹침 없이 다섯 값 중 하나씩에 나눠 더한다. 따라서 한 구간에서 다섯 값의 합은 그 구간이 `maestro_wait_min.sum`에 더하는 분과 같다. maestro run이 서로 겹쳐도 같은 시각을 두 번 세지 않는다. 기존 `human_waits`·`human_wait_min.sum`·`human_wait_min@<task>`·`maestro_wait_min.sum`의 값과 뜻은 바뀌지 않는다.

| 지표 | 뜻 |
| --- | --- |
| `maestro_queue_min.sum` | 질문으로 멈춘 뒤 첫 maestro run이 시작하기까지의 시간, 그리고 결정 없이 끝난 maestro run(실패·중단) 뒤 다음 maestro run까지의 시간. maestro 차례를 기다린 시간이다. |
| `maestro_run_min.sum` | 구간 안에서 maestro run이 하나라도 실행 중이던 시간. 기간 끝까지 실행 중이면 기간 끝까지 센다. |
| `maestro_after_answer_min.sum` | maestro run이 escalate가 아닌 결정(answer·retry·grant_budget·close_goal·reply)으로 성공한 뒤, 다음 maestro run이나 구간 끝까지의 시간. 답 뒤 Task 재시작을 기다린 시간이다. |
| `maestro_after_escalate_min.sum` | maestro run이 escalate로 성공한 뒤 다음 maestro run이나 구간 끝까지의 시간, 그리고 escalate로 시작한 구간에서 첫 maestro run 전까지의 시간. 사람 차례인데 사람이 Task를 푸는 기록을 남기지 않은 시간이다. |
| `maestro_unanswered_min.sum` | needs_input으로 시작했는데 구간 안에 maestro run이 하나도 없는 구간 전체. |

**확인 방법.**
- 리뷰 전 필수
  - 담당: implementer
  - 환경: attempt worktree
  - 결과: `go test ./core/store -run TestRetroMetrics -count=1` 통과. 엔진의 candidate gate가 affected 패키지로 같은 테스트를 돌리고, 그 기록이 리뷰에 간다.
  - 단언하는 동작: §3 두 표의 줄. 기존 줄(tell·update·maestro·unfinished·parent·사람 기록)과 새 줄(답·escalate·maestro 없음·escalate 시작·실패 뒤 재실행·포함 겹침·부분 겹침·끝 같음·기간 끝 실행 중·parent run)이다.
  - 설계자는 현재 main 028ec1a9에서 같은 명령이 exit 0임을 확인했다. 새 단언은 아직 없다.
- 착륙 뒤 운영 관찰
  - 담당: 코리스
  - 환경: 운영 엔진
  - 시점: 착륙 뒤 첫 retro run
  - 결과: 그 retro run 입력의 Metrics에 다섯 값이 있고, 다섯 값의 합이 `maestro_wait_min.sum`과 0.03분 안에서 같다. 각 값을 소수 둘째 자리에서 반올림하므로(`retro_metrics.go:86-87`) 오차를 둔다.
  - 근거: 그 retro run 기록.

## 1. 부족한 것

1. 대기 구간을 사람과 maestro 두 갈래로만 센다. `core/store/retro_waits.go:28-42`는 구간 안에 사람 기록이 있는지만 본다. 사람 기록이 없으면 구간 전체 분을 `maestro_wait_min.sum` 하나에 더하고, 구간 안 maestro run의 시작·종료·결정은 보지 않는다. 처음에 0으로 두는 지표 이름도 셋뿐이다(`retro_waits.go:17-19`).
2. 테스트가 세 값만 단언한다. `core/store/contract_retro_metrics_test.go:91-144`의 `checkRetroWaitEpisodes` 표는 사람 기록 종류·parent·기간 끝만 다룬다. maestro가 답한 경우, maestro 없는 구간, escalate로 시작한 구간, 결정 없이 끝난 maestro run, 서로 겹친 maestro run을 구분하는 줄이 없다.
3. DESIGN §12.8 운영 지표 표의 "사람/Maestro 대기" 행(`docs/core/design/12-roles.md:159`)이 두 갈래만 적는다.

**재사용할 기존 동작 (관측).**
- 구간 정의: `waitEpisodes`(`retro_waits.go:60-103`)가 대기 구간을 만든다.
  - 시작: needs_input 실패로 끝난 run, 또는 parent가 아닌 maestro escalate로 끝난 run.
  - 끝: 같은 Task의 다음 비-maestro run 시작. 없으면 until.
  - 열린 구간 안의 escalate는 같은 구간으로 합친다(`:85-91`).
  - 이 Goal은 구간 정의를 바꾸지 않는다.
- 필요한 이력은 이미 읽혀 있다. 새 질의나 표가 필요 없다.
  - Task의 모든 run: `retroTask.runs`(`retro_metrics.go:134-135`)
  - run 결과 action: `retroHistory.results`(`:136-142`)
  - parent 트리거 run: `retroHistory.parents`(`:187-189`)
- 테스트 도구 `retroRunRow`(`contract_retro_metrics_test.go:386-408`)는 Status를 비우면 succeeded로, FinishedAt을 비우면 running이 아닌 한 시작 시각으로 넣는다. 기간은 `retroRead`(`:430-436`)의 0–600분이다.
- 엔진은 진행 중인 Maestro가 없을 때만 하나를 연다(`docs/core/design/12-roles.md:75`). 다만 지표 계산은 이 가정에 기대지 않는다. §2-2의 커서 규칙으로 겹친 시간을 한 번만 센다.
- maestro 종료 결정은 answer·grant_budget·retry·close_goal·reply·escalate다(`core/agent/maestro.go:21`).

## 2. 흐름

`waitMetrics`(`retro_waits.go:16`)는 사람 기록이 없는 구간을 `maestro_wait_min.sum`에 더한다. 바로 그 자리에서 같은 구간을 다섯 값으로 나눠 함께 더한다. 사람 기록이 있는 구간은 지금처럼 human 값에만 더하고 다섯 값에는 더하지 않는다. 다섯 이름은 기존 세 이름과 함께 0으로 초기화한다.

구간 [S, E]를 나누는 방법:

1. **구간 maestro run을 고른다.** 같은 Task의 Stage `maestro` run 중 다음 두 조건을 모두 만족하는 run이다.
   - parent 트리거가 아니다(`h.parents`에 없다).
   - 실행 시간 [시작, 종료]가 열린 구간 (S, E)와 겹친다. 실행 중인 run의 종료는 until로 본다.

   고른 run은 시작 순(같으면 id 순)으로 보고, 실행 시간을 [S, E]로 잘라 [a, b]로 쓴다.
   parent 트리거 run은 부모 프로세스가 엔진 실패를 한 번 묻는 run이고, Task 질문에 답하는 run이 아니다(DESIGN §12 Maestro, `12-roles.md:75`). 그래서 나눔에 쓰지 않으며, 그 시간은 앞뒤 상태의 값으로 들어간다.
   구간을 시작한 escalate run은 S에서 끝나므로 (S, E)와 겹치지 않는다. 구간 안에서 합쳐진 escalate run은 구간 maestro run이다.

2. **커서로 나눈다.** 커서 c는 "이미 어느 값에 더한 시간의 끝"이다. c를 S에 두고, 직전 상태는 3의 처음 상태로 둔다. run [a, b]마다 차례로 다음을 한다.
   - a > c이면 [c, a]를 직전 상태의 값에 더하고 c를 a로 옮긴다.
   - b > c이면 [c, b]를 `maestro_run_min.sum`에 더하고 c를 b로 옮긴다. 직전 상태는 이 run의 결과로 바꾼다.
   - b ≤ c이면, 즉 앞 run의 실행 시간 안에 완전히 들어간 run이면 아무 값도 더하지 않고 직전 상태도 바꾸지 않는다.

   모든 run을 본 뒤 c < E이면 [c, E]를 직전 상태의 값에 더한다.

   불변식:
   - c는 줄지 않는다. 그래서 [S, E]의 각 시각은 정확히 한 값에 한 번만 더해진다.
   - 직전 상태는 c까지 실행 시간을 마지막으로 늘린 run, 즉 끝이 가장 늦은 run의 결과다. 끝이 같은 run이 여럿이면 먼저 처리된 run(시작이 이르고, 같으면 id가 작은 run)이다. 포함된 run이나 끝이 같은 뒤 run은 이미 셈한 시간을 다시 더하지 않고, 상태도 바꾸지 않는다.

3. **직전 상태와 그 값.**
   - 처음, 구간 maestro run을 보기 전:
     - 구간이 escalate로 시작했으면(구간의 첫 멈춤 run이 maestro escalate) after_escalate.
     - needs_input으로 시작했으면, 구간 maestro run이 하나라도 있을 때 queue, 하나도 없을 때 unanswered.
   - status가 succeeded이고 result.action이 escalate인 run 뒤: after_escalate.
   - status가 succeeded이고 그 밖의 action인 run 뒤: after_answer.
   - succeeded가 아닌 run(failed·interrupted·실행 중) 뒤: queue. 실행 중인 run은 잘린 b가 E이므로 그 뒤 시간이 없다.

4. **합계를 지킨다.** 2의 불변식에 따라, 나눈 값의 합은 `nonnegativeMinutes(E, S)`(`core/store/retro_tasks.go:141`)와 같다. 각 조각도 `nonnegativeMinutes`로 계산해 음수 시간을 만들지 않는다.

5. **근거 Runs를 붙인다.** 0분보다 크게 더한 값에만 근거 id를 붙인다. 근거는 그 구간의 기존 근거 id(멈춘 run·합친 escalate·다음 run)와 구간 maestro run id다. 정렬·중복 제거·20개 상한은 지금처럼 `RetroMetrics`(`retro_metrics.go:86-94`)가 한다.

retro packet의 Metrics JSON은 `RetroMetrics` 값을 그대로 싣는다(DESIGN §12.8 packet). 그래서 다섯 값은 따로 바꾸지 않아도 retro 입력에 들어간다. 콘솔과 카드 형식은 바뀌지 않는다.

## 3. 검사

`TestRetroMetrics`의 `RetroWaitEpisodes` 시나리오(`contract_retro_metrics_test.go:91`)에 다섯 값 단언과 표 줄을 더한다. 같은 계약 RetroMetrics의 입력 표에 넣는다(DESIGN §3.3).

모든 기대값은 표의 구간 [S, E]에 §2 절차를 적용해 계산한 조각이다. 각 줄의 조각 합은 E−S이고, 이것이 그 줄의 `maestro_wait_min.sum`이다. 분은 `retroAt` 기준이고 기간은 0–600이다. 모든 줄에서 다섯 값의 합이 `maestro_wait_min.sum`과 같음도 단언한다. 적지 않은 값은 0이다.

**기존 줄.** 입력은 바꾸지 않는다(`contract_retro_metrics_test.go:107-124`). implement 10–20 needs_input, maestro 30–40 escalate(succeeded), 사람 기록 줄·tell·update·maestro 줄은 prepare 80, unfinished 줄은 다음 run 없음이다. 기존 단언(`:126-141`)은 그대로 통과해야 한다.

| 줄 | 구간 [S, E] | 기대 (조각) |
| --- | --- | --- |
| tell·update·maestro | [20, 80], 60분 | queue 10 (20–30) / run 10 (30–40) / after_escalate 40 (40–80), 합 60 |
| unfinished | [20, 600], 580분 | queue 10 (20–30) / run 10 (30–40) / after_escalate 560 (40–600), 합 580 |
| parent | 구간 없음. needs_input run이 없고 parent escalate는 멈춤이 아니다 | 다섯 값 모두 0, 합 0 |
| 사람 기록(answer·retry·budget·lines) | [20, 80], 사람 기록 있음 | 다섯 값 모두 0, 합은 `maestro_wait_min.sum` 0과 같음 |

**새 줄.**

| 줄 | 이력 | 구간 [S, E] | 기대 (조각) |
| --- | --- | --- | --- |
| 답 | needs_input 종료 20, maestro 30–35 answer, prepare 55 | [20, 55], 35분 | queue 10 (20–30) / run 5 (30–35) / after_answer 20 (35–55), 합 35. `maestro_run_min.sum` Runs에 그 maestro run id |
| escalate | 위와 같되 maestro가 escalate | [20, 55], 35분. 35의 escalate는 같은 구간으로 합친다 | queue 10 / run 5 / after_escalate 20 (35–55), 합 35 |
| maestro 없음 | needs_input 종료 20, prepare 80 | [20, 80], 60분 | unanswered 60, 합 60 |
| escalate 시작 | needs_input 없음, maestro 30–40 escalate, maestro 60–65 answer, prepare 80 | [40, 80], 40분 | after_escalate 20 (40–60) / run 5 (60–65) / after_answer 15 (65–80), 합 40 |
| 실패 뒤 재실행 | needs_input 종료 20, maestro 30–35 failed, maestro 45–50 answer, prepare 60 | [20, 60], 40분 | queue 20 (20–30, 35–45) / run 10 (30–35, 45–50) / after_answer 10 (50–60), 합 40 |
| 포함 겹침 | needs_input 종료 20, maestro A 30–60 answer, maestro B 40–50 failed, prepare 80 | [20, 80], 60분 | queue 10 (20–30) / run 30 (30–60) / after_answer 20 (60–80), 합 60 |
| 부분 겹침 | needs_input 종료 20, maestro A 30–50 answer, maestro B 40–60 escalate, prepare 80 | [20, 80], 60분 | queue 10 (20–30) / run 30 (30–60) / after_escalate 20 (60–80), 합 60 |
| 끝 같음 | needs_input 종료 20, maestro A 30–50 answer, maestro B 40–50 escalate, prepare 80 | [20, 80], 60분 | queue 10 (20–30) / run 20 (30–50) / after_answer 30 (50–80), 합 60 |
| 기간 끝 실행 중 | needs_input 종료 20, maestro 590부터 running, 다음 run 없음 | [20, 600], 580분 | queue 570 (20–590) / run 10 (590–600), 합 580 |
| parent run | needs_input 종료 20, parent 트리거 maestro 30–40, prepare 80 | [20, 80], 60분 | unanswered 60, 합 60 |

요구 동작이 빠지면 각 줄이 실패한다.
- 나눔이 없으면 다섯 값이 없다.
- 직전 상태 규칙을 바꾸면 답·escalate·실패 줄의 값이 바뀐다.
- 커서가 뒤로 가면 포함 겹침 줄이 queue 40 / run 30, 합 70이 된다.
- 포함된 run이 상태를 바꾸면 포함 겹침 줄이 after_answer 대신 queue로 간다.
- 끝이 같은 뒤 run이 상태를 바꾸면 끝 같음 줄이 after_escalate로 간다.
- parent run을 maestro 실행으로 세면 parent run 줄이 run 10이 된다.
- 기간 끝에서 자르지 않거나 구간 끝을 잘못 쓰면 unfinished·기간 끝 실행 중 줄의 합이 580과 달라진다.

## 4. 하지 않는 것

1. 대기 시간 자체를 줄이는 일(maestro 동시 실행, 답 뒤 재시작 우선순위, 슬롯 배정 변경). 다음 retro에서 큰 구간을 확인한 뒤 따로 정한다.
2. 대기 구간 정의(`waitEpisodes`)와 사람 기록 판정(`readNotes`) 변경.
3. 콘솔 retro 화면·retro 카드 형식·retro 역할 계약 변경. 다섯 값은 기존 Metrics JSON으로만 나간다.
4. Task별(`@<goal>/<task>`) 구간 값과 분포(p50·max). 합계만 낸다.
5. 지난 기간 값 다시 계산하기. 지표는 조회할 때 계산하므로 따로 옮길 데이터가 없다.

## 5. Task

1. **`wait-segments` — Maestro 대기를 다섯 구간으로 나눈다** (약 170줄) — 본 설계 §0·§2·§3, DESIGN §3.1·§3.2·§3.3·§12.8. 부족한 것: 1-1, 1-2, 1-3. 완료 조건 테스트: `go test ./core/store -run TestRetroMetrics -count=1` 통과. `RetroWaitEpisodes` 표는 두 가지를 단언한다. (가) §3 두 표의 모든 줄의 다섯 값. 기존 줄은 tell·update·maestro(queue 10 / run 10 / after_escalate 40)·unfinished(queue 10 / run 10 / after_escalate 560)·parent·사람 기록(모두 0)이고, 새 줄은 답·escalate·maestro 없음·escalate 시작·실패 뒤 재실행·포함 겹침·부분 겹침·끝 같음·기간 끝 실행 중·parent run이다. (나) 각 줄에서 다섯 값의 합이 `maestro_wait_min.sum`과 같다는 것. 변경 허용 경로: `core/store/retro_waits.go`, `core/store/contract_retro_metrics_test.go`, `docs/core/design/12-roles.md`. touches: `core/store/retro_waits.go`, `docs/core/design/12-roles.md`. deps: 없음.

   brief — 왜: 사람 없이 풀린 대기 380분이 합계 하나로만 보인다. 그래서 retro가 maestro 슬롯·실행·재시작·사람 차례 중 어디가 큰지 말할 수 없다. 무엇을: 사람 기록 없는 구간마다 구간 maestro run의 시각과 결정에 따라 분을 다섯 값에 나눠 더한다. 겹친 run의 시간은 한 번만 센다. DESIGN §12.8 표 행은 다섯 값의 정의로 고쳐 쓴다. 어떻게: 기존 `waitEpisodes` 구간과 `retroHistory`의 runs·results·parents를 그대로 쓴다. `waitMetrics`의 maestro 분기에서, 뒤로 가지 않는 커서로 구간을 한 번 훑으며 나눈다. 새 질의·표·설정은 없다.
