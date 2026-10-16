# 콘솔 헤더·도구 줄·설정 화면을 정리한다 (console-regroup)

위쪽 막대에는 화면 제목, 상태 카운터, 전역 버튼(엔진 메뉴·테마·받은편지함)만 둔다. 화면마다 쓰는 조작(필터, 보기 전환, 요약, `Goal 추가`, `비교 만들기`, 선택 프로젝트 실행 제어)은 표 바로 위 도구 줄로 모은다. 엔진 켜기/끄기와 UI 재시작은 헤더의 엔진 메뉴 하나로 옮긴다. 쓰지 않는 운영 페이지는 지운다. 패널 머리, 설정 메뉴, Provider 계정 표도 정리한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** "헤더의 cli status 는 유저가 볼 일이 없을것같으니 없애는게 나을것같아. 'igor theora 태스크 선택 실행' 이라고 뜨는 저 작은 status도 뭔지 모르겠네. 방금 넣은 테이블 필터, 테이블보다 헤더에 더 가까운게 좀 별로기도 하고, 디자인도 영 별로네. 프로젝트 선택하면 프로젝트명이 두번 나오는것도 고치고 싶고. 비교 페이지도, 헤더에 '비교 만들기' 가 있는것보단, 메인 페이지쪽에 있는게 더 일관성 있을것 같네. 사용량쪽 탭도 마찬가지고. 운영 페이지는 뭘 위한 페이지인지 잘 모르겠어. 프로젝트 우측패널의 목표/개요 에서 우상단의 두 아이콘이 한 줄을 다 먹기보다는 타이틀과 같은 줄을 사용했으면 좋겠어. 프로젝트명이 두번 표시되는것도 고치고 싶고. 골 설계 버튼 제거하고, 그냥 골 제목 누르면 이동하게 하자. 설정은 페이지 내부에 또 메뉴패널이 있잖아. 스크롤 내려도 메뉴는 고정되어있는게 맞다고 봐. 엔진끄기/UI종료 버튼이 매 설정페이지마다 있는건 이상해. 엔진 꺼져있는데 엔진켜기가 아니라 엔진끄기로 남아있는것도 이상해. UI는 종료버튼 대신 재시작버튼이 있는게 낫지 않을까? 프로바이더 계정의 claude 쪽, api키 추가 버튼이 새로 들어가서 UI가 찌그러졌어. 수정하는김에 테이블 구조도 좀 손보고싶어."

**운영자 결정 (같은 날 질문 답).**
- 운영 페이지: 없앤다. retro는 화면 없이 store를 읽고 결과는 받은편지함 회고 카드로 온다.
- 엔진 켜기/끄기·UI 재시작: 헤더 오른쪽의 엔진 상태 버튼을 누르면 열리는 메뉴에 둔다. 메뉴에는 상태에 맞는 `엔진 켜기` 또는 `엔진 끄기` 하나와 `UI 재시작`이 있다.
- Provider 계정 표: "사용량 바 아래쪽으로 리셋정보 넣고, 상세는 플랜명과 구독만료시점, 크레딧이 있는 경우 크레딧 정보까지만. 계정 추가는 테이블 밖으로 빼서 버튼클릭 -> 프로바이더 선택 흐름으로 계정 추가할 수 있도록 변경. 크레딧 사용은 provider별이 아니라 계정별 설정으로."

**추가 요청 (운영자, 같은 날, 등록 뒤 Task 보드 스크린샷 3장).** "goal id와 제목을 두줄로 표시할거면 id가 위로, 제목을 아래로. 그렇다면 태스크도 마찬가지로 ID 와 제목을 따로 두지 말고 ID가 위로, 제목을 아래로. 제목 아래에는 project를 넣지 않음. 전체 시작, 종료 같은건 글자로 넣지 말고 아이콘으로. 테이블은 항상 전체 width를 다 차지하고, 내부에서 컬럼만 움직였으면 좋겠네. 패널 열렸을때 위로 덮지 말고 왼쪽으로 밀어. 상태별 테이블에서도 attempt, touches, 갱신은 컬럼에서 빼자. 그리고 상태별 테이블인데 컬럼에 상태가 또 있어. 차라리 진행중인 단계를 표시하는게 나아. 그리고 '종료'버튼이 '상태'에 있는것도 이상하고."

**추가 요청 2 (운영자, 같은 날, header-engine 착륙 뒤).** "UI 재시시작 버튼에 ai slop 마냥 한쪽 테두리만 색칠해놨어... 이거없애줘. 다른 세련된 버튼 많은데 왜 저러는거야."

