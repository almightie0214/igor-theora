# 숫자 배지를 진하게 하고 자리를 옮긴다 (unread-badge-place)

콘솔의 안 읽은 수·알림 수 배지는 진한 글자색 바탕에 배경색 숫자로 그려지고, 글자가 있는 행에서는 행 오른쪽 끝, 아이콘만 있는 자리에서는 아이콘 모서리 바깥에 놓인다.

## 0. 결과

- 처음 요청: "대화의 뱃지가 너무 안보이고, 위치가 잘못됐어." (첨부: 선택된 `대화` 메뉴에서 숫자 1이 말풍선 아이콘 위에 겹쳐 연보라 바탕에 묻힌 화면)
- 사람의 결정
  - 펼친 사이드바에서는 배지를 행 오른쪽 끝(`대화` 글자 뒤, 오른쪽 정렬)에 둔다. 글자가 없는 접힌 사이드바·아래 탐색 줄은 아이콘 모서리 바깥에 둔다.
  - 배지 색은 진한 글자색 채움 + 배경색 글자(`--text` 바탕 / `--bg` 글자)다. 강조색 규칙(UI 표준 §2-1)은 건드리지 않는다.
  - 범위는 사이드바·아래 탐색의 `대화` 숫자, 대화 목록 행 숫자, 종(받은편지함) 숫자 전부를 같은 모양으로 한다.
- 결과(관찰 가능한 상태)
  - 펼친 사이드바, 접힌 사이드바, 모바일 아래 탐색 줄(편집 중 도구 메뉴로 옮겨진 경우 포함)에서 `대화` 메뉴가 선택된 상태든 아니든 안 읽은 수가 진한 바탕 배지로 또렷이 보인다.
  - 펼친 사이드바와 도구 메뉴 안 탐색 행에서는 배지가 행 오른쪽 끝에 있어 아이콘과 겹치지 않는다. 접힌 사이드바·아래 탐색 줄·종에서는 배지가 아이콘 오른쪽 위 바깥에 있어 아이콘 칸과 겹치는 부분이 모서리 4×4px 이하다.
  - 대화 목록 행 숫자와 종 숫자도 같은 채움·크기다. 종 숫자는 알림이 0개이면 보이지 않는다(진한 배지로 늘 `0`이 떠 있지 않게).
- 확인
  - 리뷰 전 필수: `go test ./cmd/theora -run "^(TestConsoleNavigation|TestConsoleDesignUnread)$" -count=1` 이 exit 0이다. 종 숫자가 0이면 숨고 양수이면 보이는 동작을 `TestConsoleNavigation`의 받은편지함 시나리오가 단언하고, 대화 내비 숫자의 표시·숨김·접근 이름은 기존 `TestConsoleDesignUnread`가 계속 지킨다. 설계자가 2026-10-23 현재 main에서 같은 명령을 실행해 exit 0을 확인했다.
  - 리뷰 전 필수(리뷰어 읽기): 배지 색·크기·자리 CSS가 같은 Task가 고친 UI 표준 §5.3 숫자 배지 규칙과 일치한다. DESIGN §3.3에 따라 색·px·배치는 테스트로 단언하지 않고 리뷰가 확인한다.
  - 착륙 뒤 운영 관찰: 운영 세션이 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)대로 1440×900(펼친 사이드바)·접힌 사이드바·390×844(아래 탐색 줄) × 라이트·다크를, 안 읽은 대화 답과 받은편지함 항목이 있는 상태에서 `대화` 선택/비선택 각각 캡처한다. 배지가 선택 행 바탕에서 또렷한지, 아이콘을 가리지 않는지, 접힌 사이드바에서 사이드바 밖으로 넘치지 않는지(두 자리 수까지)를 확인하고 확인한 것과 못 한 것을 `.theora/evidence/unread-badge-place/`에 남긴다.

## 1. 부족한 것

1-1. 배지 바탕이 `--bg-active`(글자색 9% 반투명)다: `cmd/theora/console/console.css.d/06-header.css:31`, `--bg-active` 정의는 `cmd/theora/console/console.css.d/00-tokens.css:15`. 선택된 내비 행 바탕 `--accent-soft`(`cmd/theora/console/console.css.d/44-dense.css:7`) 위에서 구별이 거의 안 된다(첨부 화면). 글자색도 `--text`라(`06-header.css:33`) 바탕과 대비가 약하다.

1-2. 내비 `대화` 배지가 16px 아이콘 칸 안에서 `right:-4px; top:-4px`로 아이콘에 겹친다: `06-header.css:32`, 칸 정의 `06-header.css:35`, 마크업 `cmd/theora/console/index.html:22`(사이드바)·`index.html:70`(아래 탐색 줄). 최소 폭 12px·높이 16px라 아이콘의 오른쪽 위 약 8×12px를 덮는다. 펼친 사이드바 행은 `display:flex` 행이며(`cmd/theora/console/console.css.d/04-sidebar.css:10`) 글자 뒤 공간이 비어 있다.

