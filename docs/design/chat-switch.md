# 설계 대화 전환에서 목록을 그대로 둔다 (chat-switch)

설계 화면 안에서 새 대화를 열거나 다른 대화로 옮겨 가면, 왼쪽 목록은 노드와 스크롤을 그대로 둔 채 가운데 대화 칸과 오른쪽 초안 칸만 새 대화 내용으로 바뀐다.

## 0. 결과

- 원래 요청: "지금 설계창 새 대화 열면 목록까지 다 새로고침 되는 것 같은데, 대화창과 초안만 새로 열게끔 하는 게 낫지 않을까."
- 사용자 결정: `새 대화` 버튼과 목록의 다른 대화로 옮기기를 둘 다 고친다. 뒤로/앞으로 가기도 같은 이동 경로라서 함께 적용된다.
- 관측 가능한 결과: 설계 화면에서 `새 대화`, 목록 링크, 뒤로/앞으로 가기로 대화를 옮긴다.
  - 목록 칸(`.design-list`)과 초안 토글 버튼은 같은 DOM 노드로 남는다. 목록은 깜빡이지 않고 세로·가로 스크롤 위치를 유지한다. 강조 표시와 배지는 읽기가 끝나면 새 대상에 맞춰 바뀐다.
  - 대화 칸과 초안 칸은 새 대화의 제목·메시지·입력부·초안으로 바뀐다. 이전 대화의 입력 글·첨부·진행 표시는 남지 않는다. 초안 열림/닫힘 선택은 유지되고, 초안 본문 스크롤은 맨 위에서 시작한다.
  - 설계 화면 안에서 대화를 옮길 때는 `/api/settings`를 다시 읽지 않는다.
  - 다른 화면이나 비서 화면에서 설계 화면으로 들어오면 지금처럼 세 칸을 새로 그린다.
  - 대화를 읽지 못하면 목록은 남기고, 대화·초안 칸을 비우고, 기존 오류 표시로 알린다.
  - 주소, 뒤로/앞으로 가기, 첫 전송 뒤 입력 화면을 이어받는 동작은 지금과 같다.
- 확인 방법:
  1. **리뷰 전 필수.** 담당: 구현자. 환경: gate의 Node DOM fixture(DESIGN §14.2). 근거: `TestUILifecycle/restartBrowser`와 `TestConsoleNavigation/navigationBrowser`의 PASS 출력.
     - 실제 `design.js` fixture(`console_restart_test.mjs`)에서 기존 대화 → 다른 대화, 기존 대화 → 새 대화(0)로 옮길 때 다음을 단언한다.
       - 목록과 초안 토글이 같은 노드로 남고 스크롤 값이 유지된다.
       - active가 새 대상으로 옮겨지고, 대화·초안 칸이 새 내용이 된다.
       - 입력부에 이전 대화의 글·첨부가 없다.
       - 설정 GET이 다시 일어나지 않는다.
       - 읽기를 붙잡아 둔 동안에는 이전 대화가 그대로 있다가 응답 뒤 바뀐다.
       - 읽기가 실패하면 목록은 남고 대화·초안 칸은 비며, 같은 대화로 다시 그리면 입력부가 정상으로 생긴다.
     - 실제 `console.js` fixture(`console_project_route_test.mjs`)에서 다음을 단언한다.
       - 설계 → 설계 이동과 popstate에서는 `#content` 안 노드가 비워지지 않는다.
       - 다른 화면 ↔ 설계, 설계 ↔ 비서 이동에서는 지금처럼 비워진다.
  2. **착륙 뒤 운영 관찰.** 담당: 운영자. 환경: 새 판본의 실제 콘솔, [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자) 화면 검수.
     - 큰 화면과 좁은 화면(1000px 미만, 목록이 가로로 놓이는 폭)에서 목록을 스크롤한 뒤 `새 대화`와 다른 대화를 누르고 뒤로/앞으로 가기를 한다.
     - 목록이 깜빡이지 않는지, 위치가 유지되는지, 대화·초안만 바뀌는지를 본다.
     - 확인한 항목과 확인하지 못한 항목을 `.theora/evidence/chat-switch/`에 남긴다.

