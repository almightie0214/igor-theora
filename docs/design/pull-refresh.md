# 휴대폰에 당겨서 새로고침을 더한다 (pull-refresh)

홈 화면 앱에서 보고 있는 본문을 맨 위까지 올리고 아래로 당겨 놓으면, 작성 내용을 보호한 뒤 현재 주소의 화면 전체를 다시 불러온다.

## 0. 결과와 확인

- 원래 요청: “핸드폰에서 새로고침을 못해.” 사용 환경은 홈 화면 아이콘으로 실행한 앱이다.
- 사용자 결정: 메뉴 버튼 대신 맨 위에서 아래로 당기는 방식을 쓴다. 당기는 중의 표시, 짧은 당김·일반 스크롤·사진 확대의 오작동 방지, 작성 중인 글·첨부의 무통보 유실 방지를 포함하는 초안 작성에 동의했다.
- 결과: 휴대폰의 보이는 본문에서 한 손가락으로 충분히 당겼다가 놓으면 현재 URL을 유지한 `location.reload()`가 한 번 실행된다. 패널 데이터만 읽는 `refresh()`나 PC의 UI 프로세스 재시작과 다르다. 서버의 대화 생성·중지, Task 실행, 설정 언어 변경을 요청하지 않는다.
- 리뷰 전 필수: 구현자가 격리된 DOM·저장소 fixture에서 `TestConsolePullRefresh`로 정상 실행, 미실행 입력, 취소, 비동기 대기 중 탐색, 중복 실행 방지와 작성 내용 보호를 검사한다. 기존 `TestConsoleLanguage`로 공유한 보호 경계의 언어 변경 동작을 유지한다. 기존 gate가 이 검사들을 실행하므로 별도 `checks`는 비운다. 후보 revision에 묶인 gate 원문과 독립 검토가 근거다. 이 설계 대화에서는 테스트나 실제 폰 재현을 실행하지 않았다.
- 착륙 뒤 운영 관찰: 운영 세션이 새 판본 UI에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844의 라이트·다크를 확인한다. 영향 화면은 대화 본문·목록·초안, 보드, Task 상세, 설정이다. 평소 화면에는 새 띠가 없고, 당김 상태의 표시·확인 창이 본문과 주 동작을 가리지 않는지 본다.
- 실제 폰 관찰: 사용자 본인의 홈 화면 앱에서 정상 당김, 중간 위치의 스크롤, 가로 스크롤, 사진 핀치, 짧은 당김, 키보드·메뉴 열림, 글·첨부가 있는 상태의 확인 취소 및 확정 뒤 복원을 확인한다. 이는 자동 DOM 검사의 대체가 아닌 별도 사용 확인이다. **제안 담당은 사용자, 시점은 착륙 및 새 UI 반영 뒤이며, 기종·OS·브라우저 계열과 이 담당 제안은 등록 전에 확인할 미결정 항목이다.** 결과는 운영 세션이 판본·기기 정보·조작별 결과·캡처 또는 사용자의 관찰 답변을 `.theora/evidence/pull-refresh/`에 기록한다. 미실행 항목을 완료라고 보고하지 않는다.
- `defect_of`는 두지 않는다. 기존의 특정 done Task 약속 위반을 입증한 수리가 아니라 홈 화면 앱에 수동 입력 경로를 추가하는 요구다.

## 1. 현재 상태와 부족한 것

