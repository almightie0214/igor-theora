# Goal 번호 열과 묶음 정렬을 맞춘다 (goal-id-order)

Task 보드의 Goal별 보기에서 Goal 번호와 제목을 해당 열에 놓고, ID 머리로 Goal 묶음만 정렬하며 안쪽 Task는 번호 오름차순을 유지한다.

## 0. 결과와 확인

- 처음 요청: ID 열에 Goal이 따로 놓이지 않아 ID 정렬로 Goal 순서를 바꿀 수 없는 문제를 고친다.
- 사용자 결정: 여섯 단계 순환은 채택하지 않는다. ID 머리는 Goal 오름차순 → Goal 내림차순 → 기본 순서의 세 상태를 순환한다. ID 정렬에 Task 역순을 결합하지 않는다. Goal 번호는 ID 열, 이름은 제목 열에 맞추고 접힘 상태와 끝난 Goal 구분을 유지한다.
- 관찰 가능한 결과: ID를 눌렀을 때 Goal과 그 자식들이 묶음 단위로 이동한다. 어느 방향에서도 각 Goal 안 Task는 번호 오름차순이다. 기본 상태로 돌아가면 서버에서 받은 Goal 순서를 되찾는다. 제목·상태 정렬의 기존 Task 정렬 기능은 별도로 유지한다.
- 검토 전 필수 확인: 구현자가 임시 홈·DOM fixture의 실제 화면 모듈에서 기존 `TestConsoleExecution/executionBrowser` 및 `TestConsoleNavigation/navigationBrowser` 계약에 회귀 사례를 추가한다. 아래 §4의 완료 조건을 검사하고 후보 gate 원문을 독립 검토자에게 전달한다. 전체 검사는 gate가 한다. 별도 `checks`는 `[]`이며 이미 gate가 실행하는 계약 검사를 중복 지정하지 않는다. 현재 설계 대화에서는 테스트·gate를 실행하지 않았다.
- 착륙 뒤 운영 관찰: 운영 세션이 Goal done 뒤 새 UI 판본을 headless Chromium/Edge로 열어 1440×900·1024×768·390×844, 라이트·다크에서 번호/제목 열 맞춤, 긴 이름, 상태·진행·동작의 접근성, ID 반복 클릭과 접힘 유지, 프로젝트 묶기 안팎을 확인한다. [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 `.theora/evidence/goal-id-order/`에 판본·확인/미확인 목록과 캡처를 남겨 사용자에게 보낸다. 실제 터치·보조기기 검수는 별도 미확인 여부를 명시하며 자동 DOM 검사로 완료를 주장하지 않는다. 이 관찰은 Task의 검토 전 수동 검사 의무가 아니다.
- 기존 명세는 Goal별 ID를 Task 번호 정렬로 정의하므로 이번 변경은 그 동작을 바꾸는 사양 변경이다. `defect_of`는 지정하지 않는다.

## 1. 부족한 것과 재사용할 경계

1. **Goal 묶음 정렬 자체가 없다.** `cmd/theora/console/console.js.d/30-goal-board.js:33–44`는 열린/끝난 Goal을 입력 순서로 나열하고 자식 Task에만 `compareTasks`를 적용한다. 같은 함수가 단일 프로젝트·전체 프로젝트·프로젝트별 묶기에 쓰인다(`:9–17`). 이 공통 소유 지점에서 묶음 순서를 결정해야 한다.
2. **ID 방향이 Task 번호까지 뒤집는다.** `cmd/theora/console/console.js.d/28-board.js:15–22`는 기본 비교값을 Task `seq`로 두고 고른 열의 내림차순을 그 값에 적용한다. Goal 묶음과 Task의 정렬 대상을 구별하지 않은 것이 원인이다. ID일 때는 Goal 비교만 방향을 적용하고 Task 번호 비교는 오름차순으로 고정해야 한다.
3. **Goal 머리가 열 의미를 잃는다.** `cmd/theora/console/views.js.d/16-board.js:104–111`는 프로젝트·Goal 번호·이름·상태·진행·동작을 전 열 `colspan` 한 칸에 넣는다. 자식은 이미 ID·제목·상태·동작의 네 칸이다(`:116–118`). 같은 열 구성으로 Goal 머리도 그린다. `cmd/theora/console/console.css.d/32-bulk.css:19–25`와 `cmd/theora/console/console.css.d/12-tables.css:56`의 머리 래퍼 기반 배치는 새 칸 구조에 맞춰야 한다.
4. **기본 표시와 명세를 함께 고쳐야 한다.** `cmd/theora/console/table.js:11`은 Goal별 기본 정렬 표시를 ID 오름차순으로 선언하지만, 현행 Goal 순서는 응답 순서다. `docs/core/design/18-console.md:131`은 응답 순서를, `:142`는 Goal 묶음을 고정하고 Task만 정렬하는 동작을 명시한다. 이번 사용자 결정에 따라 기본은 응답 순서, 명시적 ID 정렬은 Goal 번호순으로 구분하고 기본 상태에 오름차순인 것처럼 표시하지 않는다.
5. **기존 검사를 확장하면 된다.** `cmd/theora/console_board_columns_test.mjs:200–205`는 Goal별 정렬 머리와 상태별 Task 순서를 검사하지만 Goal 묶음 ID 정렬과 자식 번호 유지의 약속은 없다. `cmd/theora/console_route_project_groups_test.mjs:65–80`은 프로젝트/Goal/끝난 Goal 접힘의 출처 격리를 검사한다. 기존 실행 경계는 `cmd/theora/browser_contract_test.go:43–57`, `cmd/theora/contracts_test.go:346–350` 및 `:438–440`이며 Node 실행은 `cmd/theora/console_browser_test.go:45–52` 하나를 쓴다. 새 프로세스 실행 경계는 필요 없다.

읽은 자료의 한계: 현재 checkout은 `git branch --show-current` 결과 `main`이다. `git status --short`에는 `?? benchmarks/frontier/`가 있었으며 이 경로는 읽거나 수정하지 않았다. Turn의 Base 확인은 실패했으므로 고정된 실행 base를 확보했다고 주장하지 않는다. 위 근거는 이 대화에서 직접 다시 읽은 현재 파일이며 구현자는 실제 Task base에서 재확인한다.

## 2. 정렬 소유권과 순서

### 2.1 세 상태

`table.js`의 기존 `nextOrder`와 `state.tableOrders.goals`를 재사용한다. 상태를 추가하거나 URL·localStorage에 정렬을 저장하지 않는다.

| 상태 | Goal 묶음 | Goal 안 Task |
| --- | --- | --- |
| 기본 `sort:''` | 응답 순서 | 번호 오름차순 |
| `sort:'id', dir:'asc'` | Goal 번호 오름차순 | 번호 오름차순 |
| `sort:'id', dir:'desc'` | Goal 번호 내림차순 | 번호 오름차순 |

기본 → 첫 클릭 오름차순 → 둘째 클릭 내림차순 → 셋째 클릭 기본으로 돌아간다. 기본 상태에서는 ID 방향 chevron을 보이지 않고 `aria-sort='none'`으로 표시한다. 선택 상태에서만 실제 방향을 표시한다. 다른 열에서 ID로 전환하면 첫 방향부터 시작한다.

번호 비교는 표시 문자열 전체를 문자열로 비교하지 않는다. 기존 상태별 Goal 비교의 출처 접두→Goal 숫자 `seq` 기준을 재사용하고, 같은 표시 번호는 출처/Goal 키로 결정적으로 구분한다. 한 프로젝트에서는 숫자 `seq` 순서다. 접두가 바뀌면 현재 프로젝트 목록의 접두를 사용한다. 선택한 방향은 Goal 비교 전체에만 적용한다.

### 2.2 묶음 경계

정렬은 `goalSections`가 소유한다. 열린 Goal 목록과 끝난 Goal 목록 각각에 같은 ID 비교를 적용하되 둘 사이의 `끝난 Goal` 띠는 이동하지 않는다. 자식이 Goal과 분리되지 않도록 데이터 묶음을 먼저 정렬한 뒤 그린다. 원본 `d.goals`·snapshot·캐시 배열을 제자리 정렬하지 않아 기본으로 돌아갈 때와 다른 화면의 순서를 오염시키지 않는다.

프로젝트로 묶기가 꺼져 있으면 현재 범위 전체의 Goal을 비교한다. 켜져 있으면 출처 목록 순서의 프로젝트 띠는 유지하고 각 프로젝트 안의 열린/끝난 Goal에만 정렬을 적용한다. 단일 프로젝트·전체 프로젝트·끝난 Goal의 지연 조회·검색/필터 결과가 동일한 공통 경로를 탄다. 제목·상태 머리는 현재처럼 각 Goal 안의 Task를 정렬하며 Goal 묶음을 추가로 정렬하지 않는다. 그 열에서 ID로 바꾸거나 기본으로 돌아가면 자식은 다시 번호 오름차순이다.

정렬은 화면 순서만 바꾼다. 실행 우선순위·실행 선택·generation·서버 요청·DB에는 쓰지 않는다. 접힘 키는 계속 출처/Goal을 사용하며 정렬 상태는 SSE 갱신·보기 전환·상세 왕복에 유지되고 새로고침·프로젝트 선택 변경에 초기화된다.

## 3. Goal 머리의 네 열

외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.7·§5.1·§5.2, 행동은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 원칙 3·7·11·14를 따른다.

- `ID`: 접기/펴기 버튼, chevron과 출처 접두 Goal 번호. `data-goal-group`과 `aria-expanded`를 유지하고 접근 이름에는 프로젝트와 Goal 전체 이름을 남긴다. 같은 Goal에 접기 버튼을 중복 생성하지 않는다.
- `제목`: Goal 이름을 배치하고 기존 대기 칩·우선순위 칩·진행 수를 같은 칸의 보조 정보로 유지한다. 프로젝트는 ID의 툴팁/접근 이름으로 구분하여 긴 프로젝트 이름이 번호 열을 차지하지 않게 한다. 말줄임한 전체 제목은 기존 툴팁과 Task 상세 Goal 탭으로 읽는 길을 유지한다. Task 없는 Goal은 원칙 14의 같은 자리 펼쳐 읽기를 사용해 전문을 읽을 수 있게 한다.
- `상태`: 기존 Goal 상태 표시를 자기 칸에 둔다.
- `동작`: 기존 우선순위 넣기/빼기 및 Goal 전체 실행 버튼을 자기 칸에 둔다. 기존 허용 조건·요청 중 상태·오류 표시·출처 라우팅은 바꾸지 않는다. 닫힌/완료 Goal의 동작 제한도 유지한다.

표의 `colgroup`과 열 너비 저장은 기존 틀을 그대로 쓴다. 번호를 같은 폭에 놓으려고 별도의 고정 폭 grid나 새 저장 키를 만들지 않는다. 실제 Goal 행만 네 칸으로 바꾸고 프로젝트 띠·끝난 Goal 띠·로딩/오류/빈 안내의 `colspan`은 유지한다. 칸 분할 후에도 머리의 포커스 보관/반환은 출처/Goal을 기준으로 기존 `boardFocus`·`focusBoard`에 잇는다. CSS의 래퍼 의존 선택자는 이 새 소유 구조에 맞춰 함께 고친다.

현재 동작 정본은 같은 Task에서 `docs/core/design/18-console.md` §18.4(기본 정렬 표시)·§18.5(Goal별 열과 정렬 대상)를 제자리 수정한다. 시각 구조는 `docs/core/ui-design-standard.md` §5.2에 Goal 보드 머리 규칙을 적는다. 동작 문구는 `docs/core/uiux-principles.md` 원칙 11에 Goal ID 정렬 범위를 적고, `docs/core/TESTS.md`의 기존 계약 설명에 대응시킨다. DESIGN에는 변경 이력·날짜·이 설계로 향하는 대체 링크를 넣지 않는다.

## 4. 완료 조건 검사

기존 DOM 계약의 입력 변형으로 검사하며 새 최상위 Go 계약을 만들 필요는 없다.

1. `TestConsoleExecution/executionBrowser`: Goal 응답 순서를 숫자순과 다르게 준비하고 각 Goal의 Task 입력도 뒤섞는다. ID 세 번 클릭으로 오름차순·내림차순·원래 응답 순서가 관찰되고, 모든 단계의 자식 Task는 번호 오름차순임을 검사한다. 번호 2와 10으로 문자열 정렬 오류도 구별한다. `aria-sort`와 chevron의 실제 선택 상태도 검사한다.
2. 같은 계약: Goal 머리의 ID/제목/상태/동작이 해당 의미의 칸에 있고, 접기·키보드 활성화·우선순위/전체 실행의 대상 출처가 유지됨을 검사한다. 기존 머리 버튼에 우선순위 칩이 들어 있다는 기대는 새 칸 의미에 맞게 행/제목 칸 검사로 수정한다. 픽셀·색·폭·CSS 문자열은 단언하지 않는다.
3. `TestConsoleNavigation/navigationBrowser`: 기존 프로젝트 묶기 시나리오에 Goal이 복수인 입력을 더해 프로젝트 띠 고정, 프로젝트별 ID 정렬, 끝난 Goal 띠 아래 정렬과 접힘 독립성을 검사한다. 같은 번호가 다른 출처에 있어도 자식·접힘이 섞이지 않아야 한다.
4. 선택한 내림차순 상태에서 SSE로 Goal을 추가/갱신한 뒤 순서가 재적용되고 접힌 Goal과 열린 상세·검색/필터가 유지되는지 검사한다. 기본으로 돌아간 뒤 데이터의 응답 순서가 오염되지 않았는지도 확인한다. 종료 Goal 자식 조회 실패는 기존 로딩/오류 행을 남기며 다른 Goal을 가리키거나 Task 정렬을 뒤집지 않는다.
5. 기존 제목·상태 Task 정렬, 상태별 보드 정렬 및 실행 제어 회귀 검사를 그대로 유지한다. 검토 전 증거는 후보 gate 결과이며, 착륙 뒤 열 맞춤과 좁은 화면은 §0의 운영 관찰로 별도 확인한다.

## 5. 제외

- ID 클릭으로 Task 번호 내림차순 만들기, 여섯 상태 순환, 새 정렬 메뉴.
- 제목·상태 머리로 Goal 자체를 새로 정렬하는 기능.
- 상태별 보드·그래프·작업 이력의 정렬 정책 변경.
- 실행 우선순위 재배치, 서버 API·DB·스케줄러 변경.
- 예산 체계·gate 정의·언어 표 변경. 새 번역 문구 없이 기존 번호·제목·상태·동작 표기를 재사용한다.

## 6. Task

1. **`goal-id-sort` — Goal 번호 열과 묶음 정렬을 맞춘다** (production 약 180줄 변경 예상, 실측 아님) — 읽을 절: 이 Goal 설계 §0–§5, DESIGN §3·§18.4·§18.5·§14.2–§14.4, UI 디자인 표준 §3.7·§5.1·§5.2, UI/UX 원칙 3·7·11·14. 부족한 것: 1–5. 완료 조건 검사: 기존 `TestConsoleExecution/executionBrowser`와 `TestConsoleNavigation/navigationBrowser`에 §4의 입력/단언을 추가해 ID의 Goal 세 상태 순환·자식 Task 번호 유지·네 칸 의미·프로젝트/끝난 Goal 경계·SSE와 접힘/포커스 유지를 확인한다. 허용 경로: `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/table.js`, `cmd/theora/console/console.css.d/12-tables.css`, `cmd/theora/console/console.css.d/32-bulk.css`, `cmd/theora/console/console.css.d/52-touch.css`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_route_project_groups_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/table.js`, `cmd/theora/console/console.css.d/12-tables.css`, `cmd/theora/console/console.css.d/32-bulk.css`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. deps: 없음. checks: `[]`. 전체 검사는 gate가 한다. `52-touch.css`와 DOM fixture는 기존 반응형/테스트 준비에 필요한 경우만 변경하며 확정 수정 파일로 touches에 넣지 않았다. DESIGN §18.4·§18.5를 같은 Task에서 현재 동작으로 제자리 고친다. 착륙 뒤 화면 검수는 §0에 따라 운영 세션이 수행한다.

   brief — 이유: Goal 머리와 Task가 같은 ID 열 의미를 공유하지 않고 ID 방향이 Task 비교에만 적용되어 Goal 순서를 바꿀 수 없다. 결과: 번호와 이름이 열에 맞고 ID 클릭으로 Goal만 정렬되며 자식 번호순·접힘·실행 동작이 유지된다. 방법: 기존 Goal 묶음 그리기에서 비파괴적으로 Goal을 정렬하고 Task 비교의 ID 방향을 분리하며, 머리를 기존 네 열과 공용 표 틀로 그린다.
