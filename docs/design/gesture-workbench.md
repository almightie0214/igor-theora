# 마우스 제스처 설정과 실행 표시를 다듬는다 (gesture-workbench)

사용자는 설정에서 우클릭 드래그로 조합을 그려 Theora 기능에 연결하고, 실제 사용 중 궤적과 놓으면 실행될 기능을 확인한다.

## 0. 결과와 확인

### 원래 요청과 결정
- 사용자는 마우스 제스처 설정이 제대로 조작되지 않고 새 조합에 새 기능을 연결할 수 없으며 디자인도 좋지 않다고 보고했다. 첨부 화면은 라벨·입력·선택이 붙은 매핑 추가 창이다.
- Theora 내부 기능을 목록에서 골라 연결한다. 화면 이동·새로고침·새 대화까지만 제공하며 작업 시작·중지, 임의 URL·PC 명령·스크립트는 제외한다.
- 실제 우클릭 드래그 중 궤적과 현재 놓으면 실행될 기능을 보인다. 설정 페이지·추가/편집 창·실행 중 안내의 모양을 콘솔 기준에 맞춰 통일한다.
- 조합 추가의 주 입력은 전용 영역에서의 우클릭 드래그다. 방향 문자열을 알아야만 등록할 수 있는 흐름을 없앤다.

### 관찰 가능한 완료 상태
설정에서 켜기/끄기와 기존 매핑 편집·삭제가 작동한다. 새 조합을 그려 기능을 골라 확정하면 목록과 실행이 같은 값을 쓰며 재방문·새 콘솔에서도 유지된다. 등록용 드래그는 연결된 기능을 실행하지 않는다. 실제 실행 드래그는 궤적과 정확한 전체 조합에 대한 기능을 미리 보이고 정상 release에서 한 번만 실행한다. 취소·미등록 조합은 실행하지 않는다.

