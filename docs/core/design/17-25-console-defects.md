### 17.25 콘솔 확인 뒤 결함 (2026-10-09)

**관측 (2026-10-09, `p2-console-mockup` 뒤 실제 DB 확인).** 캡처와 목록은 `.theora/evidence/console-mockup-20261009/README.md`(1~9)다. (1) 로그 시각 칸이 `오후 5:00:40`으로 두 줄로 꺾인다. (2) gate 명령의 `tool_result` event 요약이 날 JSON이다: 엔진은 `gate.CommandResult`를 그대로 직렬화하고(`Argv`·`ExitCode`·`Stdout`·`Stderr`·`Duration`, `Stdout`은 `[]byte`라 base64) `engine.BriefEventSummary`는 소문자 `stdout`만 찾으므로 payload 전체를 자른다. (release의 git·gh 기록은 소문자 `argv`·`exit_code`·문자열 `stdout`이라 해당하지 않는다.) (3) 프로젝트 화면 Goal 표와 사용량 Goal별 탭이 slug 순이다 (`store.Goals`의 `ORDER BY id`). (4) 설정을 처음 열거나 메뉴를 바꾸면 5~10초 빈 화면이다: `/api/settings`가 응답 전에 codex·xai 모델 후보를 네트워크로 차례로 묻는다(각 10초 상한). (5) 390px에서 완료 표의 `제목` 칸이 폭 0으로 접히고 머리가 `Attempt`와 겹친다. (6) 완료 표 ID 칸이 테두리 버튼(`taskLink`)으로 그려진다, Provider 계정 그룹 표들의 열 폭이 서로 다르다, Provider 계정 맨 아래 `UI 종료` 버튼이 남아 있다. 사용자 추가 (7) 사이드바 한도 목록을 펼쳐 내려 두면 SSE `changed`마다 `quotas()`가 `#quota-card` 전체를 다시 그려 스크롤이 맨 위로 돌아간다. (8) 한도 목록의 새로고침은 글자 없는 아이콘 버튼으로, 따로 있는 `<provider> 선택` 버튼은 없애고 계정 카드를 누르면 그 계정이 선택된다. (9) 리셋 표시는 남은 시간 `4일 3시간 후`와 절대 시각 `10/14 12:47`을 함께 보인다.

기능·경로는 §17.11-2·§17.24 그대로이며 아래만 바꾼다. 상대 시각 규칙(§17.24-1)은 리셋 표시(17.25-6)를 빼고 그대로다.

#### 17.25-1 시각 표기

- `views.js`에 `clock(at)` = 지역 시각 24시간 `HH:MM:SS`(두 자리 0 채움)와 `stamp(at)` = `YYYY-MM-DD HH:MM`(24시간, 0001·빈 값은 `—`)을 둔다. `Intl`·`toLocale*String`으로 시각을 만들지 않는다 (숫자 천 단위 구분의 `toLocaleString`은 그대로).
- 로그 event 줄의 시각은 `clock`, `title`은 `stamp`. 시각 칸은 `white-space: nowrap`, 고정폭.

#### 17.25-2 명령 결과 요약

- `engine.BriefEventSummary`의 `tool_result`가 payload 최상위에 `Argv`(문자열 배열)와 `ExitCode`(정수)를 함께 가지면 명령 결과로 본다: 글은 `<argv를 공백으로 이은 것> · exit <n>`에 `Duration`(나노초 정수)이 0보다 크면 ` · <time.Duration.Round(time.Second).String()>`(예 `go test ./... · exit 0 · 2m3s`), 160자에서 자른다. label은 exit 0이면 `결과`, 아니면 `실패`. `Stdout`·`Stderr`는 요약에 넣지 않는다 (`원본` 보기와 gate 출력 파일에 있다). 그 밖의 `tool_result`(agent tool의 `output`·`stdout` 등)는 지금 그대로다. 콘솔과 briefer 로그 tool이 같은 함수를 쓰므로 둘 다 바뀐다.
- `views.js eventChip`은 label `실패`도 오류 색으로 칠한다.

#### 17.25-3 Goal 순서

- `/api/snapshot`의 `goals`는 열린 Goal(상태가 `done`·`closed`가 아닌 것)이 먼저, 그 안과 나머지 안에서 각각 `seq` 큰 것(최근)부터. `seq`가 0이면 각 묶음 맨 뒤 slug 순. 프로젝트 Goal 표·보드 Goal 선택은 이 순서를 그대로 쓴다. `tasks` 순서와 `store.Goals`(CLI `status`가 쓰는 slug 순)는 바꾸지 않는다.
- `/api/usage?by=goal`의 `rows`도 같은 순서다. 목록에 없는 id(예약 Goal 등)는 맨 뒤 slug 순. `total`은 그대로.

