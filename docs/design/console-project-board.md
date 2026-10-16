# 프로젝트별 태스크 조회와 표 사용성을 개선한다 (console-project-board)

전체 프로젝트의 태스크와 완료 이력을 조회하고, 프로젝트 전환·상세 열기·재시작 후에도 조회 문맥과 열 너비 및 완료 정보를 유지한다. 실행·설정 운영 경계 중 Task 실행 제어만 [task-execution-parallel](task-execution-parallel.md)의 승인 범위로 확장한다. 지원 부모 냉기동으로 계약 1이 활성화된 등록 프로젝트는 명시 출처의 `/execution`으로 Task·Goal·프로젝트 전체 시작/종료와 새 등록 자동시작을 다룬다. 그 밖의 외부 쓰기는 계속 차단한다.

## 0. 결과

사용자는 탐색의 프로젝트와 하단 프로젝트 링크가 같은 화면을 여는 문제, 짧은 Goal 열, 정보가 사라지는 완료 표, 구별할 수 없는 상대 완료 시간을 개선하도록 요청했다. 이 대화에서 초안과 구현 계획을 승인하고 리뷰 후 Goal 등록을 요청했다.

- 탐색의 프로젝트는 전체 프로젝트 목록, 태스크보드는 전체 보드다. 하단 프로젝트명과 목록의 프로젝트명은 해당 프로젝트 보드를 연다. 화면 안의 프로젝트 필터를 바꾸면 사이드바 선택도 바뀐다. 전체 프로젝트는 개별 선택을 해제한다.
- 상태별/Goal별/그래프는 프로젝트 필터와 검색을 함께 적용하고 전환 시 유지한다. 완료 페이지에는 프로젝트 필터와 Goal별/완료순을 제공하며 기본은 최근 완료순이다.
- 상단은 프로젝트→보기 전환→검색 순서다. 검색 초기 폭은 약 320px이며 좁은 화면에서는 줄바꿈한다.
- 표의 Goal 기본 폭은 약 320px, 열은 resizable이다. 상태별·Goal별·완료는 작은 공통 표 골격을 쓰되 화면별 열과 그룹은 유지한다. 좁아지면 가로 스크롤로 정보에 접근한다.
- 드래그/키보드로 조절한 너비를 같은 브라우저에 저장한다. 보드와 완료는 별도 설정이며 같은 origin에서 새로고침·브라우저 재실행·서버 재시작 후 유지한다. 기기 간 동기화는 하지 않으며 사이트 데이터 삭제 시 초기화된다.
- 로컬 사용자 표시는 제거하고 한도 카드는 하단에 둔다. 로고·타이틀은 좌상단, 접기 버튼은 같은 행 오른쪽에 둔다. 펼치기 버튼의 접근성을 유지한다.
- 완료 행과 상세에서 done·Attempt·Commit·완료 시각을 유지한다. 완료 시각은 월일시분으로, 다른 연도는 연도까지 표시한다. 값이 없으면 —, attempt 0은 0이다.
- 전체 프로젝트 범위는 기존 등록 목록과 현재 콘솔 프로젝트다. 사용자는 전체 조회부터 구현하고 실행·설정·한도·엔진 제어는 콘솔 시작 프로젝트에 유지하는 안을 선택했다. 외부 프로젝트는 상세/Goal/로그도 조회 전용이며 쓰기 UI와 요청을 차단한다.

리뷰 전 필수: 각 implementer가 임시 프로젝트 fixture에서 Task에 적힌 focused API/JS 동작 검증과 영향 패키지 검증을 수행하고 원문을 attempt evidence에 남긴다. 문자열 검사만으로 동작 검증을 대신하지 않는다. gate와 독립 리뷰를 통과해야 Task가 done이다. 전체 검사는 gate가 한다.
착륙 뒤 운영 관찰: 운영 세션이 임시 프로젝트 두 개와 별도 테스트 포트의 브라우저에서 프로젝트 전환→검색→보기 변경→상세→뒤로 가기, 크기 조절→새로고침→브라우저 재실행→서버 재시작을 확인한다. 1440px/1024px/390px, 밝은/어두운 테마와 상세 패널 열림을 포함해 .theora/evidence/console-project-board/에 결과와 화면을 남긴다. 이 증거 전에는 사용자 사용 확인까지 완료됐다고 보고하지 않는다. 실제 구현 검사는 아직 수행하지 않았다.

## 1. 부족한 것

현재 소스 7edf3237377199b484bc01a691bd4236a8374c48을 읽어 확인했다.

