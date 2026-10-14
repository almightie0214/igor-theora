# 코드 줄 수 예산은 전역 규칙이고 Task는 prompt로 받는다 (line-budget)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적 (사용자 결정 2026-10-13).** `theora.budget.json`은 전역 규칙이다. Task는 이 파일을 고치지 않고 예산을 prompt로 받는다. 그러면 설계가 허용 경로에 넣는 것을 잊어도 돌아가고, 이 파일의 병합 경합과 그 해소 장치도 사라진다. 상한에 닿으면 토큰 예산(G-126 limit-review)과 같은 틀로 Maestro가 늘어난 코드를 보고 승인하거나 거부한다 (수치 기준 없이 diff로; 사용자 결정). 함께, Maestro 자동 run 상한을 **Task당 10회**로 올린다 (막혀서 자동으로 뜬 run만 센다; "사실상 없는 것과 마찬가지로 시작, 10회를 다 쓰는 Task는 오히려 문제가 있다").

**관측.**
- 상한 값이 저장소 파일(`theora.budget.json`)에 있고 `core/policy`의 `TestPolicyLineBudget`이 gate에서 후보 tree의 그 파일과 측정값을 비교한다. 그래서 코드를 늘리는 Task마다 파일을 고쳐야 한다 (DESIGN §3.1 "막히면 그 Task가 측정값으로 올린다"). 허용 경로에 빠지면 사람이 승인하고(Maestro run 2167·3742·3745·3921), 넣으면 검토 없이 오른다.
- 과거 여러 Task가 같은 파일을 고쳐 병합 충돌이 났다 (G-114 budget-merge). 값을 측정값과 같게 맞춰 다른 Task가 먼저 착륙하면 병합 tree가 그 차이만큼 넘쳤다 (2026-10-12 T-287 run 3758·3759 `23262 > 23245`). Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget).
- `core/policy`의 `ReadBudget`·`MeasureBudget`(`core/policy/budget.go:34`·`:83`)은 production 코드이며 콘솔 설정의 코드 예산 카드가 이미 쓴다 (`cmd/theora/console_settings.go:86`).
- Maestro 자동 run은 Task 평생 5회다 (`docs/core/design/17-05-maestro.md:21`, `core/engine/maestro_tell.go:27-30`, `store.CountAutomaticMaestroRuns`). 성공한 판단도 세므로, 앞선 질문에 잘 답한 Task는 나중 막힘에서 Maestro가 판단하지 못한다.

**결정.**
1. **Task는 `theora.budget.json`을 바꾸지 못한다.** 후보가 이 파일을 바꾸면 허용 경로와 무관하게 범위 위반이다.
2. **prompt로 준다.** implementer packet에 `# Code size budget` 절: 키마다 main의 상한, attempt base의 측정값, 여유. 패키지 상한은 Task touches가 닿는 패키지마다.
3. **엔진이 gate 전에 잰다.** 후보 tree를 `MeasureBudget`으로 재서 **현재 main**의 상한과 비교한다. 넘으면 attempt를 쓰지 않고 `blocked`(`line_budget: …`) — 토큰 한도 blocked와 같은 꼴.
4. **승인은 Task에 기록하고, 그 Task가 main에 병합될 때 상한에 더한다.** Maestro(또는 사람)가 승인하면 넘친 양(키별 증가분)을 그 Task의 기록으로 남긴다. 검사에 쓰는 상한은 `main의 상한 + 이 Task가 승인받은 증가분`이다. Task가 병합될 때 엔진이 integration에서 `theora.budget.json`에 그 증가분을 더한 commit을 병합 위에 얹어 함께 push한다. 증가분이 Task별 병합과 함께 들어가므로 동시에 승인된 Task끼리 저절로 더해지고, 병합의 기존 push 확인·재시작 처리가 두 번 더하는 것을 막는다. 따로 main에 올리는 commit은 없다.
5. **gate의 정책 검사.** candidate gate에서 `core/policy`의 저장소 검사(`TestPolicyLineBudget/repository`)만 엔진이 넘긴 상한 파일(`THEORA_BUDGET_FILE`: main 상한 + 이 Task 증가분)을 읽는다. `ReadBudget(root)` 자체와 fixture·콘솔 경로는 바뀌지 않는다. merged-tree gate는 tree 안의 파일(증가분이 이미 더해진 것)을 그대로 읽는다.
6. **budget 병합 장치를 지운다.** Task가 파일을 바꾸지 않으므로 충돌이 나지 않는다.
7. **Maestro 자동 run 상한은 Task당 10회.** 지금처럼 막힘으로 자동으로 뜬 Maestro run만 센다(사람 tell·부모 질의 제외, provider 실패·`interrupted` 제외, 성공·실패 모두). 상수만 5→10. 예산 승인 판단도 10회 안에 든다. 10회를 다 쓴 Task는 문제가 있다고 보고 사람에게 넘긴다.

