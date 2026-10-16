# Task 실행 제어와 계약 0 실행 상태 기록 (run-control)

## 현재 실행 계약 (task-execution-parallel)

현재 정본은 [task-execution-parallel §§2~6](task-execution-parallel.md)이다. 모든 준비가 끝난 지원 부모의 수동 냉기동만 자식과 같은 run.lock 배타 확인·지원 검사·일관된 백업 뒤 계약 0→1을 원자적으로 전환한다. 구 부모 아래 자동 자식 교체는 마지막 리뷰까지 계약 0을 유지한다. 자식·남은 runtime/next는 활성화 권한이 아니다.

계약 1의 `start/stop [goal[/task]]`는 프로젝트 전체/Goal/Task의 요청 시점 범위를 다룬다. 시작은 필요한 미완료 선행을 포함하며 종료는 지정 범위만 즉시 취소·정리 요청한다. worker 종료·임시 자료 정리 뒤 paused이며 attempt·worktree·대화·기록을 유지한다. 이미 확인된 병합은 done을 유지한다. 종료 응답은 접수이지 완료가 아니다. 일반 Task 순서는 최초 Goal 시작 요청 순서, 같은 Goal의 Task 등록순이고 슬롯·touches·의존 조건을 지킨다. 비교 전용 제어·비-Task 역할은 일반 프로젝트 종료와 분리한다.

수동 냉기동은 선택·자동시작을 비우고 기존 작업을 대기시킨다. --start만 초기화 뒤 별도 전체 시작이며 --until·stop --now는 제거 안내와 exit 2다. 등록은 현재 선택을 넓히지 않고 auto ON은 이후 새 일반 Task만 선택한다. 전체 종료는 auto OFF를 함께 저장한다. 자동 자식 교체는 선택·paused·순서·세대를 유지한다. 계약 1 새 자식 실패에는 이전 바이너리로 자동 fallback하지 않는다. 구 /run/control·/engine/start는 계약 1에서 DB 쓰기·기동 전 409와 /execution 안내로 거부한다.

## 계약 0 기록

아래 §0~이후는 전환 전 기존 부모 아래에서만 유지하는 mode/target·여기까지·drain·긴급종료 계약의 기록이다. 계약 1에 적용하지 않는다.

## 0. 관측 (2026-10-12)

**사용자 요청.** "무조건 시작이 아니라, auto relay처럼 기본은 '정지' 상태고 '시작', '여기까지', '종료', '긴급종료'를 넣었으면 좋겠어. 자세한 건 auto relay를 확인해봐."

**auto-relay (`I:\project\auto-relay`, 읽기만).**

- M112 긴급 정지 (`docs/design/M112-EMERGENCY-STOP.md`): 순서가 고정이다 — auto loop OFF를 persist → `stop_requested` → 실행 세션 tree-kill. 웹 버튼은 600 ms 길게 누르기(hold-to-activate)이며 확인 모달은 없다. 킬된 세션은 기존 실패 경로로 흐르고, 새 종료 상태 기계는 만들지 않는다.
- M214 (`M214-RAIL-PRESS-GRAMMAR.md`): 짧게 누르기는 안전한 기본 동작, 길게 600 ms는 강한 동작이다. 긴급 정지 hold만 danger 색을 쓰고, 의미는 aria·title 텍스트로도 전한다.
- M259·M294·M317 (`M294-TASKS-RUN-UP-TO-HERE-REDESIGN.md`): 큐는 한 줄 순서다. non-done Task 행마다 `여기까지 실행` 버튼(1-click)이 있고, 그 행까지의 **pending 구간 전체**가 실행 범위다 (M294 확정 UX 2: hover하면 그 행까지의 구간이 미리보기 띠로 보인다). idle이면 거기까지 실행을 시작하고, 실행 중이면 정지선만 다시 정한다. 해제는 Loop ▶ 하나다 (눌린 버튼을 다시 눌러 끄는 토글은 기각). 정지선 Task가 끝나면 멈추고, 정지선 id가 사라지면 그 경계에서 멈춘다(fail-safe).
- `Stop after current`(M201): 지금 것을 끝내고 멈춘다. 취소할 수 있다.

**Theora 지금 (main f9627acb).**

- **엔진 시작이 곧 실행이다.** `Engine.Run`은 `Reset` 뒤 tick마다 `admit`을 한다 (`core/engine/scheduler.go:265-291`).
  - `admit`은 `canStart()`(`provider.go:165`, 인증 멈춤·backoff만 본다)가 참이면 brief·Maestro를 시작한다.
  - 이어서 `startContinued`로 `Reset`이 남긴 이어 가기를 슬롯과 무관하게 모두 띄운다 (`scheduler.go:73`, `:193-201`).
  - 그다음 `slots = max_parallel_tasks - len(RunningTasks)`만큼 `graph.Startable`을 시작한다 (`scheduler.go:74-83`). store의 `running` Task는 실제로 돌고 있지 않아도 슬롯과 touches를 차지한다 (`core/graph/ready.go:46-58`).
  - curator(`curator.go:33`)와 Goal review(`goal_review.go:48`)도 같은 `canStart()`로 시작한다. 설계 발행(`syncGoalDesigns`, `scheduler.go:37`)은 조건 없이 tick마다 돈다.
- **정지 개념은 엔진이 스스로 거는 것뿐이다.** 인증 멈춤(`authPaused`), provider backoff(`startAfter`), 재빌드 교체 대기(`e.switching`)다. 사람이 거는 실행 상태는 없다. `run.state`는 "no engine decision reads run.state"인 관측 파일이다 (`run_state.go:34`).
- **콘솔의 `엔진 시작`·`엔진 정지`는 프로세스 수명 버튼이다** (`cmd/theora/console_lifecycle.go:24-42`, 화면 `console.js:126-131`).
  - 시작은 UI 실행 파일로 `run --project`를 띄우고, 띄우자마자 Task가 돈다.
  - 정지는 `.theora/runtime/stop` 파일을 쓴다. 자식은 wake·tick마다 이 파일을 보고 실행 ctx를 취소한다 (`child_signals.go:60`).
  - `Engine.stop`은 job·brief·Maestro·curator·Goal review를 취소하고 30 s 기다린다. `interrupted`는 Task를 `running`으로 남긴다 (`scheduler.go:240`, `:293-341`). 자식이 exit 0이면 부모도 끝난다 (`parent.go:115-127`).
  - 다음 `Reset`은 열린 run을 `interrupted`로 닫고 같은 attempt·worktree로 잇는다 (`reset.go:32-66`, DESIGN §4.6·§17.2·§17.22).
