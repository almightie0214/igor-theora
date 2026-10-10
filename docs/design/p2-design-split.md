# 상한은 설정 파일로, DESIGN은 절별 파일로 (p2-design-split)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-10)

- **거의 모든 Task가 같은 두 경로를 잡는다.** 2026-10-08 이후 등록된 Task 59개(예약·fix Goal 제외) 중 51개가 touches에 `docs/core/DESIGN.md`를, 50개가 `core/policy/`를 넣었다. §4.5의 touches 배제 때문에 이 Task들은 서로 동시에 돌지 못한다. 같은 날 `p2-ui-port-flake`(T-177)만 이 두 경로가 없어 G-82와 함께 돌았다.
- **DESIGN.md 수정의 대부분은 상한 기록이다.** 같은 기간 implementer가 DESIGN.md를 고친 commit 50개 중 39개가 §3.1 표 칸에 "측정 … 이전 상한 …" 이력을 덧붙였다. 동작 문장을 바꾼 commit은 26개다.
- **상한이 두 곳에 있어 올릴 때마다 둘 다 고친다.** gate가 실제로 검사하는 값은 `core/policy/budget_test.go`의 `checkLines`·`checkTables`에 상수로 있고 (지금 core 합계 20,535, `core/<pkg>` 7,433, `cmd/theora` 7,496, 패키지 12, 테이블 9), DESIGN §3.1 표가 같은 값을 이력과 함께 적는다.
- **병렬 수는 이미 설정이다.** `.theora/config/theora.json`의 `limits.max_parallel_tasks`(지금 4)이고 §17.46로 재시작 없이 다음 admission부터 적용된다. 다만 콘솔 설정 화면에서 바꿀 수 없다.

**결정 (사용자, 2026-10-10).** 상한과 병렬 수를 설정으로 둔다. 설계 문서는 병렬 판정에서 보지 않고, 모든 Task는 touches를 갖는다 (4절). 상한은 현재 상황을 알 수 있게 하려고 두는 것이며, 막히면 측정값으로 올리는 규칙(2026-10-07)은 그대로다. 병렬 수는 상황에 따라 늘리거나 줄여 본다. DESIGN.md는 나눠서 Task들이 한 파일을 함께 잡지 않게 한다.

## 1. 상한 파일 `theora.budget.json`

1. **위치와 형식.** 저장소 루트의 `theora.budget.json` (`theora.gate.json`과 같은 자리, 커밋한다). 운영 설정(`.theora/config`)이 아닌 이유: gate는 어느 worktree에서 돌든 같은 값을 검사해야 하고, 테스트는 운영 설정을 읽지 않는다 (§3.3). 형식은 키 다섯 개의 객체이고 모르는 키·빠진 키·0 이하는 오류다:
   ```json
   {"core_lines": 20535, "core_package_lines": 7433, "cmd_theora_lines": 7496, "core_packages": 12, "sqlite_tables": 9}
   ```
   첫 판의 값은 지금 `core/policy/budget_test.go`의 상수 그대로다 (DESIGN §3.1 표의 값이 아니다).
