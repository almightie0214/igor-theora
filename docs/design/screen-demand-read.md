# 초기 본문 전송을 필요할 때 조회로 바꾼다 (screen-demand-read)

화면 연결은 Task 목록 정보만 받고 본문 검색·상세는 필요할 때 읽으며, SSE 송신은 고정 5초 경과가 아니라 요청 수명으로 끝난다.

## 0. 결과와 확인

### 요청과 공통 결정
상위 전체안의 정본은 이 대화 152의 사용자 요청과 결정이다. 별도 상위 설계 파일은 없다. 처음 요청은 “Json parser 에러가 자꾸 보이고있어. 원인 파악해줘.”이며 첨부 오류는 `JSON · SSE /events base · SyntaxError · JSON Parse error: Unterminated string`이다. 이후 사용자는 “재현은 됐고, 지금 코드로 확인 된 비정상적 동작만 해결해보자.”, “5초 제한은 보인김에 빼는개 좋겠는데. 본문검색은 필요할때 검색하면 되는거 아닌가?”라고 범위를 정했고, 두 변경 설명 뒤 “좋아. 초안 작성해줘.”라고 요청했다.

이 결정은 모든 Task에 공통 적용한다. 추가 연결 단절 재현·실제 휴대폰 환경 제출을 구현 선행으로 요구하지 않는다. WebKit 버퍼 가설을 확정 원인으로 취급하거나 브라우저 재접속 정책을 바꾸지 않는다. 현재 코드에서 확인한 목록/본문 결합과 고정 송신 deadline을 바꾸며, 제거에 필요한 요청·출처 작업의 취소/합류를 같은 소유점에서 완성한다. 이 Goal 완료를 iPhone 간헐 오류의 최종 해결 확인으로 확대하지 않는다. 기존 완료 Task의 약속 위반을 특정한 것이 아니라 전송·조회 사양 변경이므로 `defect_of`는 비운다.

### 관찰 가능한 결과
- 최초 연결·재접속의 `base`와 이후 `rows`의 모든 Task 목록 배열은 `spec`·`touches` 상세 원문을 보내지 않는다. `/api/snapshot`, `/api/project-board`, 완료 목록도 같은 목록 투영을 사용한다. 가벼운 전체 Task 식별·상태·의존 정보는 기존 소비자를 위해 유지한다. 전체 과거 Task 행 자체를 모두 없앤다는 뜻은 아니다.
- 빈 검색어에서는 본문 검색 요청이 없다. 기존 검색창에 검색어가 있으면 서버에서 본문까지 검색하고 일치한 출처/Goal/Task 키만 받는다. 목록·그래프는 이미 받은 가벼운 행과 키를 결합한다. 본문 원문을 검색 응답으로 다시 내려받지 않는다.
- 기존 프로젝트 범위, ID·제목·Task 표시 번호·spec의 대소문자 무시 리터럴 부분 일치, 상태별·Goal별·그래프의 일치 결과와 연결에 필요한 비일치 노드, 완료 이력, 상세 원문, 실행 제어를 유지한다. 검색 중·실패·부분 결과를 정상 0건으로 표시하지 않는다.
- 화면 SSE와 대화 응답 SSE 양쪽에서 고정 5초 송신 제한을 없앤다. 느려도 살아 있는 요청은 시간만으로 끊지 않는다. 요청 취소·실제 I/O 오류·UI 종료에는 막힌 Write/Flush와 구독·출처 자원까지 정리하고 반환을 기다린다. HTTP Shutdown의 기존 5초 강제 Close 경계는 별개이며 유지한다.

### 확인 방법과 시점
**리뷰 전 필수 / 구현자 / 임시 프로젝트·임시 홈·기존 Go HTTP 및 Node DOM fixture:** §6 각 Task의 계약 검사를 보강하고 후보 gate와 독립 리뷰로 확인한다. 전체 검사는 gate가 한다. 모든 Task의 `checks`는 `[]`다. gate에 포함되는 전체 기계 검사를 중복 등록하지 않는다. 검토자는 후보 revision에 묶인 gate 원문과 실제 변경을 대조한다. 이 초안 작성·보완에서는 제품 테스트·gate를 실행하지 않았다.

**착륙 뒤 운영 관찰 / 운영 세션 / 새 판본 UI:** [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 Chromium/Edge의 1440×900·1024×768·390×844 라이트/다크에서 보드의 세 보기, 검색·지우기·출처 전환·상세 복귀, 검색 중 상태·오류와 대화 실시간 응답을 영향 범위에서 확인한다. 초기/재접속 전송과 검색 응답이 원문을 싣지 않는지도 본문을 노출하지 않는 방식으로 관찰한다. 판본·환경·캡처·결과·미실행은 `.theora/evidence/screen-demand-read/`에 남기고 사용자에게 캡처를 보낸다. 실제 iPhone의 재발 여부는 별도 운영 관찰이며, 기기·환경 제공이나 재현 성공을 구현·병합 선행으로 만들지 않는다.

외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) §0·§5·§6·연속성 기준을 따른다. 기존 검색창·입력 시점·URL·정렬·열 필터·포커스와 표 틀을 유지한다. 새 검색 모드·버튼·문구 체계를 만들지 않고 기존 읽기 중·실패·부분 결과·수동 새로고침 표현을 재사용한다.