#### 17.25-4 설정의 모델 후보는 나중에 채운다

- `/api/settings`는 네트워크를 쓰지 않는다: `models`는 provider마다 보관 목록과 지금 설정된 역할 모델을 합쳐(중복 없음, 정렬) `{id,context_tokens,listed}`로 돌려준다. 창은 표와 보관 Codex 카탈로그이며 조회 전 listed는 전부 false다. `c.models`를 부르지 않고 `status`도 없다. `models_shown`은 설정 배열 그대로다 (§17.31).
- 새 `GET /api/settings/models`(GET 허용 경로·`Sec-Fetch-Site` 검사는 `/api/settings`와 같고, `ui.go`에서 `/api/settings`처럼 `control`의 handler로 보내 주입된 `c.models`를 쓴다): `{"codex":[{id,context_tokens,listed}],"claude":[…],"xai":[…],"status":{codex:{ok,error?},claude:{ok,error?},xai:{ok,error?}}`. codex·claude·xai 후보 조회(`c.models`)는 차례로 하고(goroutine을 더하지 않는다, §3.2) 각 10초 상한·NoRefresh는 그대로, 결과에 설정된 역할 모델을 합쳐 정렬한다. 실패는 설정값만 남기고 listed false와 scrub한 한 줄 사유를 보낸다. 성공한 빈 목록은 ok true다. Codex 카탈로그와 목록은 프로세스 메모리에 마지막 것만 보관한다 (§17.31). 화면은 이 응답을 기다리지 않으므로 느려도 빈 화면이 되지 않는다.
- `console.js`: 설정은 `/api/settings`만 받아 바로 그린다. Role·모델 탭이면 그린 뒤 `/api/settings/models`를 페이지당 한 번 받아 `state.settings.models`에 넣고 각 항목의 `datalist`만 후보의 `.id`로 다시 채운다 (입력값·편집 중인 카드·저장 버튼 상태는 건드리지 않는다). §17.31의 선택형 화면에서는 `새 모델 갱신` 버튼으로 이 페이지당 한 번 규칙을 명시적으로 다시 실행한다. 실패하면 조용히 설정된 모델만 남긴다. Provider 계정·알림 탭은 후보를 받지 않는다.

#### 17.25-5 좁은 화면과 작은 결함

- 폭 640px 미만에서도 보드·완료 표는 열을 숨기지 않는다. Goal·Task는 ID 위·제목 아래 두 줄이고 Task는 최소 200px의 유일한 가변 열이다. 고정 열은 저장 폭을 바꾸지 않고 최소 폭까지 비율대로 줄며 표는 영역 폭 100%를 쓴다. 최소 폭 합(상태별 508·Goal별 388·완료 570px)보다 영역이 좁을 때만 표 래퍼 안 가로 스크롤을 허용한다. 상세 분할·열 조절·저장은 §17.24-3이다.
- 완료 표 Task 칸 첫 줄 ID는 보드처럼 고정폭 흐린 글자이며 버튼이 아니다 (행 전체가 상세를 연다).
- Provider 계정 그룹 표는 같은 열 폭: `table-layout: fixed`, `계정` 34%, `동작` 200px, `상세`는 나머지.
- 설정 본문의 `<hr>`와 `UI 종료` 버튼을 없앤다 (`POST /ui/stop` 경로는 그대로).

#### 17.25-6 한도 목록 (사이드바)