2026-10-14 line-auto-grant가 줄 수 키의 Maestro 판정을 엔진 승인으로 바꿨다.

## 1. 코드 줄 수 예산을 엔진이 다룬다 (`line-budget`, production)

1. **측정 주입.** `engine.Deps`에 `MeasureLines func(root string) (LineBudget, error)`와 `ReadLineBudget func(data []byte) (LineBudget, error)`를 둔다 (engine이 정의한 타입·함수형; `cmd/theora/run.go`가 `core/policy`의 `MeasureBudget`·`ReadBudget`(바이트를 받는 꼴로 나눈다)으로 채운다. engine은 `core/policy`를 import하지 않는다, §3.2 소비자 정의). `LineBudget`은 다섯 키와 패키지별 줄 수.
2. **packet.** prepare에서 main head의 `theora.budget.json`(`Git.FileAt`)과 attempt base 측정값을 읽어 `agent.Packet`에 `CodeBudget` 절로 싣는다: `core_lines 23,262 / 23,729 (여유 467)`, touches가 닿는 core 패키지마다 `core/engine 9,016 / 9,025 (여유 9)`, `cmd_theora_lines`, `core_packages`, `sqlite_tables`. 문구: "이 상한은 전역 규칙이다. `theora.budget.json`을 고치지 않는다. 넘을 것 같으면 먼저 더 적은 코드로 쓸 수 있는지 보고, 그래도 필요하면 그대로 제출한다 — 엔진이 재고 Maestro가 판단한다." reviewer packet에도 같은 절과 이 Task가 늘린 줄 수를 싣는다.
3. **범위 검사.** 후보 diff에 `theora.budget.json`이 있으면 허용 경로와 무관하게 범위 위반으로 처리한다 (지금 범위 밖 파일과 같은 경로, `submit`의 allowed 검사와 capture 검사 모두). `limits.shared_paths` 기본값(`core/config/config.go:122`)에서 `theora.budget.json`을 뺀다.
4. **gate 전 측정.** candidate gate와 merged-tree gate 직전에 그 tree를 `MeasureLines`로 재서 `상한 = 그 시점 main head의 theora.budget.json + 이 Task 증가분`(아래 5)과 비교한다. 다섯 키 각각; `core_package_lines`는 가장 큰 패키지 하나와 비교하는 단일 값이다(`core/policy/budget.go:27`·`:97`). 넘친 키가 있으면 gate를 돌리지 않고 Task를 `blocked`, reason `line_budget: core_package_lines 9,025/9,016 core_lines 23,271/23,262`로 둔다. attempt·round를 쓰지 않는다. 막힌 run(그 gate run)의 result에 `{"line_budget":{"stage":"candidate"|"merged","commit":<잰 commit>,"main":<main head>,"over":{키:넘친 양}}}`를 남긴다. worktree·충돌 상태는 G-126 §1-4a와 같이 보존된다.
5. **승인 기록.** G-126의 `BudgetGrant` 전이·`store.GrantBudget`·`grant_budget` tool·`theora task grant`·`POST /task/grant`를 넓힌다: blocked reason이 `line_budget: `이면 note `{"line_grant":{"by","reason","over":{…}}}`를 **막힌 gate run**에 쓰고(implement run이 아니다) `Ready`로, attempt·round 그대로. 이 Task의 증가분은 가장 최근 `retry` 뒤의 `line_grant` note `over`를 키별로 더한 값이다 (G-126 grant 범위와 같다). 별도 tool은 만들지 않고 tool 설명에 두 경우를 적는다.
6. **재진입.** `stage=candidate`로 막혔으면 다음 run은 gate부터 (capture는 끝났다). `stage=merged`로 막혔으면 merge부터 다시: integration을 현재 main으로 다시 만들고 다시 잰다 (그사이 다른 Task가 integration을 써도 된다). 어느 쪽도 attempt·round를 올리지 않는다.
7. **병합 때 상한에 더하기.** `integrationCandidate`(`core/engine/merge.go:110-140`)에서 이 Task 증가분이 있으면 integration 병합 commit 위에 `theora.budget.json`(= 그 main head 파일 + 증가분)을 쓴 commit `Budget <goal>/<task>`(본문 `Budget-Grant: <key> <old>→<new>`)을 얹고, 그 commit이 merged-tree gate 대상·push 대상이 된다. main이 base 그대로라 병합 없이 후보를 그대로 쓰는 경로(`merge.go:113`)에서도 증가분이 있으면 후보 위에 같은 commit을 얹어 push한다 (바뀐 것이 상한 파일뿐이고 그 상한으로 candidate gate가 이미 통과했으므로 merged-tree gate는 돌리지 않는다). 이 commit은 병합 결과의 일부라 기존 `merge_validated`·push ack·재시작 경로(`merge.go:94`, `finishPublished` `main_merge.go:20`)가 그대로 지킨다. **merged-tree gate가 실패해 수정 round로 이어 갈 때**(`merge_gate.go:28`, `merge_continue.go:47`·`:83`)는 Budget commit을 뺀 integration 병합 commit을 이어 갈 후보로 기록한다 (gate·push 대상인 끝 commit과 따로 둔다). 그래야 Task worktree로 옮겨지는 후보에 `theora.budget.json` 변경이 들어가지 않는다 (1-3). Budget commit은 병합할 때마다 그 시점 main 파일 위에 새로 만든다. gitops에 `CommitBudget(worktree, data []byte, message string) (string, error)`(integration worktree 확인·링크 검사·root 제한 쓰기는 설계 commit `goal_branch.go:60-100`과 같다)를 두고 engine `Git` interface·가짜·계약 테스트에 더한다.
8. **gate의 정책 검사.** candidate gate의 자식 env override(`opts.Env`)로 `THEORA_BUDGET_FILE=<.theora/budget/<run id>.json>`(main 상한 + 증가분)을 넘기고 `commandEnvironment` 허용 목록(`core/gate/gate.go:316`)에 더한다. `core/policy`는 저장소 검사 전용 함수 `repositoryBudget(root)`를 두어 이 변수가 있으면 그 파일을, 없으면 `ReadBudget(root)`를 쓴다; 저장소를 대상으로 상한을 읽는 두 검사 — `TestPolicyLineBudget/repository`와 `TestPolicyTableCount`(`policy_test.go:156` → `checkTables` `budget_test.go:99`) — 가 이것을 부른다. `ReadBudget`·fixture 경계 테스트(`policy_test.go:114`)·parser 테스트(`budget_test.go:114`)·콘솔(`console_settings.go:87`)은 그대로다. merged-tree gate에는 넘기지 않는다.
9. **콘솔.** 설정의 코드 예산 카드는 지금처럼 저장소(main checkout)의 파일과 측정값을 보인다. 바꾸지 않는다.

