---
description: 운영 콘솔의 서버 경계, 출처별 읽기, 화면 번들 구조(console.js.d 등), 변경 신호와 SSE, 쓰기 요청 검증, 창·테마·번역 연결을 설명한다
---

# 콘솔 (운영 UI)

정본은 `docs/core/design/18-console.md`(§18)이고 모양은 `docs/core/ui-design-standard.md`, 동작 원칙은 `docs/core/uiux-principles.md`가 정한다. 사용량 필터·그래프와 계정 한도의 해석은 [[usage-analysis]]를 본다. 결정의 읽기 전용 목록과 상세는 [[decision-view]]를 본다. 화면 자산의 Go 패키지(`cmd/theora/console`)와 화면 JS 시나리오 자리는 [[console-asset-package]]를 본다. 화면 개별 동작은 [[console-board-and-detail]], [[console-chat-thread]], [[console-chat-composer]], [[design-chat]], 우클릭 제스처와 그 설정은 [[console-mouse-gestures]], 휴대폰의 당겨서 새로고침은 [[console-pull-refresh]]를 본다.

## 서버와 프로세스

`theora ui`가 기본 `127.0.0.1:7470`에서 엔진과 **별개 프로세스**로 돈다. 엔진이 꺼져도 저장된 상태와 로그를 읽고 설정·계정을 관리할 수 있다. 부모가 기동 때 살아 있는 UI가 없으면 하나 띄운다 ([[engine-process]]). Windows에서는 트레이와 WebView2 자체 창(`cmd/theora/app_window*.go`)이 UI에 붙는 독립 창이며, UI가 없으면 연결 오류다.

HTTP 경로는 중앙 표가 아니라 각 기능 파일의 `consoleRoute` 선언이 정하고(주소·메서드·Fetch-Site·출처 허용·본문 상한·실행기), `cmd/theora/console_routes.go`의 `consoleRoutes()`가 도메인별 `console*Routes()` 묶음을 고정 합성·중복 검사한다(설정 shell·읽기 경로는 `console_settings_http.go`, 예: 클라이언트 선호 전용 shell `/settings/theme`·`/settings/gestures`). 요청 순서와 선언 실행은 `ui.go`의 `uiHandlerRoutes`, `console_api.go`의 `consoleServeRoute`·`route.read`, 출처 Store 열기는 `console_project_detail.go`가 맡는다. 자세한 구조는 [[console-route-contract]], 이 구조를 만든 Goal은 [[feature-owned-files]]다. 보안 경계(`docs/core/design/13-security.md`, 18.2):

- Host는 실제 리슨 포트의 `127.0.0.1`/`localhost`, 또는 포트 없는 `.ts.net` 이름만 받는다. POST의 Origin이 있으면 단일 값이어야 하며 `Tailscale-Funnel-Request` 헤더가 있는 요청은 403이다. 폰은 `tailscale serve`의 HTTPS로 접속한다. 이 `.ts.net` HTTPS origin이 기기 푸시 알림의 앱 origin이기도 하다 (로컬 HTTP에서는 푸시 상태만 미지원으로 조회된다, [[push-notifications]]).
- 응답은 `Cache-Control: no-store`, CSP는 `default-src 'self'`다. CDN 요청이 없다. service worker는 푸시 알림용 `/push-worker.js` 하나뿐이며 서버가 낼 때 일반 알림 문구를 PC 선택 언어로 바꿔 준다 (`cmd/theora/console_manifest.go`의 `consoleAppAsset`, [[push-notifications]]).
- 쓰기는 form POST(`/task/tell`, `/goal/close`, `/goal/revert`)와 JSON POST(`/execution`, `/execution/priority`, `/settings/*`, `/design/*` 등)다. 미지 필드·후행 JSON을 거부하고 일부 경로는 `Sec-Fetch-Site`까지 검사한다.

## 출처별 읽기

서버는 시작 프로젝트와 프로젝트 registry를 합쳐 중복을 제거한다. 출처 ID는 정규화한 경로의 해시다. 출처별 조회는 `OpenReadOnly`로 DB를 만들거나 schema를 적용하지 않으며, 읽을 수 없는 출처는 오류로 남기고 나머지를 `partial`로 제공한다 ([[storage-sqlite]]). Task 목록은 `ConsoleTasks`가 lifecycle 상태와 저장 `updated_at`을 같은 SELECT 행에서 읽어 `console_snapshot.go`의 `consoleTasks`에 넘기고, 그 쌍에서 Goal 진행·완료 시각을 만든다 ([[console-done-history]]). 쓰기는 요청한 출처 프로젝트로 가고 엔진 제어는 홈 엔진 하나를 대상으로 한다. 조회 범위와 쓰기 대상을 구별해야 동명 Goal·Task를 잘못 조작하지 않는다.

