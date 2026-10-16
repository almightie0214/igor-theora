# 막힌 Task의 명령 하나를 사람이 승인하면 엔진이 대신 실행한다 (approved-run)

Maestro가 "이 명령 한 번이면 풀린다"고 보면 정확한 argv를 적어 올리고, 사람이 받은편지함·Telegram·CLI에서 그 argv를 보고 승인하면 엔진이 그 attempt의 worktree에서 한 번 실행해 출력을 Maestro에게 돌려준다. 사람은 명령을 치지 않고 승인만 한다. LLM은 argv를 쓰기만 하고 실행은 사람이 본 그대로 엔진이 한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** "'다운로드해서 넣기' 같은 건 텔레그램으로 받아서 승인하면 누군가가 할 수 있는 거야?" — 누군가는 엔진이다. 정해진 절차를 엔진이 그대로 실행하므로 AGENTS.md의 "agent는 운영 설정·DB를 바꾸지 않는다"를 지킨다.

**측정 (운영 DB 읽기 전용, 2026-10-16, 2026-10-12 이후 Maestro escalate 41건 중 호스트 실행이 필요했던 8건).**
| run | Task | 사람이 한 일 | 이 Goal 뒤 |
| --- | --- | --- | --- |
| 5645 | graph-compact/graph-spacing | ELK 자산을 받아 attempt worktree에 넣음 | `curl -L -o … <url>` 승인 |
| 5691·5699 | graph-compact/graph-spacing | Node 브라우저 검사를 대신 돌려 원문 제공 | `run_allow`에 `["node"]` 추가(2026-10-16 설정)로 implementer가 직접 돌림 |
| 5796 | task-execution-parallel/execution-activate | 새는 자식 프로세스 정리 | `taskkill /PID <n>` 승인 |
| 5590 | console-project-board/table-sizing | DevTools 격리 브라우저 환경 | 사람 (환경) |
| 5224·5225·5294 | chat-experience/* | 느려진 호스트·flake | 사람·Maestro 재시도 (그대로) |

나머지 33건은 [maestro-designer](maestro-designer.md)가 다룬다.

**바뀐 뒤.**
- Maestro가 비종료 tool `request_run{argv, reason}`으로 blocking run에 요청 note를 남기고 `escalate{to: human}`한다(다른 `to`는 거부). 결과나 거부가 기록되면 그 escalate는 소진되어 Maestro가 다시 판단한다.
- 받은편지함 카드 "🔧 명령 승인"(argv 원문·사유·승인/거부 버튼), Telegram "🔧" 메시지(답장 `승인`/`거부`), CLI `theora task approve <goal>/<task> [--deny]`가 같은 store 메서드로 결정 note를 남긴다. 요청 하나에 결정 하나다.
- 엔진이 승인된 요청을 그 blocking run의 worktree에서 `gate.RunCommand`로 한 번 실행하고(timeout `tools.run_timeout`, 출력 64 KiB·`[exit N]` 보존) 결과 note를 남긴 뒤 `Tell(by=engine)`로 출력을 Maestro에게 보낸다. Maestro는 그 출력으로 `answer`·`retry`·`grant_budget`·`escalate` 중 고른다. 거부도 `Tell(by=human)`로 Maestro에게 간다.
- `run_allow`는 적용하지 않는다. 사람이 본 argv가 허용 목록이다. 셸을 거치지 않는다.
- 바뀌지 않는 것: implementer의 `run` tool과 `run_allow`, needs_input 답이 같은 attempt를 잇는 경로, Maestro 자동 run 상한.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인: 다음 자산·프로세스류 escalate에서 받은편지함과 Telegram에 🔧 카드가 오고, 승인 뒤 blocking run에 `run_request`·`run_approval`·`run_result` note가 순서대로, 가장 최근 run에 `operator_message{"by":"engine"}`가 남으며 다음 Maestro run(`maestro_trigger.kind = "message"`)의 packet `# Operator messages`에 그 출력이 있는지 본다.

## 1. 부족한 것

1-1. **Maestro는 아무것도 실행하지 못하고 escalate는 글뿐이다.** tool은 읽기 셋과 종료 tool(`core/agent/maestro.go:23–31`), 계약은 "you do not … run commands"(`roles/maestro/agent.md` 3행). 사람이 받는 것은 reason 문자열이다.

1-2. **사람의 답 경로는 글만 나른다.** Telegram 답장 → `store.Answer(by=human)`(`cmd/theora/telegram_poll.go:187`, 질문 키 `input:` — `core/store/telegram.go:37`), 콘솔 `/task/answer`·`/task/tell`(`cmd/theora/ui.go:119`, `console_api.go:57`). 명령을 나르는 경로가 없다.

1-3. **실행기는 있다.** implementer의 `run` tool은 `argvAllowed` 뒤 `gate.RunCommand(ctx, spec.Worktree, argv, opts)`를 부르고 64 KiB로 자르며 `[exit N]`을 보존한다(`core/agent/tools.go:302–320`, `386`, `408`). 설정은 `tools.run_allow`·`tools.run_timeout`(`core/config/config.go:89–90`).

1-4. **blocking run의 worktree는 남아 있다.** needs_input 답은 같은 attempt를 잇고(`core/engine/answer.go:182` "worktree는 그대로다"), `runs.worktree`가 경로를 안다. 그래서 명령을 그 worktree에서 돌리고 출력을 operator message로 보내면 packet 형식을 바꾸지 않는다.

1-5. **Maestro의 operator message `by`는 `human`·`maestro`뿐이다.** `core/store/actions.go:21–26`. maestro-designer가 `designer`를 더하고, 이 Goal이 `engine`을 더한다. Maestro 시작 조건은 `by`를 가리지 않는다(`core/engine/maestro_tell.go:53–63`).

## 2. 설계

### 2.1 요청: `request_run{argv, reason}` (Maestro, 비종료)

- 검증(agent): `argv`는 1–32개의 비어 있지 않은 문자열, 전체 4 KiB 이하; `reason` 비어 있지 않음. 위반은 tool_error 후 계속. 한 run에 두 번째 `request_run`은 tool_error("one request per run").
- `Actions.RequestRun(argv []string, reason string) error` → `store.RequestRun(ctx, ref, maestroRunID, argv, reason, "maestro")`: Task의 blocking run(`MaestroBlockingRun`)에 note `{"run_request":{"argv":[…],"reason":"…","by":"maestro","maestro_run":<이 Maestro run id>}}`. 요청의 식별자는 이 note의 `events.seq`이고 소속은 blocking run id다(attempt 번호는 retry 때 0으로 돌아가 a1이 재사용되므로 쓰지 않는다, `core/graph/transition.go:76–87`). blocking run이 없거나 그 run에 결정 없는 요청이 이미 있으면 오류 문자열.
- Maestro는 `request_run` 뒤 반드시 `escalate{to: human}`으로 끝낸다(agent 검증: 같은 run에서 `request_run` 뒤 `to: designer`·생략은 tool_error "escalate must be to human after request_run"). 그래서 maestro-designer의 상담 시작 조건은 바뀌지 않는다. reason에는 명령이 무엇을 하고 뒤에 무엇이 이어지는지 적는다.
- **escalate의 효력.** 요청을 남긴 Maestro run E의 escalate는 그 요청의 `run_result` 또는 거부 `run_approval` note가 생기면 **소진**된다. 넘김 판정은 [maestro-designer §2.3](maestro-designer.md)의 정의를 그대로 두고 그중 "`to: human`(또는 없음)인 escalate" 항목만 "소진되지 않은 것"으로 좁힌다. 상담 run의 escalate·상담 2회 소진·`limit reached` 항목은 바뀌지 않는다. 요청 없는 escalate는 소진 표식이 없으므로 지금처럼 남는다. 승인 뒤 실행 대기 중에도 소진 전이므로 넘김은 참이다(사람이 이미 행동했지만 결과가 곧 Maestro를 깨운다). 소진 뒤 Maestro가 다시 escalate하면 새 escalate로 판정한다.
- 계약(`roles/maestro/agent.md`): 다음일 때만 쓴다 — worktree에 자산을 받아 넣기, implementer가 돌릴 수 없는 검사 한 번, 새는 프로세스 종료. main·설정·자격·worktree 밖 삭제·네트워크 전송을 하는 명령은 쓰지 않는다. 사람이 argv를 그대로 보므로 argv는 완전해야 한다(상대 경로는 worktree 기준).

### 2.2 승인

- `store.ApproveRun(ctx, ref, seq int64, approve bool, by string)`: `seq`는 요청 note의 `events.seq`. 한 transaction에서 검사하고 기록한다: 요청이 있고 결정이 없어야 하며(있으면 `ErrRunRequestDecided`), 요청의 run이 지금도 그 Task의 blocking run이고 Task가 `blocked`이며 Goal이 closed가 아니어야 한다(아니면 `ErrRunRequestExpired`: 승인 뒤의 retry·close·새 attempt도 같은 검사를 실행 직전에 다시 통과해야 한다, 2.3). 같은 run에 note `{"run_approval":{"request":<seq>,"approve":true|false,"by":"human"}}`. 거부면 같은 transaction에서 가장 최근 run에 `operator_message{by: human, text: "명령 승인 거부: <argv JSON>"}`를 `appendNote`로 남긴다(`Tell`은 자체 transaction을 열므로 안에서 부르지 않는다, `core/store/maestro.go:28–48`).
- `store.RecordRunResult(ctx, ref, seq int64, result RunResult)`: 한 transaction에서 blocking run에 `run_result` note와 가장 최근 run에 `operator_message{by: engine}`를 남긴다. 어느 쪽이든 실패하면 전체 rollback(결과만 남고 Maestro가 깨지 않는 상태를 만들지 않는다).
- argv 표현은 모든 화면에서 JSON 배열 원문(`["curl","-L","-o","x.js","https://…"]`)이다. 인자 경계와 개행이 보인다.
- 받은편지함(§17.11-2): 결정 없는 요청마다 kind `run_request` 카드 "🔧 명령 승인 T-<n> | <제목>": argv JSON을 `<code>`로, 사유, 버튼 `승인`·`거부` → `POST /task/approve_run` `{goal, task, seq, approve}`(결정됨 409, 만료 410). 결정 뒤 카드는 사라진다. Task 상세 로그에는 note들이 보인다.
- Telegram(§17.11-4 표): 키 `request:<goal>/<task>:<seq>`, 본문 "🔧 T-<n> | <제목>\n<argv JSON>\n<사유>\n이 메시지에 '승인' 또는 '거부'로 답장하세요". 이 메시지는 `telegramClip`을 거치지 않는다. 제목·argv·사유를 합쳐 4,000자를 넘으면 argv 대신 "argv가 길어 콘솔에서 승인하세요"를 보내고 그 메시지의 답장은 승인으로 받지 않는다(안내만). 답장: 새 조회 `store.TelegramRunRequest(ctx, chat, message) (ref, seq, found)`가 `request:` 키의 전송 message id로 찾는다. `accept`는 브리핑·질문 분기(`cmd/theora/telegram_brief.go:17–24`) **앞에서** 이 조회를 먼저 하여 🔧 답장이 브리핑이나 needs_input 답(`telegram_poll.go:187`)이 되지 않게 한다. 본문이 정확히 `승인`·`거부`일 때만 `ApproveRun`; 그 밖은 "승인 또는 거부로 답장하세요". 두 번째 답장은 "이미 처리됨", 만료는 "만료됨".
- CLI(§10): `theora task approve <goal>/<task> --seq <n> [--deny]`. `--seq` 없이 부르면 결정 없는 요청의 seq·argv JSON·사유를 출력하고 결정 없이 exit 1이다. 그래서 사람이 본 요청과 다른 요청이 승인되지 않는다.

### 2.3 실행 (엔진)

- tick마다(`startMaestro` 다음 자리) `store.PendingRunRequests`(승인됐고 결과 없는 요청 **전부**, 요청 run id 순)의 첫 항목이 있고 `e.approved == nil`이면 background job 하나를 시작한다(`startBackground`, 슬롯 밖, `readWorkersActive`·`stop`(30s)에 포함, §17.10-2 재빌드 대기 중 보류). job은 실행 직전에 `ApproveRun`과 같은 유효성 검사(요청 run이 지금도 그 Task의 blocking run, Task `blocked`, Goal open)를 다시 하고, 어긋나면(승인 뒤 retry·close·새 attempt) 실행하지 않고 원래 요청 run에 `run_result{error: "expired"}`를 남긴다. cwd는 blocking run의 `runs.worktree`. 경로가 없으면 실행하지 않고 `run_result{error: "worktree missing"}`.
- **상담 차단 (e).** [maestro-designer §2.3](maestro-designer.md)의 상담 시작 조건 (e)가 `store.RunRequestOpen`으로 이 Goal의 note 형식(`run_request`·`run_approval`·`run_result`)을 읽는다. 이 Goal은 note를 그 형식대로 남길 뿐 상담 코드를 고치지 않는다. 승인 대기 중 사람의 tell로 새 Maestro run이 `to: designer`로 escalate해도 상담이 시작하지 않는다.
- `gate.RunCommand(ctx, worktree, argv, Options{Timeout: tools.run_timeout, Env: §6 환경변수})`. `run_allow`는 보지 않는다. 출력은 `truncatedOutput`과 같은 64 KiB·`[exit N]` 보존.
- `store.RecordRunResult`(2.2)로 blocking run에 `{"run_result":{"request":<seq>,"exit":<n>,"output":"…","error":"…","duration_ms":<n>}}`, 가장 최근 run에 `operator_message{by: engine, text: "# Approved run\nargv: <argv JSON>\n[exit N]\n<output>"}`를 한 transaction으로 남긴다. 다음 tick의 `messageMaestro`가 Maestro를 시작한다(trigger `message`, 자동 상한에 세지 않음). packet의 `# Operator messages`는 note JSON 원문을 보이므로(`core/engine/maestro_packet.go:73–79`) Maestro는 `"by":"engine"`으로 구별한다. run.log에 `approved run <goal>/<task> exit=<n> duration=<d>` 한 줄. 결과가 생기면 그 escalate는 소진되고(2.1) Maestro가 다시 판단한다.
- 엔진 재시작으로 job이 끊기면 결과 note가 없으므로 다음 tick에 같은 검사를 거쳐 다시 실행한다. 같은 요청의 재실행은 이것뿐이다(명령은 멱등이 아닐 수 있으므로 계약에 적는다).

### 2.4 보안 (§13)

argv는 사람이 승인하기 전에 받은편지함·Telegram·CLI에 그대로 보이고, 승인은 bound private chat·로컬 콘솔·CLI에서만 온다. 엔진은 셸 없이 argv를 그대로 실행하며 `run_allow`를 적용하지 않는다(사람이 허용 목록이다). 자격 토큰 값은 argv에 넣지 않도록 계약에 적고, 엔진은 argv를 로그·note에 그대로 남긴다(토큰이 들어오면 사람이 보고 거부한다).

### 2.5 문서

- `docs/core/design/17-05-maestro.md`: tool 표에 `request_run` 행, 승인·실행·결과 흐름 문단, 넘김 판정의 human escalate 항목에 소진 규칙(상담 항목은 그대로).
- `docs/core/design/07-agent.md` tool 표: `request_run` 행.
- `docs/core/design/17-11-console.md`: 받은편지함 문단에 🔧 카드, HTTP 표에 `/task/approve_run`, Telegram 표에 `request:` 행.
- `docs/core/design/10-cli.md`: `task approve`.
- `docs/core/design/13-security.md`: 2.4 한 문장.
- `docs/core/OPERATOR-BRIEF.md` 4절: 사람은 🔧 카드를 보고 승인·거부한다.

### 2.6 하지 않는 것

- 여러 명령·스크립트·셸 문자열. 하나의 argv다.
- 자동 승인 목록. 모든 요청은 사람이 본다.
- implementer가 직접 요청하는 것. needs_input으로 Maestro에게 말한다.
- main checkout·프로젝트 루트에서의 실행. cwd는 attempt worktree다(`taskkill`처럼 cwd가 무관한 명령도 같은 자리에서 돈다).
- 실행 중 취소·진행 표시.

## 3. Task

1. **`run-request-store` — Maestro가 명령 요청을 남기고 store가 결정을 안다** — 이 Goal 2.1·2.2(store), DESIGN §17.5(Maestro tool 표), §17.3. 부족한 것: 1-1, 1-5. deps: `maestro-designer/escalate-to`(같은 파일 `core/agent/maestro.go`·`core/store/actions.go`·`maestro_status.go`를 고친다). 완료 조건:
   - `core/agent`: `request_run` schema·검증·`Actions.RequestRun`(`TestRequestRunValidation`: 빈 argv·33개·4 KiB 초과·빈 reason → tool_error 후 계속; 두 번째 요청 → tool_error; 정상 → `Actions.RequestRun` 호출; `request_run` 뒤 `escalate{to: designer}`·`to` 생략 → tool_error 후 계속, `to: human` → 종료). 계약 `roles/maestro/agent.md`에 2.1의 사용 조건과 `to: human` 규칙.
   - `core/store`(`run_requests.go`): `RequestRun`·`ApproveRun`·`RecordRunResult`·`PendingRunRequests(ctx) []RunRequest`(승인됐고 결과 없는 요청 전부)·`RunRequestValid(ctx, seq) error`(`ApproveRun`과 실행 직전이 같이 쓰는 유효성 검사)·`RunRequests(ctx, ref)`; `checkBy`에 `engine`(escalate-to가 이미 더했으면 그대로); `MaestroHandedOver`에 2.1 소진 규칙. `TestRequestRunNote`(blocking run에 `maestro_run` 포함 note, 없으면 오류), `TestApproveRunOnce`(두 번째 → `ErrRunRequestDecided`; retry 뒤 a1 재사용·Goal close 뒤 → `ErrRunRequestExpired`; 거부 → 가장 최근 run에 `operator_message{by: human}`, 한 transaction), `TestRecordRunResultAtomic`(결과 note와 가장 최근 run의 `operator_message{by: engine}`가 함께 남고, 두 번째 쓰기 실패를 주입하면 둘 다 없음), `TestHandedOverSpentByResult`(요청 있는 `to: human` escalate → handed; 승인 뒤 실행 대기 → handed; 결과 또는 거부 뒤 → not handed; 요청 없는 escalate는 그대로 handed; 상담 run의 escalate·상담 2회 소진·limit note는 maestro-designer 판정 그대로 handed).
   - 구현자는 `go test ./core/agent ./core/store -run 'RequestRun|ApproveRun|RunResult|HandedOver' -count=1` 원문을 남긴다.
   - 변경 허용 경로: `core/agent/maestro.go`, `core/agent/maestro_test.go`, `core/agent/types.go`, `core/engine/maestro_actions.go`, `core/store/actions.go`, `core/store/actions_test.go`, `core/store/run_requests.go`, `core/store/run_requests_test.go`, `core/store/maestro_status.go`, `core/store/maestro_status_test.go`, `roles/maestro/agent.md`. touches: `core/agent/maestro.go`, `core/agent/types.go`, `core/engine/maestro_actions.go`, `core/store/actions.go`, `core/store/run_requests.go`, `core/store/maestro_status.go`, `roles/maestro/agent.md`.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.5와 §17.3을 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

2. **`run-approval-exec` — 엔진이 승인된 명령을 worktree에서 실행하고 출력을 Maestro에게 보낸다** — 이 Goal 2.3·2.4, DESIGN §17.5, §6(실행기·환경변수), §17.10-2. 부족한 것: 1-3, 1-4. deps: `run-request-store`, `maestro-designer/consult-run`(통합 테스트가 상담 엔진을 쓴다). 완료 조건:
   - 새 `core/engine/approved_run.go`: 시작 조건, 실행, 결과 note + `Tell(by=engine)`, 재시작 뒤 재실행, run.log 한 줄.
   - `TestE2EApprovedRunFeedsMaestro`(`core/engine/approved_run_test.go`, scripted provider): needs_input → Maestro `request_run{argv: ["go","env","GOOS"]}` + `escalate{to: human}` → `TaskHandedOver` true, Maestro run 없음 → `ApproveRun(approve)` → background job이 돌고 blocking run에 `run_result{exit: 0, output: "<GOOS>\n[exit 0]"}` note, 가장 최근 run에 `operator_message{"by":"engine"}` → `TaskHandedOver` false → 다음 Maestro run `maestro_trigger.kind = "message"`, packet `# Operator messages`에 `"by":"engine"` note 원문과 출력 → Maestro `answer` → implement packet `# Operator answer`.
   - `TestApprovedRunWorktreeMissing`(worktree 삭제 → 실행 없이 `error: worktree missing` 결과 + operator message), `TestApprovedRunExpired`(승인 뒤 Task retry·Goal close → `PendingRunRequests`에는 남아 있고 job이 실행 직전 검사에서 걸려 원래 요청 run에 `error: expired`, 명령 미실행을 argv의 부작용 파일로 단언), `TestApprovedRunDenyTellsMaestro`(거부 → job 없음, Maestro run이 "명령 승인 거부" 메시지로 시작), `TestApprovedRunHoldsDuringRebuild`(`switching` 중 시작하지 않고 진행 중이면 교체가 기다린다), `TestApprovedRunRedoAfterRestart`(결과 note 없이 엔진 재시작 → 다시 실행), `TestApprovedRunBlocksConsult`(`consultOn` 켠 fixture, 실제 `request_run`·승인 경로: 승인 대기 중 tell → Maestro `escalate{to: designer}` → 상담 run 없음; 실행 결과 뒤 → 상담 시작).
   - 구현자는 `go test ./core/engine -run 'ApprovedRun|Maestro' -count=1` 원문을 남긴다.
   - 변경 허용 경로: `core/engine/approved_run.go`, `core/engine/approved_run_test.go`, `core/engine/maestro.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`, `core/engine/types.go`, `core/engine/stages.go`. touches: `core/engine/approved_run.go`, `core/engine/maestro.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.5·§6·§17.10-2를 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

3. **`run-approval-ui` — 받은편지함·Telegram·CLI에서 승인하고 문서를 맞춘다** — 이 Goal 2.2(화면·Telegram·CLI)·2.5, DESIGN §17.11-2·§17.11-4·§17.11-5·§10. 부족한 것: 1-2. deps: `run-request-store`, `maestro-designer/consult-activate`(같은 파일 `console_snapshot.go`·`telegram_notices.go`·문서를 고친다). 완료 조건:
   - `TestInboxShowsRunRequest`(결정 없는 요청 → kind `run_request` 카드에 argv JSON·사유; 결정 뒤 → 없음), `TestConsoleApproveRun`(`POST /task/approve_run` 승인·거부·두 번째 → 409·만료 → 410), `TestTelegramSendsRunRequest`(`request:` 키 한 번, argv JSON 원문 전체가 본문에 있고 `telegramClip`을 거치지 않음; 4,000자를 넘는 요청 → argv 없이 콘솔 안내), `TestTelegramApprovesRun`(🔧 답장 `승인` → `run_approval` note만 생기고 `operator_answer` note와 브리핑 run이 없음; `거부` → 거부; 그 밖 → 안내; 두 번째 → "이미 처리됨"; 긴 요청 안내 메시지에 답장 → 승인 안 됨), `TestTelegramRunRequestLookup`(`core/store`: `TelegramRunRequest`가 `request:` 키만 찾고 `input:` 키는 `TelegramQuestion`만 찾는다), `TestTaskApproveCommand`(`--seq` 없음 → seq·argv 출력 뒤 exit 1·결정 없음; `--seq <n>`·`--deny`; 표시 뒤 요청이 바뀌어도 그 seq만 승인).
   - `docs/core/design/17-05-maestro.md`·`07-agent.md`·`17-11-console.md`·`10-cli.md`·`13-security.md`·`docs/core/OPERATOR-BRIEF.md`가 2.5대로 바뀐다(리뷰어가 diff로 확인).
   - 구현자는 `go test ./cmd/theora ./core/store -run 'RunRequest|ApproveRun|Telegram' -count=1` 원문을 남긴다.
   - 변경 허용 경로: `cmd/theora/console_snapshot.go`, `cmd/theora/console_inbox.go`, `cmd/theora/console_inbox_test.go`, `cmd/theora/console_write.go`, `cmd/theora/console_write_test.go`, `cmd/theora/console_api.go`, `cmd/theora/ui.go`, `cmd/theora/console/console.js`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_notices_test.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_poll_test.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/telegram_test.go`, `cmd/theora/tasks.go`, `cmd/theora/tasks_test.go`, `cmd/theora/main.go`, `core/store/telegram.go`, `core/store/telegram_test.go`, `docs/core/design/17-05-maestro.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-11-console.md`, `docs/core/design/10-cli.md`, `docs/core/design/13-security.md`, `docs/core/OPERATOR-BRIEF.md`. touches: `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, `cmd/theora/console/console.js`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/tasks.go`, `core/store/telegram.go`, `docs/core/design/17-05-maestro.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-11-console.md`, `docs/core/design/10-cli.md`, `docs/core/design/13-security.md`, `docs/core/OPERATOR-BRIEF.md`.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.11-2·§17.11-4·§17.11-5·§10을 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

`goal-review`는 등록 때 엔진이 덧붙인다.

## 4. 이 Goal 밖

- 2.6의 항목.
- 자주 승인되는 argv 패턴이 쌓이면 `run_allow`에 넣는 것은 사람의 설정 결정이다(2026-10-16 `["node"]`가 그 예).