- **자식 교체는 이미 있다.** 자식이 `runtime/next`에 바이너리 경로를 쓰고 exit 3이면 옛 부모도 그 바이너리로 자식을 다시 띄운다 (`parent.go:97-103`, `runChild` `parent.go:282-293`, 경로는 `.theora/runtime` 안이어야 함 `gate.BinaryWithin`). 재빌드 교체(§17.10)가 이 길이다. 부모는 핫 교체되지 않는다. §17.11 결정 12는 부모에 대기 상태·`start` 파일·`theora stop`을 두는 안을 기각했다 (`17-11-console.md:29`).
- **보드 순서.** 콘솔 보드는 Task를 상태 묶음(blocked·running·ready·pending) 안에서 snapshot 순서, 즉 store의 `ORDER BY goal_id,id`(Goal id 알파벳순)로 그린다 (`console.js:170-185`, `core/store/tasks.go:151`). 행에 보이는 번호는 등록 순서인 `T-<seq>`이다 (`views.js:123-126`, `tasks.seq`는 `goal add` 때 `MAX(seq)+1`, `core/store/tasks.go:46-47`). 운영 DB(2026-10-12)의 Task 286개는 모두 seq가 있다. done이 아닌 35개 중 blocked 27개는 모두 `closed: `이고, 나머지 8개(running 2, pending 6)는 seq 279–286이다.
- Telegram은 `/status`·`/help`와 질문 답장, 그 밖의 텍스트를 브리핑 요청으로 받는다 (`cmd/theora/telegram_poll.go:118-130`).
- 사용자 원칙: 실패 뒤에도 worktree를 지우지 않고 같은 attempt를 잇는다 (§17.16·§17.22). 엔진 판정은 측정한 고정 규칙으로 하며 매 호출 LLM 판단을 넣지 않는다.

## 1. 실행 상태 (`run_control` 표)

```sql
CREATE TABLE IF NOT EXISTS run_control (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  mode TEXT NOT NULL CHECK (mode IN ('stopped','running','until','draining')),
  target TEXT NOT NULL DEFAULT '');
```

| mode | 화면 이름 | 뜻 |
| --- | --- | --- |
| `stopped` | 정지 | 새 일을 시작하지 않고, 중단된 attempt도 잇지 않는다 |
| `running` | 실행 중 | 지금과 같다 |
| `until` | 여기까지 실행 중 | 2-2의 범위 안 Task만 시작하고 잇는다. 범위가 비면 `draining`으로 간다 |
| `draining` | 종료 중 | 새 attempt를 시작하지 않는다. `running` 상태의 Task는 범위와 상관없이 모두 같은 attempt로 끝까지 간다. 남은 것이 없으면 `stopped`으로 간다 |

**target.**
- `until`에서는 필수다. 값은 `<goal>/<task>`(Task 줄) 또는 `<goal>`(Goal 줄)이다.
- `stopped`·`running`·`draining`에서는 비어 있다.

**행이 없으면 `running`으로 읽는다.** 이 Goal 이전과 같은 동작이다. 엔진 테스트 fixture는 행을 쓰지 않으므로 지금 테스트가 그대로 돈다. "기본 정지"는 행의 부재가 아니라 부모가 새로 시작할 때 쓰는 값이다 (4절).

**`core/store/run_control.go`.**
- `type RunControl struct { Mode, Target string }`와 mode 상수 넷.
- `RunControl(ctx) (RunControl, error)`.
- `SetRunControl(ctx, c RunControl, from *RunControl) (bool, error)`: `from`이 nil이면 무조건 upsert한다. nil이 아니면 저장된 **(mode, target) 둘 다**가 `*from`과 같을 때만 바꾸고, 아니면 `false, nil`이다. 행이 없으면 `{running, ""}`과 비교한다.
  - 이 compare-and-set은 엔진의 자동 전이(2-4)가 그사이 사람이 바꾼 값을 덮지 않게 한다. 예: 엔진이 `until A`를 읽은 뒤 사람이 `until B`로 바꾸면, A의 완료 전이는 `false`가 된다.
- **검증.** 검증과 쓰기는 한 트랜잭션이다.
  - mode가 넷 중 하나가 아니거나 target 규칙(위)에 어긋나면 일반 오류다.
  - `until` 쓰기에서 target의 Goal·Task가 없으면 `ErrControlTargetUnknown`이다.
  - 같은 쓰기에서 2-2의 범위가 이미 비어 있으면 `ErrControlTargetDone`이다.

**문서.** DESIGN §5 schema 블록에 표를 넣고(`TestSchemaMatchesDesign`), 설명 한 줄 "`run_control`은 사람이 정한 실행 상태 한 행이다 (run-control 1절)"을 더한다. §3.1 `sqlite_tables` 10 → 11.

## 2. 엔진 (`core/engine`)

1. **매 tick 읽기.** `Tick`이 완료 수집 뒤, `e.stopping` 확인 다음에 `readControl`을 부른다. `readControl`은 store의 행을 읽어 이번 tick의 규칙 `e.ctl`을 정한다. target이 있으면 `e.graph`의 Task·edge로 범위를 계산한다. 규칙은 그 tick 안에서 바뀌지 않는다.

2. **범위 = 등록 순서의 경계까지 (auto-relay의 구간).**
   - **순서의 정본은 Task 번호 `T-<seq>`(등록 순서)다.** 보드 행에 보이는 번호와 같다. 6절에서 보드도 상태 묶음 안을 seq 순으로 그린다.
   - **경계 seq.** target이 Task이면 그 Task의 seq다. Goal이면 그 Goal Task 중 가장 큰 seq이며, 보통 마지막 `goal-review`다.
   - **범위.** `core/graph`의 순수 함수 `UpTo(tasks []Task, edges []Edge, boundary int) []TaskRef`가 계산한다. 경계 이하 seq의 **끝나지 않은** Task 전부에, edge를 거꾸로 따라간 끝나지 않은 선행 Task 전부(같은 Goal deps와 §17.47 cross-goal deps의 `FromGoal`, seq와 무관)를 더해 중복 없이 돌려준다.
   - **끝남**은 `done`이거나 닫힘(`blocked` + `closed: `)이다.
   - 예: 서로 독립인 A(T-1)·B(T-2)·C(T-3)에서 B에 줄을 두면 A와 B가 돌고 C는 돌지 않는다.
   - 줄을 둔 뒤 등록된 Goal은 seq가 더 커서 범위 밖이다. 같은 range 안의 시작 순서는 지금의 admission 순서 그대로다.

   실행 범위가 비교 쌍의 ready arm 일부만 덮으면 그 쌍은 시작하지 않는다 (범위를 넓히거나 한쪽만 시작하지 않는다).

