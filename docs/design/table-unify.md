# 콘솔 표를 공통 표 틀로 맞춘다 (table-unify)

콘솔의 표 19개가 모두 `table.js`의 한 틀로 그려진다. 머리를 누르면 오름차순, 내림차순, 기본 순서 차례로 정렬되고, 경계를 끌거나 `←`/`→`를 누르면 그 경계 양옆의 두 열만 폭을 주고받아 경계가 손이 움직인 방향으로 간다.

## 0. 결과

**원래 요청 (코리스)**
- 프론트엔드 표 컴포넌트를 공통화한다.
- 프로젝트 우측 패널의 Goal 목록은 열 폭 조절도 정렬도 안 된다. 표를 전수조사한다.
- 많은 열에서 리사이즈 바가 마우스나 키보드 방향과 반대로 줄어들거나 늘어난다.

**사람이 정한 것**
- 범위: 빼는 표 없이 콘솔의 표를 모두 같은 틀로 맞춘다. 따로 바꾸고 싶은 것은 모두 맞춘 뒤 다른 Goal에서 한다.
- 경계 동작: 끄는 경계 양옆의 두 열만 폭을 주고받고, 표 전체 폭은 그대로다.
- 정렬은 모든 표에 둔다. 행 순서에 뜻이 있는 표(Task 개요, Markdown, Jev 사용량, 코드 예산 등)도 포함한다.
- 머리 버튼은 오름 → 내림 → 기본 순서로 돈다. 보드도 같은 규칙을 따른다.
- 정렬 상태는 페이지 메모리에만 둔다.
- 열 폭
  - 열이 고정된 표: 지금처럼 localStorage에 둔다.
  - 열 구성이 바뀌는 표(사용량, 비교 쌍 결과, Markdown): 페이지 메모리에만 둔다.
- Goal은 하나로 한다.

**결과 (관찰할 상태)**
- 대상 표는 §2의 19개다. 보드는 상태별과 Goal별을 따로 세고, 비교 보고서는 arm 요약과 쌍 결과를 따로 센다.
- 19개 표는 모두 `data-table` 이름이 있는 같은 틀(colgroup, 머리 버튼, 경계 손잡이)로 그려진다.
- **열 폭**
  - 이웃한 두 열 사이의 경계마다 손잡이가 있다.
  - 손잡이를 오른쪽으로 끌거나 `→`를 누르면 왼쪽 열이 넓어지고, 오른쪽 열이 같은 양만큼 좁아진다. `←`는 반대로 움직인다.
  - 다른 열과 표 전체 폭은 바뀌지 않는다.
  - 두 열 중 하나가 최소 폭에 닿거나, 저장하는 열이 저장 상한에 닿으면 경계가 멈춘다.
- **정렬**
  - 머리 버튼을 누를 때마다 그 열의 첫 방향 → 반대 방향 → 그 표의 기본 순서로 돈다. `aria-sort`도 함께 바뀐다. 기본 순서가 열 정렬인 표에서 그 열 머리를 눌러도 같은 세 상태를 돈다.
  - 정렬은 데이터 갱신(표를 다시 그리는 갱신과 칸만 바꾸는 갱신 모두), 보기 전환에도 남는다.
  - 새로고침하거나 프로젝트 선택을 바꾸면 기본 순서로 돌아간다.
  - 손잡이를 끌거나 키보드로 폭을 바꾸는 동작은 정렬을 일으키지 않는다.
- **표별 동작**
  - 허락 규칙: 정렬한 뒤 `삭제`를 눌러도 화면에서 누른 그 규칙이 지워진다.
  - 계정 표: 정렬하는 동안에는 순서 변경(끌기, Alt+위/아래)을 받지 않는다. 그래서 정렬한 순서가 계정 우선순위로 저장되지 않는다.

**확인 방법**
- **리뷰 전 필수** (담당: 각 Task 구현자, 환경: attempt worktree의 엔진 candidate gate)
  - 근거: gate 안의 `cmd/theora` 묶음이 돌리는 `TestConsoleTables`의 Node 표 테스트와, Task별 완료 조건 테스트(§9).
  - 단언할 내용:
    - 대상 표마다 경계를 →나 오른쪽으로 끌면 왼쪽 열은 +, 오른쪽 열은 −가 되고 나머지 열과 합계는 그대로다. ←는 반대다.
    - 최소 폭에 닿으면 경계가 멈춘다.
    - 머리를 세 번 누르면 행 순서와 `aria-sort`가 첫 방향 → 반대 → 기본으로 바뀐다. 보드 ID와 작업 이력 완료 머리도 같다.
    - 다시 그리거나 칸만 갱신해도 정렬이 남는다.
    - 손잡이 조작은 정렬을 일으키지 않는다.
    - 정렬된 허락 규칙을 삭제하면 원래 번호의 규칙이 지워진다.
    - 계정 표가 정렬된 동안 순서 저장 요청이 없다.
- **착륙 뒤 운영 관찰** (담당: 운영자, 환경: 실제 브라우저의 새 판본, 절차: REVIEW-PROTOCOL §8)
  - 대상 화면마다 마우스로 경계를 끌어 보고, 키보드만으로 정렬과 폭 조절을 한 번씩 해 본다.
  - 화면 캡처와 확인하지 못한 항목을 `.theora/evidence/table-unify/`에 남긴다.
- 화면을 바꾸는 Goal이므로 모양은 [UI 디자인 표준](../ui-design-standard.md) §4(표)·§5.1(머리 정렬, 숫자 열)을, 동작은 [UI/UX 원칙](../uiux-principles.md) 11(맥락을 지킵니다)을 따른다.

## 1. 부족한 것

모두 직접 읽은 관찰이다. 고칠 방향은 §2 이후의 제안이다.

