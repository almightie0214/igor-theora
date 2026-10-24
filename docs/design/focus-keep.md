# 재그리기 포커스 복원을 한 함수로 모은다 (focus-keep)

사용현황 목록·우선순위 패널·캐시 통계 표·폴더 트리는 내용을 통째로 바꿀 때 공용 함수 `keepFocus` 하나로 포커스를 되돌린다. 그래서 이 영역에 `data-*` 키를 가진 컨트롤을 새로 넣으면, 화면마다 목록에 적지 않아도 다시 그린 뒤 포커스가 그 컨트롤로 돌아온다.

## 0. 결과

**처음 요청.** retro 카드 R11021.1(issue 862). 이번 기간 리뷰 차단 5건이 모두 "다시 그린 뒤 키보드 포커스가 사라진다"는 결함이었다. 카드는 innerHTML을 교체하는 곳마다 포커스를 따로 저장하고 되돌리지 말고, 공용 함수 하나에 맡기자고 제안했다.

**사람이 정한 것** (2026-10-24 대화)
- A안을 고른다. 공용 함수를 만들고 innerHTML을 교체하는 네 곳을 옮긴다: 26-quotas, 30-goal-board 우선순위 패널, 34-settings 캐시 통계, 63-folder-picker.
- `design.js.d/28-choice.js`는 뺀다. 노드를 옮기는 방식이라 맞지 않는다.
- 나머지 따로 구현한 곳(04-execution, 50-detail, 24-inbox, 28-board, 36-models, 42-roles)도 이번에는 옮기지 않는다.
- 텍스트 caret 복원은 넣지 않는다. 네 영역 안에 텍스트 입력이 없다.
- `ui-language/lang-settings`가 끝난 뒤 진행한다. 그 Task가 26-quotas·63-folder-picker를 고친다.
- Task는 하나다.

**결과 (관찰할 수 있는 상태)**
- `cmd/theora/console/console.js.d/16-focus.js`에 `keepFocus(box, paint, {first, others})`가 있다.
  - 교체 직전에 box 안의 포커스 대상과 그 조상을 §2.1 규칙으로 식별한다.
  - `paint()`가 내용을 바꾸고 나면 §2.2 순서로 새 요소를 찾아 `focus({preventScroll:true})`한다.
- 네 곳의 다시 그리기는 이 함수를 거친다. 화면마다 적어 두던 기억 키 목록(`data-quota`/`href`, `project`/`id`/`part`, `['cache','sort','size']`·`.table-scroll`, 폴더 트리의 `focused` 판정)은 없어진다.
- 사람이 보는 포커스 동작은 지금과 같다.
  - 사용현황: 같은 계정 카드나 그 안의 같은 링크로 간다.
  - 우선순위 패널: 같은 출처·Goal 행의 같은 조작으로 간다. 저장 중이라 비활성이면 그 행으로 간다. 행이 없으면 패널 제목으로 간다. 빼기 뒤 다음 행 → 이전 행 → 제목 순서는 지금처럼 `togglePriorityGoal`이 정한다.
  - 캐시 통계: 같은 provider 토글·정렬 머리·열 경계·표 스크롤 영역으로 간다. 표 밖의 포커스는 건드리지 않는다.
  - 폴더 트리: 트리 안에 포커스가 있었으면 고른 행(없으면 첫 행)으로 간다.
- 같은 규칙에서 따라 나오는 개선이 둘 있다.
  - 사용현황 카드 안의 링크가 사라지면 지금은 포커스가 아무 데도 가지 않는다. 앞으로는 그 카드로 간다.
  - 한도 라벨(`quota-label`)에 있던 포커스는 지금 카드로 옮겨진다. 앞으로는 같은 라벨에 남는다.
- 새로 얻는 것: 네 영역에 `data-*` 키가 있는 컨트롤을 새로 넣으면, 목록을 고치지 않아도 다시 그린 뒤 포커스가 그 컨트롤로 돌아온다.