3. **mode별 허용과 슬롯.**

   | | 새 attempt | 이어 가기 (`continued`) | Goal review 시작 | Maestro·curator 시작, 설계 발행 | brief |
   | --- | --- | --- | --- | --- | --- |
   | `running` | 예 | 예 | 예 | 예 | 예 |
   | `until` | 범위 안만 | 범위 안만 | 범위 안만 | 예 | 예 |
   | `draining` | 아니오 | 예 (범위와 상관없이 모두) | 아니오 | 아니오 | 예 |
   | `stopped` | 아니오 | 아니오 | 아니오 | 아니오 | 예 |

   Goal 종료(goal-order 2-2)는 그 Goal의 새 attempt·Goal review만 막는다.

   - **슬롯 (지적 4).** 지금은 `RunningTasks` 전부가 슬롯·touches를 차지한다. 그래서 정지·범위 밖으로 잇지 않는 `running` Task(이하 **멈춘 attempt**: `e.continued`에 있고 `e.active`에 없음)가 실제로 돌지 않는데도 범위 안 Task의 슬롯을 영원히 막는다.
     - 바꾼 뒤의 **점유**는 `RunningTasks`에서 멈춘 attempt를 뺀 것이다.
     - `admit`은 허용된 이어 가기를 앞에, 허용된 새 attempt를 뒤에 두고, 한 번의 `graph.Startable(후보, 점유, shared_paths)`와 `slots = max_parallel_tasks - len(점유)`로 고른다. 이어 가기면 `launch(e.continued[key])`, 새 것이면 `start`다.
     - `startContinued`는 이 루프로 합친다. 그래서 재시작 뒤 이어 가기도 슬롯·touches를 지킨다. 지금은 `max_parallel_tasks`를 낮춘 채 재시작하면 넘칠 수 있다.
   - **draining의 이어 가기.** `draining`에서 이어 가기를 허용하는 이유: 종료 중 재빌드 교체·자식 재시도가 진행 중 attempt를 끊으면, 새 자식이 그 attempt를 마저 끝내야 "진행 중인 것은 끝까지"가 지켜진다.
     - **범위와 상관없이 모두 잇는다 (새로 저장하는 상태 없음).** 종료의 사용자 의미는 "진행 중인 것은 끝내고 새것은 시작하지 않는다"이고, 사용자에게 진행 중인 것은 보드의 `Running` 묶음, 즉 store의 `running` Task 전부다. 자식 교체는 `e.active`를 모두 `e.continued`로 바꾸므로, "교체 전에 실제로 돌던 것"과 "전에 멈춰 둔 것"을 가르려면 attempt마다 표시를 저장해야 한다. 이 규칙은 그 저장 없이 리뷰 r2의 경우를 푼다: A(T1)·C(T3)가 돌 때 B(T2)에 줄을 두고 종료한 뒤 자식이 교체되면, 범위 밖 C도 같은 attempt로 끝난 뒤에야 `stopped`이 된다.
     - **받아들이는 것.** 긴급종료로 멈춘 범위 밖 attempt(보드에 `Running`·"멈춤 · 시작하면 이어 감"으로 보이는 행)도 종료 중에는 이어진다. 근거: 종료는 정지가 아니라 실행 중·여기까지에서만 누르는 버튼이다. 그 시점에 이 행은 화면에 `Running`으로 보이므로 "진행 중인 것"에 든다. 다시 멈추려면 긴급종료를 쓴다.
     - `until` 중 자식 교체로 끊긴 범위 밖 attempt는 `until` 동안 멈춰 있다가, 줄 도달로 `draining`이 되면 이어져 끝난다. 그래서 2-5의 "끝까지 간다"는 지켜지고, 늦어질 수 있을 뿐이다.
   - **stopped.** `stopped`에서는 잇지 않는다. 긴급종료(3절)나 새 시작(4절) 뒤 `running`으로 남은 Task는 `시작`(또는 그 Task를 포함하는 `여기까지`) 때 같은 attempt·worktree로 이어진다.
   - **mode와 무관한 것.** brief는 사용자가 Telegram에서 직접 요청한 읽기 run이므로 모든 mode에서 돈다. Goal review 결과의 적용(pass → done), `pending → ready` 전이, 완료 수집, 로컬 main 전진, 재빌드 확인·교체(§17.10)도 mode와 무관하다. 교체로 생긴 새 자식은 같은 행을 읽는다.

4. **자동 전이.** 같은 `readControl`에서 고정 규칙으로 한다.
   - (a) `until`인데 범위가 비었거나, target이 없어졌으면(fail-safe) `draining`(target 비움)으로 간다.
   - (b) `draining`이고 다음이 모두 참이면 `stopped`으로 간다.
     - 진행 중 attempt(`e.active`)가 없다.
     - 이어 갈 attempt(`e.continued`에 있고 `e.active`에 없음)가 없다.
     - Maestro·curator·Goal review가 없다.
     - brief와 재빌드는 세지 않는다.
   - (a) 뒤 바로 (b)를 확인한다.
   - 쓰기는 `SetRunControl(…, from=&읽은 (mode,target))`이다. `false`면(그사이 사람이 바꿈) 이번 tick은 읽은 값으로 끝내고 다음 tick이 다시 읽는다.
   - 바뀌면 INFO `run control`(`mode`, `reason` = `until reached`·`until target missing`·`drained`)을 남긴다.
   - 재시작 직후 `Reset`이 `continued`를 채운 첫 tick에서도 (b)는 그 이어 가기를 남은 일로 센다. 그래서 종료 중 교체가 일어나도 그 attempt가 끝난 뒤에야 `stopped`이 된다.

5. **줄을 다시 정할 때.** 실행 중에 줄을 정하거나 옮겨도 범위 밖의 진행 중 attempt(`e.active`)는 끊지 않고 끝까지 간다 (자식 교체로 끊기면 3의 규칙대로 `draining`에서 끝난다). 그 attempt가 실패해 Task가 ready로 돌아가면 다시 시작하지 않는다. auto-relay의 "현재 wave 뒤로 clamp"와 같은 효과다.

6. **종료의 단위는 attempt다.** 진행 중 attempt는 fix round·충돌 round·병합 tree gate round를 포함해 병합되거나 실패할 때까지 간다 (수십 분이 걸릴 수 있다). 바로 멈추려면 긴급종료를 쓴다. 긴급종료도 worktree와 implement 대화를 잃지 않는다.

7. **검사 단위.**
   - 순수 판정 `controlPlan(c store.RunControl, tasks []graph.Task, edges []graph.Edge, busy controlBusy) (control, string)`을 떼어 fixture 없이 검사한다.
     - 입력 `busy`는 active 수, 허용된 이어 가기 수, 부수 run 유무다.
     - 반환은 이번 tick 규칙(허용 판정 함수와 범위 집합)과 바꿀 mode(없으면 `""`)다.
   - 슬롯 계산은 `admit` 안이다. Tick 연결은 fixture 테스트로 확인한다.

8. **문서.** §4.5의 tick 순서 문장에 "실행 상태 확인(run-control 2절)"을 완료 수집 다음에 넣고, "점유 = running Task에서 멈춘 attempt를 뺀 것, 이어 가기도 슬롯·touches로 고른다"를 더한다. §4.6 끝에 "이어 가는 Task는 실행 상태가 허락하고 슬롯이 있을 때 시작한다 (run-control 2-3)"를 더한다.

## 3. 긴급종료 (`halt`)

auto-relay M112처럼 "정지 저장 → 진행 중 세션 끊기 → 기존 경로가 뒤처리"다. 두 안을 비교해 작은 쪽을 고른다.

| | (가) 자식이 스스로 교체 (채택) | (나) 자식 프로세스 트리 kill |
| --- | --- | --- |
| 끊는 방법 | 자식이 `halt` 파일을 보고 지운 뒤 지금의 `Engine.stop`으로 취소한다 (열린 run `interrupted`, 30 s) | UI·CLI가 run.lock의 자식 pid를 트리째 kill한다 |
| 다시 띄우는 것 | 자식이 `runtime/next`에 자기 실행 파일을 쓰고 exit 3. **옛 부모도** 재빌드 교체와 같은 길로 다시 띄운다 | 부모의 실패 재시도: 10 s 대기, 10분에 3번이면 부모 Maestro 질의 |
| 부모 변경 | 없음 | 없음 (단 실패로 세어 Maestro 질의가 섞인다) |
| 새 코드 | `child_signals.go` 약 10줄 | 플랫폼별 트리 kill(`taskkill /T` 등). §3.2 플랫폼 분기와 부딪힌다 |
| 뒤처리 | 지금의 엔진 정지와 같다 (graceful) | crash와 같다. git 실행 중 kill이면 worktree `index.lock`이 남을 수 있다 |