### 관련 책임과 남는 필요
- `json-read-origin`의 정본 카드·설계·read-source를 대조했다. 완료 책임은 오류 출처·안전한 진단이며 전송 결함 해결은 약속하지 않았다. 본문 비노출·취소/늦은 오류 소유권을 유지한다. 본 Goal의 검색 조회는 진단용 추가 요청이 아니라 이번 사용자 결정에 따른 기능 조회다.
- `feature-owned-files`의 정본 설계와 경로/조회 소유 Task를 대조했다. 완료된 기능별 경로 선언을 재사용하고 중앙 URL 분기를 추가하지 않는다. 검색은 기존 `consoleProjectRoutes` 기능군에서 선언한다. 완료 구현을 재배정하지 않는다.
- `header-stop-batch`의 정본과 batch-console·batch-selection·notice-reads의 공급 계약, `history-completion`의 정본과 history-goals를 대조했다. 검색된 고정 목록의 프로젝트별 원자 실행과 검색과 무관한 Goal/프로젝트 전체 실행을 구별하며 완료 요약의 전체 상태·분모·상태/시각 일관성을 유지한다. 실제 DB 복제본·추가 성능 측정을 제출 의무에서 뺀 사용자 결정을 뒤집지 않는다.
- r1 당시 `remove-coordinator`의 명령 조회는 차단되어 실행되지 않았다. 이번에는 제공된 Related goals의 등록 spec·각 Task·deps, 발행 정본 `docs/design/remove-coordinator.md` §2~§6, r1 독립 검토(run 18000)의 대조 결과를 함께 읽었다. plain-status는 현재 알림·상태, plain-handover는 옛 대화 권한, reply-owner는 대화 결과형, 남은 삭제 Task는 runtime·전용 도구/Store·역할 설정을 소유하며 SSE 출처 읽기/송신 수명은 공급하지 않는다. 결과 책임의 이동·중복은 확인되지 않았다. 본 Goal은 역할·상태 전이·엔진을 변경하지 않고 현행 상태 필드를 전달한다. 공유 DESIGN 파일만을 이유로 deps를 추가하거나 다른 등록본을 변경하지 않는다.

상위 사용자 결과와 관련 Goal 완료 뒤에도 남는 필요는 본문을 목록 전송에 결합한 구조 및 SSE 고정 송신 제한이다. r2의 출처 읽기 보완은 원래 요청 종료·자원 정리 결과를 실현할 누락된 소유권 수정이며 새 사용자 결과를 더하지 않는다. 기존 미완료 Task의 공급 결과를 이동·분할하지 않고 외부 deps는 두지 않는다.

## 1. 부족한 것과 직접 확인한 근거

r1 근거 기준은 `e9c6ee7ff25d567a2e8109ef4a0b6cfb3fedb94f`, 이번 보완의 확인 HEAD는 `5a4235edb2ffb43ddf434d446ac10cd1171e8881`이다. 아래 목록/검색/상세/SSE production 인용 파일들은 두 판본의 명시 경로 `git diff`가 빈 출력(exit 0)임을 확인했고, 출처 수명·UI 작업 경계와 DESIGN 절은 다시 직접 읽었다. 줄 번호는 조사 위치이며 구현 때 현행 함수를 다시 읽는다.

1-1. `cmd/theora/console_snapshot.go:387–406`의 `consoleTaskRow`가 목록과 상세에 `spec`·`touches`를 같이 넣고, `cmd/theora/screen_rows.go:247–268`이 전체 `allTasks`를 복제해 `goal_tasks`로 보낸다. 같은 행의 일부가 `tasks`·`graph_tasks`에도 들어간다. `screen_rows.go:297–318`의 delta도 이 전체 필드를 비교한다. 공통 원인은 목록 투영과 본문 소유권의 미분리다. → `lean-rows`.

1-2. `cmd/theora/console/console.js.d/06-board-data.js:36–64`가 받은 전체 행으로 보드를 만들고, `views.js.d/16-board.js:128–129`는 spec을 포함해 브라우저에서 검색한다. `console.js.d/28-board.js:61–64`, `30-goal-board.js:3–53`, `views.js.d/18-graph.js:2–16,40–46`도 같은 predicate로 재필터·강조한다. 본문을 지우기만 하면 본문 전용 일치와 그래프·필터가 깨진다. → `search-view`, 이어 `lean-rows`.

1-3. `cmd/theora/console_project_data.go:20–28,69–94,96–155,204–233`은 q·출처 검증, 읽기 전용 자료, 부분 결과와 서버 필터를 가진다. 현재 서버 필터 :209는 Task 표시 번호를 빼지만 브라우저 `taskLabel`은 `cmd/theora/console/views.js.d/14-base.js:84–86`에서 `T-<seq> | <title>`을 만든다. 단순히 기존 API를 호출하면 현행 검색 결과가 달라진다. → `search-keys`.

1-4. `cmd/theora/console/console.js.d/68-events.js:135–136`의 검색 입력은 즉시 URL·serial을 바꾸어 view를 호출한다. `70-screen.js:4–50,73–135`는 동기 재구성이며 보드 검색 재조회 panel 경로가 없다. 비동기 검색 뒤 SSE 덮어쓰기·늦은 결과·숨은 동안 무효화 누락을 막을 소유점이 필요하다. 공통 GET 취소/오류 경계 `14-panels.js:131–145`를 재사용한다. → `search-view`.