**확인 방법**
- 리뷰 전 필수 (엔진이 후보에서 돌리는 gate의 affected 테스트, 구현자 Task의 완료 조건)
  - 새 시나리오 `cmd/theora/console_route_focus_test.mjs`(TestConsoleNavigation이 이름 접두로 찾아 돌린다, browser_contract_test.go:43)가 §4 표의 경우를 실제 DOM fixture에서 확인한다. fixture는 제거된 노드의 포커스를 body로 떨어뜨린다(console_dom_fixture.mjs:66). 그래서 복원 단계가 없는 구현에서는 이 테스트가 실패한다.
  - 기존 포커스 단언이 그대로 통과한다.
    - 사용현황: console_toolbar_test.mjs:487·519·532, console_usage_panel_test.mjs:131·162
    - 우선순위: console_board_columns_test.mjs:374·380·381·385-396
    - 캐시: console_account_cache_test.mjs:76·80·96·113·119
    - 폴더: console_route_folder_picker_test.mjs:53
  - 기준: 2026-10-24 main `bd668710`에서 설계자가 직접 실행한 `go test ./cmd/theora -run "^(TestConsoleNavigation|TestConsoleQuota|TestConsoleSettings|TestConsoleExecution)$" -count=1`이 exit 0(103s)이었다.
- 착륙 뒤 운영 관찰
  - 화면 검수(REVIEW-PROTOCOL §8): 착륙 뒤 운영자가 실제 브라우저에서 키보드만으로 확인한다. 사용현황을 열고 조회 갱신, 우선순위 패널에서 넣기·빼기·Alt 이동, 실행 설정 캐시 표에서 Keep Alive 토글·정렬, 폴더 찾기에서 ↑·↓·→. 각각 포커스가 제자리에 남는지 본다. 결과 메모는 `.theora/evidence/focus-keep/`에 남긴다.
  - 다음 retro 기간에 콘솔 Task의 포커스 유실 차단 finding 수와 그 Task들의 review_rounds를 이번 기간(카드 근거: 5건, 2~3 rounds)과 비교한다. 지금은 측정한 효과가 아니라 기대치다.

## 1. 부족한 것

1-1. 네 곳이 기억할 대상을 각자 손으로 고른다. 관찰한 위치:
- 26-quotas.js:30-41: `data-quota`와 `href`
- 30-goal-board.js:65-67·77-83: `project`·`id`·`part`, 선택자 두 개(`.order-handle`, `[data-priority-toggle]`)
- 34-settings.js:103-108: 키 목록 `['cache','sort','size']`와 `.table-scroll`
- 63-folder-picker.js:31·35-36: `focused` 판정과 고른 행

새 컨트롤을 넣으면 그 화면의 목록을 고쳐야 하고, 빠뜨리면 포커스를 잃는다. 카드가 든 다섯 차단의 공통 원인이다.

1-2. 26-quotas.js:37-39는 링크가 사라지면 `target`이 없어 포커스를 어디에도 두지 않는다. 링크가 아닌 카드 안 요소(22-quota.js:44의 `quota-label`, `tabindex="0"`)에 포커스가 있었으면 카드로 옮긴다. 관찰이다.

1-3. 공용 함수가 없다.
- 보드 쪽 28-board.js:230-245의 `boardFocus`/`focusBoard`는 보드 선택자와 필드를 고정해 받는다. 이 Goal은 손대지 않는다(§5).
- `table.js`의 정렬은 노드를 옮기기만 해서 동일성이 유지된다(18-console.md:96).

1-4. DESIGN §18에 교체 영역의 포커스 공통 규칙이 없다. 영역마다 따로 적혀 있다.
- §18.5 우선순위: 18-console.md:109
- §18.8 폴더: :233
- §18.9 캐시: :307 (대상 네 가지를 열거)
- §18.10 사용현황: :326·:328

UI 원칙은 "엔진 이벤트로 목록이 갱신돼도 선택과 포커스가 튀지 않습니다"다(uiux-principles.md:175).

1-5. 검사 대역이 둘이다.
- 공용 fixture(console_dom_fixture.mjs:66)는 노드를 제거할 때 포커스를 잃게 한다. 재사용한다. 이 대역의 속성은 `attrs`와 `dataset`에 나뉘어 있고(:59-61) 속성 이름 목록 API가 없다. 새 함수가 속성 이름을 훑으려면 준비 보강이 필요하다.
- 사용현황 패널 검사는 자기 Node 대역을 쓴다(console_usage_panel_test.mjs:49-50·82). 새 함수가 쓰는 DOM API가 그 대역에 없으면 준비만 보강해야 한다.