### 확인 시점과 근거
- **리뷰 전 필수 / 구현자·후보 gate / 격리된 Node DOM·HTTP·localStorage fixture:** 기존 `TestConsoleGesturePreferences`, `TestConsoleMouseGestures`, `TestConsoleGestureSettings`의 소유 시나리오를 확장한다. 그리기 입력과 실제 실행의 인식 일치, 기본 네 매핑 보존, 기능별 실제 이동/재로딩, 중복·취소·저장 실패·재열기·OFF 편집·기본 메뉴 예외를 단언한다. 같은 조작은 한 소유 시나리오에서만 검사한다. 결과는 후보 revision에 묶인 gate 원문과 제출 summary로 검토자에게 전달한다. 전체 검사는 gate가 한다. 추가 `checks`는 모두 `[]`이며 이미 gate가 맡는 Go 검사를 중복 등록하지 않는다.
- **착륙 뒤 운영 관찰 / 운영 세션 / 새 UI 판본의 격리 fixture:** [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844, 라이트·다크에서 설정 목록·추가/편집 창·드래그 안내를 캡처하고 겹침·넘침·대비·일관성을 확인한다. `.theora/evidence/gesture-workbench/`에 revision·환경·확인/미확인 항목·이미지를 남겨 사용자에게 전달한다.
- **착륙 뒤 실제 장치 관찰 / 사용자 직접 확인으로 확정 / 환경 정보 비공개:** 사용자 입력 227·228에 따라 새 UI 착륙 뒤 사용자가 실제 우클릭 그리기→등록→실행 예고→실행, 취소, OFF와 기본 메뉴를 직접 확인한다. 자체 앱 관찰 여부와 브라우저명 등 환경 정보는 제공하지 않겠다는 사용자 결정을 유지하며, 구현자·검토자가 그 정보를 다시 요구하지 않는다. 사용자가 전달하는 결과·영상·문제는 해당 Task/Goal 대화에서 받되 정보 제공 자체를 구현·병합의 선행으로 만들지 않는다. 자동 fixture 통과를 실제 장치 확인 완료로 보고하지 않는다. 이 결정은 이 Goal의 모든 Task에 공통 적용한다.
- 이 초안 작성 중 테스트나 실제 브라우저 재현은 실행하지 않았다. 사용자가 보고한 기존 조작 불능의 실행 환경 원인은 아직 확인되지 않았다. 기존 Goal의 약속 위반을 단정하지 않으므로 `defect_of`는 지정하지 않는다.

## 1. 현재 부족한 것

1. **기능 목록과 기본값 생성이 네 동작에 묶여 있다.** `cmd/theora/console/gestures.js:1`은 네 ID만 허용하고 `:27`은 그 배열 전체를 `LRUD` 인덱스와 묶어 기본값으로 만든다. 기능 확장 시 이 결합을 먼저 제거해야 새 기능이 잘못된 기본 조합을 만들지 않는다. 검증·분리 snapshot·환경별 영속 소유권(`:10–40`)은 재사용한다. 담당: gesture-actions.
2. **궤적과 실행 예고가 없다.** `cmd/theora/console/console.js.d/21-mouse-gestures.js:34–39,65–76`은 방향만 누적하고 release에서 동작을 찾는다. `:41–48`의 실행 분기는 뒤로/앞으로 외에는 모두 스크롤로 취급하므로 새 기능을 안전하게 구별할 실행 경계도 필요하다. 담당: gesture-feedback, gesture-actions.
3. **등록용 입력 수명이 없다.** `cmd/theora/console/console.js.d/21-mouse-gestures.js:51–64`는 선호 ON의 일반 드래그만 받아 실행 후보를 만든다. 설정에서 그리는 입력을 별도로 추가하면 같은 우클릭을 전역 실행기가 함께 소비할 수 있다. `:20–29,78–97`의 예외·메뉴 수명·취소를 살리면서 실행/등록을 한 소유자가 배타적으로 분기해야 한다. 담당: gesture-feedback.
4. **설정은 문자열 폼과 단순 행이다.** `cmd/theora/console/views.js.d/45-gestures.js:3–10`에는 모양 미리보기·그리기 영역이 없고, `cmd/theora/console/console.js.d/35-gesture-settings.js:33–37`은 text input을 읽는다. 첨부 화면과 함께 외형 개선 근거는 있지만 이것만으로 모든 조작 불능의 원인을 확정할 수 없다. 실제 이벤트 경로로 재현하고 확인된 원인은 소유 위치 및 같은 원인의 형제 경로에서 고친다. 담당: gesture-editor.
5. **새 UI는 기존 안전 경계를 유지해야 한다.** `cmd/theora/console/console.js.d/35-gesture-settings.js:1–13,23–40`에 적용·자동 저장·중복 거부·포커스 반환이 있고, `cmd/theora/console_gesture_settings_test.mjs:66–110`에 실패 후 최신값 재시도·재열기·늦은 응답 중 편집 보존 시나리오가 있다. 이를 그리기 입력으로 바꿔도 보존해야 한다. 담당: gesture-editor.
6. **새로고침과 탐색은 기존 소유자를 써야 한다.** `cmd/theora/console/console.js.d/22-header.js:112–135`의 `leavePage`는 설정·첨부·대화 작성값 대기와 이탈 확인을 소유한다. `cmd/theora/console/console.js.d/21-pull-refresh.js:49–54`는 현재 URL 재로딩의 기존 사용례이고, `cmd/theora/console/console.js.d/08-route-apply.js:77–89`는 SPA 탐색이다. `cmd/theora/console/design.js.d/00-templates.js:29`는 새 대화 주소의 출처 표현이다. 별도 재로딩/라우터/대화 생성 경로를 만들 필요가 없다. 담당: gesture-actions.

## 2. 화면과 사용 흐름

외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md)의 §2·§3·§5, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 원칙 3·5·7–10·14를 따른다. 본 Goal은 두 기준을 바꾸지 않는다.