1-1. **경계를 움직이면 폭이 반대로 바뀐다.**
- 계정 표를 뺀 표에서는 손잡이의 짝이 바로 옆 열이 아니라 남는 폭 열(`제목`)이다(table.js:23, table.js:17-19).
- 끄는 동안 짝 열이 늘어난 만큼을 내준다(table.js:127). 키보드도 같은 짝을 쓴다(table.js:184).
- 그래서 `제목`보다 오른쪽에 있는 열(보드 Goal·진행, Goal별 상태, 작업 이력 시도·Commit·완료)은 경계가 손의 반대 방향으로 움직인다.
- DESIGN도 "제목이 남는 폭을 받는다"는 규칙만 적는다(18-console.md:84-85).

1-2. **손잡이가 저장하는 열에만 있다.**
- `handlesOf`는 계정 표가 아니면 저장 열 목록을 손잡이로 쓴다(table.js:22, table.js:61).
- 그래서 제목·동작 경계에는 손잡이가 없다(18-console.md:85).

1-3. **정렬이 두 가지 상태만 오가고, 기본 상태와 사용자가 고른 상태를 구별하지 않는다.**
- 보드는 오름·내림만 오간다(console.js:2590). 작업 이력도 같다(console.js:2591).
- 보드 기본 순서는 `sort:'id',dir:'asc'`로, 작업 이력 기본 순서는 `doneSort='completed'`, `doneDir='desc'`로 저장된다(console.js:859-860). 그래서 기본 상태와 사용자가 ID 오름차순을 고른 상태가 같은 값이다.
- 기본 순서로 돌아가는 세 번째 상태가 없다(table.js:75, 18-console.md:81, 18-console.md:161).

1-4. **등록표가 고정 열 화면만 받는다.**
- 열 정의와 화면별 열 목록이 고정이다(table.js:2-13, table.js:16-21).
- 저장 키는 board·done·accounts 셋뿐이다(table.js:27).
- 그래서 열 구성이 바뀌는 표를 정의할 수 없고, 폭을 페이지 메모리에 둘 수도 없다.

1-5. **보드·작업 이력 밖에는 정렬이 없다.**
- 정렬 상태와 비교 함수는 보드 데이터 전용이다(console.js:864-874).
- 머리 클릭 처리도 보드와 작업 이력만 안다(console.js:2587-2592).
- 다른 표의 행을 정렬하거나, 그 상태를 기억하는 곳이 없다.

1-6. **열 폭을 다시 맞추는 때가 제한돼 있다.**
- 다시 맞춤은 `#content-wrap`의 크기 변화(table.js:114-115)와 명시적 `layout()` 호출(console.js:652, console.js:1005, console.js:1267)에서만 일어난다.
- 상세 패널, Markdown 본문, 설정 탭처럼 다른 경로로 새로 그린 표는 맞춰지지 않는다.

1-7. **프로젝트 표가 직접 만든 `<table>`이다.**
- views.js:617에 있고, 열 폭은 CSS 비율로 고정돼 있다(console.css:521-523, console.css:629-634).

1-8. **프로젝트 우측 패널의 Goal 목록이 직접 만든 `<table>`이다.**
- views.js:621-624에 있고, 열 폭은 CSS로 고정돼 있다(console.css:530-532).
- 정렬도 열 폭 조절도 없다.

1-9. **사용량 표가 직접 만든 `<table>`이다.**
- 보기(Goal·역할·모델)에 따라 첫 열 이름, `실패` 열, `Jev` 열이 바뀐다(views.js:646-652).
- 열 폭은 CSS로 고정돼 있다(console.css:549-550).

1-10. **Jev 사용량이 직접 만든 `<table>`이다.**
- 오늘·이번 달·전체 세 행이 고정이다(views.js:657-658).

1-11. **Task 상세의 run 이력이 직접 만든 `<table>`이다.**
- views.js:683에 있고, 최소 폭이 CSS로 고정돼 있다(console.css:993).

1-12. **Task 개요 표에 머리 행이 없다.**
- 항목이 `th scope=row`이고 머리 행이 없다(views.js:681-683, console.css:845-848).
- 그래서 정렬 버튼과 열 경계를 둘 곳이 없다.

1-13. **비교 목록과 비교 보고서가 직접 만든 `<table>`이다.**
- 비교 목록(views.js:803)과 보고서의 arm 요약·쌍 결과(views.js:809-816)다.
- 쌍 결과는 arm 이름이 열이 된다(views.js:816).

1-14. **Markdown 표가 직접 만든 `<table>`이다.**
- 열 수가 글마다 다르다(views.js:104-107).
- 로그 본문에서는 스크롤 없이 칸을 줄바꿈한다(console.css:389, 18-console.md:118).

1-15. **설계 초안의 Task 표가 직접 만든 `<table>`이다.**
- design.js:102에 있다.

1-16. **계정 표는 정렬이 없고, 정렬을 넣으면 우선순위가 잘못 저장될 수 있다.**
- 계정 표는 정렬 대상이 없다(table.js:20).
- 순서를 바꾸면 그때의 DOM 행 순서를 우선순위로 저장한다(console.js:1570, console.js:2639-2643, views.js:759).
- 그래서 정렬된 화면에서 순서를 바꾸면 정렬된 순서가 저장된다.

1-17. **코드 예산·MCP·허락 규칙 표가 직접 만든 `<table>`이다.**
- 코드 예산(views.js:787), MCP(views.js:841), 허락 규칙(views.js:866)이다.
- 허락 규칙 삭제는 행의 `data-index`(views.js:856)로 `state.settings.assistant.rules`에서 대상을 찾는다(console.js:2413).

1-18. **테마 샘플이 직접 만든 `<table>`이다.**
- theme.js:178에 있다.

1-19. **문서가 보드·작업 이력만 말한다.**
- UI/UX 원칙의 정렬 기억 규칙은 보드와 작업 이력만 말한다(uiux-principles.md:162).
- 표 계약 설명도 지금 범위만 적는다(TESTS.md:270).