(가)를 쓴다. 순서는 아래와 같다.

1. **요청 쪽** (콘솔·CLI·Telegram, 5·6절).
   - 엔진 자식이 살아 있는지 본다. 꺼져 있으면 409 또는 exit 1이다.
   - 행을 `stopped`(target 비움)로 쓴다. 새 자식이 바로 정지 상태로 뜨게 먼저 쓴다 (M112의 "OFF persist 먼저").
   - `.theora/runtime/halt` 파일을 만든다.
   - wake를 보낸다.
   - 응답에 요청 시점 자식 pid(`child`)를 담는다.
2. **자식의 `childSignals.check`.** `halt`가 있으면 **파일을 지우고**(소비 = 받았다는 표시) `halted`를 기록한 뒤 실행 ctx를 취소한다. 이후는 `Engine.stop` 그대로다: 진행 중 implement·gate·review·merge job과 Maestro·curator·Goal review·brief의 provider 요청·도구·gate 프로세스를 취소하고, 30 s 안에 마지막 tick을 한다.
3. **자식의 종료.** `serveChild`는 `halted`이면 `&engine.ErrRestartInto{Binary: <os.Executable>}`을 돌려준다. stop 상한 초과 오류가 같이 있어도 돌려준다. `runChild`는 지금처럼 `runtime/next`를 쓰고 exit 3이다.
   - 실행 파일이 `.theora/runtime` 밖이면 부모의 `nextChildBinary`가 거부해 부모가 끝난다. 그래서 그 경우 자식은 WARN `halt binary outside runtime` 뒤 exit 1을 낸다. 부모는 10 s 뒤 같은 바이너리로 재시도한다.
   - production 바이너리는 재빌드·데스크톱 실행기·OPERATOR-BRIEF 모두 `.theora/runtime` 안이다.
4. **새 자식.** `Reset`은 지금처럼 열린 run을 `interrupted`로 닫고 이어 갈 attempt를 `continued`에 둔다. mode가 `stopped`이므로 잇지 않고, 슬롯도 차지하지 않는다 (2-3).
   - 사용자가 `시작`(또는 그 Task를 범위에 포함하는 `여기까지`)을 누르면 같은 attempt·worktree로 잇는다.
   - implement는 대화를 복원하고, gate·review·merge는 §17.2 표대로 다시 한다.
5. **멱등과 merge.** 정지 상태에서 긴급종료해도 오류가 아니다. 화면은 정지 상태에서 이 버튼을 보이지 않는다. merge 중 취소는 지금의 엔진 정지와 같다 (§4.3 게시 결과 미확정 처리와 §17.2 merge 행의 재진입).
6. **완료 판정 (지적 5).**
   - 콘솔의 대기 표시는 다음이 모두 참일 때 끝난다.
     - snapshot `engine.pid`(run.lock의 자식 pid)가 응답의 `child`와 다르다.
     - `engine.state`가 `running`이고 `restarting`이 아니다.
     - `control.mode`가 `stopped`이다.
   - 옛 자식이 살아 있는 동안은 pid가 같으므로 끝나지 않는다. 행을 먼저 `stopped`로 써도 대기 표시가 일찍 풀리지 않는다.
   - 60 s 안에 되지 않으면 대기를 풀고 key `engine` 오류 토스트(`role="alert"`, ×로 닫힘)에 `긴급종료가 아직 끝나지 않았습니다 (자식 pid <n>)`를 쓴다. 실행 제어를 다시 누르면 이 key만 닫는다 ([console-toast §0](console-toast.md)).
   - CLI `theora stop --now`도 같은 조건을 최대 60 s 기다린다. 끝나면 `실행 상태: 정지`와 exit 0이다. 시간을 넘기면 같은 문구와 exit 1이다.

## 4. 기본 정지 (새 `theora run`)

- **첫 자식 전 한 번의 쓰기.** `runParent`는 두 번째 부모 검사 뒤, 첫 자식을 띄우기 전에 한 번 행을 쓴다.
  - 기본은 `stopped`, `--start`면 `running`, `--until <goal>[/<task>]`면 `until`이다.
  - `--start`와 `--until`을 함께 주거나 target 검증에 실패하면 exit 2이고 자식을 띄우지 않는다.
  - 같은 자리에서 남은 `halt` 파일을 지운다 (새 시작은 어차피 정지이므로 지난 요청이다).
- **자식 재기동은 다시 쓰지 않는다.** 재빌드 교체·긴급종료(exit 3)와 실패 재시도는 부모 안의 자식 재기동이다. 그래서 무인 운영 중 교체·재시도는 실행 상태를 이어 간다.
- 부모가 store를 열지 못하면 exit 1이다.
- **콘솔에서 꺼진 엔진.** `시작`은 `run --start`로, `여기까지`는 `run --until <target>`으로 엔진을 띄운다 (6절).
- **CLI에서 꺼진 엔진.** `theora start`·`stop`은 "엔진이 꺼져 있다"로 exit 1이다. 행을 써도 다음 새 시작이 덮기 때문이다.
- 부모의 자식 인자(`childArgs`)에는 `--start`·`--until`이 그대로 실린다. 자식은 이 플래그를 받되 쓰지 않는다.

## 5. CLI와 Telegram

공통 함수 `controlRun(ctx, s *store.Store, project, wake, action, target string) (controlResult, error)`를 `cmd/theora/run_control.go`에 둔다. 콘솔·CLI·Telegram이 같은 함수를 부른다. `controlResult`는 새 `store.RunControl`과, `halt`이면 요청 시점 자식 pid다.

| action | 바뀌는 행 (`from`은 그때 읽은 값) | 그 밖 |
| --- | --- | --- |
| `start` | `running` | `종료 중`·`여기까지`에서 누르면 종료 취소·줄 해제다 |
| `until` | `until` + target | 정지에서 누르면 그 줄까지 시작하고, 실행 중이면 줄만 다시 정한다 |
| `stop` | `running`·`until` → `draining`(target 비움). `stopped`·`draining`이면 그대로 | |
| `halt` | `stopped` | `halt` 파일 (3절) |

바뀐 뒤에는 wake를 보낸다. 엔진 자식이 꺼져 있으면(`uiRunState`가 `stopped`) 오류다. 콘솔의 `start`·`until`만 예외다 (4절).

**CLI.**
- `theora start [<goal>[/<task>]]`: 인자가 없으면 `start`, 있으면 `until`이다.
- `theora stop [--now]`: `--now`가 없으면 `stop`, 있으면 `halt`다. `--now`는 3-6의 완료를 기다린다.
- 성공하면 stdout에 `실행 상태: <이름>` 한 줄이고 exit 0이다.
- 엔진 꺼짐·target 없음·target 끝남·긴급종료 시간 초과는 사유와 함께 exit 1, 인자 오류는 exit 2다.
- `--now`는 값 없는 플래그 목록(`raw`·`child`·`all`)에 더한다.