## 화면 번들

번들러가 없다. `console/<이름>.d/` 폴더가 있으면 그 안의 파일을 이름순으로 구분자 없이 이어 붙여 `/static/<이름>`으로 보낸다. 번들은 넷이다.

| 번들 | 폴더 | 역할 |
| --- | --- | --- |
| `console.js` | `cmd/theora/console/console.js.d/` | 상태·라우팅·shell·보드 데이터·설정·드래그(`44-drag.js`)·상세(`50-detail.js`)·실행 제어(`04-execution.js`)·비서 설정(`64-assistant.js`)·이벤트(`68-events.js`)·화면 갱신(`70-screen.js`) |
| `views.js` | `views.js.d/` | 순수 표현 함수. 아이콘(`04-icons.js`), 보드(`16-board.js`), 그래프, 모델·역할·계정·비교·설정 화면 |
| `design.js` | `design.js.d/` | 설계 대화 화면: 템플릿, 컴포저, 모델 메뉴(`24-models.js`), 선택 카드, 전송(`30-send.js`) |
| `console.css` | `console.css.d/` | 토큰(`00-tokens.css`)부터 테마 편집(`58-theme-edit.css`)까지 조각 |

그 밖의 정적 자산은 단일 파일이다: 표 골격 `table.js`(열 정의·폭 저장·정렬), `execution.js`, 마우스 제스처 선호 leaf 모듈 `gestures.js`([[console-mouse-gestures]]), `graph.js`(ELK 배치), `theme.js`, `elk.bundled.js`, `index.html`, `visual.html`. 기능 하나를 고칠 때 그 기능 파일만 고치도록 조각으로 나눈 것이다 (`docs/code-structure-policy.md` §5). 화면 문구는 `/static/lang.js`가 요청마다 만드는 leaf 모듈의 `t(id)`를 쓰고 번역 표는 `core/lang`에 있다 ([[config-and-home]]).

## 공통 로그의 흐름과 폭

Task 상세와 설계 대화 작업 로그는 `cmd/theora/console/console.js.d/52-log.js`의 `drawLogRun`과 `cmd/theora/console/console.css.d/16-log.css`를 공유한다. 설계 대화는 `design.js.d/20-progress.js`에서 renderer를 받아 호출한다 ([[design-chat]]). `docs/design/log-flow-fit.md`의 선택은 긴 결과·사용량과 요약의 폭 경쟁을 공통 머리에서 해결하되 원문을 지우거나 sticky와 스크롤을 없애지 않는 것이다. 대화 말풍선이나 작성창의 재배치는 범위 밖이다.

- `drawLogRow`는 `.event` 안에 시각·종류·요약·결과/사용량 순서의 `.event-line`을 만들고 펼칠 때 그 뒤에 `.event-detail`을 둔다. CSS의 머리는 줄바꿈 가능한 flex 흐름이고 요약과 끝 메타는 축소할 수 있다. 끝 메타 내부 결과와 사용량도 줄바꿈하며 빈 끝 항목은 숨긴다. 짧은 행은 최소 32px의 촘촘한 배치를 유지하고, 닫힌 요약은 말줄임, 펼친 요약은 전문 줄바꿈이다. 별도 빈 grid 행이나 예약 높이를 만들지 않는다.
- 본문과 긴 경로는 `overflow-wrap:anywhere`, `pre`는 `pre-wrap`을 쓴다. 본문별 최대 높이나 스크롤을 새로 두지 않고 Markdown 표는 기존 표 내부 스크롤 예외를 유지한다 (`docs/core/design/18-console.md` §18.6). 원문에 있는 빈 줄은 삭제하지 않는다.
- 펼친 행 머리는 sticky이고 run 머리 아래에 놓인다. `paintRunHeading`과 `sizeRunHead`가 실제 높이를 `--run-head`에 기록하고 떨어진 머리의 관찰을 해제한다. `showEventBody`는 호출과 결과 중 표시할 본문 하나를 선택하고 사용량 설명은 별도 텍스트로 둔다. 클릭·Enter·Space로 펼치고 본문 클릭은 접지 않는다.
- 스크롤 소유자는 각각 `#detail-log`와 설계 대화의 `.design-progress-log`다. `loadLog`와 `progressTask`는 갱신 전 위치가 하단 근처면 추적하고 그렇지 않으면 읽던 위치를 유지한다. 설계 대화는 접었다 다시 열 때도 저장한 위치 또는 하단 추적을 복원한다.

