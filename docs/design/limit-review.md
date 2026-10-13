# 상한에 닿으면 Maestro가 타당성을 보고 승인한다 (limit-review)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적 (사용자 결정 2026-10-13).** 상한에 닿는 일을 사람이 매번 승인하지 않는다. 토큰·시간 예산이든 코드 줄 수 예산이든, 상한에 닿으면 Maestro가 "상한에 닿은 이유가 타당한가"를 보고 승인하거나 거부한다.
- 토큰·시간: 같은 곳을 맴돌며 토큰만 쓰면 거부, 정상적으로 진행 중이면 허용. **횟수 제한 없음** (사용자 선택).
- 코드 줄 수: 코드가 괜히 커졌는지·비대한지·방향이 맞는지 보고 결정. **수치 기준 없이** diff 내용으로 판단 (사용자 선택).

**관측.**
- 코드 줄 수 상한(`theora.budget.json`, DESIGN §3.1 "막히면 그 Task가 측정값으로 올린다")에 막힌 Task는 그 파일이 허용 경로에 없으면 `needs_input`으로 묻고, Maestro는 §17.5 (b) "touches에 `core/policy/`가 있을 때" 조건을 만족하지 못해 사람에게 올린다. 이 조건은 상한이 `core/policy` 코드에 있던 때의 것이다. 2026-10-10 이후 Maestro run 2167·3742·3745·3921이 이 이유로 escalate했다.
- 반대로 설계가 `theora.budget.json`을 허용 경로에 미리 넣은 Task는 아무 검토 없이 상한을 올린다.
- 토큰·시간 예산(`limits.max_total_tokens`·`max_run_duration`, §7.6)에 닿은 implement run(`budget_exhausted`, `Budget: "limit"`)은 attempt 실패로 세어 다음 attempt로 넘어간다 (`core/graph/transition.go:165`). worktree와 대화는 이어받는다 (`keepsTalk`, `core/engine/inherit.go:383`). 판단 없이 attempt 수(기본 3)만큼 자동으로 늘어나고, 다 쓰면 blocked → Maestro는 상한 증액을 escalate하고(`roles/maestro/agent.md` budget_exhausted 항) 운영 세션이 전역 설정을 올린 뒤 엔진을 재시작한다.

**결정.**
1. 토큰·시간: implement run의 `budget_exhausted`(`Budget: "limit"`)는 attempt를 쓰지 않고 Task를 `blocked`(`budget_exhausted: …`)로 둔다. Maestro가 새 terminal tool `grant_budget`으로 **그 attempt에 한 번 더 기본 한도만큼** 주면 같은 attempt가 worktree·대화를 이어받아 계속한다. 거부는 기존 `retry`(새 attempt, 다른 접근)·`close_goal`+`add_goal`(분할)·`escalate`다. 전역 설정은 바꾸지 않는다.
2. 코드 줄 수: 설계는 `theora.budget.json`을 허용 경로에 넣지 않는다. 막히면 implementer가 `needs_input`으로 묻고, Maestro가 salvage diff를 보고 승인하면 `update_goal`로 그 Task의 허용 경로에 `theora.budget.json`을 더한 뒤 `answer`, 거부하면 줄일 곳을 짚어 `answer`한다. 엔진 코드는 바뀌지 않는다 (허용 경로 검사가 승인 없는 인상을 막는다).
3. 다른 역할(reviewer·maestro·designer·briefer·curator·babysitter)의 예산과 context 예산(`Budget: "context"`)은 지금 그대로다.

## 1. 토큰·시간 예산 승인 (`budget-grant`, production)