### 설정 페이지
- 기존 설정 메뉴와 본문 틀 안에서 기능 제목·전원 아이콘 토글·짧은 환경 설명을 먼저 둔다. 읽기 오류와 저장 실패는 해당 영역에 남긴다.
- 매핑은 카드가 아닌 정렬된 한 줄 목록이다. 열은 `모양 / 방향 조합 / 기능 / 편집·삭제`이며 모양은 정규 조합의 작은 선 그림, 방향은 화살표, 기능은 이름으로 함께 읽힌다. 빈 목록에는 추가할 길을 둔다. 추가 버튼은 목록 제목 옆에 둔다.
- 기존 콘솔 밀도·글꼴·4px 간격 체계·테마 토큰을 사용한다. 라벨과 입력을 같은 줄에 붙이지 않고 필드를 위아래로 분리한다. 좁은 화면에서 목록 자체의 넘침과 기능 전문 읽는 길을 제공하며 페이지 전체 가로 넘침이나 버튼 겹침을 만들지 않는다.

### 추가·편집 창
1. 기존 native dialog 틀 안에 `제스처 그리기` 영역, 인식한 화살표와 정규 모양, `기능` 선택을 차례로 둔다. 추가는 비어 있고 편집은 기존 조합·기능으로 시작한다.
2. 전용 영역 안에서 오른쪽 마우스만 누른 채 그린다. 실제 궤적과 인식한 조합을 함께 갱신하고 정상 release에서 편집 중 조합만 바꾼다. 다시 그리면 새 시도로 대체하며 `다시 그리기`로 비울 수 있다. 미완료 드래그의 취소는 그 직전 완료된 편집 조합을 유지한다.
3. OFF여도 그리기는 가능하다. 이 창이 열린 동안 전역 제스처 실행은 정지하고 전용 영역 밖의 우클릭은 등록하지 않는다. 등록 입력으로 뒤로 이동·재로딩·새 대화 등 어떤 연결 기능도 실행하지 않는다.
4. 접근성을 위해 방향 버튼 `← / → / ↑ / ↓`, 마지막 방향 지우기와 초기화를 제공한다. 마우스 없이 같은 정규 조합을 만들 수 있으나 주 흐름은 우클릭 그리기이며 방향 문자열 직접 입력은 요구하지 않는다. 버튼과 그리기는 같은 편집값을 바꾼다.
5. 기능을 골라 `[취소] [확정]`으로 한 쌍을 확정한다. 빈 조합·중복·알 수 없는 기능은 오류를 해당 필드 옆에 남기고 정본과 저장값을 바꾸지 않는다. 중복에는 기존 연결 기능을 함께 알리며 몰래 교체하거나 자동 덮어쓰지 않는다. 자기 조합을 유지한 편집은 중복이 아니다.
6. 닫기·취소·다른 탭 이동은 미확정 쌍을 버리고 리스너·capture·표시를 정리한다. 열린 창은 SSE·늦은 설정 응답·viewport 변화로 초기화되지 않는다. 드래그 중 Esc는 그 드래그만 취소하고, 드래그가 없을 때 Esc는 기존 dialog 취소를 따른다. 포커스는 기존 연 버튼 또는 살아 있는 추가 버튼으로 돌아간다.

### 실제 드래그 표시
- 인정된 이동이 생기면 입력을 받지 않는 SVG 궤적과 작은 안내를 띄운다. 별도 상시 띠나 성공 토스트는 없다. 궤적은 실제 포인터 경로, 목록의 모양은 정규 조합 도형으로 역할을 구분한다.
- 안내는 인식한 화살표와 `놓으면: {기능}`을 보인다. 완성된 전체 조합이 없으면 `연결된 기능 없음`, 스크롤 대상이 없는 top/bottom이면 대상 없음으로 실행 불가를 알린다. 접두 조합만으로 다른 기능을 예고하거나 실행하지 않는다.
- 안내는 시작 때 고정한 입력 대상·현재 정규 조합·정본 매핑에서 계산하고 release도 같은 해석을 사용한다. 안내 위치는 가시 화면 안에 제한하며 내용·헤더·스크롤 배치를 밀지 않는다. 포인터를 가리거나 가로채지 않는다. 임의 fade 타이머 없이 release/취소에 즉시 정리한다.
- 실제 드래그 시작을 제외한 입력칸·선택 글·링크·이미지·앱 끌기 영역의 기본 메뉴, 터치·펜·키보드 메뉴, OFF 동작은 유지한다. 단순 우클릭의 현재 메뉴 정책을 별도로 바꾸지 않는다.

## 3. 입력·기능·저장 소유권

