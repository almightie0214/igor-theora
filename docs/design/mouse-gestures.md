# 마우스 제스처와 설정을 더한다 (mouse-gestures)

PC 콘솔에서 우클릭 드래그로 화면·읽기 위치를 이동하고, 앱·브라우저별 설정에서 기능과 방향 조합을 바꾼다.

## 0. 결과와 확인

### 원래 요청과 사용자 결정

원래 요청은 우클릭 시 기본 컨텍스트 메뉴를 숨기고 마우스 제스처를 넣는 것이다. 사용자는 화면·읽기 위치 이동을 우선하고, 이후 동작을 추가하기 쉬운 구조와 이번 Goal의 설정 화면을 선택했다. 기본 동작은 `← 뒤로 / → 앞으로 / ↑ 맨 위 / ↓ 맨 아래`다. 입력칸·선택한 글·링크·이미지는 기본 메뉴를 유지하고 그곳에서 시작한 제스처는 실행하지 않는다. PC 자체 앱 창과 브라우저 모두 지원하며 기본 ON이다. 브라우저 내장 제스처와 충돌할 때 끌 수 있도록 ON/OFF는 앱·브라우저별로 따로 기억한다.

### 관찰 가능한 완료 상태

- ON인 PC 콘솔의 일반 영역에서는 단순 우클릭에도 기본 메뉴가 나오지 않는다. 우클릭을 누른 채 움직이고 놓으면 완성된 조합에 연결한 동작을 한 번 실행한다.
- 좌우는 기존 브라우저 history와 콘솔의 탐색 경계를 이용한다. 위아래는 누르기 시작한 지점의 세로 스크롤 영역을 맨 위·맨 아래로 옮긴다. 옆 패널이나 페이지 전체를 잘못 움직이지 않는다.
- 설정의 `마우스 제스처`에서 ON/OFF와 매핑 추가·변경·삭제가 가능하고, 유효하게 저장한 값은 같은 환경을 다시 열어도 남는다. 자체 앱과 일반 브라우저는 다른 저장 키를 쓰며, 브라우저 프로필과 접속 origin별 저장소 경계도 유지한다. 같은 환경의 프로젝트들은 같은 선호를 쓴다.
- OFF에서는 Theora가 우클릭 메뉴·드래그를 가로채지 않는다. 예외 영역, 왼쪽 클릭·드래그, 키보드 메뉴, 터치·펜·길게 누르기는 바꾸지 않는다.
- 실행·중지·삭제·임의 스크립트는 제공 동작에 포함하지 않는다.

### 검증 시점과 근거

리뷰 전 필수는 구현자와 후보 gate가 격리된 Node DOM fixture 및 Go HTTP 경계에서 수행한다. `TestConsoleGesturePreferences`는 기본값·검증·저장 후 새 인스턴스 읽기·환경 분리·저장 실패를, `TestConsoleMouseGestures`는 실제 이벤트에서 history/스크롤 결과와 메뉴 소비·취소를, `TestConsoleGestureSettings`는 실제 설정 조작·재방문·재기동 후 결과와 직접 GET 진입을 확인한다. 외형·px·소스 글자 단언으로 동작을 대체하지 않는다. 각 Task에 `checks: []`를 두며 별도 신규 필수 argv는 추가하지 않는다. 전체 검사는 현재 `theora.gate.json`의 gate가 한다. 본 설계 대화에서 구현 테스트나 gate를 실행한 것은 아니다.

착륙 뒤 운영 관찰은 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 운영 세션이 새 UI 판본으로 수행한다. headless Chromium/Edge에서 설정·보드·상세·대화의 영향 범위를 1440×900, 1024×768, 390×844와 라이트·다크로 캡처하고 키보드 편집·오류·접힌 설정 탐색을 확인한다. 실제 마우스의 메뉴 발생 순서와 자체 WebView2 창/일반 브라우저 차이, 내장 제스처를 쓰는 브라우저에서 OFF 후 기존 동작, 예외 메뉴의 복사·붙여넣기, 터치 길게 누르기는 운영자가 확인한다. 실제 기기 확인이 안 된 항목은 미확인으로 남긴다. 원문·환경·판본·캡처·미확인 목록은 `.theora/evidence/mouse-gestures/`에 남겨 사용자에게 전달한다. 자동 검사 통과를 실제 기기 사용 확인으로 확대하지 않는다.