1. **전이.** `core/graph`: implement의 `budget_exhausted`가 `Budget: "limit"`이면 attempt를 올리지 않고 `Blocked`, reason `budget_exhausted: tokens=<쓴 값>/<한도> duration=<쓴 값>/<한도>`로 간다. 이를 위해 `graph.Event`에 그 구분을 실어 보낸다(필드 이름은 implementer가 정한다, 예: `LimitReached bool`). `Budget: "context"`와 다른 stage의 `budget_exhausted`는 지금처럼 attempt 실패다.
2. **새 이벤트 `BudgetGrant`.** `Blocked`이고 reason이 `budget_exhausted: `로 시작할 때만 허용하며 `Ready`로, attempt는 그대로 (`Answer`와 같은 꼴, `transition.go:106`·`:146`). 다른 blocked에는 `ErrTransitionNotAllowed`.
3. **store.** `GrantBudget(ctx, ref, reason, by)`: 한 트랜잭션에서 한도에 닿은 implement run — `stage='implement' AND status='failed' AND failure='budget_exhausted'` 중 가장 최근 것 (`Answer`가 needs_input run을 찾는 `core/store/actions.go:53`과 같은 방식; 진행 중인 Maestro run이 아니다) — 에 note `{"budget_grant":{"by":by,"reason":reason}}`를 쓰고 전이를 적용한다. 그런 run이 없으면 오류.
4. **한도.** implement 한도(`stages.go:178`의 검사와 `core/agent` loop에 넘기는 값, 시간 한도를 context deadline으로 거는 곳 포함)는 `기본 한도 × (1 + grant 수)`에서 앞선 implement run 사용분을 뺀 값이다. grant 수와 사용분은 모두 **같은 attempt·round이고, 그 Task의 가장 최근 `retry`(`operator_action` note, `actions.go:103`) 뒤의 run**만 센다 — `Retry`가 attempt를 0으로 되돌려 다음 시작이 attempt 1을 다시 쓰므로 (`transition.go:63`·`:74`), 옛 grant가 새 attempt를 키우거나 옛 사용분이 새 attempt를 바로 끝내지 않게 한다. 재시작·provider 실패 이어 가기의 이월(§7.6·§17.2·§17.16)은 그대로다.
4a. **충돌 round 보존.** implement 한도 blocked는 attempt 실패가 아니므로 `fail`(`attempt.go:374-378`)의 `abortConflict`를 하지 않는다: pending merge(`MERGE_HEAD`)·부분 해결·conflict round 메타데이터를 그대로 두어 grant 뒤 같은 round가 이어 간다 (`Interrupted`·provider 실패·`NeedsInput`과 같은 취급). salvage는 지금처럼 쓴다. **보존된 충돌의 정리는 출구가 아니라 상태로 판단한다**: 다음 attempt 준비가 worktree를 상속하기(`carryDirty`, `inherit.go:303` → `gitops` `Carry`가 pending merge를 표식째 commit한다) **전에**, 상속할 source attempt에 pending 충돌 병합과 durable conflict continuation이 남아 있으면 — blocked reason이 `budget_exhausted: `든 `closed: `든(`close_goal`, `closeTask` `transition.go:88`), `retry`가 Maestro·사람 누구 것이든, 사이에 엔진 재시작이나 `goal update`가 있었든 — 지금 `fail`이 하던 정리를 한다: source attempt의 conflict 상태를 durable continuation에서 되살리고(`applyConflictNext`, `conflict.go:180`; `newAttempt` `attempt.go:74`는 `conflictTree`를 만들지 않는다) 기존 `abortConflict`(`conflict.go:204`)로 병합을 취소하고 이전 base/candidate를 되돌리고 남은 표식을 지운다 (salvage는 blocked 때 이미 썼다). 기존 `conflict_test.go:325`의 `pending_failure_abort`(Budget limit → abort 단언)는 이 계약 변경으로 바뀌며, abort 단언은 `Budget: "context"` 같은 attempt 실패 원인으로 옮긴다.
5. **재진입.** 승인 뒤 다음 tick의 run은 같은 attempt·round를 잇는다: worktree와 대화를 이어받는다 (`needs_input` 답변 재진입 `core/engine/answer.go`, 이어 가기 §17.22와 같은 경로를 쓴다). packet에는 "Operator: budget granted — <reason>" 한 줄을 넣는다 (Maestro가 적은 이유가 다음 run의 방향 지시가 된다).
6. **Maestro tool.** `core/agent/maestro.go`에 terminal `grant_budget`(인자 `reason` string, 필수)을 더한다. 엔진은 `store.GrantBudget(..., "maestro")`를 부른다. Task가 `budget_exhausted` blocked가 아니면 tool 결과로 거절을 돌려준다(상태 변경 없음). 기존 `retry`에 선택 인자 `reason`을 더해 `operator_action` note(`{"by","action":"retry","reason"}`)에 남기고, 다음 attempt packet의 Operator 절에 "retry — <reason>"으로 넣는다 (거부의 방향 지시; terminal tool은 하나만 실행되므로 `reply`를 따로 쓸 수 없다, `loop.go:329`).
6a. **Maestro 자동 run 상한.** 횟수 제한 없음(사용자 결정)을 지키려면 budget blocked의 Maestro 시작이 Task 전체 자동 run 5회 상한(`maestro_tell.go:27-30`, `CountAutomaticMaestroRuns` `store/maestro.go:111`)과 무관해야 한다. 자동 trigger note에 `"budget":true`를 더한다(blocked reason이 `budget_exhausted: `일 때). (i) `CountAutomaticMaestroRuns`는 budget run을 세지 않는다 (성공·실패 모두). (ii) budget blocked의 시작은 별도 상한만 본다: **이 budget blocked를 만든 implement run 뒤**의 budget Maestro run 중 실패한 것(provider 실패·`interrupted` 제외)이 3회면 `{"maestro":"limit reached"}` note를 남기고 사람 몫으로 둔다. 앞선 needs_input 답변 등 다른 성공한 판단은 budget 판단을 막지 않는다.
7. **사람.** `theora task grant <goal>/<task> <reason>`과 UI `POST /task/grant`(받은편지함·Task 상세의 budget blocked 행에 `예산 승인` 버튼)를 둔다. 같은 `store.GrantBudget(..., "human")`.
8. **Maestro packet.** budget blocked일 때 각 implement run의 토큰·시간, 멈춘 지점(마지막 tool 호출 이름·대상 경로), salvage patch 크기 변화, 앞선 `budget_grant`의 이유를 이미 있는 packet 절에 더한다 (`maestro_packet.go:202` 부근). salvage 파일은 attempt마다 하나라 덮어쓰이므로(`reset.go:117`, `changes.go:92`), 한도로 끝난 implement run마다 `Salvage`가 돌려준 바이트 수를 그 run의 result(`salvage_bytes`)에 남기고 크기 변화는 그 값들로 계산한다.
9. **문서.** DESIGN §7.6에 1~5항을 한 단락으로. `04-execution.md:80`의 `budget_exhausted` 설명 "attempt를 소모하며"에 "implement의 토큰·시간 한도(`Budget: "limit"`)는 attempt를 소모하지 않고 budget blocked가 된다 (§7.6)"를 더한다 (provider 컨텍스트 초과·입력 상한은 지금처럼 attempt를 소모한다). `17-05-maestro.md` 표의 blocked 행에 "`budget_exhausted: ` blocked는 `grant_budget`·`retry`·분할·`escalate` 중 고른다"를 더한다.

