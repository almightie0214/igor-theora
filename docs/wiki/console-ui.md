---
description: 운영 콘솔의 서버 경계, 출처별 읽기, 화면 번들 구조(console.js.d 등), 변경 신호와 SSE, 쓰기 요청 검증, 창·테마·번역 연결을 설명한다
---

# 콘솔 (운영 UI)

정본은 `docs/core/design/18-console.md`(§18)이고 모양은 `docs/core/ui-design-standard.md`, 동작 원칙은 `docs/core/uiux-principles.md`가 정한다. 화면 개별 동작은 [[console-board-and-detail]], [[console-chat-thread]], [[console-chat-composer]], [[design-chat]], 우클릭 제스처와 그 설정은 [[console-mouse-gestures]]를 본다.

## 서버와 프로세스

`theora ui`가 기본 `127.0.0.1:7470`에서 엔진과 **별개 프로세스**로 돈다. 엔진이 꺼져도 저장된 상태와 로그를 읽고 설정·계정을 관리할 수 있다. 부모가 기동 때 살아 있는 UI가 없으면 하나 띄운다 ([[engine-process]]). Windows에서는 트레이와 WebView2 자체 창(`cmd/theora/app_window*.go`)이 UI에 붙는 독립 창이며, UI가 없으면 연결 오류다.

HTTP 경로는 중앙 표가 아니라 각 기능 파일의 `consoleRoute` 선언이 정하고(주소·메서드·Fetch-Site·출처 허용·본문 상한·실행기), `cmd/theora/console_routes.go`의 `consoleRoutes()`가 도메인별 `console*Routes()` 묶음을 고정 합성·중복 검사한다(설정 shell·읽기 경로는 `console_settings_http.go`, 예: 클라이언트 선호 전용 shell `/settings/theme`·`/settings/gestures`). 요청 순서와 선언 실행은 `ui.go`의 `uiHandlerRoutes`, `console_api.go`의 `consoleServeRoute`·`route.read`, 출처 Store 열기는 `console_project_detail.go`가 맡는다. 자세한 구조는 [[console-route-contract]], 이 구조를 만든 Goal은 [[feature-owned-files]]다. 보안 경계(`docs/core/design/13-security.md`, 18.2):

- Host는 실제 리슨 포트의 `127.0.0.1`/`localhost`, 또는 포트 없는 `.ts.net` 이름만 받는다. POST의 Origin이 있으면 단일 값이어야 하며 `Tailscale-Funnel-Request` 헤더가 있는 요청은 403이다. 폰은 `tailscale serve`의 HTTPS로 접속한다. 이 `.ts.net` HTTPS origin이 기기 푸시 알림의 앱 origin이기도 하다 (로컬 HTTP에서는 푸시 상태만 미지원으로 조회된다, [[push-notifications]]).
- 응답은 `Cache-Control: no-store`, CSP는 `default-src 'self'`다. CDN 요청이 없다. service worker는 푸시 알림용 `/push-worker.js` 하나뿐이며 서버가 낼 때 일반 알림 문구를 PC 선택 언어로 바꿔 준다 (`cmd/theora/console_manifest.go`의 `consoleAppAsset`, [[push-notifications]]).
- 쓰기는 form POST(`/task/answer`, `/task/retry`, `/task/tell`, `/task/grant`, `/goal/close`, `/goal/revert`)와 JSON POST(`/execution`, `/execution/priority`, `/settings/*`, `/design/*` 등)다. 미지 필드·후행 JSON을 거부하고 일부 경로는 `Sec-Fetch-Site`까지 검사한다.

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

## 갱신 경로

Store 커밋 → 프로세스 사이 변경 신호(`core/store/changes.go`, `cmd/theora/change_hub.go`) → UI 허브 → 출처별 SSE 행 push(`console_events.go`)이고 브라우저는 알림을 재조회 신호로만 쓴다. 엔진 접속 여부는 홈 `run.state`와 지속 연결 하나로 안다 ([[engine-process]]). 화면 단위 계약은 `console_snapshot.go`, `console_view_contract_test.go` 등 `console_*_contract_test.go`와 `console_*_test.mjs`가 검사한다 (동작만 검사하고 모양·px는 검사하지 않는다, [[gate-and-quality-rules]]).

## 테마·아이콘

색·글꼴은 토큰(`console.css.d/00-tokens.css`, `01-parts.css`)과 테마 편집기(`theme.js`, `58-theme-edit.css`)가 소유한다. 모든 아이콘은 `views.js.d/04-icons.js`의 `icon(name, body, width='2.25')` 한 함수로 그린다. 창 버튼 `minimize`·`maximize`·`restore`·`close`와 패널 버튼 `panel`만 `stroke-width` `'1.5'`(16px에서 1px)이고 좌표를 5.25~18.75 범위의 절대 명령으로 두어 선 중심을 100% 배율의 픽셀 중앙에 놓는다. 창 닫기 버튼은 공유 `x`가 아닌 전용 `close`를 쓴다 (`index.html`의 `data-icon="close"`). 다른 `x`(상세·토스트·알림·첨부 닫기)와 나머지 아이콘은 2.25다. 선 굵기·좌표는 자동 테스트로 단언하지 않고 리뷰와 착륙 뒤 캡처로 본다 (`thin-window-icons` Goal, `docs/design/thin-window-icons.md`).