**관측 (main aec60371, 1440×900 headless Edge 캡처, 실제 DB).**
- 위쪽 막대 `#top-right`(`index.html:44-50`)에 `CLI status` 링크(`/status` 새 탭)가 있다. 실행 계약 1에서는 `#run-mode` 칩이 `<프로젝트명> · Task 실행 선택`으로 뜨고(`console.js:355-356`), 정보도 조작도 없다.
- Task 보드에서 프로젝트를 고르면 제목이 `Task 보드 · igor-theora`이고(`console.js:85`), 막대 안 `#project-operations`가 다시 `<strong>igor-theora</strong>`를 붙인다(`console.js:47-52`). 이 때문에 1440px에서 카운터가 `Pendi`에서 잘린다. 자동시작 설명 `기본 OFF · ON 이후 새 …`도 막대 안에서 잘린다.
- 필터 줄 `#filters`(`console.css` `padding:12px 16px`)는 위쪽 막대 바로 아래에 붙는다. 표는 그 아래로 떨어져 있어서 필터가 표보다 막대에 가까워 보인다. 프로젝트 선택(30px), 보기 버튼(segments 32px), 검색(30px)의 높이와 테두리가 서로 다르다.
- 표 열은 `table.js`의 `columns`·`screens`가 정한다. 상태별은 `goal,id,title,status,attempt,touches,updated`, Goal별은 `id,title,status`, 완료는 `goal,id,title,attempt,commit,completed`다. `goalCell`(`views.js:145`)은 첫 줄에 Goal 제목, 둘째 줄에 `G-<n>`을 둔다. 제목 칸 아래에 프로젝트명(`project-origin`)이 붙는다(`views.js:197`). 상태별 표인데도 상태 칸이 다시 상태 배지와 보조 문구를 보인다. 계약 1의 Task `시작`/`종료` 글자 버튼(`taskExecution`)과 계약 0의 `▶|` 버튼(`untilButton`)이 상태 칸 안에 있다. Goal 묶음 띠와 프로젝트 실행 제어의 `전체 시작`·`전체 종료`(`bulkExecution`), 계약 0의 Goal `시작`/`종료`(`goalGroup`)도 글자 버튼이다. 현행 설계는 상세가 열려도 열을 숨기지 않고 좁아진 래퍼에서 가로 스크롤한다고 정한다(`docs/core/design/17-24-console-layout.md:31,35`). 그래서 1440px에서 상세를 열면 표 오른쪽이 잘려 패널이 표를 덮은 것처럼 보인다. 콘솔 아이콘 집합(`views.js:69` `icons`)에는 시작·종료 아이콘이 없다.
- header-engine 착륙(02ea8a6c) 뒤 엔진 메뉴 항목 `엔진 끄기`·`UI 재시작`은 테두리 있는 `.btn` 두 개를 세로로 쌓은 모양이다(`#engine-menu .btn{justify-content:flex-start}`). `UI 재시작`을 누르면 뜨는 `UI 재시작 중` 토스트를 포함해 모든 토스트가 왼쪽에만 3px 색 막대를 둔다(`.toast{…border-left:3px solid var(--accent)…}`, `.toast-error{border-left:3px solid var(--warn)…}`). 로그의 열린 run 머리(`.run-open .run-heading{border-left:3px solid var(--accent)}`)와 중첩 run 머리(`.run-nested-heading{…border-left:3px solid var(--line)…}`)도 같은 한쪽 색 막대다.
- 빈 Task 표에도 가로 스크롤 막대가 생긴다. 보드 열 기본 폭 합은 320+64+320+210+80+140+100 = 1234px이다. `tableFrame`이 이 합을 표 `width`로 주는데(`table.js`), 1440px 화면의 표 영역은 약 1168px라서 넘친다.
- 사용량의 보기 버튼(`Goal별·역할별·모델별`)과 요약, 프로젝트의 `Goal 추가`와 요약, 비교의 `비교 만들기`가 위쪽 막대 안 `#page-tools`·`#page-summary`에 들어간다(`console.js:135-142,646-647,668-669,1407`).
- 사이드바 `운영`(`/ops`)은 retro 지표 표(`gate_failed@…`, `implement_runs@…`)를 보인다(`console.js:639-640`, `GET /api/retro/metrics`, `console_api.go:57,88,180`). retro 엔진은 `Store.RetroMetrics`를 직접 부르며(`core/engine/retro_packet.go:28`), CLI `theora retro metrics`도 있다(`main.go:251`).
- 프로젝트 패널(`views.js` `projectPanel`)은 `.detail-context`(점 + 프로젝트명)와 `<h2>`(프로젝트명)로 이름을 두 번 보인다. 확대·닫기 아이콘 `.detail-toolbar`(`console.css` `display:flex;justify-content:flex-end`)가 한 줄을 다 쓴다. Task 상세 `#detail`도 같은 `.detail-toolbar`를 쓴다. Goal 행마다 `Goal 설계` 버튼(`data-goal-open`)이 있고, 누르면 그 Goal의 첫 Task 상세를 Goal 탭으로 연다(`console.js:1604`).
- 프로젝트 표의 이름 칸이 `igor-theora운영 대상`처럼 이름과 붙어 보인다.
- 설정 왼쪽 메뉴 `.settings-nav`는 본문과 같이 스크롤되어 사라진다. 모든 설정 탭의 끝에 `.settings-exit` 카드(`엔진 끄기`·`UI 종료`)가 있다(`views.js:579`). 엔진이 꺼져 있어도 `엔진 끄기`로 남는다. 계약 1에서 `POST /engine/start`는 409다(`console_write.go:181`→`runControl`). 꺼진 부모를 띄우는 길은 `/execution` 쓰기의 `launchExecution`(플래그 없는 `run`, `console_execution.go:250-260,287`)뿐이다. `POST /ui/restart`는 자동 교체 판정(`next_ready` 15초 유지)이 아니면 409다(`console_lifecycle.go:39-44`).
- Provider 계정(`views.js` `accountGroups`·`accountRow`)은 머리 표 하나와 provider마다 표 하나(머리 높이 0)로 되어 있다. provider 띠에 `한도 뒤 크레딧 사용`·`계정 추가`·(Claude만) `API 키 추가`가 함께 들어가서 Claude 띠만 정렬이 어긋난다. 열은 `계정`·`사용량`·`리셋`·`상세`(배지·account id·연결·플랜·토큰 만료·구독 만료)·`동작`이다. 크레딧 허용은 `.theora/config/credits.json`의 provider 키(`{"claude":false,"codex":false,"xai":false}`)이고, 엔진의 `skipWindow`가 `readCreditsIfChanged()[provider]`로 읽는다(`quota_skip.go`). `POST /provider/credits {provider, allow}`(`console_order.go`)가 쓴다. `GET /api/quotas` 행(`consoleQuotas`, `console_settings.go:24-55`)에는 계정 key별 `kind`·`plan`·`credits`(잔액 문자열)·`credit_state`·창이 있다. 계정 목록은 `readAccountOrder`(`account_files.go:140-160`)가 정한다. 자격 파일로 찾은 계정을 accounts.json 순서로 정렬하며, accounts.json에 없는 계정도 뒤에 붙는다. accounts.json은 순서 파일이지 계정 목록이 아니다. `건너뜀`·`크레딧` 칩(`views.js:351`)과 건너뛰기 진단 로그(`quota_skip.go:147`)도 provider 키로 크레딧 설정을 읽는다. 계정 행 순서 변경(드래그·Alt+↑↓, `console.js:889,928,981,1633`)은 `tbody` 하나에 provider 하나의 행만 있다고 가정한다.

**바뀐 뒤.**

1. **위쪽 막대.** 화면 제목 → (Task 보드·완료만) 상태 카운터와 `완료 n →` → 오른쪽 `#top-right`(엔진 메뉴 버튼, 테마, 종) 순서다. `CLI status` 링크는 없다(`/status` 텍스트 경로는 그대로). 계약 1에서는 `#run-mode` 칩이 없다. 계약 0의 칩과 실행 버튼은 지금과 같다. Task 보드·완료 제목은 화면 이름만 쓴다(`Task 보드`, `완료`). 프로젝트는 도구 줄의 선택 상자가 보인다. 다른 화면 제목은 지금과 같다. 1440px 이상에서 한 줄이다.
2. **엔진 메뉴.** `#engine`은 늘 보이는 버튼이다. 내용은 점과 글자다: `엔진 실행 중`(running이고 재시작 중 아님), `엔진 재시작 중`, `엔진 꺼짐`(stopped). 요청을 기다리는 동안에는 `켜는 중…`·`끄는 중…`이다. 누르면 메뉴가 열린다(`aria-haspopup="menu"`, `aria-expanded`). 위쪽 막대는 `overflow:auto`라서 그 안의 절대 위치 메뉴는 잘린다. 그래서 메뉴는 native `popover`(top layer) 요소로 두고, 열 때 버튼의 `getBoundingClientRect()` 아래 오른쪽 맞춤으로 `position:fixed` 좌표를 준다. 메뉴 항목은 꺼져 있으면 `엔진 켜기`, 아니면 `엔진 끄기` 하나와 `UI 재시작`이다. Esc와 바깥 클릭은 popover의 기본 닫기로 처리하고, 항목을 고르면 닫힌다. 툴팁(revision·UI revision·restarts·last exit·pid)은 지금 `#engine` 툴팁과 같다.
   - `엔진 끄기`는 지금의 `POST /engine/stop`이다.
   - `엔진 켜기`는 `POST /engine/start`다. 계약 0이면 지금처럼 `start`의 별칭이다. 계약 1이면 부모가 살아 있을 때 409 `엔진이 이미 실행 중이다`이다. 아니면 `/execution` 쓰기와 같은 경로(`executionEngine` → `launchExecution`, 플래그 없는 `run --project <path>`)로 부모를 띄우고 준비를 기다린 뒤 200을 준다. 잠금은 `/execution`과 같다. `c.mu`를 잡고 `executionEngine`과 프로세스 표를 다룬다. 계약 0의 실행 파일 잠금(`lockExecutionControl`)은 잡지 않는다. 새 부모가 그 잠금을 잡기 때문이다(`execution_contract.go:204`). `c.mu`가 준비 대기까지 잡혀 있으므로 동시 요청은 차례로 처리된다. 첫 요청이 부모를 하나 띄우고 준비 뒤 200이며, 다음 요청은 부모가 살아 있어 409다. 부모 기동이 실패하면 500과 오류 문구다. 플래그 없는 run은 기존 냉기동 규칙대로 Task 선택과 자동시작을 비우고 generation을 올린다(`execution_contract.go:258`). 그래서 엔진 켜기 뒤에는 아무 Task도 돌지 않고 자동시작은 OFF다. 지금 `/execution`으로 꺼진 엔진을 시작할 때도 같다. 메뉴 항목의 `title`에 이것을 한 줄로 적는다.
   - `UI 재시작`은 `POST /ui/restart`다. 사람이 누르면 언제나 받는다. 실행 파일은 `nextChildBinary(project)`가 오류 없이 주는 runtime/next 바이너리이고, 없거나 오류면 UI 자신의 `os.Executable()`이다. 그 뒤는 지금의 `control.exit` 교체 경로(SSE 안내 → 종료 → 같은 인자의 `ui` 시작)와 재시작 토스트(restart-visible)를 그대로 쓴다. `control.exit`를 받는 쪽은 지금처럼 하나다. 같은 바이너리로 재시작하면 `ui_revision`이 그대로라서 지금 규칙(`console.js:1025-1027`)으로는 다시 읽지 않고 `UI 재시작 중` 토스트가 남는다. 그래서 snapshot의 `engine`에 `ui_pid`(UI 프로세스 pid)를 더하고, 콘솔은 `ui_revision` 또는 `ui_pid`가 바뀌면 페이지를 다시 읽는다. 5초마다 도는 자동 교체는 지금의 `next_ready` 15초 판정을 그대로 쓰며 409 경로를 공유하지 않는다.
   - 설정 화면 끝의 `.settings-exit` 카드(`엔진 끄기`·`UI 종료`)는 없앤다. `POST /ui/stop`과 CLI `theora ui stop`은 남긴다.