1-5. `cmd/theora/console_events.go:191–197`과 `console_design_stream.go:264–274`가 `now+5s` 송신 deadline을 설치하고, 대화 keepalive도 `console_design_stream.go:193–203`에서 공통 writer를 쓴다. `console_events.go:152–188`의 context select는 Write/Flush 안에서 막히면 실행되지 않는다. `ui_lifecycle.go:70–102,105–143`의 BaseContext·admitWork·Shutdown/Close·joinWork를 재사용하되 송신 중 취소를 별도로 전달해야 한다. → `stream-life`.

1-6. 상세 원문 소유자는 `cmd/theora/console_task.go:67–105`, `console_goal.go:26–52`, 브라우저 `console.js.d/50-detail.js:20–32,109–136`이다. 완료/비교 후보는 `console_done.go:34–52`, `console_compare.go:72–124`에서 검색/후처리에 전체 행을 쓴다. 전역 row에서 필드를 없애면 상세와 서버 검색까지 깨지므로 전송 직전 목록 투영만 나눈다. → `lean-rows`.

1-7. 검토 지적 1의 공통 원인은 HTTP handler의 합류와 공유 출처 작업의 합류를 같은 것으로 본 것이다. `cmd/theora/screen_rows.go:72–99`는 UI ctx에서 출처를 만들고 마지막 참조에서 cancel만 하며, :130–160은 별도 work goroutine을 시작한다. :163–180의 base는 취소 불가능한 read mutex 대기와 src.ctx 조회를 수행한다. :209–214의 Store.Close는 load 반환 뒤다. 반면 `ui_lifecycle.go:105–113,137–142`의 workWG는 handler 반환만 기다린다. `console_events.go:228–242`의 첫 base 및 정리도 같은 소유자를 사용한다. 따라서 송신 취소만 고치면 마지막 구독자의 handler·joinWork가 출처 작업/Store.Close보다 먼저 끝날 수 있고, 첫 base 중 클라이언트 취소는 읽기/잠금 대기를 종료시키지 못한다. → `source-life`, 그 계약을 소비하는 `stream-life`.

이 대화 앞선 읽기 표본은 첫 base 5,349,317 bytes·한 data 행, Task 1,399개·spec 값 합 약 3.3MB였다. 이전 조사 표본이지 이번 재측정·개선율 근거가 아니며 용량 상한으로 쓰지 않는다. PC와 Tailscale 경유 JSON은 정상 파싱됐고 iPhone 실패 본문은 확보하지 못했다. 추가 재현은 사용자 결정에 따라 제외한다.

## 2. 검색할 때만 서버에서 읽기

### 2.1 검색 요청과 결과
기존 `consoleProjectRoutes` 안에 GET `/api/project-search`를 선언하고 실행 내용은 새 `cmd/theora/console_search.go`가 소유한다. 새 기능군이나 중앙 경로 목록을 만들지 않는다. 허용 query는 project(기존 등록 출처 ID 또는 빈 전체 범위), q 각각 최대 한 번이며 q는 필수·빈 문자열 거부다. 공백 검색어를 trim하지 않는다. 미지·중복·인코딩 오류·없는 명시 출처는 400이다. 기존 Host·메서드·no-store 및 출처 resolver/read-only/Close를 사용하고 파일 경로를 출처로 받지 않는다. 검색은 저장·엔진 wake·provider 조회를 하지 않는다.

기존 `consoleReadProjects`/서버 필터를 재사용하며 응답은 `{q,matches:[{project,goal,id}],projects,partial,registry_error}`다. matches는 실제 등록 자료의 중복 없는 키만 담고 spec·touches·상세·본문 발췌를 넣지 않는다. 기존 출처 순서·Task seq로 안정화한다. 이미 받은 가벼운 행으로 표시하며 결과 수 상한·잘라내기·새 페이지·FTS/schema·영속 검색 인덱스를 추가하지 않는다.

보드의 기존 검색 문자열은 프로젝트 이름, Goal 저장 ID, Goal 제목, `T-<seq> | <title>`(seq 없으면 id), Task 저장 ID, spec을 공백으로 연결한 대소문자 무시 리터럴 부분 일치다. `%`, `_`, 따옴표를 연산자로 해석하지 않는다. Task 표시 번호 검색도 맞춘다. 완료 이력·비교 후보의 현행 서버 검색 범위는 별개로 유지하며 자동 확대하지 않는다. 성공 0건·일부 출처 실패·전체 실패를 구별한다. SQL·Store 취소는 정상 빈 결과가 아니며 검색 원문은 서버 메모리에서만 사용한다.

### 2.2 브라우저의 검색 소유권
새 `cmd/theora/console/console.js.d/27-board-search.js`에 검색 수명·결과 키 집합·요청 key·dirty를 둔다. 기존 get과 주소/serial 취소를 사용한다. 검색 key는 trim하지 않은 검색어·선택 출처·현재 읽을 수 있는 출처 집합이며 늦은 성공과 실패 모두 key·화면·serial로 버린다. 빈 q 또는 보드 이탈은 요청/결과 소유권을 해제하고 본문 조회를 하지 않는다. 기존 검색창·즉시 입력·URL을 유지하고 임의 debounce 시간을 추가하지 않는다.

보드 조립은 sourceViews를 변경하지 않는 복제 행에 현재 key의 일치 여부를 붙인다. 모든 관련 행에 참/거짓을 명시하여 spec만 일치한 Task도 상태별·Goal별·열 필터·그래프에 남고 필요한 비일치 선행은 일치 강조를 받지 않게 한다. 다른 query 표식을 재사용하지 않는다. taskMatches의 모든 보드/그래프 소비 지점을 전환하며 원문 별도 다운로드·브라우저 본문 사본/인덱스를 만들지 않는다.

