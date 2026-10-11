# 콘솔 화면 이동 빠르게 (console-nav-fast)

사이드바·설정 메뉴 이동을 문서 새로고침 없이 화면 안에서 바꾸고, 같은 데이터를 겹쳐 받지 않는다.

이 파일이 이 Goal의 설계 정본이다. 같은 관측(0절)의 모델별 사용량(1절)은 Goal `model-usage-fast`가 맡는다. 절 번호는 두 Goal이 같은 번호를 쓴다.

## 0. 관측 (2026-10-11, 운영 콘솔 127.0.0.1:7470, 엔진 실행 중)

사용자 보고: "설정이나 사용량 페이지로 이동할 때 엄청 느리다." 브라우저 `performance` 항목과 운영 DB 사본(546 MB, `VACUUM INTO`)에서 단계별 시간을 쟀다.

| 항목 | 실측 | 원인 |
| --- | --- | --- |
| 사이드바 이동 | 매번 문서 전체 로드 | `#sidebar nav a`·설정 메뉴가 일반 `<a href>`다. `route`·`screen`이 로드 시점 상수(`console.js` 4–8행)라 화면 안 전환이 없다 |
| `/api/snapshot` | 엔진 실행 중 0.3–0.8 s, 사본 단독 0.11 s | 실측에서 로드마다 2–3개가 **동시에** 나갔다. `refresh()`는 진행 중 요청이 있어도 새 요청을 보내고, 늦게 온 이전 응답의 반영만 `serial`로 막는다 (코드 489–500행). SSE 연결 직후 `changed`가 한 번 오고(`consoleSignals.subscribe`), 엔진 tick 완료 통지(`child_signals.go` `AfterTick`)마다 다시 온다 (실측 1–3 s 간격) |
| `/api/usage?by=model` | 0.8 s(사본), 1.5 s(운영) | `store.ModelUsage`가 매 요청 `events`의 모든 `model_response`·`note` payload를 `json_extract`/`json_each`로 다시 합한다. event가 쌓일수록 느려진다 |
| `/api/usage?by=goal`·`stage` | 0.01–0.2 s | `runs`의 토큰 열 합계. 문제없다 |
| `/api/settings` | 0.24–0.44 s | 매번 `policy.MeasureBudget`(저장소 파일 스캔, 약 0.1 s). 예산은 `병렬 수·코드 예산` 탭에서만 보인다 |
| `/api/settings/models` | 0.7–0.8 s | provider 셋에 모델 목록을 묻는다. 지금도 역할 탭 첫 진입에 한 번이지만, 문서를 다시 로드하면 다시 묻는다 |

같은 원인으로 이미 받은 두 결함(사용자 2026-10-11)도 여기서 닫는다. (1) 사이드바로 화면을 옮기면 사이드바 아래 한도 패널이 접히고 스크롤을 잃는다. 문서 새로고침이 원인이며 2절로 사라진다. (2) Task 로그에서 줄을 펼친 채 두면 다음 갱신 때 로그 스크롤이 맨 위로 튄다 (4절).

## 2. 화면 안 이동