2. **읽기와 측정 (`core/policy`의 production 코드).** 새 production 파일 `core/policy/budget.go`에 `ReadBudget(root) (Budget, error)`(위 파일을 엄격하게 읽는다)와 `MeasureBudget(root) (Measured, error)`(지금 `budget_test.go`의 `lineTotals`·`logicalLines`·`checkTables`와 같은 규칙: go/scanner로 주석·공백을 뺀 토큰 줄, `_test.go` 제외, `cmd/theora/**` 따로, `core/` 아래 패키지 수, `core/store/schema.sql`의 `CREATE TABLE` 수)를 둔다. 측정 코드는 `budget_test.go`에서 이 파일로 옮기고 테스트는 그것을 부른다 (같은 패키지라 import가 없다). `core/policy`를 고르는 이유: 저장소 예산을 아는 패키지는 이미 policy이고, `core/gate`는 언어를 모르는 명령 실행기다(§2.1·§16.6). 콘솔이 측정하려면 `cmd/theora → core/policy` import가 필요하므로 DESIGN §2.2의 허용 방향 표와 `core/policy/source_test.go`의 `allowedImport`에 그 방향 하나를 더한다 (`core/policy`는 core 내부를 import하지 않는다). 패키지 수는 늘지 않는다 (`core/policy`는 이미 센다). DESIGN §2.1의 `core/policy` 설명("기계적 규칙을 검사하는 테스트만 둔다")은 "기계적 규칙을 검사하는 테스트와, 그 검사·콘솔이 함께 쓰는 예산 읽기·측정(`budget.go`)을 둔다"로 고친다.
3. **검사 (`core/policy`).** `checkLines`·`checkTables`는 상수 대신 `ReadBudget`의 값과 `MeasureBudget`의 측정을 비교한다. 오류 문구는 지금 형식(`<대상>: <측정> <단위> > <상한>`)을 유지한다. 경계값 테스트의 임시 루트(`policy_test.go`의 `fixtureRoot`)는 사례마다 `theora.budget.json`을 명시적으로 써서 지금의 경계 의미(상한 = 지금 상수)를 그대로 검사한다. 파일·함수 상한(400/600, 60/100, 복잡도 15, 중첩 4)은 `cmd/structurecheck`의 것이며 이 파일에 넣지 않는다.
4. **올리는 규칙.** 그대로다: 막히면 그 Task가 `theora.budget.json`의 해당 값을 측정값으로 올린다. 이력은 git log가 남긴다 (DESIGN에 적지 않는다). **이 파일은 touches에 넣지 않는다** — 거의 모든 Task에 생길 수 있는 부수 변경이라 넣으면 다시 모두가 한 줄로 선다. 두 Task가 같은 줄을 올리면 §17.32의 충돌 round가 푼다: 해소는 **병합된 tree를 다시 측정한 값**으로 그 줄을 쓴다 (큰 쪽을 고르는 것으로는 부족하다. 두 Task가 다른 파일에 줄을 더하면 합계가 둘 다보다 크다). 텍스트 충돌이 없이 합계만 넘으면 병합 tree gate(§17.22)가 막고 fix round가 같은 방법으로 올린다. 충돌 round는 attempt당 2회, fix round는 `max_fix_rounds` 안이라는 한도는 그대로이며, 상한 줄만의 충돌이 이 한도를 쓸 수 있다는 것을 받아들인다.
5. **DESIGN §3.1.** 표의 숫자와 이력을 지우고 규칙만 남긴다: "상한의 정본은 `theora.budget.json`이며 `core/policy`가 gate에서 검사한다. 막히면 그 Task가 측정값으로 올린다. 현재 값과 측정은 콘솔 설정의 코드 예산 카드에서 본다." 파일·함수 상한 줄과 서드파티 모듈 줄은 그대로 둔다.

## 2. 콘솔: 코드 예산 카드와 병렬 수

1. **코드 예산 카드 (보기 전용).** 콘솔 설정 화면에 카드 "코드 예산"을 더한다. 항목 다섯 개마다 상한, 지금 측정값, 사용률(%)을 보이고 90% 이상은 경고 색이다. 값은 `/api/settings`의 `budget`(`{"limits":{…},"measured":{…},"root":"<측정한 checkout>","error":""}`)에서 오며, 콘솔이 그 응답을 만들 때 `ReadBudget`·`MeasureBudget`을 프로젝트 루트(사용자 주 checkout)에서 한 번 부른다 (약 550개 Go 파일, 1초 안). 읽기나 측정이 실패하면 `error`에 사유를 넣고 카드에 보인다 (설정 응답 전체를 실패시키지 않는다). 콘솔에서 상한을 고치는 길은 없다 (상한은 저장소 파일이며 Goal을 거쳐 바뀐다).
2. **병렬 수.** 같은 화면에 `max_parallel_tasks` 입력(1~16 정수)을 더하고 저장은 새 쓰기 경로 `POST /settings/limits` `{"max_parallel_tasks": n}`이다. `core/config`에 `SaveLimits(path, maxParallel int) error`를 두어 `theora.json`의 그 키만 바꾼다: `SaveRoles`·`SaveShownModels`와 같은 `rolesMu`를 잡고, 임시 파일에 써서 검증(`Load`와 같은 엄격한 decode)한 뒤 rename한다. 나머지 키와 내용은 보존한다. revision 비교는 하지 않는다 (키 하나를 덮는 저장이라 마지막 저장이 이긴다). 범위 밖이면 400. 저장에 성공했을 때만 §17.46처럼 `connectWake`를 부른다. 적용은 §17.46 그대로 다음 admission부터이며 낮춰도 도는 Task는 멈추지 않는다. 그 밖의 `limits` 키는 이 화면에 넣지 않는다.