1. 전체 문서 스크롤은 `cmd/theora/console/console.css.d/02-base.css:2-3`에서 고정되어 있다. 이는 내부 패널 스크롤이라는 작업대 구조이지 삭제할 결함이 아니다. 공통 헤더에도 화면 새로고침 조작은 없다(`cmd/theora/console/index.html:49-63`). 이 구조를 유지하면서 내부 본문의 당김을 페이지 새로고침으로 연결할 입력 소유자가 필요하다. 폰에서의 원인을 실제 재현한 것은 아니다.
2. 기존 `refresh()`는 요청을 합치고 보이는 패널을 다시 읽는다(`cmd/theora/console/console.js.d/48-refresh.js:2-14,21-27`). 새 자산과 끊긴 연결까지 다시 시작하는 문서 재로딩 경로와 구분해야 한다. 언어 전환에는 `location.reload()`가 이미 있다(`cmd/theora/console/console.js.d/22-header.js:109-120`).
3. 언어 전환에는 입력 변경 검사, 확인 dialog, 설정 저장 대기와 `design.chatIdle()` 대기가 있다(`cmd/theora/console/console.js.d/22-header.js:87-120`). `leaveSettings()`는 저장 큐를 비우지만 저장 성공 자체를 보장하는 반환값은 아니다(`cmd/theora/console/console.js.d/08-route-apply.js:70-78`). 대화의 `chatIdle()`도 첨부·저장 큐가 멈추기를 기다리고 작성 여부를 반환하며 저장 성공 인증은 아니다(`cmd/theora/console/design.js.d/10-compose.js:43-59`). 새 경로에서 단순 대기만 하고 무조건 재로딩하면 유실 위험이 있다. 같은 보호 판단을 공유하되 작성값이 남으면 명시적으로 확인해야 한다.
4. 기존 우클릭 제어기는 시작 주소·노드와 입력 수명을 고정하고, 취소·이탈을 처리한다(`cmd/theora/console/console.js.d/21-mouse-gestures.js:14-18,31-48,89-97`). 주소 변경의 중앙 경계는 `cmd/theora/console/console.js.d/02-route.js:36-46`이며 탐색 시도에는 별도의 `state.navigation` 세대가 있다(`cmd/theora/console/console.js.d/08-route-apply.js:80-90,99-107`). 새 터치 제어기도 이 경계에 연결해야 이전 화면에서 시작한 당김이 다음 화면을 재로딩하지 않는다. 터치 입력을 마우스 제스처에 혼합하지 않는다.
5. 터치 배치와 viewport 측정은 이미 `cmd/theora/console/console.js.d/20-viewport.js:2-20`이 소유한다. 새 당김 표시는 같은 가시 영역과 안전 영역을 사용해야 한다. 원칙은 내부 스크롤·확대 유지·작성 보호다(`docs/core/design/18-console.md:84-86,121`). 외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다. 당김 거리의 실측 최적값은 없다. 아래의 88 CSS px는 표준의 터치 대상 44 CSS px 두 개 길이를 적용한 **설계 제안**이지 측정 결과가 아니다.
6. 화면 동작은 기존 Go 진입점에서 Node fixture를 실행하는 구조다(`cmd/theora/console_mouse_gestures_test.go:5-7`, `cmd/theora/console_browser_test.go:45-52`). 작성 저장·재열기 fixture는 `cmd/theora/console_language_test.mjs:92-134`에 있고, 공통 DOM 준비는 `cmd/theora/console_dom_fixture.mjs:1-23`에 있다. 당김 계약의 입력·취소와 재로딩 보호를 여기서 실제 이벤트로 검증할 검사가 필요하다. 새 번역 키는 기존 `base.json` 영역을 사용한다(`core/lang/en/base.json:7-12`).

## 2. 입력과 실행의 소유권

### 2.1 시작과 대상

새 `cmd/theora/console/console.js.d/21-pull-refresh.js`가 당김 입력·표시·일회 실행 수명을 소유한다. 브라우저가 전송하는 `touchstart`·`touchmove`·`touchend`·`touchcancel`을 사용한다. 네이티브 세로 스크롤이 시작되면 취소될 수 있는 Pointer Events에만 의존하거나 전역 `touch-action:none`을 적용하지 않는다.

- 기존 휴대폰 배치(689px 미만)이며 `touchLayout.matches`인 셸 본문 `#stage` 안에서만 시작한다. 설치 여부나 OS의 user-agent를 추측하지 않는다. 같은 크기의 일반 브라우저 탭에서도 같은 입력 규칙을 적용한다.
- 시작 시 한 손가락, 확대 배율 1, 문서 표시 상태여야 한다. 편집 가능한 요소가 포커스를 가진 동안, 열린 dialog·popover·받은편지함 등 다른 표면이 있는 동안은 후보를 만들지 않는다.
- 입력·버튼·링크·슬라이더·이미지·사진 뷰어·첨부·크기 조절·끌기 손잡이·contenteditable·iframe 및 비어 있지 않은 글 선택에서 시작하지 않는다. 글이나 목록의 일반 본문에서 당긴다.
- 시작점에서 `#stage`까지의 보이는 스크롤 경로를 고정한다. 실제 넘침이 없는 `overflow-y:auto/scroll` 본문도 허용한다. 안쪽 스크롤 상자가 위여도 바깥 스크롤 조상이 아래에 있으면 시작하지 않는다. 하나라도 `scrollTop>0`이면 후보가 아니다. 음수 탄성 위치는 맨 위로 취급한다. 다른 패널이나 document로 대상을 대체하지 않는다.