1-6. 살아 있는 DOM의 `data-*`에는 그린 쪽이 쓰지 않은 값도 붙는다. 관찰한 것:
- `table.js:140-143`의 `markDrawn`은 provider 묶음 머리를 포함한 모든 tbody 행에 `data-drawn`(표 전체 행 순번)을 붙인다. 이 순번은 정렬의 동순위 기준이다(:136·:160).
- 이 속성은 새 표가 들어온 뒤 MutationObserver의 `adopt` → `applyOrder`에서 붙는다(:193-200, :276-301). 관찰 콜백은 microtask라 교체와 같은 동기 흐름에서는 아직 없다. fixture도 같다(console_dom_fixture.mjs:26-35, `queueMicrotask`).
- `fit`은 크기 조절 제스처 중에 `table`에 `data-sizing`을 붙이고 떼며(:269), `tableSizing.layout()`이 동기로 부른다(:271).
- 캐시 표의 Keep Alive 토글은 `tbody[data-provider]` → `tr.provider-group` → 버튼(`data-cache`, `data-tip`) 안에 있다(views.js.d/42-cache.js:14·16). 새 HTML의 묶음 `tr`에는 키 속성이 없다.

그래서 "모든 `data-*`가 식별 키"라고 정하면 옛 `tr`의 `data-drawn` 때문에 새 `tr`과 맞지 않아 같은 토글을 찾지 못한다. 식별 값과 그린 뒤 붙은 메타데이터를 나누는 규칙이 필요하다.

## 2. `keepFocus` 계약

위치: `cmd/theora/console/console.js.d/16-focus.js`. 조각은 이름순으로 이어 붙고 함수 선언이라 순서와 무관하다. 새 모듈·계층·전역 상태는 만들지 않는다. `table.js`는 바꾸지 않는다(§5).

시그니처: `keepFocus(box, paint, {first, others}={})`
- `paint()`는 box 내용을 바꾸는 호출자 코드다. innerHTML 대입과 그 뒤 동기 처리(`quotaFill`, `placeSurface`, `tableSizing.layout()`, depth 속성 등)를 담는다.
- `first`: 함수다. 같은 키 대상보다 먼저 시도할 요소를 돌려준다.
- `others`: 대체 대상 목록이다. 선택자(문서 전체 기준) 또는 요소를 돌려주는 함수를 순서대로 담는다.
- 복원은 `paint()`가 돌아온 직후 같은 동기 흐름에서 한다. 관찰 콜백(microtask)이 새 DOM에 메타데이터를 붙이기 전이다.

### 2.1 식별

- 시작 조건
  - `document.activeElement`가 box 밖이면 `paint()`만 부르고 끝난다.
  - box 자신이면 `paint()`만 부르고 끝난다(box는 교체되지 않는다).
- **키 속성 후보**는 요소의 `id`, `a`의 `href`, 그리고 `data-*` 속성과 값이다. class·aria·tabindex·disabled는 키가 아니다.
- 키가 아닌 `data-*`는 두 가지다.
  - **표시·정렬 값**: `data-tip`·`data-used`·`data-sort-value`. 그린 쪽이 쓰지만 갱신마다 값이 바뀐다. 고정 목록으로 늘 뺀다.
  - **그린 뒤 붙은 메타데이터**(예: `data-drawn`, `data-sizing`): 공용 부품이 실행 중에 붙인다. 이름을 목록으로 두지 않고 §2.2에서 새 DOM과 비교해 가려낸다. 그래서 이후 부품이 새 메타데이터를 붙여도 이 함수를 고칠 필요가 없다.
- **경로**는 box 바로 아래부터 활성 요소까지의 단계 목록이다.
  - 키 속성 후보가 하나라도 있는 조상마다 한 단계를 둔다: 태그와 키 속성 후보 전체.
  - 마지막 단계는 활성 요소다. 키 속성 후보가 있으면 같은 형식으로 둔다.
  - 끝 요소의 **순번**도 함께 적는다: (태그, 첫 class)가 같은 요소 가운데 몇 번째인지를, box와 각 키 조상 단계 안에서 각각 센다. 끝 요소의 키가 §2.2에서 모두 걸러지거나 원래 없을 때 쓴다.