1-3. 종 숫자 `#inbox-count`도 같은 겹침 규칙(`06-header.css:32`)이며, 늘 그려져 알림이 없을 때 `0`이 보인다: 마크업 `index.html:49`, 값 쓰기 `cmd/theora/console/console.js.d/24-inbox.js:17`(숨김 처리 없음). 진한 채움으로 바꾸면 빈 상태에도 진한 `0`이 떠 있게 된다.

1-4. UI 표준이 현재 모양을 규칙으로 정하고 있다: `docs/core/ui-design-standard.md:237`("배경 `--bg-active` … 아이콘 오른쪽 위에 겹칩니다"). 규칙을 바꾸지 않으면 새 모양이 표준 위반이 된다.

1-5. DESIGN §19.2는 종 개수를 "보이는 행 수"로만 적는다: `docs/core/design/19-notify.md:20`. 0일 때 숨기는 동작이 없다.

재사용하는 기존 동작(관찰)
- 대화 내비 숫자의 값·숨김·링크 접근 이름은 `cmd/theora/console/console.js.d/70-screen.js:58-63`이 이미 처리하고 `cmd/theora/console_unread_test.mjs:180-205`가 단언한다. 바꾸지 않는다.
- 대화 목록 행 숫자는 이미 행 끝 흐름 안에 있다: `cmd/theora/console/design.js.d/00-templates.js:44-45`. 모양만 공용 규칙을 따른다.
- 접힌 사이드바는 `.nav-icon`을 숨기지 않으므로(`cmd/theora/console/console.css.d/18-settings-menus.css:85`) 그 안의 배지도 남는다. 접힌 링크는 28px 폭이다(`18-settings-menus.css:87`), 터치에서는 44px(`cmd/theora/console/console.css.d/52-touch.css:11`).
- 아래 탐색 줄이 편집 중 도구 메뉴로 옮겨지면 행 배치가 된다: `cmd/theora/console/console.css.d/48-toolbar.css:45-46`.
- `--text`·`--bg`는 모든 테마에서 불투명 색이며(`00-tokens.css`에 반투명 `--bg`/`--text` 선언 없음) `TestThemeContrast`가 `--text`를 기본면(`--bg`) 위에서 4.5:1로 판정한다(`docs/core/ui-design-standard.md:190`). WCAG 대비는 두 색에 대해 대칭이므로 `--text` 바탕 위 `--bg` 글자도 같은 판정으로 4.5:1이 보장된다. 새 대비 판정 줄은 필요 없다.

## 2. 배지 모양 (공용 규칙)

`#inbox-count`와 `.unread-count`는 한 규칙을 쓴다(`06-header.css`).
- 높이 16, 최소 폭 16, 좌우 안쪽 3, 모서리 `--r-sm`(4), 바탕 `--text`, 글자 `--bg` 11/600, `tabular-nums`, 가운데 정렬. 한 자리는 16×16 정사각, 두 자리는 대략 20 폭이 된다. UI 표준 §10의 999 알약은 쓰지 않는다.
- 선택 행·hover 행의 글자색 변경(`--accent-text` 등)은 배지 글자를 바꾸지 않는다. 배지가 색을 직접 지정하므로 상속받지 않는다.
- 강조색·상태색을 쓰지 않으므로 UI 표준 §2-1과 상태 색 규칙에 예외를 더하지 않는다.

## 3. 배지 자리

자리는 배지가 놓인 곳에 글자가 함께 보이는지로 정한다.

1. **행 끝 자리**(글자가 보이는 탐색 행): 펼친 사이드바의 `#sidebar nav a`, 도구 메뉴 안 `#toolbar-menu #bottom-tabs a`. 링크를 위치 기준으로 삼고 `.nav-icon`은 기준에서 빠지게 해, 배지를 링크 오른쪽 안쪽 8px·세로 가운데에 둔다. 마크업은 바꾸지 않는다(배지는 계속 `.nav-icon` 안에 있다). 그래서 `70-screen.js`의 숫자 쓰기와 접힘 숨김 규칙(`18-settings-menus.css:85`)을 그대로 쓴다.
2. **아이콘 모서리 자리**(아이콘만 있거나 글자가 아이콘 아래에 있는 곳): 접힌 사이드바(`body.collapsed`), 아래 탐색 줄(`#bottom-tabs`, 세로 배치), 종(`#bell`). 아이콘 가운데에 중심을 둔 상자(`.nav-icon` 16×16, 또는 `#bell` 버튼)를 기준으로 배지의 왼쪽 변을 `50% + 4px`, 아래 변을 `50% + 4px`에 둔다. 아이콘(16)의 오른쪽 위 모서리 4×4px만 겹치고 나머지는 아이콘 바깥 오른쪽 위로 나간다. 기준 상자가 아이콘 가운데에 있으므로 16 칸과 28·44 버튼에서 같은 식이 같은 자리를 준다.
   - 접힌 사이드바(폭 48, 링크 가운데)에서 두 자리 배지(대략 20)의 오른쪽 끝은 사이드바 가운데에서 약 4+20=24px로 사이드바 안쪽 끝과 맞닿는다. 세 자리 수는 넘칠 수 있으며 축약은 하지 않는다(§7).