빈 검색어는 SSE 메모리 행을 즉시 사용하고 검색어가 있을 때만 검색 API를 읽는다. 확정 결과가 없으면 기존 읽기 중 표시를 쓰고 잘못된 0건/일괄 실행 대상을 만들지 않는다. 같은 query 갱신 실패는 이전 결과·마지막 확인 시각·실패를 남기고 기존 수동 새로고침으로 다시 읽는다. 다른 query의 결과는 현재 결과나 실행 대상으로 쓰지 않는다. 부분 결과는 기존 출처별 오류로 보이고 실패 출처를 성공 0건으로 메우지 않는다.

SSE base, 현재 검색 범위의 tasks·goals·task_edges·projects tables 변경은 검색을 dirty로 만든다. 읽기 중 변경은 합쳐 후속 읽기로 채우며 key 변경 뒤 작업은 버린다. spec만 바뀌어 얇은 rows delta가 없어도 tables가 재검색을 일으킨다. 숨은 문서는 dirty만 보관하고 복귀·수동 갱신에 현재 query를 보충한다. 검색 없는 화면·대화·설정에서 검색하지 않고 polling·새 retry를 만들지 않는다.

검색 키는 표시 필터이지 실행 정본이 아니다. 검색 결과의 헤더 고정 목록은 기존 `/execution` batch와 검증을 쓰고 Goal/프로젝트 전체 실행은 검색과 무관한 sourceViews의 전체 미완료 범위를 쓴다. 접수 generation·실행/일시정지·포커스를 바꾸지 않는다.

## 3. 목록과 상세의 전송 분리

`consoleTaskRow`·Store의 내부 원문은 유지한다. 새 `cmd/theora/console_list_rows.go`의 비공개 투영이 행을 복제해 spec·touches만 제외하고 나머지 목록·그래프·상태/의존·실행 필드를 유지한다. 서버 검색·완료 요약·비교 계산은 투영 전 원문을 쓰고 상세는 기존 Task/Goal API가 소유한다.

같은 원인의 모든 목록 출구에 적용한다: `/events` base/rows의 goal_tasks·tasks·graph_tasks, `/api/snapshot` Task 배열, `/api/project-board` tasks·goal_tasks·graph_sources 내부 배열, `/api/project-done`·`/api/done`의 목록/중첩 Task 행. 내부 행을 파괴적으로 삭제하지 않는다. 비교 후보의 touches 개수는 유지한다. Goal summary·진행 수·inbox·대화 안 읽은 수·질문 표시는 제거 대상이 아니다.

SSE의 이전 snapshot과 delta 비교도 목록 투영을 사용한다. 본문 변경만으로 큰 행을 보내지 않되 tables 무효화는 남긴다. 열린 상세의 기존 panel GET과 검색의 무효화가 최신 원문·일치 키를 읽는다. 얇은 행 병합은 이미 읽은 state.task.spec·touches를 빈 값으로 덮지 않으며 생략과 빈 값을 구별한다. 상세 취소·늦은 응답 소유권은 유지한다.

가벼운 전체 Task metadata 행과 goal_tasks/tasks 사이의 중복 자체는 남는다. 전면 정규화·모든 과거 행 지연 조회는 이번 결과가 아니다. 전체 spec을 매 연결마다 보내는 결합부터 끊으며 새 저장소·설정·캐시 프로토콜·크기 상한·압축·응답 조각 프로토콜을 만들지 않는다.

## 4. 요청 수명에 묶인 출처 읽기와 SSE 송신

r1 검토 지적 1은 송신 handler가 반환하면 공유 읽기도 끝났다고 본 가정을 지적했다. 기존 결과를 유지하면서 읽기 소유권을 먼저 고친 뒤 송신 제한을 제거한다. 이는 별도 재현·브라우저 가설 대응이 아니라 같은 종료 결과에 필요한 원인 수정이다.

### 4.1 공유 출처와 첫 base의 취소·합류 (`source-life`)
기존 `screenSource`·`screenRemove`·base·work가 소유한다. 새 전역 worker·작업 큐·역할을 만들지 않는다. 출처의 UI 파생 ctx·refs·현재 snapshot/cursor·표 이름 합집합과 출처별 직렬 읽기는 유지하되 다음을 명시적으로 구현한다.