### 2.2 판정·취소

시작 손가락의 identifier, 좌표, 시작 노드와 스크롤 경로, 주소와 탐색 세대를 기억한다. 방향 판정은 기존 끌기와 같은 6 CSS px의 흔들림 구간을 사용한다. 세로 아래 방향이 가로보다 큰 이동으로 확정된 뒤에만 후보를 소유하고, 해당 후보의 취소 가능한 `touchmove`만 `preventDefault()`한다. 이 listener는 필요한 범위에 `passive:false`로 등록하며 후보 아닌 이벤트는 막지 않는다. 가로·위 방향으로 확정된 입력을 나중에 새로고침으로 바꾸지 않는다.

실행 준비 거리는 시작점에서 아래로 88 CSS px다. 같은 거리 미만으로 되돌아오면 다시 당김 상태가 되고, 손을 놓은 최종 이동이 준비 거리 이상일 때만 한 번 실행한다. 손을 놓기 전에는 재로딩하지 않는다. 시간·속도 기반 조건이나 타이머는 추가하지 않는다.

추가 손가락·핀치, cancel, 문서 숨김·blur, 확대·배치·viewport 변경, 주소 변경·탐색 세대 변경, 시작 노드/스크롤 경로 제거·비활성화, 스크롤 경로가 맨 위를 벗어남, 다른 표면 열림은 입력을 취소한다. 취소 뒤 남은 `touchend`로 실행하지 않고 다음 독립 입력은 정상 동작한다. 이벤트에서 재검증하고 필요한 노드 제거 관찰은 후보 수명 안에서만 유지한다. `02-route.js`의 주소 경계에서도 명시적으로 취소한다. 대기 중 탐색했다 돌아오는 경우에도 이전 실행은 버린다.

## 3. 재로딩과 작성 내용 보호

`22-header.js`의 기존 언어 전환에서 사용하는 작성 변경 검사와 확인 dialog 생성을 좁은 페이지 이탈 보호 경계로 공유한다. 언어 변경과 새로고침은 각자의 문구·후속 동작을 유지하며, 언어 변경의 기존 저장 API·실패 처리·포커스 복귀를 바꾸지 않는다. 별도 초안 저장소나 두 번째 작성값 검사를 만들지 않는다.

1. 정상 release 뒤 입력 후보를 정리하고 재로딩 진행 잠금을 건다. 대기 중의 또 다른 당김과 언어 변경이 이탈 절차를 중복 시작하지 않게 한다.
2. 원래 주소·탐색 세대·활성 여부를 기록하고 잠시 본문 편집을 잠근다. `leaveSettings()`와 `design.chatIdle()`을 기다린다. 대기 후에도 같은 화면인지 확인한다.
3. 기존 입력 비교·`settingsFormDirty()`·`state.saveDrafts`·대화 작성 여부로 아직 작성값이나 저장 실패/미저장 값이 있으면 “새로고침하면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?” 확인 dialog를 연다. 평소의 깨끗한 새로고침에는 묻지 않는다. 저장 큐 대기를 저장 성공으로 취급하지 않는다. 확인의 [취소]·Esc는 글·첨부·설정값·선택과 포커스를 그대로 남긴다. 상태 복구에는 기존 body inert 값을 사용한다.
4. 깨끗하거나 사용자가 [새로고침]을 확정했을 때만 같은 URL의 `location.reload()`를 한 번 호출한다. 대화 글·Blob의 저장과 재열기는 기존 IndexedDB 경계를 그대로 사용한다. 저장 작업은 끝난 뒤 재로딩하며 성공한 저장값이 새 화면에서 복원되는지 검사한다. 저장 실패가 삼켜지는 기존 경로를 성공으로 소개하지 않으며 남은 작성값 확인이 그 안전 경계다. 실패 시 사용자가 명시적으로 위험을 확정하지 않았다면 재로딩하지 않는다.
5. 대기·확인 중 주소/탐색 세대가 바뀌거나 문서가 숨겨지면 재로딩하지 않는다. 취소·예외에는 진행 잠금·표시·inert를 풀고 편집을 계속할 수 있게 한다. 오류는 기존 `fail` 경계를 이용한다. 자동 재시도나 성공 토스트를 추가하지 않는다.