- **스크롤 유지.** `quotas()`는 새 HTML이 직전에 그린 것과 같으면 DOM을 건드리지 않는다. 다르면 `#quota-list`의 `scrollTop`과 펼침 상태를 기억했다가 다시 그린 뒤 되돌린다. 접힌 사이드바의 popover도 같다.
- **새로고침.** `#quota-list` 머리 오른쪽의 30×30 아이콘 버튼(`icons.refresh`, 글자 없음, `aria-label`·`title` `한도 새로고침`). 조회 중에는 `disabled`·`aria-busy="true"`·`title` `조회 중…`이고 아이콘이 돈다 (`prefers-reduced-motion: reduce`면 돌지 않음). 엔진이 꺼져 있으면 지금처럼 `disabled`·`엔진이 꺼져 있음`.
- **선택.** `<provider> 선택` 버튼을 없앤다. 계정 카드는 `data-quota="<계정 key>"`이고 누르거나 Enter·Space를 누르면(`tabindex="0" role="button"`) 그 계정이 접힌 카드에 보이는 계정이 된다 (`localStorage` `quota`에 key). 선택된 카드는 accent 테두리. 카드 안 링크(`계정 연결 설정 →`)는 링크로 동작한다. `quotaChoice(rows, choice)`는 key가 같은 행, 없으면 choice를 provider로 보고 지금 규칙(연결된 active 계정, 첫 계정), 그것도 없으면 첫 행이다 (예전에 provider를 기억한 값도 그대로 쓴다).
- **리셋 표시.** `views.js resetText(at)` = `<남은 시간> 후 · <MM/DD HH:MM>`. 남은 시간은 1일 이상이면 `n일 n시간`(시간 0이면 `n일`), 1시간 이상이면 `n시간 n분`(분 0이면 `n시간`), 그 아래는 `n분`(1분 미만은 `1분 이내`). 이미 지났으면 `리셋 지남 · <MM/DD HH:MM>`, 값이 없으면(0001·빈 값) `—`. 사이드바 창 줄(`quotaWindows`, 계정 카드도 이것으로 창을 그린다), 사용량 계정별 표의 `리셋` 칸, 계정 패널의 `리셋 · <라벨>` 값이 모두 이것을 쓴다. 계정 카드의 창별 `<라벨> 리셋 <절대 시각>` 줄은 창 줄과 겹치므로 없앤다.

#### 17.25-7 완료 조건과 변경 허용 경로

Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). Go `httptest`의 API 응답과 제공되는 정적 자원 문자열로 단언한다. Goal이 끝나면 운영 세션이 새 바이너리의 UI로 1440×900 밝은·어두운 테마와 390px에서 1~9를 다시 확인하고 캡처를 `.theora/evidence/`에 남긴다.

1. **`console-data`** (17.25-2·3·4). 완료 조건: `TestBriefEventSummaryCommand`(`core/engine`: `gate.CommandResult`를 `json.Marshal`한 payload — `Stdout`에 여러 줄 — 의 label `결과`와 글 `go test ./... · exit 0 · 2m3s`, ExitCode 1이면 label `실패`, `Duration`이 0이면 ` · exit 0`에서 끝남, 글에 stdout 내용과 base64가 없음, 기존 agent `tool_result` 요약은 그대로), `TestConsoleGoalOrder`(차례로 등록한 Goal 넷 — 첫째 done, 둘째 open, 셋째 closed, 넷째 open — 으로 `/api/snapshot` `goals`가 넷째·둘째·셋째·첫째, `/api/usage?by=goal` `rows`가 같은 순서), `TestConsoleSettingsSkipsModels`(`c.models`가 불리면 실패하는 함수로 `/api/settings`가 설정된 모델만 돌려줌, `/api/settings/models`는 `c.models` 결과와 설정 모델을 합쳐 돌려줌, `console.js`에 `/api/settings/models`가 있음). `/api/settings`의 `models`가 후보를 담는다고 단언하던 기존 테스트는 새 경로로 옮긴다. 변경 허용 경로: `core/engine/brief_log.go`, `core/engine/brief_log_test.go`(새 파일 가능), `cmd/theora/console*.go`, `cmd/theora/ui.go`(`/api/settings/models`를 `control`로 보내는 줄만), `cmd/theora/telegram_settings.go`, `cmd/theora/console/console.js`·`views.js`(17.25-2의 `eventChip`, 17.25-4의 받기만), `cmd/theora/console*_test.go`, `cmd/theora/telegram*_test.go`.
2. **`console-view`** (17.25-1·5·6·8, 의존 1). 완료 조건: `TestConsoleClockFormat`(자산에 `toLocaleTimeString`·`toLocaleDateString`이 없고 `views.js`가 `clock`·`stamp`를 `getHours`·`padStart`로 만들며 로그 줄이 `V.clock(`을 씀, `console.css`의 로그 시각 규칙에 `nowrap`), `TestConsoleNarrowTables`(`console.css`에 `@media (width < 640px)`의 `narrow-hide` 숨김, `doneTable`·`boardTable`·`taskRow`의 Goal·Attempt·Commit·Touches·갱신 칸에 `narrow-hide`가 있고 완료 칸에는 없음), `TestConsoleSmallFixes`(`doneTable`이 `taskLink`를 쓰지 않음, `provider-table`에 `table-layout:fixed`, 자산에 `UI 종료` 없음), `TestQuotaListControls`(자산에 ` 선택</button>` 없음, 새로고침 버튼에 `aria-label="한도 새로고침"`이 있고 버튼 안에 글자 없음, 계정 카드에 `data-quota=`와 `tabindex="0"`, `quotas()`에 직전 HTML 비교와 `scrollTop` 되돌림), `TestQuotaResetText`(`views.js`에 `export function resetText`와 `일`·`시간`·`분`·`리셋 지남`, `quotaWindows`·`accountUsage`·`accountPanel`이 `resetText(`를 쓰고 `quotaDetails`는 창을 `quotaWindows(`로만 그리며 창별 `리셋 ${esc(stamp(` 줄이 없음, 자산에 `리셋 ${relative(` 꼴이 없음), `TestDetailPanelLayout`(`console.css`의 `#detail` 규칙에 `overflow:hidden`과 세로 flex, `#detail-log` 규칙에 `flex:1`과 `overflow:auto`, `#detail`·`#detail-log`·`#detail-overview`·`#detail.expanded` 규칙(900px 미만 미디어 규칙 안 포함)에 `calc(100vh`가 없음 — 설정 화면 등 다른 규칙은 검사하지 않는다, 자산에 `id="log-tools"`가 없음, `index.html`의 탭 `nav` 안에 `id="raw"`, `console.js`가 탭 전환 때 `raw` 버튼의 `hidden`을 바꿈, 상세 머리에 `<details id="task-compose"`와 그 안 `.compose-row`에 `task-message`와 `answer`·`tell` 동작 버튼, `localStorage`의 `compose`). 기존 console 테스트는 셀렉터가 바뀌면 같은 PR에서 맞춘 뒤 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*_test.go`.

#### 17.25-8 Task 상세 패널 배치 (사용자 추가, 2026-10-09)

**관측.** 상세 패널(`#detail`)이 통째로 스크롤되고(`overflow:auto`) 그 안의 로그 상자(`#detail-log`, `max-height: calc(100vh - 290px)`)도 스크롤해 오른쪽에 스크롤 막대가 둘 생긴다. `원본` 버튼이 탭 줄 아래 따로 한 줄을 차지하고, `답변 · 지시` 입력칸은 배지 줄의 `지시`·`답변` 버튼과 떨어져 큰 칸으로 늘 펼쳐져 있다.