1-20. **테스트가 지금의 반대 방향을 맞는 동작으로 확인한다.**
- 보드 키보드 조절에서 제목 열이 폭을 내주는 것을 단언한다(console_table_test.mjs:33-35).
- 손잡이 목록도 저장 열 기준이다(console_table_test.mjs:9).

1-21. **계정 표는 표를 다시 그리지 않고 칸만 바꾸는 갱신이 있다.**
- `accountQuotas()`는 기존 행의 `.quota-use`와 `.account-detail` 내용만 바꾼다(console.js:1325-1333).
- 이 함수는 `/api/quotas` 읽기 뒤(console.js:2671), credits 통지(console.js:2156), 설정 그리기(console.js:1258)에서 불린다.
- 새 표가 들어오지도 영역 크기가 바뀌지도 않으므로, 사용량으로 정렬한 뒤 사용률 대소가 뒤집혀도 행이 낡은 순서로 남는다.
- console·design·theme 코드에서 `querySelector(…).innerHTML=`/`textContent=` 검색으로 찾은 갱신 중 표 칸을 그 자리에서 바꾸는 것은 이것뿐이다. console.js:885는 보드 머리를 바꾸며, 보드 행은 console.js가 데이터로 정렬한다.

**다시 쓰는 기존 동작**
- pointer·키보드 조절, 취소, 확정 흐름(table.js:117-189)
- 계정 표의 짝 규칙과 범위 계산(table.js:20, table.js:54-59)
- 저장값 검증(table.js:28-39)
- 좁은 영역에서 비례 축소(table.js:42-53)
- 머리 버튼·`aria-sort` 마크업(table.js:64-69)

## 2. 표 정의

`table.js`는 표마다 정의 하나를 갖는다. 정의에 들어가는 것은 다음과 같다.

- `name`
- 열 목록: key, 머리 글자, 최소 폭, 기본 폭, 첫 정렬 방향
- 남는 폭 열(`room`)
- 폭 기억 방식: `local` 또는 `page`
- 기본 순서

정의는 두 군데에서 온다.
- 열이 고정된 표: `table.js` 등록표에 정의를 둔다. 표를 옮기는 Task가 자기 표의 정의를 더한다.
- 열 구성이 바뀌는 표: `views.js`가 그리는 자리에서 정의를 만들어 넘긴다.

`tableFrame`은 정의를 받아 다음을 그린다.
- `.table-scroll` 영역
- `<table data-table="<name>">`
- colgroup
- 머리 버튼
- 경계 손잡이

`views.js`는 이 틀 함수를 다시 내보낸다. `design.js`와 `theme.js`는 새 import 없이 `V.`로 이 함수를 쓴다.

| name | 화면 | 열 | 남는 폭 열 | 폭 기억 | 기본 순서 |
| --- | --- | --- | --- | --- | --- |
| board | 보드 상태별 | ID/제목/Goal/진행/동작 | 제목 | local `theora.table.board` | ID 오름차순 |
| goals | 보드 Goal별 | ID/제목/상태/동작 | 제목 | local `theora.table.board` (공유) | ID 오름차순 |
| done | 작업 이력 | Goal/ID/제목/시도/Commit/완료 | 제목 | local `theora.table.done` | 완료 내림차순 (서버 정렬) |
| accounts | 설정 Provider 계정 | 계정/사용량/상세/동작 | 사용량 | local `theora.table.accounts` | 계정 순위 |
| projects | 프로젝트 | 프로젝트/경로/진행/실행/대기/상세 | 경로 | local | 응답 순서 |
| project-goals | 프로젝트 패널 목표 탭 | Goal/상태/진행 | Goal | local | 응답 순서 |
| usage | 사용량 | 첫 열(Goal·역할·모델)/uncached 입력/전체 입력/출력/run 수 또는 응답 수/[실패]/[Jev] | 첫 열 | page | 응답 순서 |
| jev-usage | 사용량의 Jev | 기간/요청/입력/출력/비용 | 기간 | local | 오늘→이번 달→전체 |
| runs | Task 개요 run 이력 | id/시도/검토 회차/단계/상태/실패/시작/종료/uncached 입력/출력 | 실패 | local | 응답 순서 |
| overview | Task 개요 | 항목/내용 | 내용 | local | 왜→무엇을→어떻게→누가→언제→어디서 |
| compare-list | 비교 목록 | 비교/arm/쌍/진행/결과 | arm | local | 응답 순서 |
| compare-summary | 비교 보고서 arm 요약 | arm/시도/passed/r1 PASS/라운드 평균/impl uncached/impl output/wall 평균/findings | arm | local | 응답 순서 |
| compare-pairs | 비교 보고서 쌍 결과 | 쌍/Task/arm별 열 | Task | page | 응답 순서 |
| budget | 설정 코드 예산 | 항목/상한/측정/사용률 | 항목 | local | 응답 순서 |
| mcp | 설정 MCP | 이름/종류 · 자격/상태/허용 도구 수/동작 | 이름 | local | 응답 순서 |
| rules | 설정 허락 규칙 | 이럴 때/실행 방식/어떻게/삭제 | 이럴 때 | local | 저장 순서 |
| markdown | Markdown 본문 | 글에 쓴 열 | 마지막 열 | page | 글에 쓴 순서 |
| design-tasks | 설계 초안 Task 탭 | id/제목/deps/touches | 제목 | local | 초안 순서 |
| theme-sample | 설정 테마 샘플 | 작업/상태 | 작업 | local | 샘플 순서 |

**폭 기억**
- `local` 표는 `theora.table.<name>` 키에 저장한다. 다만 board와 goals는 지금처럼 board 키를 함께 쓴다.
- `page` 표는 `table.js` 모듈의 메모리에 둔다. 키는 `<name>|<열 key를 순서대로 이은 값>`이다.
  - Markdown의 열 key는 순번이고, 키의 뒷부분은 머리 글자를 이은 값이다.
  - 같은 이름에 같은 열 구성인 표는 폭과 정렬 상태를 함께 쓴다.