`cmd/theora/console/console_route_log_test.mjs`와 `cmd/theora/console/console_rows_test.mjs`에는 본문 선택·키보드·늦은 응답·긴 run 머리와 위치 유지 등의 동작 시나리오가 있다. 이 위키 작성에서 테스트나 브라우저를 실행하지 않았으며 실제 렌더링 해결이나 착륙 뒤 다중 화면 관찰을 확인하지 못했다. DOM 검사만으로 폭과 빈 공간의 시각적 결과를 입증하지 않는다는 구분은 `docs/design/log-flow-fit.md`의 검증 계획에도 명시돼 있다.

## 갱신 경로

Store 커밋 → 프로세스 사이 변경 신호(`core/store/changes.go`, `cmd/theora/change_hub.go`) → UI 허브 → 출처별 SSE 행 push(`console_events.go`)이고 브라우저는 알림을 재조회 신호로만 쓴다. SSE와 HTTP의 Task 목록 배열은 `spec`·`touches` 원문 없이 나가고(`console_list_rows.go`), 보드 본문 검색은 검색어가 있을 때만 `/api/project-search`로 일치 키를 읽으며, SSE 송신에는 고정 5초 deadline이 없고 요청 취소로 끝난다. 출처 읽기의 취소·합류와 증분 읽기 범위, 숨은 탭에서 SSE를 끊고 보일 때 다시 연결하는 규칙, 브라우저 읽기의 합류까지 포함한 구조는 [[screen-demand-read]]를 본다. 엔진 접속 여부는 홈 `run.state`와 지속 연결 하나로 안다 ([[engine-process]]). 화면 단위 계약은 `console_snapshot.go`, `console_view_contract_test.go` 등 `console_*_contract_test.go`가, 화면 JS 시나리오(`console_*_test.mjs`)는 대부분 `cmd/theora/console/` 패키지의 테스트가 검사한다([[console-asset-package]]) (동작만 검사하고 모양·px는 검사하지 않는다, [[gate-and-quality-rules]]).

## JSON 읽기 오류의 출처 표시

JSON을 읽다 실패하면 어느 요청·이벤트였는지 오류에 남는다. 원인을 못 찾던 "가만히 있어도 `JSON Parse error: Unterminated string`이 뜬다"는 재발을 추적하려는 진단 보존이며, 전송 결함을 고친 변경이 아니다. 실패한 휴대폰 응답 원문은 확보하지 못해 실제 원인은 위키도 확인하지 못했다 (`docs/design/json-read-origin.md`). 정본은 `docs/core/design/18-console.md` §18.2(GET)·§18.3(SSE)이다.

- 공통 GET: `console.js.d/14-panels.js`의 `get(path, format='json')`이 `format==='json'`일 때만 `GET <pathname>`(호스트·query·fragment 제거)을 `jsonSource`로 잡고, `response.json()` 실패를 `jsonReadError`로 감싼다. HTTP 상태 오류(`!response.ok`)와 `format='text'` 읽기는 표식이 없다.
- SSE: `70-screen.js`의 `bindScreen`이 `JSON.parse`와 `apply`를 따로 `try`한다. 파싱 실패만 `jsonReadError(error,'SSE /events '+name)`(`name`은 `base`·`rows`·`log`·`tables`)을 `fail`로 보내고 적용하지 않는다. 구독 query(`?project=`)는 출처에 넣지 않는다. 정상 JSON의 적용 오류(동기·비동기)는 표식 없이 `fail`로 가므로 깨진 JSON으로 오표시되지 않고, 적용 중 GET이 실패하면 그 GET의 출처를 유지한다.
- 정리: `jsonReadError`는 오류 이름을 `SyntaxError`·`TypeError`·`AbortError`·`Error` 중 하나로 줄이고, 본문 없는 문자열 절단·EOF 진단 형식(`Unterminated string`, `Unexpected EOF`, `Unexpected end of JSON input`)만 정규식 완전 일치로 원문 유지한다. 그 밖의 파서 문구는 인용이 본문일 수 있으므로 `at position N …` 같은 숫자 위치만 남긴다. 정리를 읽기 경계에서 하므로 다른 영역이 `error.message`를 보여도 본문 인용은 전달되지 않는다.
- 표시: `18-toast.js`의 `fail`이 `error.jsonSource`가 있으면 `JSON · <출처> · <유형·진단>`을 만들어 같은 문자열을 전역 토스트와 `leaveError`의 영역 오류에 함께 보낸다. 새 UI 영역·저장·외부 수집·재시도·추가 조회는 없다. 취소된 읽기(`error.cancelled`)는 표시하지 않고 `address` 소유권으로 이전 주소의 늦은 오류는 새 영역에 남기지 않는다.
- 검사: `cmd/theora/console/console_toast_test.mjs`(GET의 pathname·본문 인용 제거·query/fragment/호스트 비노출·텍스트/적용 오류 구별·취소·늦은 오류 소유)와 `console_rows_test.mjs`의 SSE 시나리오(네 이벤트 이름·부분 적용 없음·재조회 없음·다음 정상 행 적용), 계약은 `docs/core/TESTS.md`의 ConsoleEngine·ConsoleScreen이다. 이 위키는 테스트를 다시 실행하지 않았고 gate 결과·착륙 뒤 재발 관찰도 확인하지 못했다.

