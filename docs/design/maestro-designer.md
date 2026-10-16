# Maestro가 설계자와 상의해 사람에게는 환경·결정만 넘긴다 (maestro-designer)

막힌 Task를 Maestro가 풀지 못할 때 지금은 전부 사람에게 넘긴다. 이 Goal 뒤에는 Maestro가 범위 안의 경로 확장을 스스로 승인하고, 설계 판단이 필요한 것은 같은 Task의 Maestro 자리에서 도는 설계자 상담 run에 묻고 그 답을 지시로 실행한다. 사람에게는 환경·자격·비용·사용자 화면 선택과 설계자도 못 푼 것만 간다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** "Maestro가 설계담당이랑 논의하면서 사용자에게 escalate하지 않고 대응하게끔 해보자. 지금 어차피 escalate 오면 (운영 세션)에게 맡기고 있거든." conductor를 새로 두는 안은 측정 뒤 접었다: 빠진 것은 계층이 아니라 범위를 넓힐 권한과 설계 맥락이고, 둘 다 designer 역할이 이미 가진 것이다.

**측정 (운영 DB 읽기 전용, 2026-10-16, Maestro `escalate` 결과 88건 중 2026-10-12 이후 41건).**
| 유형 | 건수 | 내용 | 사람이 한 일 |
| --- | --- | --- | --- |
| A 범위 승인 | 15 | Goal 설계 파일에 적힌 경로가 등록 카드 `allowed`·`touches`에 없음 | `goal update`로 경로 추가 (2~3분) |
| B 예산 파일 | 6 | `theora.budget.json` 상향 | line-auto-grant 착륙으로 사라짐 |
| C 환경·검증 | 16 | 브라우저·IME·Windows fixture·gate 호스트·자산 | 8건은 설계 답(검증 시점 변경·fixture Goal), 8건은 호스트 실행 ([approved-run](approved-run.md)) |
| D 설계 모순 | 4 | 두 문서가 충돌, 어느 쪽이 의도인지 | 설계 의도로 답 |

A·D와 C의 절반(27건)은 설계 파일과 코드를 읽을 수 있는 역할이 답할 수 있었다. 사람의 답은 전부 `operator_action: update_goal`(`by: human`) 뒤 같은 attempt 계속(`continued_from`)이었다.

**바뀐 뒤.**
- Maestro가 범위 안의 경로 확장을 직접 승인한다(재량 (d), 2.1절). A유형은 escalate 없이 `update_goal` → `answer`로 끝난다.
- Maestro의 `escalate`에 `to`가 생긴다. 새 호출의 기본은 `designer`다. 엔진은 그 Task에 **stage `maestro`·역할 designer**의 상담 run을 돌리고, 설계자의 `reply`는 `by: designer`의 operator message가 되어 다음 Maestro run이 사람의 지시와 같은 규칙으로 실행한다(2.3절). 상담 run은 stage가 `maestro`이므로 attempt 이력·blocking 기준·retro 대기 계산의 기존 `stage != maestro` 필터가 그대로 제외한다.
- 사람에게 가는 것은 `to: human`(환경·자격·비용·사용자 화면 선택·보안), 설계자의 `escalate`, 같은 blocked에 상담 2회를 다 쓴 뒤의 세 번째 `to: designer`, 기존 Maestro 한도다. 받은편지함·Telegram은 이것만 보인다. 설계자의 답은 "🧭 설계자 결정"으로 사후에 보이고 이의는 `tell`로 뒤집는다.
- 바뀌지 않는 것: Maestro 자동 run 상한 10회·tell 실패 상한 3회(§17.5), needs_input 답이 같은 attempt를 잇는 경로, 설계 채팅 화면, 이미 저장된 `to` 없는 escalate(사람 넘김 그대로).
- 착륙 순서: 세 Task가 모두 착륙하기 전에는 동작이 바뀌지 않는다. 마지막 Task(`consult-activate`)가 기본 `to`·넘김 판정·계약을 한꺼번에 켠다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인: 다음 10건의 Maestro escalate 중 `to: human`과 설계자 escalate만 받은편지함에 오는지, `runs`에서 `maestro_trigger.kind = "consult"`인 run과 그 뒤 `kind = "message"`인 Maestro run이 짝으로 생기는지, 그 뒤 implement run의 `continued_from`이 원래 implement run을 가리키는지 본다. 설계자 답으로 풀린 Task의 비율을 §17.5 관측에 적는다.

## 1. 부족한 것

