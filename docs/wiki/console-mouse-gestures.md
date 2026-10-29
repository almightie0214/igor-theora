---
description: 콘솔의 PC 우클릭 마우스 제스처 — 환경별 선호 소유자(gestures.js), 우클릭 입력 제어기, 설정 화면과 로컬 자동 저장, 지키는 경계와 확인하지 못한 것
---

# 콘솔 마우스 제스처

PC 콘솔에서 우클릭을 누른 채 움직였다 놓으면 연결한 동작(`back`·`forward`·`top`·`bottom`)을 한 번 실행하고, 설정의 `마우스 제스처` 탭에서 ON/OFF와 방향 조합을 바꾼다. 설계는 `docs/design/mouse-gestures.md`, 정본 규칙은 `docs/core/design/18-console.md`의 §18.4(선호 데이터와 우클릭 입력·실행)·§18.9(`#### 마우스 제스처`)·§18.11(경로 표)이다. 콘솔 전체 구조는 [[console-ui]]를 본다.

## 사용자 결정과 하지 않는 것

- 기본은 ON이고 `← 뒤로 / → 앞으로 / ↑ 맨 위 / ↓ 맨 아래`다. 자체 앱 창과 브라우저 모두에서 동작하며, 브라우저 내장 제스처와 충돌하면 끌 수 있도록 ON/OFF를 **앱·브라우저별로 따로** 기억한다.
- 입력칸·선택한 글·링크·이미지는 기본 메뉴를 유지하고 거기서 시작한 제스처는 실행하지 않는다.
- 실행·중지·삭제·임의 스크립트는 제공 동작이 아니다. 궤적 오버레이·성공 토스트·감도 설정·가져오기/내보내기·탭 간 실시간 병합·터치/펜 제스처·플러그인 체계도 만들지 않았다. 홈 설정·DB·서버 API에도 이 선호를 쓰지 않는다.

## 코드 구조 — 세 소유자

| 책임 | 파일 | 핵심 |
| --- | --- | --- |
| 선호 정본 | `cmd/theora/console/gestures.js` (leaf 모듈) | `actions`, `normalizeSequence`, `validatePreferences`, `createPreferences` |
| 우클릭 입력·실행 | `cmd/theora/console/console.js.d/21-mouse-gestures.js` | 오른쪽 마우스의 시작·이동·종료·취소와 메뉴 차단 |
| 설정 화면·저장 | `console.js.d/35-gesture-settings.js`, `34-settings.js`, `56-settings-save.js`, `views.js.d/45-gestures.js`, `44-settings.js` | 토글·매핑 dialog·로컬 자동 저장 |

세 소유자는 서로의 구현을 부르지 않고 **선호 인스턴스 하나**(`12-shell.js`의 `gesturePreferences = G.createPreferences({appWindow, storage:()=>localStorage})`, `appWindow` 판정 직후 한 번 생성)만 공유한다. 편집과 실행이 다른 값을 보거나 설정 화면이 자체 기본값 사본을 정본으로 삼는 일을 막기 위한 경계다. `G`는 `00-state.js`가 `/static/gestures.js`에서 import한다.

### 선호 인스턴스 (`gestures.js`)

- 저장값은 `{enabled, bindings:[{sequence, action}]}`이고 키는 `theora.gestures.app`(자체 창)·`theora.gestures.browser`이다. localStorage라서 origin·브라우저 프로필·앱/브라우저로 갈리고 프로젝트로는 나뉘지 않는다.
- 저장값이 없으면 ON과 `L→back`, `R→forward`, `U→top`, `D→bottom`이다. 유효한 빈 `bindings`는 의도한 빈 목록이라 기본값을 다시 끼우지 않는다.
- `normalizeSequence`는 공백을 지우고 소문자·화살표(`←→↑↓`)를 `L/R/U/D`로 바꾸며 연속한 같은 방향을 하나로 줄인다. `validatePreferences`는 정규화 뒤 중복·알 수 없는 동작·잘못된 자료형을 거부한다. 접두 매칭은 없고 완성된 전체 조합만 일치한다.
- 인스턴스는 `read()`(분리된 snapshot), `apply(value)`(전체 검증 뒤 메모리만 바꾸고 구독자에게 알림), `save()`(현재 유효 snapshot만 영속), `subscribe`, `readError`를 갖는다. 검증 실패는 메모리와 저장을 모두 바꾸지 않는다. 깨진 JSON·무효 저장값·저장소 접근 실패는 기본값으로 시작하되 `readError`로 알리고 저장소를 덮지 않는다.
- 저장 실패는 `save()`가 던져 호출자에게 전달하며 메모리의 OFF·매핑은 되돌리지 않는다. 그래서 **화면에 적용된 값과 재기동 뒤 남는 값이 다를 수 있고**, 호출자는 이를 저장 성공으로 표시하면 안 된다.
- 제공 동작 목록 `actions`가 허용 ID와 설정 select의 선택지 기준 하나다. 새 동작을 더하려면 이 목록과 `21-mouse-gestures.js`의 `runMouseAction` 분기를 함께 고친다.