**새 열의 폭**
- 새로 등록하는 열의 최소 폭은 지금 있는 최소 폭 단계에서 고른다.
  - 숫자·ID·짧은 상태 열: 64 (table.js:3-4의 id·attempt)
  - 그 밖의 열: 96 (table.js:5의 commit)
  - 남는 폭 열: 160 (table.js:6의 account)
  - Markdown 열: 모두 64
- 기본 폭은 최소 폭과 같다. 남는 폭은 남는 폭 열이 받는다(fitWidths).
- 이미 있는 board·goals·done·accounts 열의 폭 값은 바꾸지 않는다.

## 3. 열 경계

- 손잡이는 이웃한 두 열 사이의 경계마다 하나씩, 모두 n−1개다. 손잡이는 왼쪽 열의 머리에 두고, 짝은 언제나 바로 오른쪽 열이다. `pairOf`가 남는 폭 열로 대신 정해지는 일은 없앤다.
- 끄는 동안 왼쪽 열이 받은 만큼 오른쪽 열이 내준다(table.js:127의 `sized`). 그래서 경계가 포인터를 따라가고, 표 합계는 영역 폭 그대로다.
- 범위는 지금의 `resizeRange`와 같다. 두 열 모두 최소 폭 이상이어야 하고, 저장하는 열은 1600 이하여야 한다. Home/End는 그 두 끝으로 간다.
- 저장
  - 남는 폭 열은 저장하지 않는다.
  - 손잡이를 움직이면 그 손잡이의 두 열 중 저장하는 열만 저장한다(table.js:25의 `savedOf`).
  - storage 예외, 잘못된 값, 모르는 열은 기본값으로 둔다(table.js:28-39).
- 지금 있는 키 조작(10px, Shift 50px, Enter 확정, Esc 취소, 포커스를 잃으면 확정)과 pointer capture는 그대로 쓴다.
- 손잡이를 다 끈 뒤 그 표에서 생기는 click은 지금처럼 버린다(table.js:170-174). 손잡이는 머리 버튼과 다른 대상이라, 폭 조절로 정렬이 일어나지 않는다.

## 4. 정렬

**정렬 상태**
- 표마다 정렬 상태는 둘 중 하나다.
  - 기본 상태: `{sort:'', dir:''}`. 그 표의 기본 순서로 보인다.
  - 사용자가 고른 상태: `{sort:<열 key>, dir:'asc'|'desc'}`.
- 기본 순서가 열 정렬인 표(board·goals는 ID 오름차순, done은 완료 내림차순)도 기본 상태는 `sort:''`로 둔다. 그래서 기본 상태와 사용자가 그 열의 첫 방향을 고른 상태가 다른 값이다.

**머리 버튼이 도는 순서**
- 모든 표가 `table.js`의 순수 함수 `nextOrder(order, key, def)`를 쓴다.
  - 기본 상태이거나 다른 열로 정렬 중일 때 누르면 그 열의 첫 방향을 고른 상태가 된다. 첫 방향은 기본이 오름차순이고, 작업 이력의 시도·완료는 내림차순이다(18-console.md:161).
  - 첫 방향 상태에서 누르면 반대 방향이 된다.
  - 반대 방향 상태에서 누르면 기본 상태가 된다.
- 이 규칙에는 예외가 없다. 보드 ID 머리는 기본 → ID 오름(고른 상태) → ID 내림 → 기본으로 돈다. 작업 이력 완료 머리는 기본 → 완료 내림(고른 상태) → 완료 오름 → 기본으로 돈다. 첫 누름에서는 행 순서와 `aria-sort`가 기본 상태와 같아 보이지만 상태는 다르다.

**머리 표시**
- 기본 순서가 열 정렬인 표는, 기본 상태에서 그 열 머리에 기본 방향의 `aria-sort`를 보인다(board·goals의 ID는 `ascending`, done의 완료는 `descending`).
- 기본 순서가 응답 순서인 표는, 기본 상태에서 모든 머리가 `aria-sort="none"`이다.
- 고른 상태에서는 고른 열 머리에만 그 방향의 `aria-sort`가 있다.
- 머리 버튼, chevron, `aria-sort` 마크업은 지금의 `columnHead`(table.js:64-69)를 쓴다.
- 열 필터는 board·goals·done에만 그대로 둔다.

**누가 정렬하는가**
- board·goals·done은 지금처럼 `console.js`가 데이터를 정렬한다. board·goals는 브라우저에서(console.js:870-874), done은 서버 `sort`·`dir`로 정렬한다.
  - 머리 클릭은 `nextOrder`로 다음 상태를 정한다.
  - board·goals의 기본 상태는 ID 오름차순으로 비교한다.
  - done의 기본 상태는 서버 기본값과 같은 `sort=completed&dir=desc`로 요청한다.
- 나머지 16개 표는 `table.js`가 그려진 DOM 행을 정렬한다.
  - 값: 칸의 `data-sort-value`가 있으면 그것, 없으면 `textContent`를 쓴다.
  - 비교: 두 값이 모두 유한한 숫자면 숫자로, 아니면 `localeCompare(…, 'ko', {numeric:true})`로 비교한다.
  - 값이 같으면 그려진 순서를 지킨다.
  - 서식을 붙인 숫자(천 단위 구분, `k`·`m`·`%`), 시각, 진행 막대 칸에는 `views.js`가 `data-sort-value`를 붙인다.
- 고정 행
  - 칸 하나가 `colspan`으로 표 전체를 덮는 행(묶음 행, 빈 목록 안내, 오류 행)은 제자리에 둔다.
  - 고정 행 사이의 구간 안에서만 정렬한다. `tbody`가 여럿이면 tbody마다 따로 정렬한다.
- 기본 상태로 돌아가면, 그려진 순서(데이터 순서)로 행을 되돌린다. 그려진 순서는 표가 처음 들어올 때 각 행에 적어 둔 순번으로 안다.