1-1. cmd/theora/project.go:323의 projectRegistryRead는 목록을 이미 제공하지만 cmd/theora/console_snapshot.go:21의 consoleData.Project와 cmd/theora/ui.go:27의 store 연결은 단일 프로젝트다. cmd/theora/console/console.js:172의 하단 링크도 /projects다. 기존 registry를 재사용한다.
1-2. core/store/store.go:32의 Open은 생성과 migration을 수행하므로 외부 DB 단순 조회에 그대로 쓰면 안 된다. cmd/theora/ui.go:77의 POST 분기는 consoleControl.write와 uiWrite로 나뉘므로 양쪽 쓰기 경계를 확인해야 한다.
1-3. cmd/theora/console/views.js:121의 taskKey는 Goal/Task만 사용한다. cmd/theora/console/console.js:4의 Goal 캐시와 :799 부근의 openTask 및 cmd/theora/console_log.go:16의 query 검증도 단일 프로젝트를 가정한다. 같은 ID의 외부 프로젝트를 구별할 출처가 필요하다.
1-4. cmd/theora/console/index.html:35는 Goal 필터와 짧은 검색란을 먼저 두고, cmd/theora/console/console.js:290의 보기 버튼은 별도 영역이다. 같은 파일 마지막 SSE 연결은 fallback polling을 끄므로 외부 프로젝트 갱신이 들어오지 않는다.
1-5. cmd/theora/console/views.js:140의 boardTable과 :310의 doneTable 및 goalBoardTable은 별도 골격이다. cmd/theora/console/console.css:9는 첫 열 180px와 위치별 폭을 고정하며 조절/저장 경로가 없다.
1-6. 같은 CSS :9는 상세를 열면 .col-extra를 숨기고 .detail-only를 보인다. doneTable이 Attempt/Commit/완료에 col-extra를 붙이므로 클릭 후 done만 남는다. 실제 CSS 경로이며 데이터 소실로 추정해 DB를 고치지 않는다.
1-7. cmd/theora/console_api.go:274의 consoleDone은 updated_at으로 정렬하고 views.js의 doneTable은 relative로 표시한다. core/store/tasks.go:207의 done 전이가 시각을 기록하고 core/store/goal_update.go의 done 변경 거부, goal_close.go의 done 제외, core/graph/transition.go의 terminal 상태 규칙 때문에 기존 필드가 완료 시각을 제공한다. 새 DB 필드는 필요 없다.
1-8. cmd/theora/console/index.html:30의 로컬 사용자 footer와 console.css:6의 #collapse order:-1이 공간과 배치를 차지한다. quota-card의 margin-top:auto는 재사용할 수 있다. console.css:7의 고정 46px 헤더와 overflow-y:hidden은 검색 줄바꿈과 함께 수정해야 한다.

## 2. 프로젝트 조회와 운영 경계

기존 등록 목록과 콘솔 시작 프로젝트를 합치고 중복 경로를 제거한다. 안정적인 출처 식별자를 사용하며 서버가 등록된 경로를 해석한다. 등록되지 않은 경로를 클라이언트 입력만으로 열지 않는다. 외부 DB 연결은 읽기 전용이고 DB 본체·스키마·데이터를 생성하거나 고치지 않는다. WAL DB를 읽을 때 SQLite가 만드는 `-wal`·`-shm` 보조 파일은 허용한다(최신 committed WAL을 읽으려면 필요하며, 실행 중 변경을 무시하는 `immutable=1`은 쓰지 않는다). 누락·접근 실패·지원하지 않는 스키마는 해당 프로젝트 조회 불가로 표시하며 부분 결과임을 알린다.

운영 snapshot은 원래 프로젝트의 engine/control/quota/inbox를 유지한다. 여러 프로젝트 조회는 consoleTasks와 보드 projection을 재사용하되 운영 상태를 쓰는 함수를 호출하지 않는다. 상태 counts는 선택한 조회 범위에서 계산한다. 계약 1의 등록 출처 Task 실행은 `/execution`만 예외로 허용하며 출처·세대·대상 endpoint를 검사한다. 외부 Task의 재시도·답변·지시·예산 승인·Goal 닫기 등 다른 쓰기 UI는 제공하지 않는다. 서버의 두 POST 진입점도 이 좁은 실행 예외 이외의 외부 출처를 거부한다. 원래 프로젝트의 기존 기능은 유지하고 운영 대상 이름을 표시한다.

태스크 키는 프로젝트+Goal+Task, Goal 그룹/캐시는 프로젝트+Goal로 구별한다. 저장된 엔진 ID는 바꾸지 않는다. 그래프 입력은 프로젝트별로 분리하며 다른 프로젝트 간 간선을 만들지 않는다. DOM/SVG marker·선택·포커스·스크롤 키도 프로젝트 사이에서 유일하다.