**완료 조건.** `TestPacketShowsCodeBudget`(packet에 키별 상한·측정·여유, touches 패키지 줄), `TestCandidateBudgetFileOutOfScope`(후보가 `theora.budget.json`을 바꾸면 허용 경로에 있어도 범위 위반), `TestLineBudgetBlocksBeforeGate`(가짜 측정이 넘치면 gate 명령이 돌지 않고 attempt·round 그대로 `line_budget: ` blocked, gate run result에 stage·over), `TestLineBudgetGrantCandidate`(Maestro grant와 사람 `task grant` 각각: gate부터 이어 통과 → 병합 commit 위 `Budget g1/t1` commit이 main에 들어가고 상한이 over만큼 오른다), `TestLineBudgetGrantMerged`(merged-tree에서 막힘 → 그사이 다른 Task가 integration을 씀 → grant → merge부터 다시 → 통과), `TestLineBudgetGrantsAddUp`(cap 100, 두 Task가 110·120으로 각각 10·20 승인 → 둘 다 착륙 뒤 main 상한 130), `TestLineBudgetPushAckLost`(Budget commit을 포함한 병합 push ack 유실·재시작에도 상한은 한 번만 오른다), `TestLineBudgetFastForwardPath`(main이 base 그대로일 때 후보 위 Budget commit만 push, merged-tree gate 없음), `TestPolicyRepositoryBudgetFile`(`THEORA_BUDGET_FILE`이 있을 때 저장소 줄 수·테이블 수 검사만 그 파일을 읽고 `ReadBudget`·fixture·콘솔 결과는 그대로), `TestLineBudgetGrantTables`(승인된 `sqlite_tables` 증가가 candidate gate를 통과), `TestLineBudgetMergedRepairExcludesBudget`(Budget commit이 있는 병합의 merged-tree gate 실패 → 이어 가는 후보와 Task worktree에 `theora.budget.json` 변경이 없다; 변경 없는 재제출·수정한 재제출·재시작·그사이 다른 Task가 main 상한을 올린 경우 각각), gitops `TestCommitBudget`, 가짜 계약 시나리오 `CommitBudget`. gate exit 0. 변경 허용 경로: `core/engine/`, `core/agent/`, `core/graph/`, `core/store/`, `core/gitops/`, `core/policy/`, `core/gate/gate.go`, `core/gate/gate_test.go`, `core/config/config.go`, `core/config/config_test.go`, `cmd/theora/`, `docs/core/design/`. touches: `core/engine/stages.go`, `core/engine/merge.go`, `core/policy/budget.go`, `core/gate/gate.go`. deps: `limit-review/budget-grant`.