**정렬 상태를 두는 곳**
- 페이지 메모리에만 둔다. board·goals·done은 `console.js` 상태에 두고, 나머지는 `table.js` 모듈 메모리에 둔다.
- 프로젝트 선택을 바꾸면 `resetTables`(console.js:857)가 둘 다 기본 상태로 되돌린다. 새로고침하면 모듈 메모리가 사라진다.
- URL과 localStorage에는 쓰지 않는다.

## 5. 그리기와 다시 맞춤

**새 표가 들어올 때**
- `bindSizing`은 root에 `MutationObserver`(subtree childList)를 둔다.
- 콜백은 바뀐 기록을 읽지 않고, 문서의 `[data-table]` 표 중 아직 본 적 없는 표만 찾는다. 본 표는 `table.js`의 WeakSet에 둔다.
  - 새 표: 그려진 순번을 행에 적고, 폭을 맞추고(`fitWidths`), DOM 정렬 표에는 기억한 순서를 적용한 뒤, `.table-scroll` 영역을 `ResizeObserver`에 건다.
  - 이미 본 표: 아무것도 하지 않는다. 그래서 DOM 정렬이 행을 옮겨 생기는 childList 기록은 다시 정렬을 일으키지 않는다.
- 그 표의 `.table-scroll` 영역 크기가 바뀌면 폭만 다시 맞춘다.

**칸만 바꾸는 갱신**
- 표를 다시 그리지 않고 기존 행의 칸만 바꾸는 쪽은, 바꾼 뒤 `table.js`의 `applyOrder(table)`를 직접 부른다.
- `applyOrder`는 그 표의 기억한 정렬을 지금의 `data-sort-value`·글자로 다시 적용한다. 기본 상태면 그려진 순번으로 둔다.
- 지금 이 경로는 계정 표의 `accountQuotas()` 하나다(§1-21, §6-3). 다른 표는 데이터가 바뀌면 표를 새로 그리므로 위의 새 표 경로를 탄다.
- 칸 내용 변화(characterData, 속성)는 지켜보지 않는다. 데이터 갱신과 정렬 자체의 행 이동을 구별하는 경계는 "새 표인가"와 "갱신한 쪽이 `applyOrder`를 불렀는가" 둘뿐이다.

**공통**
- 폭을 조절하는 동안에는 지금처럼 다시 맞추지 않는다. 조절이 끝난 뒤 맞춘다(table.js:106).
- 다시 맞춤과 `applyOrder`는 데이터 요청을 만들지 않는다.
- 설정 화면의 조절 중 다시 읽기 보류(console.js:1210, console.js:1220, console.js:1235)와 작업 이력의 `onEnd` 다시 그리기(console.js:2549-2555)는 그대로 둔다.

## 6. 표별 규칙

**6-1. 프로젝트·사용량 표**
- 프로젝트 표, 패널 Goal 목록, 사용량, Jev는 기존 칸 내용과 클래스를 지키고 틀로만 옮긴다.
- CSS에서 열 폭을 고정하던 규칙(console.css:521-523, console.css:530-532, console.css:549-550, console.css:632-634)은 colgroup이 맡으므로 지운다.
- 사용량은 보기에 따라 열이 바뀌므로, 열 구성마다 폭을 따로 기억한다.

**6-2. Task 개요·run 이력·비교 표**
- Task 개요 표에 머리 행 `항목 / 내용`을 둔다. 항목 칸의 `th scope=row`는 유지한다.
- run 이력과 비교 표의 행 클릭(`tr[data-compare]`, `data-task` 버튼)은 정렬한 뒤에도 같은 대상을 연다.
- 쌍 결과의 arm 열은 page 기억을 쓴다.

**6-3. 설정 표**
- 계정 표
  - 머리 네 개를 모두 정렬할 수 있다. 정렬은 provider `tbody` 안에서만 하고, provider 묶음 행은 고정 행이다.
  - 정렬 값은 다음과 같다.
    - 계정: 순위 이름
    - 사용량: 그 계정 창들 중 가장 높은 사용률. 사용량 칸을 채우는 쪽이 `data-sort-value`를 붙인다.
    - 상세: 글자
    - 동작: 글자
  - `accountQuotas()`는 행마다 `.quota-use`·`.account-detail`과 사용량 `data-sort-value`를 바꾼 뒤, 계정 표에 `applyOrder`를 한 번 부른다. 그래서 quotas 읽기나 credits 통지로 사용률 대소가 뒤집혀도 정렬 순서가 맞게 바뀐다. 이 재정렬은 `/provider/order` 요청을 만들지 않는다.
  - 정렬하는 동안에는 끌기와 Alt+위/아래 순서 변경을 받지 않는다. 행 안내는 `기본 순서에서만 순서를 바꿀 수 있습니다`로 바꾼다.
  - 그래서 `/provider/order`에는 계정 순위 순서만 간다.
- 허락 규칙
  - DOM 정렬은 행의 `data-index`를 바꾸지 않는다. 그래서 삭제는 지금처럼 저장 배열의 원래 번호로 대상을 찾는다(console.js:2413).
  - 정렬한 뒤 다시 그려도 새 번호가 행에 붙는다.
- MCP 삭제는 `data-name`으로 대상을 찾으므로 바뀌지 않는다.
- 코드 예산은 보기 전용 그대로다.

**6-4. Markdown·초안·샘플**
- Markdown 표
  - `md()`가 틀로 그린다. 열 key는 순번이다.
  - 로그 본문에서는 칸 줄바꿈을 유지한다. 열 최소 폭의 합보다 영역이 좁을 때에만 표 안에서 가로로 스크롤한다.
- 설계 초안 Task 탭과 테마 샘플도 같은 틀로 그린다. 테마 샘플의 묶음 행은 고정 행이다.