1-1. **Maestro는 허용 경로를 넓히지 못한다.** `roles/maestro/agent.md` 25행 "Never quietly broaden allowed paths", `docs/core/design/17-05-maestro.md` 16행의 계속 escalate 목록에 "touches를 크게 벗어나는 경로·새 파일". 그러나 A유형 15건은 전부 Goal 설계 파일이 이미 적은 경로였고 사람의 답은 매번 "추가"였다. §3.5가 이미 허용하는 변경은 지금도 `answer`한다(`roles/maestro/agent.md` 23행, `docs/core/design/03-budgets.md` 57–64행).

1-2. **escalate의 목적지가 하나다.** tool schema `escalate{reason}` (`core/agent/maestro.go:30`), `MaestroResult`에 목적지 없음(`:13–19`). 엔진은 succeeded Maestro run의 `action = 'escalate'`를 곧 사람에게 넘긴 것으로 본다: `core/store/maestro_status.go:76–77` (`MaestroHandedOver`), `cmd/theora/telegram_notices.go:134–135`, `cmd/theora/console_snapshot.go:295·322`.

1-3. **operator message의 `by`는 `human`·`maestro`뿐이다.** `core/store/actions.go:21–26` `checkBy`. Maestro 시작 조건은 `by`를 가리지 않고 가장 최근 `operator_message` note를 trigger로 쓴다(`core/engine/maestro_tell.go:53–63`, `core/store/maestro.go:56–61`). 메시지가 붙은 run보다 최신인 비-Maestro run이 있으면 trigger를 버린다(`maestro_tell.go:68–71`).

1-4. **설계자 역할은 설계 채팅 run에서만 돈다.** `core/engine/designer.go:29` `startDesigner` ← `PendingDesignTurn`; 등록된 채팅은 새 턴을 거부한다(`core/store/design_chats.go:198–200`). 역할 문자열은 `agentSpec(ctx, a, role)`로 주어지고 모델은 역할로 고르지만(`core/engine/stages.go:95–101`, `:179–183` `agentModel`), provider는 stage로 고른다(`core/engine/provider.go:79–87`). Task 실행 이력은 `stage != "maestro"`로 Maestro만 뺀다: `core/engine/budget.go:15–22` `currentAttemptRuns`, `core/engine/restart.go:136–143` `taskAttemptRuns`, `core/engine/inherit.go:242–270` `latestBase`, `core/engine/maestro.go:52–66` `MaestroBlockingRun`, `core/store/retro_waits.go:47–57` `nextTaskRun`. 그래서 상담 run을 다른 stage로 두면 이 전부를 고쳐야 하고, stage `maestro`로 두면 아무것도 고치지 않는다.

1-5. **agent의 종료 tool 분기는 역할로 고정돼 있다.** `core/agent/loop.go:449–458` `dispatchTerminal`은 `designer`면 `designerCall`(`core/agent/designer.go:69–112`, `update_goal`·`escalate` 없음)로 보내고, `maestroCall`은 `answer`·`retry`·`add_goal` 등도 받는다(`core/agent/maestro.go:77–87`). `toolGuidance`(`loop.go:144–153`)와 `addGuidance`(`core/agent/skills.go:100–106`)는 역할별 안내·skill을 붙인다.

1-6. **Maestro packet에 Goal 설계 본문이 없다.** `core/engine/maestro_packet.go:38`은 제목·spec·등록 JSON만 넣는다. `MaestroNotices`는 Task의 가장 최근 Maestro run 하나만 보고 진행 중이면 빈 결과로 둔다(`core/store/maestro_status.go:22–29`). 상담 답 직후 Maestro가 시작하면 결정 알림이 사라진다.

## 2. 설계

### 2.1 Maestro 재량 (d): 범위 안의 경로 확장

§17.5 Maestro 재량에 (d)를 더한다. §3.5가 덮는 변경은 지금처럼 `update_goal` 없이 `answer`한다. 그 밖에 구현자가 요청한 경로가 다음 둘 중 하나이고 Goal 설계 파일의 절이 그 변경을 요구하면 Maestro는 `update_goal`로 그 Task의 `allowed`와 `touches`에 경로를 더한 뒤 `answer`한다:
- (i) Goal 설계 파일의 그 Task 단락 "변경 허용 경로"에 있는 경로(새 패키지·새 파일이라도).
- (ii) 그 Task의 `touches`가 이미 가리키는 패키지(디렉터리 접두사)의 파일, 또는 그 패키지의 기존 테스트 파일(`_test.go`·`.mjs`).

(i)·(ii)가 우선한다. 계속 escalate하는 것: 설계에 없고 기존 대상 패키지에도 속하지 않는 새 패키지·디렉터리, 새 의존성, 플랫폼 분기, goroutine, 사용자에게 보이는 동작·화면, 비용, 자격·보안, 설계 문제를 우회하는 패치. `answer` 첫 줄에 더한 경로와 근거 절을 적는다. `update_goal`의 `operator_action` note(`by: maestro`)와 "🧭 Maestro 결정" 카드가 기록이며 리뷰어가 범위를 다시 본다.

