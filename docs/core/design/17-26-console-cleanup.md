### 17.26 콘솔 정리 (위쪽 막대·엔진 버튼·사용량 기본 탭·Role 두 열)

**사용자 요청 (2026-10-09, `p2-console-polish` 확인 뒤).** (1) release할 것이 없을 때 위쪽 막대의 `Release · 보낼 변경 없음` 칩은 필요 없다. (2) 위쪽 막대의 `● running`도 필요 없다. (3) `엔진 정지`·`엔진 시작`을 누르면 `저장되었습니다.`가 뜨고, 버튼과 상태는 페이지를 새로고침해야 바뀐다 — 문구 없이 화면이 스스로 바뀌어야 한다. (4) 사용량은 `계정별` 탭이 기본이다. (5) 설정 Role·모델은 카드를 한 열로 쌓아 오른쪽이 비므로 두 열로 놓는다.

**원인 (3).** `writeAction`은 `ui-stop`·`ui-restart`가 아닌 모든 동작 뒤에 `저장되었습니다.`를 쓴다. 엔진 정지는 신호 파일을 쓰고 바로 200을 돌려주며, 시작은 자식 프로세스를 띄우자마자 200이다. 그 직후 `refresh()`의 snapshot은 아직 이전 상태이고, 엔진 상태가 실제로 바뀌는 때는 UI의 wake 연결 감시(재시도 10초·대체 60초) 뒤의 SSE `engine`에 달려 있어 바로 다시 그려지지 않는다.

#### 17.26-1 release 칩

- `views.js releaseChip`은 `state`가 `nothing_to_release`이면 `null`이다 (칩을 숨긴다). 다른 상태와 24시간 규칙(§17.21-3)은 그대로다. 프로젝트 화면 release 카드는 지금처럼 그린다.

#### 17.26-2 엔진 상태와 버튼

계약 0 실행 제어는 [run-control 6절](../../design/run-control.md#6-콘솔)대로 유지한다. 계약 1에는 `#run-mode`와 옛 전역 실행 버튼이 없다. 프로세스 켜기/끄기와 UI 재시작은 헤더의 늘 보이는 엔진 상태 버튼 메뉴에 둔다 (§17.11-1). 설정의 프로세스 종료 카드는 없앤다.

- 위쪽 막대 `#engine`은 항상 보이는 메뉴 버튼이다. 점과 `엔진 실행 중`·`엔진 재시작 중`·`엔진 꺼짐`, 요청 대기 중 `켜는 중…`·`끄는 중…`을 보이고 기존 진단 `title`(revision·UI·restarts·last exit·pid)을 유지한다. header 밖 native popover에 상태별 켜기/끄기 하나와 UI 재시작을 두며 열림·닫힘의 ARIA를 동기화한다.
- 성공 확인 알림은 띄우지 않는다 (일반 버튼 동작·provider 계정 순서 저장도 같다). 실패는 오류 토스트다. 본문 위 알림 줄 대신 헤더 아래 오른쪽에 겹치는 `#toasts` 스택을 쓴다 ([console-toast §0](../../design/console-toast.md)).
- 요청이 성공하면 메뉴의 엔진 켜기/끄기를 `disabled`로 두고 헤더 상태 글자를 `켜는 중…`/`끄는 중…`로 바꾼 뒤, 1초마다 `refresh()`로 snapshot을 다시 받아 엔진 상태가 목표(`engine-start`면 `state` `running`이고 `restarting` 아님, `engine-stop`이면 `stopped`)가 되면 멈추고 그 snapshot으로 버튼·상태를 그린다. 30초 안에 되지 않으면 멈추고 그때 snapshot대로 그린다 (key `engine` 오류 토스트에 `엔진 상태가 아직 바뀌지 않았습니다`; 실행 제어를 다시 누르면 그 key만 닫는다). 기다리는 중 SSE 갱신이 버튼을 다시 그려도 `켜는 중…`/`끄는 중…` 표시를 유지한다 (`state.enginePending`).

#### 17.26-3 사용량 기본 탭

- `/usage` 첫 화면은 `계정별` 탭이다 (`state.usage` 처음 값 `account`. §17.37에서 계정별 탭을 없애 처음 값은 `goal`). 다른 탭으로 바꾸는 동작과 위쪽 요약(`/api/usage?by=goal`의 합계)은 그대로다.

#### 17.26-4 Role·모델 두 열

- `.settings-body`를 container(`container-type: inline-size`)로 두고, 본문 폭이 900px 이상이면(`@container (width >= 900px)`) `.role-grid`는 flex 행과 독립 `.role-col` 두 열(각 열 `display:flex; flex-direction:column; gap:16px; flex:1 1 0; min-width:0`, 전체 최대 폭 1,136px, 간격 16px, 카드 위쪽 정렬)이다. 역할 카드는 일곱이다. 왼쪽은 Implementer·Maestro·Designer, 오른쪽은 Reviewer·Briefer이고 Curator·Retro는 각각 렌더할 때 예상 높이(카드마다 2 + 모델 줄 수)가 낮은 열의 아래에 붙는다(같으면 왼쪽). 렌더 사이에는 열이 고정이라 한쪽을 펼쳐도 다른 쪽은 움직이지 않는다. 그보다 좁으면 `.role-col { display: contents }`로 wrapper를 없애고 한 열 grid(최대 560px)에 카드 order 1~7로 Implementer·Reviewer·Maestro·Designer·Briefer·Curator·Retro를 놓는다 (§17.31-2). 보일 모델 카드는 `.role-grid` 밖 위의 전체 폭 카드다. 1440×900에서 본문은 약 950px라 두 열이 된다 (사이드바 240px·설정 메뉴 200px).

#### 17.26-5 완료 조건과 변경 허용 경로

Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). Goal이 끝나면 운영 세션이 새 UI로 1~5를 실제로 확인한다.

1. **`console-tidy`** (17.26-1~4). 완료 조건: `TestConsoleTopBarQuiet`(`views.js releaseChip`/`releaseShown`이 `nothing_to_release`를 숨기는 분기를 가짐, `console.js header`가 running·재시작 아님일 때 `#engine`을 숨기고 revision `title`을 엔진 버튼에 둠), `TestConsoleEngineActionWaits`(`console.js`에 `enginePending`, `시작 중…`·`정지 중…`, 1초 간격 다시 받기와 30초 상한, `engine-start`·`engine-stop`에서 `저장되었습니다.`를 쓰지 않는 분기, 목표 판정 — start는 `state==='running'`이고 `!restarting`, stop은 `state==='stopped'` — 이 한 함수에 있고 도달·시간 초과 두 경우 모두 `enginePending`을 지우는 분기, `header`가 `enginePending`이 있으면 버튼을 `disabled`와 pending 글자로 그리는 분기), `TestConsoleUsageDefaultAccount`(`console.js` 처음 상태에 `usage:'account'`), `TestRoleGridTwoColumns`(`console.css`에 `.settings-body`의 `container-type:inline-size`, `@container (width >= 900px)` 안 `.role-grid`의 `repeat(2,minmax(0,1fr))` 두 열 규칙, 그 밖의 한 열 `max-width:560px` 규칙). 기존 테스트(`console_mockup_test.go`의 `.role-grid` 문자열 등)는 새 규칙에 맞춰 고친 뒤 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*_test.go`.