3. **도구 줄.** `#filters`가 화면 조작을 모두 담는다. 자리는 `#content-wrap`의 첫 자식으로 지금과 같고, sticky·여백·쌓임 규칙(§17.24-2)도 같다. Task 보드·완료·프로젝트·사용량·비교 목록에서 보이고, 설계·설정·비교 보고서에서는 숨는다. 왼쪽 묶음과 오른쪽 묶음(`margin-left:auto`)으로 나눈다.
   - Task 보드·완료: 왼쪽은 프로젝트 선택 → 보기 버튼 → 검색이다. 오른쪽은 (Task 보드, 프로젝트 선택 시) 선택 프로젝트 실행 제어(`전체 시작`·`전체 종료`·`자동시작`)이며 프로젝트 이름 글자는 없다. 자동시작 설명 문장은 토글의 `title`로 옮긴다.
   - 프로젝트: 왼쪽 요약(`프로젝트 n · Goal n · 실행 n · 대기 n`), 오른쪽 `Goal 추가`.
   - 사용량: 왼쪽 보기 버튼(`Goal별·역할별·모델별`), 오른쪽 요약.
   - 비교 목록: 오른쪽 `비교 만들기`.
   - 모양: 선택 상자, 보기 버튼 묶음, 검색, 버튼의 높이를 32px로 맞추고 테두리 색·모서리 반경도 같게 한다. 도구 줄의 위 여백은 16px, 아래 여백은 8px이다. 표(`#content`의 첫 표)는 위 여백 없이 바로 이어져서 도구 줄이 막대보다 표에 가깝다. 900px 미만에서는 좌우 12px이고 줄바꿈한다.
4. **표 폭과 열 (Task 보드·완료).**
   - 열(`table.js` `screens`):
     - 상태별: `Goal` · `Task` · `진행` · 동작 칸이다. `Attempt`·`Touches`·`갱신`·`상태` 열은 없다.
     - Goal별: `Task` · `상태` · 동작 칸이다.
     - 완료: `Goal` · `Task` · `Attempt` · `Commit` · `완료`다.
   - `Goal` 칸: 첫 줄 고정폭 흐린 `G-<n>`(closed면 배지), 둘째 줄 Goal 제목이다. `Task` 칸: 첫 줄 고정폭 흐린 `T-<n>`, 둘째 줄 굵은 Task 제목이다. 제목 아래에 프로젝트명을 붙이지 않는다. 검색은 지금처럼 프로젝트명도 찾는다.
   - `진행` 칸(상태별): 상태 배지 없이 지금의 보조 문구만 보인다. running은 `implement · r2`처럼 단계와 round, 대기는 `실행 대기`·`시작 대기`·`선행 대기: T-530`·`파일 대기: …`, blocked는 붉은 `!`와 사유 첫 줄, paused는 `paused · …`다. 상태는 묶음 띠가 이미 보인다. Goal별의 `상태` 칸은 묶음이 Goal이므로 배지와 보조 문구를 그대로 둔다.
   - 동작 칸: 머리 글자 없는 마지막 열(폭 고정 48px, 크기 조절 없음)이다. 계약 1의 Task 시작/종료와 계약 0의 `여기까지` 버튼을 상태·진행 칸에서 이 칸으로 옮긴다. 버튼은 32px 정사각 아이콘 버튼이다. 시작은 ▶ `play`, 종료는 ■ `stop` 아이콘이며 `views.js` `icons`에 같은 선 굵기의 SVG로 더한다. 접근성 이름(출처·Goal·Task·동작)과 `title` 설명은 지금 문구를 유지한다. 요청 중에는 비활성이며 `aria-busy="true"`다. 행 클릭과 버튼 조작은 지금처럼 분리한다.
   - 글자 대신 아이콘: 표 행 동작 칸, 표의 Goal 묶음 띠, 도구 줄 프로젝트 실행 제어, 프로젝트 표 행의 `전체 시작`·`전체 종료`만 ▶·■ 아이콘 버튼이다. 접근성 이름과 `title`에 `전체 시작`·`전체 종료`와 지금 설명을 둔다. 계약 0의 표 Goal 묶음 `시작`/`종료`도 같다. `taskExecution`·`bulkExecution`은 Task 상세 상단, Goal 상세, 그래프 묶음 머리도 그린다. 그 화면들은 지금 글자 그대로다. 그래서 아이콘 모양은 호출하는 쪽이 고른다(예: 인자). 자동시작 토글과 Task 상세 상단의 `종료`·`재시도`도 글자 그대로다.
   - 폭: 표는 늘 표 영역 폭을 다 쓴다(`width:100%`, `table-layout:fixed`). `Task` 열은 남는 폭을 갖는 유일한 가변 열이고 최소 200px이다. 나머지 열은 저장 폭 또는 기본 폭이다. 기본/최소는 Goal 240/120, 진행 240/140, 상태 220/140, Attempt 80/64, Commit 140/96, 완료 115/90, 동작 48/48이다. 그래서 최소 폭 합은 상태별 508, Goal별 388, 완료 570이다. 1440폭에서 사이드바를 펴고 상세를 연 표 영역(약 592px)에서 세로 스크롤 막대(약 15px)를 빼도 들어가므로 데스크톱에서는 가로 스크롤이 없다. 크기 조절 손잡이는 고정 열에만 있다(`Task`·동작 열에는 없음). 고정 열 경계를 끌거나 키보드로 조절하면 그 열만 바뀌고 `Task` 열이 차이를 흡수한다. 그래서 표 폭은 그대로다. 조절 범위는 화면에 그려진 폭 기준이다. 하한은 그 열 최소 폭, 상한은 `영역 폭 − 다른 고정 열의 그려진 폭 합 − Task 최소 200`과 1600 중 작은 값이다(최소 폭 합보다 좁은 영역에서는 상한이 하한과 같다). 확정하면 그 값을 저장한다.
   - 영역이 좁아지면(상세 패널 열림, 창 축소) 고정 열이 저장값을 바꾸지 않고 같은 비율로 줄어 표에 맞는다. 각 열 최소 폭 아래로는 줄지 않는다. 가로 스크롤은 영역이 모든 열 최소 폭 합보다 좁을 때(휴대폰 폭)만 생긴다. 영역 크기 변화는 `ResizeObserver`로 다시 계산한다. 조절 동작 중에 온 크기 변화는 동작이 확정·취소로 끝난 뒤 한 번 다시 계산한다. 지금의 취소(Esc·pointercancel·캡처 상실)와 DOM 유지 갱신 규칙은 그대로다. 저장 키와 손상값 처리(§17.24)는 그대로다. 상태별과 Goal별은 지금처럼 키 `theora.table.board`를 함께 쓴다. 그래서 읽기·저장은 두 보기 열의 합집합(`goal`·`stage`·`status`)을 유효 열로 보고, 그리는 보기의 열에만 적용한다. 한 보기에서 저장해도 다른 보기의 값은 지우지 않는다. 없어진 열(`id`·`title`·`touches`·`updated`)의 예전 저장값은 무시한다.
   - 상세 패널: 900px 이상에서 상세가 열리면 표 영역이 왼쪽으로 좁아지고(지금의 분할 배치), 위 규칙으로 표가 그 폭에 맞는다. 표 오른쪽이 패널 아래로 잘리지 않는다. 900px 미만의 전체 덮개는 지금과 같다.