### 하나의 인식기와 하나의 포인터 소유자
- `gestures.js`에 DOM 없는 stroke 시작·표본 누적 함수를 두어 `sampleMouse`의 방향 규칙을 소유하게 한다. 기존 6 CSS px·큰 축·동일 대각선 대기·같은 방향 병합·release 좌표 반영을 그대로 사용한다. 새 감도·시간·속도·조합 길이 상한을 발명하지 않는다.
- `21-mouse-gestures.js`가 문서 capture 단계의 입력 수명·메뉴 소비·취소·실행/등록 분기를 계속 소유한다. `openMouseRecording(target, callbacks)`는 등록 대상과 진행/완료/취소 통지를 설정하고 해제 함수를 반환하는 좁은 계약이다. 등록 대상은 하나이며 해제는 반복해도 안전하고, 정리 뒤 callback이나 동작이 실행되지 않는다. 설정 화면은 별도의 전역 포인터 실행기를 만들지 않는다.
- 등록 모드에서는 해당 대상에서 시작한 우클릭만 수집하고 ON/OFF와 무관하게 동작한다. runtime overlay 대신 대상 안의 미리보기를 callbacks로 갱신한다. 일반 모드에서는 선호 ON·기존 예외 조건을 따른다. 표시가 추가한 DOM 때문에 자기 입력이 취소되지 않도록 대상 제거 판정과 표시 수명을 분리한다.
- 주소/탐색 세대 변경, 선호 변경, blur·숨김·capture 상실·다른 버튼·대상 제거는 관련 입력·표시를 정리한다. 설정 기록 세션의 해제는 dialog 수명이 소유한다. 전역 메뉴 차단이나 임의 타이머를 추가하지 않는다.

### 제공 기능과 실행
기능 ID는 `back`, `forward`, `top`, `bottom`, `reload`, `new-chat`, `tasks`, `done`, `usage`, `settings`로 한다. 표시는 뒤로·앞으로·맨 위·맨 아래·새로고침·새 대화·Task 보드·작업 이력·사용량·설정이다. 새 기본 바인딩은 만들지 않고 기존 기본 네 쌍을 명시적으로 유지한다. 유효한 기존 저장값과 빈 bindings도 그대로 읽는다.

- `gestures.js`의 제공 ID 목록 하나가 검증·선택지 기준이며 화면의 기능 이름 조회도 설정과 실행 예고가 공유한다.
- `21-gesture-actions.js`를 새로 만들어 실행 분기를 소유한다. `21-mouse-gestures.js`는 해석한 동작을 한 번 위임한다. 명시한 ID만 분기하며 알 수 없는 ID를 스크롤 등으로 대체하지 않는다.
- back/forward와 top/bottom은 기존 history·시작 세로 스크롤 영역 소유권을 유지한다. settings flush 뒤 취소/주소/세대를 재확인하는 기존 안전 조건을 보존한다.
- reload는 `leavePage`의 설정·첨부·대화 대기와 남은 작성값 확인을 사용한 뒤 같은 URL의 `location.reload()`를 한 번 호출한다. 중복 요청은 기존 이탈 잠금을 사용하며 취소·주소/세대 변경·숨김·오류면 실행하지 않는다. 대기 종료를 저장 성공으로 간주하지 않는다.
- tasks/done은 기존 목록 주소 구성과 `navigate`, usage/settings도 기존 `navigate`를 사용한다. 새 대화는 현재 화면에서 고른 출처가 있으면 그 출처의 기존 빈 대화 주소(`/design?source=…`)를 열고, 없으면 기존 기본 선택 흐름을 따른다. 그리기만으로 메시지를 보내거나 대화 DB 행을 먼저 만들지 않는다. 대화의 작성값은 기존 모듈의 보관 경로를 유지한다.
- 열린 dialog·popover 같은 다른 편집 표면에서 일반 실행을 새로 시작하지 않도록 입력 경계에서 판정한다. 등록 창은 전용 모드로만 받는다. 기능 선택에 표시되는 것과 실제 실행 가능한 목록이 갈라지지 않는다.