### 우클릭 입력 제어기 (`21-mouse-gestures.js`)

- 모든 문서 리스너(pointerdown·move·up·cancel·lostpointercapture·contextmenu·auxclick·keydown)가 **capture 단계**다. 테마 샘플처럼 자손이 버블링을 막는 영역에서도 같은 입력 수명이 적용된다.
- 후보는 `pointerType==='mouse'`, `button===2`, `buttons===2`이고 선호가 ON일 때만 만든다. `mouseNativeTarget`이 예외를 시작 시점에 판정한다. 비어 있지 않은 글 선택, `input,textarea,select,[contenteditable],a[href],img,image,[role="img"]`의 자신·자손, 자체 창 `app-region: drag` 영역이다. 예외는 기본 메뉴도 막지 않고 도중에 다른 영역으로 가도 제스처로 바뀌지 않는다.
- `mouseScrollBox`가 시작점에서 안쪽부터 `overflow-y: auto|scroll`이며 실제 세로 넘침이 있는 조상을 잡는다. 없으면 `top/bottom`은 아무것도 하지 않으며 다른 패널이나 document로 대체하지 않는다.
- `sampleMouse`는 직전 인정점에서 6 CSS px 미만이면 방향을 만들지 않고, 두 축이 같은 대각선은 확정을 미루며, 더 큰 축의 부호로 `L/R/U/D`를 정하고 연속 같은 방향은 합친다. 6px는 `44-drag.js`의 왼쪽 끌기 기준을 재사용한 초기 값이며 사용성 측정 결과가 아니다.
- 놓을 때(`pointerup`, `button===2`·`buttons===0`) 마지막 좌표를 표본에 넣고 `bindings`에서 전체 조합을 찾아 한 번 실행한다. `back/forward`는 `leaveSettings()`(진행 중인 설정 저장 flush) 뒤 `epoch`와 `mouseCandidateValid`를 다시 확인하고 `history.back/forward`를 부른다. 이후는 기존 popstate 처리가 맡는다. `top/bottom`은 잡은 영역의 `scrollTop`만 바꾸며 실제 scroll 이벤트가 대화 읽기 위치·로그 추적의 기존 소유자에게 반영한다. 별도 스크롤 상태를 만들지 않는다.
- 취소: Esc·ContextMenu·F10 키, pointercancel, capture 상실, blur, 문서 숨김, popstate·hashchange, 주소 변경(`02-route.js`의 `address()`가 `cancelMouseGesture` 호출), 선호 변경(구독자 `resetMouseInput`), 시작 대상·스크롤 영역 제거(`MutationObserver`), `state.navigation` 변경이다. 취소는 capture와 후보 참조를 모두 정리하고 다음 우클릭·왼쪽 클릭에 영향을 주지 않는다.
- 메뉴 소비는 우클릭 한 번의 수명 `mouseTail`(`menu`·`aux` 플래그)이 소유한다. 후보를 만든 pointerdown이 만들고 다음 pointerdown(또는 reset)이 지운다. 그래서 contextmenu가 pointerup 앞이나 뒤에 와도 같은 수명에서 한 번 막고 전역 플래그·타이머로 다음 우클릭을 삼키지 않는다. 이동 없는 단순 우클릭도 후보이므로 메뉴를 막는다. 키보드 메뉴와 터치·펜은 소비하지 않는다.
- 대상은 콘솔 셸 문서이며 `/visual`·iframe 내부·OS 제목줄은 범위 밖이다.

### 설정 화면과 로컬 자동 저장

