### 17.3 UI 쓰기 동작

**구현 전 (base `core/p2` 2026-10-06).** `task answer`·`task retry`의 본체는 store가 아니라 `cmd/theora/tasks.go`다: `.theora/data/task.lock`(O_EXCL, 프로세스 간) → retry면 `store.DependenciesDone` 조회 → `graph.Next` → answer면 `note` event append → `ApplyTransition`. note와 전이는 별도 호출이며 파일 lock이 둘을 묶는다 (`2dbb082c` 기준). `goal close`(§16.7-5)는 이미 `core/store/goal_close.go`의 `CloseGoal(ctx, goal, reason) (int, error)`가 **단일 트랜잭션**으로 있고 `cmd/theora/tasks.go`가 부른다. `goal update`도 `store.UpdateGoal(ctx, data)` 한 트랜잭션이다. engine은 자기 전이에 `task.lock`을 잡지 않으며 store의 `ApplyTransition`이 트랜잭션 안에서 전이를 다시 검증하므로 다른 프로세스의 쓰기와는 이미 공존한다.

**동작 계층을 store로 내린다.** answer·retry를 `core/store`의 메서드로 옮겨 각각 **SQLite 트랜잭션 하나**로 만들고, 기존 `CloseGoal`·`UpdateGoal`에는 호출자 표시 `by`를 더한다. CLI·UI·§17.5 Maestro(engine 안)가 같은 넷을 부른다. `now`는 store가 `time.Now`로 잡는다 (§3.2의 시계 주입 금지는 engine·agent에만 걸린다. 기존 `CloseGoal`과 같다).

```go
func (s *Store) Answer(ctx, ref graph.TaskRef, text, by string) error        // 새 메서드. needs_input blocked만. operator_answer note + Answer 전이를 한 트랜잭션에
func (s *Store) Retry(ctx, ref graph.TaskRef, by string) error               // 새 메서드. blocked → ready(의존이 남았으면 pending, §4.2), attempt 0. 의존 조회도 같은 트랜잭션 안. operator_action note 포함
func (s *Store) CloseGoal(ctx, goal, reason, by string) (int, error)         // 기존 메서드에 by를 더한다. running Task가 있으면 거부. 바꾼 Task 수
func (s *Store) UpdateGoal(ctx, data []byte, by string) (int, error)        // 기존 메서드에 by를 더한다 (§16.7-3)
```

검증은 지금과 같다 (`graph.Next`가 전이를, store가 트랜잭션 안에서 다시). 빈 답·빈 사유·빈 `by`는 인자 오류다. `by`는 `human` 또는 `maestro`뿐이다. `task.lock`은 트랜잭션이 대신하므로 **지운다**. `cmd/theora/tasks.go`는 인자 처리와 종료 코드만 남는다 (인자 오류 2, 전이 거부·그 밖 1. 지금과 같다).

**요청.** `theora ui`는 GET에 더해 아래 세 경로와 §17.5의 `/task/tell`에 POST를 받는다. 본문은 `application/x-www-form-urlencoded`, 응답은 `text/plain`.

| 경로 | 필드 | 성공 |
| --- | --- | --- |
| `POST /task/answer` | `task`=`<goal>/<task>`, `text` | 200 `ok` |
| `POST /task/retry` | `task` | 200 `ok` |
| `POST /goal/close` | `goal`, `reason` | 200 `closed <n> tasks` |

오류: 인자·형식 오류 400, store가 전이를 거부(blocked가 아님, needs_input이 아님, running Task가 있음, 없는 Task) 409, 그 밖 500. 본문은 오류 문자열 한 줄이다. 쓰기 경로에 GET은 405(`Allow: POST`), 다른 경로에 POST는 지금처럼 405(`Allow: GET`).

**위조 방지.** 기존 Host 검사(§16.1)에 더해, POST에 `Origin` 헤더가 있으면 `http://127.0.0.1:7470` 또는 `http://localhost:7470`이어야 한다. 아니면 403. 브라우저는 POST에 항상 `Origin`을 보내므로 다른 사이트의 form·fetch는 여기서 막힌다 (`Origin: null`도 막힌다). `Origin`이 없는 요청(curl 등 로컬 비브라우저)은 허용한다. 같은 사용자가 CLI로 할 수 있는 일이다. `Content-Type`이 위 형식이 아니면 400. 세션·토큰·쿠키는 두지 않는다. 바인드는 여전히 127.0.0.1만이다. §13의 "`theora ui`는 읽기만 한다"를 "CLI가 하는 answer·retry·goal close·tell 네 동작만 쓴다"로 고친다.