URL의 조회 범위에서 필터와 사이드바 표시를 파생한다. 목록 범위와 상세 태스크의 출처는 별도다. 검색·보기·완료 페이지·상세 출처가 직접 진입·새로고침·뒤/앞으로·닫기에 유지된다. 기존 출처 없는 링크는 콘솔 시작 프로젝트로 해석한다. 출처 인자를 경계에서 검증한 후 기존 로그 query parser로 전달한다. 프로젝트 변경 시 늦은 응답은 기존 serial 방식으로 폐기한다.

외부 프로젝트를 보는 목록/보드/완료 화면은 기존 fallback의 60초 간격을 재사용해 갱신한다. 현재 프로젝트의 SSE와 중복 요청은 합치며 숨겨진 탭은 중지하고 복귀 시 읽는다. 외부 자료에는 최대 약 60초의 조회 지연이 있을 수 있다. 새 엔진 subscription이나 여러 프로젝트 운영 프로세스를 만들지 않는다.

기존 프로젝트 상세의 Goal 목록·설계 링크는 보조 상세 열기로 계속 접근할 수 있게 한다. 프로젝트 행의 기본 동작은 보드 진입이다. 기존 로컬 상태 표시는 외부 자료와 구별한다.

## 3. 공통 표와 화면 배치

기존 vanilla JavaScript·HTML·CSS를 유지한다. 표 골격·열 메타데이터·크기 조절만 작은 table.js로 공유하고 그룹·정렬·행 구성은 화면 소유로 둔다. 열 ID로 폭을 연결하고 위치별 nth-child와 일괄 열 숨김을 제거한다. 새 모듈은 static 허용 목록에 포함한다. Goal별의 접힌 그룹, 기존 포커스, 변경 없는 DOM과 로그 스크롤을 유지한다.

Goal 초기 320px와 검색 초기 320px는 사용자가 동의한 제안값이다. 열마다 최소 너비를 두며 전체 폭이 넘치면 표 래퍼가 스크롤한다. 드래그 캡처/취소와 키보드 조절을 제공하고 태스크 클릭과 구별한다. 새 조회가 드래그 중인 핸들을 없애지 않게 한다. 제목 전체 내용은 hover와 키보드 focus로 볼 수 있어야 한다.

너비는 화면 ID+열 ID로 localStorage에 저장한다. 보드 상태별/Goal별은 같은 열의 너비를 공유하고 완료는 별도 키다. 드래그 종료와 키보드 확정이 같은 저장 경로를 쓴다. storage 예외·손상된 값·알 수 없는 열에는 기본값을 사용하며 좁은 화면 레이아웃이 저장값을 덮지 않는다.

로컬 사용자 footer를 없애고 quota-card를 맨 아래에 둔다. 로고와 제목 오른쪽에 접기 버튼을 놓고 접힌 상태에서도 다시 펼칠 수 있게 한다. 상단은 프로젝트 필터·보기 버튼·검색 순서이며 좁으면 검색을 다음 줄에 둔다. 고정 헤더 높이/잘림 규칙과 관련 기존 테스트를 함께 수정한다.

## 4. 완료 목록과 상세

프로젝트/검색 필터를 전체 완료 집합에 적용하고 완료순 또는 프로젝트+Goal 그룹 정렬을 한 다음 기존 50행 페이지를 나눈다. 그룹 내부는 최근 완료순이며 페이지가 바뀌어도 그룹 제목을 반복해 문맥을 제공한다. 필터·검색·보기 변경은 페이지를 1로 되돌린다. 보드/그래프에는 새 페이지 제한을 추가하지 않는다.

완료 시각은 기존 updated_at을 사용한다. 표시만 브라우저 현지 시각의 월일시분으로 바꾸고 다른 연도는 연도를 추가한다. 정렬은 원본 시각 비교 후 프로젝트·Goal·Task 키로 안정화한다. 같은 날 10:00/18:00이 구분돼야 한다. 값 없음과 잘못된 시각은 —, 유효한 attempt 0은 0으로 표시한다. 완료 상세에는 상태와 함께 attempt·commit·완료 시각을 제공한다.

## 5. 하지 않는 것

프로젝트 등록/삭제 화면, 외부 프로젝트 실행·설정·엔진 제어, 전체 프로젝트 일괄 실행, 기기 간 너비 동기화, 새 UI 프레임워크·테이블 dependency, 새 DB 완료 시각 필드, 과거 데이터 backfill은 만들지 않는다. 현재 source의 다른 결함, 기존 temp.log와 .claude/worktrees 아래 파일은 수정하지 않는다.

## 6. Task

