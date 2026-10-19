# 받은편지함을 바깥 누름과 Esc로 닫는다 (inbox-outside-close)

종으로 연 받은편지함은 받은편지함과 종 밖을 누르거나 Esc를 누르면 닫히고, 종의 `aria-expanded`는 언제나 열림 상태와 같다.

## 0. 결과

- 요청: "'알림' 버튼 누르면 알림이 보이는 건 좋은데, 화면의 다른 곳을 누르면 알림이 닫혔으면 좋겠어."
- 사용자 결정(2026-10-19, 설계자가 제안한 기본값에 동의):
  - 바깥을 누르면 받은편지함이 닫히고, 누른 곳의 동작도 그대로 일어난다. 엔진 메뉴와 같은 방식이다.
  - Esc를 눌러도 닫히고, 포커스는 종으로 돌아간다.
  - 받은편지함 안에서 누르는 `알림 지우기`(×)·`모두 읽음`으로는 닫히지 않는다.
  - 종을 다시 누르면 지금처럼 열고 닫는다.
- 결과(관찰 가능한 상태): 콘솔 어느 화면에서든 다음이 성립한다.
  - 열린 받은편지함은 `#inbox`·`#bell` 밖을 누르면 `hidden`이 된다. 누른 대상의 원래 클릭 동작(예: Task 행 열기, 링크 이동)도 한 번 일어난다.
  - Esc를 누르면 닫히고 포커스가 `#bell`로 간다. 받은편지함이 닫혀 있을 때 누른 Esc는 포커스를 옮기지 않는다.
  - 받은편지함 안을 누르면 열린 채로 있다. 단, 지금도 받은편지함을 닫는 자가개선·구조 검토 카드의 설계 상담 이동은 예외로 지금처럼 닫는다.
  - 어떤 경로로 닫혀도 종의 `aria-expanded`는 `false`이고, 열리면 `true`다.