### 2.2 `escalate{reason, to?}`

`to`는 `"designer"` 또는 `"human"`. 잘못된 값은 tool_error 후 계속. 결과 JSON에는 항상 `"to"`를 쓴다(새 호출이 생략하면 기본값을 채워 저장). `Spec.ConsultEnabled`가 거짓이면 schema의 enum은 `human`뿐이고 `designer`는 tool_error이며 기본값은 `human`이다; 참이면 둘 다 받고 기본값은 `designer`다. 엔진은 `consultOn`(2.6)을 이 flag로 넘긴다. `Spec.Consult`(상담 run)에서는 `ConsultEnabled`와 무관하게 enum이 `human`뿐이고 생략도 `human`이다(설계자는 설계자에게 넘기지 못한다). **이미 저장된 `to` 없는 결과는 `human`으로 읽는다**(과거 사람 넘김을 상담으로 바꾸지 않는다). `MaestroResult`에 `To`. `human`은 환경(자격·PATH·호스트·사용자 checkout), 비용(모델·effort·tier), 자격·보안, 사용자에게 보이는 동작·화면 선택, 설계자가 이미 답한 같은 질문을 다시 올릴 때, 그리고 `request_run` 뒤([approved-run §2.1](approved-run.md))다. 그 밖은 `designer`다.

### 2.3 설계자 상담 run

**정체.** stage `maestro`, 역할 `designer`, 첫 note `{"maestro_trigger":{"kind":"consult","message_seq":0,"consult_of":<escalate한 Maestro run id>}}`. 자동 횟수(`CountAutomaticMaestroRuns`는 `automatic`만 센다)에 들지 않고, `stage != "maestro"` 필터(1-4)가 전부 제외하며, `MaestroRuns`·`# Maestro so far`에는 보인다. worktree는 Maestro와 같은 `.theora/worktrees/maestro`(detached at `goalHead`, run 뒤 삭제). `e.maestro` 슬롯을 그대로 쓴다(한 번에 하나, 슬롯 밖, §17.10-2 재빌드 대기 중 보류, `readWorkersActive`·`stop`(30s) 포함).

**시작 조건** (`e.consultOn`이 참일 때, `startMaestro`의 후보 선정에 더한다; 자동·메시지 후보보다 앞선다). Task의 blocking run B(`MaestroBlockingRun`) 뒤에서 가장 최근의 succeeded stage `maestro` run M이 (a) 상담 run이 아니고, (b) 결과가 `escalate` `to: designer`이며, (c) `consult_of = M.ID`인 상담 run 중 **일시 실패가 아닌 것**(running·succeeded·`budget_exhausted`·`no_progress`·`compaction_failed`·`tool_denied`·`internal_error`)이 없고, (d) B 뒤 상담 run 수(일시 실패 `provider_unavailable`·`provider_rejected`·`interrupted` 제외)가 2 미만일 때 상담 run을 시작한다. `ConsultOf`도 일시 실패를 세지 않으므로 일시 실패 뒤 같은 M에 다시 시작한다. (c) 때문에 한 escalate에 상담은 하나이고, 상담 답 뒤에는 그 답을 처리하는 Maestro run(메시지 trigger)이 먼저 돈다(`messageMaestro`가 상담 run의 note를 보고 시작하며, 그 전에 다른 상담이 끼지 않는다). Maestro가 그 답을 받고 다시 `to: designer`로 escalate하면 새 M이 되어 두 번째 상담이 시작한다. (d)에 걸리면 상담 없이 사람에게 간다(넘김 판정). (e) B에 소진되지 않은 명령 요청이 없다: `store.RunRequestOpen(ctx, ref)`가 B의 note 중 `run_request`가 있고 그 `events.seq`를 `request`로 가리키는 `run_approval{approve:false}`도 `run_result`도 없는 것을 찾는다([approved-run §2.1](approved-run.md)의 note 형식; 그 Goal 착륙 전에는 note가 없어 항상 거짓). 승인 대기 중 사람의 tell로 새 Maestro run이 `to: designer`로 escalate해도 상담이 시작하지 않는다.

**packet.** Maestro packet(`maestroInput`) 전체 + `# Design`(Goal의 `design` 본문, 200 KiB 상한) + `# Escalation`(M의 reason 원문과 run id) + `# Finish`("설계 의도로 결정한다. 등록본을 바꿔야 하면 update_goal 뒤 reply. 사용자가 정할 일이면 escalate. 정확히 하나의 종료 tool."). `# Operator messages`는 note JSON 원문이라 `"by":"designer"`·`"human"`·`"engine"`이 구별된다.