4-3. **한쪽 색 막대 없애기.** 콘솔에서 한쪽 테두리만 굵게 색칠해 상태를 표시하는 모양을 쓰지 않는다. Markdown 인용(`.markdown blockquote`)은 문서 관례라서 그대로 둔다.
   - 토스트: 네 변이 같은 1px `var(--line)` 테두리와 둥근 8px 모서리, 약한 그림자다. 종류는 글 앞의 작은 점(8px, info `var(--accent)`, error `var(--warn)`)으로만 구분하며 error 본문 글자색도 `var(--warn)`이다. 닫기 버튼과 위치·수명 규칙은 지금과 같다.
   - 엔진 메뉴 항목: 테두리 없는 메뉴 줄이다(높이 32px, 왼쪽 정렬, 안쪽 여백 좌우 10px, 모서리 6px). 마우스를 올리거나 키보드 포커스가 가면 `var(--bg-sub)` 배경이다. 비활성 항목은 흐린 글자다. 메뉴 상자 자체(1px 테두리·8px 모서리·그림자)는 그대로다.
   - 로그 run 머리: 열린 run은 왼쪽 막대 대신 머리줄 배경 `var(--select)`와 굵은 글자로 표시한다. 중첩 run 머리는 막대 없이 흐린 글자와 들여쓰기만 둔다. 중첩 묶음의 왼쪽 1px 안내선(`.run-nested`)은 계층선이므로 그대로다.
5. **패널 머리.** `#page-detail`(block 배치, `console.css` `#page-detail{…overflow:auto…}`)의 `.detail-toolbar`(확대·닫기)는 `float:right`다. 그래서 본문 첫 제목인 프로젝트 패널의 `<h2>`가 툴바와 같은 줄에 온다. 프로젝트 패널은 `.detail-context` 줄을 없애고 프로젝트명을 `<h2>` 한 번만 보인다. Task 상세 `#detail`(flex column, 문맥 줄 + 제목)은 이 Goal에서 바꾸지 않는다.
6. **Goal 행.** 프로젝트 패널의 Goal 표에서 `Goal 설계` 버튼을 없앤다. 그 Goal의 Task가 있으면 Goal 제목 자체가 버튼(`data-goal-open`, 밑줄 없는 링크 모양, 키보드 포커스 가능)이 되어 지금 버튼과 같이 Goal 탭을 연다. Task가 없으면 글자만 보인다.
7. **프로젝트 표.** 이름 칸의 `운영 대상`·`읽기 전용` 같은 보조 글자는 이름 아래 둘째 줄의 흐린 글자다.
8. **설정 메뉴.** 900px 이상에서 `.settings-nav`는 본문이 스크롤돼도 위쪽 막대 아래에 붙어 있다(`position:sticky`, 스크롤 영역의 위에서 0). 900px 미만의 가로 메뉴 배치는 지금과 같다.
9. **운영 페이지 삭제.** 사이드바 `운영` 링크, `/ops` 화면(라우트·`opsSince`·렌더), `GET /api/retro/metrics`를 지운다. `/ops`는 다른 미등록 경로처럼 404다. 설정의 `자가개선` 카드, `POST /settings/retro`·`/retro/run`, CLI `theora retro metrics`, Task의 `?run=` 쿼리는 그대로다.
10. **Provider 계정.**
    - 표 위: 제목 아래 한 줄에 `계정 정보 새로고침`과 accent `계정 추가`가 있다. `계정 추가`를 누르면 provider를 고르는 대화상자가 열린다. 항목은 `Codex 로그인`, `Claude 로그인`, `Claude API 키`, `xAI 로그인`과 취소다. 로그인 항목은 지금의 `provider-connect` 동작(`POST /provider/connect`)을 그 provider로 부른다. `Claude API 키`는 대화상자 안의 키 입력과 `저장`(지금의 `/provider/key` 경로)으로 바뀐다. provider 띠 안의 `계정 추가`·`API 키 추가`·`한도 뒤 크레딧 사용`은 없다.
    - 표: 표 하나에 머리 줄 한 번이다. 열은 `계정`·`사용량`·`상세`·`동작`이다. provider마다 `tbody[data-provider]`가 하나 있다. 그 첫 행은 묶음 띠(점 + 이름 + 계정 수)이고, `login_error`가 있으면 그다음 한 행이다. 계정 행의 드래그·Alt+↑↓ 순서 변경은 지금처럼 같은 provider의 계정 행 사이에서만 움직인다. 띠 행과 오류 행은 순서 대상이 아니다. 포인터 드래그의 놓을 자리와 바뀜 판단도 계정 행만 센다(지금 `console.js:928,959`는 `tbody`의 모든 자식을 본다). 체크박스·라벨·버튼을 누르면 드래그를 시작하지 않는다.
    - `계정` 칸: `순번. 표시 이름`, 상태 배지(사용 중·대기·한도 소진·거부됨 규칙 §17.14-4·§17.39 그대로), API 키 계정이면 `API 키` 칩, `연결 안 됨`(연결이 없을 때만), 오류 글자다. account id와 토큰 만료 문구는 칸의 `title`로 옮긴다.
    - `사용량` 칸: 창마다 첫 줄은 라벨 칩·막대·%·`건너뜀`/`크레딧` 칩이고, 바로 아래 줄은 그 창의 리셋(`2시간 2분 후 · 10/16 19:00`)이다. 별도 `리셋` 열은 없다. 사이드바 한도 카드의 표시는 바꾸지 않는다.
    - `상세` 칸: `플랜 <이름>`, `구독 만료 <시각>`(지났으면 경고색), 크레딧이 있을 때만 크레딧 줄이다. 잔액 `credits`가 비어 있지 않으면 `크레딧 <잔액>`, 잔액은 없고 `credit_state`가 `usable`이면 `크레딧 있음`이다. 그 밖의 정보는 없다.
    - `동작` 칸: 구독 계정(`kind`가 `api_key`가 아님)에만 체크박스 `한도 뒤 크레딧`을 두고, 모든 계정에 `연결 해제`를 둔다.
    - **계정별 크레딧 설정.** `credits.json`의 키는 계정 key(`{"claude":true,"codex-2":false}`)다. 읽기 규칙은 §17.39-2와 같다(없거나 형식이 틀리면 false, mtime이 바뀌면 다시 읽음). 엔진의 건너뛰기 판단은 `allow[<그 계정 key>]`를 쓴다. 키가 provider 이름과 같은 계정(첫 계정 `codex`·`claude`·`xai`)은 그 key로 읽는다. 예전 provider 단위 값은 따로 옮기지 않는다. 지금 파일은 모두 false라서 동작은 바뀌지 않는다. `POST /provider/credits`의 본문은 `{account, allow}`다. account는 세 provider의 `readAccountOrder`가 찾은 계정 key이고 `kind`가 `api_key`가 아니어야 하며, allow는 bool이다. 아니면 400이다. 쓰기는 지금처럼 0600 temp+rename과 wake다. 쓸 때 그렇게 찾은 구독 계정에 없는 키는 지운다. `GET /api/settings`의 `credits`는 찾은 구독 계정 key → bool 사전이다. 표는 `/api/quotas` 행을 계정 key로 이어서 크레딧·창을 그린다. `건너뜀`/`크레딧` 칩과 건너뛰기 진단 로그도 계정 key로 설정을 읽는다. `pollDue`는 이미 공용 `skipWindow`를 부르므로 따로 고치지 않는다.
11. **바뀌지 않는 것.** Task·Goal 실행 제어 동작, 검색·필터·URL 조회값, 받은편지함, 토스트 위치(위쪽 막대 아래), Role·모델·알림·예산 탭 내용, 계약 0 실행 제어, `/status`·`/run` 텍스트 경로.