- **대상 경로.** `consolePage`의 경로(`/`, `/tasks`, `/done`, `/projects`, `/usage-view`, `/settings…`, `/task/<goal>/<task>`)와 **`/usage`**(사이드바 링크, `index.html` 21행). 서버의 `/usage` HTML·CLI 응답 구분(`consoleUsagePage`)은 그대로 둔다.
- **경로 해석.** 로드 시 상수인 `route`·`routeTask`·`home`·`screen`(`console.js` 4–8행)과 `openedRoute`를 없애고, 현재 `location.pathname`에서 이들을 다시 계산하는 `applyRoute()` 하나로 모은다. 4–17행이 하던 화면 설정(제목, `body.dataset.screen`, 툴바 표시, 사이드바 활성 메뉴)도 여기서 한다. 첫 로드도 같은 함수를 부른다.
- **이동.** 문서 click 처리기가 대상 경로의 같은 origin `<a>`를 `preventDefault` 뒤 `navigate(path)`로 보낸다. 수정키(Ctrl·Shift·Meta·Alt, 가운데 버튼)와 `target`이 있는 링크는 브라우저에 맡긴다. 첫 snapshot이 반영되기 전(`state.snapshot===null`)에는 가로채지 않고 브라우저의 문서 이동에 맡긴다. 새로고침 뒤에도 이전 `pushState` 항목은 남으므로 `popstate`는 첫 snapshot 전에도 올 수 있다: 그때는 `applyRoute()`만 하고 `view()`와 `serial` 증가는 하지 않는다. 진행 중인 첫 `refresh()`가 끝나며 부르는 `view()`가 그 시점의 경로로 그린다. `navigate`는 `history.pushState` → `applyRoute()` → `view()`를 **이미 받은 `state.snapshot`으로** 그린다. snapshot·quotas를 다시 받지 않는다. 화면 데이터(`/api/usage`, `/api/done`, 설정)는 그 화면을 그릴 때만 받는다. `popstate`는 `applyRoute()` → `view()`만 하고 history를 쓰지 않는다. 화면 이동(`navigate`·`popstate`)도 `state.serial`을 올려, 이전 화면에서 보낸 조회(사용량·완료·설정)의 늦은 응답은 그리지 않는다. 지금 `view()`의 `serial` 검사가 이 규칙을 그대로 쓴다.
- **Task 상세.** 해석한 경로가 `/task/<goal>/<task>`면 Task 보드를 그린 뒤 그 Task를 연다 (뒤로가기로 돌아와도 다시 열린다). 아니면 상세를 닫는다. 상세 닫기와 URL 바꾸기를 나눈다: 이동·`popstate` 중 닫기는 URL을 건드리지 않고, 닫기 버튼만 지금처럼 `replaceState(home)`한다. 보드 행·인박스에서 Task를 여는 것은 지금처럼 `replaceState`다.
- **설정.** 다른 화면에서 설정으로 들어올 때 `/api/settings`를 한 번 받고, 설정 메뉴끼리 옮길 때는 받은 값으로 다시 그린다. `/api/settings/models`는 지금 규칙(`modelsRequested`, 새로고침 버튼만 강제) 그대로라 문서가 남아 있는 동안 한 번이다.
- **설정 저장 중 이동.** 역할·표시 모델 DOM을 떠나는 이동(다른 화면이든 다른 설정 메뉴든) 전에, 대기 중 자동 저장(`saveTimer`)이 있으면 타이머를 풀고 곧바로 `flushSettings()`를 부르며, `saveBusy`·`saveQueue`가 빌 때까지 이동을 미룬다 (`readRoles()`가 지금 DOM에서 값을 읽기 때문이다). drag 중에는 이동하지 않는다. 설정 조회 응답과 409 재조회 응답은 그때도 설정 화면일 때만 `#content`를 그린다. 그 밖이면 `state.settings`만 갱신한다.
- 사이드바(`#sidebar`, 한도 패널)는 이동 중 다시 그리지 않는다. 활성 메뉴 표시만 바꾼다.

## 3. 겹친 요청 합치기와 예산 분리

- `refresh()`: 진행 중인 refresh가 있으면 새 요청을 보내지 않고 "한 번 더" 표시만 남기며, 진행 중 것이 끝나면 한 번만 더 돈다. `reloadSettings` 요구는 표시와 함께 남는다. 호출자가 기다리는 promise는 그 마지막 회차가 끝날 때 끝난다. 그래서 `/api/snapshot`은 동시에 최대 1개다.
- `/api/settings`는 `budget`을 싣지 않는다. 새 `GET /api/settings/budget`이 `consoleBudget(project)`를 준다 (`uiKnownPath`·`Sec-Fetch-Site` 검사에 같은 줄로 더한다). 클라이언트는 `병렬 수·코드 예산` 탭을 그릴 때만 받는다.

## 4. 로그 스크롤 유지

`loadLog`는 갱신마다 이미 붙은 `section`까지 `box.append(section)`으로 다시 옮긴다. 노드를 떼었다 붙이는 동안 높이가 줄면 브라우저가 `scrollTop`을 깎는다. 새로 만든 section만 붙이고, 갱신 전후로 `detail-log`의 `scrollTop`을 지킨다 (맨 아래에 있던 경우만 지금처럼 맨 아래로 따라간다). 펼친 줄은 그대로 둔다.

