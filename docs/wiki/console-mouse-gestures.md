---
description: 콘솔 PC 마우스 제스처의 선호 저장, 공통 인식기, 등록 편집기, 실행 예고와 안전한 동작 위임
---

# 콘솔 마우스 제스처

PC 콘솔에서 우클릭을 누른 채 그린 방향 조합을 설정의 기능에 연결한다. 실제 드래그에서는 궤적과 놓았을 때의 기능을 보여 주고, 설정에서는 같은 인식기로 그려 매핑을 편집한다. 설계의 이유와 범위는 `docs/design/gesture-workbench.md`, 현행 규칙은 `docs/core/design/18-console.md` §18.4·§18.9에 있다. 전체 화면 구조는 [[console-ui]], 공통 이탈 보호는 [[console-pull-refresh]]를 본다.

## 선호와 제공 기능

`cmd/theora/console/gestures.js`의 `createPreferences`는 `{enabled, bindings:[{sequence,action}]}`을 localStorage의 `theora.gestures.app` 또는 `theora.gestures.browser`에 저장한다. origin·브라우저 프로필과 앱/브라우저별로 분리되며 프로젝트별 서버 설정이나 DB는 아니다. `12-shell.js`가 선호 인스턴스 하나를 만들고 설정과 실행이 공유한다.

기본값은 ON과 `L→back`, `R→forward`, `U→top`, `D→bottom` 네 쌍이다. 제공 ID는 이 네 개와 `reload`, `new-chat`, `tasks`, `done`, `usage`, `settings`까지 열 개지만 추가 기능에 기본 조합을 자동으로 만들지 않는다. `actions`가 검증과 선택지의 기준이며 `views.js.d/45-gestures.js`의 `gestureActionNames`가 설정과 실행 예고의 이름을 공유한다. 유효한 빈 목록은 그대로 유지한다.

`normalizeSequence`는 공백을 제거하고 소문자·화살표를 `L/R/U/D`로 바꾼 뒤 연속 중복 방향을 합친다. 전체 조합만 일치하며 접두 매칭은 없다. `validatePreferences`는 중복 정규형·알 수 없는 기능·잘못된 자료형을 거부한다. `read()`는 분리된 snapshot을 주고 `apply()`는 검증 후 메모리를 바꿔 구독자에게 알리며 `save()`는 현재 값을 영속한다. 잘못된 저장값이나 읽기 실패는 기본값과 `readError`로 시작하되 원본을 덮지 않는다. 저장 실패는 메모리의 적용을 되돌리지 않으므로 재시작 뒤 값은 다를 수 있다.

## 하나의 입력 수명과 실행 예고

`gestures.js`의 DOM 없는 `startStroke`·`sampleStroke`를 등록과 실행이 함께 쓴다. 직전 인정점에서 6 CSS px 미만이나 두 축이 같은 대각선은 방향 확정을 미루고, 큰 축의 방향을 누적하며 연속 중복은 합친다. release 좌표도 표본에 넣는다. 이 기준은 기존 끌기 기준이지 사용성 측정 결과가 아니다. 실제 좌표 경로는 입력 수명에만 있고 선호에 저장되지 않는다.

`console.js.d/21-mouse-gestures.js`는 문서 capture 단계에서 포인터·메뉴·취소를 소유한다. 일반 모드는 ON인 마우스 오른쪽 버튼만 받고, 선택된 글·입력 요소·링크·이미지·앱 끌기 영역과 열린 편집 표면은 제외한다. 시작점에서 실제 세로 넘침이 있는 가장 안쪽 스크롤 조상을 고정한다. 없으면 `top`·`bottom`은 실행하지 않는다. 터치·펜·키보드 메뉴와 `/visual`·iframe 내부는 대상이 아니다.

인정된 방향이 생기면 실제 좌표의 SVG 선과 화살표, 전체 조합에 연결된 기능 또는 연결 없음·스크롤 대상 없음을 표시한다. `mouseAction`이 예고와 release의 매핑 및 실행 가능성을 함께 판정한다. `console.css.d/59-gestures.css`의 표시에는 `pointer-events:none`이 적용되고 종료·취소 즉시 제거된다. 목록의 `gestureShape`는 실제 궤적이 아니라 정규 방향으로 만든 도형이다.

설정의 `openMouseRecording(target, callbacks)`은 같은 제어기를 등록 모드로 전환한다. 대상 안 우클릭만 수집하며 OFF에서도 가능하고 등록 중 일반 기능은 실행하지 않는다. 대상 밖의 우클릭은 등록하지 않는다. 해제 함수는 dialog 수명에 묶이고 반복 호출해도 안전하다. Esc는 진행 중 등록 드래그만 취소하며 대기 중에는 dialog의 일반 취소에 맡긴다. blur·숨김·capture 상실·주소/탐색 변경·선호 변경·대상 제거 등에서 후보와 표시를 정리한다. `mouseTail`은 해당 우클릭의 contextmenu·auxclick 소비를 소유해 다음 입력까지 전역 타이머로 차단하지 않는다. 단순 우클릭도 일반 후보라 메뉴를 소비한다.