### 2.2 복원 순서

`paint()`가 끝난 뒤 다음 순서로 찾는다.

1. `first`가 있으면 그 결과.
2. 경로를 위에서부터 차례로 좁혀 찾은 끝 요소. 한 단계는 지금 범위(box 또는 직전에 맞은 단계 요소) 안에서 이렇게 맞춘다.
   - **걸러내기**: 그 단계의 속성 이름 가운데 범위 안의 같은 태그 요소 어디에도 없는 이름은 그린 뒤 붙은 메타데이터로 보고 뺀다. 새 DOM은 방금 그린 마크업과 `paint` 안의 동기 처리만 가졌기 때문이다.
   - 남은 키가 없으면 그 단계는 건너뛴다. 범위는 그대로 둔다.
   - 남은 키가 있으면, 같은 태그이고 남은 키를 모두 같은 값으로 가진 요소를 찾는다. 여럿이면 남은 키 밖의 키 속성 후보가 가장 적은 것, 그다음 문서 순서로 고른다.
   - 이름은 범위 안에 있는데 값이 같은 요소가 없으면 대상이 사라진 것이다. 경로 찾기를 멈춘다. 건너뛰지 않으므로, 사라진 묶음 대신 다른 묶음 안의 같은 키 요소로 가지 않는다.
   - 끝 단계의 키가 없거나 모두 걸러지면 (태그, 첫 class, 순번)으로 찾는다. 순번은 마지막으로 맞은 단계(없으면 box) 안에서 센 값을 쓴다.
3. 2에서 맞은 키 조상 가운데 가장 깊은 것부터, 포커스를 받을 수 있는 것. 건너뛴 단계는 맞은 조상이 아니다.
4. `others`의 순서.

각 후보는 포커스를 받을 수 있어야 쓴다.
- 문서에 연결되어 있다.
- `tabindex` 속성이 있거나 `a[href]`·`button`·`input`·`select`·`textarea`·`summary`다.
- 폼 컨트롤이면 자기나 조상 `fieldset`이 disabled가 아니다.

결과
- 처음 맞는 후보에 `focus({preventScroll:true})`를 하고 끝난다.
- 아무 후보도 없으면 포커스를 옮기지 않는다. 오류도 내지 않는다.
- box가 `[hidden]` 조상 안에 있으면 복원하지 않는다.
- 스크롤 위치는 함수가 다루지 않는다. 호출자가 지금처럼 보관·복원한다.

알려진 한계: 묶음이 통째로 사라지고 그 키 이름을 가진 요소가 범위 안에 하나도 없으면, 그 단계는 메타데이터와 구별되지 않아 건너뛴다. 그때 같은 키의 끝 요소가 범위 안 다른 곳에 있으면 그리로 간다. 네 영역에서는 생기지 않는다. 사용현황 카드는 안에 링크가 없고 카드 자신이 끝 요소다(22-quota.js:29). 우선순위 행과 캐시 토글의 키는 출처·provider를 담아 다른 묶음에 같은 값이 없다.

## 3. 네 곳 적용

| 영역 | 호출 | first | others |
| --- | --- | --- | --- |
| 사용현황 `quotas()` | 26-quotas.js의 `#quota-list` 교체를 `paint`로 감싼다. scrollTop 보관·복원은 바깥에 남긴다. | 없음 | 없음 |
| 우선순위 `paintPriority()` | `#page-detail-body` 교체 | 없음 | `#priority-title` |
| 캐시 `loadCache()` | `[data-cache-report]` 교체와 `tableSizing.layout()` | 없음 | 없음 |
| 폴더 `paintFolders()` | `#folder-list` 교체와 depth 속성 | 고른 행, 없으면 첫 `treeitem` | 없음 |

- 우선순위: 지금의 "비활성이면 행"은 §2.2-3이 맡는다. 비활성 묶음의 행은 `tabindex="-1"`이라 포커스를 받는다. 비활성 버튼은 `fieldset[disabled]` 안이라 건너뛴다.
  - `priorityFocus`는 `togglePriorityGoal`(빼기 뒤 다음·이전 행)과 Alt 이동에서 계속 쓴다. `paintPriority`에서만 호출을 뺀다.