## 1. 부족한 것

1-1. **이동할 때마다 본문 전체를 비운다.** `applyRoute`는 첫 전송 이어받기가 아니면 `$('content').replaceChildren()`으로 본문을 비운다(`cmd/theora/console/console.js:224`). 비우는 조건은 첫 전송 하나뿐이다(`console.js:189–190`). 다음 이동이 모두 이 경로를 지난다.
- `새 대화` 버튼: `navigate('/design')`(`cmd/theora/console/design.js:332`)
- 목록 링크 클릭: `navigate`(`console.js:2466–2471`)
- 뒤로/앞으로 가기: popstate의 `applyRoute()`(`console.js:254–261`)

1-2. **`draw`가 레이아웃 전체를 다시 만든다.** 본문이 비면 `entering`이 참이 된다(`design.js:270`). 대화 id가 바뀌면 `sameChat`이 거짓이 된다(`design.js:275`). 이 경우 `root.innerHTML`로 목록·대화·초안 세 칸을 통째로 다시 만든다(`design.js:288–292`). 본문을 비우지 않더라도 다른 대화면 목록 칸까지 새 노드가 된다.

1-3. **대화를 옮길 때마다 설정을 다시 읽는다.** `entering`이면 `/api/settings`를 읽는다(`design.js:271`). 현행 DESIGN은 "진입 때 한 번 읽고 대화 갱신에는 다시 읽지 않는다"고 적는다(`docs/core/design/20-design-chat.md:156`). 1-1 때문에 대화를 옮길 때마다 진입으로 처리된다.

1-4. **목록 가로 스크롤을 보존하지 않는다.** `updateContents`는 목록의 `scrollTop`만 저장하고 되돌린다(`design.js:325`, `:331`). 좁은 화면에서는 목록이 가로 스크롤이다(`cmd/theora/console/console.css:725`).

1-5. **전환 중 읽기 실패 규칙이 없다.** 지금은 본문이 먼저 비므로, 실패하면 빈 화면에 오류가 보인다. 이전 칸을 남기면 실패했을 때 이전 대화가 새 주소 아래 남는다. 경로별 오류 처리도 다르다.
- 목록 링크 이동 실패: `fail`로 보인다(`console.js:2471`).
- `새 대화` 버튼: `navigate` 결과를 받지 않는다(`design.js:332`).

1-6. **DESIGN에 규칙이 없다.** §20.9는 세 칸 구성과 같은 대화 갱신의 보존만 적는다(`20-design-chat.md:152`, `:164`). 설계 화면 안 대화 전환 규칙은 없다. UI 원칙은 "새로고침마다 목록 비우기"를 금지하고(`docs/core/uiux-principles.md:155`), 스크롤 위치를 지킬 것으로 든다(`uiux-principles.md:161`).

1-7. **검사가 없다.**
- 실제 `design.js` fixture는 같은 root에 다른 대화를 이어 그리지만(`cmd/theora/console_restart_test.mjs:89–90`, `:98`), 목록 노드·스크롤을 단언하지 않는다.
- 실제 `console.js` fixture의 설계 모듈 대역은 매번 `root.innerHTML`을 덮어쓴다(`cmd/theora/console_project_route_test.mjs:212`). 그래서 본문이 비워졌는지 구별하지 못한다.
- 두 fixture는 각각 `TestUILifecycle/restartBrowser`(`cmd/theora/contracts_test.go:249–250`)와 `TestConsoleNavigation/navigationBrowser`(`contracts_test.go:109–110`)로 실행된다.

재사용할 기존 동작(관측):
- 같은 대화 갱신은 연결된 입력 DOM을 보존한다(`design.js:284–297`).
- 첫 전송은 `adopt`로 `chatID`를 새 id로 바꾸어 이어받는다(`design.js:947`, `console.js:189–190`).
- 오래된 읽기는 `valid()`로 버린다(`design.js:272`).

## 2. 이동 경계 (console.js)