원래 구현 계획의 큰 조회·라우팅 단위를 나누어 각 Task를 대략 production 250줄 안팎으로 제한한다. 아래 크기는 측정 결과가 아닌 설계 추정이다. 각 중간 Task는 기존 기능이 작동하는 상태로 끝낸다. 마지막 goal-review는 엔진이 등록 시 추가하므로 카드에 수동으로 넣지 않는다.
1. **project-source — 등록 프로젝트를 안전하게 읽는다** (production 약 220줄) — 읽을 절: §2, DESIGN §3·§5·§13·§17.11. 부족한 것: 1-1, 1-2.

기존 projectRegistryRead를 재사용해 등록 목록과 콘솔 시작 프로젝트를 합치고 경로 중복을 제거한다. 이름·목록 순번이 아닌 안정적인 프로젝트 식별자를 제공한다. core/store에는 기존 Open을 바꾸지 않는 읽기 전용 연결 경로를 추가한다. 외부 DB를 조회할 때 DB 파일 생성·스키마 적용·migration을 하지 않는다. SQLite가 WAL 읽기에 만드는 `-wal`·`-shm` 보조 파일은 허용하며 `immutable=1`은 쓰지 않는다. 없는 DB, 지원하지 않는 스키마, 잘못된 등록 경로는 해당 프로젝트의 조회 불가로 남기고 다른 프로젝트 결과는 제공한다. 클라이언트가 보낸 경로를 직접 열지 않고 등록된 프로젝트 식별자를 서버에서 해석한다. 새 registry나 DB 테이블은 만들지 않는다.

리뷰 전 필수 완료 조건 테스트: TestConsoleProjectSources: 현재 프로젝트 포함·중복 제거·동명 다른 경로 구별·미등록 ID 거부. TestStoreReadOnly: 없는 DB 미생성(보조 파일 포함)·기존 DB 읽기·다른 연결이 commit한 WAL 내용 조회·쓰기 실패·조회 전후 스키마와 데이터 불변. 기존 DB의 파일 목록 비교는 `-wal`·`-shm` 외 새 파일이 없음을 본다. 임시 프로젝트 fixture만 사용한다.

변경 허용 경로: cmd/theora/project.go, cmd/theora/console_projects.go, cmd/theora/console_projects_test.go, core/store/store.go, core/store/read.go, core/store/read_test.go, docs/core/design/05-storage.md.

touches: cmd/theora/console_projects.go, core/store/read.go. deps: 없음.

brief — 왜: 현재 콘솔은 한 프로젝트만 읽고 일반 store.Open은 조회 중에도 DB를 변경한다. 무엇을: 등록 프로젝트 목록과 외부 DB 읽기 전용 연결을 제공한다. 어떻게: 기존 registry와 store를 확장하되 생성·migration 없는 읽기 경로를 둔다.

2. **project-data — 여러 프로젝트의 보드와 완료 목록을 조회한다** (production 약 250줄) — 읽을 절: §2·§4, DESIGN §3·§17.11. 부족한 것: 1-1, 1-3.

consoleTasks의 읽기 projection과 기존 보드 행·graph sources 계산을 프로젝트마다 재사용하고 출처를 붙인다. 운영용 snapshot의 engine/control/quota/inbox와 조회 데이터를 분리한다. 새 조회 API를 통해 프로젝트 목록·상태별 태스크·Goal·그래프 자료·완료 목록을 제공한다. 전체 데이터에 프로젝트·검색 필터를 적용하고 완료 목록에만 정렬/Goal 그룹 후 기존 50행 페이지 분할을 한다. Goal 그룹은 프로젝트+Goal로 구별하고 페이지 경계에서 제목을 반복한다. 보드와 그래프에는 새 페이지 제한을 넣지 않는다. 읽기 실패는 프로젝트별 오류로 표시하며 결과가 일부라는 사실을 숨기지 않는다. 새 엔드포인트만 추가해 기존 단일 프로젝트 UI가 계속 동작하는 상태로 끝낸다.

리뷰 전 필수 완료 조건 테스트: TestConsoleProjectData: 동명 Goal/Task를 가진 두 프로젝트의 출처·counts·graph_sources 분리, 외부 DB 실패 시 부분 결과 표시, 닫힌 Goal의 완료 포함. TestConsoleProjectDonePage: 51개 이상 행을 합친 뒤 검색·완료순·Goal별 정렬과 페이지 분할, 안정 동률 정렬. 기존 TestConsoleDonePaginationIncludesClosed 유지.

변경 허용 경로: cmd/theora/console_projects.go, cmd/theora/console_project_data.go, cmd/theora/console_project_data_test.go, cmd/theora/console_api.go, cmd/theora/console_snapshot.go, cmd/theora/console_snapshot_test.go, docs/core/design/17-11-console.md.