화면 재로딩 후에는 기존 URL 기반 화면·검색·상세 출처와 이미 저장하는 작성값을 따른다. 페이지 메모리에만 있는 표 정렬·열 필터까지 새로 영속화하지 않으며 기존 새로고침 정책을 유지한다.

## 4. 표시·문서·검사

- 별도 새로고침 버튼·메뉴·상시 설명은 추가하지 않는다. 당김을 소유하는 동안에만 헤더 아래의 가시 영역에 포인터를 받지 않는 작은 상태 표시를 둔다. 헤더·본문 크기와 스크롤 위치를 이동시키지 않는다. `53-pull-refresh.css`가 이 표시만 소유한다.
- 당김은 아래 화살표와 “당겨서 새로고침”, 준비 완료는 회전 화살표와 “놓으면 새로고침”, 대기/실행은 기존 spinner와 “새로고침 중”으로 구별한다. `role=status`와 상태 전환 시의 읽기 이름을 제공하며 매 이동마다 보조기기 알림을 반복하지 않는다. 글자는 기존 작은 본문, 색은 기존 테마 토큰, 간격·안전 영역·움직임 줄이기를 따른다. 임계 거리는 입력 규칙이며 시각 크기 단언을 테스트로 만들지 않는다.
- 새 키는 `base` 영역 하나에 넣고 `en`·`ja`·`zh-Hans`·`zh-Hant`를 모두 추가한다. `ko`는 원문 키를 사용한다. 기존 언어 변경 키는 지우거나 다른 영역으로 옮기지 않는다.
- 같은 Task가 DESIGN §18.4를 현행 입력·이탈 동작과 이유로 고쳐 쓴다. UI 디자인 표준 §6에는 일시적인 당김/준비/진행 표시를, UI/UX 원칙 9·11에는 평소 재로딩에는 확인하지 않되 작성값 유실 위험에만 확인하는 예외와 기존 재로딩 맥락 경계를 명시한다. 날짜·이전 동작·Goal 문서로의 위임은 넣지 않는다.
- 새 계약 `TestConsolePullRefresh`는 실제 제공 모듈과 이벤트를 실행한다. 정상 당김→release→한 번의 reload, 임계 미달·되돌림, 중간 스크롤·안쪽/바깥 스크롤 경계·넘침 없는 본문, 가로/위 이동·다중 터치·확대·예외 대상·열린 표면, 후보 도중 노드 제거·주소 변경·취소와 다음 입력을 검사한다. 실제 DOM 기본 이벤트 소비 여부도 관찰한다. 대기 promise를 직접 풀어 설정/첨부/초안 대기 전에는 재로딩하지 않는 것, 대기 중 탐색과 중복 당김의 무동작, dirty 확인 취소·확정·오류 후 재사용을 검사한다. 글·Blob 저장 성공은 동일 저장 fixture를 새 화면에서 다시 열어 바이트와 글을 확인한다. 기존 언어 전환 검사는 보호 경계를 공유한 결과의 회귀만 담당하며 당김 본문을 두 번 실행하지 않는다.
- 필요하면 `console_language_test.mjs`의 실제 대화 저장소 준비만 `console_compose_fixture.mjs`로 분리해 두 검사가 공유한다. fixture import 자체로 다른 시나리오의 단언을 실행하지 않는다. `console_dom_fixture.mjs`에는 Touch Events의 identifier·touches/changedTouches·capture·취소 의미 등 필요한 브라우저 대역만 더하며 제품 로직은 넣지 않는다.

## 5. 제외와 미확인