## 1. 현재 상태와 부족한 것

1. **환경별 제스처 선호의 소유자가 필요하다.** `cmd/theora/console/console.js.d/12-shell.js:2-5`에는 자체 창 판정과 localStorage 선호 읽기가 있고, `cmd/theora/app_window_windows.go:91-95`는 자체 창의 별도 WebView 사용자 데이터 폴더를 지정한다. 이 기존 경계를 재사용하되 제스처 ON/OFF·매핑을 함께 검증하고 기억하는 소유자를 새로 둔다. 기존 홈 운영 설정이나 DB에 이 선호를 섞지 않는다.
2. **우클릭의 인식·실행 경계가 필요하다.** 기존 순서 이동은 `cmd/theora/console/console.js.d/44-drag.js:8-24`에서 왼쪽 버튼만 받고 6 CSS px 이동 뒤 끌기를 시작한다. 이 경계를 건드리지 않고 오른쪽 버튼 전용 제어기를 더한다. 6px는 이 코드에서 재사용할 초기 흔들림 기준이지 새 제스처의 사용성 측정 결과가 아니다.
3. **탐색과 읽기 위치의 기존 소유권을 연결해야 한다.** `cmd/theora/console/console.js.d/08-route-apply.js:69-106`은 설정 저장을 마치고 탐색하며 popstate에서 다시 그린다. `cmd/theora/console/console.js.d/02-route.js:18-32`는 목록별 위치를 기억한다. `cmd/theora/console/design.js.d/12-panels.js:63-77`은 대화 scroll 이벤트에서 읽기 위치를 갱신한다. 제스처는 별도 라우터·별도 읽기 위치를 만들지 않고 이 경로를 써야 한다.
4. **설정 진입·편집·번역이 필요하다.** `cmd/theora/console/views.js.d/44-settings.js:1-16`의 메뉴와 본문, `cmd/theora/console/console.js.d/08-route-apply.js:6-10`의 SPA 경로, `cmd/theora/console_api.go:95-105`의 shell 경로를 함께 확장해야 한다. `cmd/theora/console/console.js.d/32-view.js:39-55`에는 테마만 서버 설정 없이 여는 경계가 있다. 제스처도 클라이언트 선호 전용으로 연다. `cmd/theora/console/console.js.d/34-settings.js:61-79`의 기존 포커스·폼 보존 경계를 재사용한다.
5. **현행 정본과 검증 계약을 같이 고쳐야 한다.** `docs/core/design/18-console.md:88-93,299-311`은 탐색과 설정 소유권·탭·저장을 규정한다. 제스처 데이터·입력 동작·클라이언트 설정 예외를 해당 절에 현행 동작으로 쓴다. `docs/core/uiux-principles.md:128-136,169-180`의 즉시 반영·자동 저장·복합 폼 확정·맥락 보존을 따른다. `cmd/theora/console_browser_test.go:40-52`와 `cmd/theora/console_table_contract_test.go:13-53`의 자산 준비 및 단일 Node 실행 경계를 재사용한다. 전체 gate 정의는 `theora.gate.json:2-9`에 이미 있다.

## 2. 데이터와 확장 경계

### 소유자

새 leaf 모듈 `cmd/theora/console/gestures.js`가 기본 매핑, 방향 표기 정규화, 제공 동작 ID 목록, 선호 검증·읽기·메모리 적용·저장을 소유한다. 콘솔은 이 모듈을 import하고 기존 `appWindow` 판정 직후 선호 인스턴스를 한 번 만든다. 설정과 입력 제어기는 같은 인스턴스를 사용한다. 모듈은 생성 시 저장소 접근을 받아 테스트에서 격리하고, module 전역 가변 singleton을 만들지 않는다.