touches: cmd/theora/console_project_data.go, cmd/theora/console_api.go, docs/core/design/17-11-console.md. deps: project-source.

brief — 왜: 전체 프로젝트 보드에는 현재 단일 store snapshot 밖의 조회 자료가 필요하다. 무엇을: 프로젝트 출처를 가진 보드와 완료 목록 API를 제공한다. 어떻게: 기존 projection을 프로젝트별로 적용하고 완료만 합산 후 페이지 분할한다.

3. **project-detail — 프로젝트별 상세 조회와 쓰기 경계를 구분한다** (production 약 230줄) — 읽을 절: §2, DESIGN §3·§13·§17.3·§17.11. 부족한 것: 1-2, 1-3.

태스크 상세·Goal·로그·원본 및 로그 상세 요청을 명시된 프로젝트의 store로 보낸다. 기존 프로젝트 인자가 없는 URL은 현재 콘솔 프로젝트로 해석한다. 새로운 출처 인자는 경계에서 검증·분리한 뒤 기존 엄격 query parser에 전달해 잘못된 query를 무시하지 않는다. uiHandlerControl의 consoleControl.write와 uiWrite 두 POST 경로에서 외부 프로젝트를 지정한 요청을 거부한다. 현재 프로젝트의 실행·답변·지시·재시도·예산 승인·Goal 닫기·설정 계약은 유지하며 외부 조회를 위해 새 consoleControl/Telegram/엔진 연결을 만들지 않는다. 브라우저가 현재 프로젝트 작업을 보낼 때도 명시적인 출처를 넣을 수 있게 한다.

리뷰 전 필수 완료 조건 테스트: TestConsoleProjectDetail: 같은 g/t를 가진 A/B의 상세·Goal·로그·원본 링크 분리, 기본 링크는 현재 프로젝트, 미등록 출처·중복/불명 query 거부. TestConsoleProjectWriteScope: 두 POST 경로 모두 외부 쓰기를 거부하며 양쪽 DB가 변하지 않고 현재 프로젝트 요청은 원래대로 동작한다.

변경 허용 경로: cmd/theora/console_projects.go, cmd/theora/console_project_data.go, cmd/theora/console_project_detail.go, cmd/theora/console_project_detail_test.go, cmd/theora/console_api.go, cmd/theora/console_log.go, cmd/theora/console_log_detail.go, cmd/theora/ui.go, cmd/theora/console_write.go, cmd/theora/console_write_test.go, docs/core/design/17-11-console.md.

touches: cmd/theora/console_project_detail.go, cmd/theora/console_api.go, cmd/theora/ui.go, docs/core/design/17-11-console.md. deps: project-data.

brief — 왜: 다른 프로젝트의 동명 태스크를 읽거나 작업 대상으로 잘못 선택하면 안 된다. 무엇을: 출처별 상세 조회와 원래 프로젝트에 한정한 쓰기를 보장한다. 어떻게: 기존 요청 경계에서 프로젝트를 해석하고 두 쓰기 경로에서 대상을 검사한다.

4. **project-navigation — 프로젝트 필터와 사이드바 선택을 함께 바꾼다** (production 약 250줄) — 읽을 절: §2, DESIGN §3·§17.11·§17.24. 부족한 것: 1-1, 1-3, 1-4.

/projects는 전체 목록, /tasks는 전체 프로젝트 보드, 프로젝트명 클릭은 해당 프로젝트의 보드로 연결한다. URL의 조회 범위를 기준으로 필터·사이드바 active·제목을 파생한다. 목록 범위와 선택 태스크의 출처를 별도로 기록하고 검색·보기·완료 페이지 번호도 재진입에 복원한다. Task/Goal 캐시와 선택 키에 프로젝트를 포함하고 기존 엔진 Task ID는 바꾸지 않는다. 기존 serial 패턴으로 이전 프로젝트의 늦은 응답을 폐기한다. 외부 프로젝트의 상세에서 모든 쓰기 UI를 없애고 현재 프로젝트의 요청에는 출처를 명시한다. 운영 버튼·한도·설정은 원래 프로젝트명으로 표시한다. 기존 프로젝트 상세·Goal 설계 링크에는 보조 접근 경로를 남긴다. 현재 상태별 보드가 새 조회 자료를 사용하는 동작까지 연결한다.

리뷰 전 필수 완료 조건 테스트: TestConsoleProjectNavigation 및 실행 가능한 JS fixture: 전체→A→B→전체에서 필터·사이드바·counts 일치, 뒤/앞으로·새로고침·직접 상세 URL, 완료 목록 문맥과 외부 상세 출처 별도 유지, A의 느린 결과가 B를 덮지 않음, 외부 쓰기 UI 없음·현재 프로젝트 동작 유지. 기존 ConsoleNavigate 검증 유지.