- `/settings/gestures`는 서버가 shell로 내고(`cmd/theora/console_settings_http.go`의 `consoleSettingsRoutes`, `shell: true`) SPA에서는 `08-route-apply.js`의 settings `paths`와 `views.js.d/44-settings.js`의 `settingsMenus`가 같은 탭 키를 쓴다. 테마처럼 서버 설정 조회·저장 POST 없이 클라이언트 선호만으로 열린다(`32-view.js`의 `settingsScreen`과 `34-settings.js`의 `paintSettings`가 `/api/settings`를 읽지 않고 `V.settings({gestures: gesturePreferences.read()}, 'gestures')`를 그린다). 같은 탭의 본문이 이미 있으면 다시 그리지 않아 늦은 설정 응답·SSE·폭 변화가 편집 중인 본문을 덮지 않는다. `readError`는 `제스처 설정을 읽지 못해 기본값을 사용합니다.`로 표시된다.
- `views.js.d/45-gestures.js`가 순수 표현이다: 토글(`aria-pressed`)·설명·매핑 행(정규화된 화살표 표기)·추가/편집/삭제 버튼과 dialog 폼(`gestureForm`).
- `35-gesture-settings.js`의 `onAction`들이 동작을 맡는다. 토글과 매핑 확정·삭제는 `applyGestureSettings`로 `gesturePreferences.apply`(메모리 즉시 적용)한 뒤 `autosave('gestures')`한다. 매핑 추가·편집은 native dialog에서 조합과 동작을 한 쌍으로 확정하며 `G.normalizeSequence`로 형식을, 같은 정규형의 중복을 검사해 입력 옆(`#gesture-error`, `aria-invalid`)에 오류를 두고 확정하지 않는다. 취소·닫기·탭 이동(`applyRoute`의 `$('gesture-dialog')?.close()`)은 미확정 쌍을 반영하지 않는다. 닫으면 연 버튼 또는 살아 있는 추가 버튼으로 포커스를 돌린다. 삭제는 대상을 보이는 확인 dialog를 거치며 삭제한 기본 매핑은 읽을 때 되살아나지 않는다.
- 저장은 기존 설정 자동 저장 큐를 쓰되 종류 `'gestures'`가 서버 POST 대신 `saveGestureSettings`(→ `gesturePreferences.save()`)를 부른다(`56-settings-save.js`의 `autosave`·`sendSettings`·`settingsPayload`). 마지막 유효 변경 뒤 500ms, 화면 이동 전에는 `leaveSettings()`가 큐를 비운다. 실패하면 `현재 화면에만 적용됨. 저장하지 못했습니다.`와 다시 시도를 보이며, 재시도는 예전 snapshot이 아니라 현재 메모리 값을 저장한다. 서버 409로 설정 초안을 지우는 분기는 `'gestures'` 키를 건드리지 않는다.
- 새 화면 글자는 `core/lang/<code>/settings.json`(영역 `settings`)에 있다.

## 지켜야 할 의존

- 이 기능은 기존 소유자에 **연결**할 뿐 대체하지 않는다. history·popstate와 설정 flush(`navigate`·`leaveSettings`), 목록 위치 기억(`02-route.js`), 대화 읽기 위치(scroll 이벤트 소유자)를 그대로 쓴다.
- 번들 순서: `console.js.d/`는 이름순으로 이어 붙으므로(`21-…` 제어기, `35-…` 설정) 선호 인스턴스는 `12-shell.js`에서 먼저 만들어져야 한다.
- 테마 샘플 등 다른 컴포넌트의 전파 차단을 고치지 않고, 입력 쪽을 capture로 바꿔 대응했다([[review-lessons]]의 L16228.0·L16228.1).

## 검증과 확인하지 못한 것

계약 테스트는 각자 하나의 `.mjs` runner를 Go 테스트가 실행하는 구조다. `TestConsoleGesturePreferences`(`cmd/theora/console_gesture_preferences_test.go`·`.mjs`)는 실제 `gestures.js`와 셸 인스턴스의 기본값·정규화·저장 후 새 인스턴스·환경 분리·깨진 읽기·저장 실패를, `TestConsoleMouseGestures`(`console_mouse_gestures_test.*`)는 실제 이벤트의 history/스크롤 결과, 메뉴 소비·취소, 실제 테마 샘플·설계 대화 읽기 위치·첨부 미리보기·사진 뷰어 경로를, `TestConsoleGestureSettings`(`console_gesture_settings_test.*`)는 직접 GET 진입과 실제 설정 조작·재방문·저장 실패와 재시도·늦은 설정 응답 중 편집 보존을 단언한다. 계약 문장은 `docs/core/TESTS.md`의 ConsoleGesturePreferences·LanguageSettings 등에 있다. 외형·px 단언으로 동작을 대신하지 않는다.

설계상 착륙 뒤 운영자가 확인할 몫이며 이 위키는 결과를 확인하지 못했다: 실제 마우스의 메뉴 발생 순서, 자체 WebView2 창과 일반 브라우저 차이, 내장 제스처를 쓰는 브라우저에서 OFF 후 기존 동작, 예외 메뉴의 복사·붙여넣기, 터치 길게 누르기, 1440×900·1024×768·390×844 라이트·다크 캡처(`.theora/evidence/mouse-gestures/`).