`createPreferences`의 결과는 현재 snapshot 읽기, 검증된 snapshot의 메모리 적용, 현재 snapshot의 영속 저장을 구분한다. 입력 제어기가 읽는 것은 마지막으로 유효하게 적용한 값이다. 설정 화면이 자체 기본값·별도 매핑 사본을 실행의 정본으로 삼지 않는다.

### 저장 계약

- 키는 `theora.gestures.app`와 `theora.gestures.browser`다. 저장값은 `{enabled:boolean,bindings:[{sequence:string,action:string}]}`다. 두 값 모두 localStorage 선호이며 홈 설정·서버 API·DB에 쓰지 않는다. origin·프로필·앱/브라우저 mode로 분리하고 프로젝트로는 나누지 않는다.
- 저장값이 없으면 `enabled:true`와 `L→back`, `R→forward`, `U→top`, `D→bottom` 네 매핑을 사용한다. 유효한 빈 bindings는 의도한 빈 목록이며 기본값을 다시 끼우지 않는다.
- 정규형 sequence는 `L/R/U/D`의 비어 있지 않은 문자열이다. 편집에서는 같은 뜻의 화살표와 소문자·공백도 받아 정규화하고 연속한 같은 방향을 하나로 줄인다. 정규화 뒤 중복 조합, 알 수 없는 방향·동작, 잘못된 enabled·자료형은 거부한다. 매핑 간 우선순위·접두 매칭은 없고 완성된 전체 조합만 정확히 매칭한다.
- 읽은 JSON이 깨졌거나 검증에 실패하면 기본값으로 시작하되 설정에 읽기 문제를 표시한다. 읽었다는 이유만으로 저장소를 덮지 않는다. 저장소 접근 자체가 실패해도 화면이 깨지지 않고 현재 대화에서 조작할 수 있다.
- 유효한 변경은 즉시 메모리에 적용한다. 저장 실패 시 그 변경과 입력값을 남겨 OFF가 실패 때문에 다시 ON이 되지 않게 하며, `현재 화면에만 적용됨`의 뜻과 다시 시도를 필드 아래 알린다. 영속 저장 성공으로 표시하지 않고 재기동 유지도 약속하지 않는다. 검증 실패는 적용·저장 모두 하지 않는다.
- 같은 창의 편집과 실행은 한 인스턴스로 직렬 처리한다. 다른 탭의 변경을 실시간 합치거나 분산 충돌을 해결하는 기능은 이번 범위가 아니다. 다시 열 때 해당 저장소의 마지막 유효 snapshot을 읽는다.

### 확장성

제공 동작의 ID와 실행 구현은 한 목록·한 디스패치 경계를 갖는다. 이번 목록은 `back/forward/top/bottom`뿐이다. 새 동작을 더할 때 설정 선택지와 허용 ID가 같은 목록을 읽게 하며, 설정에서 받은 문자열을 코드·URL·임의 POST로 실행하지 않는다. 확장성을 이유로 플러그인 체계나 범용 실행 도구를 만들지 않는다.

## 3. 우클릭 입력과 실행

새 `console.js.d/21-mouse-gestures.js`가 오른쪽 마우스의 시작·이동·종료·취소와 메뉴 차단을 한 곳에서 소유한다. 대상은 콘솔 shell 문서이며 `/visual`·iframe 내부·OS 제목줄은 이 제어기의 영역이 아니다.