**상태 줄.** `theora status`와 Telegram `/status`의 첫 줄은 `실행 상태: 정지|실행 중|여기까지 실행 중 (<target>)|종료 중`이다.

**Telegram.**
- `/run` → `start`, `/stop` → `stop`, `/halt` → `halt`. 답장은 새 상태 한 줄이다. `/halt`는 요청만 보내고 완료를 기다리지 않는다.
- `/help` 문구에 세 줄을 더한다.
- `/start`는 쓰지 않는다. 봇과 처음 대화할 때 Telegram 클라이언트가 보내는 명령이라 오발이 난다.
- `여기까지`는 Telegram에 두지 않는다.

**문서.** §10 명령 목록에 `start`·`stop`(`run`의 플래그는 4절 Task가)과 종료 코드를, §17.11-1 엔진 정지 문단 뒤에 긴급종료 한 문단(3절 요약)을, §17.11-4에 Telegram 명령 셋을 더한다.

## 6. 콘솔

**snapshot.** `engine`과 같은 층에 `control: {mode, target, boundary, scope}`를 둔다.
- `boundary`는 경계 seq(target이 없으면 0)이다.
- `scope`는 `graph.UpTo`로 계산한 `"<goal>/<task>"` 목록이다.
- snapshot의 `tasks`는 seq 오름차순으로 낸다 (지금은 Goal id 순). 그래서 보드의 상태 묶음 안 순서가 2-2의 순서와 같다.

**쓰기.** `POST /run/control` 하나를 둔다. 본문은 `{"action":"start|until|stop|halt","target":"…"}`이고 응답은 `{control, child}`다.
- 엔진 프로세스가 꺼져 있으면 `start`·`until`은 행을 쓴 뒤 지금의 `startEngine`으로 엔진을 띄운다. 인자는 4절이 정하며, 이 Task에서는 `run` 그대로다.
- `stop`·`halt`는 엔진이 꺼져 있으면 409 "엔진이 꺼져 있다"다.
- target 없음은 400, target 끝남은 409다.
- `/engine/start`는 `{"action":"start"}`와 같다.

**위쪽 막대** (지금의 `엔진 시작`/`엔진 정지` 자리).
- 상태 칩 `#run-mode`: `정지`·`실행 중`·`여기까지 · T-<n>`(Goal 줄이면 `G-<n>`, title에 전체 이름)·`종료 중 · 진행 <n>`·`엔진 꺼짐`. 지금의 `재시작 중` 점은 그대로 둔다.
- mode별 버튼:

  | mode | 버튼 |
  | --- | --- |
  | 엔진 꺼짐·`stopped` | `시작`(accent) |
  | `running` | `종료`, `긴급종료` |
  | `until` | `시작`(title "줄을 지우고 전부 실행"), `종료`, `긴급종료` |
  | `draining` | `시작`(title "종료를 취소하고 계속 실행"), `긴급종료` |

- 요청 뒤에는 지금의 `enginePending`처럼 버튼을 `시작 중…`/`종료 중…`/`긴급종료 중…`의 disabled로 둔다. snapshot이 목표에 닿을 때까지 1초마다 다시 받는다. 목표는 시작·여기까지면 mode, 종료면 `draining`이나 `stopped`, 긴급종료면 3-6이다. 상한은 30 s(긴급종료 60 s)다.
- **`#engine-actions`는 HTML이 바뀔 때만 다시 그린다.** 길게 누르는 동안(`state.holding`)에는 다시 그리지 않는다. 지금은 snapshot마다 `innerHTML`을 바꿔 누르는 중인 버튼이 사라진다 (`console.js:131`).

**긴급종료 버튼.** 길게 누르기 600 ms이며 확인 창은 없다.
- pointerdown(주 버튼)이나 Enter·Space keydown(`repeat`이면 무시)으로 `state.holding`을 세우고, 채움 막대가 왼쪽에서 600 ms에 걸쳐 찬다. 다 차면 `halt`를 **한 번** 보내고 곧바로 pending으로 바꾼다.
- 그 전에 pointerup·pointerleave·pointercancel·keyup·blur가 오면 취소이며 요청은 없다.
- click 이벤트로는 보내지 않는다. 짧게 누르기와 키보드 click도 요청 0건이다.
- danger 색, `aria-label="긴급종료 (길게 누르기)"`, title "0.6초 길게 누르면 진행 중인 run을 바로 끊습니다. worktree는 남고 다음 시작 때 이어 갑니다."
- reduced-motion에서도 채움 막대를 보인다 (필수 피드백).

**여기까지 (Task 보드).** 끝나지 않은 모든 Task 행의 상태 칸 끝에 아이콘 버튼을 둔다. `aria-label`은 엔진 꺼짐·`stopped`·`draining`이면 `여기까지 실행`, `running`이면 `여기까지만 실행`이다. `until`이면 서버가 계산한 `scope` 안의 행은 `여기까지만 실행`, 밖의 행은 `여기까지로 변경`이다 (Task·Goal 대상 모두 같음).
- title은 `여기까지 실행`이면 "<T-n>까지 실행", `여기까지만 실행`이면 "<T-n>까지만 실행하고 멈춤", `여기까지로 변경`이면 "실행 범위를 <T-n>까지로 변경"이다. 어느 상태에서 눌러도 `until <행>`을 보내며, 실행 중이면 정지선만 옮긴다.
- 아이콘은 실제로 진행 중인 행(`running`이고 "멈춤 · 시작하면 이어 감"이 아닌 행)만 `❚❚`(U+275A 두 개), 나머지는 `▶|`다. 범위 안·밖과 줄 행에도 같은 규칙을 쓴다.
- hover·focus하면 그 행 seq까지의 끝나지 않은 행에 청록 배경(`--preview`)과 청록 왼쪽 선(`--preview-line`)의 미리보기 띠가 생긴다. light·dark 모두 실행 범위 띠·선택 행과 다른 색이며, 마우스가 올라간 행에도 적용한다. 선택 행은 `--selected` 배경과 accent outline을 유지하고 미리보기 왼쪽 선은 보인다. 선행 Task는 서버 계산이라 미리보기에 없다.
- 줄 Task 행의 버튼은 `aria-pressed="true"`와 title "여기까지 실행 중"이며, 다시 눌러도 바뀌지 않는다. 해제는 `시작`이다 (M294 결정).
- `until`일 때 `scope` 안의 행은 `in-scope` 띠(연보라 배경 wash)다.
- `running` 상태에서 엔진이 꺼져 있거나, 열린 stage 없이 `stopped`(또는 `until`의 범위 밖)여서 잇지 않는 행의 안내 문구는 "멈춤 · 시작하면 이어 감"이다. 엔진이 살아 있고 열린 stage가 있는 범위 밖 행은 실행 안내를 유지한다.

**여기까지 (Goal 탭).** Goal 상세 탭에 `이 Goal까지 실행` 버튼을 둔다 (target `<goal>`). Goal이 끝났으면 없다.