**agent.** `Spec.Consult bool`. 참이면 `specTools`는 `read_file`·`list_dir`·`search`·`update_goal`·`reply`·`escalate`만 주고(skill 없음), `dispatchTerminal`은 역할이 `designer`라도 `maestroCall`로 보내며, `maestroCall`은 Consult에서 `answer`·`retry`·`grant_budget`·`close_goal`·`add_goal`·`restart`를 tool_error("not available in consult")로 거부한다. `toolGuidance`는 Consult 전용 안내(`consultToolInstructions`)를 붙이고 `addGuidance`는 skill을 붙이지 않는다. `prepareSpec`의 역할 허용과 `repositoryRoles`(AGENTS.md 블록)는 designer 그대로다. 엔진은 `agentSpec(ctx, a, "designer")`에 `Consult: true`를 준다. 요청 provider·모델은 이미 역할로 고른다(`core/engine/stages.go:100–109`). 인증 대기(`pauseAuth`·`authRole`, `core/engine/provider.go:79·138`)는 stage로 역할을 고르므로 `attemptState.role`(상담이면 `designer`, 비면 stage 규칙)을 보게 한다. 대기 자체는 지금처럼 전역이다(`authPaused`·`canStart`, `provider.go:186`, `scheduler.go:82`): 상담의 `provider_rejected`는 엔진 전체를 멈추되 감시·해제 기준이 designer의 provider·fallback 자격 파일이 된다. 예산은 설계 채팅 턴과 같은 상수(`designTurnTokens`·`designTurnDuration`).

**종료.** `reply` → `store.FinishConsultReply(ctx, runID, result, usage, text)`: run 종료(`succeeded`, 결과 JSON)와 같은 run의 `operator_message{by: designer, text}` note를 **한 transaction**으로 남긴다(`checkBy`에 `designer`; note 쓰기가 실패하면 종료도 rollback되어 run은 running으로 남고 재시작 시 `interrupted`로 닫혀 같은 M에 다시 상담한다 — 지시가 저장되지 않았으므로 놓치는 것이 없다). 다음 tick의 `messageMaestro`가 trigger `kind: "message"`로 Maestro를 시작한다. Maestro는 설계자 메시지를 사람의 지시와 같이 실행한다. `escalate`(상담 run, `to`는 `human`만, 2.2) → 보통의 run 종료로 결과 JSON에 남고 사람에게 넘어간다. `update_goal`은 Maestro와 같은 `maestroActions.UpdateGoal`.

**넘김 판정** (`MaestroHandedOver`, `TaskHandedOver`, Telegram, 받은편지함, `status`가 모두 이것을 쓴다). blocking run B 뒤에 다음 중 하나가 있으면 참:
- succeeded stage `maestro` run의 `escalate`로 `to`가 `human`이거나 없음(상담 run의 escalate 포함), 단 [approved-run §2.1](approved-run.md)의 소진 규칙이 착륙한 뒤에는 소진되지 않은 것만;
- **미처리** `to: designer` escalate — B 뒤 가장 최근의 succeeded 비상담 Maestro run M의 결과가 `escalate` `to: designer`이고 `consult_of = M.ID`인 상담 run(일시 실패 제외)이 없는데 — 시작 조건 (d)가 거짓(상담 2회 소진). 이미 상담에 연결된 escalate는 세지 않으므로 `M1 → 상담1 reply → M2 → 상담2 reply` 직후와 그 답을 처리하는 Maestro 실행 중에는 거짓이고, 그 Maestro가 다시 designer로 escalate하면 참이다;
- `limit reached` note가 B 이후 그 Task의 어느 run에든 있음(자동 한도는 B에, tell 실패 한도는 메시지가 붙은 run에 붙는다, `maestro_tell.go:20`).
그 밖(`to: designer`이고 상담이 아직 없거나 진행 중이거나 답했고 Maestro가 아직 처리 전)은 거짓이다.

**실패.** 상담 run이 일시 실패(`provider_unavailable`·`provider_rejected`·`interrupted`)로 끝나면 (c)·(d) 어디에도 세지 않고 조건이 그대로라 `canStart`가 풀리면 같은 M에 다음 tick에 다시 시작한다. 일반 실패(`budget_exhausted`·`no_progress`·`compaction_failed`·`tool_denied`·`internal_error`)는 (d)에 세고 (c)를 막는다; 엔진은 `store.FinishConsultFailure(ctx, runID, failure, usage)`로 run 종료와 그 run의 `operator_message{by: engine, text: "consult failed: <failure>"}`를 **한 transaction**으로 남겨(note 쓰기가 실패하면 종료도 rollback되어 run은 running으로 남고 재시작 시 `interrupted`로 닫혀 일시 실패 규칙으로 다시 시작한다) 다음 tick에 `messageMaestro`가 Maestro를 깨우고, Maestro가 다시 판단한다(다시 `to: designer`면 (d)가 남아 있을 때 두 번째 상담, 아니면 `to: human`). 그래서 상담 실패로 Task가 멈추지 않는다. 시작 시 `resetMaestro`가 열린 maestro run을 `interrupted`로 닫는 규칙 그대로이며, 그것은 일시 실패라 다시 시작한다.