**완료 조건.** 테스트: `TestBudgetLimitBlocksWithoutAttempt`(implement가 한도에 닿으면 attempt 1 그대로 blocked, reason 접두사), `TestBudgetGrantContinuesAttempt`(가짜 Git fixture: grant 뒤 같은 attempt·round로 implement가 이어 가고 대화·worktree를 이어받으며 두 번째 한도는 기본의 2배 − 사용분), `TestBudgetGrantRejectsOtherBlocked`(needs_input blocked에 grant는 거절), `TestBudgetGrantNoteOnImplementRun`(grant note가 Maestro run이 아니라 한도에 닿은 implement run에 붙고, implement round 2의 첫 grant와 연속 grant 둘이 각각 그 round의 한도를 키운다), `TestBudgetGrantAfterRetry`(grant → 한도 → retry → 새 attempt 1의 한도는 기본값이며 옛 사용분을 빼지 않는다 → 재시작 이어 가기는 이월), `TestMaestroBudgetGrantsUncapped`(앞선 needs_input 자동 답변 5회가 있어도 budget 판단이 시작되고, 자동 grant 판단 6회 이상이 상한에 걸리지 않으며, 한 budget blocked 뒤 실패한 budget Maestro run 3회면 사람 몫), `TestConflictRoundBudgetGrant`(충돌 round 중 한도 → `MERGE_HEAD`·부분 해결 유지 → grant → 재시작 → 같은 round에서 완료), `TestConflictRoundBudgetRetry`(충돌 round 중 한도 → retry → 다음 attempt 준비 전에 병합이 취소되고 이전 base/candidate가 돌아오며, 상속된 tree와 commit 어디에도 충돌 표식이 없다; 같은 시나리오를 한도 → `close_goal` → 엔진 재시작 → `goal update` → 사람 retry로도), `TestBudgetSalvageBytesPerRun`(같은 attempt의 두 한도 정지가 서로 다른 `salvage_bytes`를 남기고 packet이 그 변화를 보인다), `TestMaestroRetryReason`(retry reason이 다음 attempt packet에 보인다), `TestE2EMaestroGrantsBudget`(Maestro `grant_budget` → 다음 run packet에 이유), `TestTaskGrantCommand`(CLI와 `POST /task/grant`). 기존 테스트 중 budget_exhausted가 attempt를 올린다고 단언하는 것은 이 Task의 계약 변경이므로 같은 PR에서 고친다 (§3.5-1). gate exit 0. 변경 허용 경로: `core/graph/`, `core/store/`, `core/engine/`, `core/agent/`(Maestro tool과 packet의 Operator 절), `cmd/theora/`, `docs/core/design/07-agent.md`, `docs/core/design/17-05-maestro.md`, `docs/core/design/04-execution.md`. touches: `core/graph/transition.go`, `core/store/actions.go`, `core/engine/stages.go`, `core/agent/maestro.go`, `cmd/theora/tasks.go`. deps: 없음.