## 1b. budget 병합 장치를 지운다 (`drop-budget-merge`, production)

1. Task가 `theora.budget.json`을 바꾸지 않으므로(1-3) 이 파일의 병합 충돌은 생기지 않는다. `gitops.ResolveBudgetConflict`와 그 보조 함수(`core/gitops/budget_merge.go`), engine `Git` interface의 메서드(`core/engine/types.go:75`)와 호출 3곳(`capture_sync.go:115`, `conflict.go:158`·`:171`), 가짜의 구현·계약 시나리오, 관련 테스트(`core/gitops/budget_merge_test.go`, `core/engine/budget_merge_test.go`, `real_git_cases_test.go`의 budget 묶음)를 지운다.
2. DESIGN과 `docs/design/`에서 budget 자동 병합(키별 최대값 해소)을 설명하는 문장을 "Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget)"로 바꾼다.

**완료 조건.** `core`·`cmd`에 `ResolveBudgetConflict`가 없다. gate exit 0. 변경 허용 경로: `core/gitops/`, `core/engine/`, `docs/core/design/`, `docs/design/`. touches: `core/gitops/budget_merge.go`, `core/engine/conflict.go`, `core/engine/capture_sync.go`. deps: `line-budget`, `slow-tests/goal-review` (그 Goal이 budget 테스트를 가짜로 옮기는 중이다).

## 2. Maestro 자동 run 상한: Task당 10회 (`maestro-cap`, production)

1. `maestro_tell.go:30`의 상한 상수를 5 → **10**. 세는 방식(`CountAutomaticMaestroRuns`, `core/store/maestro.go:111`: 자동 trigger만, provider 실패·`interrupted` 제외, 성공·실패 모두)은 그대로다.
2. 예산 승인 판단도 10회 안에 든다 (G-126 budget-grant는 예산 전용 예외를 두지 않는다, 2026-10-13 갱신).
3. 사람 tell·부모 질의 run의 실패 3회 상한(§17.5)은 그대로다.
4. DESIGN `17-05-maestro.md:21`의 "한 Task의 자동 Maestro run은 **5회**까지다 (상수)"를 "**10회**까지다 (상수). 10회를 다 쓰는 Task는 Task 자체에 문제가 있다고 보고 사람에게 넘긴다"로, "여섯 번째"를 "열한 번째"로.

**완료 조건.** `TestE2EMaestroRunLimit`류의 5회 단언을 10회로 고친다 (§3.5-1). `TestMaestroCapTen`(자동 run 10회째까지 시작하고 11번째 조건에서 `limit reached`, 예산 판단도 센다). gate exit 0. 변경 허용 경로: `core/store/`, `core/engine/`, `docs/core/design/17-05-maestro.md`. touches: `core/engine/maestro_tell.go`. deps: `limit-review/budget-grant`.

## 3. 판단 기준과 규칙 문서 (`line-criteria`, 문서만)