- 폴더: 키보드 이동은 고른 행을 바꾼 뒤 다시 그린다. 그래서 이전 행보다 고른 행을 먼저 찾는다(`first`). 트리 밖 포커스(이름 입력·버튼)는 §2.1의 box 밖 조건으로 건드리지 않는다.
- 캐시: Keep Alive 토글의 경로는 `tbody[data-provider]` → `tr[data-drawn]` → `button[data-cache]`이다(크기 조절 중이면 앞에 `table[data-sizing]`). 교체 직후 새 `tr`에는 `data-drawn`이 없으므로 그 단계는 걸러져 건너뛰고, `tbody`와 버튼은 마크업 키로 맞는다. `table[data-sizing]`은 `layout()`이 새 표에도 같은 값을 붙이면 맞고, 붙이지 않으면 걸러진다. `data-drawn` 값이 앞 provider의 행 수에 따라 바뀌어도 결과는 같다.
  - `.table-scroll`은 키가 없어 (div, `table-scroll`, box 안 순번)으로 찾는다. 오류 문단이 앞에 생기거나 사라져도 순번은 같은 태그·class 안에서만 세므로 같은 영역을 찾는다.

DESIGN 고침(같은 Task)
- §18.4에 교체 영역의 공통 포커스 규칙(§2.1·§2.2 요지: 식별 키, 표시·정렬 값 제외, 새 DOM에 없는 이름은 그린 뒤 붙은 메타데이터로 건너뜀, 복원 순서)을 현재 동작으로 적는다.
- §18.9 캐시 문장(18-console.md:307)의 대상 열거는 "표 안에 있던 포커스"로 바꾼다.
- §18.5(:109)·§18.8(:233)·§18.10(:328)은 동작이 같으므로 고치지 않는다.

## 4. 검증

새 시나리오 `cmd/theora/console_route_focus_test.mjs`는 `console_dom_fixture.mjs`로 부팅한다. fixture의 `run`으로 실제 `keepFocus`를 부르고, `paint`로 box의 innerHTML을 같은 구조의 새 HTML로 바꾼다. box는 `document.body` 아래에 붙여 표 관찰이 실제로 돌게 한다. 아래는 한 시나리오 안의 표 줄이다.

| 경우 | 단언 |
| --- | --- |
| 어떤 화면 목록에도 없는 `data-new-control="x"` 버튼에 포커스 | 교체 뒤 `activeElement`가 새 노드이고 이전 노드와 다르며 같은 키다 |
| 키 행 안의 키 없는 버튼(`button.order-handle`)에 포커스 | 같은 행의 같은 순번 버튼 |
| 대상의 `data-tip` 값만 바뀜 | 같은 대상 |
| 실제 캐시 표: box를 `V.cacheReport` 결과로 채우고 microtask를 흘려 provider 묶음 `tr`에 `data-drawn`이 붙은 것을 먼저 단언한 뒤, 앞 provider의 모델 행 수가 다른 보고로 교체 | 교체 뒤 `activeElement`가 새 표의 같은 `data-cache` 토글이다 |
| 묶음 `data-g="a"`가 사라지고 `data-g="b"` 안에 같은 키의 끝 요소가 있음 | b의 끝 요소로 가지 않고 `others`의 첫 존재 대상 |
| 대상이 사라지고 키 조상 행은 남음 | 그 행 |
| 대상 버튼이 `fieldset[disabled]` 안 | 그 행, 행도 없으면 `others`의 첫 존재 대상 |
| 조상까지 모두 사라짐 | `others`의 순서대로 처음 존재하는 것 |
| `first`가 있음 | 같은 키 대상이 있어도 `first` |
| 포커스가 box 밖 | 포커스 불변, `paint`는 불림 |
| 후보 없음 | 예외 없이 포커스를 옮기지 않음 |