- **스크롤 하나.** `#detail`은 높이가 본문에 맞는 세로 flex이고 자신은 스크롤하지 않는다(`overflow: hidden`). 머리(맥락·제목·배지 줄), 입력 칸, 탭 줄은 고정이고, 보이는 탭 본문(`#detail-log` 또는 `#detail-overview`)만 `flex: 1; min-height: 0; overflow: auto`로 남은 높이를 채운다. `calc(100vh …)` 높이 계산은 없앤다. 확대·900px 미만 덮기에서도 같다. 로그의 "맨 아래면 따라가기" 규칙(§17.11-2)은 `#detail-log` 기준 그대로다.
- **`원본`은 탭 줄 오른쪽.** `#raw` 버튼을 탭 줄(`#detail nav`) 안 오른쪽 끝으로 옮기고 따로 있던 `#log-tools` 줄은 없앤다. `로그` 탭일 때만 보이고 `개요` 탭이면 `hidden`. 동작(켜면 accent, `aria-pressed`)은 그대로다.
- **입력 한 줄과 접기.** 답변·지시 입력은 배지 줄 아래 `<details id="task-compose">` 한 칸이다. `summary`는 `답변 · 지시`(흐린 글자, `▸`/`▾`). 펼치면 한 줄(`.compose-row`, flex): 왼쪽 `textarea#task-message`(`flex: 1`, 2줄 높이, 세로 크기 조절만), 오른쪽에 그 Task에서 쓸 수 있는 보내기 버튼 — needs_input blocked면 accent 채움 `답변`, running이면 테두리 `지시` (조건은 §17.11-2 그대로). `재시도`는 텍스트가 필요 없으므로 배지 줄 오른쪽에 남는다. 쓸 수 있는 보내기 동작이 없고 입력이 비었으면 `#task-compose`를 숨긴다. 처음 상세를 열 때 `답변`을 쓸 수 있으면 펼친 채, 아니면 직전 펼침 상태(`localStorage` `compose`, 없으면 접힘)로 연다. SSE 갱신은 `#task-compose`·`textarea` 노드와 입력 중인 글, 펼침 상태를 바꾸지 않는다 (지금 `task-message` 규칙과 같다).