- **첫 base의 요청 소유권:** base 진입은 요청 ctx를 받는다. read mutex로 무조건 기다리는 대신 요청/출처 ctx 취소와 함께 기다릴 수 있는 직렬 읽기 통로(예: 용량 1 채널)를 사용한다. 대기 중 취소면 읽기·feed 등록을 시작하지 않고 참조를 반납한다. 이미 읽기 중인 base는 요청과 출처 양쪽 취소를 받는 그 읽기 전용 ctx로 load를 동기 호출한다. load 반환과 Store.Close를 마친 뒤만 handler가 정리/반환한다. 다른 base나 변경 읽기가 동시에 같은 출처 snapshot/cursor를 수정하지 않는다.
- **취소를 출처 실패로 전파하지 않기:** base 요청만 취소되면 미완성 결과를 버리고 해당 feed를 등록/발행하지 않는다. 취소 전 성공한 last snapshot/cursor와 다른 구독자의 상태는 유지한다. 요청 취소 때문에 src.failed를 세우거나 다른 stream을 닫지 않는다. 실제 저장소 조회 오류는 기존 출처 실패 경계를 유지한다. 같은 원인의 직렬 통로 대기·진행 중 base·조회 완료와 feed 등록 사이 취소를 함께 처리한다.
- **공유 변경 읽기:** notice/work는 요청 한 개가 아닌 src.ctx를 사용한다. 한 구독자가 떠나도 다른 참조가 남으면 공유 worker를 취소하거나 합류 대기하지 않는다. 읽기 중 변경의 합집합과 후속 읽기는 유지한다. worker 시작을 busy/종료 상태와 같은 잠금 아래 추적해 종료와 새 작업 접수가 경쟁하지 않게 한다. 완료 신호는 load·Store.Close·pending 처리·읽기 통로 반환까지 끝난 뒤 보낸다.
- **마지막 참조의 종료:** 마지막 feed/base 참조를 해제하는 handler가 출처를 닫힘 상태로 전환해 새 notice/work 접수를 막고 src.ctx를 취소한 뒤 이미 시작한 작업 전부를 합류한다. 합류는 consoleSignals.mu·src.mu·읽기 통로를 점유하지 않은 상태에서 기다린다. 이 handler의 workWG.Done 이전에 Store.Close와 worker 반환이 끝나므로 기존 joinWork가 실제 정리까지 기다리게 된다. 마지막 참조 전환과 worker 시작은 같은 소유 잠금 규칙으로 직렬화하여 Wait 뒤 Add·놓친 work를 막는다.
- **새 연결과 종료 경쟁:** 닫히는 출처는 정리 완료까지 같은 출처의 등록 자리에서 구별해 둔다. 새 요청은 자기 ctx로 정리 완료를 기다리고 끝난 뒤 새 출처를 얻거나 취소돼 빠진다. 정리 중인 이전 인스턴스를 다시 쓰거나 같은 출처에 두 읽기 worker를 겹쳐 두지 않는다. 완료 처리에서 기존 인스턴스 identity를 확인해 새 출처를 지우지 않는다. 참조를 얻기 전/후 취소 모두 누수 없이 처리한다. 이는 내부 수명 직렬화이지 네트워크 재시도 정책이 아니다.
- **다중 출처 정리:** 요청이 가진 모든 feed/ref를 먼저 분리·감소시키고 마지막이 된 출처들을 취소한 뒤 잠금 밖에서 합류한다. 한 출처의 정리 대기 때문에 나머지 출처의 마지막 ref 취소가 지연되지 않게 한다. UI 취소는 모든 출처 ctx에 전파된다. 다른 handler가 계속 소유하는 출처는 그대로 유지한다.

기존 work goroutine만 추적하며 base를 분리된 무소유 goroutine으로 옮겨 취소를 흉내 내지 않는다. 필요한 ctx 결합 callback도 정지/합류 책임을 base 호출 안에 두어 반환 뒤 남기지 않는다. Cursor는 조회 성공과 feed 등록의 기존 직렬 경계에서 공개하고 취소된 부분 결과로 전진시키지 않는다. source-life는 아직 고정 5초 송신 정책을 변경하지 않아도 독립적으로 유효한 종료 개선이다.

### 4.2 고정 송신 제한 제거 (`stream-life`)
`consoleStreamWrite`와 `designStreamWrite`의 now+5s 설치를 모두 제거한다. 공통 송신·취소는 새 `cmd/theora/console_stream.go`가 소유하고 화면 projectStream·대화 consoleDesignStream handler 수명 안에서 사용한다. 정상 송신에 미래 deadline을 두지 않으며 요청 ctx 취소 때만 ResponseController로 진행 중 Write/Flush를 깨운다. 취소 callback의 등록·정지·완료 합류는 handler가 소유하고 반환 뒤 writer를 건드리지 않는다. 취소된 뒤 deadline을 다시 미래로 옮겨 송신하지 않는다.

즉시 write deadline은 송신 시간 상한이 아니라 요청 종료 전달 수단이다. 지원되지 않는 writer/취소 장치 오류는 무조건 무시하지 않고 시작 실패 또는 기존 실패 경계로 처리한다. handler당 하나의 취소 수명을 두고 프레임마다 worker를 만들거나 병렬 Write하지 않는다. screen의 첫 base 취소·마지막 출처 release는 §4.1의 계약을 실제로 사용한다. stream-life는 `screen_rows.go`의 선행 API 소비/정리 연결 변경까지 허용하며 취소 중 송신과 출처 읽기 합류를 통합 검사한다.

다른 구독자가 남는 출처 작업은 취소된 handler의 잔존 작업이 아니라 그 구독자가 계속 소유하는 공유 작업이다. 마지막 구독자 종료 및 UI 종료에서는 §4.1의 합류가 끝난 뒤 handler·joinWork가 끝나야 한다. 이 구별 없이 모든 handler가 모든 공유 읽기 종료를 기다리게 하지 않는다. 대화 SSE의 조회는 요청 ctx로 동기 실행되므로 기존 조회 반환·Store.Close 경계를 유지하고 송신 취소 callback과 함께 정리한다.

화면 base/rows/log/tables/ui·keepalive와 대화 snapshot/update/terminal·keepalive가 모두 같은 정책을 쓴다. framing·cursor·순서·실제 읽기 실패 재접속, 30초 keepalive·EventSource 자동 재접속은 그대로다. ReadHeaderTimeout, HTTP Shutdown 5초→Close, 포털/모델 요청 제한과 UI의 기존 종료 순서는 유지한다. 살아 있는 느린 요청이 취소 없이 오래 열려 있을 수 있는 것은 고정 한도 제거의 결과이며 기존 feed 격리는 유지한다. 송신 큐 상한·새 idle timeout을 추가하지 않는다.