**알림.** `MaestroNotices`(최신 run 하나)는 그대로 두고, 새 조회 `ConsultDecisions(ctx, goalID)`가 `consult` trigger note가 있고 `reply`로 끝난 run마다 `{Task, RunID, Text, At}`를 돌려준다(최신 run과 무관). 받은편지함: Task가 done·closed가 아니면 kind `decision` 카드 "🧭 설계자 결정"(첫 줄). Telegram(§17.11-4 표): 키 `consult:<goal>/<task>:<run id>`로 "🧭 설계자 결정 T-<n> | <제목>" + 답(1,500자) + "이의가 있으면 UI의 지시(tell)로 알려 주세요"(키로 중복 제거되므로 다음 Maestro가 먼저 시작해도 정확히 한 번 간다). 상담 `escalate`는 기존 `maestro:` escalate 행(넘김 판정 참일 때). `theora status`의 `MAESTRO` 절은 상담 reply·escalate를 `<goal>/<task>  consult: <첫 줄>`로 보인다.

**approved-run과의 우선순위.** `request_run` 뒤 escalate는 `to: human`이어야 하므로(agent 검증, approved-run §2.1) 명령 승인 대기 중 상담이 시작하지 않는다.

### 2.4 역할 계약

- `roles/maestro/agent.md`: 재량 (d)(2.1의 두 조건·우선순위·answer 첫 줄 규칙), `escalate`의 `to` 선택 기준(2.2), "Human messages are instructions" 절을 "Human and designer messages are instructions"로 — 설계자 메시지도 지시이며 DESIGN·TASKS와 충돌하면 `escalate` `to: human`(설계자에게 되묻지 않는다). 같은 질문을 설계자에게 두 번 올리지 않는다.
- `roles/designer/agent.md`에 절 `## Consult` 추가(4,000–18,000자 유지): packet에 `# Escalation`이 있으면 상담이다. Goal 설계 본문(`# Design`)의 의도로 결정한다. 등록본을 바꿔야 하면 `update_goal` 뒤 `reply`. `reply` 첫 줄은 결정 한 문장, 이어서 근거 절과 Maestro가 할 동작(답할 내용·경로 추가·후속 Goal). `escalate`는 결정이 사용자의 것일 때만: Goal의 결과(§0) 변경, 사용자에게 보이는 동작·화면, 비용, 환경. 초안·save_draft·skill은 쓰지 않는다.

### 2.5 문서

- `docs/core/design/17-05-maestro.md`: Maestro 재량 문단에 (d); tool 표 `escalate` 행에 `to`; "설계자 상담" 문단(2.3 요약: 정체·시작 조건·packet·tool·넘김 판정·2회 상한·알림); `MAESTRO` 절 설명에 consult 행.
- `docs/core/design/07-agent.md` tool 표: `escalate` 행에 `to`, 상담 run의 tool 집합 한 행(`Spec.Consult`).
- `docs/core/design/17-11-console.md`: 받은편지함 문단에 "🧭 설계자 결정"(`ConsultDecisions`); Telegram 표에 `consult:` 행.
- `docs/core/design/17-18-telegram-handoff.md` 규칙 2: "Maestro escalate" → "사람에게 넘긴 escalate(§17.5 넘김 판정)".
- `docs/core/OPERATOR-BRIEF.md` 4절: 사람은 `to: human`·설계자 escalate·한도만 본다.

### 2.6 착륙 순서

세 Task가 각각 착륙해도 엔진이 그대로 돌아야 한다(브리프 2절). 스위치는 `core/engine/consult.go`의 상수 `consultOn`(Engine 필드 `consultOn`의 초기값; 테스트는 필드를 켠다) 하나다. 거짓이면 엔진은 `Spec.ConsultEnabled: false`를 주어 agent가 `to: designer`를 schema에서 빼고 tool_error로 거부하며(2.2), 상담 후보 선정(2.3)도 돌지 않는다. 그래서 `escalate-to`·`consult-run` 착륙 상태에서는 저장되는 `to`가 전부 `human`이고 넘김 판정·알림이 지금과 같다. `consult-activate`가 `consultOn`을 참으로 바꾸고 계약·알림·문서를 같은 Task에 넣어 한꺼번에 켠다.