**실패 경로**
- 저장소를 읽거나 쓰다가 실패하면 기본 폭으로 둔다. 요청이나 오류 토스트는 만들지 않는다.
- 정렬 값이 숫자와 글자로 섞여 있으면 글자로 비교한다.
- 행이 없는 표는 지금처럼 빈 안내만 보인다.
- `applyOrder`에 표가 아닌 값이나 문서에 없는 표가 오면 아무것도 하지 않는다.

## 7. 문서

각 Task가 자기 동작의 절을 그 자리에서 고쳐 쓴다.
- 7-1. `table-frame`
  - DESIGN §18.4에 "표" 규칙 단락을 둔다: 틀, 경계 짝, 기본 상태와 고른 상태의 세 상태 정렬, 새 표 맞춤과 `applyOrder`, 페이지 메모리, 폭 기억.
  - §18.5의 정렬·기억·폭 항목(18-console.md:81, 18-console.md:83-85)을 보드 고유 내용만 남기고 고친다.
  - §18.8 작업 이력의 정렬 문장(18-console.md:161)을 세 상태 정렬로 고친다.
  - uiux-principles.md:162를 "모든 콘솔 표의 정렬은 페이지 메모리"로 고친다.
  - TESTS.md:270의 ConsoleTables 설명과 절 번호에 §18.4를 더한다.
- 7-2. `list-tables`: §18.8 "프로젝트와 사용량"
- 7-3. `detail-tables`: §18.6 개요 단락, §18.8 "비교"
- 7-4. `settings-tables`: §18.9 계정(18-console.md:201, 18-console.md:203)과 사용량 갱신 뒤 재정렬, 예산·허락 규칙·MCP 항목
- 7-5. `text-tables`: §18.6 Markdown 본문(18-console.md:118)과 Markdown 단락, §18.9 테마 샘플·초안 칸

## 8. 하지 않는 것

8-1. board·goals·done 밖의 표에 열 필터를 넣지 않는다.

8-2. 열 숨기기, 열 순서 바꾸기, 표별 리셋 버튼을 넣지 않는다.

8-3. 정렬 상태를 URL이나 localStorage에 저장하지 않는다.

8-4. 서버 정렬 API를 새로 만들지 않는다. done만 지금처럼 서버에서 정렬한다.

8-5. 표가 아닌 목록은 다루지 않는다: 사용현황 패널, Goal 체크리스트, 비교 후보 목록, 받은편지함, 대화 목록, 그래프.

8-6. 행 높이, 색, 글꼴처럼 모양을 다시 정하지 않는다. 표의 모양은 UI 표준을 그대로 따른다.

8-7. 표 머리 글자는 Task 개요의 `항목 / 내용` 말고는 바꾸지 않는다.

8-8. 다 맞춘 뒤 따로 바꾸고 싶은 동작(보드를 두 상태로 되돌리기, 기본 정렬 열의 첫 누름을 반대 방향으로 하기 등)은 이 Goal 뒤의 다른 Goal에서 한다.

8-9. 칸 내용·속성 변화를 지켜보아 자동으로 다시 정렬하는 일반 장치는 두지 않는다. 칸만 바꾸는 갱신은 그 쪽이 `applyOrder`를 부른다.

## 9. Task

1. **`table-frame` — 표 틀과 경계·정렬 규칙을 하나로 한다** (약 300줄) — §2, §3, §4, §5, §7-1. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-19, 1-20.
   - 완료 조건 테스트:
     - `TestConsoleTables`(`console_table_test.mjs`)
       - board의 네 경계(ID|제목, 제목|Goal, Goal|진행, 진행|동작)와 accounts의 세 경계 각각에서 →(+10)와 pointer 이동(+10)을 하면, 왼쪽 열은 +10, 오른쪽 열은 −10이 되고 다른 열과 합계는 그대로다.
       - ←는 반대로 움직인다.
       - 짝 열이 최소 폭에 닿으면 다음 →에도 두 열이 그대로다.
       - 남는 폭 열은 저장 키에 없다.
       - `nextOrder`
         - 응답 순서 정의: 기본 → 첫 방향 → 반대 → 기본.
         - board의 ID: 기본 `{sort:''}` → `{sort:'id',dir:'asc'}` → `{sort:'id',dir:'desc'}` → 기본. 첫 결과는 기본과 다른 값이다.
         - done의 완료: 기본 → `{sort:'completed',dir:'desc'}` → `{sort:'completed',dir:'asc'}` → 기본. done의 시도도 내림차순에서 시작한다.
         - 다른 열로 정렬 중일 때 누르면 그 열의 첫 방향이다.
       - DOM 정렬 표(restart_dom.mjs의 Element로 만든 표)
         - `data-sort-value` 숫자 순과 글자 순으로 정렬한다.
         - 같은 값은 그려진 순서를 지킨다.
         - colspan 고정 행은 제자리에 있다.
         - 세 번째 누름에서 그려진 순서로 돌아온다.
         - 같은 이름의 표를 새로 그려 넣고 MutationObserver 콜백을 부르면 기억한 순서가 다시 적용된다.
         - 이미 본 표의 칸 `data-sort-value`만 바꾸고 MutationObserver 콜백을 부르면 행 순서가 그대로다. 그 뒤 `applyOrder(table)`를 부르면 새 값 순서가 된다.
         - `resetOrders` 뒤에는 기본 순서다.
       - `page` 표의 폭은 localStorage에 쓰이지 않고, 같은 열 구성으로 다시 그리면 남는다.
       - 손잡이 pointerup 뒤의 click은 정렬을 바꾸지 않는다.
     - `console_project_route_test.mjs` (실제 콘솔 controller)
       - 보드 제목 머리를 세 번 누르면 `aria-sort`가 ascending → descending이 되고, 세 번째에는 제목 머리가 none, ID 머리가 ascending이며 행이 ID 순이다.
       - 보드 ID 머리를 세 번 누르면 ID 머리 `aria-sort`와 행 순서가 ascending(ID 순) → descending(ID 역순) → ascending(ID 순)이고, 네 번째 누름은 다시 ascending, 다섯 번째는 descending이다.
       - 작업 이력 시도 머리를 세 번 누르면 세 번째 요청이 `sort=completed&dir=desc`다.
       - 작업 이력 완료 머리를 세 번 누르면 요청이 `sort=completed&dir=desc` → `sort=completed&dir=asc` → `sort=completed&dir=desc`이고, 네 번째 누름은 `dir=desc`, 다섯 번째는 `dir=asc`다.
   - 변경 허용 경로: cmd/theora/console/table.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console_table_test.mjs, cmd/theora/console_project_route_test.mjs, cmd/theora/console_account_table_test.mjs, cmd/theora/console_board_columns_test.mjs, cmd/theora/browser_contract_test.go, docs/core/design/18-console.md, docs/core/uiux-principles.md, docs/core/TESTS.md.
   - `console_board_columns_test.mjs`의 변경은 명시적 범위 예외로 두 가지에 한정한다. ID 내림차순 검사 전에 ID 머리 클릭을 한 번 더 보내고, 프로젝트 변경 뒤 기본 정렬 기대값을 `sort:''`로 맞춘다. 기본 상태와 선택한 ID 오름차순을 구별하는 §4 계약 때문에 옛 테스트의 준비·기대값이 바뀌며, 기존 행 순서·포커스·필터·timeout 단언과 production의 세 상태 정렬은 그대로 둔다.
   - touches: cmd/theora/console/table.js, cmd/theora/console/console.js, docs/core/design/18-console.md, docs/core/uiux-principles.md, docs/core/TESTS.md.
   - deps: 없음.

   brief
   - 왜: 경계 짝이 남는 폭 열이라 폭이 손의 반대로 움직이고, 정렬이 두 상태뿐이라 기본 순서로 돌아갈 수 없으며, 정렬과 폭 기억이 고정 열 화면에만 있어서 다른 표를 옮길 틀이 없다.
   - 무엇을: 모든 표가 쓸 정의, 바로 옆 열과 짝을 짓는 n−1개 손잡이, 기본 상태와 고른 상태를 구별하는 세 상태 정렬, DOM 정렬과 `applyOrder`, 페이지 메모리, 새 표 자동 맞춤을 table.js에 두고, board·goals·done·accounts를 그 규칙으로 맞춘다.
   - 어떻게: 지금 있는 `resizeRange`·`sized`·`savedOf`·`fitWidths`·`columnHead`와 pointer·키 흐름을 재사용한다. `pairOf`의 남는 폭 열 대체만 없앤다. `readWidths`의 storage 인자로 페이지 메모리 storage를 넘긴다. `resetTables`의 기본값을 `sort:''`로 바꾸고 `compareTasks`와 done 요청이 기본 상태를 ID 오름차순·완료 내림차순으로 다룬다.