1. `pointerType === 'mouse'`인 오른쪽 버튼 시작에서만 후보를 만든다. OFF, 다른 버튼/장치, 이미 다른 버튼 끌기가 진행 중인 입력은 그대로 둔다. 네이티브 창 끌기 영역은 가로채지 않는다.
2. 시작 대상이나 조상이 input·textarea·select·contenteditable, `a[href]`, 이미지이면 후보를 만들지 않고 기본 메뉴도 막지 않는다. 문서에 비어 있지 않은 글 선택이 있으면 보수적으로 해당 우클릭을 네이티브로 둔다. 예외 판단은 우클릭 시작 경계에서 고정해 놓을 때 다른 영역으로 이동해도 제스처로 변하지 않는다.
3. 일반 영역의 ON인 마우스 우클릭만 contextmenu의 기본 동작을 막는다. 이동 없는 단순 우클릭도 막는다. 키보드 ContextMenu/Shift+F10과 터치·펜 메뉴는 소비하지 않는다. contextmenu가 pointerup 앞이나 뒤에 오는 경우를 같은 우클릭 수명 안에서 처리하며, 남은 전역 플래그나 임의 타이머로 다음 우클릭을 삼키지 않는다.
4. 시작 시 주소와 시작점의 가장 가까운 활성 세로 스크롤 영역을 잡는다. `overflow-y:auto/scroll`이며 실제 세로 넘침이 있는 조상을 안쪽부터 찾는다. 안쪽이 가로 스크롤만 가지면 바깥의 세로 영역을 찾는다. 해당 영역이 없으면 top/bottom은 아무것도 하지 않으며 다른 패널이나 document로 임의 대체하지 않는다.
5. 직전 인정점부터 6 CSS px 미만 이동은 방향을 만들지 않는다. 그 이상이면 더 큰 축의 부호로 방향을 정하고 인정점을 옮긴다. 두 축이 같은 대각선은 방향 확정 전까지 기다린다. 연속 같은 방향은 하나로 합친다. 놓을 때의 좌표도 마지막 표본에 포함한다. 이 기준은 §1의 기존 끌기 기준을 재사용하는 초기안이며 시간 제한·속도 판정·사용자별 추정치를 추가하지 않는다.
6. 오른쪽 버튼을 정상적으로 놓았을 때 전체 조합이 연결된 동작을 한 번 실행한다. back/forward는 기존 설정 flush를 거쳐 history를 이동하고 기존 popstate 처리에 맡긴다. history가 없으면 브라우저의 기본 무동작을 따른다. top/bottom은 잡은 영역의 scrollTop을 변경하고 실제 scroll 이벤트를 통해 기존 대화 읽기·로그 추적 소유자에게 반영한다. 별도 스크롤 상태를 기록하거나 합성한 읽기 상태를 덮어쓰지 않는다.
7. Esc, pointercancel, 포인터 capture 상실, 창 blur, 문서 숨김, 버튼 조합 변경, 설정 변경·OFF, 주소 변경, 시작 스크롤 영역 제거는 후보를 취소하고 실행하지 않는다. capture와 모든 후보 참조를 정리한다. DOM 교체로 대상이 사라졌다고 새 패널을 대신 움직이지 않는다. 취소 후 다음 정상 우클릭·왼쪽 클릭은 살아 있어야 한다. 제스처가 실제로 소비한 후속 클릭만 처리하고 다음 독립 클릭을 지우지 않는다.

마우스 궤적·상시 오버레이·성공 토스트는 이번에 추가하지 않는다. 기존 버튼·키보드·휠은 그대로 사용할 수 있어 제스처가 유일한 조작 경로가 되지 않는다.

## 4. 설정 화면과 저장 흐름

설정 메뉴에 `마우스 제스처`를 더하고 `/settings/gestures`의 직접 GET과 SPA 탐색을 함께 지원한다. 테마처럼 서버 설정 조회 없이 현재 클라이언트 선호만으로 열며, 홈 운영 설정의 revision이나 저장 POST를 사용하지 않는다.