### 선호와 화면
저장 형식 `{enabled,bindings:[{sequence,action}]}`과 `theora.gestures.app`/`theora.gestures.browser`는 유지한다. 실제 raw 궤적은 입력 수명에만 두고 저장하지 않는다. 토글·유효한 쌍 확정·삭제만 기존 `apply`→500ms 자동 저장 큐를 사용한다. 실패 시 현재 값 유지·현재 화면에만 적용됨·최신값 재시도·이동 flush를 보존한다. 서버 API·DB·홈 설정을 추가하지 않는다.

표현은 기존 `views.js.d/45-gestures.js`, 편집과 저장 연결은 `35-gesture-settings.js`, 스타일은 새 `console.css.d/59-gestures.css`에 둔다. 모양·안내는 기존 아이콘/tooltip/popover/입력 부품의 같은 역할 토큰을 재사용하고 다른 기능의 전용 색을 빌려 쓰지 않는다. 부품별 독립 팔레트나 새 테마 체계를 만들지 않는다. 새·변경 문구의 영역은 `settings`이며 `core/lang/en/settings.json`, `ja/settings.json`, `zh-Hans/settings.json`, `zh-Hant/settings.json`을 함께 반영한다. `ko` 표는 수정하지 않는다.

현행 규칙은 동작 변경 Task가 `docs/core/design/18-console.md`의 §18.4(선호·입력·실행·이탈 보호)와 §18.9의 마우스 제스처 문단을 각 담당 동작에 맞게 제자리에서 고친다. 계약 목록은 `docs/core/TESTS.md`를 갱신한다. DESIGN에 이 Goal 문서로의 포인터나 변경 이력을 넣지 않는다.

## 4. 제외와 유의점

- 작업 시작·중지·삭제·결제·임의 코드·URL/명령 사용자 정의, 플러그인, 새 역할·도구·서버 API·DB는 제외한다.
- 터치/펜 제스처, 자유 곡선 분류·대각선 방향 확장·원 인식, 감도 설정, 가져오기/내보내기, 탭 간 실시간 동기화, 브라우저 내장 제스처 자체 제어는 제외한다. 곡선도 기존 직교 방향 조합으로 인식한다.
- 콘솔 전체나 다른 설정 탭 재디자인, 예산 체계 변경, 운영 DB·운영 설정·사용자 브라우저 저장값 변경은 하지 않는다.
- 실제 조작 불능을 source만으로 해결했다고 쓰지 않는다. 구현자는 실제 shipped 모듈의 토글·추가·편집·확정·삭제 이벤트를 재현하며, 발견한 결함은 깨진 가정과 같은 원인의 경로를 묶어 소유 지점에서 수정한다. 원인이 운영 판본·환경에만 남으면 관찰 근거와 미확인을 명시한다.

## 5. Task

width: tasks 3 chain 2 start 2 review-deps 0

