# 운영 화면 shell

이 디렉터리는 [운영 UI 화면 계약](../docs/ui-design.md#2-화면-구조)의 presentation owner다. 작업 데이터, command receipt, credential, scheduler를 소유하지 않는다. 이전 화면 틀과 CSS를 교체하고 [목업 reference](../docs/mockups/README.md)의 레이아웃·밀도·탐색 구조에 기존 owner API를 연결한다.

화면은 고정 sidebar, topbar, 페이지별 content scroll로 구성한다. 워크스페이스 하위 메뉴는 작업·실행 기록·설정으로 구성한다. 에이전트 설정은 설정 → 역할별 모델 안에서 제공하며 별도 페이지로 이동하지 않는다. 설정은 `settings-view.js`의 일반·역할별 모델·AI 계정·계정 자동 선택·테마 중 하나만 표시한다. 역할 카드는 `settings-summaries.js`의 통합 모델 드롭다운·추론 슬라이더·Codex 일반/빠름 토글에서 바로 편집하며 지원되는 조합은 기존 controller와 exact command 경계로 자동 저장한다. 계정은 전역 로그인 계정과 로테이션 정책을 사용한다. `role-settings`, `rotation-settings`, `global-settings` slot은 분리해 계속 mount하며 메뉴 이동으로 draft·receipt·pending 원본을 제거하지 않는다.

`activity-view.js`는 기존 실행 기록의 read-only 페이지다. 사용자가 조회하면 선택 Goal의 Flow Run history를 표시한다. 이는 #379 Task reader에 과거 Task run·Graph revision·retry history 탐색을 추가하는 것이 아니다. 역할 편집은 `tasks.js`가 설정 내 `role-settings` slot에 연결한 단일 Crew 설정 controller가 담당한다. Project/Goal identity와 늦은 응답을 검사하며 조회 실패 시 이전 데이터임을 명시한다. 이 페이지는 역할·Agent를 만들거나 Run을 실행하지 않는다.

아이콘은 직접 제작하지 않고 Lucide의 무료 SVG를 `lucide.js`에 원형 그대로 bundle했다. 고정 upstream revision과 출처는 해당 파일 상단, ISC/MIT 고지는 `LUCIDE-LICENSE.txt`에 보존한다. 런타임에 CDN·외부 폰트·아이콘 서버 요청은 없다.

기본 보기는 한 full-width table의 Goal rows와 선택 Goal 하나의 Task Graph다. `Goal N / Tasks N` table header는 자동 갱신한 마지막 Flow 목록 snapshot에서 계산하고 스크롤 중 고정하며, List는 현재 보이는 Task의 Goal row를 그 아래에 고정한다. 검색, Goal disclosure, 보기 전환과 Task 열기는 read-only다. 현재 Project Goal·전체 Task 수와 `running`·`completed` 수는 같은 Flow owner snapshot에서 파생한다. 과거 Run이나 latched TaskActive만으로 실행 중을 추측하지 않는다. 기본 `registered` chip은 숨기고 상세 execution projection은 이전 시도의 중단·복구 근거만 제공한다.

프로젝트 열기는 sidebar의 워크스페이스 카드 아래에 두고 폴더 선택·최근 프로젝트로 연결한다. 등록과 실행 연결은 [프로젝트 폴더 계약](../docs/project-folders.md)을 따른다. 새 목표 등록·작업 검색·목록/Graph 전환은 workspace toolbar 한 row에 둔다. 새 목표 등록은 PublishCommand draft 영역을 펼치고 입력으로 focus를 이동한다. 연결 성공 시 연결 양식을 접으며 draft나 pending 원본은 화면 이동으로 제거하지 않는다. Project control은 topbar에, Goal·Task compact 실행 control은 각 workspace 행에 둔다. 큰 scope bar, endpoint checkbox/draft, 승인 evidence/resource panel, 수동 새로고침과 pause/drain control은 일반 작업 공간에 mount하지 않는다.

`shell.setOverview(snapshot)`은 Project/Goal/Task 수치만 표시한다. Shell은 Goal 목록, Task 선택이나 실행 command를 생성하지 않는다. `test-workspace-browser.mjs`가 full-width table, sticky count/Goal header, 단일 Graph accordion, Graph/list와 Task 복구, endpoint-free DOM, read-only navigation, stale/focus와 320px 접근을 검증한다.

`test-layout-browser.mjs`는 설정 메뉴의 단일 패널 표시·draft 보존·모바일 레이아웃을 검사하고 각 화면 PNG를 남긴다. 선택적으로 `THEORA_UI_REFERENCE`에 사용자 HTML의 절대 경로를 주면 테스트 서버에서만 reference를 열어 동일한 1920×946 viewport의 일반 설정 카드 위치·크기를 비교한다. Reference HTML은 제품 자산으로 embed하지 않는다. `test-activity-browser.mjs`는 새 읽기 화면의 owner identity·안전한 문자열·늦은 Goal 응답 거부와 mutation 부재를 확인한다.

## 첫 화면의 정보와 로그 상세

상단 경로는 `워크스페이스 이름 > 작업`이다. 테마 버튼은 로고 옆의 native popover에서
현재 페이지를 떠나지 않고 선택한다. 하단 가로 footer와 실행·예산 설정 UI는 제공하지
않지만 내부 실행 예산·감독·계정 권한은 변경하지 않는다.

Goal의 `DisplayKey`는 Flow가 최초 publish 순서에서 읽기 전용으로 파생한다. 동일 Flow
저장소 안에서 workspace마다 충돌하지 않는 알파벳 3글자와 등록 순번을 사용한다.
검색·Goal revision·새 Goal 추가는 기존 별칭을 바꾸지 않으며 canonical ID/Key를 대체하지
않는다. Goal에는 검색 결과 수가 아닌 `전체 N / 완료 M`과 현재 실행 중 표시를 둔다.
실행 범위는 배경과 좌측 선으로, 상세에 열린 Task는 별도 선택 테두리로 구분한다.
실행 제어는 현재 owner action과 실제 running NodeRun을 사용하며, 이미 승인되어
현재 실행 범위는 background·border와 `현재 실행 범위에 포함` 접근성 이름으로 표시한다. accepted Start와 첫 active Run 사이에는 Start·Stop을 모두 숨긴다.

Task 상세의 `문제` 탭에는 현재 미해결 owner 근거만 모은다. 정상 선행 대기와 과거
시도의 오류는 문제 수에 포함하지 않는다. 조회 실패 때는 마지막 확인 문제를 갱신 필요로
표시하고 identity가 무효화되면 숨긴다. 해결 시 탭이 사라져도 진척 로그의 열린 내용과
읽는 위치를 유지한다.

`run-progress.js`의 읽는 구간 제목은 Crew Agent를 표시한다. 공개 SSE는 작은 요약을
유지하고, Tool을 펼칠 때만 기존 인증된 `/api/run/log/query`로 exact Run/Dispatch/Call의
기록된 명령·검색·수정 요청과 결과·종료 코드·오류를 읽는다. 요청한 변경과 적용 결과는
구분하며, 원래 호출이 현재 로그에 있으면 `source.read`에서 그 위치로 이동할 수 있다.
상세가 기록되지 않았으면 명시하고 성공/실패 문장을 상세 대신 반복하지 않는다.
본문은 HTML로 해석하지 않고 필드별 크기를 제한하며 알려진 credential 형태를 가린다.
이 상세는 operator용 기존 읽기 API이고 모델의 기본 문맥이나 Tool 권한을 확대하지 않는다.

좌측 하단 계정 요약은 저장된 최신 사용량 중 현재 account grant와 연결된 관측만 읽는다.
Provider·ID·기간별 사용률·초기화 예정 시각·마지막 확인 시각을 구분하며, 미보고 값은
0%로 만들지 않는다. 초기화 시점이 지난 값은 이전 기록이다. 페이지 방문이나 계정 요약
새로고침은 provider observe, 로그인, 계정 선택·실행을 발생시키지 않는다.

`UI_CLEANUP_ONLY=1`로 실행하는 기존 browser runner는 이 동선과 lazy 상세 조회,
문제 해결, 계정 요약, 테마, 320px 레이아웃을 검사하고 밝은/어두운 화면 PNG를 남긴다.

## 제공과 소비

사용자가 명시적으로 `--local-no-auth`로 실행한 loopback 서버에서는 `main.js`가 `/api/local-session`의 비밀 없는 Project metadata를 읽고 자동 연결한다. 새 브라우저와 새로고침에서도 토큰 입력이 필요 없다. 기본 인증 서버는 이 unauthenticated query를 거부하고 기존 연결 양식을 유지한다. 임시 우회는 Host/Origin/peer/Project와 owner 권한 검사를 해제하지 않는다.

실제 데이터·설정 기능을 사용하려면 [로컬 운영 UI 서버](../docs/local-ui-server.md)를 실행한다. 단순 정적 preview 서버는 API를 제공하지 않는다. 연결 후 설정 메뉴를 열면 해당 owner query를 실행해 편집 가능 여부를 판정한다. 역할 모델은 최신 계정 카탈로그를 초안에 불러온 뒤 검증·저장할 수 있다.

`bridge.StartLocalAPI`가 반환하는 loopback origin의 `/`에서 shell을 제공한다. `web.Assets`는 명시된 browser 자산만 Go binary에 embed한다. 별도 npm dependency, asset server, 외부 font/CDN은 없다. 정적 shell에는 Project identity나 bearer를 넣지 않는다. API의 POST/Origin/Host/session 검증은 그대로 유지한다. 화면은 `데이터 미연결`에서 시작하며, 사용자가 trusted local host로부터 받은 Project와 bearer를 연결 양식에 입력해야 owner 목록을 조회한다. Bearer는 입력 직후 필드에서 지우고 메모리 closure에만 보관한다. URL, browser storage, 로그로 전달하지 않는다. 페이지를 닫으면 인증 정보가 사라진다.

`main.js`의 `mountShell(root)` 반환값을 소비해 owner view를 연결한다.

- `slot(name)`: `scope-project`, `tasks`, `detail`, `history`, `role-settings`, `account-summary`, `global-settings`, `rotation-settings` 등의 stable DOM container. Goal과 Task control은 Task view가 각 행에 mount한다. 화면 이동은 container를 재생성하지 않는다.
- `setProject(identity)`: 현재 Project 표시만 변경한다. HTML로 해석하지 않는다.
- `navigate('work' | 'history' | 'settings')`: 해당 영역을 보이고 제목으로 focus를 이동한다. scope/selection/Run을 변경하지 않는다.
- `openDetail(trigger)` / `closeDetail()`: 상세 표시와 focus 복귀만 소유한다. 실제 선택은 Task view가 소유한다. 좁은 화면은 작업 영역 위의 비모달 상세로 전환한다. 닫기 버튼과 상세 내부 Escape를 제공하고 owner dialog/popover의 Escape는 가로채지 않는다.
- `setFreshness('disconnected' | 'loading' | 'stale' | 'error' | 'current', reason)`: API view가 판정한 조회 상태·안전한 설명을 표시한다. `current`는 연결 장식을 숨긴다. 이 함수는 command를 활성화하지 않는다. 실제 mutation control의 disabled 판단은 owner revision·authority·pending 상태를 소비하는 해당 view의 책임이다.

예를 들어 Task view는 `shell.slot('tasks')`에 owner projection을 표시하고 선택 이벤트에서 `shell.openDetail(taskButton)`을 호출한다. 닫거나 설정 화면으로 이동해도 view가 보유한 선택과 상세 DOM은 보존된다. 재연결에서는 [execution projection 계약](../docs/execution-projections.md)을 소비하며 이 shell이 cursor나 snapshot을 조작하지 않는다.

`themes.css`는 배경·표면·텍스트·경계·선택·focus와 공통 간격 token을 소유한다. 10가지 테마는 브라우저의 표시 설정으로 보관하고 새 화면에서 복원한다. 상태는 기호+텍스트, 현재 화면은 `aria-current`+`선택됨`+테두리로 구분한다. 테마 변경은 실행 설정 저장이 아니다.

`panel-resize.js`와 `panels.css`는 양쪽 패널의 pointer/키보드 너비 조절·손잡이 두 번 클릭 초기화와 반응형 배치를 소유한다. `display-preferences.js`는 `theora.display` 한 key에 비밀 없는 표시 필드만 보관한다. 자세한 폭과 좁은 화면 정책은 [UI 설계](../docs/ui-design.md#패널과-표시-설정)를 따른다. `test-panels-browser.mjs`는 기존 `test-shell.mjs`에서 실행하며 1920/1440/1024/320px와 확대 시의 축소 CSS viewport, 양쪽 drag commit/cancel, 키보드 범위, 초안 DOM 유지, 재마운트 복원과 storage 거부·손상·allowlist를 검사한다.

## Goal / Task 입력과 목록

`main.js`는 `mountTasks(shell)`로 `tasks` slot을 연결한다. `tasks-model.js`의 `TaskController`가 publish 상태와 owner snapshot을 보유하고, `tasks.js`는 입력·검색과 Goal disclosure 복구를 소유한다. `task-list.js`는 List와 Graph의 공통 table body와 native Goal `details`를 렌더링한다. 이 view는 scope/claim command를 호출하지 않는다.

- 입력은 기존 Flow `PublishCommand`의 완전한 JSON이다. `Project`, 재전송에도 유지할 `CommandID`, `ExpectedCurrentRevision`, `Bundle`을 명시한다. Bundle은 Goal ID/Key/Objective, Graph revision, Task별 execution Graph·completion nodes와 Task dependencies를 포함한다. 단순 입력 검증 뒤 `/api/flow/publish`로 전달하며 최종 validation·revision·stable-key·idempotency 판정은 Flow가 수행한다. UI가 임의 executor/template을 만들지 않는다. 정확한 타입은 [`flow.PublishCommand`](../internal/flow/publish.go), [`flow.GoalBundle`](../internal/flow/graph.go)을 따른다.
- `pending`은 미확정이며 목록에 추가하지 않는다. `accepted`는 일치하는 `PublishReceipt`를 수신한 경우만 표시한다. `rejected`는 이전에 미확정 시도가 없는 command의 4xx owner/authority 오류(408 제외)이며 안전한 오류 코드와 CommandID를 표시한다. 한 번 미확정이 된 command는 재전송의 401/403/session 거부로 확정하지 않는다. 일치하는 receipt를 받을 때까지 `pending`·draft 편집 잠금·exact retry를 유지하므로 같은 Project의 인증을 갱신한 뒤 원본을 재확인할 수 있다. 네트워크·30초 timeout·5xx·receipt 불일치는 미확인 `pending`으로 남기고 보존한 exact payload만 재확인한다. 중복 클릭은 합치며 응답 유실 뒤 새 CommandID를 발급하지 않는다. 페이지를 다시 열 때 원본 JSON을 다시 제출해 durable owner receipt를 복구할 수 있다. Draft는 자동 저장되지 않으므로 재접속 전에 원본을 보존해야 한다.
- 목록은 `POST /api/flow/tasks/query`에 `{"Project":"<current-project>"}`를 보내 [`flow.QueryTaskList`](../internal/flow/task_list.go)의 `TaskListProjection{Project, Goals}`를 읽는다. 각 Goal은 `Bundle`, `State`, `Tasks`(Task ID→lifecycle state)를 포함한다. 현재 정의·상태는 하나의 read-only owner transaction에서 읽으며 등록 직후에도 새 snapshot으로 교체한다. UI에만 존재하는 목록 정본이나 실행 scheduler는 없다.
- 조회 실패 시 기존 목록은 `이전 목록 · 갱신 필요`로 남긴다. 자동 재조회·같은 Project 인증 갱신·화면 전환은 draft, 검색과 접기를 보존한다. 다른 Project로 바꾸려면 새 화면을 사용한다. 검색과 접기는 API mutation·active scope를 바꾸지 않는다. 실행 preview는 아래 별도 scope view 경계이며 과거 Run은 아래 상세 view에서 조회한다.

## 작업 공간 Goal·Task Graph와 목록

[`tasks.js`](tasks.js)는 sidebar Goal 목록과 dropdown 없이 모든 Goal을 작업 영역에 전달하고 활성 Graph Goal identity를 복구한다. [`task-list.js`](task-list.js)는 List와 Graph mode의 공통 full-width table, sticky count header와 Goal accordion을 렌더링한다. List는 여러 Goal 아래 Task rows를 중첩하고 Task Key를 숫자 기준 자연수 순서로 정렬한다. Graph는 한 Goal만 열어 `task-graph.js`의 viewport와 toolbar를 row 하나에 렌더링한다. Goal row의 빈 영역은 disclosure를, Task row와 Graph node의 빈 영역은 해당 Task 선택을 실행한다. 내부 Execution Graph Node는 섞지 않으며 Task 선택은 상세만 열고 직접·간접 선행 Task를 서로 다른 강도로 표시한다.

[`task-graph-model.js`](task-graph-model.js)의 `predecessorTasks`는 역방향 transitive dependency를 계산한다. Task view는 선택 강조에, scope presentation은 같은 endpoint의 미완료 선행 Task가 있는지 판정하는 데 사용한다. 실제 closure·순서·ready/admission은 계속 Flow preview가 소유한다. Arrow와 Edge kind 텍스트는 실제 Task dependency이며 resource 대기나 내부 stage를 가짜 Edge로 추가하지 않는다. `graphLayout`은 인접 열 사이의 연결을 카드 사이에 두고, 열을 건너뛰는 Edge는 카드 위의 개별 통로로 우회한다. 같은 Task로 들어오는 화살표는 서로 다른 연결 위치를 사용한다.

상세는 `POST /api/flow/runtime/query`의 [`flow.RuntimeQuery`](../internal/flow/query.go)를 읽는다. Goal/Project/Graph revision을 대조하고 이전 선택의 늦은 응답을 무시한다. Frontier/Node evidence의 reason code와 현재 NodeRun 상태를 표시하고 조회 실패·revision 불일치는 미확인으로 남긴다. `resource_wait`와 `integration_wait`는 구체적인 충돌 이유로 표시한다. 이 query는 trusted physical resource의 전체 가용성이나 계정별 호출 대기를 확정하지 않으며 현재 시작 후보도 UI가 계산하지 않는다. Source overlap 분석 필드가 없으므로 위험은 **미보고**다. 같은 source path 수정 예정은 통합 충돌 위험이지 물리 자원 잠금이나 dependency가 아니다.

## Graph viewport와 전체화면

[`graph-viewport.js`](graph-viewport.js)의 `graphViewport`는 렌더링된 SVG node/edge의 `getBBox()`와 여백으로 `viewBox`·canvas 크기를 계산한다. Task 수 상한이나 자동 축소는 없다. 내부 scroll은 숨기고 빈 배경 pointer drag로 pan하며 wheel은 pointer 위치를 기준으로 확대·축소한다. Control은 축소, 확대, 100%, 전체 맞춤, 전체 화면 다섯 개다.

`taskGraphView`의 `beforeRender`/`afterRender`는 Project/Goal identity별 pan/zoom을 view 메모리에 보존한다. 목록 전환, Graph Goal 전환, owner refresh, 상세 변경과 overlay 왕복으로 초기화하지 않는다. `ResizeObserver`는 card 높이와 viewport 크기가 바뀌면 실제 bounds를 다시 적용한다. 상세 focus 복귀에는 `preventScroll`을 사용한다.

[`graph-fullscreen.js`](graph-fullscreen.js)의 `mountGraphFullscreen`은 선택한 live viewport DOM을 앱 내부 modal overlay로 옮기고 전체 맞춤을 적용해 중앙 배치한다. 닫을 때 원래 Goal row로 돌려놓으며 Native Fullscreen API는 호출하지 않는다. 닫기/`Esc`는 opener focus를 복구하고 열린 modal의 `Esc`는 먼저 해당 modal이 처리한다. 어느 viewport 조작도 scope/Run command, browser storage 또는 새 실행을 만들지 않는다.

Graph/list의 선택은 상세와 dependency 강조만 갱신한다. 각 Goal·Task compact control은 [`scope.js`](scope.js)의 같은 controller에 target을 직접 mount하며 선택 자체는 API를 호출하지 않는다. Task 진척은 아래의 현재 Graph/revision reader가 소유한다.

## 대상별 실행 시작과 정지

`mountScope(shell)`은 Project와 모든 Goal·Task control에 하나의 `ScopeController`를 공유한다. Project의 start-capable action은 `전체 시작`, Goal·Task의 action은 `시작`·`이어하기`·`새로 시작`·`정지`로 표시한다. 선택 범위·실제 실행·완료 표시는 서로 독립이며 색과 아이콘·텍스트를 함께 사용한다. 상세 Task 클릭은 실행 범위를 바꾸지 않는다. Goal·Task control은 hover/focus에서 드러나며 stale/unknown/unauthorized/pending 상태에서는 mutation control을 표시하지 않는다.

- `시작`은 Project·Goal·Task target을 `/api/execution/control/preview`로 고정하고 같은 hold/scope/Graph/digest를 `/start`에 제출한다. Goal은 현재 미완료 Task 전체이며 마지막 Task를 추정하지 않는다. Task의 `여기까지 실행`만 `Mode:"through_task"`를 사용한다.
- Start preview는 같은 action 안에서 확인하고 `/api/execution/control/start`에 exact target/mode, expected hold/scope/Graph revision, digest와 새 `CommandID`를 전달한다. `accepted`는 일치하는 owner receipt이며 Run 시작·예약·성공을 뜻하지 않는다. current execution이 오류·Stop·process/server 종료로 끝나면 미완료 Task는 `registered`이고 다음 실행은 새 명시적 Start를 기다린다.
- `/api/flow/scope/query`, `/api/flow/control/query`, `/api/flow/scope/progress`는 각자 owner snapshot이다. scope revision이 엇갈리면 current 상태로 합치지 않고 재조회를 요구한다. 이전 snapshot은 stale로 남고 mutation control을 비활성화한다. 승인 membership과 receipt, scope 완료와 Goal lifecycle/전체·제외 잔여량을 구분한다. Control query의 범위 밖 Run·quarantined effect도 drain 목록에 보존한다.
- `/api/flow/control`은 Project admission pause로 별도 mount한다. `/api/execution/control/stop`은 exact live dispatch fence를 기록하고 current execution을 취소한다. 다음 명시적 Start는 과거 hold를 영속 금지로 사용하지 않는다. action은 최초 `시작`(Project는 `전체 시작`), valid receipt의 `이어하기`, missing/stale receipt의 `새로 시작`, actual active Run의 `정지`만 사용한다. UI는 local 종료, recovery와 effect/usage certainty를 합쳐 primary lifecycle을 늘리거나 성공으로 표시하지 않는다.
- 응답 유실·timeout·5xx·receipt 불일치는 `pending`으로 남기며 모든 compact start control을 잠근다. initiating target과 selection을 고정하고 같은 payload/CommandID의 exact retry만 허용한다. 인증은 메모리에만 두고 미확정 command는 전송 전에 Project별 sessionStorage에 보관한다. snapshot만으로 성공을 확정하거나 새 identity를 만들지 않는다.

Local API preview는 trusted physical resource 입력을 받지 않는 resource-free query다. UI는 이를 workspace·provider/account 가용성이나 실행권으로 과장하지 않는다. 일반 작업 공간에서 resource/evidence 관리 panel을 제거해도 backend endpoint나 보존 자료를 삭제하거나 미정산 상태를 성공 처리하지 않는다. Scope 승인 뒤 scheduler를 시작하거나 Task event로 정지시키는 UI loop는 없다.

## Task `개요` · `진척` · 전체 작업 로그

[`run-detail.js`](run-detail.js)는 Task 코드·제목 아래에 `개요`와 `진척` 두 탭만 제공한다. `개요`는 `Task.Description` 원문을 공통 마크다운 renderer로 표시한다. `진척`은 exact Agent ID로 이름 붙인 시간순 worker rail과 하나의 전체 log를 표시한다. 고정 구현·검증·검토·수정·통합 단계와 round navigation은 log surface에 만들지 않는다.

[`RunDetailController`](run-detail-model.js)는 `/api/execution/query`의 Run을 선택 Task의 current execution Graph ID로 제한하되 그 ID 아래 유효한 이전·현재 revision을 모두 유지하고, Studio binding을 exact Goal/Task/NodeRun/Node로 연결한다. Current stage/revision은 표시 상태일 뿐 로그 접근 경계가 아니다. Owner 부분 실패, stale 또는 identity 불일치는 정상 빈 이력이나 성공으로 해석하지 않는다. 현재 중단은 원인·owner·다음 행동만 짧게 표시하고 execution evidence, protected resource, NodeRun/attempt identifier와 wake/resume control은 일반 Task reader에 노출하지 않는다.

상세 API는 기존 session/Origin/Host/Project fence 아래의 read-only POST다. 공통 identity는 `{Project, Goal, Run}`이며 Agent 조회에는 `Agent`와 `Limit`(1–100)을 추가한다. Browser가 Lane·Room·파일 경로를 지정하지 않는다.

- `/api/run/logs/query` → `{Project, Goal, Task}`로 Task-lineage snapshot을 시작한다. Studio cut `S`가 immutable candidate keyset과 공개 target을 고정하고 Bridge가 Flow `TaskLineageReceipt`의 NodeRun별 원 Graph revision·Node binding으로 유효한 이전/현재 round와 retry를 선택한다. 비어 있는 Studio Graph metadata를 wildcard로 허용하지 않고 exact Flow NodeRun으로 검증하며, 불일치 candidate만 격리하고 안전한 Studio cause를 표시한다. Page cursor는 같은 cut을 재개하며 current-state log body를 다시 query하지 않는다. 구독 등록 high-water `H`까지 `(S,H]` durable replay를 합성하고 `ReadyThrough`를 반환한다.
- `/api/run/logs/stream` → `{Project, Goal, Task, Scope, After}` 또는 같은 LocalAPI session이 발급한 `{..., Cursor}`를 `application/json` POST로 보내 SSE response body를 읽는다. Pre-header auth/admission 실패는 HTTP status이고 이후 event는 `batch`, `ready`, `scope_reset`, `catch_up_required`, `server_closing`만 허용한다. Cursor는 decimal position과 scope를 session identity에 봉인한다. 새 session, scope mismatch 또는 Task 전환은 fresh snapshot에서 시작한다.
- `/api/run/query` → [`flow.Root.QueryRunDetail`](../internal/flow/run_detail.go): exact Run의 immutable execution Graph에서 stage/round를 읽고 result identity·상태·Artifact binding/digest/source를 반환한다. 미정산 operation은 raw path/key 대신 opaque resource/evidence ID, owner 상태, 필요한 확인과 허용된 비충돌 행동을 표시한다. Typed gate/findings/publication evidence만 공개하며 claim token, epoch, host path, command/environment와 receipt 본문을 제외한다. 원본 Artifact digest는 공개 필드만의 digest가 아니라 보존된 전체 원본 digest다.
- `/api/run/agent/query` → [`studio.Store.QueryRunDetail`](../internal/studio/run_detail.go): manifest identity/digest·executor·ordinal, 봉인된 Reviewer packet의 C/H/M/tree·structural report와 exact Run event page. `After`/`Next`로 이동하고 sequence 중복을 제거한다. 꽉 찬 마지막 page 뒤에는 빈 page가 한 번 올 수 있다.
- `/api/run/log/query` → `studio.Store.QueryRunLog`: exact dispatch owner 진단 조회다. 일반 Task reader와 live reducer는 이 endpoint의 canonical result나 Tool body를 읽거나 public observation의 fallback으로 사용하지 않는다. 조회 자체도 Tool 실행·정산·Flow 완료를 만들지 않는다.
- `/api/run/checkpoints/query` → `studio.Store.QueryRunCheckpoints`: `Step`/`Next`로 진행 관측의 counter/action/source identity를 조회한다. 첫 요청의 `Step`은 생략 또는 `null`이며 step 0도 포함한다. 이후에는 응답 `Next`를 그대로 보내며 `Step: 0`은 step 0 이후를 뜻한다. 빈 첫 page의 `Next`는 `null`이다. Private context·guidance·임의 continuation checkpoint bytes는 비공개다.

[`run-progress.js`](run-progress.js)는 owner chronology를 유지하고 연속 record를 exact Agent ID별 접근 가능한 worker rail로 묶는다. Publisher는 rail header에 한 번만 표시하고 sticky context는 현재 읽는 activity를 따른다. [`log-presentation.js`](log-presentation.js)는 메시지를 바로 표시하고 연속 읽기·검색을 하나의 stable investigation bundle로 갱신한다. 접힌 행은 안전한 action·subject·aggregate status를, 펼친 행은 각 call의 safe summary·subject·status만 표시한다. Pending은 중립이며 failed·partial failure·effect unknown은 문구와 아이콘을 함께 사용한다.

[`run-log-stream.js`](run-log-stream.js)는 byte stream에서 complete UTF-8 JSON SSE event만 조립하고 exact event/DTO schema, bounded public Tool semantics와 decimal sequence를 검증한 뒤 cursor를 전진시킨다. Unknown field, duplicate JSON key와 narration이 만든 control text는 거부한다. [`run-overview.js`](run-overview.js)는 `dispatch`, `item`, `call`, `record` stable target별 최초·최신 sequence와 constituent를 기억하고 이를 Task-wide activity timeline으로 환원한다. Worker 변경, 메시지, 수정, 검사와 다른 행동은 열린 조사 묶음을 닫는다. 늦은 receipt는 원래 row만 갱신하며 failure/effect unknown은 이후 조사에만 새 경계를 만든다. Raw provider frame, request/history instruction, private continuation, reasoning, token-assessment body와 raw Tool arguments/output/error를 browser fallback으로 해석하지 않는다.

하단에서는 새 출력을 따라가고 위로 스크롤하면 첫 visible record와 offset, 펼친 bundle, focused summary와 수동 위치를 유지하며 unread action을 표시한다. 늦은 receipt와 새 activity가 rail을 나누어도 anchor를 복원한다. 탭 이동·current stage revision 갱신·Task 재진입은 같은 log model/DOM, expansion, follow/unread를 보존하고 로그 본문을 polling하지 않는다. 정상 snapshot·live 연결 문구는 표시하지 않고 reconnect·인증·identity 오류와 candidate 격리 원인만 안전한 Studio 상태로 알린다. 원본 log와 cursor는 browser storage에 복사하지 않는다. Task 전환은 이전 reader generation과 stream만 폐기하며 Agent 실행을 취소하지 않는다. 320px에서는 indentation과 time/source 보조 열을 먼저 줄인다. 시각이 없는 과거 기록에는 보정·추정 없이 시각 미기록을 표시한다.

`test-run-detail.mjs`는 Task execution Graph ID filtering, 이전/현재 revision의 모든 round/retry, one-shot snapshot, stage revision 갱신 시 reader 보존, candidate 원인 표시, stable-target late update, worker activity grouping과 20회의 metadata tick에서 body polling 부재를 확인한다. Tick 수와 환산 시간은 관찰 workload이며 동작 판정은 반복 body request가 0인지에 둔다. `test-run-log-stream.mjs`는 byte split, complete JSON, cursor/control allowlist, bounded semantics와 private-field 거부를 확인한다. `test-run-browser.mjs`는 `개요`/`진척`, wake/attempt control 부재, 인증된 조회와 Task 복구를 확인한다. `test-run-reader-browser.mjs`는 exact worker rail, stable bundle DOM, late failure fence, anchor, expansion/focus, follow/unread, reducer→DOM latency baseline과 320px을 검증한다. Latency 수치는 merge threshold가 아니다. `test-log-presentation-browser.mjs`와 `test-log-layout-browser.mjs`는 safe Markdown, public Tool bundle/state, non-color error cue, sticky context와 narrow layout을 검증한다. 브라우저 transport fixture는 실제 backend나 live provider proof를 대신하지 않는다.

## Task 입력과 요구사항

공개 Run log의 `submission` observation은 본문 없는 `status` 이벤트다. Snapshot·stream 모두 같은 shape를 검증하고 제출 원문이나 Tool payload를 허용하지 않는다.

입력창은 `Send a message` placeholder와 접근성 이름을 사용하며 기본 한 줄에서 내용과 줄바꿈에 따라 최대 세 줄까지 늘어난다. 보내기는 입력란 오른쪽에 둔다. 접수·호출 포함 상태는 기존 프로젝트 metadata 구독의 Studio 변경 → 상세 refresh → messages query 경로에서 자동 갱신한다. 상시 수동 조회 버튼이나 별도 polling timer는 두지 않는다. 응답 유실 시 같은 입력 ID로 재확인하는 전송 버튼은 조회와 별개로 유지한다. IME 조합 중에는 입력 DOM 재생성을 미루고 Enter는 줄바꿈으로 유지한다.

로그 조회 실패와 재시도는 로그 영역 한곳에 표시하며 기존 검증된 로그는 보존한다. 입력 송신/재개 오류와 접수 조회 오류는 독립 상태다. 조회 성공은 조회 오류만 지우며 동일 command의 접수 영수증을 확인한 경우에만 불확실 송신 오류를 해소한다. 연결 복구는 같은 안내가 반복되더라도 현재 연결 상태로 오류 표시를 갱신한다.

Task 상세의 로그 아래 입력창은 `{Project, Goal, Task}`에 귀속한다. Run 선택은 초안이나 접수 identity를 바꾸지 않는다. `/api/task/messages/submit`은 Studio의 기존 메시지 저장 owner에 원문, command, 접수 당시 요구사항 revision과 대상 참조를 보존한다. Run이 없어도 저장하며, 호출 고정 이후에는 원래 포함 receipt를 재대기로 되돌리지 않는다. Task timeline에는 같은 evidence sequence 공간의 참조만 추가한다. 메시지 접수 sequence와 timeline sequence는 서로 비교하지 않는다.

Bridge는 현재 Flow 실행 후보와 Studio의 정확한 WorkExecution/AgentRun/Lane mapping을 대조한다. 적격 후보가 하나일 때만 다음 호출 경계에서 포함하고, 여러 후보가 있으면 사용자가 작업 이름으로 대상을 선택한다. 선택은 별도 command receipt이며 원래 대상 출처를 덮어쓰지 않는다. 빈 inbox도 고정한다. 재생이나 prepare 실패는 새 메시지를 같은 invocation에 끼워 넣는 근거가 아니다. 접수 기준과 현재 유효 요구사항을 함께 전달하며 일반 모델 해석은 도구 권한을 만들지 않는다.

기존 목표·고정 입력·수용조건을 바꾸지 않는 해석 정정은 일반 Task 입력이다. 요구사항 변경 승인이나 새 revision·새 Review를 강제하지 않으며 continuation/fresh 선택과 후보 재사용 가능성은 기존 owner가 판단한다. 외부 출처 URL을 읽지 못했다는 사실만으로 이미 보존된 충분한 요구사항·exact candidate의 검토를 거부하지 않는다. 확인하지 않은 원문은 확인했다고 주장하지 않고, 정말 필요한 판단이 막혔을 때만 필요한 자료와 이유를 구체화한다.

Maestro는 조사 허용량 소진 뒤 제안이 없거나 거절된 경우 기존 완료 복구 owner를 확인한다. 현재 Start 범위·hold·lineage와 Studio/Crew 근거가 허용할 때만 기존 continuation/fresh 경로를 사용하며 새 Start나 조사 허용량을 만들지 않는다. 같은 근거와 동등 사건에서 반복 복구하지 않고, 막히면 owner와 해소 조건을 `observe` 영수증에 남긴다. 이미 확정된 사용자 선택·복구 결정은 유지하고 응답 유실은 같은 command로 확인한다.

`보내고 계속`은 저장과 기존 Start의 순차 동작이다. 저장 후 Start 실패는 저장을 취소하지 않는다. 입력 ID와 Start command를 재사용해 확인하고, 버튼에 표시했던 owner/hold/scope/graph와 새 preview가 다르면 재개하지 않는다. Stop은 기존 제어로 남는다.

요구사항 탭은 등록 원문, 현재 유효 요구사항과 각 승인 변경을 구별한다. URL 등록만으로 내용을 읽었다고 표시하지 않는다. `/api/task/requirements/preview`, `/approve`, `/apply`는 Flow admission owner의 별도 승인·채택 영수증을 사용한다. 적용은 기존 Flow admission과 Studio writer/효과 정산 경계를 잠근 뒤 새 graph/work identity를 원자적으로 등록한다. 이전 packet/result는 이력으로 남으며, 같은 기준의 다른 승인은 새 기준에서 다시 확인한다. 채택은 해당 Task에 기존 hold를 남기므로 활성 프로젝트 범위가 있어도 별도 명시적 Start가 필요하다. 채택 후 Start 실패는 채택을 취소하지 않는다. 기존 authority와 누적 비용은 유지한다.

공개 로그는 명시적 공개 commentary와 허용된 도구 projection만 반환한다. reasoning과 구조화된 제출 원문은 발언으로 승격하지 않는다. 도구 상세는 `/api/run/tool/query`에서 Task/Run/dispatch/call을 검증하며 raw 진단 조회를 fallback으로 사용하지 않는다. Snapshot, replay와 SSE도 같은 공개 projection을 사용한다.

현재 구현에는 `cb32e6f` Studio DB를 이 schema로 올리는 in-place upgrade 경로가 없다. 변경은 다음과 같다.

- `studio_lane_messages.sequence`는 journal FK에서 자체 AUTOINCREMENT 접수 ID로 바뀌고, 본문 `body`와 Task 범위·접수 요구사항 revision·원래 대상·timeline 참조를 같은 메시지 table에 둔다. `run_id`는 Run 없는 입력을 위해 nullable이며 command 유일성은 Run/Task별 index로 나뉜다.
- `studio_message_boundaries`에 호출 시점 유효 요구사항 revision과 본문을 보존한다. `studio_message_targets`는 명시적 대상 선택 command를 append-only로 보존한다.
- `studio_run_evidence.run_id`가 nullable이 되어 가상 Run 없이 Task 입력의 timeline 참조를 담는다.

새 바이너리는 이전 schema DB의 `OpenStore`를 거부한다. 거부 transaction은 schema·과거 journal 원문·메시지 접수/포함/거절 receipt·빈 호출 경계·누적 비용·미확정 효과를 바꾸지 않는다. 이는 새 바이너리로 과거 이력을 읽거나 작업을 계속할 수 있다는 뜻이 아니다. 새 schema로 생성한 격리 DB의 정상 reopen만 지원하며, 운영 DB를 초기화하거나 새 빈 DB로 바꾸는 방식은 이력 보존 upgrade가 아니다. 운영 적용에는 별도로 승인·검증된 데이터 보존 전환 설계가 필요하다. 이번 변경은 migration·자동 reset·호환 writer를 제공하지 않는다. 이 거부/보존 경계는 `TestTaskMessagePredecessorOpenRejectsWithoutChangingHistory`가 검증한다. 기존 owner의 확장 초기화는 없는 table/trigger를 추가할 수 있지만 기존 `NOT NULL`·FK·본문 위치를 변환하지 않는다. 기존 메시지 receipt는 journal sequence를 참조하고 기존 timeline evidence는 실제 Run을 요구하므로, 새 table을 추가하는 것만으로 현재 구현의 Task 입력 계약을 만족시키지는 못한다. 별도 중복 inbox나 가상 Run으로 이를 숨기지 않는다. 후속 전환은 보존 복사본에서 원 ID·원문 출처·포함/거절 receipt·빈 호출 경계·packet/result digest·후보·회계·미확정 효과의 동일성을 검증하고 실패 시 원본을 그대로 사용하는 명시적 절차여야 한다. 현재 schema 검증은 구조 대조이며 이 변경에는 `PRAGMA user_version` 전환이나 지원되는 import 명령이 없다.

## 기존 Lane 메시지

[`lane-messages.js`](lane-messages.js)의 Agent Lane 입력은 `/api/run/messages/submit`에 `{Project, Goal, Run, Agent, Command, Kind, Body}`를 보낸다. `Run`은 NodeRun, `Agent`는 AgentRun이며 Bridge가 기존 owner projection으로 Lane을 해석한다. 기존 session·Origin·Project 검증을 우회하지 않는다. [`studio.Store.SubmitLaneMessage`](../internal/studio/lane_messages.go)는 기존 Studio 메시지 table에 원문과 Run-scoped receipt를 원자적으로 저장한다. 동일 command/payload는 같은 identity를 반환하고 변경 payload는 거부한다.

- `waiting`: 원문 접수 완료, 전달 대기. `invocation_received`: 특정 **로컬 invocation inbox**에 고정됨. 원격 수신·실행 성공을 뜻하지 않으며 원격 evidence는 해당 invocation 로그에서 별도로 확인한다. `rejected`: 종료 Run 또는 새 admission이 필요한 변경 요청으로 전달하지 않음.
- `Kind: note`만 참고 자료로 다음 native/Codex invocation에 포함한다. 목표/input/authority 변경 종류는 `flow_new_admission_required` receipt로 거부하고 명시적인 Flow 새 admission으로 안내한다. 자동 admission, Room request, mid-turn steering, 봉인된 verdict 변경은 제공하지 않는다. 본문은 권한이 아니며 protected instructions·Tools·manifest를 수정하지 않는다.
- 순차 loop는 호출 전 최대 16개 메모(각 16 KiB 이하)의 inbox를 고정한다. 빈 inbox도 durable boundary를 저장하므로 같은 invocation replay에 새 메시지가 삽입되지 않는다. AgentRun retry는 이전 Run의 inbox를 상속하지 않는다. 정상 terminal 저장과 대기 메시지의 `run_closed` 거부는 같은 transaction이다. 중단/unknown effect는 대기로 남을 수 있지만 메시지가 실행 fence를 해제하지 않는다.
- `/api/run/messages/query`는 `{Project, Goal, Run, Agent, After, Limit}`으로 receipt를 조회한다. 새로고침은 첫 page부터 상태를 다시 대조하고 `Next`/`More`로 다음 page를 읽는다. Receipt sequence는 접수 identity이지 delivery 변경 cursor가 아니다.
- 이전 미확정 시도가 없는 최초 4xx(408 제외)는 HTTP 요청 거부이며 journal의 `State: rejected` 전달 거부 receipt와 다르다. 요청 거부 뒤에는 입력 수정과 명시적 새 제출을 허용하지만 자동 재전송·새 command 발급은 하지 않는다. 이는 owner command receipt를 만들지 않는다. Timeout·네트워크·5xx·receipt 불일치 뒤 재시도의 401/403/409는 이전 접수를 부정하지 못하므로 같은 Project 인증 갱신 후에도 exact receipt를 받을 때까지 미확정이다.
- 미확정 제출은 원본 command와 대상을 유지하고 동일 command 재확인만 허용한다. Controller는 인증된 페이지 세션의 `mountTasks` 저장소에 `{Project, Goal, Run, Agent}` 전체 identity로 보존한다. 탭/Run/Task 전환과 목록 새로고침으로 상세가 remount돼도 원본 command·미확정 상태를 유지한다. 상세 disposer는 view만 분리하며 진행 중 응답도 같은 controller에 기록된다. 미저장 본문과 미확정 command는 전체 대상 identity별 sessionStorage에 보관한다. 새로고침 후 같은 대상을 열면 복구하고, query의 일치하는 receipt 또는 동일 command 재전송으로만 결과를 확정한다.

현재 schema의 신규 초기화에 inbox table을 포함하고 reopen은 현재 계약만 검증한다. Schema 불일치는 자동 migration·초기화·삭제 없이 거부하며 기존 journal·manifest·미정산 effect는 변경하지 않는다. `TestLaneMessageSchemaMismatchDoesNotMigrate`, `TestLaneMessageBoundaryReplay`, `TestLaneMessagesReachNextInvocationOnly`, `TestLocalAPILaneMessages`가 불일치 거부, 빈 경계 replay, 실제 HTTP의 다음 invocation 전달/종료 거부와 API authority를 검증한다. `test-lane-messages.mjs`와 `test-run-browser.mjs`는 미확정 retry, accepted 중복 클릭, 재접속 조회, 목록 새로고침·Task 전환 후 동일 command 재확인, 탭 전환·HTML escape·320px 표시를 검증한다.

## 실행 설정 화면 제거

별도의 실행·예산 저장 메뉴와 controller는 제공하지 않는다. 사용자는 작업 화면에서
현재 범위를 선택해 Start/Stop하고, Studio는 실제 사용량과 account 상태를 표시한다.
화면 탐색이나 연결은 실행 권한을 만들거나 이전 명령을 자동 재전송하지 않는다.

`test-settings-browser.mjs`와 `test-layout-browser.mjs`는 남은 다섯
설정 패널, 화면 이동 시 입력 보존, 테마 팝업과 320px 배치를 확인한다.
`test-recovery-browser.mjs`는 실제 페이지 새로고침 뒤 실행 제어의 미확정 command를
같은 identity로 명시적으로 재확인하는 경로를 검증한다. 화면을 열거나 연결만 해서는
이전 명령을 자동 재전송하지 않는다.

개발 세션·실행 권한의 backend와 승인·회수 계약은 유지한다. 화면 제거를 실행
허가나 기존 상태 정산으로 해석하지 않는다. 실제 owner 경계는
`TestLocalAPIProjectSettings`와 별도의 실행 권한 테스트가 담당한다.

## 전역 account와 write-only credential

[`mountAccountSettings`](account-settings.js)는 `global-settings` slot에서 전역 계정 설정을 제공합니다. [현재 OAuth 정본](../docs/provider-accounts-and-rotation.md)에 따라 credential 교체는 API key 입력이 아니라 Studio의 자체 Codex OAuth 재연결입니다. 실제 provider 인증이나 secret 변경을 테스트 세션에서 수행하지 않습니다.

- [`LocalAPI.accountRoutes`](../internal/bridge/local_api_accounts.go)의 `/api/studio/accounts/query`는 `OperatorAccounts`의 안전한 metadata를 반환합니다. 모든 account route는 기존 session/Origin/Project 검사 뒤 Studio owner command/query로 연결되며 session별 읽기 전용·관리자 분기는 없습니다.
- `/api/studio/accounts/command`는 `{Project, Command, Action, Account, Revision, Name, Priority}` 중 해당 action의 입력을 받습니다. `create`는 비활성 OAuth target 등록, `rename`은 표시 이름 수정, `configure`는 검증된 활성 계정의 선택 priority 설정, `disable`은 새 호출 제외, `disconnect`는 credential payload 폐기입니다. 응답 `{Project, Command, Action, Account}`는 Studio의 durable account revision receipt를 감쌉니다. 같은 Command와 owner payload는 같은 receipt이며 stale revision은 거부됩니다. 숫자형 호출 수 한도는 입력이나 projection에 없고 제거된 필드는 strict JSON decode에서 거부됩니다. 이전 command 형식은 replay하지 않으며 기존 durable 자료를 자동 변환하거나 삭제하지 않습니다.
- [`AccountSettingsController`](account-settings-model.js)는 pending/accepted/rejected와 stale 초안을 구분합니다. 응답 유실 후 새 command를 만들지 않고 원본만 재전송합니다. Snapshot 조회는 command 성공 증명이 아닙니다. 인증 갱신과 새로고침은 sessionStorage의 동일 원본을 보존합니다. OAuth handoff URL·state·credential은 저장하지 않으며 비밀 없는 attempt ID만 보관하여 상태를 조회합니다. 새 API 세션의 untracked 응답은 다시 로그인 안내이며 자동 begin 재생이 아닙니다.
- `/api/studio/accounts/login/begin`은 `{Project, RequestID, Account, Revision}`을 받아 Studio acquisition의 activation snapshot 획득 시 exact revision을 검사합니다. 이후 disable/disconnect도 완료 시 revision/auth generation CAS로 차단됩니다. URL은 one-shot 응답에서 검증된 OpenAI 인증 창으로만 넘기며 receipt/DOM/storage/log에 보존하지 않습니다. `/login/status`, `/login/cancel`은 `{Project, RequestID, Attempt}`로 해당 session 소유 시도의 ID/state만 반환합니다. 새 session에서 소유하지 않은 attempt에는 원격 상태를 조회하거나 취소하지 않고 `untracked`를 반환합니다. UI는 이전 추적만 종료하며, 자동 begin/URL 재전송 없이 최신 account 조회 후 사용자가 새 OAuth를 시작할 수 있습니다. Begin은 자동 재전송하지 않습니다. 응답 유실로 ID가 없으면 시도 만료 후 새 연결이 필요하고, 서버 재시작 후 이전 code exchange를 복원하지 않습니다. 로그인 시도 취소는 실행 중 invocation 취소가 아닙니다.
- Quota group은 검증된 workspace의 canonical identity이므로 읽기 전용입니다. Group 이동/hard delete/unknown effect 강제 해제는 제공하지 않습니다. Priority 변경이나 disable은 기존 Run binding·미정산 호출을 rewrite하지 않습니다. 실제 provider quota/reset 관측은 설정과 작업 화면 AI 계정 요약의 명시적 모델·사용량 새로고침 결과로만 표시하며 로컬 작업 수를 추정하지 않습니다. 화면 진입과 주기 갱신은 저장된 관측만 읽습니다. Credential revision은 opaque reference만 표시합니다.

Focused 검증: `node web/test-account-settings.mjs`, 기존 `web/test-shell.mjs`의 account browser fixture, `go test ./internal/bridge -run TestLocalAPIAccount -count=1`, `go test ./internal/studio -run TestOAuthOperations -count=1`. Browser fixture는 registration·유실 응답/동일 retry·인증 갱신·OAuth URL 비보존·disable 확인·stale draft·320px를 검증합니다. Windows native owner fixture는 실제 DPAPI 저장을 사용하되 provider 통신은 fixture이며 reopen/replay·principal/group 고정·credential/history 보존을 검증합니다. 실제 backend 전체 UI acceptance는 별도 경계입니다.

## Project 역할 모델 설정

[`mountRoleSettings`](role-settings.js)는 설정 → 역할별 모델의 Implementer / Reviewer / Fixer / Conductor / Budget Conductor 카드에서 모델 드롭다운·추론 슬라이더·Codex 일반/빠름 토글을 한 줄로 제공합니다. Provider와 protocol은 관측한 모델 선택으로 연결하며 동일 ID의 다른 provider/protocol은 구분합니다. 모델 선택 시 지원되는 추론·속도는 유지하고 미지원 선택은 관측 기본 effort(미보고면 지원 최저 effort)와 일반 속도로 바꿉니다. 추론은 지원 effort 순서로 표시하며 드래그를 놓거나 키보드로 변경할 때 저장합니다. 다시 저장·변경 취소 버튼과 조합 지원 안내 문구는 제공하지 않습니다. 별도 편집 폼 없이 유효한 선택을 자동 저장하며 좁은 화면은 세로로 배치합니다. 기존 Crew registry에 등록된 역할만 편집하며 Agent/Role registry·contracts를 복제해 그대로 유지한 채 `/api/crew/publish`로 새 설정 revision을 저장합니다. 최초 Crew registry bootstrap, 전역 account 생성과 관측 갱신은 이 화면의 범위가 아닙니다.

- `/api/crew/current`는 `crew.Root.QueryCurrent`의 최신 설정을 반환합니다. `/api/crew/query`는 계속 exact revision만 조회하며 과거 receipt를 현재 설정으로 대체하지 않습니다.
- `/api/studio/role/validate`는 `{Project, Revision, Route}`를 받아 Crew의 현재 revision·route shape·Route/Role 요구사항의 합집합과 Studio의 저장된 account/catalog를 검증합니다. Route policy는 provider와 같은 ID·양의 정수 revision·해당 exact rotation policy의 존재를 확인하며, 잘못된 reference는 `invalid_route_policy` 또는 `route_policy_not_found`로 표시합니다. 응답은 같은 Project/revision/route와 `Valid`, allowlisted `Issues`, credential 없는 `Catalogs`입니다. 이 query는 네트워크 관측·credential refresh·Run 생성을 하지 않습니다.
- 에이전트 화면은 계정 선택을 노출하지 않으며 변경한 역할은 고정·명시적 pool 없이 전역 로그인 계정을 자동 선택합니다. 프로젝트 연결/허용 목록 API가 없습니다. 저장은 관측 모델·effort·tier·capability를 검증하고 새 Run에서 전역 정책을 확정합니다. 계정·catalog·credential은 호출별 immutable binding으로 기록합니다.
- Studio validation은 저장 전 조회 시점의 evidence이지 dispatch 권한이 아닙니다. 기존 Crew publish의 command/revision CAS와 실행 직전 Studio의 현재 revocation/catalog 검증을 대체하지 않습니다. 기본 적용은 이후 새 NodeRun이며 기존 Run snapshot, 역할 Tool 권한, Flow budget과 Studio 프로필 명시 승인은 변경하지 않습니다.
- [`RoleSettingsController`](role-settings-model.js)는 수정 중 초안의 기준 revision을 유지합니다. 새로고침으로 revision이 달라지면 저장을 잠그고 최신 값과 내 변경을 비교합니다. 사용자가 내 입력을 최신 설정에 다시 적용하면 검증 후 자동 저장합니다. 응답 유실 후에는 같은 command/payload만 재전송하며 인증 갱신도 원본을 보존합니다. exact revision 조회는 설정 이력일 뿐 command identity 증명이 아니므로 미확인 publish를 자동 확정하지 않습니다.

`test-role-settings.mjs`, `test-role-settings-browser.mjs`, `TestLocalAPIRoleSettingsCurrentAndValidation`, `TestRoleRouteValidationStoredCatalog`, `TestRoleRouteValidationInactiveAccount`가 네 역할의 인라인 자동 저장·전역 계정 선택, 모델 선택에 따른 provider 연결, 검증 오류, immutable config, 유실 응답·동일 replay·stale 초안, 과거 revision과 좁은 화면을 검증합니다. Studio의 OAuth/catalog fixture 검증은 Windows native이며 실제 provider 호출이 아닙니다. Browser transport fixture는 후속 실제 backend 전체 acceptance를 대체하지 않습니다.

## 실제 backend acceptance

`BROWSER_PATH`와 relay `TASK_TMP`를 설정한 뒤 `npm run test:backend`를 실행하면 `TestUIBackendAcceptance`가 실제 `StartLocalAPI` 서버에서 제품 UI를 검증한다. 기존 `npm test`의 transport fixture와 별도이며 provider 호출이나 OAuth 변경은 하지 않는다. 등록·목록/Graph·scope·설정/승인/rotation receipt·Run/메시지·서버 restart와 보존 경계, 기존 owner 회귀와 B7 소비 제한은 [backend acceptance evidence](../docs/design/ui-backend-acceptance.md)를 따른다.

## 검증

#379 작업 공간의 focused inventory는 다음과 같다. `BROWSER_PATH`와 `.theora/scratch` 아래 `TASK_TMP`를 지정하고 repository root에서 browser slice를 실행한다.

```text
node web/test-task-graph.mjs
node web/test-scope.mjs
node web/test-run-detail.mjs
$env:WORKSPACE_ONLY='1'; node web/test-shell.mjs; Remove-Item Env:WORKSPACE_ONLY
$env:GRAPH_ONLY='1'; node web/test-shell.mjs; Remove-Item Env:GRAPH_ONLY
$env:SCOPE_UX_ONLY='1'; node web/test-shell.mjs; Remove-Item Env:SCOPE_UX_ONLY
$env:RUN_READER_ONLY='1'; node web/test-shell.mjs; Remove-Item Env:RUN_READER_ONLY
$env:LOG_PRESENTATION_ONLY='1'; node web/test-shell.mjs; Remove-Item Env:LOG_PRESENTATION_ONLY
$env:LOG_LAYOUT_ONLY='1'; node web/test-shell.mjs; Remove-Item Env:LOG_LAYOUT_ONLY
```

`WORKSPACE_ONLY`는 full-width table, sticky count/Goal header, 단일 Graph accordion, toolbar 배치, Graph/list state recovery, endpoint-free read-only navigation과 320px을 검사한다. `GRAPH_ONLY`는 Task dependency Graph, overlay fit과 no-mutation selection을, `SCOPE_UX_ONLY`는 exact Project/Goal/Task start, through-task, stop, admission pause, replay lock, focus와 320px을 검사한다. `RUN_READER_ONLY`는 current Graph/revision, exact worker rail, 하나의 full log, follow/unread, late-insert anchor와 expansion/focus를 검사한다. `LOG_PRESENTATION_ONLY`와 `LOG_LAYOUT_ONLY`는 safe Markdown, stable Tool bundle, action/subject/status, non-color error cue, sticky context와 narrow layout을 검사한다. 필요하면 `RUN_UI_ONLY=1`로 이 reader/presentation slice를 함께 실행할 수 있다.

기존 execution wake/resume UI test는 현재 Task reader 회귀면이 아니다. Reader는 해당 control이 없음을 `test-run-browser.mjs`에서 확인하며, backend execution-control endpoint와 owner contract는 별도 Flow/Bridge 검증에 남는다. Focused browser fixture는 실제 backend 전체 실행 acceptance나 full suite 성공을 대신하지 않는다.

## 초안과 미확정 결과 복구

`recovery-store.js`는 프로젝트와 화면/대상 identity별 sessionStorage를 사용한다. 이 저장소는 탭의 새로고침·재인증과 프로젝트 이동에서 사용할 초안/정확한 재확인 요청이며 owner 정본이나 권한이 아니다. 탭 종료 뒤 장기 복구를 약속하지 않는다. 브라우저 인증키·provider credential·OAuth URL/state·API 오류 원문은 저장하지 않는다. 표시 선호 localStorage와 분리한다.

설정은 저장 중/저장됨/수정 중/충돌/결과 확인 필요를 구분한다. 전송 전 미확정 요청 보관에 실패하면 전송을 막는다. 새로고침 중이던 요청은 미확정으로 복원하고, 결과 다시 확인으로 동일 payload와 identity를 사용한다. 조회 snapshot만으로 저장됨을 표시하지 않는다. 실행 권한은 원래 Approval 내용으로 owner receipt를 대조하며 만료·회수 상태는 현재 owner query로 표시한다. 이전 미승인 preview는 복원하지 않고 이전 승인 기간을 갱신하지 않는다.

실행·계정 선택 정책과 역할 초안은 기준 revision을 보존한다. 충돌 화면은 최신 값과 내 입력을 함께 보여주며 다시 적용은 초안의 기준만 바꾸고 자동 저장하지 않는다. 역할에서는 편집한 모델 선택만 최신 역할에 적용하여 현재 추가 요구사항을 유지한다. 화면/설정 탭·검색·Goal disclosure·Graph/list mode·선택 Task·Task tab·log scroll/follow/expansion과 접힘 상태도 대상 identity별로 복원하며 owner 데이터를 다시 읽기 전 실행 권한으로 사용하지 않는다. 다른 프로젝트 이동은 초안을 보관한 후 새 문서에서 재인증하여 이전 응답과 화면을 격리한다.

`test-recovery.mjs`와 `test-recovery-browser.mjs`는 응답 유실→재인증/새로고침→같은 결과 확인, 충돌 비교/명시 재적용, 저장소 실패, 프로젝트·Lane 격리와 OAuth 제외를 검증한다. `TestUIRecoveryAcceptance`는 실제 Bridge·Flow 저장 후 응답 유실, 페이지 새로고침, 만료 인증 재시도와 재인증을 거쳐 동일 receipt와 단일 정책 revision을 검증한다.

## 실행 시작과 개발 권한

초기 개발 단계의 코드 실행 권한은 전체 액세스(trusted-local)를 기본으로 한다. 작업별 허용 확인, 권한 유효 기간과 승인 미리보기 만료는 없다. 실행은 현재 PC 사용자 권한으로 수행하며, Flow의 작업 범위·자원 예약·취소와 토큰 예산, Crew 역할별 도구 계약은 유지한다. Studio가 현재 Task intent와 호스트 설정에 묶인 불변 실행 권한을 자동 기록하고 Run별 exact receipt를 파생한다. 기존 기록과 미정산 효과는 변경하거나 초기화하지 않는다.

`scope-model.js`의 `start()`가 target preview를 읽고 동일 digest로 Project의 current execution membership을 immutable target으로 교체한다. `stop()`도 exact generation/command를 사용한다. 선택 변경·중복 클릭·응답 유실을 검증하며, 유실 시 기존 command만 재전송한다.

운영 UI 전체에서 원본 JSON을 펼치는 기술 진단과 기술 정보 탭을 제공하지 않는다. 작업 상세·진행 로그·메모·계정 선택 기록 모두에 적용한다. 우측 패널은 Task 코드·제목과 `개요`/`진척`/`요구사항` 탭으로 구성한다. `개요`는 Task.Description 원문을 표시하고 `진척`은 exact Agent worker rail, 연속 chronological log와 Task 입력창을 제공한다. `요구사항`은 등록 원문·현재 유효 요구사항·승인된 변경을 구별한다. attempt/history filter, 고정 stage/round navigation, wake/resume toolbar, 별도 실행 evidence/resource/검토·메모 panel은 포함하지 않는다.

상세 패널은 중앙 작업 영역의 최소 공간을 남기면서 최대 1,000px까지 넓힐 수 있다. 저장한 너비도 같은 상한을 사용한다. 일반·전체화면 모두 shell을 viewport 높이에 고정하고 탐색·작업·상세의 내부 영역이 스크롤을 소유한다. 좁은 화면에서는 main 내부 스크롤로 접근성을 유지하며 문서 전체를 늘리지 않는다.

로그 본문과 개요는 같은 GFM 렌더러로 제목·강조·인용·번호/중첩/체크 목록·표·코드블록을 표시한다. 일반 줄바꿈은 시각적 개행으로 보존하며 추가 빈 줄과 코드 내부 공백도 유지한다. HTML은 텍스트로만 표시하고 위험한 URL은 링크로 만들지 않는다. 이미지는 자동으로 외부에 요청하지 않고 대체 텍스트 링크로 표시한다. Tool의 접힌 미리보기만 서식 기호를 제외한 한 줄 텍스트로 압축하며 저장된 원문은 바꾸지 않는다.

마크다운 토큰화는 npm `marked@18.0.13`의 `lib/marked.esm.js`를 변경 없이 보관한 [`marked.js`](marked.js)를 사용한다. 라이선스는 [`MARKED-LICENSE.txt`](MARKED-LICENSE.txt)이며 원본 npm tarball SHA-1은 `f642286759fcd640b29c1ea7b0d964a63afc01e3`이다. CDN이나 실행 중 npm 의존성 없이 Go 정적 asset에 포함된다. `log-text.js`는 파서 HTML 출력을 사용하지 않고 허용한 토큰에서 안전한 DOM을 만든다.