## 5. Task (Goal `console-nav-fast`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`console-nav` — 화면 안 이동과 겹친 요청 합치기** (deps `console-detail-tabs/detail-tabs`, 약 120줄) — 2·3·4절. 완료 조건 테스트: `TestConsoleNavigateInPage`(embed한 console.js: `/usage`를 포함한 콘솔 링크 click이 `preventDefault`와 `navigate`로 가고 수정키·`target`은 제외, `navigate`가 `pushState`·`applyRoute`·`view`를 부르고 `/api/snapshot`을 부르지 않음, `popstate`는 `pushState` 없이 `applyRoute`, 로드 시 상수 `routeTask`·`openedRoute`가 없음), `TestConsoleNavigateSettingsSave`(console.js: 이동 전 대기 저장을 `flushSettings`로 보내고 `saveBusy`·`saveQueue`가 빌 때까지 기다림, 설정 조회·409 응답은 설정 화면일 때만 `#content`를 그림), `TestConsoleNavigateDropsLateView`(console.js: `navigate`·`popstate`가 `state.serial`을 올리고 사용량·완료 응답은 `serial` 검사 뒤에만 그림, 링크 가로채기는 `state.snapshot`이 있을 때만, snapshot이 없을 때 `popstate`는 `applyRoute()`만 하고 `serial`을 올리지 않음), `TestConsoleRefreshCoalesces`(console.js `refresh`가 진행 중이면 요청 없이 다시 돌 표시만 남김), `TestConsoleSettingsBudgetSplit`(`/api/settings`에 `budget` 키 없음, `/api/settings/budget`이 limits·measured를 줌, 다른 사이트 `Sec-Fetch-Site` 거부), `TestConsoleLogKeepsScroll`(console.js `loadLog`가 새 section만 붙이고 scrollTop을 되돌림), 그리고 done 뒤 운영 세션이 브라우저로 Task 보드 → 사용량 → 설정(계정 → 역할 → 예산) → 완료를 오가며 navigation 항목이 1개로 남고, `/task/…`에서 다른 화면으로 갔다가 뒤로가기로 상세가 다시 열리고, 화면 안 이동 → 새로고침 → 곧바로 뒤로가기에서도 화면이 그 경로로 그려지고, 역할을 바꾸자마자 다른 메뉴로 가도 저장되며, 이동 중 `/api/snapshot`이 나가지 않으며, 동시에 2개 이상 나가지 않고, 한도 패널이 열린 채 남고, 펼친 로그 줄의 스크롤이 갱신 뒤 남는지 확인한다. 변경 허용 경로: `cmd/theora/console_api.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/`(index.html·views.js·console.js·console.css), 그 테스트(바뀐 JS 문자열을 고정한 기존 테스트 포함), `theora.budget.json`. touches: `cmd/theora/console_api.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/`.
   brief — 왜: 사이드바 이동마다 문서를 다시 로드해 snapshot을 2–3번 겹쳐 받고 설정은 매번 저장소를 스캔해 이동이 느리고 한도 패널·로그 스크롤이 초기화된다. 무엇을: 화면 안 이동, refresh를 한 번에 하나로, 예산을 예산 탭에서만 받기, 로그 스크롤 유지. 어떻게: `navigate`·`applyRoute`와 `popstate`, refresh 합치기 표시, `/api/settings/budget` 분리, 새 section만 append.

이 Goal의 Task는 같은 파일(`cmd/theora/console/`)을 바꾸는 G-105 `console-detail-tabs/detail-tabs`에 cross-goal dep이 있다. `graph.Ready`는 원천 Goal이 main에 착륙할 때까지 의존하는 Goal 전체를 세우므로, 이 Goal은 G-105가 착륙한 뒤 시작한다.

## 6. 다루지 않는 것

- snapshot 자체를 줄이는 일(Task 목록 0.04 s, `git` 원격 URL 프로세스 2개 0.04 s, Maestro 알림 0.03 s). 요청 수가 줄어든 뒤 다시 재서 필요하면 따로 본다.
- SSE `changed`의 서버 쪽 간격 조정. 겹친 요청 합치기 뒤에도 갱신 부담이 크면 따로 본다.
- `/api/settings/models` 결과의 서버 캐시 (문서가 남아 있는 동안 한 번이면 충분하다).