1. **DESIGN §3.1** 첫 단락: "상한의 정본은 `theora.budget.json`(main)이며 전역 규칙이다. Task는 이 파일을 고치지 않고 packet으로 받는다. 엔진이 gate 전에 후보를 재서 넘치면 Task를 멈추고, Maestro가 늘어난 코드를 보고 승인하면 그 증가분을 Task에 기록했다가 Task가 main에 병합될 때 병합과 함께 상한에 더한다 (§17.5 (b)). candidate gate의 저장소 정책 검사는 엔진이 넘긴 상한(`THEORA_BUDGET_FILE`: main 상한 + 그 Task 증가분)으로 한다." 기존 "막히면 그 Task가 측정값으로 올린다", "touches에 넣지 않는다", 병합 tree 갱신 문장은 지운다.
2. **DESIGN §17.5 (b)**와 `roles/maestro/agent.md` Decide-yourself (b): "`line_budget: ` blocked면 packet의 diff에서 늘어난 production 코드를 읽는다. **승인**(`grant_budget`; 증가분은 엔진이 막힌 시점의 넘친 양으로 기록하고 병합 때 상한에 더한다): 늘어난 줄이 Task spec의 기능에 쓰였고, 기존 함수·타입과 중복되지 않고, 쓰이지 않는 분기·필드·함수나 미리 만든 확장점이 없으며, 방향이 Goal 설계와 맞다; 다른 Task가 먼저 착륙해 넘친 경우. `reason`에 근거. **거부**: 중복·죽은 코드·불필요한 추상화가 보이면 `retry`의 `reason`에 줄일 파일·함수를 짚는다. 방향이 설계와 어긋나면 `escalate`." 수치 기준은 두지 않는다.
3. **`roles/implementer/agent.md`**: packet의 `# Code size budget`을 읽는다; `theora.budget.json`은 고치지 않는다; 여유를 넘을 것 같으면 먼저 더 적은 코드로 쓸 수 있는지 본다; 그래도 필요하면 그대로 제출한다 (엔진이 재고 Maestro가 판단한다). 지금의 "Package line budgets … are" 문장(`roles/implementer/agent.md:41`)을 이에 맞춘다.
4. **`roles/designer/agent.md:41`**: "`theora.budget.json` when needed for a budget increase"를 지우고 "Never list `theora.budget.json`; it is a global rule raised by the engine after Maestro approval (DESIGN §3.1)"로.
5. **`roles/reviewer/agent.md`**: packet의 코드 예산 절을 보고, 늘어난 줄이 spec에 비해 과하면 finding으로 짚는다 (승인 여부는 Maestro 몫이며 reviewer는 품질만 본다).

**완료 조건.** 문서만. gate exit 0 (DESIGN 절을 읽는 테스트 포함). 변경 허용 경로: `docs/core/design/03-budgets.md`, `docs/core/design/17-05-maestro.md`, `roles/maestro/agent.md`, `roles/implementer/agent.md`, `roles/designer/agent.md`, `roles/reviewer/agent.md`. touches: `docs/core/design/03-budgets.md`, `roles/maestro/agent.md`. deps: `line-budget`, `drop-budget-merge`, `maestro-cap`, `limit-review/limit-criteria` (같은 역할 파일을 고친다).

## 4. 하지 않는 것

- 콘솔 코드 예산 카드 변경.
- 상한 값 자체의 재조정이나 키 추가.
- 토큰 예산 쪽 (G-126 limit-review).
- 엔진이 상한을 자동으로 낮추는 것.

## 5. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `line-budget` | 엔진·graph·store·gitops·policy·gate·config·CLI | 약 +200 | `limit-review/budget-grant` |
| `drop-budget-merge` | gitops·엔진 (삭제) | 약 −250 | `line-budget`, `slow-tests/goal-review` |
| `maestro-cap` | 엔진 | 약 0 | `limit-review/budget-grant` |
| `line-criteria` | 문서 | 0 | `line-budget`, `drop-budget-merge`, `maestro-cap`, `limit-review/limit-criteria` |
| `goal-review` | (엔진이 붙인다) | | 전부 |

- `line-budget` brief — 왜: 코드 줄 수 상한이 저장소 파일이라 Task마다 고쳐야 하고, 허용 경로를 잊으면 사람이 승인하며, 병합 경합이 생긴다. 무엇을: Task는 상한을 packet으로 받고 파일을 못 고치며, 엔진이 gate 전에 재서 넘치면 멈추고, Maestro 승인 증가분을 Task에 기록했다가 병합 때 상한에 더한다. 어떻게: `core/policy` 측정을 Deps로 주입, G-126의 grant 경로를 `line_budget: `로 넓힘, 병합 commit 위 `Budget` commit, candidate gate에 `THEORA_BUDGET_FILE`.
- `drop-budget-merge` brief — 왜: Task가 상한 파일을 바꾸지 않으면 그 파일의 병합 충돌 해소 장치가 쓸모없다. 무엇을: `ResolveBudgetConflict`와 호출·가짜·테스트·문서를 지운다. 어떻게: 삭제와 DESIGN 문장 교체.
- `maestro-cap` brief — 왜: Maestro 자동 run 5회는 일찍 사람에게 넘어간다; 사용자는 사실상 없는 것처럼 시작하고 10회를 다 쓰는 Task를 문제로 본다. 무엇을: Task당 10회. 어떻게: 상수 변경과 DESIGN 문장.
- `line-criteria` brief — 왜: 코드 줄 수 승인 기준과 "Task는 파일을 고치지 않는다"는 규칙이 역할 계약과 DESIGN에 있어야 모든 역할이 같이 움직인다. 무엇을: DESIGN §3.1·§17.5 (b)와 maestro·implementer·designer·reviewer 계약을 고친다. 어떻게: 문장 교체.