- `applyRoute`는 이전 `screen`과 새 `screen`이 모두 `design`이면 `#content`를 비우지 않는다. `/design`과 `/design/<id>` 사이의 모든 이동(버튼·링크·popstate)이 여기에 해당한다.
- 그 밖의 이동은 지금처럼 비운다. 비서는 `screen==='assistant'`라서 설계 ↔ 비서 이동은 비운다.
- 첫 전송 이어받기(`continued`의 `adopt`)와 `navigate`의 firstSend 검사는 바꾸지 않는다.
- 주소·history·serial·navigation 순서 검사는 그대로 둔다.

## 3. 칸 교체 (design.js `draw`)

1. `entering`(레이아웃이 없거나 설계/비서 종류가 바뀜)이면 지금처럼 세 칸 전체를 그린다. 이때만 `/api/settings`를 읽는다.
2. 레이아웃이 있고 같은 종류인데 대화 id가 다르면 다음 순서로 처리한다.
   - 읽기가 끝나고 `valid()`가 참일 때까지 이전 칸을 그대로 둔다. 화면이 비지 않고 한 번에 바뀐다.
   - 그다음 `readingClose()` 뒤 `.design-conversation`과 `.design-draft` 두 칸만 새 노드로 바꾼다. 대화 칸에는 새 입력부 `inputPanel`이 들어간다.
   - `bindEditor`·`loadCompose`로 새 대화의 작성값을 연결한다.
   - `.design-list`와 `#design-draft-toggle`은 노드와 핸들러를 그대로 둔다.
3. 목록 내용은 기존 `put`으로 바꾼다. 강조 표시와 배지도 이때 갱신된다. 바꾸기 전에 `scrollTop`·`scrollLeft`를 둘 다 저장하고, 바꾼 뒤 되돌린다.
4. 새 초안 칸의 본문 스크롤은 0에서 시작한다. 초안 열림은 기존 `draftOpen()`(localStorage), 탭은 기존 모듈 상태를 그대로 쓴다.
5. 같은 대화 갱신(`sameChat`)과 등록된 대화의 읽기 전용 전환은 지금 규칙 그대로다.

## 4. 실패와 경쟁

- **읽기 중 다른 이동이나 SSE 갱신이 오면** `valid()`가 거짓이 된다. 그 그리기는 아무것도 바꾸지 않고 끝난다. 최신 그리기가 화면을 맡는다.
- **2번 경우(전환)에서 목록 또는 대화 읽기가 실패하면** 다음 순서로 처리한다.
  - 대화·초안 칸을 빈 칸으로 바꾼다. 이때 `readingClose`를 하고 editor를 해제한다.
  - `chatID`를 비운다. 그래서 같은 id로 다시 그리면 입력부까지 새로 만든다.
  - 오류를 다시 던진다. 목록 노드는 남는다.
- **오류 표시는 기존 `fail` 경로를 쓴다.** 링크 이동은 이미 `.catch(fail)`로 받는다. `새 대화` 버튼도 `navigate('/design').catch(fail)`로 같은 표시를 쓴다.
- **전환 읽기가 끝나기 전**에는 화면에 보이는 이전 대화의 입력부가 이전 대화 그대로 동작한다. 입력·전송도 이전 대화 대상이다. 이미 있는 "자리를 떠난 뒤 수용된 전송" 규칙(`console_restart_test.mjs:117–124`)은 바꾸지 않는다.

## 5. 문서

- DESIGN §20.9(`docs/core/design/20-design-chat.md`)를 같은 Task에서 제자리 고친다.
  - 세 칸 문단(:152)에 설계 화면 안 대화 전환 규칙을 더한다. 내용은 목록·초안 토글 유지, 세로·가로 스크롤 유지, 읽기 뒤 대화·초안 두 칸만 교체, 실패 때 두 칸 비움, 다른 화면·비서에서 들어오면 전체 그림이다.
  - 설정 읽기 문장(:156)을 "진입 때 한 번 읽고 대화 갱신·설계 화면 안 대화 이동에는 다시 읽지 않는다"로 고친다.