## 2. 판단 기준을 역할 계약에 적는다 (`limit-criteria`, 문서만)

1. **Maestro (`roles/maestro/agent.md`).** budget_exhausted 항을 바꾼다:
   - **승인 (`grant_budget`)**: run마다 멈춘 지점이 다르다, salvage가 자란다, gate·리뷰 단계가 앞으로 갔다, 남은 일이 구체적이다. `reason`에는 근거와 다음 run이 집중할 곳을 쓴다.
   - **거부**: 같은 파일을 고쳤다 되돌리기를 반복한다, 같은 실패·같은 tool 호출이 되풀이된다, salvage가 자라지 않는다. → 다른 접근이 있으면 `retry`(인자 `reason`에 다음 attempt가 바꿀 접근을 쓴다), Task가 너무 크면 분할, 설계 문제면 `escalate`.
   - 횟수 제한은 없다. 매번 앞선 grant 이후의 진척만 본다.
2. **Maestro, 코드 줄 수.** DESIGN §17.5 (b)를 바꾼다: "코드 줄 수 상한(`theora.budget.json`, §3.1)에 막힌 `needs_input`이면 salvage diff에서 늘어난 production 코드를 읽고 판단한다. **승인**: 늘어난 줄이 Task spec의 기능에 쓰였고, 기존 함수·타입과 중복되지 않고, 쓰이지 않는 분기·필드·함수나 미리 만든 확장점이 없으며, 방향이 Goal 설계와 맞다 → `update_goal`로 그 Task의 허용 경로에 `theora.budget.json`을 더하고 '측정값 <n>으로 <key>를 올린다' `answer`. 병합 tree 측정이 다른 Task의 착륙 때문에 넘친 경우도 승인. **거부**: 중복·죽은 코드·불필요한 추상화가 보이면 파일·함수를 짚어 줄이라고 `answer`. 방향이 설계와 어긋나면 `escalate`." 같은 내용을 `roles/maestro/agent.md`의 Decide-yourself 목록 (b)에 쓴다.
3. **Implementer (`roles/implementer/agent.md`).** "코드 줄 수 상한에 막히고 `theora.budget.json`이 허용 경로에 없으면, 먼저 같은 기능을 더 적은 코드로 쓸 수 있는지 보고, 그래도 필요하면 `needs_input`으로 묻는다: 어느 키가 몇에서 몇으로, 늘어난 줄이 어디에 왜 필요한지." 허용 경로에 있으면(승인 뒤) 측정값으로 올린다.
4. **DESIGN §3.1** 첫 단락의 "막히면 그 Task가 측정값으로 올린다"를 "막히면 Maestro가 늘어난 코드를 보고 승인한 뒤 그 Task가 측정값으로 올린다 (§17.5 (b)). 설계는 `theora.budget.json`을 허용 경로에 미리 넣지 않는다"로.
5. **설계 작성 안내.** `roles/designer/agent.md:41`의 "Include all files the Task must change, including tests and `theora.budget.json` when needed for a budget increase"에서 `theora.budget.json` 부분을 "Do not list `theora.budget.json`; a code-size raise is approved by Maestro per Task (DESIGN §3.1, §17.5 (b))"로 바꾼다.