**확인 방법.**
1. 테스트: 2절 각 Task의 완료 조건.
2. 착륙 뒤 운영 확인(운영 세션, UI 교체 뒤): 헤드리스 Edge로 Task 보드(전체·프로젝트 선택)·완료·프로젝트(패널 열림)·사용량·비교·설정(계정·Role 스크롤)을 1440×900과 390×844에서 캡처한다. Task 상세를 연 1440×900 보드도 캡처한다. 막대 한 줄, 도구 줄 위치, 패널 머리 한 줄, 이름 한 번, 설정 메뉴 고정, 계정 표를 운영자에게 보낸다. 표는 1440폭에서 상세를 열었든 닫았든 가로 스크롤이 없어야 한다. 390폭에서는 페이지 전체의 가로 넘침이 없어야 하고, 표 안 가로 스크롤만 허용된다. 엔진 메뉴의 `UI 재시작`을 한 번 눌러 새 UI가 뜨는지 본다.

## 1. 부족한 것

1. 위쪽 막대에 `CLI status`와 계약 1의 무의미한 `#run-mode` 칩이 있다. 엔진 상태는 꺼졌을 때만 보이고 켜기 수단이 없다.
2. 계약 1의 `POST /engine/start`가 409이고, 수동 `POST /ui/restart`는 자동 교체 판정이 아니면 409다. 모든 설정 탭에 `.settings-exit` 카드가 있다.
3. 화면 조작(`#page-tools`·`#page-summary`·`#project-operations`)이 위쪽 막대에 있다. 도구 줄의 간격·높이가 제각각이다. 선택 프로젝트명이 막대에 두 번 나온다.
4. 표 기본 폭 합이 표 영역보다 커서 빈 표에도 가로 스크롤이 생긴다.
4-4. 토스트·로그 run 머리가 한쪽 3px 색 막대를 쓰고, 엔진 메뉴 항목이 테두리 버튼 모양이다.
4-2. 상태별 표에 상태 열이 중복되고 Attempt·Touches·갱신 열이 남는다. Goal·Task의 ID와 제목이 나뉘거나 순서가 반대이며 제목 아래 프로젝트명이 붙는다. 시작/종료가 상태 칸 안 글자 버튼이고 묶음 실행 제어도 글자 버튼이다. 상세를 열면 표가 잘리고 가로 스크롤한다.
5. 패널 머리의 확대·닫기가 한 줄을 차지한다. 프로젝트 패널에 이름이 두 번 나온다. Goal 행의 `Goal 설계` 버튼이 따로 있다. 프로젝트 표의 보조 글자가 이름에 붙는다.
6. 설정 메뉴가 스크롤로 사라진다.
7. 운영 페이지와 그 API가 남아 있다.
8. Provider 계정 표가 머리 표와 provider 표로 나뉘어 있다. 추가·크레딧 조작이 띠에 몰려 찌그러진다. 리셋 열이 따로 있고 상세가 너무 길다. 크레딧 허용이 provider 단위다.
9. 문서: `docs/core/design/17-11-console.md`(17.11-1 실행 제어·엔진 끄기·UI 재시작 문단 `:38-44`, 17.11-2 정적 경로 목록과 운영 문단 `:48,52`, 필터·비교·프로젝트·Provider 계정 문단 `:65,75,79,84`, `:240`), `docs/core/design/17-24-console-layout.md`(사이드바 탐색 `:20`, 위쪽 막대·필터 줄 `:22-23`, Provider 계정 `:45`), `docs/core/design/17-26-console-cleanup.md:13,15`(엔진 끄기 위치), `docs/core/OPERATOR-BRIEF.md:44`(기존 UI의 `UI 종료`), `docs/core/design/17-14-accounts.md:61`(설정 화면 문단), `docs/core/design/17-39-credits.md`(설정 파일·적용 범위·건너뛰기·콘솔 문단), `docs/core/design/03-budgets.md:31`(provider 단위 크레딧), `docs/core/design/17-20-console-fixes.md:30`·`17-37-account-limits.md:5`(보이는 토큰 만료·옛 표 구조). 과거 기록(`docs/design/*.md`)은 고치지 않는다.

## 2. Task

여섯 Task 모두 새 dependency 없이 고친다. 콘솔 정적 파일(`cmd/theora/console/`), 지정한 Go 파일, 테스트, 문서만 바꾼다. 실제 화면 렌더 확인은 구현 Task의 완료 조건이 아니며, 착륙 뒤 운영 세션이 0절 확인 방법 2로 한다. 전체 검사는 gate가 한다. 같은 파일을 고치는 Task는 touches로 차례를 기다린다.

### header-engine — 위쪽 막대를 정리하고 엔진 메뉴를 둔다

읽을 것: 본 설계 §0(1·2)·§1(1·2·9), DESIGN §17.11-1의 실행 제어·엔진 끄기·UI 재시작 문단(`docs/core/design/17-11-console.md:40-44`), §17.24-2 위쪽 막대(`docs/core/design/17-24-console-layout.md:22`), [restart-visible §0](../../design/restart-visible.md).

생산 변경 예상 약 120~200줄.

변경 허용 경로:
- `cmd/theora/console/index.html`
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console/views.js`
- `cmd/theora/console_lifecycle.go`
- `cmd/theora/console_write.go`
- `cmd/theora/console_execution.go`
- `cmd/theora/ui_lifecycle.go`
- `cmd/theora/console_snapshot.go`
- `cmd/theora/console_shell_test.go`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_run_control_test.go`
- `cmd/theora/console_restart_test.go`
- `cmd/theora/console_restart_test.mjs`
- `cmd/theora/console_write_test.go`
- `cmd/theora/console_execution_test.go`
- `cmd/theora/console_execution_test.mjs`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_log_join_test.go`
- `cmd/theora/console_toast_test.mjs`
- `cmd/theora/console_engine_menu_test.go`
- `cmd/theora/console_engine_menu_test.mjs`
- `cmd/theora/execution_contract_test.go`
- `cmd/theora/console_tidy_test.go`
- `cmd/theora/ui_stop_test.go`
- `cmd/theora/parent_ui_test.go`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`
- `docs/core/design/17-26-console-cleanup.md`
- `docs/core/OPERATOR-BRIEF.md`

touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `cmd/theora/console_lifecycle.go`, `cmd/theora/console_write.go`, `cmd/theora/console_snapshot.go`. deps: 없음.

완료 조건:
- 실제 `console.js`를 실행하는 mjs 테스트(`console_engine_menu_test.mjs`)에서:
  - `CLI status` 링크가 없다. 계약 1 snapshot에서 `#run-mode`가 없고, 계약 0 snapshot에서는 지금처럼 있다.
  - `#engine`은 running·재시작 중·stopped에서 늘 보인다. 글자는 각각 `엔진 실행 중`·`엔진 재시작 중`·`엔진 꺼짐`이다.
  - 누르면 `popover` 메뉴가 열리고 `aria-expanded="true"`다. 메뉴 요소는 `<header>` 밖(top layer)에 있다. stopped면 `엔진 켜기`·`UI 재시작`, running이면 `엔진 끄기`·`UI 재시작`만 있다. 항목을 고르면 닫히고 `aria-expanded="false"`다.
  - snapshot의 `engine.ui_pid`만 바뀌어도(`ui_revision` 같음) 페이지를 다시 읽는다.
  - 항목은 각각 `POST /engine/start`·`/engine/stop`·`/ui/restart`를 한 번 보낸다.
  - 어느 설정 탭에도 `.settings-exit`·`엔진 끄기`·`UI 종료` 글자가 없다.
- Go 테스트(`console_engine_menu_test.go`):
  - 계약 1 프로젝트에서 부모가 없을 때 `POST /engine/start`가 주입한 실행기로 `run --project <path>`(다른 플래그 없음)를 한 번 시작하고 준비 뒤 200이다. 동시 요청 두 개는 실행기를 한 번만 부르고 응답은 200 하나와 409 하나다. 부모가 살아 있으면 409, 실행기 실패는 500이다. `execution_contract_test.go`와 `parent_ui_test.go:181`의 계약 1 `/engine/start` 거부 기대를 이 규칙으로 바꾼다(다른 endpoint와 pid 소유 검사는 유지). `ui_stop_test.go:141`의 수동 `/ui/restart` 409 기대는 200으로 바꾼다.
  - `/api/snapshot`의 `engine`에 `ui_pid`가 있고 UI 프로세스 pid와 같다.
  - 계약 0의 `/engine/start` 동작은 기존 테스트 그대로 통과한다.
  - `POST /ui/restart`는 `next_ready`가 거짓이어도 200이며 `control.exit`에 값이 들어간다. 그 값은 runtime/next가 유효하면 그 경로이고, 없으면 주입한 자기 실행 파일 경로다.
  - 자동 교체 tick은 `next_ready` 15초 판정 전에는 교체하지 않는다(기존 테스트 유지).