변경 허용 경로: cmd/theora/console/console.js, cmd/theora/console/views.js, cmd/theora/console/index.html, cmd/theora/console/console.css, cmd/theora/console_project_route_test.go, cmd/theora/console_project_route_test.mjs, cmd/theora/console_nav_test.go, cmd/theora/console_shell_test.go, cmd/theora/console_board_views_test.go, docs/core/design/17-11-console.md.

touches: cmd/theora/console/console.js, cmd/theora/console/views.js, cmd/theora/console/index.html, docs/core/design/17-11-console.md. deps: project-detail.

brief — 왜: 프로젝트 필터와 탐색 표시가 다르면 현재 보는 범위를 알 수 없다. 무엇을: 필터·사이드바·URL·상세가 같은 프로젝트 문맥을 공유한다. 어떻게: URL에서 조회 상태를 파생하고 프로젝트가 포함된 키와 기존 serial을 사용한다.

5. **project-views — 모든 보드 보기에서 프로젝트 범위를 유지한다** (production 약 240줄) — 읽을 절: §2, DESIGN §3·§17.11·§17.24, docs/design/graph-edge-routing.md §0~3. 부족한 것: 1-3, 1-4.

상태별·Goal별·그래프에 같은 프로젝트·검색 범위를 적용하고 보기 전환 시 유지한다. 그래프는 프로젝트 단위로 기존 Goal 레이아웃을 재사용하며 프로젝트 간 가짜 간선을 만들지 않는다. marker ID·노드·그룹·스크롤·포커스 키도 프로젝트를 구분한다. 소속 프로젝트를 표/Goal 그룹/그래프에서 알아볼 수 있게 한다. 다른 프로젝트의 변경은 프로젝트/보드/완료 화면에서 기존 60초 간격을 재사용해 읽고, 숨겨진 탭은 멈췄다가 복귀 시 갱신한다. 현재 SSE와 겹친 요청은 합친다. 운영 정보는 원래 프로젝트 snapshot, 조회 counts는 현재 조회 범위로 유지한다. 다른 페이지에는 새 polling을 추가하지 않는다.

리뷰 전 필수 완료 조건 테스트: TestConsoleProjectViews: 동일 Goal/Task ID의 A/B를 세 보기에서 구분, 필터·검색·counts 일치, 보기 전환 시 범위 유지. 기존 Node 그래프 fixture 확장: 프로젝트별 marker 유일·간선 분리·포커스와 스크롤 유지. 외부 프로젝트 갱신·숨긴 탭 중단·복귀 즉시 갱신·SSE 동시 요청 중복 방지 확인.

변경 허용 경로: cmd/theora/console/console.js, cmd/theora/console/views.js, cmd/theora/console/graph.js, cmd/theora/console/console.css, cmd/theora/console_project_views_test.go, cmd/theora/console_project_route_test.mjs, cmd/theora/console_board_views_test.go, cmd/theora/console_graph_route_test.go, cmd/theora/console_graph_test.go, cmd/theora/console_graph_test.mjs, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md.

touches: cmd/theora/console/console.js, cmd/theora/console/views.js, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md. deps: project-navigation.

brief — 왜: 필터가 한 보기만 바꾸거나 다른 프로젝트 갱신이 멈추면 전체 조회가 불완전하다. 무엇을: 세 보기가 같은 범위와 최신 조회 자료를 사용한다. 어떻게: 프로젝트별 그래프 입력을 분리하고 기존 갱신 경로와 60초 조회를 결합한다.

6. **table-columns — 보드와 완료 표의 열 표시를 통일한다** (production 약 240줄) — 읽을 절: §3, DESIGN §3·§17.24. 부족한 것: 1-5, 1-6.

vanilla JS 구조에서 표 골격·열 정의·열 ID만 공통화한다. 기존 boardTable/goalBoardTable/doneTable 호출자를 함께 연결하며 화면별 열과 그룹/행 생성은 유지한다. 새 table.js는 static 허용 목록과 모듈 import를 등록한다. Goal 열 초기 320px를 적용하고 위치 기반 nth-child 폭/숨김 의존을 열 ID 기반으로 바꾼다. 상세를 열 때 Attempt·Commit·완료를 숨기는 규칙과 좁은 화면의 필수 열 숨김을 제거하고 래퍼 가로 스크롤을 제공한다. 기존 접힌 그룹·선택·포커스·변경 없는 DOM 보존을 유지한다. 제목 전체 내용은 포인터와 키보드로 확인 가능하게 한다. 이번 Task에는 크기 조절 이벤트·저장은 넣지 않는다.