### 2.7 하지 않는 것

- 상담을 설계 채팅 화면의 턴으로 보이는 것(등록된 채팅은 읽기 전용, 1-4). Task 로그에 stage `maestro` run(모델은 designer 것)으로 보인다.
- 설계자의 `add_goal`·`retry`·`grant_budget`. 필요하면 reply로 Maestro에게 시킨다.
- `budget_exhausted` blocked의 상담. §3.6 판단은 Maestro 몫 그대로다.
- 새 runs.stage 값·schema 재구성.
- 호스트에서 명령을 실행해야 하는 escalate — [approved-run](approved-run.md).

## 3. Task

1. **`escalate-to` — escalate에 목적지를 두고 설계자 메시지·상담 run을 store와 agent가 안다** — 이 Goal 2.2·2.3(정체·agent·종료·넘김 판정·`ConsultDecisions`)·2.6, DESIGN §17.5(Maestro tool 표·넘김), §17.3 store, §7.3 tool 표. 부족한 것: 1-2, 1-3, 1-5, 1-6(알림 조회). 완료 조건:
   - `core/agent`: `escalate` schema에 선택 `to`(`Spec.ConsultEnabled`에 따라 enum `human` 또는 `human`·`designer`); 결과 JSON에 항상 `"to"`(생략 → 거짓이면 `human`, 참이면 `designer`); `MaestroResult.To`; `Spec.Consult`의 tool 집합·`dispatchTerminal`·`maestroCall` 거부 목록·`consultToolInstructions`·skill 없음. `TestEscalateToStored`(`ConsultEnabled` 거짓: 생략 → `"to":"human"`, `designer` → tool_error 후 계속; 참: 생략 → `"to":"designer"`, 둘 다 저장, 그 밖 → tool_error 후 계속; `Consult` 참: 생략 → `human`, 명시 `designer` → tool_error 후 계속), `TestConsultToolSet`(`agent.Run`에 scripted provider와 실제 `roles/designer/agent.md`: 허용 tool 6개만 schema에 있고 `update_goal` 뒤 `reply`가 종료되며, `answer`·`add_goal`·`skill`·`save_draft` 호출은 tool_error 후 계속, guidance에 `consultToolInstructions`가 있고 designer 채팅 안내·skill 블록이 없다).
   - `core/store`: `checkBy`에 `designer`·`engine`(`TestTellByDesigner`: `Tell(by=designer)`·`Tell(by=engine)` 성공, `Answer(by=designer)`는 `ErrInvalidBy`); `RecordMaestroTrigger`가 `consult`와 `consult_of`를 받음; `CountConsultRuns(ctx, ref, afterRunID)`(stage `maestro`·`consult` trigger·일시 실패 제외); `ConsultOf(ctx, maestroRunID) (bool, error)`(일시 실패 제외); `RunRequestOpen(ctx, ref)`(`TestRunRequestOpen`: 손으로 넣은 `run_request`·`run_approval`·`run_result` note로 열림·거부·결과·없음 네 경우); `FinishConsultReply`·`FinishConsultFailure`(`TestFinishConsultAtomic`: 각각 종료(결과 JSON)와 `operator_message{by: designer|engine}`가 함께 남고, note 쓰기 실패를 주입하면 run이 running 그대로이고 결과도 없음); `MaestroHandedOver`가 2.3 넘김 판정대로(`TestMaestroHandedOverByDestination`: `to` 없는 옛 결과 → true; `to: human` → true; `to: designer`·상담 없음 → false; 상담 run `reply` 뒤 Maestro 처리 전 → false; 상담 run `escalate` → true; `M1→상담1 reply→M2→상담2 reply` 직후 → false; 그 뒤 M3 `to: designer` → true; `limit reached` note가 B가 아닌 뒤 run에 있어도 true); `ConsultDecisions`(`TestConsultDecisionsOutliveNextMaestro`: 상담 `reply` 뒤 새 Maestro run이 running이어도 결정이 반환된다).
   - 구현자는 `go test ./core/agent ./core/store -run 'Escalate|Consult|TellBy|HandedOver' -count=1` 원문을 남긴다.
   - 변경 허용 경로: `core/agent/maestro.go`, `core/agent/maestro_test.go`, `core/agent/types.go`, `core/agent/loop.go`, `core/agent/loop_test.go`, `core/agent/skills.go`, `core/agent/designer.go`, `core/store/actions.go`, `core/store/actions_test.go`, `core/store/maestro_status.go`, `core/store/maestro_status_test.go`, `core/store/maestro.go`, `core/store/maestro_test.go`, `core/store/runs.go`, `core/store/runs_test.go`. touches: `core/agent/maestro.go`, `core/agent/types.go`, `core/agent/loop.go`, `core/agent/skills.go`, `core/store/actions.go`, `core/store/maestro_status.go`, `core/store/maestro.go`, `core/store/runs.go`.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.5·§17.3·§7.3을 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