1. **`gesture-feedback` — 제스처 궤적과 실행 예고를 표시한다** (production 약 280줄) — 읽을 절: 이 설계 §0–4, DESIGN §3·§18.4·§18.9·§14.2–14.3. 부족한 것: 2의 표시, 3. 내용: `gestures.js`의 DOM 없는 동일 인식기와 `openMouseRecording(target, callbacks)`/해제 계약을 만들고 전역 capture 입력에서 실행·등록을 배타적으로 나눈다. 실제 드래그의 궤적·전체 조합 예고·미등록/대상 없음 표시와 취소 정리를 구현한다. `45-gestures.js`에 공유 기능 이름 조회를 노출하되 기본 네 기능으로도 동작하게 한다. 기존 예외·메뉴 수명을 유지한다. DESIGN §18.4의 입력·표시·등록 입력 경계를 제자리 수정한다. 완료 조건 검사: `TestConsoleMouseGestures`에서 같은 표본의 실행/등록 인식 일치, OFF 등록, 등록 중 무실행, 정상 release 단발 실행, 미등록/대상 없음, Esc·blur·capture 상실·주소 변경·대상 제거와 다음 입력 정상화를 검사한다. `TestConsoleGesturePreferences`에서 기존 정규화·무변경 거부를 유지한다. 표시 검사는 색·px 대신 실제 입력 중의 조합/기능 안내와 종료 정리를 단언한다. 문구 영역: settings. 허용 경로: `cmd/theora/console/gestures.js`, `cmd/theora/console/console.js.d/21-mouse-gestures.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `cmd/theora/console/console.css.d/59-gestures.css`, `cmd/theora/console_mouse_gestures_test.mjs`, `cmd/theora/console_gesture_preferences_test.mjs`, `core/lang/`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/gestures.js`, `cmd/theora/console/console.js.d/21-mouse-gestures.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `cmd/theora/console/console.css.d/59-gestures.css`, `core/lang/en/settings.json`, `core/lang/ja/settings.json`, `core/lang/zh-Hans/settings.json`, `core/lang/zh-Hant/settings.json`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: 없음. checks: `[]`. 전체 검사는 gate가 한다.

   brief — 이유: 놓기 전 결과를 알 수 없고 등록과 실행이 같은 우클릭을 중복 소비할 위험이 있다. 결과: 실제 궤적과 정확한 기능 예고, 실행하지 않는 등록 입력 계약을 제공한다. 방법: 기존 capture 입력 수명과 취소·메뉴 소유권에 동일 인식기와 배타적인 등록 모드를 연결한다.

2. **`gesture-actions` — 제스처에 콘솔 이동 기능을 연결한다** (production 약 180줄) — 읽을 절: 이 설계 §0–4, DESIGN §3·§18.4·§18.9·§14.2–14.3. 부족한 것: 1, 2의 실행 분기, 6. 내용: 제공 ID를 열 기능으로 확장하되 기본 네 바인딩은 독립된 명시 목록으로 유지한다. 새 `21-gesture-actions.js`에 명시적 실행 분기를 두고 제어기가 위임하게 한다. 기존 이름 표에 새 기능 이름을 추가하여 설정과 예고가 같은 이름을 사용하게 한다. navigate/history/scroll/leavePage를 재사용하며 reload의 작성값 보호·취소·중복·대기 중 무효화를 지킨다. 새 대화는 현재 출처의 빈 작성 화면만 연다. 열린 다른 편집 표면에서는 일반 제스처를 시작하지 않는다. DESIGN §18.4의 선호·제공 기능·실행·이탈 보호 및 §18.9의 기능 목록을 제자리 수정한다. 완료 조건 검사: `TestConsoleGesturePreferences`에서 새 ID 저장 후 새 인스턴스로 읽기·기본 네 쌍·명시적 빈 목록·무효 ID 무변경 거부를 검사한다. `TestConsoleMouseGestures`에서 실제 우클릭에 따른 열 기능의 history/scroll/URL/새 대화 출처와 단발 실행, reload의 깨끗한 실행·작성값 확인 취소/확정·첨부/저장 대기·탐색/숨김 취소·중복·오류를 관찰한다. 기존 당김 검사 본문을 재실행하지 않고 제스처 연결에 고유한 입력 경계를 검사한다. 문구 영역: settings. 허용 경로: `cmd/theora/console/gestures.js`, `cmd/theora/console/console.js.d/21-mouse-gestures.js`, `cmd/theora/console/console.js.d/21-gesture-actions.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `cmd/theora/console_gesture_preferences_test.mjs`, `cmd/theora/console_mouse_gestures_test.mjs`, `core/lang/`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/gestures.js`, `cmd/theora/console/console.js.d/21-mouse-gestures.js`, `cmd/theora/console/console.js.d/21-gesture-actions.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `core/lang/en/settings.json`, `core/lang/ja/settings.json`, `core/lang/zh-Hans/settings.json`, `core/lang/zh-Hant/settings.json`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: 없음。checks: `[]`. 전체 검사는 gate가 한다.

   brief — 이유: 네 기능만 선택 가능하고 배열 확장이 기본 매핑과 스크롤 분기를 깨뜨릴 수 있다. 결과: 기존 기본값을 유지하며 열 콘솔 기능을 안전하게 연결한다. 방법: 기본 쌍과 제공 ID를 분리하고 기존 탐색·스크롤·페이지 이탈 보호 경계로 실행을 위임한다.