2. **`list-tables` — 프로젝트·사용량 표를 공통 틀로 옮긴다** (약 250줄) — §2, §4, §6-1, §7-2. 부족한 것: 1-7, 1-8, 1-9, 1-10.
   - 완료 조건 테스트: `TestConsoleTables`가 새 `console_table_views_test.mjs`도 실행한다. 이 파일은 실제 views.js와 같은 table.js 모듈을 restart_dom.mjs DOM에서 쓴다.
     - `V.projects`, `V.projectPanel`, `V.usage`(goal·stage·model 보기), `V.judgeUsage`가 §2의 이름과 열로 `data-table` 표를 그린다. 손잡이는 열 수 −1개다.
     - 각 표의 한 경계에서 →를 누르면 왼쪽 +10, 오른쪽 −10이 되고 합계는 그대로다.
     - 패널 Goal 목록을 상태 머리로 정렬한 뒤 Goal을 하나 더해 다시 그려도 상태 순서와 `aria-sort`가 남는다. 세 번째 누름에서 응답 순서로 돌아온다.
     - 사용량 진행·숫자 열은 `data-sort-value`로 숫자 순 정렬된다(예: 1,200 > 900).
     - 사용량 보기를 바꾸면 열 구성별 폭이 따로 남고 localStorage에는 쓰이지 않는다.
     - Jev는 세 번째 누름에서 오늘→이번 달→전체로 돌아온다.
   - 변경 허용 경로: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console_table_views_test.mjs, cmd/theora/browser_contract_test.go, docs/core/design/18-console.md.
   - touches: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.css, docs/core/design/18-console.md.
   - deps: table-frame.

   brief
   - 왜: 프로젝트 우측 패널 Goal 목록을 포함한 목록형 표가 직접 만든 `<table>`이라 정렬도 폭 조절도 없다.
   - 무엇을: 네 표를 §2 정의로 그려 정렬과 경계 조절을 같게 한다.
   - 어떻게: 열이 고정된 projects·project-goals·jev-usage 정의는 table.js 등록표에 더하고, usage는 그리는 자리에서 page 정의를 만든다. views.js의 칸 내용은 그대로 두고 `tableFrame`으로 감싼다. 숫자 칸에 `data-sort-value`를 붙이고, CSS 고정 폭을 지운다.