## 5. 제외와 문서 변경

- iPhone/WebKit 연결 혼합 가설 대응, 별도 단절 재현 서버, 실기 재현을 리뷰 선행으로 만들기, 브라우저 자동 재접속 교체, JSON 보정·오류 숨김은 제외한다. 안전한 출처 진단은 유지한다.
- 역할 제거·Task 상태 전이·DB schema/인덱스·실행 선택·운영 DB/설정·계정·다른 Goal 작업과 기존 비추적 파일은 변경하지 않는다.
- 임의 용량/일치 수 상한·새 pagination·polling·retry·전역 검색 캐시·외부 의존을 만들지 않는다. 전체 metadata 행/중복 전면 정리·지연 조회는 후속 후보다.
- 동작을 바꾸는 Task가 같은 Task에서 DESIGN을 제자리 수정한다. search-keys: §18.2·§18.11. search-view: §18.3·§18.5. lean-rows: §18.3·§18.6·§18.11. source-life: §3.2·§15.6·§18.3의 handler와 공유 출처 읽기/합류 소유권. stream-life: §18.3·§20.8의 SSE 송신 수명. §20.9는 화면 연속성 읽기 참조로만 유지한다. §3.2·§15.6의 기존 Shutdown 시간·순서는 바꾸지 않되 같은 약속을 설명하는 출처 읽기/합류 문장도 source-life에서 함께 맞춘다. 각 Task는 TESTS.md의 소유 계약을 갱신한다. DESIGN에 과거 관측·날짜·이 Goal 파일 인용을 넣지 않는다.

## 6. Task

width: tasks 5 chain 3 start 2 review-deps 0

### 1. `search-keys` — 필요할 때 일치 Task 키를 조회한다
규모: production 약 120–180줄 예상(미측정). 읽기: 이 설계 §0~§2·§5, DESIGN §3·§18.2·§18.3·§18.5·§18.11·§14.1~§14.3. 부족한 것: 1-3. 기존 프로젝트 기능 선언에 `/api/project-search`를 추가하고 `console_search.go`에서 출처별 서버 검색과 compact 키 응답을 구현한다. 현행 보드 표시 번호·본문 부분 일치와 query 검증·read-only·부분 실패를 지키며 기존 완료/비교 검색 범위를 바꾸지 않는다. DESIGN §18.2·§18.11을 같은 Task에서 고친다.
완료 조건 테스트: 기존 `TestConsoleData/ConsoleProjectData`와 필요 시 `TestHTTPBoundary` 하위 사례에서 두 임시 출처의 동명 Task, spec만 일치, T-번호만 일치, 한글·대소문자·%/_ 리터럴, 0건, 선택 출처, 중복/미지/빈 q/잘못된 인코딩/없는 project, 일부 출처 실패·취소를 검사한다. 응답의 키·부분 상태와 원문 비전송을 함께 확인하고 쓰기가 없음을 fixture DB 상태로 확인한다. 전체 검사는 gate가 한다. checks: `[]`.
허용 경로: `cmd/theora/console_search.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_search_contract_test.go`, `cmd/theora/console_project_data_contract_test.go`, `cmd/theora/console_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
touches: `cmd/theora/console_search.go`, `cmd/theora/console_project_data.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
deps: 없음.
brief — 이유: 본문 검색을 위해 전체 본문을 선전송하는 결합을 끊을 서버 계약이 필요하다. 결과: 검색어가 있을 때 일치한 출처/Goal/Task 키만 조회한다. 방법: 기존 프로젝트 read-only 조회·필터와 기능별 경로 선언을 재사용한다.