3. **`gesture-editor` — 설정을 우클릭 그리기 편집기로 바꾼다** (production 약 290줄) — 읽을 절: 이 설계 §0–4, DESIGN §3·§18.4·§18.9·§14.2–14.4, UI 디자인 표준 §2·§3·§5, UI/UX 원칙 3·5·7–10·14. 부족한 것: 4, 5. 내용: 설정 목록·추가/편집 native dialog를 통일된 정렬과 간격으로 바꾸고, 전용 우클릭 그리기·정규 도형·방향 버튼·지우기/초기화·열 기능 선택·중복 연결 안내를 제공한다. `openMouseRecording` 해제 함수를 dialog 수명에 묶고 그리기와 방향 버튼이 하나의 미확정 조합을 소유하게 한다. OFF에서도 편집하고 확정만 apply/자동 저장한다. 기존 토글·추가·편집·삭제의 이벤트를 먼저 재현해 조작 불능이 있으면 원인과 같은 경로를 함께 수정한다. 미확정 취소·SSE/늦은 응답/viewport 중 편집 보존·저장 실패 후 최신값 재시도·재열기를 유지한다. DESIGN §18.9 마우스 제스처의 화면·그리기·검증·저장 문단을 제자리 수정한다. 완료 조건 검사: `TestConsoleGestureSettings`에서 실제 우클릭으로 새 조합 등록→새 기능 선택→확정→실제 실행→새 콘솔 재열기의 결과를 확인하고 기존 네 매핑 편집/삭제·OFF 등록·방향 버튼 입력·다시 그리기·드래그 취소·빈/중복/무효 기능 거부·확정 전 무변경·창 닫기/탭 이동 뒤 입력 정리·포커스 반환·늦은 응답 중 보존·저장 실패/재시도/환경별 영속을 검사한다. 실제 실행은 이 통합 흐름의 대표 새 기능 하나로 한정하고 열 기능별 분기는 앞 Task 검사에 맡긴다. 문구 영역: settings. 허용 경로: `cmd/theora/console/console.js.d/35-gesture-settings.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `cmd/theora/console/console.css.d/59-gestures.css`, `cmd/theora/console_gesture_settings_test.mjs`, `core/lang/`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.js.d/35-gesture-settings.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `cmd/theora/console/console.css.d/59-gestures.css`, `core/lang/en/settings.json`, `core/lang/ja/settings.json`, `core/lang/zh-Hans/settings.json`, `core/lang/zh-Hant/settings.json`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: `gesture-feedback`, `gesture-actions`。소비 계약: 전자의 `openMouseRecording`과 동일 stroke 인식기, 후자의 확장된 제공 ID·기능 이름·실행 경계. checks: `[]`. 전체 검사는 gate가 한다.

   brief — 이유: 방향 문자열 폼으로는 직접 그려 기능을 연결할 수 없고 설정 목록과 추가 창의 외형도 일관되지 않다. 결과: 우클릭으로 그려 기능을 연결하고 수정·삭제·재방문까지 사용할 수 있는 설정 화면을 제공한다. 방법: 기존 선호·자동 저장·native dialog에 앞 Task의 등록 입력과 기능 목록을 연결하고 콘솔 UI 기준으로 표현을 통일한다.

여러 Task 등록 시 마지막 `goal-review`는 엔진이 추가한다. 위 두 독립 Task의 파일 겹침은 가짜 deps로 직렬화하지 않으며 충돌 round에서 같은 현행 문단과 테스트를 합친다. 모든 Task는 운영 상태를 바꾸지 않고, 규모/예산·의존 방향·금지 이름·테스트 소유권은 DESIGN §3을 따른다.

## Goal 공통 사용자 결정의 재사용

T-1390에서 받은 입력 227은 착륙 뒤 사용자가 실제 장치를 직접 확인한다는 결정이고, 입력 228은 자체 앱/브라우저 등 환경 정보를 제공하지 않으며 다시 묻지 말라는 결정이다. 이 공통 결정을 T-1391과 나머지 Task가 재사용한다. 기존 Task 정의·후보·checks·deps는 바꾸지 않는다. 착륙 뒤 실제 장치 관찰은 미실행이며 현재 코드 검증은 기존 fixture·gate·독립 검토가 맡는다.