- 기존 테스트를 새 막대와 메뉴에 맞춘다. 문자열 검사만으로 DOM 배치 검증을 대신하지 않는다.
- §1-9의 17-11(17.11-1)·17-24(위쪽 막대)·17-26:13 문장을 0절 1·2에 맞춘다.

brief — 왜: 막대에 쓰지 않는 링크·칩이 있고, 엔진을 켤 방법이 없으며, 엔진 끄기·UI 종료가 모든 설정 탭에 붙어 있다. 무엇을: 막대를 제목·카운터·전역 버튼으로 줄이고 엔진 상태 버튼의 메뉴에 켜기/끄기·UI 재시작을 둔다. 어떻게: 계약 1의 `/engine/start`를 `launchExecution` 경로로, 수동 `/ui/restart`를 runtime/next 또는 자기 실행 파일로 바꾸고 실제 JS 실행 테스트로 메뉴를 확인한다.

### page-toolbar — 화면 조작을 표 위 도구 줄로 모은다

읽을 것: 본 설계 §0(1·3)·§1(3·9), DESIGN §17.24-2(`docs/core/design/17-24-console-layout.md:22-23`), §17.11-2의 필터·비교·프로젝트 문단(`docs/core/design/17-11-console.md:65,75,79`), [board-filter-bar §0](../../design/board-filter-bar.md).

생산 변경 예상 약 100~180줄.

변경 허용 경로:
- `cmd/theora/console/index.html`
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console/views.js`
- `cmd/theora/console_shell_test.go`
- `cmd/theora/console_nav_test.go`
- `cmd/theora/console_board_test.go`
- `cmd/theora/console_board_views_test.go`
- `cmd/theora/console_compare_test.go`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_mockup_test.go`
- `cmd/theora/console_view_test.go`
- `cmd/theora/console_table_test.go`
- `cmd/theora/console_table_test.mjs`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_execution_test.mjs`
- `cmd/theora/console_toolbar_test.mjs`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`

touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`. deps: `header-engine`(막대에서 `#run-mode`가 빠진 뒤에야 이름 한 번 조건이 성립한다).

완료 조건:
- 실제 `console.js`를 실행하는 mjs 테스트(`console_toolbar_test.mjs`)에서:
  - `<header>` 안에 `#page-tools`·`#page-summary`·`#project-operations`·`#project-filter`·`#search`가 없다.
  - `/tasks`·`/done`·`/projects`·`/usage`·`/compare`에서 `#filters`가 보이고 그 조작이 들어 있다: 보기 버튼, 요약, `Goal 추가`, `비교 만들기`, 프로젝트 선택 시 실행 제어. `/design`·`/settings/accounts`·`/compare/report/<id>`에서는 숨는다.
  - 프로젝트를 고른 `/tasks?project=A`에서 제목이 `Task 보드`다. 위쪽 막대와 도구 줄 안에서 프로젝트 이름 글자는 프로젝트 선택 상자의 option에만 있다(속성값은 제외). 자동시작 설명은 토글의 `title`에 있다.
- `console_shell_test.go`의 CSS 검사:
  - `#filters` 위 여백 16px, 아래 여백 8px.
  - `#project-filter`·`#search`·`.segments`·도구 줄 `.btn`의 높이 32px.
  - 오른쪽 묶음의 `margin-left:auto`.
- 표 폭·열은 이 Task가 아니라 `board-columns`가 한다.
- 기존 테스트를 새 배치에 맞춘다. 문자열 검사만으로 배치 검증을 대신하지 않는다.
- §1-9의 17-24(위쪽 막대·필터 줄)와 17-11(필터·비교·프로젝트) 문장을 0절 1·3에 맞춘다.

brief — 왜: 화면 조작이 위쪽 막대에 흩어져 막대가 넘치고 프로젝트명이 두 번 나오며, 필터 줄이 표보다 막대에 붙어 보인다. 무엇을: 보기·요약·추가 버튼·실행 제어를 표 위 도구 줄로 모으고 높이·간격을 맞춘다. 어떻게: `#filters`를 화면 공통 도구 줄로 넓힌 뒤 실제 JS 실행 테스트로 배치를 확인한다.

### board-columns — Task 표 열을 ID·제목 두 줄과 진행·동작 칸으로 바꾸고 표가 늘 영역 폭에 맞게 한다

읽을 것: 본 설계 §0(4)·§1(4·4-2·9), DESIGN §17.24-2의 보드 표·상세·공통 표 문단(`docs/core/design/17-24-console-layout.md:30-35`), §17.11-2의 Task 실행 제어 문단(`docs/core/design/17-11-console.md:37`), §17.25의 640px 열 문장(`docs/core/design/17-25-console-defects.md:30`).

생산 변경 예상 약 150~250줄.

변경 허용 경로:
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console/views.js`
- `cmd/theora/console/table.js`
- `cmd/theora/console_board_test.go`
- `cmd/theora/console_board_views_test.go`
- `cmd/theora/console_table_test.go`
- `cmd/theora/console_table_test.mjs`
- `cmd/theora/console_execution_test.mjs`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_shell_test.go`
- `cmd/theora/console_toggle_place_test.go`
- `cmd/theora/console_until_icon_test.go`
- `cmd/theora/console_view_test.go`
- `cmd/theora/console_nav_test.go`
- `cmd/theora/console_board_columns_test.mjs`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`
- `docs/core/design/17-25-console-defects.md`

touches: `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `cmd/theora/console/table.js`, `docs/core/design/17-24-console-layout.md`. deps: `page-toolbar`(도구 줄의 프로젝트 실행 제어를 아이콘으로 바꾸므로 그 자리가 먼저 옮겨져야 한다).

완료 조건:
- 실제 `console.js`를 실행하는 mjs 테스트(`console_board_columns_test.mjs`, 계약 1 프로젝트, running·ready·pending·blocked Task와 끝난 Task)에서:
  - 상태별 `thead`의 열이 `Goal`·`Task`·`진행`과 머리 글자 없는 동작 열이다. Goal별은 `Task`·`상태`·동작 열, 완료는 `Goal`·`Task`·`Attempt`·`Commit`·`완료` 열이다.
  - `Goal` 칸의 첫 자식 글자가 `G-<n>`이고 그다음이 Goal 제목이다. `Task` 칸의 첫 자식 글자가 `T-<n>`이고 그다음이 Task 제목이다. 행 안에 `project-origin`이나 프로젝트명 글자가 없다.
  - 상태별 `진행` 칸에 상태 배지가 없다. running 행은 `implement · r2`, pending 행은 `선행 대기:`를 보인다.
  - 시작/종료 버튼은 동작 칸에만 있다. 글자 없이 `play`/`stop` 아이콘과 접근성 이름을 갖는다. 누르면 지금처럼 `/execution`을 보낸다.
  - Goal 묶음 띠, 도구 줄 프로젝트 실행 제어, 프로젝트 표의 전체 시작/종료가 글자 없는 아이콘 버튼이고 `title`에 `전체 시작`·`전체 종료`가 있다.
  - Task 상세 상단의 시작/종료, Goal 상세와 그래프 묶음 머리의 전체 시작/종료는 지금처럼 글자 버튼이다.