**페이지.** 상태 표는 5초마다 다시 그려지므로(§16.7 관측 5) 입력 폼을 표 밖에 둔다: 표 아래 폼 하나(`task` 입력칸 — 표의 Task id를 누르면 채워진다 —, `text` textarea, `Answer`·`Retry` 버튼)와 `goal`·`reason`·`Close` 폼 하나. 동작 뒤 응답 본문을 폼 옆에 쓰고 즉시 `poll()`한다. 꾸밈 없음. (§17.11-2의 상세 패널이 이 폼을 대체한다. 네 POST 경로와 위조 방지는 그대로다.)

**프로젝트 실행 API (task-execution-parallel §5.2·5.5).** `POST /execution`만 등록된 외부 프로젝트의 실행 선택을 변경할 수 있다. 출처 ID를 본문 `project`로 명시하고 서버 등록 목록에서 해석한다. 다른 외부 POST는 계속 거부한다. 계약 0/실행 저장 형식 미지원은 503이며 활성화하지 않는다. 계약 1의 요청·냉기동·오류 응답은 §17.11-5의 `/execution` 계약을 따른다. Host·Origin 검사와 JSON 객체·64KiB·strict 필드 검증을 그대로 적용하며 `Sec-Fetch-Site`도 same-origin/none만 허용한다. 요청 수락은 실행/중단 완료를 의미하지 않는다.

**동시 `theora run`.** 바뀌는 것이 없다. engine은 tick마다 DB를 다시 읽으므로 answer·retry로 `ready`가 된 Task는 다음 tick에 시작된다 (§17.8이 쓰기 뒤 wake를 보내 그 tick을 바로 당긴다). `running` Task에는 어떤 동작도 전이 표(§4.2)가 거부한다.

**기록.** 사람의 지시는 `events`에 남아야 한다 (§5: events가 유일한 실행 증거다). `Answer`는 지금처럼 `operator_answer` note를 남기고(engine이 읽는다), `Retry`·`CloseGoal`·`UpdateGoal`은 영향받는 각 Task의 가장 최근 run에 `note` `{"operator_action":{"by":<by 인자>,"action":"retry"|"close_goal"|"update_goal","reason"|"changed":..}}`를 같은 트랜잭션 안에서 append한다. `Answer`의 `operator_answer` payload에도 `by`를 더한다 (engine의 `operatorAnswer`는 `Question`·`Answer`만 읽으므로 호환된다). run이 하나도 없는 Task(시작 전)는 note를 받을 곳이 없으므로 `tasks` 행의 변경 자체가 기록이다. `by`는 호출자가 준다 (CLI·UI는 `human`, §17.5 Maestro는 `maestro`). `theora log`는 이 note를 다른 note처럼 보인다. `UpdateGoal`의 `changed`는 변경된 레코드의 새 `title`·`spec`을 `goal`·`task` 객체로 담는다. Goal 레코드 변경은 그 Goal의 모든 Task에 영향을 주며, Task만 바꾸면 바뀐 Task에만 기록한다. 변경 없는 update는 note도 남기지 않는다.

**완료 조건.** `TestStoreAnswerIsOneTransaction`(note 없이 전이만 남는 경우가 없다), `TestStoreCloseGoalRefusesRunning`(기존 동작 유지 + `by` note), `TestStoreWritesRecordBy`(넷 모두 note에 `by`), `TestUIAnswerRetryClosePost`(CLI와 같은 결과·같은 오류 문구), `TestUIRejectsForeignOrigin`(403), `TestUIWriteNeedsPost`(GET → 405), 기존 `TestUIServesStatusLogAndRunState`의 405 단언 유지. 변경 허용 경로: `core/store/`, `cmd/theora/tasks.go`·`ui.go`·`ui.html`·`ui_test.go`·`main.go`, `docs/core/DESIGN.md`(§10, §13, §16.1의 "상태를 바꾸는 경로는 없다"), `docs/core/TASKS.md`. `cmd/theora`는 지금 약 1,015줄이며 tasks.go가 줄고 ui.go가 늘어 1,200 안에 들어야 한다.