- 첫 섹션에 기능 이름·아이콘 토글(`aria-pressed`)·이 환경에만 적용된다는 설명·기본 우클릭 예외와 내장 제스처 충돌 시 OFF 안내를 둔다. OFF에서도 매핑 목록을 편집할 수 있다.
- 매핑은 조합·동작·편집/삭제의 간결한 행 목록이다. 추가·편집은 native dialog에서 방향 조합 text input과 제공 동작 select를 함께 확정한다. `DR`/`↓→` 같은 예시를 제공하고 목록에는 정규화된 화살표로 보여 준다. 조합과 동작은 한 쌍이므로 취소/확정으로 반영하며 미완성 편집을 실행에 노출하지 않는다. 중복·알 수 없는 값은 해당 입력 옆에 남기고 확정하지 않는다.
- 삭제는 대상을 보여 기존 확인 경계를 따른다. 삭제한 기본 매핑을 읽기 때 되살리지 않는다. 별도 전체 저장 버튼은 두지 않는다.
- 토글은 즉시 적용하며 기존 자동 저장 타이머·직렬 큐에 로컬 제스처 종류를 연결해 마지막 유효 변경 뒤 500ms에 저장한다. 이 종류는 서버 POST 대신 선호 소유자의 저장 함수를 호출한다. 매핑 확정·삭제도 같은 큐에 넣어 재빠른 연속 변경이 서로 덮지 않게 한다. 화면 이동 전에 기존 flush가 이 로컬 저장도 마치게 한다. 실패·재시도는 현재 메모리 설정을 대상으로 하며 예전 snapshot을 재전송하지 않는다.
- 설정의 늦은 서버 응답·SSE·viewport 변화가 제스처 본문이나 열린 편집 dialog를 다시 만들지 않게 한다. 포커스·입력값·스크롤을 유지하고 닫으면 연 버튼 또는 살아 있는 추가 버튼으로 돌려준다. 다른 탭 이동 시 dialog는 취소하며 미확정 쌍은 저장하지 않는다.
- 외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md)의 §3.7·§5.4·§5.5·§5.7·§5.8을, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 원칙 8·9·11·12·13을 따른다. 기존 settings-section·row·입력·아이콘 토글·dialog 스타일을 재사용하고 새 색·CSS 자산은 만들지 않는다. 키보드만으로 추가·편집·삭제·취소·ON/OFF를 조작할 수 있게 한다.
- 새 화면 글자는 `settings` 영역에 두고 `ko` 외 모든 언어의 `settings.json`을 함께 갱신한다. 기존 공용 문구를 새 영역으로 옮기지 않는다.

## 5. 정본 동기화와 검사 설계

`docs/core/design/18-console.md`의 §18.4에는 선호 데이터 소유권과 우클릭 입력·실행 계약을, §18.9에는 클라이언트 선호 예외·새 탭·로컬 저장·실패 정책을, §18.11에는 새 GET shell 경로를 현행 규칙으로 쓴다. §18.6의 설정 링크 설명은 메뉴 목록에서 탭 키를 읽는 현행 의미로 맞춰 고정된 탭 개수 표현을 없앤다. DESIGN에 날짜·변경 이력이나 이 Goal 설계 파일로의 링크를 추가하지 않는다. `docs/core/uiux-principles.md` 원칙 11의 클라이언트 선호 기억 목록에 환경별 제스처를 반영한다. 시각 기준은 바꾸지 않는다.

새 Go 계약 테스트는 각자의 `.mjs` runner 하나를 기존 `consoleModuleDir`·`runConsoleBrowser`로 실행한다. fixture에 부족한 pointer/contextmenu/history/selection/storage/scroll 지원은 행동을 실제로 모사하는 최소 경계만 추가한다. production 이름·자산 문자열 단언, 외형 수치 고정, 무의미한 중복 표 줄, 임의 sleep을 넣지 않는다. `docs/core/TESTS.md`에 세 계약을 각각 지정 절과 함께 기록한다.

## 6. 제외와 유보

브라우저 확장·내장 제스처 감지나 강제 제어, 브라우저 밖 전역 제스처, 모바일 제스처·핀치 변경, 사용자 스크립트·플러그인·서버 명령, 실행/중지/삭제 매핑, 제스처 궤적·녹화 UI·감도 설정·설정 가져오기/내보내기, 탭 간 실시간 병합은 제외한다. 홈 설정·운영 DB·새 표·패키지·외부 의존·예산 파일 변경도 하지 않는다. 기존 라우팅·대화 읽기 모델 자체를 재설계하지 않는다. §1의 부족한 것 1–5는 모두 아래 Task에 배정하며 별도 주변 결함을 끼워 넣지 않는다.