- 화면 모양과 치수는 [UI 디자인 표준](../core/ui-design-standard.md)을 따른다. 동작은 [UI/UX 원칙](../core/uiux-principles.md) §10·§11(목록을 비우지 않음, 맥락 유지)을 따른다. 새 모양은 없다.
- TESTS.md 계약 목록은 바꾸지 않는다. 새 단언은 기존 fixture의 줄이다.

## 6. 하지 않는 것

- 링크를 누르는 즉시 목록 강조 표시를 미리 옮기거나 읽기 중 회전 표시를 더하지 않는다.
- 비서 화면, 다른 콘솔 화면의 전환 방식은 바꾸지 않는다.
- 목록·상세 API나 SSE 갱신 방식은 바꾸지 않는다. `/api/design` 목록은 이동마다 지금처럼 읽는다.
- 첫 전송 이어받기, 작성값 IndexedDB 보존, 읽기 위치(anchor) 규칙은 바꾸지 않는다.
- 새 라우터나 범용 DOM 보존 옵션은 만들지 않는다.

## 7. Task

1. **`chat-switch` — 대화 전환 때 대화·초안 칸만 다시 그린다** (약 150줄) — §2, §3, §4, §5. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7. 완료 조건 테스트: `TestUILifecycle/restartBrowser`의 `console_restart_test.mjs`에 설계 대화 전환 검사를 더한다(실제 `design.js`). 기존 대화 7에서 목록 `scrollTop`·`scrollLeft`를 정한 뒤 대화 8과 새 대화 0으로 옮길 때 다음을 단언한다: `.design-list`·`#design-draft-toggle`이 같은 노드, 스크롤 값 유지, `.design-chat.active`가 새 대상, 제목·메시지·초안이 새 대화 내용, 입력에 이전 대화 글·첨부 없음, 초안 본문 scrollTop 0, `/api/settings` 요청이 진입 한 번뿐. 대화 읽기를 붙잡아 둔 동안에는 이전 대화 메시지·입력이 남아 있다가 해제 뒤 바뀌어야 한다. 대화 읽기를 실패시키면 draw가 reject하고 목록 노드는 남고 대화·초안 칸은 비며, 같은 id로 다시 그리면 입력부가 생겨야 한다. 이 검사들은 전체를 다시 그리는 구현에서 실패해야 한다. `TestConsoleNavigation/navigationBrowser`의 `console_project_route_test.mjs`에도 검사를 더한다(실제 `console.js`). 설계 모듈 대역이 받은 root의 기존 자식을 기록하게 바꾼다. 그 뒤 `/design/7`→`/design/8`→`/design` 이동과 popstate 뒤로 가기에서는 `#content` 자식이 같은 노드로 draw에 넘어가고, `/tasks`→`/design`·`/design`→`/assistant`·`/design`→`/tasks`에서는 비워져야 한다. 기존 첫 전송·등록 대화·작성값 검사는 계속 통과해야 한다. 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.js`, `cmd/theora/console_restart_test.mjs`, `cmd/theora/restart_dom.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/20-design-chat.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.js`, `docs/core/design/20-design-chat.md`. deps: 없음.

brief — 왜: 지금은 설계 화면 안에서 대화를 옮길 때마다 본문을 비우고 세 칸을 통째로 다시 만든다. 그래서 목록이 깜빡이고 스크롤이 처음으로 돌아가며 설정도 다시 읽는다. 무엇을: 설계 → 설계 이동에서는 목록과 초안 토글을 유지하고, 읽기 뒤 대화·초안 두 칸만 바꾼다. 실패하면 두 칸을 비우고 기존 오류 표시를 쓴다. 어떻게: `applyRoute`의 본문 비우기에 설계 → 설계 예외 하나를 둔다. `draw`의 `!sameChat` 분기를 `entering`일 때(전체)와 아닐 때(두 칸)로 나눈다. 목록 보존은 기존 `put`·스크롤 복원을 쓰고, 오류 표시는 기존 `fail`을 쓴다.