**완료 조건.** 문서만. gate exit 0 (DESIGN 절을 읽는 테스트 포함). 변경 허용 경로: `roles/maestro/agent.md`, `roles/implementer/agent.md`, `roles/designer/agent.md`, `docs/core/design/03-budgets.md`, `docs/core/design/17-05-maestro.md`. touches: `roles/maestro/agent.md`, `docs/core/design/03-budgets.md`. deps: `budget-grant` (Maestro 계약이 새 tool 이름을 쓴다).

## 3. 하지 않는 것

- 전역 `limits` 자동 변경. 승인은 그 attempt에만 적용된다.
- 다른 역할의 토큰 예산 승인, context 예산(`Budget: "context"`).
- 코드 줄 수 상한의 수치 기준(예상 대비 배수). 사용자 결정으로 Maestro가 diff 내용으로 판단한다.
- 엔진이 `theora.budget.json` 변경을 따로 검사하는 장치. 허용 경로 검사로 충분하다.
- 이미 등록된 Goal의 허용 경로 정리 (G-125 slow-tests는 등록 때 넣은 그대로 둔다).

## 4. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `budget-grant` | 엔진·store·graph·agent·CLI·UI | 약 150 | — |
| `limit-criteria` | 문서 | 0 | `budget-grant` |
| `goal-review` | (엔진이 붙인다) | | 전부 |

- `budget-grant` brief — 왜: 토큰·시간 상한에 닿으면 판단 없이 attempt만 늘거나, 다 쓰면 사람이 전역 설정을 올리고 엔진을 재시작한다. 무엇을: implement 한도 도달을 attempt 실패가 아닌 budget blocked로 두고, Maestro(또는 사람)가 `grant_budget`으로 그 attempt에 한도를 한 번 더 주면 같은 attempt가 이어 간다. 어떻게: `Answer`와 같은 꼴의 전이·store 메서드, attempt·round의 grant 수로 한도를 곱한다.
- `limit-criteria` brief — 왜: 상한 승인의 판단 기준이 없어 Maestro가 사람에게 넘기거나, 허용 경로에 미리 넣은 Task는 검토 없이 올린다. 무엇을: 토큰은 진척, 코드 줄 수는 비대·중복·방향으로 Maestro가 승인·거부하는 기준을 역할 계약과 DESIGN에 적는다. 어떻게: Maestro·implementer 계약, DESIGN §3.1·§17.5 (b) 문장 교체.