**엔진 끄기.** 프로세스를 끄는 지금의 `엔진 정지`는 위쪽 막대에서 빼서 설정 화면 맨 아래 `UI 종료` 옆의 `엔진 끄기`로 옮긴다 (`POST /engine/stop` 그대로). 설명은 "엔진 프로세스를 끕니다. 진행 중 run은 끊기고 다음 시작 때 이어 갑니다."다.

**문서.** §17.11-1 엔진 시작·정지 문단과 17.11-5 경로 표, §17.24-2 위쪽 막대 문장, §17.26-2 머리에 "run-control 6절로 대체" 한 줄.

## 7. 배포 순서와 기존 운영에 주는 영향

- **배포 순서와 바이너리.**
  - 1·2 Task가 병합돼도 행이 없으므로 동작은 같다.
  - 3 Task(`control-cli`)는 자식 쪽 변경뿐이다. 긴급종료의 재기동은 옛 부모도 처리하는 exit 3 길이다 (3절 표). 그래서 **부모 교체 없이** 재빌드로 바뀐 자식부터 동작한다.
  - 4 Task부터 화면 버튼이 생긴다. UI는 `UI 재시작`으로 새 바이너리가 되어야 보인다.
  - 5 Task(기본 정지, `--start`·`--until`)만 부모 코드다. 부모를 새 바이너리로 다시 띄울 때부터 적용된다. 그 전에는 옛 부모가 행을 쓰지 않으므로 지금처럼 행이 남은 값대로 돈다 (위험 없음).
  - 5 Task 착륙 뒤 운영 세션은 `theora run --start`로 부모를 한 번 다시 띄운다.
  - 5 Task가 화면 `시작` 뒤에 오므로, 정지로 떴는데 UI에서 풀 수 없는 중간 상태가 없다.
- **배포 확인 (운영 세션).**
  - 3 Task 착륙과 자식 재빌드 뒤, 진행 중 attempt가 없을 때 `theora stop --now`를 실행한다.
  - `run.state`의 `parent.restarts`가 1 늘고, run.lock 자식 pid가 바뀌고, `theora status`의 첫 줄이 `실행 상태: 정지`인지 본다. 그다음 `theora start`.
  - 5 Task 뒤 부모 재시작을 플래그 없이 한 번 하고 `실행 상태: 정지`인지 본다. 그다음 `theora start` 또는 `--start`로 다시 띄운다.
  - 원문은 `.theora/evidence/run-control.md`에 남긴다.
- **UI 사용자.** 꺼진 엔진에서 `시작` 한 번이면 지금처럼 바로 돈다. 바뀌는 것은 엔진이 다른 경로(터미널·운영 세션·재부팅 뒤 `theora run`)로 새로 뜬 경우다. 이때는 `정지`로 뜨고 `시작`을 눌러야 하며, 진행 중이던 Task는 그때 같은 attempt로 잇는다.
- **무인 운영.** 재빌드 교체·자식 재시도는 행을 다시 쓰지 않으므로 계속 돈다.
- **운영 세션.** 부모를 다시 띄울 때는 `theora run --start`를 쓴다 (OPERATOR-BRIEF 1절, 5 Task가 고친다). 감시 스크립트는 `정지`를 멈춤(stall)으로 보지 않게 `theora status`의 `실행 상태`를 함께 본다.
- **엔진 끄기.** 지금 위쪽 막대의 `엔진 정지`(프로세스 종료)는 설정 화면 맨 아래로 간다.
- **슬롯 계산 변화.** 재시작 뒤 이어 가기도 슬롯·touches를 지킨다 (2-3). `max_parallel_tasks`를 낮춘 채 재시작하면, 넘친 이어 가기는 슬롯이 빌 때까지 `running`으로 기다린다.

## 8. 착륙 뒤 운영 브라우저 확인 (지적 7)

이 저장소의 콘솔 테스트는 Go에서 HTTP·snapshot과 JS 원문을 검사한다. JS 실행기는 없다. 그래서 누르기 동작은 착륙 뒤 운영 세션이 브라우저(`http://127.0.0.1:7470/`)에서 확인하고 원문·스크린샷을 `.theora/evidence/run-control.md`에 남긴다.

1. 긴급종료를 짧게 클릭하면 `POST /run/control`이 0건이다 (DevTools Network로 센다).
2. 600 ms 넘게 누르면 정확히 1건이다.
3. 300 ms에서 pointerleave나 pointerup이면 0건이다.
4. 키보드 Space를 누른 채 두기(자동 반복 포함)에서 1건, 300 ms에 놓으면 0건이다.
5. 누르는 동안 SSE `changed`가 와도(엔진이 tick 중) 채움이 이어지고 1건으로 끝난다.
6. 요청 뒤 `긴급종료 중…`이 새 자식 pid가 뜰 때까지 남는다.
7. 정지 상태에서 `▶|`를 누르면 `여기까지 · T-n` 칩이 뜨고 범위 띠가 보드 seq 순서와 맞는다.
8. Goal 탭 `이 Goal까지 실행`이 같은 동작을 한다.
9. `종료` → `종료 중 · 진행 n` → 진행 attempt가 끝난 뒤 `정지`.

## 9. 하지 않는 것