3. **`detail-tables` — Task 개요·run 이력·비교 표를 공통 틀로 옮긴다** (약 250줄) — §2, §4, §6-2, §7-3. 부족한 것: 1-11, 1-12, 1-13.
   - 완료 조건 테스트: `console_table_views_test.mjs`
     - `V.taskOverviewData`가 overview와 runs 표를 그린다. overview에는 머리 `항목 / 내용`이 있다.
     - overview를 항목 머리로 오름차순 정렬하면 행이 가나다순이 되고, 세 번째 누름에서 왜→어디서 순서로 돌아온다.
     - runs를 시작 시각으로 정렬하면 `data-sort-value` 시각 순이 된다.
     - `V.compareList`와 `V.compareReport`가 compare-list·compare-summary·compare-pairs를 그린다. 쌍 결과의 arm 열 수가 arm 수와 같다.
     - arm 구성이 다른 보고서는 폭을 따로 기억하고 localStorage에는 쓰지 않는다.
     - 정렬한 비교 목록의 행은 원래 `data-compare` 값을 그대로 갖는다.
     - 각 표의 한 경계에서 →를 누르면 왼쪽 +10, 오른쪽 −10이다.
   - 변경 허용 경로: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.css, cmd/theora/console_table_views_test.mjs, docs/core/design/18-console.md.
   - touches: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.css, docs/core/design/18-console.md.
   - deps: list-tables.

   brief
   - 왜: 상세와 비교 화면의 표는 공통 틀 밖이고, Task 개요에는 머리 행이 없어 정렬과 경계를 둘 곳이 없다.
   - 무엇을: 다섯 표를 §2 정의로 그리고, Task 개요에 `항목 / 내용` 머리를 둔다.
   - 어떻게: runs·overview·compare-list·compare-summary 정의는 table.js 등록표에 더하고, compare-pairs는 그리는 자리의 page 정의로 둔다. 행 속성과 버튼은 그대로 둔다.

4. **`settings-tables` — 설정의 계정·예산·MCP·허락 규칙 표를 맞춘다** (약 250줄) — §2, §4, §5, §6-3, §7-4. 부족한 것: 1-16, 1-17, 1-21.
   - 완료 조건 테스트: `console_account_table_test.mjs` (실제 콘솔 controller)
     - 계정 표를 사용량 머리로 정렬하면 provider tbody마다 사용률 순이 되고, 묶음 행은 맨 위에 남는다.
     - 사용량 머리로 정렬한 상태에서 두 계정의 사용률 대소가 뒤집힌 `/api/quotas` 응답을 quotas 통지로 받으면, 그 두 행의 순서가 뒤바뀌고 사용량 머리 `aria-sort`는 그대로이며 `/provider/order` 요청은 없다.
     - 정렬하는 동안 Alt+↓와 끌기를 해도 `/provider/order` 요청이 없고 행 순서도 그대로다.
     - 기본 순서로 돌아온 뒤 Alt+↓를 누르면 순위 순서의 요청이 한 번 간다.
     - 허락 규칙 표를 `어떻게` 머리로 정렬한 뒤 첫 행의 삭제를 누르면, 요청 본문의 rule이 그 행에 보이는 규칙(저장 배열의 원래 번호)이다.
     - 코드 예산과 MCP 표가 §2 이름으로 그려지고, 한 경계에서 →를 누르면 왼쪽 +10, 오른쪽 −10이다.
   - 변경 허용 경로: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console_account_table_test.mjs, cmd/theora/console_table_views_test.mjs, docs/core/design/18-console.md.
   - touches: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.js, docs/core/design/18-console.md.
   - deps: list-tables.

   brief
   - 왜: 설정 표는 정렬이 없다. 계정 표는 DOM 순서를 우선순위로 저장하므로, 정렬을 그냥 넣으면 정렬된 순서가 우선순위로 저장될 수 있다. 또 사용량 칸은 표를 다시 그리지 않고 바뀌어서, 새 표 경로만으로는 정렬이 낡는다.
   - 무엇을: 네 표를 같은 틀로 그린다. 사용량 갱신 뒤 계정 표를 다시 정렬하고, 계정 순서 변경은 기본 순서일 때만 받으며, 규칙 삭제는 원래 번호를 쓴다.
   - 어떻게: accounts의 정렬 대상과 budget·mcp·rules 정의를 table.js 등록표에 둔다. `accountQuotas()`가 칸과 `data-sort-value`를 바꾼 뒤 table-frame의 `applyOrder`를 부른다. 계정 순서 변경 진입부(끌기 시작·Alt 키)에서 그 표의 정렬 상태를 확인한다. `data-index`와 `data-name`은 DOM 정렬로 바뀌지 않는다.

5. **`text-tables` — Markdown·초안 Task·테마 샘플 표를 공통 틀로 옮긴다** (약 200줄) — §2, §4, §6-4, §7-5. 부족한 것: 1-14, 1-15, 1-18.
   - 완료 조건 테스트: `console_table_views_test.mjs`
     - `V.md`로 그린 3열 Markdown 표가 markdown 이름의 `data-table` 표다. 손잡이 2개가 있고 정렬 버튼이 3개 있다.
     - 두 번째 열로 정렬하면 행이 그 열 순서가 되고, 세 번째 누름에서 글에 쓴 순서로 돌아온다.
     - 같은 머리의 표를 다시 그리면 정렬과 폭이 남는다. 머리가 다른 표에는 남지 않는다. localStorage에는 쓰이지 않는다.
     - 설계 초안 Task 탭(design.js)과 테마 샘플(theme.js)이 design-tasks·theme-sample 표를 그린다.
     - 테마 샘플을 정렬해도 묶음 행이 제자리에 있다.
     - 각 표의 한 경계에서 →를 누르면 왼쪽 +10, 오른쪽 −10이다.
   - 변경 허용 경로: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/design.js, cmd/theora/console/theme.js, cmd/theora/console/console.css, cmd/theora/console_table_views_test.mjs, docs/core/design/18-console.md.
   - touches: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/design.js, cmd/theora/console/theme.js, cmd/theora/console/console.css, docs/core/design/18-console.md.
   - deps: list-tables.

   brief
   - 왜: 글 속 표, 초안 Task 표, 테마 샘플이 직접 만든 `<table>`이라 다른 표와 조작이 다르다. 샘플은 실제 표와 모양도 다르다.
   - 무엇을: 세 종류를 같은 틀로 그린다. Markdown은 열 구성별 페이지 메모리를 쓰고, 로그 본문의 줄바꿈 규칙을 유지한다.
   - 어떻게: design-tasks·theme-sample 정의는 table.js 등록표에 더하고, markdown은 `md()`의 표 분기에서 page 정의를 만든다. design.js·theme.js는 views.js가 다시 내보내는 틀 함수를 쓰고, 이 두 파일에 새 import는 넣지 않는다.