## 7. Task 구성

width: tasks 3 chain 2 start 1 review-deps 0

1. **`gesture-preferences` — 환경별 제스처 선호를 기억한다** (production 약 160줄) — 읽을 절: 이 설계 §0–2·§5–7, DESIGN §3·§18.2·§18.4·§14.2–14.3. 부족한 것: 1, 5의 데이터 정본·검증. 기본 ON·네 방향·명시적 빈 목록·앱/브라우저 키 분리와 검증/메모리 적용/영속 저장을 소유하는 `gestures.js`를 만들고 기존 shell의 appWindow 판정 직후 한 인스턴스를 연결한다. 저장 실패에도 유효한 메모리 OFF와 매핑을 유지하고 실패를 호출자에게 전달한다. DESIGN §18.4에 데이터와 소유권을 제자리로 쓴다. 완료 조건 테스트: `TestConsoleGesturePreferences`가 실제 모듈에서 기본값, 정규화 뒤 중복/잘못된 동작 거부, 빈 매핑, 저장 후 새 인스턴스의 OFF·매핑 유지, 환경 분리, 깨진 읽기와 저장 실패 시 메모리 적용/영속 상태 차이를 검사한다. 허용 경로: `cmd/theora/console/gestures.js`, `cmd/theora/console/console.js.d/00-state.js`, `cmd/theora/console/console.js.d/12-shell.js`, `cmd/theora/console_gesture_preferences_test.go`, `cmd/theora/console_gesture_preferences_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/gestures.js`, `cmd/theora/console/console.js.d/00-state.js`, `cmd/theora/console/console.js.d/12-shell.js`, `docs/core/design/18-console.md`. deps: 없음. checks: `[]`. 전체 검사는 gate가 한다.

   요약 — 이유: 클라이언트 선호를 서버 설정과 섞거나 편집·실행이 서로 다른 값을 보는 일을 막는다. 결과: 검증된 제스처 선호를 환경별로 기억하고 저장 실패를 구분한다. 방식: 기존 shell 판정과 localStorage 경계에 단일 선호 인스턴스를 둔다.

2. **`mouse-navigation` — 우클릭 제스처로 읽기 위치를 옮긴다** (production 약 250줄) — 읽을 절: 이 설계 §0–3·§5–7, DESIGN §3·§18.4·§14.2–14.4, UI/UX 원칙 11–12. 부족한 것: 2, 3, 5의 입력 정본·검증. 선호 인스턴스를 읽는 오른쪽 마우스 전용 제어기를 만들고 예외 메뉴·OFF 비간섭·전체 조합 매칭·history와 시작 영역 스크롤·단일 실행·취소를 연결한다. 기존 왼쪽 끌기·대화 읽기 상태를 우회하지 않으며 DESIGN §18.4에 입력·메뉴·실행 계약을 제자리로 쓴다. 완료 조건 테스트: `TestConsoleMouseGestures`가 실제 콘솔 이벤트로 네 방향과 추가 조합의 history/스크롤 결과, 중첩/가로 전용 스크롤 영역, 글 선택과 입력·링크·이미지 예외, contextmenu의 pointerup 전/후 발생, OFF·키보드·터치·왼쪽 드래그 비간섭, 작은 흔들림·미등록 조합·Esc/cancel/blur/주소·설정 변경·대상 제거 후 무실행과 다음 입력 정상 동작을 구분한다. 상단 이동 뒤 대화/로그 갱신에도 읽던 위치가 유지되는 기존 scroll 소유권을 함께 검증한다. 허용 경로: `cmd/theora/console/console.js.d/21-mouse-gestures.js`, `cmd/theora/console_mouse_gestures_test.go`, `cmd/theora/console_mouse_gestures_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.js.d/21-mouse-gestures.js`, `docs/core/design/18-console.md`. deps: `gesture-preferences` — 해당 Task가 제공하는 선호 인스턴스와 정규형/동작 ID 계약을 읽는다. checks: `[]`. 전체 검사는 gate가 한다.

   요약 — 이유: 기본 메뉴와 새 제스처가 충돌하거나 옆 패널·기존 입력을 잘못 움직이면 안 된다. 결과: 일반 영역의 우클릭으로만 의도한 탐색을 한 번 실행한다. 방식: 기존 history/popstate·스크롤 이벤트와 독립 오른쪽 포인터 수명을 연결한다.