## 3. DESIGN.md를 절별 파일로 나눈다

1. **나누는 방법.** `docs/core/DESIGN.md`의 내용을 `docs/core/design/` 아래로 옮긴다: §0~§16은 최상위 절마다 한 파일(`00-decisions.md`, `01-scope.md`, …, `16-phase2-first.md`), §17은 머리말과 하위 절마다 한 파일(`17-00-intro.md`, `17-01-input-cap.md`, …, `17-48-goal-branch.md`). 파일 안의 제목과 § 번호는 그대로이고 문장은 바꾸지 않는다 (옮기기만. 상대 링크는 고친다). 파일 이름의 영어 slug는 Task가 정하되 숫자 접두로 정렬된다.
2. **DESIGN.md는 목차가 된다.** 첫머리의 정본 선언 한 문단과 "§ 번호 → 파일" 표 하나만 남긴다. 그래서 `DESIGN §4.3`이라는 지금의 모든 참조(Goal spec, 역할 계약, 브리프, 코드 주석)는 목차를 거쳐 그대로 찾아진다. 새 Goal 설계는 지금처럼 `docs/design/<goal-id>.md`다 (`docs/core/design/`은 엔진의 기본 규칙, `docs/design/`은 Goal별 설계).
3. **DESIGN을 파싱하는 테스트.** `core/store` `TestSchemaMatchesDesign`은 `docs/core/design/05-*.md`(§5), `core/config` `TestConfigDefaultsMatchDesign`은 `docs/core/design/11-*.md`(§11)를 읽는다 (glob 하나가 정확히 한 파일이어야 한다). 판정 내용은 그대로다.
4. **링크.** `AGENTS.md`, `docs/core/OPERATOR-BRIEF.md`·`IMPLEMENTER-BRIEF.md`·`REVIEW-PROTOCOL.md`·`TASKS.md`, `roles/*/agent.md`, `docs/design/*.md`, `README.md`의 `DESIGN.md#앵커` 링크를 옮긴 파일의 앵커로 고친다. `docs/core/goals/*.json`(등록이 끝난 기록)과 `docs/core/acceptance/`는 고치지 않는다 (목차로 찾아진다).
5. **이미 등록된 Goal의 허용 경로.** 열린 Goal의 spec이 "`docs/core/DESIGN.md`의 §N 문장"을 허용 경로로 적었으면, 분할 뒤에는 §N을 담은 `docs/core/design/` 파일을 뜻한다. 그 Goal의 touches(`docs/core/DESIGN.md`)는 새 파일을 덮지 않는다. 허용 범위는 유지되지만 동시 실행 배제는 달라진다 (그 Task는 분할된 파일을 고치는 다른 Task와 함께 시작될 수 있고, 같은 줄을 고치면 §17.32가 푼다). REVIEW-PROTOCOL에 이 대응을 한 줄 적어 reviewer가 범위 위반으로 보지 않게 한다. "§3.1 상한 기록"을 요구하는 열린 spec은 1-4의 `theora.budget.json` 갱신으로 읽는다 (같은 줄을 REVIEW-PROTOCOL에).

## 4. 공유 경로: 문서는 동시 실행을 막지 않는다