- `table.js` 단위 테스트(`console_table_test.mjs`):
  - 영역 1168px·저장값 없음이면 열 폭 합이 1168이다. 영역 620px(상세 열림)이면 고정 열이 비율대로 줄어 합이 620이고, 어느 열도 최소 폭 아래가 아니며, 저장값은 바뀌지 않는다.
  - 열 하나를 키우면 그 열과 `Task` 열만 바뀌고 합은 그대로다. 상한을 넘는 입력은 상한으로 잘린다.
  - 영역이 최소 폭 합보다 좁을 때만 표 폭이 영역보다 크다. 영역 577px(592px에서 세로 스크롤 막대를 뺀 폭)에서는 세 보기 모두 표 폭이 영역과 같다.
  - 예전 저장값의 없어진 열(`id`·`title`·`touches`·`updated`)은 무시된다. 상태별에서 `stage`를 저장해도 Goal별의 `status` 저장값이 남고, 반대도 같다.
  - `Task`·동작 열에는 크기 조절 손잡이가 없다. 조절 중 영역 크기가 바뀌면 확정·취소 뒤 한 번 다시 계산하고, 취소하면 저장값이 그대로다.
- CSS 검사: `.task-table`이 `width:100%`·`table-layout:fixed`이고, 표 래퍼의 가로 스크롤 규칙은 `overflow-x:auto`(넘칠 때만 막대)다.
- 기존 테스트를 새 열과 아이콘에 맞춘다(계약 0 `여기까지` 아이콘 테스트는 동작 칸 위치로). 문자열 검사만으로 DOM 배치 검증을 대신하지 않는다.
- §1-9 범위에서 17-24:28-36(보드 표 열, 상세의 가로 스크롤, 공통 표의 폭·스크롤 규칙, 완료 표), 17-11:37(상태 옆 시작/종료)·:67(보드 일곱 열·제목 아래 프로젝트명), 17-25:30(640px 열)을 0절 4에 맞춘다.

brief — 왜: 상태별 표에 상태가 두 번 나오고 쓰지 않는 열이 남으며, ID·제목 순서가 어긋나고, 시작/종료가 상태 칸 안 글자 버튼이며, 상세를 열면 표가 잘린다. 무엇을: Goal·Task 칸을 ID 위·제목 아래 두 줄로 하고 상태별은 진행 단계를 보이며, 실행 버튼을 마지막 동작 열의 아이콘으로 옮기고, 표가 늘 영역 폭을 쓰며 열 조절은 Task 열이 흡수하게 한다. 어떻게: `table.js`의 열 정의와 폭 계산(ResizeObserver)을 바꾸고 `views.js` 행·묶음 렌더러를 고친 뒤 실제 JS 실행 테스트와 폭 계산 단위 테스트로 확인한다.

### flat-edges — 한쪽 색 막대를 없애고 엔진 메뉴 항목을 메뉴 줄 모양으로 한다

읽을 것: 본 설계 §0(4-3)·§1(4-4), DESIGN §17.24-2의 로그 문단(`docs/core/design/17-24-console-layout.md:32`), §17.11-2의 로그 문단(`docs/core/design/17-11-console.md:69`).

생산 변경 예상 약 10~30줄(CSS 중심).

변경 허용 경로:
- `cmd/theora/console/console.css`
- `cmd/theora/console/console.js`
- `cmd/theora/console_board_test.go`
- `cmd/theora/console_log_gate_test.go`
- `cmd/theora/console_log_test.go`
- `cmd/theora/console_toast_test.mjs`
- `cmd/theora/console_toast_test.go`
- `cmd/theora/console_engine_menu_test.mjs`
- `cmd/theora/console_flat_edges_test.go`
- `cmd/theora/console_restart_test.mjs`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`

touches: `cmd/theora/console/console.css`. deps: 없음.

상담 결정 (2026-10-16): `console-regroup/flat-edges`의 토스트 첫 자식 종류 점 추가 뒤 기존 재시작 테스트가 닫기 버튼을 `children[1]`로 찾다가 TypeError로 실패했다. §0(4-3)의 닫기·수명 유지 계약을 계속 검사하도록 `cmd/theora/console_restart_test.mjs`의 기존 32행 `keyed('rebuild').children[1].onclick()`만 `keyed('rebuild').querySelector('.toast-close').onclick()`으로 바꾼다. 이 파일의 추가 허용은 이 선택자 한 곳에 한정한다. 단언·기대값·5000ms 검사·timeout과 첫 자식 종류 점 계약은 유지하며 테스트 삭제·건너뛰기·오류 무시는 금지한다. 테스트 파일이므로 production 파일 목록인 touches에는 추가하지 않는다. endpoint의 일시적 실패는 이번 승인 범위가 아니며 재발 시 실제 실패 증거로 별도 판단한다. 다른 Task와 §0의 결과 및 착륙 뒤 운영 관찰은 바꾸지 않는다.

완료 조건:
- `console_flat_edges_test.go`(실제 `console.css` 읽기):
  - `.markdown blockquote`와 `.run-nested` 밖의 어떤 규칙에도 `border-left`·`border-inline-start`·`border-right`·`border-top`·`border-bottom` 중 2px 이상 두께가 없다. 표 머리·구분선 같은 1px 한쪽 선은 허용한다.
  - `.toast`는 `border:1px solid var(--line)`이고 `border-left`가 없다.
  - `#engine-menu`의 항목 규칙은 `border:0`(또는 `none`)과 hover·`:focus-visible` 배경 `var(--bg-sub)`를 갖는다.
  - `.run-open .run-heading`은 `background:var(--select)`이고 `border-left`가 없다.
- 실제 `console.js`를 실행하는 테스트에서 토스트 종류 점(info·error)이 각 토스트의 첫 자식이다.
- 리뷰 전 필수: 구현자는 기존 격리 테스트 환경에서 `TestConsoleRestartJS`와 `TestConsoleToastJS`를 실행하고 명령·출력·종료 코드를 제출한다. 실패 알림의 명시적 닫기 뒤 같은 상태에서 다시 나타나지 않음, 일반 토스트의 4초 수명, 지속 알림 유지, 첫 자식 종류 점 검사를 확인한다. 이후 기존 gate와 독립 리뷰를 거친다.
- 기존 테스트의 한쪽 막대 기대(`console_board_test.go:153`, `console_log_gate_test.go:327`, `console_log_test.go:249`)를 새 규칙에 맞춘다.
- 17-24:32와 17-11:69의 "accent 왼쪽 막대" 문장을 0절 4-3에 맞춘다.

brief — 왜: 토스트와 로그 머리가 한쪽만 색칠한 막대로 상태를 표시해 조잡해 보이고, 엔진 메뉴 항목이 테두리 버튼처럼 보인다. 무엇을: 한쪽 색 막대를 없애고 토스트는 고른 테두리와 종류 점, 로그 열린 run은 배경색, 메뉴 항목은 테두리 없는 메뉴 줄로 바꾼다. 어떻게: `console.css` 규칙을 고치고 토스트 앞에 점을 그린 뒤 CSS 규칙 검사와 실제 JS 실행 테스트로 확인한다.

### panel-nav — 패널 머리·Goal 행·설정 메뉴를 정리하고 운영 페이지를 지운다

읽을 것: 본 설계 §0(5~9)·§1(5~7·9), DESIGN §17.11-2의 정적 경로·운영·프로젝트 문단(`docs/core/design/17-11-console.md:48,52,79`).

생산 변경 예상 약 60~120줄(운영 페이지는 삭제).

변경 허용 경로:
- `cmd/theora/console/index.html`
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console/views.js`
- `cmd/theora/console_api.go`
- `cmd/theora/console_retro.go`
- `cmd/theora/console_retro_test.go`
- `cmd/theora/console_shell_test.go`
- `cmd/theora/console_nav_test.go`
- `cmd/theora/console_mockup_test.go`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_panel_head_test.mjs`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`

touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `cmd/theora/console_api.go`, `cmd/theora/console_retro.go`. deps: 없음.

완료 조건:
- 실제 `console.js`를 실행하는 mjs 테스트(`console_panel_head_test.mjs`)에서:
  - 프로젝트 패널을 열면 패널 안 프로젝트명 글자가 `<h2>` 하나에만 있고 `.detail-context`가 없다.
  - `Goal 설계` 글자가 없다. Task가 있는 Goal의 제목 요소가 `data-goal-open`을 가진 `button`이고, 누르면 그 Task 상세가 Goal 탭으로 열린다. Task가 없는 Goal 제목은 버튼이 아니다.
  - 사이드바에 `운영` 링크가 없고, `console.js`의 콘솔 경로 목록과 화면 선택에 `/ops`·`ops`가 없다.
- CSS 검사:
  - `#page-detail>.detail-toolbar`가 `float:right`이고, `#detail`의 툴바 규칙은 바뀌지 않는다.
  - 900px 이상 규칙에서 `.settings-nav`가 `position:sticky`·`top:0`·`align-self:start`이다.
  - 프로젝트 표 이름 칸의 보조 글자가 `display:block`이다.