- 정지선 여러 개, Task 순서 바꾸기, 범위 드래그 선택. 줄은 하나다.
- 시작 후보의 seq 순 정렬은 [goal-order 2-1](goal-order.md#2-1-시작-후보-정렬-seq-order)에서 다룬다.
- 줄을 눌린 버튼으로 해제하는 토글 (M294에서 기각).
- stage run 경계에서 멈추는 종료. 단위는 attempt이고, 바로 멈추는 것은 긴급종료가 한다.
- 긴급종료의 확인 창, Telegram `여기까지`, 부모 프로세스의 대기 상태(§17.11 결정 12 유지).
- 정지 중 brief 차단. brief는 사용자가 요청한 읽기 run이다.
- 상태 변경 이력 표. 엔진의 자동 전이만 로그 한 줄을 남긴다.
- 콘솔 JS 실행 테스트 도구 도입.

## 10. Task (Goal `run-control`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다. 전체 검사는 gate가 한다. `core/engine` 테스트는 fake-git-tests §1의 규칙을 따른다: `newFixture`만 쓰고, `f.gitCmd`·`f.git`을 직접 부르지 않으며, 단언은 store 행·run 시작·provider 요청 같은 엔진 반응이다. 그래서 fixture가 실제 Git이든 가짜든 같은 단언이 성립한다.

1. **`control-store` — 실행 상태 한 행을 저장한다** (약 80줄) — 1절. 완료 조건 테스트:
   - `TestStoreRunControl`:
     - 행이 없으면 `{running, ""}`이다. `until g/t` 저장 뒤 읽기가 같다.
     - `from`이 nil이면 덮는다. `from`의 mode가 같아도 target이 다르면(`until g/a`를 읽은 뒤 `until g/b`로 바뀐 상태에 `from=&{until, g/a}`) `false`이고 값은 그대로다.
     - 행 없음에 `from=&{running, ""}`는 쓴다.
     - `draining` + target은 오류다.
   - target 검증 (같은 테스트):
     - 없는 Goal·Task는 `ErrControlTargetUnknown`이다.
     - 범위가 빈 target은 `ErrControlTargetDone`이다: done Task 하나뿐인 경계, 모두 done·closed인 Goal.
     - 경계 이하에 끝나지 않은 Task가 남았으면 target이 done이어도 받는다.
     - `until`인데 target이 비었거나, `running`·`stopped`인데 target이 있거나, 모르는 mode이면 오류다.
   - `TestSchemaMatchesDesign`.

   이 Task는 `graph.UpTo`가 필요하므로 그 함수와 `TestUpTo`도 여기서 둔다:
   - 독립 A(T-1)·B(T-2)·C(T-3)에서 경계 2 → A·B, C 없음.
   - 경계 뒤 seq의 선행(같은 Goal에서 뒤에 적은 dep)과 cross-goal 선행이 들어간다.
   - 끝난 Task와 끝난 선행은 빠지고, 중복이 없다.

   변경 허용 경로: `core/store/schema.sql`, 새 `core/store/run_control.go`·`run_control_test.go`, 새 `core/graph/upto.go`·`upto_test.go`, `docs/core/design/05-storage.md`, `theora.budget.json`. touches: `core/store/schema.sql`, `core/store/run_control.go`, `core/graph/upto.go`, `docs/core/design/05-storage.md`. deps: 없음.

   brief — 왜: 사람이 정한 실행 상태가 자식 교체 뒤에도 남아야 하고, "여기까지"는 auto-relay처럼 순서상 그 행까지의 구간이어야 한다. 무엇을: `run_control` 한 행과 (mode,target) compare-and-set 쓰기, 등록 순서(T-n) 경계까지의 범위를 계산하는 `graph.UpTo`를 둔다. 어떻게: SQLite 표 하나에 mode·target을 두고 쓰기 때 target과 범위를 같은 트랜잭션에서 검증한다.

2. **`control-engine` — 엔진이 실행 상태대로 시작과 이어 가기를 고른다** (약 130줄) — 2절. 완료 조건 테스트:
   - `TestRunControlPlan`(순수):
     - mode 넷의 허용 규칙이 맞다. `until`의 범위는 `UpTo` 결과다.
     - 범위가 비었거나 target이 없어졌으면 `draining`이고, busy가 없으면 바로 `stopped`이다.
     - `draining`에서는 이어 가기가 범위와 상관없이 모두 허용되고, active나 이어 갈 attempt나 부수 run이 있으면 바뀌지 않는다.
   - `TestRunControlAdmission`(fixture): 독립 Task A·B·C(등록 순서대로).
     - `stopped`이면 tick 뒤 run이 없다 (design이 있는 Goal이면 발행 commit도 없다).
     - `until` B이면 A·B만 시작한다.
     - `running`이면 C도 시작한다.
   - `TestRunControlDrain`:
     - A의 implement가 provider 응답을 기다리는 동안 `draining`이면 B가 시작하지 않는다.
     - A가 끝난 tick에 행이 `stopped`이고 INFO `run control`(`drained`)이 있다.
     - 같은 테스트에서 A가 끝나기 전에 행을 `running`으로 바꾸면 그 tick에 B가 시작하고 자동 전이가 덮지 않는다.
     - 엔진이 `until A`를 읽은 뒤(훅 `afterControlRead`, `afterWatchCheck`와 같은 꼴) 행을 `until B`로 바꾸면, A의 완료 전이가 `false`이고 행은 `until B`로 남는다.
   - `TestRunControlDrainAfterRestart`:
     - 등록 순서 A(T1)·B(T2)·C(T3), `max_parallel_tasks` 3. B의 touches가 A와 겹쳐 A가 도는 동안 B는 시작하지 못한다.
     - A·C의 implement가 provider 응답을 기다리는 동안 `until B`로 바꾼다 (범위 A·B, C는 밖). 이어서 `stop`으로 `draining`이 된다.
     - 그 상태에서 엔진을 멈추고(자식 교체와 같은 `interrupted`) 같은 store·프로젝트의 새 엔진을 돌린다.
     - 첫 tick에 행이 `stopped`으로 가지 않는다. A와 범위 밖 C가 둘 다 같은 attempt로 이어진다. B는 시작하지 않는다.
     - A·C가 모두 끝난 뒤에야 `stopped`이다.
   - `TestRunControlSuspendedFreesSlot`:
     - `max_parallel_tasks` 1, 등록 순서 B·A의 독립 Task다. A의 implement 도중 엔진을 멈추고 새 엔진을 `stopped`로 돌리면 provider 요청이 없다.
     - `until B`로 바꾼 tick에 B가 시작한다 (A는 `running`으로 남지만 슬롯을 차지하지 않는다).
     - B가 끝나 줄에 닿으면 `draining`이 되고, 그 tick에 멈춰 있던 A가 같은 attempt로 이어진다 (2-3의 종료 규칙). A가 끝난 뒤에야 `stopped`이다.
     - 따로, 같은 준비에서 B가 끝나기 전에 `running`으로 바꾸면 줄이 풀리고, B가 끝나 슬롯이 빈 tick에 A의 같은 attempt가 이어진다. 행은 `running`으로 남는다.
   - 기존 `core/engine` 테스트는 단언을 바꾸지 않고 통과한다.

   변경 허용 경로: 새 `core/engine/run_control.go`·`run_control_test.go`, `core/engine/scheduler.go`·`types.go`·`goal_review.go`·`curator.go`·`goal_branch.go`, `docs/core/design/04-execution.md`, `theora.budget.json`. touches: `core/engine/run_control.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/goal_review.go`, `docs/core/design/04-execution.md`. deps: `control-store`.

   brief — 왜: 엔진은 뜨면 무조건 일을 시작하고, 멈춘 attempt가 실제로 돌지 않아도 슬롯을 막는다. 무엇을: tick마다 실행 상태를 읽어 새 attempt·이어 가기·Maestro·curator·Goal review·설계 발행을 허용하거나 막고, 이어 가기도 슬롯·touches로 고르며, 줄 도달과 종료 완료 때 상태를 compare-and-set으로 넘긴다. 어떻게: 순수 `controlPlan`이 규칙과 다음 mode를 정하고 `admit`·`Tick`이 그 규칙으로 거른다.

3. **`control-cli` — CLI·Telegram으로 실행 상태를 바꾸고 긴급종료한다** (약 120줄) — 3·5절. 완료 조건 테스트:
   - `TestRunControlCommands`(`cmd/theora`):
     - 살아 있는 자식 pid를 쓴 run.lock fixture에서 `start`, `start g/t`, `stop`이 행과 wake 접속을 기대대로 만든다. stdout은 `실행 상태:` 줄이다.
     - `stop --now`는 행 `stopped`와 `halt` 파일을 만들고, 주입한 짧은 대기에서 pid가 바뀌지 않으면 exit 1이다.
     - 엔진 꺼짐은 exit 1, 인자 오류는 exit 2, target 없음·끝남은 exit 1이다.
   - `TestChildHaltRestartsInto`:
     - `halt` 파일이 있으면 `check`가 파일을 지우고 실행 ctx를 취소한다.
     - `serveChild`는 `ErrRestartInto{Binary: 자기 실행 파일}`을 돌려주고, `runChild`는 `runtime/next`를 쓰고 exit 3이다.
     - 실행 파일이 runtime 밖이면 exit 1이다.
   - `TestParentRelaunchesAfterHalt`: 지금의 부모 코드(변경 없음)에 주입 launcher의 첫 자식이 `next`를 쓰고 exit 3이면, 같은 바이너리로 다시 띄우고 실패로 세지 않는다.
   - `TestTelegramRunControl`: `/run`·`/stop`·`/halt`가 같은 함수를 부르고 상태 한 줄로 답한다. `/status` 첫 줄이 `실행 상태:`다.
   - `TestStatusShowsRunControl`.

   변경 허용 경로: 새 `cmd/theora/run_control.go`·`run_control_test.go`, `cmd/theora/main.go`·`child_signals.go`·`output.go`·`telegram_poll.go`·`telegram_status.go`와 그 테스트 파일, `cmd/theora/parent_test.go`(테스트만), `docs/core/design/10-cli.md`, `docs/core/design/17-11-console.md`(17.11-1 긴급종료 문단, 17.11-4 Telegram 문장), `theora.budget.json`. touches: `cmd/theora/run_control.go`, `cmd/theora/main.go`, `cmd/theora/child_signals.go`, `cmd/theora/output.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_status.go`, `docs/core/design/10-cli.md`. deps: `control-engine`.

   brief — 왜: 실행 상태를 바꿀 길과, 진행 중 run을 바로 끊되 같은 attempt로 이어 갈 수 있게 하는 길이 필요하다. 무엇을: 공통 `controlRun`, `theora start`·`stop [--now]`, Telegram `/run`·`/stop`·`/halt`, 상태 줄, `halt` 파일로 자식이 스스로 교체되는 긴급종료를 둔다. 어떻게: 행을 먼저 `stopped`로 쓰고, 자식은 지금의 stop 취소 뒤 재빌드 교체와 같은 exit 3으로 끝나 옛 부모가 다시 띄운다.

4. **`control-console` — 콘솔 위쪽 막대와 Task 보드에 실행 제어를 둔다** (약 200줄) — 6절. 완료 조건 테스트:
   - `TestConsoleRunControl`:
     - `POST /run/control`의 네 action이 행·`halt` 파일·wake를 만들고 `{control, child}`를 돌려준다.
     - 엔진 꺼짐에서 `start`·`until`은 주입 `start`를 한 번 부르고, `stop`·`halt`는 409다.
     - target 없음은 400, 끝남은 409다. `/engine/start`는 `start`와 같다.
   - `TestConsoleSnapshotRunControl`: `control.mode`·`target`·`boundary`가 맞다. `until`일 때 `scope`에 경계 이하 끝나지 않은 Task와 cross-goal 선행이 들어간다. `tasks`가 seq 오름차순이다.
   - `TestConsoleRunControlScript` (JS 원문 검사):
     - `console.js`에 600 ms hold 상수, pointer·key 취소 이벤트 다섯, `repeat` 무시, `state.holding` 동안의 `#engine-actions` 재그리기 생략, 같은 HTML이면 재그리지 않는 비교가 있다.
     - `confirm(`이 없다. `views.js`의 Task 행이 끝나지 않은 Task에만 `여기까지 실행` 버튼을 그린다.
   - 기존 콘솔 테스트의 `엔진 시작`·`엔진 정지` 문자열 기대는 §3.5로 고친다.
   - 누르기 동작은 8절의 운영 브라우저 확인으로 넘긴다.

   변경 허용 경로: `cmd/theora/console_snapshot.go`·`console_write.go`·`console_lifecycle.go`·`console/console.js`·`console/views.js`·`console/console.css`·`console/index.html`, 새 `cmd/theora/console_run_control_test.go`와 기존 콘솔 테스트 파일, `docs/core/design/17-11-console.md`·`17-24-console-layout.md`·`17-26-console-cleanup.md`, `theora.budget.json`. touches: `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, `cmd/theora/console_lifecycle.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/17-11-console.md`, `docs/core/design/17-24-console-layout.md`. deps: `control-cli`.

   brief — 왜: 사용자가 auto-relay처럼 화면에서 시작·여기까지·종료·긴급종료를 누르고 지금 상태를 보아야 한다. 무엇을: 상태 칩과 mode별 버튼, 600 ms 긴급종료(자식 교체 확인까지 대기), Task 행과 Goal 탭의 여기까지, seq 순 보드와 범위 띠를 두고 엔진 끄기는 설정으로 옮긴다. 어떻게: snapshot에 `control`을 싣고 `POST /run/control` 하나로 공통 `controlRun`을 부른다.

5. **`control-default` — 새로 띄운 엔진은 정지로 시작한다** (약 40줄) — 4절. 완료 조건 테스트:
   - `TestParentWritesRunControlAtStart`:
     - 플래그가 없으면 `stopped`, `--start`면 `running`, `--until g/t`면 `until`이다.
     - 둘 다 주거나 없는 target이면 exit 2이고 자식을 띄우지 않는다.
     - 남은 `halt`는 지운다.
     - 첫 자식이 행을 `running`으로 바꾸고 exit 3(교체)이나 실패 재시도로 다시 뜨면, 두 번째 자식도 `running`을 본다 (부모가 다시 쓰지 않는다).
   - `TestConsoleStartsEngineWithControl`: 엔진 꺼짐에서 `start`는 `run --start`, `until`은 `run --until g/t` 인자로 주입 `start`를 부른다.

   변경 허용 경로: `cmd/theora/parent.go`·`parent_signals.go`·`main.go`·`console_lifecycle.go`와 그 테스트 파일, `docs/core/design/10-cli.md`, `docs/core/design/17-11-console.md`(17.11-1 엔진 시작 문장), `docs/core/OPERATOR-BRIEF.md`(1절 `theora run` 줄), `theora.budget.json`. touches: `cmd/theora/parent.go`, `cmd/theora/main.go`, `cmd/theora/console_lifecycle.go`, `docs/core/OPERATOR-BRIEF.md`. deps: `control-console`.

   brief — 왜: 엔진을 띄우기만 해도 Task가 돌기 시작해, 사용자가 원하지 않는 시점에 일이 시작된다. 무엇을: 새 `theora run`이 실행 상태를 정지로 쓰게 하고, `--start`·`--until`로 바로 시작할 수 있게 하며, 콘솔의 엔진 기동이 그 플래그를 쓰게 한다. 어떻게: 부모가 첫 자식 전에 한 번만 행을 쓰고 자식 재기동에서는 쓰지 않는다. 부모 바이너리를 다시 띄울 때부터 적용된다.

이 Goal은 다른 Goal에 의존하지 않는다. `core/engine` 테스트는 위 규칙대로 fixture 종류와 무관하게 쓰므로 `fake-git-tests`(G-116)에 cross-goal deps를 두지 않는다. `control-engine`의 `types.go`·`scheduler.go`·`goal_review.go`는 G-116의 Task와 같은 파일을 고칠 수 있다. 이 충돌은 §17.32의 충돌 round가 푼다.