**관측 (2026-10-10 G-82).** `landed-deps`(T-172)가 ready인데 시작하지 못했다. 실행 중인 `goal-branch`(T-168)와 코드 파일은 겹치지 않고, 둘 다 touches에 `docs/core/DESIGN.md`와 `core/policy/`가 있어서다. 문서는 두 Task가 함께 고쳐도 충돌이 작고 §17.32의 충돌 round가 푼다. **사용자 제안 (2026-10-10):** 설계 문서를 병렬 판정에서 보지 않게 한다.

1. **설정 `limits.shared_paths`** (문자열 목록, 기본 `["docs/", "theora.budget.json"]`, touches와 같은 경로 접두 검증, 최대 50개). §11 설정 예시에 더한다. §17.46의 다음 admission부터 적용되는 키다.
2. **빈 touches는 등록할 수 없다.** `ParseGoalSpec`은 Task의 `touches`가 없거나 빈 배열이면 `touches_required`(path `$.tasks[i].touches`)로 거부한다 (`goal add`·콘솔 `/goal/add`·Maestro `add_goal` 모두 이 검증을 지난다). 엔진이 Goal에 Task를 더하는 store 메서드 `AddTask`(p2-goal-branch 4-6, `core/store/goal_land.go`)도 빈 touches를 거부한다. 빈 touches를 만들던 엔진 경로는 release fix Goal뿐이었고 p2-goal-branch의 `land-flow`가 없앤다 (6절의 등록 전제) (착륙의 fix·sync Task는 지적 파일·바뀐 파일·충돌 파일을 touches로 갖는다). 저장소에 이미 있는 빈 touches 행(지난 release fix Goal 6개, 예약 Goal `theora-briefer`·`theora-babysitter`)은 done·blocked이거나 스케줄 대상이 아니다. 사람이 그런 Task를 `task retry`로 다시 ready로 만들면 지금처럼 혼자만 실행한다 (§4.5의 그 문장은 "지난 기록 행에만 해당한다"로 고친다). **사용자 결정 (2026-10-10):** 모든 Task는 touches를 갖는다.
3. **판정.** `graph.Startable`(§4.5)은 `shared` 목록을 받아, 겹침을 볼 때 두 Task의 touches에서 shared 접두 안에 드는 항목을 뺀 나머지(배타 경로)만 비교한다. 선언이 전부 shared인 Task는 배타 경로가 없으므로 다른 Task를 막지 않고 막히지도 않는다. 걸러서 빈 목록을 기존 `TouchesOverlap`에 넘기지 않는다 (그 함수는 빈 목록을 "겹침"으로 본다). 저장된 빈 touches 행(2항)만 예외로, 걸러 내기 전에 비어 있으면 지금처럼 모든 Task와 겹친다.
4. **안전.** shared는 스케줄링에서만 빠진다. 같은 줄을 동시에 고치면 Task 병합 때 §17.32 충돌 round, 다른 Goal과는 p2-goal-branch의 착륙 sync Task가 푼다. 코드 경로(`core/`, `cmd/`)는 기본값에 넣지 않는다.
5. **§4.5·§10 문장.** "`touches` 배제" 항목에 shared 경로 규칙을 더하고 "`touches`가 없는 Task는 혼자만 실행한다"를 "지난 기록의 빈 touches 행만 혼자 실행한다. 새 Task는 touches가 필수다"로 고친다. §10 Goal JSON 검증의 "`touches`는 선택"을 "`touches`는 필수(1~50개)"로 고친다.

## 5. Goal 작성 규칙 (OPERATOR-BRIEF §2)

체크리스트에 더한다: touches에는 그 Task가 **확실히** 바꾸는 파일·디렉터리만 넣는다. 상한 갱신(`theora.budget.json`), 설계 문서의 대응 문장처럼 부수적으로 생길 수 있는 변경은 허용 경로에는 적되 touches에 넣지 않는다. 같은 파일을 동시에 고치게 되면 §17.32의 충돌 round가 푼다. 그리고 "DESIGN §3.1 상한 기록"을 허용 경로에 적지 않는다.

## 6. 등록 전제