3. 선택자 우선순위: 접힌 사이드바 규칙이 펼친 사이드바 규칙보다 구체적이어야 접힘 상태에서 모서리 자리가 이긴다. 같은 파일 안에서 `body.collapsed`를 붙인 선택자로 덮는다.

## 4. 종 숫자 0 숨김

`paintInbox`(`console.js.d/24-inbox.js`)가 개수를 쓸 때 `hidden`을 `shown.length===0`으로 함께 바꾼다. 개수 글자는 지금처럼 계속 쓴다. 종의 `aria-label`(`받은편지함`)과 여닫기는 바꾸지 않는다. DESIGN §19.2의 "개수는 보이는 행 수다"에 "0이면 숫자를 숨긴다"를 더한다.

## 5. 문서

- UI 표준 §5.3 숫자 배지 줄(`docs/core/ui-design-standard.md:237`)을 §2·§3·§4의 현재 규칙으로 다시 쓴다: 바탕 `--text`·글자 `--bg`, 크기, 행 끝 자리와 아이콘 모서리 자리의 구분, 접힌 사이드바에서도 숨기지 않음, 0이면 숨김.
- DESIGN §19.2(`docs/core/design/19-notify.md`)의 종 개수 문장에 0 숨김을 더한다. DESIGN §20.9의 내비 숫자 문장은 이미 모양을 UI 표준 §5.3에 맡기므로 고치지 않는다.

## 6. 실패·경계

- 숫자가 0인 내비 배지는 지금처럼 `hidden`이고 `.unread-count[hidden]{display:none}`(`06-header.css:34`)을 유지한다. 자리 규칙이 `display`를 바꾸지 않아 숨김이 풀리지 않아야 한다. 종 숫자에도 같은 `[hidden]` 숨김이 적용되어야 한다.
- 열린 대화 행에는 배지를 그리지 않는 기존 규칙(`00-templates.js:44`)은 그대로라 선택된 대화 목록 행 위의 배지는 생기지 않는다.

## 7. 하지 않는 것

1. 큰 수 축약(`99+` 등)은 하지 않는다. 세 자리 수에서 접힌 사이드바 밖으로 조금 넘칠 수 있다.
2. 종 버튼 접근 이름에 알림 수를 넣는 일은 하지 않는다(현재 `aria-label`이 내용 숫자를 덮어 보조기기에 수가 들리지 않는 것은 이 Goal 밖의 결함으로 남긴다).
3. 숫자 계산·push·읽음 저장 동작은 바꾸지 않는다.
4. 상태 배지(`.status-tag`)·`Telegram`·종류 배지 등 숫자가 아닌 배지는 바꾸지 않는다.
5. 색·px·배치를 단언하는 테스트는 두지 않는다(DESIGN §3.3).

## 8. Task

1. **`badge-place` — 숫자 배지 채움과 자리를 바꾼다** (약 50줄) — 설계 §2·§3·§4·§5·§6, UI 표준 §2·§3.9·§5.3·§10, UI/UX 원칙 '검수할 때', DESIGN §3.3·§19.2. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: `TestConsoleNavigation`의 `console_route_inbox_test.mjs` — 알림이 있을 때 `#inbox-count`가 보이고(`hidden===false`) 개수 글자가 맞으며, 모두 지우기·빈 snapshot으로 0이 되면 `hidden===true`, 다시 항목이 생기면 보인다. `TestConsoleDesignUnread`는 수정 없이 계속 통과한다(내비 숫자의 값·숨김·접근 이름 유지). 리뷰 전 필수 명령: `go test ./cmd/theora -run "^(TestConsoleNavigation|TestConsoleDesignUnread)$" -count=1` exit 0. 리뷰어는 CSS가 고친 UI 표준 §5.3과 일치하는지 읽어서 확인한다. 변경 허용 경로: cmd/theora/console/console.css.d/06-header.css, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console_route_inbox_test.mjs, docs/core/ui-design-standard.md, docs/core/design/19-notify.md. touches: cmd/theora/console/console.css.d/06-header.css, cmd/theora/console/console.js.d/24-inbox.js, docs/core/ui-design-standard.md, docs/core/design/19-notify.md. deps: 없음.

   brief — 왜: 숫자 배지가 반투명 바탕이라 선택 행 위에서 묻히고, 아이콘 위에 겹쳐 아이콘을 가린다. 무엇을: 모든 숫자 배지를 `--text` 바탕·`--bg` 글자로 채우고, 글자가 있는 탐색 행에서는 행 끝, 아이콘만 있는 곳에서는 아이콘 모서리 바깥에 두며, 종 숫자는 0이면 숨긴다. 어떻게: 마크업과 숫자 계산은 그대로 두고 `06-header.css`의 공용 배지 규칙과 자리 규칙만 바꾸며, `paintInbox`가 개수와 함께 `hidden`을 쓰고, UI 표준 §5.3과 DESIGN §19.2를 같은 Task에서 현재 규칙으로 다시 쓴다.