2. **`consult-run` — 엔진이 설계자 상담 run을 Maestro 자리에서 돌리고 답을 Maestro 지시로 잇는다** — 이 Goal 2.3(시작 조건·packet·실패)·2.6, DESIGN §17.5(시작 조건·packet), §17.10-2. 부족한 것: 1-4, 1-6(packet). deps: `escalate-to`. 완료 조건:
   - 새 `core/engine/consult.go`: 상수·Engine 필드 `consultOn`(이 Task에서는 거짓; `Spec.ConsultEnabled`로 전달), `startMaestro` 후보 선정에 상담 후보(2.3 시작 조건 (a)–(e)), `agentSpec(ctx, a, "designer")` + `Consult`, `attemptState.role`과 `authRole`·`pauseAuth`의 역할 분기, trigger note, packet(`agent.MaestroPacketInput`에 `Design`·`Escalation`; `core/agent/maestro_packet.go`가 `# Design`·`# Escalation` 절을 쓴다), `reply` → `FinishConsultReply`, 일반 실패 → `FinishConsultFailure`, 일시 실패 재시작.
   - `TestE2EMaestroConsultsDesigner`(`core/engine/consult_test.go`, scripted provider, fixture가 `consultOn`을 켠다): needs_input → Maestro `escalate{to: designer}` → stage `maestro` run이 하나 더 생기고 첫 note가 `maestro_trigger{kind: consult, consult_of: <M>}`, packet에 `# Design`(Goal design 본문)·`# Escalation`(reason)이 있고 Spec의 모델은 `roles.designer`의 것 → 설계자 `update_goal`(allowed 추가) 뒤 `reply` → 상담 run에 `operator_message{"by":"designer"}` → 다음 Maestro run의 `maestro_trigger.kind = "message"`, packet `# Operator messages`에 그 note → Maestro `answer` → 다음 implement run의 `continued_from`이 원래 implement run이고 attempt·round·base·worktree가 유지되며 packet에 `# Operator answer`. 그동안 `TaskHandedOver`는 false, `CountAutomaticMaestroRuns`는 상담을 세지 않는다.
   - `TestConsultOffKeepsHandover`(`consultOn` 거짓: Maestro schema에 `designer` 없음, 저장되는 `to`는 `human`, escalate → `TaskHandedOver` true, 상담 run 없음), `TestConsultOnePerEscalate`(상담 `reply` 뒤 Maestro가 아직 돌기 전 tick에서 두 번째 상담이 시작하지 않고 Maestro가 먼저 시작한다; reply 저장 직후 엔진 재시작 → 재상담 없이 메시지 Maestro가 시작한다), `TestConsultFailureWakesMaestro`(상담 `no_progress` 실패 → 같은 transaction의 `operator_message{"by":"engine"}` → 다음 tick에 Maestro run(kind `message`) → 다시 `to: designer` → 두 번째 상담; tick만으로. note 쓰기 실패 주입 → run running 유지 → 엔진 재시작 뒤 `interrupted` → tick만으로 같은 M에 다시 시작), `TestConsultCapHandsToHuman`(같은 B 뒤 상담 2회를 tick만으로 — 그중 하나는 `no_progress` 실패 — 세 번째 `to: designer`에 상담 run 없음, `TaskHandedOver` true, `MaestroBlockingRun`은 B 그대로), `TestConsultEscalateHandsToHuman`(상담 `escalate` — 생략과 명시 `human` — → 결과에 `"to":"human"`, `TaskHandedOver` true, Maestro run·상담 run 추가 없음), `TestConsultTransientRestarts`(`provider_unavailable`·`provider_rejected`·`interrupted` 각각 → (c)·(d)에 세지 않고 `canStart` 뒤 같은 M에 다시 시작; `provider_rejected`의 전역 대기는 designer의 provider·fallback 자격 파일 변경으로 풀리고 Maestro provider의 자격 변경으로는 풀리지 않는다), `TestRunRequestBlocksConsult`(fixture: 앞선 succeeded `to: human` Maestro run E와 B의 `run_request{maestro_run: E.ID}` note → `TaskHandedOver` true; 그 뒤 tell → Maestro `escalate{to: designer}` → 상담 run 없음; `run_result{request: <seq>}` note를 넣으면 다음 tick에 상담 시작), `TestConsultHoldsDuringRebuild`(`switching` 중 시작하지 않고 진행 중이면 교체가 기다린다), `TestConsultRunsClosedAtStart`(엔진 시작 시 열린 상담 run → `interrupted`, 다음 tick에 다시 시작).
   - 기존 `TestE2EMaestroAnswersQuestion`·`TestE2EMaestroRepliesToTell`·`TestE2EMaestroRunLimit`·`TestTellFailureLimit`가 단언을 바꾸지 않고 통과한다.
   - 구현자는 `go test ./core/engine -run 'Consult|Maestro' -count=1` 원문을 남긴다.
   - 변경 허용 경로: `core/engine/consult.go`, `core/engine/consult_test.go`, `core/engine/maestro.go`, `core/engine/maestro_packet.go`, `core/engine/maestro_tell.go`, `core/engine/provider.go`, `core/engine/provider_test.go`, `core/engine/stages.go`, `core/engine/types.go`, `core/agent/maestro_packet.go`, `core/agent/maestro_packet_test.go`, `core/agent/types.go`. touches: `core/engine/consult.go`, `core/engine/maestro.go`, `core/engine/maestro_packet.go`, `core/engine/provider.go`, `core/engine/stages.go`, `core/agent/maestro_packet.go`.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.5·§17.10-2를 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