- 전체 페이지 스크롤로의 전환, PC 우클릭 매핑 변경, 네이티브 앱·설치 안내·새 서버 API·service worker fetch 처리·오프라인 캐시·주기 polling은 제외한다.
- 기존 자동 자산 교체 재로딩·언어 API·전송 불확실 상태 처리 자체를 전면 개편하지 않는다. 이번 새 이탈 경로와 기존 언어 변경이 공유하는 작성 보호만 다룬다.
- 모든 모바일 OS를 실측 검증했다고 약속하지 않는다. 현재 폰의 OS·브라우저 계열과 실제 터치 결과는 미확인이다. DOM fixture는 네이티브 스크롤/핀치 및 운영 앱의 자산 반영을 입증하지 않는다.
- 예산 파일·운영 설정·DB를 바꾸지 않으며 새 표·패키지·외부 의존성을 만들지 않는다.

## 6. Task

width: tasks 1 chain 1 start 1 review-deps 0

1. **`pull-page` — 당김으로 현재 화면을 다시 불러온다** (production 약 280줄 예상) — 읽을 절: 이 Goal 설계 §0–§5, DESIGN §3·§18.2·§18.4·§14.2–§14.4, UI 디자인 표준 §3.7·§6, UI/UX 원칙 1·9–13. 부족한 것: 1–6. 새 `21-pull-refresh.js`에서 휴대폰 본문의 최상단 한 손가락 당김을 소유하고 최종 거리 88 CSS px 이상의 release에서만 현재 URL을 한 번 재로딩한다. Touch Events의 취소 가능한 후보만 소비하고 내부/바깥 스크롤·확대·입력·열린 표면·탐색·노드 제거는 설계대로 제외/취소한다. `02-route.js`의 주소 변경 경계에 취소를 연결하고, `22-header.js`의 작성 변경 검사·dialog를 언어 변경과 당김이 공유하도록 하여 설정·첨부·초안 대기 뒤 남은 작성값만 확인한다. 중복 실행과 비동기 대기 뒤의 늦은 재로딩을 막고 취소·오류에는 입력·포커스·inert를 돌려놓는다. 당김 상태만 표시하는 CSS와 base 영역 번역을 추가한다. 같은 Task에서 DESIGN §18.4와 UI 표준 §6, UI/UX 원칙 9·11을 현행 규칙으로 동기화한다. 완료 조건 검사: 새 `TestConsolePullRefresh`가 정상 release의 한 번 재로딩, 미실행/취소 입력, 다음 입력 정상화, 대기 중 탐색·중복 억제, 작성 확인 취소·확정·오류, 저장 뒤 새 화면의 글·Blob 바이트 복원을 검사한다. 기존 `TestConsoleLanguage`는 공유한 보호 경계의 언어 전환을 유지한다. 새 계약을 TESTS.md에 기록하고 기존 계약을 삭제/개명하지 않는다. 모양·px·소스 문자열을 동작 증거로 단언하지 않는다. 전체 검사는 gate가 한다. 리뷰 전 필수 `checks`: `[]`(기존 gate에 포함). 허용 경로: `cmd/theora/console/console.js.d/21-pull-refresh.js`, `cmd/theora/console/console.js.d/02-route.js`, `cmd/theora/console/console.js.d/22-header.js`, `cmd/theora/console/console.css.d/53-pull-refresh.css`, `cmd/theora/console_pull_refresh_test.go`, `cmd/theora/console_pull_refresh_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/console_compose_fixture.mjs`, `cmd/theora/console_language_test.mjs`, `core/lang/`, `docs/core/TESTS.md`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. touches: `cmd/theora/console/console.js.d/21-pull-refresh.js`, `cmd/theora/console/console.js.d/02-route.js`, `cmd/theora/console/console.js.d/22-header.js`, `cmd/theora/console/console.css.d/53-pull-refresh.css`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. deps: 없음.

brief — why: 홈 화면 앱에는 브라우저의 새로고침 조작이 없고 내부 스크롤 구조만으로 수동 재로딩을 할 수 없다. what: 본문 맨 위의 당김을 놓으면 작성 내용을 보호하고 현재 화면을 한 번 다시 불러온다. how: 셸의 Touch Events 소유자와 기존 주소·설정 flush·대화 idle·작성 확인·IndexedDB 경계를 연결한다.