### 2. `search-view` — 본문 검색을 서버 키 조회로 바꾼다
규모: production 약 230–290줄 예상(미측정). 읽기: 이 설계 §0·§2·§5, DESIGN §3·§18.3·§18.4·§18.5·§18.7·§14.1~§14.4, UI 디자인 표준과 UI/UX 원칙. 부족한 것: 1-2·1-4. 선행 endpoint의 compact 일치 키를 사용해 보드 검색 소유점을 만들고 모든 로컬 재필터와 그래프 강조가 현재 key의 참/거짓을 사용하도록 바꾼다. SSE 덮어쓰기·spec-only tables·읽기 중 변경·숨김/복귀·수동 갱신을 처리한다. 초기/빈 검색은 조회하지 않고 중간 판본의 원문으로 대체하지 않는다. 기존 표면/문구를 재사용하며 새 번역 키·기존 키 변경/삭제는 계획하지 않는다. DESIGN §18.3·§18.5를 같은 Task에서 고친다.
완료 조건 테스트: 기존 `TestConsoleScreen/rowsBrowser`·`TestConsoleNavigation`의 shipped JS 시나리오에 빈 q 무조회, spec-only·T-번호 일치가 세 보기/열 옵션에 남음, 비일치 선행 연결 유지·강조 없음, A→B 늦은 성공/실패 폐기, 지우기·출처/화면 변경·취소, SSE 검색 유지·spec-only tables 재검색·읽기 중 dirty 후속 읽기·숨김 무조회/복귀 보충·부분 실패/정상 0건 구별을 넣는다. `TestConsoleExecution`에서 검색 고정 batch 대상과 검색과 무관한 전체 실행 범위를 보존한다. 기존 Node 소유자만 사용하며 중복 실행·스타일 단언을 만들지 않는다. 전체 검사는 gate가 한다. checks: `[]`.
허용 경로: `cmd/theora/console/console.js.d/27-board-search.js`, `cmd/theora/console/console.js.d/06-board-data.js`, `cmd/theora/console/console.js.d/70-screen.js`, `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_route_board_test.mjs`, `cmd/theora/console_route_graph_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/browser_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
touches: `cmd/theora/console/console.js.d/27-board-search.js`, `cmd/theora/console/console.js.d/06-board-data.js`, `cmd/theora/console/console.js.d/70-screen.js`, `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/views.js.d/16-board.js`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
deps: `search-keys` — `/api/project-search`의 query·compact 키·부분 결과 계약을 소비한다.
brief — 이유: 단순 원문 삭제는 검색·그래프·갱신을 깨뜨린다. 결과: 현재 검색의 서버 일치 키로 기존 화면을 정확히 거르고 늦은 결과를 버린다. 방법: 기존 get·주소/serial·panel 무효화와 보드 행 조립을 연결한다.

### 3. `lean-rows` — 목록 전송에서 상세 원문을 분리한다
규모: production 약 100–180줄 예상(미측정). 읽기: 이 설계 §0·§2.2·§3·§5, DESIGN §3·§18.3·§18.6·§18.8·§18.11·§14.1~§14.4. 부족한 것: 1-1·1-6. 선행의 원문 비의존 검색을 전제로 목록 투영을 모든 SSE Task 배열과 snapshot·보드·완료 목록에 적용한다. 내부 row·검색·완료 요약 및 Task/Goal 상세 원문·비교 후보 touches 개수·실행/시각은 유지한다. 원문-only tables 무효화를 보존한다. DESIGN §18.3·§18.6·§18.11을 같은 Task에서 고친다.
완료 조건 테스트: 기존 `TestConsoleScreen`의 실제 base/rows와 `TestConsoleData`의 snapshot/project-board/project-done/done 응답에서 중첩 Task 목록의 spec/touches 원문 비전송과 상태·의존·출처·실행 필드 보존을 검사한다. 같은 fixture의 Task/Goal 상세·비교 후보·본문 검색도 정확해야 한다. spec만 길어진 동일 metadata fixture에서 목록 JSON이 본문 크기에 비례해 늘지 않고 상세는 온전함, 원문-only 수정의 tables→검색/상세 갱신, 얇은 행 병합 뒤 상세 원문 유지, 완료 요약 전체 분모/시각 불변을 소유 HTTP/DOM 검사에 둔다. 임의 성능 임계·운영 DB/포트·추가 재현은 요구하지 않는다. 전체 검사는 gate가 한다. checks: `[]`.
허용 경로: `cmd/theora/console_list_rows.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_done.go`, `cmd/theora/console_list_rows_test.go`, `cmd/theora/screen_rows_contract_test.go`, `cmd/theora/console_project_data_contract_test.go`, `cmd/theora/console_contract_test.go`, `cmd/theora/console_history_read_test.go`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/contracts_test.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
touches: `cmd/theora/console_list_rows.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_done.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
deps: `search-view` — 초기/rows에 spec이 없어도 검색·그래프를 유지하는 소비 계약을 사용한다. search-keys는 전이 선행이라 중복 edge를 넣지 않는다.
brief — 이유: 목록과 상세가 같은 행을 그대로 전송해 모든 과거 spec을 매 연결마다 보낸다. 결과: 목록은 가벼운 행이고 상세 원문은 요청할 때만 읽는다. 방법: 내부 조회는 유지하고 공통 목록 투영을 모든 출력 경계에 적용한다.

### 4. `source-life` — 공유 출처 읽기의 취소와 합류를 잇는다
규모: production 약 180–260줄 예상(미측정). 읽기: 이 설계 §0·§4.1·§5, DESIGN §3·§15.6·§18.2·§18.3·§14.1~§14.3. 부족한 것: 1-7. §4.1대로 요청 취소 가능한 첫 base 읽기/직렬 통로 대기, 요청만 취소될 때 공유 출처 비실패, 마지막 참조의 작업 접수 닫기·취소·잠금 밖 합류, 종료 중 새 연결 직렬화와 다중 출처 해제 순서를 screenSource의 기존 소유점에 구현한다. handler가 마지막 출처 load/Store.Close/work까지 기다려 기존 workWG가 이 완료를 포함하게 한다. 별도 UI worker 등록 체계나 무소유 base goroutine을 만들지 않는다. 고정 5초 송신은 이 Task에서 유지한다. DESIGN §3.2·§15.6·§18.3의 관련 소유권 문장을 같은 Task에서 고친다.
완료 조건 테스트: 기존 `TestConsoleScreen`·`TestUILifecycle/shutdown work`에 채널 장벽·synctest를 사용한다. (a) 첫 base load 중 요청 취소, (b) 다른 읽기가 통로를 가진 동안 base 대기 요청 취소, (c) 두 구독자 중 한 base 취소 뒤 다른 구독자의 읽기/갱신 유지와 src.failed 비설정, (d) 마지막 ref 해제와 notice 시작 경합에서 새 work 없음 및 load/Store.Close 완료 전 handler·joinWork 미반환, (e) 새 구독자가 종료 중 출처를 기다리다 취소/새 출처 획득, (f) 다중 출처 모두 먼저 취소한 뒤 합류를 검사한다. 장벽 해제 뒤 구독·refs·work·읽기 통로/Store 정리가 완료되고 base/cursor의 취소 부분 결과가 공개되지 않음을 확인한다. 테스트용 load의 종료/Close 장벽과 실제 임시 Store 경계를 구분하고 생산 전역 hook·sleep·폴링을 넣지 않는다. 전체 검사는 gate가 한다. checks: `[]`.
허용 경로: `cmd/theora/screen_rows.go`, `cmd/theora/console_events.go`, `cmd/theora/screen_rows_contract_test.go`, `cmd/theora/screen_source_test.go`, `cmd/theora/ui_lifecycle_contract_test.go`, `cmd/theora/console_judge_contract_test.go`, `cmd/theora/run_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/03-budgets.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
touches: `cmd/theora/screen_rows.go`, `cmd/theora/console_events.go`, `docs/core/design/03-budgets.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
deps: 없음. 검색·목록 투영을 소비하지 않으며同じ 파일 충돌만으로 순서를 더하지 않는다.
brief — 이유: HTTP handler 합류가 src.work·첫 base 대기의 종료를 포함하지 않아 자원이 남는다. 결과: 개별 요청은 공유 읽기를 망가뜨리지 않고 빠지며 마지막 소유자는 출처 작업 정리까지 기다린다. 방법: 기존 출처의 refs·직렬 읽기·ctx·종료 신호와 handler 정리를 연결한다.