## 동작 위임과 이탈 보호

`console.js.d/21-gesture-actions.js`의 `runMouseAction`은 알려진 ID만 명시적으로 처리한다. back/forward는 `leaveSettings()` 뒤 입력 세대와 후보를 재확인하고 history를 호출한다. top/bottom은 시작 때 잡은 스크롤 영역만 바꾸며 기존 scroll 이벤트 소유자가 읽기 위치를 관리한다. tasks/done은 `listPath`와 `navigate`, usage/settings는 `navigate`를 사용한다. new-chat은 `state.source || state.project`를 출처로 빈 `/design` 화면을 열며 메시지를 보내거나 대화 행을 미리 만들지 않는다. `08-route-apply.js`가 일반 탐색과 설정 flush를 소유한다.

reload는 `reloadFromMouse`가 `leavePage`에 위임해 설정 저장과 대화 작성값을 기다리고 필요한 경우 확인한 뒤 현재 URL을 재로딩한다. 실행 취소는 `AbortSignal`, 같은 화면 판정은 주소·`state.navigation`·문서 표시 여부가 각각 맡는다. 이 둘을 `mouseEpoch` 하나로 결합하면 Esc나 선호 적용으로 실행을 취소할 때 같은 화면의 포커스·선택 복원도 막힌다. `22-header.js`의 `leavePage`는 실행 조건에는 signal을 포함하지만 `finally`의 복원에는 별도의 화면 판정을 쓴다. 관련 교훈은 [[review-lessons]]를 본다.

## 설정 편집과 저장

`/settings/gestures`는 `32-view.js`와 `34-settings.js`에서 클라이언트 선호만으로 그린다. 기존 본문이 있으면 재그리지 않아 늦은 응답 등이 열린 편집을 덮지 않는다. `views.js.d/45-gestures.js`는 모양·방향·기능·편집/삭제 목록과 native dialog 폼을 만들고, `console.js.d/35-gesture-settings.js`가 조작을 맡는다.

추가/편집 창의 전용 영역에서 우클릭으로 그리거나 방향 버튼·마지막 방향 지우기·다시 그리기를 쓴다. 진행 중 드래그가 취소되면 직전 완료 조합을 유지한다. 빈 조합, 다른 매핑과의 정규형 중복, 미선택·무효 기능은 필드 오류로 거부하며 중복에는 기존 기능 이름을 표시한다. 자신의 기존 조합은 편집할 수 있다. 확정 전 값은 정본에 반영하지 않으며 취소·닫기·탭 이동은 편집을 버리고 포커스를 가능한 연 버튼 또는 추가 버튼으로 돌린다. 삭제는 확인 dialog를 거친다.

토글·유효한 확정·삭제는 `applyGestureSettings`에서 즉시 적용한 뒤 `autosave('gestures')`한다. `56-settings-save.js`의 큐는 500ms 뒤 로컬 `saveGestureSettings`를 부르고, 이동 전 `leaveSettings()`가 큐를 비운다. 실패는 현재 화면에만 적용됨을 알리고 재시도는 현재 메모리 값을 저장한다. 서버 409 처리도 제스처 초안을 별도로 보존한다. 문구는 `core/lang/<code>/settings.json`에 있다.

## 범위와 확인

작업 시작·중지·삭제, 임의 URL·명령·스크립트, 감도 설정, 가져오기/내보내기, 탭 간 실시간 병합, 터치/펜 제스처는 제공하지 않는다. 브라우저 내장 제스처 자체를 제어하지 않으며 충돌 시 선호를 끌 수 있다.

`cmd/theora/console/console_gesture_preferences_test.mjs`, `cmd/theora/console/console_mouse_gestures_test.mjs`, `cmd/theora/console_gesture_settings_test.mjs`(저장 흐름은 Go 값을 쓰므로 `cmd/theora`에 남았다)는 각각 선호, 실제 이벤트·등록/실행·취소와 reload, 편집·저장 흐름을 다룬다. 이번 위키 작업에서 테스트를 실행하지 않았다. 설계가 요구한 실제 장치의 등록·실행·취소·OFF 및 화면 관찰 결과는 확인하지 못했다. 자동 fixture를 실제 장치 관찰로 간주하지 않으며 사용자의 환경 정보 비공개 결정을 유지한다.