3. **`gesture-settings` — 제스처 설정과 조합 편집을 연다** (production 약 280줄) — 읽을 절: 이 설계 §0–2·§4–7, DESIGN §3·§18.2·§18.4·§18.6·§18.9·§18.11·§14.2–14.4, UI 디자인 표준 §3.7·§5.4–5.8, UI/UX 원칙 8–9·11–13. 부족한 것: 4, 5의 설정 정본·번역·검증. `/settings/gestures`의 직접 GET/SPA·메뉴·서버 조회 없는 설정 진입과 ON/OFF, 매핑 추가·수정·삭제 dialog, 로컬 자동 저장 큐·flush·실패/재시도를 연결한다. 설정은 선호 인스턴스만 바꾸며 제스처 실행기의 구현을 참조하지 않는다. 기존 스타일을 재사용하고 새 글자의 영역은 `settings`로 한다. DESIGN §18.6·§18.9·§18.11과 UI/UX 원칙 11을 제자리로 고친다. 완료 조건 테스트: `TestConsoleGestureSettings`가 HTTP 직접 진입 및 실제 설정 이벤트로 토글·조합 추가/수정/삭제·중복 거부·취소·저장 실패와 최신 값 재시도·화면 이동 flush·새 콘솔 인스턴스에서 값 유지·앱/브라우저 분리·늦은 설정 응답/SSE/폭 변화 중 편집값과 포커스 보존을 검사한다. 검증 실패·미확정 쌍은 실행 snapshot에 들어가지 않아야 한다. 허용 경로: `cmd/theora/console_api.go`, `cmd/theora/console/console.js.d/08-route-apply.js`, `cmd/theora/console/console.js.d/32-view.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/console/console.js.d/35-gesture-settings.js`, `cmd/theora/console/console.js.d/56-settings-save.js`, `cmd/theora/console/views.js.d/44-settings.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `cmd/theora/console_gesture_settings_test.go`, `cmd/theora/console_gesture_settings_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `core/lang/`, `docs/core/design/18-console.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console_api.go`, `cmd/theora/console/console.js.d/08-route-apply.js`, `cmd/theora/console/console.js.d/32-view.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/console/console.js.d/35-gesture-settings.js`, `cmd/theora/console/console.js.d/56-settings-save.js`, `cmd/theora/console/views.js.d/44-settings.js`, `cmd/theora/console/views.js.d/45-gestures.js`, `core/lang/en/settings.json`, `core/lang/ja/settings.json`, `core/lang/zh-Hans/settings.json`, `core/lang/zh-Hant/settings.json`, `docs/core/design/18-console.md`, `docs/core/uiux-principles.md`. deps: `gesture-preferences` — 同 Task의 선호 읽기/메모리 적용/저장·검증·제공 동작 ID 계약을 사용한다. `mouse-navigation`에는 의존하지 않는다. checks: `[]`. 전체 검사는 gate가 한다.

   요약 — 이유: 브라우저 내장 제스처 사용자가 충돌을 끄고 원하는 조합을 직접 고를 수 있어야 한다. 결과: 현재 환경에 적용되는 제스처를 편집·저장하고 실패를 바로 알 수 있다. 방식: 기존 설정 shell·자동 저장 큐·native dialog·포커스 경계와 선호 인스턴스를 연결한다.

일반 Task가 2개 이상이므로 등록 시 엔진이 마지막 `goal-review`를 자동으로 덧붙인다. 세 Task 모두 새로운 엔진 동작으로 후속을 실행시킬 필요가 없으므로 `switch_on_merge`를 지정하지 않는다. 파일이 겹친다는 이유로 선행을 늘리지 않으며 실제 공유 문서 수정은 touches 배타와 충돌 round로 처리한다.