3. **`consult-activate` — 기본 목적지를 designer로 켜고 받은편지함·Telegram·status·계약·문서를 맞춘다** — 이 Goal 2.1·2.2(기본값)·2.3 알림·2.4·2.5·2.6, DESIGN §17.11-2·§17.11-4·§17.18. 부족한 것: 1-1, 1-2. deps: `consult-run`. 완료 조건:
   - `core/engine/consult.go`의 `consultOn` 상수를 참으로 바꾼다. `TestConsultOffKeepsHandover`는 fixture가 명시적으로 끈 상태로 유지하고, 새 `TestConsultOnByDefault`(기본 Engine의 Maestro schema에 `designer`가 있고 생략 → `"to":"designer"`)를 더한다.
   - `TestInboxShowsConsultDecision`(`cmd/theora`: 상담 `reply` run → kind `decision` 카드 제목 "🧭 설계자 결정", 첫 줄; 그 뒤 Maestro run이 running이어도 남는다; Task done → 없음), `TestTelegramNotifiesConsultDecision`(`consult:` 키로 한 번, 상담 답 → 후속 Maestro 시작·종료 → 첫 조회 순서에서도 정확히 한 번), `TestTelegramWaitsForConsult`(Maestro `escalate{to: designer}` → ❓·🧭 escalate 메시지 없음; 상담 `escalate` → 🧭 메시지), `TestStatusShowsConsult`(`MAESTRO` 절 `consult:` 행).
   - `roles/maestro/agent.md`·`roles/designer/agent.md`가 2.4대로 바뀌고 §12 길이 범위를 지킨다(리뷰어가 diff로 확인). `docs/core/design/17-05-maestro.md`·`07-agent.md`·`17-11-console.md`·`17-18-telegram-handoff.md`·`docs/core/OPERATOR-BRIEF.md`가 2.5대로 바뀐다.
   - 구현자는 `go test ./core/engine ./cmd/theora -run 'ConsultO|Inbox|Telegram|Status' -count=1` 원문을 남긴다.
   - 변경 허용 경로: `core/engine/consult.go`, `core/engine/consult_test.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_inbox.go`, `cmd/theora/console_inbox_test.go`, `cmd/theora/console/console.js`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_notices_test.go`, `cmd/theora/telegram_handover_test.go`, `cmd/theora/telegram_test.go`, `cmd/theora/output.go`, `cmd/theora/output_test.go`, `roles/maestro/agent.md`, `roles/designer/agent.md`, `docs/core/design/17-05-maestro.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-11-console.md`, `docs/core/design/17-18-telegram-handoff.md`, `docs/core/OPERATOR-BRIEF.md`. touches: `core/engine/consult.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_inbox.go`, `cmd/theora/console/console.js`, `cmd/theora/telegram_notices.go`, `cmd/theora/output.go`, `roles/maestro/agent.md`, `roles/designer/agent.md`, `docs/core/design/17-05-maestro.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-11-console.md`, `docs/core/design/17-18-telegram-handoff.md`, `docs/core/OPERATOR-BRIEF.md`.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.11-2·§17.11-4·§17.18을 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

`goal-review`는 등록 때 엔진이 덧붙인다.

## 4. 이 Goal 밖

- 2.7의 항목.
- 상담 run의 비용·답 품질 측정은 착륙 뒤 §17.5 관측에 적고, 2회 상한·설계자 모델은 그 뒤 정한다.