이 Goal은 p2-goal-branch(G-82)의 전환 뒤에 새 흐름의 첫 Goal로 등록한다 (사용자 결정 2026-10-10의 순서: G-82 → 전환 → p2-design-split → p2-review-protocol). 그 전제가 이 설계의 몇 곳을 성립시킨다: 4-2의 touches 필수화는 release fix Goal 생성 경로(`core/release/text.go`의 touches 없는 Task와 그 테스트 `TestBuildReleaseFixGoal`·`TestReleaseFixGoalOmitsDepsAndTouches`)를 `land-flow`가 지운 뒤라야 그 경로를 깨뜨리지 않는다. 그래서 첫 Task `budget-file`은 `p2-goal-branch/land-flow`에 교차 의존을 두어 이 전제를 기계로도 지킨다 (전환 뒤에는 p2-goal-branch 5-2대로 그 Goal이 착륙한 뒤에 이 Goal 전체가 시작된다).

## 7. Task (Goal `p2-design-split`)

테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. 모든 Task는 막히면 `theora.budget.json`(Task 1 뒤) 또는 `core/policy`의 상수(Task 1 전)를 측정값으로 올릴 수 있다.

1. **`budget-file`** (deps `p2-goal-branch/land-flow`, 약 120줄) — 1절. `theora.budget.json` 첫 판, `core/policy/budget.go`의 `ReadBudget`·`MeasureBudget`과 검사가 그것을 쓰도록, `cmd/theora → core/policy` 방향, DESIGN §3.1을 규칙만으로(1-5). 완료 조건 테스트: `TestReadBudgetStrict`(모르는 키·빠진 키·0 이하 거부), `TestMeasureBudgetMatchesPolicyCount`(같은 저장소에서 `core/policy`의 옛 계산과 같은 값), `TestPolicyUsesBudgetFile`(임시 루트의 파일 값을 낮추면 policy 검사가 그 값으로 실패), `TestPolicyImportsAllowBudgetFromCommand`(`cmd/theora → core/policy`는 허용, `core/policy → core/*`는 거부), 기존 경계값 테스트는 단언을 바꾸지 않고 fixture에 예산 파일만 더해 통과. 변경 허용 경로: `theora.budget.json`(새), `core/policy/budget.go`(새)·`budget_test.go`·`policy_test.go`(fixture의 예산 파일)·`source_test.go`(`cmd/theora → policy` 방향), `docs/core/DESIGN.md`(§2.1의 `core/policy` 설명, §2.2 방향 표, §3.1 표, §3.4-2·3 문장). touches: `theora.budget.json`, `core/policy/`, `docs/core/DESIGN.md`.
2. **`console-budget`** (deps `budget-file`, 약 150줄) — 2절. `/api/settings`의 `budget`, 코드 예산 카드, `max_parallel_tasks` 입력과 `POST /settings/limits`, `config.SaveLimits`. 완료 조건 테스트: `TestSettingsBudgetCard`(상한·측정·사용률, 측정 실패 시 `error`만), `TestSaveLimitsKeepsOtherKeys`(다른 키·내용 보존, 원자적 쓰기, 성공 때만 wake), `TestSettingsLimitsRejectsOutOfRange`, `TestSettingsLimitsAppliesNextAdmission`(§17.46의 settings 감지와 함께). 콘솔 화면 확인은 Goal 뒤 운영 세션이 한다. 변경 허용 경로: `cmd/theora/console_settings.go`·`console_write.go`·`console_api.go`·`console/views.js`·`console/console.js`·`console/console.css`, `core/config/config.go`·`roles.go`(`rolesMu` 공유만)와 새 `limits.go`, 테스트 `cmd/theora/console_settings_test.go`·`console_write_test.go`·`console_api_test.go`, `core/config/limits_test.go`(새). touches: `cmd/theora/console_settings`, `cmd/theora/console_write`, `cmd/theora/console_api`, `cmd/theora/console/`, `core/config/config.go`, `core/config/roles.go`, `core/config/limits`.
3. **`shared-paths`** (deps `budget-file`, 약 80줄) — 4절. `limits.shared_paths` 설정(기본값·검증·§17.46 다음 admission 적용), `ParseGoalSpec`의 `touches_required`, `graph.Startable`의 shared 인자(저장된 빈 touches 행만 늘 겹침), engine admission이 설정값을 넘김, `core/engine/settings.go`의 설정 변경 감지(`Limits`에 목록이 생겨 구조체 `!=` 비교가 안 되므로 목록은 내용으로 비교). 완료 조건 테스트: `TestStartableIgnoresSharedPaths`(코드 경로가 다르고 문서만 겹치는 두 Task가 함께 시작), `TestStartableAllSharedNeverBlocks`, `TestGoalSpecRequiresTouches`(없음·빈 배열 거부, path `$.tasks[i].touches`), `TestStartableStoredEmptyTouchesAlone`(저장된 빈 touches 행은 전부 shared인 Task와도 겹친다: 실행 중·후보 두 순서와 같은 admission 묶음), `TestConfigSharedPathsDefault`, `TestSettingsReloadSharedPaths`(같은 목록을 다시 읽으면 변경 없음, 목록이 바뀌면 다음 admission부터). 변경 허용 경로: `core/graph/ready.go`·`spec.go`와 테스트, `core/store/goal_land.go`(`AddTask`의 같은 검사)와 테스트(`graph_test.go`의 기존 `Startable` 호출과 touches 없는 Goal JSON을 쓰는 기존 테스트 fixture에 touches를 더하는 것 포함), `core/engine/scheduler.go`·`types.go`(Limits)·`settings.go`(변경 감지)와 테스트, `core/config/config.go`와 새 `shared_test.go`, `cmd/theora/run.go`·`settings_reload.go`(값 전달·다시 읽기)와 테스트, `docs/core/DESIGN.md`(§4.5 문장, §10 touches 검증 문장, §11 설정 예시와 키 설명, §17.46 표 한 줄), 그리고 touches 없는 Goal JSON을 쓰는 다른 패키지의 기존 테스트(`core/store`·`core/engine`·`cmd/theora`의 `_test.go`, Goal JSON에 touches를 더하는 것만). touches: `core/graph/ready`, `core/graph/spec`, `core/graph/graph_test.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/settings`, `core/engine/shared_paths_test.go`, `core/config/config.go`, `core/config/shared_test.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload`, `docs/core/DESIGN.md`.
4. **`design-split`** (deps `shared-paths`, production 0줄, 문서 이동) — 3절·5절. `docs/core/design/` 파일들, 목차 DESIGN.md, 두 파싱 테스트의 경로, 링크, REVIEW-PROTOCOL의 대응 두 줄, OPERATOR-BRIEF §2의 touches 규칙. 완료 조건: `TestSchemaMatchesDesign`·`TestConfigDefaultsMatchDesign`이 새 파일로 통과, 옮긴 파일들을 순서대로 이어 붙인 본문이 옮기기 직전(`budget-file`·`shared-paths` 반영 뒤) DESIGN.md 본문과 같다는 확인 — 링크가 든 줄을 빼지 않고 링크 목적지(`(...)` 안)만 정규화한 두 텍스트의 diff가 비어야 한다 (명령과 결과 원문을 submit에 남긴다), `go run ./cmd/structurecheck -root .` hard finding 없음. 변경 허용 경로: `docs/core/DESIGN.md`, `docs/core/design/`(새), `core/store/store_test.go`, `core/config/config_test.go`, `AGENTS.md`, `README.md`, `docs/core/OPERATOR-BRIEF.md`·`IMPLEMENTER-BRIEF.md`·`REVIEW-PROTOCOL.md`·`TASKS.md`, `roles/`, `docs/design/`. touches: 같은 목록.

의존: `budget-file` → (`console-budget`, `shared-paths` → `design-split`). `design-split`은 DESIGN.md를 옮기므로 DESIGN 문장을 고치는 앞 두 Task(`budget-file`, `shared-paths`) 뒤에 둔다. `console-budget`은 `shared-paths`와 `core/config/config.go`가 겹쳐 차례로 돌고, `design-split`과는 함께 돈다.