- `paint` 뒤 복원을 빼면 첫 줄부터 `activeElement`가 body라 실패한다.
- 실제 캐시 표 줄은 "모든 `data-*`가 키"인 구현에서 실패한다. 걸러내기 없이 건너뛰기만 하는 구현은 `data-g` 줄에서 실패한다.
- 실제 캐시 표 줄의 `data-drawn` 사전 단언은 표 관찰이 돌지 않아 시험이 헛도는 것을 막는다.
- 네 화면의 실제 이벤트 경로는 §0의 기존 단언이 그대로 덮는다. 캐시 성공·실패 응답 경로는 console_account_cache_test.mjs:74-76·94-96이다.
- 기존 단언·기대값은 바꾸지 않는다. 대역이 새 DOM API(속성 이름 목록 등)를 지원하지 않아 실패하면 준비만 보강한다(DESIGN §3.5-1). 해당 파일은 `console_dom_fixture.mjs`, `console_usage_panel_test.mjs`다.
- TESTS.md의 ConsoleNavigation 계약 문장에 "내용을 교체하는 영역의 포커스는 같은 키 요소 → 남은 키 조상 → 화면의 대체 대상 순으로 돌아오며, 그린 뒤 붙은 속성은 식별에 쓰지 않는다"를 한 구절 더한다. 시나리오는 이름 접두로 자동 실행되므로 Go 목록은 고치지 않는다(browser_contract_test.go:43).

## 5. 하지 않는 것

1. `design.js.d/28-choice.js`: 노드 이동 방식이라 대상이 아니다.
2. 04-execution·50-detail(`focusExecution`), 24-inbox, 28-board(`boardFocus`/`focusBoard`, 상태별·완료 표), 36-models, 42-roles는 옮기지 않는다. 다음 retro가 효과를 보고 정한다.
3. 텍스트 입력의 caret·선택 범위 복원은 넣지 않는다.
4. "내용이 같으면 교체하지 않는다"는 넣지 않는다. 네 곳 모두 이미 HTML 비교로 건너뛴다(26-quotas.js:29, 30-goal-board.js:73).
5. 스크롤 보관을 함수로 옮기지 않는다.
6. 화면 모양·문구는 바꾸지 않는다.
7. `table.js`의 `data-drawn`·`data-sizing`을 다른 저장 방식으로 옮기지 않는다. 정렬 순번과 그 시험(console_table_test.mjs:261-266)이 쓰고, §2.2의 걸러내기가 이름을 몰라도 처리한다.

## 6. Task

1. **`focus-one-rule` — 네 영역의 포커스 복원을 keepFocus로 옮긴다** (약 280줄) — §2·§3·§4. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6. 완료 조건 테스트: `cmd/theora/console_route_focus_test.mjs`(TestConsoleNavigation)가 §4 표의 열한 경우를 단언하고, 복원을 빼면 실패하며, 실제 캐시 표 줄은 `data-drawn` 사전 단언 뒤 같은 provider 토글을 확인한다. TestConsoleQuota·TestConsoleSettings·TestConsoleExecution·TestConsoleNavigation의 기존 포커스 단언(§0 목록)이 단언 변경 없이 통과한다. 변경 허용 경로: `cmd/theora/console/console.js.d/16-focus.js`, `cmd/theora/console/console.js.d/26-quotas.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/console/console.js.d/63-folder-picker.js`, `cmd/theora/console_route_focus_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/console_usage_panel_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.js.d/16-focus.js`, `cmd/theora/console/console.js.d/26-quotas.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/console/console.js.d/63-folder-picker.js`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: `ui-language/lang-settings`.

   brief — 왜: 기억할 키를 화면마다 손으로 골라서 새 컨트롤이 빠질 때마다 포커스를 잃었고, 리뷰가 그것을 반복해 잡았다. 무엇을: 공용 `keepFocus`와 네 호출부, 그 규칙의 DESIGN §18.4 문장. 어떻게: 교체 직전 활성 요소의 키 경로(`id`·`href`·표시·정렬 값이 아닌 `data-*`, 끝 요소의 태그·첫 class·순번)를 기억한다. `paint` 직후 동기로, 새 DOM의 같은 태그 요소 어디에도 없는 이름은 그린 뒤 붙은 메타데이터로 걸러 건너뛰고, `first` → 같은 경로 → 남은 키 조상 → `others` 순으로 포커스를 준다. 화면별 순서는 `first`·`others` 인자로만 넘긴다.