- 확인 방법:
  - **리뷰 전 필수**
    - 맡는 사람: 구현자.
    - 환경: gate가 `runConsoleBrowser`(`cmd/theora/console_browser_test.go:8`)로 띄우는 Node 가짜 DOM 동작 검사.
      - `console_project_route_test.mjs`는 `cmd/theora/browser_contract_test.go:15`가 돌린다.
      - `console_toast_test.mjs`는 `cmd/theora/console_toast_contract_test.go:8`이 돌린다.
    - 결과: 아래 6절 테스트가 PASS한다. 확인하는 동작은 다음과 같다.
      - 바깥 누름으로 닫힌다.
      - ×와 머리를 눌러도 열려 있다.
      - 종을 다시 누르면 닫힌다.
      - Esc로 닫히고 포커스가 종으로 간다.
      - 종으로 연 뒤 설계 상담 카드로 닫히면 `aria-expanded`가 `true`에서 `false`로 바뀐다.
    - 남길 증거: 리뷰 기록에 그 출력.
    - 가짜 DOM의 한계: 가짜 DOM의 `preventDefault`는 아무 일도 하지 않고 `stopPropagation`도 흉내 내지 않는다(`cmd/theora/console_project_route_test.mjs:100`, `:218`). 그래서 "누른 대상의 원래 클릭 동작도 일어난다"는 이 검사로 확인할 수 없다. 리뷰 전에는 리뷰어가 diff에서 다음 두 가지를 읽어 확인한다.
      - 새 바깥 누름 처리기가 `preventDefault`·`stopPropagation`을 부르지 않는다.
      - 처리기가 기존 문서 click 처리기와 별도 listener다.
  - **착륙 뒤 운영 관찰**
    - 맡는 사람: 운영 세션.
    - 시점과 환경: Goal이 done이 된 뒤 새 판본 UI에서 [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따른다. 1440×900·1024×768·390×844 화면에서 라이트·다크 테마로 본다.
    - 확인할 것:
      - 받은편지함을 열고 본문 빈 곳·Task 행·하단 탭을 누르면 닫히는지 본다.
      - Task 행·하단 탭은 누른 대로 열리거나 이동하는지 본다.
      - Esc로 닫히는지 본다.
      - 받은편지함 위치와 모양이 지금과 같은지 본다.
    - 남길 증거: 확인한 항목과 확인하지 못한 항목(실제 터치 등)을 나눠 `.theora/evidence/inbox-outside-close/`에 남기고, 캡처를 사용자에게 보낸다.

## 1. 부족한 것

1-1. 바깥을 눌러도 받은편지함이 닫히지 않는다.

- 종 버튼은 `#inbox`의 `hidden`만 뒤집는다(`cmd/theora/console/console.js:305`).
- 받은편지함은 popover가 아닌 `hidden` 섹션이다(`cmd/theora/console/index.html:77`).
- 반면 엔진 메뉴는 top-layer popover라서 바깥 클릭으로 닫힌다(`docs/core/design/18-console.md:67`, `cmd/theora/console/console.js:694-701`).

1-2. Esc로 닫는 처리가 없다.

- 문서 keydown 처리기(`cmd/theora/console/console.js:2485-2504`)는 열 필터·dialog·끌기·그래프 선택만 Esc로 푼다.
- UI 원칙은 팝오버가 Esc로 닫히고 포커스가 연 버튼으로 돌아온다고 정한다(`docs/core/uiux-principles.md:181`).

1-3. 설계 상담 카드로 닫을 때 `aria-expanded`가 맞지 않는다.

- 설계 상담 카드를 열 때 `$('inbox').hidden=true`만 하고 `aria-expanded`는 바꾸지 않는다(`cmd/theora/console/console.js:2407`).
- 그래서 종으로 열었다가 카드로 닫으면 종이 `aria-expanded="true"`로 남는다. 초기값은 `false`다(`cmd/theora/console/index.html:49`).

1-4. DESIGN §19.2는 "종을 누르면 받은편지함을 열고"만 적고 닫는 규칙이 없다(`docs/core/design/19-notify.md:17`).

1-5. 지금 검사는 닫기를 거의 보지 않는다.

- 받은편지함 동작 검사는 종으로 연 뒤의 내용·지우기·빈 상태만 본다(`cmd/theora/console_project_route_test.mjs:797-816`).
- 설계 상담 카드 검사는 종을 거치지 않고 `$('inbox').hidden=false`로 직접 연 뒤 `hidden`만 본다(`cmd/theora/console_toast_test.mjs:243-246`). 이 상태에서는 종의 `aria-expanded`가 처음부터 `false`라서, 닫힌 뒤 `false`라는 단언은 1-3을 고치지 않아도 통과한다.

재사용할 관찰:

- 가짜 DOM의 `click()`은 요소 처리기를 부른 뒤 문서 `click` 처리기로 보낸다(`cmd/theora/console_project_route_test.mjs:100`).
- 가짜 DOM의 `closest`는 쉼표 선택자를 지원한다(`cmd/theora/console_project_route_test.mjs:95`, `:104`).
- 문서 keydown은 `dispatch('keydown',{target,key,preventDefault})`로 보낸다(`cmd/theora/console_project_route_test.mjs:218`, `:481`).
- 가짜 DOM의 `focus()`는 `document.activeElement`를 바꾼다(`cmd/theora/console_project_route_test.mjs:99`).
- `console_toast_test.mjs`는 `console_project_route_test.mjs`와 같은 모듈 디렉터리에서 돈다(`cmd/theora/console_toast_contract_test.go:8`).

## 2. 흐름

- 여닫기 한 곳: `console.js`에 받은편지함을 여닫는 함수 하나(`showInbox(open)`)를 둔다.
  - 이 함수는 `#inbox.hidden`과 `#bell`의 `aria-expanded`를 함께 정한다.
  - 종 클릭(305행)과 설계 상담 이동(2407행)도 이 함수를 쓴다.
- 바깥 누름: 문서 `click` listener 하나를 별도로 더한다.
  - 받은편지함이 열려 있고 `event.target.closest('#inbox,#bell')`이 없으면 닫는다.
  - `preventDefault`·`stopPropagation`을 하지 않는다. 그래서 같은 클릭의 다른 처리(링크 이동, Task 열기, 엔진 메뉴 열기)는 그대로 일어난다(사용자 결정).
  - 기존 문서 click 처리기(2433행)는 중간에 일찍 return하는 갈래가 많다. 그 안에 넣으면 그 갈래들에서 닫기가 건너뛰어지므로 별도 listener로 둔다.
  - 종 클릭은 `#bell` 안이므로 이 처리가 건너뛴다. 종의 뒤집기만 적용된다.
- Esc: 기존 문서 keydown 처리기(2485행)에서 dialog 처리 다음, 끌기 처리 앞에 넣는다.
  - 조건: `Escape`이고, `!event.defaultPrevented`이며, 받은편지함이 열려 있다.
  - 동작: 받은편지함을 닫고 `#bell`에 포커스를 준 뒤 `preventDefault`한다.
  - 열린 열 필터·dialog·메뉴가 먼저 Esc를 소비한다. 그래서 겹쳐 열린 경우 Esc 한 번에 위의 것 하나만 닫힌다.
- 모양: 받은편지함의 위치·CSS·`hidden` 방식은 바꾸지 않는다. popover로 바꾸지 않는 이유는 둘이다.
  - 기존 테스트와 코드가 `hidden`을 상태로 쓴다(1-5).
  - 가짜 DOM은 브라우저의 light dismiss를 흉내 내지 않으므로, 바깥 누름으로 닫히는지 검사로 구분할 수 없다.

## 3. 실패 경로와 경계

- 받은편지함 안 버튼(×·모두 읽음·예산 승인·명령 승인)은 비동기 POST 뒤에 다시 그린다(`console.js:2398-2399`). 클릭 순간의 대상은 아직 `#inbox` 안이므로 닫히지 않는다.
- 문서 처리기가 돌기 전에 누른 대상이 동기적으로 화면에서 떨어져 나가면 바깥으로 판정된다.
  - 받은편지함 안에는 그런 동기 재그리기가 없다(1-5의 기존 동작).
  - 다른 화면 요소가 떨어져 나가는 경우는 원래 바깥이므로 닫히는 것이 맞다.
- 받은편지함 안 Task 행·링크를 눌러도 닫지 않는다(사용자 결정: 안쪽을 누르면 열린 채로 둔다).

## 4. 문서

DESIGN §19.2(`docs/core/design/19-notify.md` 17행 문단)를 고쳐 다음을 현행 규칙으로 적는다. 다른 DESIGN 절은 바꾸지 않는다.

- 종은 받은편지함을 열고 닫는다.
- 받은편지함과 종 밖을 누르면 닫히고, 그 클릭의 동작은 그대로 일어난다.
- Esc로 닫히고 포커스는 종으로 돌아간다.
- 안쪽을 누르면 닫히지 않는다.
- 종의 `aria-expanded`는 열림 상태를 따른다.

## 5. 하지 않는 것

5-1. 받은편지함을 popover나 dialog로 바꾸거나 위치·크기·모양을 바꾸지 않는다.

5-2. 받은편지함 안의 Task 행·링크를 누를 때 자동으로 닫는 동작은 더하지 않는다.

5-3. 열 때 포커스를 받은편지함 안으로 옮기거나 Tab 순환을 가두지 않는다.

5-4. 엔진 메뉴·도구 더 보기 등 다른 팝오버의 닫기 동작은 건드리지 않는다.

5-5. 받은편지함 내용·개수·숨김 규칙(§19)은 바꾸지 않는다.

5-6. 가짜 DOM에 `stopPropagation`·기본 동작 차단을 흉내 내는 기능을 더하지 않는다. "원래 클릭 동작도 일어난다"는 리뷰의 diff 확인과 착륙 뒤 운영 관찰로 본다(0절).

## 6. Task

1. **`inbox-close` — 받은편지함을 바깥 누름과 Esc로 닫는다** (약 40줄) — 2·3·4절. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: `cmd/theora/console_project_route_test.mjs`의 받은편지함 검사 구간(797-816행 근처)에 다음을 더한다. (a) 종으로 열면 `#inbox.hidden===false`이고 종 `aria-expanded==="true"`다. (b) `.inbox-head`와 `알림 지우기` ×를 누른 뒤에도 열려 있다. (c) 받은편지함 밖 요소(예: `#content`)를 누르면 `hidden===true`이고 `aria-expanded==="false"`다. (d) 다시 열고 종을 누르면 닫힌다(문서 처리기가 다시 열지 않는다). (e) 열린 상태에서 문서 keydown `Escape`를 보내면 닫히고 `document.activeElement===$('bell')`이며 `preventDefault`가 불린다. (f) 닫힌 상태의 `Escape`는 `preventDefault`를 부르지 않고 포커스를 옮기지 않는다. 또 `cmd/theora/console_toast_test.mjs`의 설계 상담 카드 검사(243-246행)에서 (g) `$('inbox').hidden=false` 직접 설정을 `$('bell').click()`으로 바꾸고 클릭 직후 `aria-expanded==="true"`를 단언한다. 이어서 카드를 누른 뒤 `hidden===true`와 `aria-expanded==="false"`를 단언한다. 이 단언은 2407행이 `aria-expanded`를 바꾸지 않으면 실패해야 한다. 기존 받은편지함 단언은 그대로 통과한다. 변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_toast_test.mjs`, `docs/core/design/19-notify.md`. touches: `cmd/theora/console/console.js`, `docs/core/design/19-notify.md`. deps: 없음.

brief — 왜: 받은편지함은 종으로만 닫혀서 다른 곳을 누르는 사용자의 흐름을 가린다. Esc 닫기와 `aria-expanded` 동기화도 UI 원칙과 어긋난다. 무엇을: 바깥 누름·Esc·종·설계 상담 이동이 모두 한 여닫기 함수를 거쳐 `hidden`과 `aria-expanded`를 함께 바꾼다. 어떻게: 기존 `hidden` 섹션과 문서 keydown 처리기를 그대로 쓰고, 별도 click listener 하나와 Esc 분기 하나만 더한다. DESIGN §19.2도 같은 Task에서 고친다.