리뷰 전 필수 완료 조건 테스트: TestConsoleTableColumns: 화면별 필요한 열·기본 너비·colspan·그룹 펼침 일치. 기존 ConsoleDetailRelatedAndDone/BoardTableMarkup/ConsoleGoalBoard 계약을 새 동작으로 수정한다. 실제 DOM 검증에서 상세 열기/확대/닫기·390px에서 Attempt/Commit/완료가 접근 가능하고 표 스크롤이 작동한다.

변경 허용 경로: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console_api.go, cmd/theora/console_table_test.go, cmd/theora/console_table_test.mjs, cmd/theora/console_board_test.go, cmd/theora/console_polish_test.go, cmd/theora/console_board_views_test.go, docs/core/design/17-24-console-layout.md.

touches: cmd/theora/console/table.js, cmd/theora/console/views.js, cmd/theora/console/console.css, cmd/theora/console_api.go, docs/core/design/17-24-console-layout.md. deps: project-views.

brief — 왜: 현재 상세 패널 CSS가 완료 정보를 숨기며 화면마다 표 규칙이 다르다. 무엇을: 공통 열 정의와 가로 스크롤로 필요한 정보를 유지한다. 어떻게: 기존 렌더러가 작은 공통 표 골격을 사용하고 위치 기반 숨김을 제거한다.

7. **table-sizing — 조절한 열 너비를 브라우저에 저장한다** (production 약 230줄) — 읽을 절: §3, DESIGN §3·§17.24. 부족한 것: 1-5.

table.js의 열 ID에 드래그와 키보드 크기 조절을 연결한다. 최소 너비·포인터 캡처·취소와 focus/aria를 제공하며 드래그 종료를 태스크 클릭으로 처리하지 않는다. 드래그 중 refresh가 핸들을 제거하지 않게 기존 DOM 갱신과 조율한다. 드래그 종료 및 키보드 조절 확정 때 localStorage에 저장한다. 태스크보드 상태별/Goal별의 같은 열 ID는 너비를 공유하고 완료 표는 독립 키로 저장한다. 재렌더·브라우저 재실행·같은 origin 서버 재시작 후 복원한다. 손상값·비유한/범위 밖 수치·storage 예외에는 기본값을 사용한다. 좁은 화면의 레이아웃이 저장 너비를 덮지 않게 한다.

리뷰 전 필수 완료 조건 테스트: TestConsoleTableSizing 및 Node assert fixture: 최소/최대 경계·숫자 검증·알 수 없는 열·손상 JSON·storage 예외. 실제 DOM 검증은 기존 TestConsoleTableColumns처럼 임시 프로필의 headless Chromium/Edge에서 실제 console.js·table.js를 실행하고, 페이지 안에서 PointerEvent·KeyboardEvent를 dispatch해 drag/키보드 조절→같은 임시 프로필로 다시 연 페이지에서 복원(브라우저 재실행 사이에 저장값이 남지 않으면 같은 페이지 재렌더 복원으로 확인하고 재실행 복원은 미확인으로 적는다), pointercancel·drag 중 refresh, 클릭 오인 없음, 보드/완료 독립과 narrow→desktop 값 보존을 확인한다. DevTools 원격 연결·자동화 프로토콜은 쓰지 않는다. 합성 pointerId로 setPointerCapture가 실패해도 drag는 계속되며 그 실패는 테스트 원문에 남긴다. OS 실제 포인터 입력과 포인터 캡처 동작은 미확인으로 두고 착륙 뒤 운영자가 확인한다(§0 착륙 뒤 운영 관찰). 리뷰는 이 미확인을 결함으로 보지 않는다.

변경 허용 경로: cmd/theora/console/table.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console_table_test.go, cmd/theora/console_table_test.mjs, docs/core/design/17-24-console-layout.md.

touches: cmd/theora/console/table.js, cmd/theora/console/console.js, cmd/theora/console/console.css, docs/core/design/17-24-console-layout.md. deps: table-columns.

brief — 왜: 매번 좁은 열을 다시 넓혀야 하는 불편을 없애야 한다. 무엇을: 조절한 열 너비를 화면별로 저장하고 다시 연 표에 복원한다. 어떻게: 열 ID 기반 크기 조절과 localStorage를 연결한다.

8. **done-view — 완료 목록을 프로젝트와 완료 시각으로 찾는다** (production 약 230줄) — 읽을 절: §3·§4, DESIGN §3·§17.11·§17.24. 부족한 것: 1-6, 1-7.