### 5. `stream-life` — SSE 송신을 요청 수명에 묶는다
규모: production 약 100–170줄 예상(미측정). 읽기: 이 설계 §0·§4·§5, DESIGN §3·§15.6·§18.2·§18.3·§20.8·§20.9(화면 연속성 읽기만)·§14.1~§14.3. 부족한 것: 1-5, 선행으로 해결한 1-7의 통합. 두 writer와 keepalive의 고정 5초 deadline을 제거하고 handler 소유 송신 취소 callback·정지/합류를 구현한다. 선행의 취소 가능한 base와 마지막 출처 해제/합류 API를 소비해 송신 취소 뒤 출처 읽기까지 정리한다. screen_rows.go의 선행 계약 소비·정리 연결도 범위에 포함한다. 초기 base·대화 terminal·I/O 오류·UI 취소에서 자원을 해제한다. 정상 요청에 새 한도·idle timer·retry·병렬 writer를 넣지 않는다. 기존 BaseContext·Shutdown/Close·joinWork 순서는 유지한다. DESIGN §18.3·§20.8을 같은 Task에서 고치며 §20.9를 송신 정본으로 쓰지 않는다.
완료 조건 테스트: 기존 `TestConsoleScreen`·`TestConsoleDesign`·`TestUILifecycle/shutdown work`에 제어 writer·채널 장벽·가짜 시간을 사용한다. 화면/대화 각각 정상 Write/Flush가 5초를 넘어도 유지되고 해제 뒤 온전한 frame을 받음, 요청/UI 취소로 막힌 Write/Flush 종료, callback 합류·구독/출처/Store 정리 후 handler·joinWork 완료, 다른 연결 진행·I/O 실패·초기 취소·정상 종료 뒤 callback 잔존 없음·cursor/terminal 의미를 검사한다. 특히 마지막 화면 구독자의 송신이 막힌 중 notice의 src.work가 load에 진입한 뒤 취소하고, 송신 해제만으로 handler·joinWork가 끝나지 않으며 load/Store.Close 장벽 해제 뒤 함께 끝나는 통합 사례를 둔다. 다른 구독자가 남는 대조 사례에서는 그 공유 읽기를 취소/합류하지 않고 남은 stream의 다음 정상 행을 확인한다. source-life의 첫 base/통로 대기 취소 계약을 실제 projectStream 연결에서도 보존한다. 실제 5초 대기·sleep·폴링·실기 절단 재현은 요구하지 않는다. 전체 검사는 gate가 한다. checks: `[]`.
허용 경로: `cmd/theora/console_stream.go`, `cmd/theora/console_events.go`, `cmd/theora/console_design_stream.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console_stream_test.go`, `cmd/theora/screen_rows_contract_test.go`, `cmd/theora/screen_source_test.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/ui_lifecycle_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
touches: `cmd/theora/console_stream.go`, `cmd/theora/console_events.go`, `cmd/theora/console_design_stream.go`, `cmd/theora/screen_rows.go`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
deps: `source-life` — 요청 취소 가능한 base/읽기 통로와 마지막 출처의 작업 취소·합류 계약을 소비한다. 검색·목록 Task와는 독립이다.
brief — 이유: 고정 송신 한도를 지우기만 하면 막힌 쓰기와 공유 읽기의 정리를 보장하지 못한다. 결과: 정상 송신은 시간만으로 끝나지 않고 요청 취소·종료는 전체 소유 자원 정리로 이어진다. 방법: 선행 출처 수명과 기존 HTTP context·UI 합류 경계 안에 송신 취소 수명을 연결한다.

r2 대응: 지적 1은 §1-7·§4.1·source-life 및 stream-life의 통합·경로·검사로, 지적 2는 송신 정본을 §20.8로 정정해 반영했다. 최초 요청·기능 결과·추가 재현 제외는 유지한다. 등록 때 엔진이 마지막 goal-review를 덧붙인다. 이 문서는 미등록 초안이며 검토에 §0의 처음 요청과 공통 결정을 함께 전달한다.