- Go 테스트: `GET /ops`와 `GET /api/retro/metrics`가 404다. `/settings/retro`·`/retro/run` 기존 테스트는 그대로 통과한다. `TestConsoleRetroMetricsAPI`는 지우거나 404 검사로 바꾼다.
- §1-9의 17-11 정적 경로 목록(`/ops` 제거)·운영 문단(삭제와 CLI `theora retro metrics` 안내 한 줄)·프로젝트 문단, 17-24:20 사이드바 탐색을 0절 5~9에 맞춘다.

brief — 왜: 패널의 확대·닫기가 한 줄을 차지하고 이름이 두 번 나오며, Goal 이동이 별도 버튼이고, 설정 메뉴가 스크롤로 사라지며, 아무도 보지 않는 운영 페이지가 있다. 무엇을: 툴바를 제목 줄로 올리고, 이름을 한 번만 보이고, Goal 제목을 이동 버튼으로 하고, 설정 메뉴를 고정하고, 운영 페이지와 API를 지운다. 어떻게: 콘솔 정적 파일과 `console_api.go`·`console_retro.go`를 고치고 실제 JS 실행 테스트와 Go 라우트 테스트로 확인한다.

### account-table — Provider 계정 표를 계정 단위로 다시 짠다

읽을 것: 본 설계 §0(10)·§1(8·9), DESIGN §17.14-4(`docs/core/design/17-14-accounts.md:61`), §17.39-2·§17.39-5의 설정·콘솔 문단(`docs/core/design/17-39-credits.md:26-27,36,53-54`), §17.24 Provider 계정(`docs/core/design/17-24-console-layout.md:45`).

생산 변경 예상 약 150~250줄.

변경 허용 경로:
- `cmd/theora/console/console.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console/views.js`
- `cmd/theora/console_order.go`
- `cmd/theora/console_settings.go`
- `cmd/theora/quota_skip.go`
- `cmd/theora/console_credits_test.go`
- `cmd/theora/quota_skip_test.go`
- `cmd/theora/console_provider_key_test.go`
- `cmd/theora/console_mockup_test.go`
- `cmd/theora/console_tidy_test.go`
- `cmd/theora/console_view_test.go`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_usage_panel_test.mjs`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_pages_test.go`
- `cmd/theora/execution_endpoint_test.go`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-14-accounts.md`
- `docs/core/design/17-24-console-layout.md`
- `docs/core/design/17-39-credits.md`
- `docs/core/design/03-budgets.md`
- `docs/core/design/17-20-console-fixes.md`
- `docs/core/design/17-37-account-limits.md`

touches: `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `cmd/theora/console_order.go`, `cmd/theora/quota_skip.go`, `docs/core/design/17-39-credits.md`. deps: 없음.

완료 조건:
- 실제 `console.js`를 실행하는 mjs 테스트(`console_account_table_test.mjs`, 계정 넷: Codex 구독, Claude 구독 둘, Claude API 키)에서:
  - Provider 계정 화면에 `table.provider-table`이 하나이고 `thead` 한 줄의 열이 `계정·사용량·상세·동작`이다.
  - provider 띠 행 안에 버튼·체크박스가 없다. `계정 추가`는 표 밖에 있고, 누르면 `Codex 로그인·Claude 로그인·Claude API 키·xAI 로그인` 대화상자가 열린다. `Claude 로그인`은 `POST /provider/connect {provider:"claude"}`를 보내고, `Claude API 키`는 키 입력과 `저장`을 보인다.
  - 사용량 칸에서 각 창의 리셋 글자가 그 창 막대 줄의 바로 다음 형제 줄이다.
  - 상세 칸에는 플랜·구독 만료가 있고, 크레딧 잔액이 있는 계정만 `크레딧 <잔액>` 줄이 있다. 토큰 만료·account id 글자는 상세에 없고 계정 칸 `title`에 있다.
  - `tbody[data-provider]`가 provider마다 하나다. Claude 구독 두 계정의 Alt+↓가 Claude 계정 행 사이에서만 움직이고 `POST /provider/order`를 보낸다. 띠 행·다른 provider 행으로는 넘어가지 않는다.
  - 포인터 드래그: Claude 첫 계정을 띠 행·오류 행 위나 Codex 행 위에 놓으면 순서가 바뀌지 않고 요청이 없다. 제자리에 놓거나 취소(Esc)해도 요청이 없다. 다른 Claude 계정 위에 놓으면 `POST /provider/order`를 한 번 보낸다.
  - `한도 뒤 크레딧` 체크박스는 구독 계정 세 행에만 있고 API 키 행에는 없다. 누르면 드래그 상태가 되지 않고 `POST /provider/credits {account:<key>, allow}`를 보낸다.
- Go 테스트:
  - `TestConsoleProviderCredits`를 계정 단위로 바꾼다. 자격 파일로 찾은 구독 계정은 accounts.json이 없거나 그 안에 없어도 200이고, 파일 키가 그 계정 key다. 없는 계정·API 키 계정·allow 누락은 400이다. `/api/settings`의 `credits`는 계정 key 사전이다. 쓸 때 찾지 못한 키는 지운다.
  - `TestCreditsSettingKeepsTarget`를 계정 key 기준으로 바꾼다. 같은 provider의 두 계정 중 허용한 계정만 한도 뒤에도 보내고, 다른 계정은 건너뛴다. provider 이름 키만 있는 예전 파일은 그 이름과 같은 key의 계정에만 적용된다.
- 기존 테스트를 새 표에 맞춘다(`execution_endpoint_test.go`의 `/provider/credits` 본문은 계정을 먼저 만들고 새 본문으로 보낸다. `console_pages_test.go`의 토큰 만료 문단 기대는 `title`로 바꾼다). 사이드바 한도 카드(`console_usage_panel_test.mjs`)의 표시 기대는 바꾸지 않는다. 설정 표 전용인 리셋 별도 반환 검사(`:24`)만 새 모양에 맞춘다.
- §1-9의 17-11:84, 17-14:61, 17-24:45, 17-39(설정 파일·적용 범위·건너뛰기·콘솔 문단), 03-budgets:31, 17-20:30, 17-37:5를 0절 10에 맞춘다.

brief — 왜: provider 띠에 추가·크레딧 조작이 몰려 Claude 행이 찌그러지고, 리셋 열이 따로 있으며 상세가 길고, 크레딧 허용을 계정마다 정할 수 없다. 무엇을: 표를 한 머리의 `계정·사용량·상세·동작`으로 다시 짜고, 계정 추가를 표 밖 provider 선택 흐름으로 바꾸고, 크레딧 허용을 계정 단위로 한다. 어떻게: `accountGroups`·`accountRow`를 다시 쓰고, `credits.json` 키와 `/provider/credits` 본문, `skipWindow`의 조회 키를 계정 key로 바꾼 뒤 실제 JS 실행 테스트와 Go 테스트로 확인한다.

## 3. 이 Goal 밖

- Task 상세 패널의 머리 내용(문맥 줄·제목)과 상단 `종료`·`재시도` 글자 버튼 변경.
- 휴대폰 폭에서 열을 숨기는 배치(최소 폭 합보다 좁으면 가로 스크롤).
- 계약 0 실행 제어의 막대 배치.
- 사이드바 한도 카드 모양.
- 운영 지표의 다른 화면 이전(운영자 결정으로 없앰).