완료 페이지에 프로젝트 필터·Goal별/완료순 전환·검색을 연결하고 기본은 최근 완료순으로 한다. 범위·검색·보기 변경 시 페이지를 1로 되돌린다. updated_at이 done 전이 시각으로 유지되는 기존 store 계약을 그대로 사용하고 새 DB 필드/backfill을 만들지 않는다. 같은 연도는 월일시분, 다른 연도는 연도 포함으로 브라우저 현지 시각을 표시한다. 비교는 원본 시각으로 하고 동률은 안정 키로 정렬한다. 상세에도 done·attempt·commit·완료 시각을 함께 표시하고 값 없음은 —, attempt 0은 0이다. 상세 URL 새로고침과 닫기 후 완료 목록의 범위·보기·검색·페이지를 복원한다.

리뷰 전 필수 완료 조건 테스트: TestConsoleDoneViews: 프로젝트 필터·검색·Goal별·완료순·50행 페이지와 변경 시 페이지 reset. TestConsoleDoneTime: 어제 10시/18시 구분·연도 변경·잘못된 시각·빈 commit·attempt 0. 상세 선택/확대/닫기/직접 URL 후에도 Attempt/Commit/완료가 남고 출처와 목록 문맥이 유지된다.

변경 허용 경로: cmd/theora/console/console.js, cmd/theora/console/views.js, cmd/theora/console/table.js, cmd/theora/console_api.go, cmd/theora/console_project_data.go, cmd/theora/console_done_test.go, cmd/theora/console_table_test.mjs, cmd/theora/console_snapshot_test.go, cmd/theora/console_board_test.go, cmd/theora/console_detail_tabs_test.go, cmd/theora/console_project_route_test.mjs, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md.

touches: cmd/theora/console/console.js, cmd/theora/console/views.js, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md. deps: table-sizing.

brief — 왜: 상대 날짜와 사라지는 열로는 특정 시각에 완료된 작업을 찾기 어렵다. 무엇을: 프로젝트/Goal별 완료 조회와 절대 완료 시각·상세 정보 보존을 제공한다. 어떻게: 기존 완료 시각 projection과 공통 표를 사용하고 완료 문맥을 URL에 유지한다.

9. **sidebar-layout — 사이드바와 보드 검색 배치를 정리한다** (production 약 150줄) — 읽을 절: §3, DESIGN §3·§17.24. 부족한 것: 1-4, 1-8.

로컬 사용자 footer와 관련 CSS를 제거하고 quota-card의 기존 margin-top:auto로 하단 배치를 유지한다. 로고·타이틀을 왼쪽, 접기 버튼을 같은 행 오른쪽에 두고 order:-1을 제거한다. 접힌 상태의 펼치기 버튼 접근과 aria를 보장한다. 보드와 완료 상단은 프로젝트 선택→보기 버튼→검색 순서이며 검색 기본 약 320px, 좁으면 다음 줄로 내린다. 현재 고정 46px 헤더의 height/max-height/overflow-y:hidden 규칙도 함께 조정해 줄바꿈된 입력이 잘리지 않게 한다. 한도 팝오버와 운영 버튼의 기존 동작을 유지한다.

리뷰 전 필수 완료 조건 테스트: 기존 ConsoleShell/ConsoleNav/ConsolePolish 계약을 새 배치에 맞게 수정한다. 리뷰 전 실제 DOM에서 tab 순서·버튼 접근성·숨김 상태를 확인한다. 착륙 뒤 1440/1024/390px에서 긴 프로젝트명·상세 열림/닫힘·사이드바 접힘/펼침·한도 팝오버·검색 줄바꿈을 확인하고 스크린샷을 남긴다. 순수 배치를 위한 구현 복제 단위 테스트는 추가하지 않는다.

변경 허용 경로: cmd/theora/console/index.html, cmd/theora/console/console.css, cmd/theora/console/console.js, cmd/theora/console_shell_test.go, cmd/theora/console_nav_test.go, cmd/theora/console_toggle_place_test.go, cmd/theora/console_polish_test.go, docs/core/design/17-24-console-layout.md.

touches: cmd/theora/console/index.html, cmd/theora/console/console.css, docs/core/design/17-24-console-layout.md. deps: done-view.

brief — 왜: 불필요한 사용자 표시와 접기 버튼·좁은 검색란이 공간을 낭비한다. 무엇을: 사이드바 하단과 상단 조작 순서를 정리하고 좁은 화면에서도 검색을 쓴다. 어떻게: 기존 flex 배치를 조정하고 고정 헤더 높이와 숨김 규칙을 함께 바꾼다.

전체 검사는 gate가 한다. Task가 실제로 수정하는 설계 정본만 해당 Task의 touches에 넣고 함께 갱신한다. §17.11의 단일 프로젝트 가정과 §17.24의 열 숨김/상대 완료 시각/고정 헤더 높이는 이 설계로 바뀌는 범위만 수정한다.