## 엔진 상태 표시와 재시작 알림

엔진 상태 문구는 공용 `engineLabel`(`cmd/theora/console/views.js.d/24-projects.js`) 한 함수가 정한다. 새 서버 상태·저장값·타이머는 없고 홈 엔진 관측의 `error`·`state`·`restarting`·`rebuild.stage`만 읽는다 (`rebuild`는 호스트가 대기 중 발행하고 `cmd/theora/console_snapshot.go`가 실행 중·재시작 중이 아닐 때 전달한다).

- 우선순위: 관측 오류/미확인 → 꺼짐(`parent_restart_required`면 `엔진을 다시 켜야 합니다` 덧붙임) → 실제 재시작 중 `엔진 재시작 중` → 실행 중이면서 `rebuild.stage==='ready'`일 때 `엔진 재시작 대기 중` → `엔진 실행 중`. `building`·`failed`·rebuild 없음은 대기가 아니다.
- 소비자: 헤더 `engineMenu`(`console.js.d/22-header.js`, 접근 이름 `엔진 상태 · …` 포함)와 프로젝트 표, 프로젝트 상세 머리의 배지(`projectPanel`)가 같은 라벨을 쓴다. 헤더의 켜기/끄기 요청 중 표시(`켜는 중…`·`끄는 중…`)는 호출부에서 라벨보다 우선한다. 프로젝트 표의 `맡지 못함`·`내보내는 중`과 사유는 라벨 대신 유지된다. 대기 중에도 엔진은 살아 있으므로 실행 점과 `엔진 끄기` 메뉴를 그대로 두며 라벨만 바뀐다.
- 현재 관측만으로 그리므로 처음 접속·SSE 재접속도 같은 문구를 보이고 ready가 사라지면 즉시 사라진다.
- 토스트(`console.js.d/18-toast.js`의 `restartToasts`): `ready`에서 빌드 완료 토스트를 만들지 않는다. 대신 `rebuild` 키 토스트를 닫아, building 안내뿐 아니라 failed의 오류 토스트도 성공 후보가 준비되면 대체된다. 같은 관측 반복·head 변경으로는 새 토스트가 없다. 빌드 중 안내, 빌드 실패의 수동 닫기 알림, 실제 재시작 중·교체 완료·엔진 오류 토스트의 수명은 그대로다.
- 번역 `엔진 재시작 대기 중`은 `core/lang/<언어>/detail.json`(en·ja·zh-Hans·zh-Hant)에 있다. 규칙의 정본은 `docs/core/design/18-console.md` §18.4이고 DOM 검사는 `cmd/theora/console/console_engine_menu_test.mjs`(전환·우선순위·첫 base/재접속·프로젝트 표/상세), `cmd/theora/console_restart_test.mjs`(토스트 수명), `cmd/theora/console_language_detail_test.mjs`(번역)다.
- 설계(`docs/design/engine-restart-wait.md`)가 남긴 착륙 뒤 운영 관찰(여러 뷰포트·테마의 헤더·프로젝트 화면 캡처, `.theora/evidence/engine-restart-wait/`)과 gate 결과는 이 위키가 확인하지 못했다. 테스트도 다시 실행하지 않았다.

## 테마·아이콘

색·글꼴은 토큰(`console.css.d/00-tokens.css`, `01-parts.css`)과 테마 편집기(`theme.js`, `58-theme-edit.css`)가 소유한다. 모든 아이콘은 `views.js.d/04-icons.js`의 `icon(name, body, width='2.25')` 한 함수로 그린다. 창 버튼 `minimize`·`maximize`·`restore`·`close`와 패널 버튼 `panel`만 `stroke-width` `'1.5'`(16px에서 1px)이고 좌표를 5.25~18.75 범위의 절대 명령으로 두어 선 중심을 100% 배율의 픽셀 중앙에 놓는다. 창 닫기 버튼은 공유 `x`가 아닌 전용 `close`를 쓴다 (`index.html`의 `data-icon="close"`). 다른 `x`(상세·토스트·알림·첨부 닫기)와 나머지 아이콘은 2.25다. 선 굵기·좌표는 자동 테스트로 단언하지 않고 리뷰와 착륙 뒤 캡처로 본다 (`thin-window-icons` Goal, `docs/design/thin-window-icons.md`).
