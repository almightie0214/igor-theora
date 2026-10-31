---
description: 화면 연결이 가벼운 Task 목록만 받고 본문 검색·상세는 필요할 때 읽는 구조, 공유 출처 읽기의 취소·합류, 고정 5초 송신 제한이 없는 SSE 수명
---

# 초기 본문 전송을 필요할 때 조회로 바꾼 화면 (screen-demand-read)

설계 `docs/design/screen-demand-read.md`의 결과다. 정본은 `docs/core/design/18-console.md`(§18.2·§18.3·§18.5·§18.6·§18.11)와 §3.2·§15.6·§20.8이다. 서버·번들 전체 모양은 [[console-ui]], 경로 선언은 [[console-route-contract]]를 본다. 아래는 위키 작성 때 읽은 코드 기준이며 테스트나 브라우저는 실행하지 않았다.

## 무엇이 바뀌었나

원인은 둘이었다. 모든 Task 행이 `spec`·`touches` 원문을 달고 `/events`의 `base`·`rows`로 매 연결마다 나갔고, SSE 송신에는 고정 `now+5s` deadline이 있었다. 설계는 이것을 세 부분으로 나눠 고쳤다.

| 부분 | 결과 | 소유 파일 |
| --- | --- | --- |
| 목록 투영 | 목록 배열에서 `spec`·`touches`를 뺀다 | `cmd/theora/console_list_rows.go` |
| 검색 조회 | 검색어가 있을 때만 서버에서 일치 키를 읽는다 | `cmd/theora/console_search.go`, `console/console.js.d/27-board-search.js` |
| 요청 수명 | 출처 읽기와 SSE 송신이 요청 취소로 끝난다 | `cmd/theora/screen_rows.go`, `console_stream.go` |

설계가 일부러 하지 않은 것: iPhone 간헐 오류의 재현·WebKit 가설 대응, 브라우저 재접속 정책 변경, 결과 수 상한·페이지·FTS·영속 검색 인덱스·캐시, 전체 metadata 행 정규화나 과거 행 지연 조회. 이 Goal은 iPhone 오류의 최종 해결 확인이 아니다. 샘플 용량(첫 base 약 5.3MB 등)은 설계의 이전 조사 표본이지 이 위키가 확인한 개선율이 아니다.

## 목록 투영 (`lean-rows`)

`consoleListRow`는 행을 `maps.Clone`해 `spec`·`touches`만 지우고, 내부 행은 건드리지 않는다. 적용 출구는 다음이다.

- SSE: `screen_rows.go`의 `boardSnapshot`이 `consoleSnapshotList`로 `tasks`·`graph_tasks`를, `allTasks`를 `consoleListRow`로 바꿔 `goal_tasks`를 만든다. `screenRows`의 delta 비교도 같은 얇은 행을 비교하므로 본문만 바뀌면 큰 행이 나가지 않는다. 대신 `tables` 메시지는 그대로 나가 열린 상세와 검색이 다시 읽는다.
- HTTP: `/api/snapshot`(`console_snapshot.go`), `/api/project-board`(`consoleProjectList`가 `tasks`·`goal_tasks`와 `graph_sources` 안쪽 배열을 처리), 완료 목록 `/api/project-done`(`consoleProjectDonePage`, `consoleProjectDoneGroups`)과 `/api/done`(`console_done.go`).

서버 검색, 완료 요약, 비교 후보 계산은 투영 전 원문 행을 쓴다. Task·Goal 상세는 기존 API가 원문을 소유한다. 브라우저의 `paintPush`(`70-screen.js`)는 `state.task`에 얇은 행을 펼쳐 합치는데, 키가 없으면 기존 `spec`이 남는다(생략과 빈 값을 구별). 비교 후보의 `touches` 개수는 유지된다.

## 서버 검색 `/api/project-search` (`search-keys`)

`consoleProjectRoutes()`(`console_project_data.go`)가 선언하고 실행은 `consoleSearchAPI`(`console_search.go`)가 맡는다. 새 기능군은 만들지 않았다.

- query는 `project`(등록 출처 ID, 생략·빈 값은 전체)와 `q` 각각 최대 한 번이고, `q`는 비어 있으면 안 되며 trim하지 않는다. 미지·중복·잘못된 UTF-8은 400이다.
- 기존 `consoleReadProjects`로 읽기 전용 행을 얻어, 출처 순서·Task `seq` 순으로 정렬한 뒤 일치 행의 `{project, goal, id}`만 모은다. 응답은 `{q, matches, projects, partial, registry_error}`이며 본문·발췌는 없다. 요청 취소는 빈 결과가 아니라 오류로 간다.
- 검색 문자열은 프로젝트 이름, Goal ID·제목, `T-<seq> | <title>`(seq 없으면 id), Task ID, spec을 공백으로 이은 값이다. `consoleSearchMatch`가 만든다. 기존 서버 필터는 표시 번호를 빼고 브라우저 `taskLabel`은 넣어서, 그냥 재사용하면 결과가 달라지는 차이를 이 함수가 메웠다. 완료 이력·비교 후보의 검색 범위는 별개이며 넓히지 않았다.
- 소문자화는 `consoleSearchLower`가 한다. Go의 `strings.ToLower`와 JavaScript `toLowerCase()`가 다르다는 리뷰 지적에서 나왔다: `İ`는 `i`+결합점(`i\u0307`)으로 확장하고, `Σ`는 앞이 Cased이고 뒤에 Cased가 없을 때(Case_Ignorable은 건너뜀) 마지막 시그마 `ς`가 된다. 검색어와 전체 문자열이 같은 함수를 지나므로 기존 보드의 일치 결과가 보존된다. 같은 문제를 가진 다른 서버 정책(`consoleProjectBoard`·`consoleDone`·`consoleCompareCandidates`)은 유지 대상이라 바꾸지 않았다. [[review-lessons]]에 적었다.

## 브라우저의 검색 소유권 (`search-view`)

`27-board-search.js`가 전역 `boardSearch` 하나(key·결과 키 집합 `keys`·`busy` 읽기·`dirty`·`error`)를 가진다.

- key는 `screen==='tasks'`이고 검색어가 있을 때만 있으며 `[검색어, 선택 출처, 읽을 수 있는 출처 ID 집합]`이다. key가 바뀌거나 빈 검색어·다른 화면이면 진행 중 읽기를 abort하고 소유권을 버린다. 그래서 빈 검색에는 조회가 없고, 다른 query의 결과는 현재 결과나 실행 대상으로 쓰이지 않는다.
- 읽기는 기존 `get`과 주소 소유권(`addressKey`)·`state.serial`을 쓴다. `boardSearchRounds`가 한 번 읽는 동안 들어온 변경(`dirty`)을 합쳐 후속 읽기로 채우고, 늦은 성공·실패는 `current()`가 key·화면·serial로 걸러 버린다. 숨은 문서에서는 `document.hidden`이면 읽지 않고 dirty만 남긴다.
- `rebuildBoard`(`06-board-data.js`)가 `searchRow`로 `sourceViews`를 바꾸지 않는 복제 행에 `search_query`와 `search_match`(결과 키 집합 소속)를 모든 관련 행에 붙이고, `taskMatches`(`views.js.d/16-board.js`)는 이 표식이 있으면 현재 query와 같을 때만 `search_match`를 믿는다. 보드의 세 보기·열 필터(`28-board.js`)·Goal 보드(`30-goal-board.js`)·그래프(`views.js.d/18-graph.js`)가 같은 판정을 쓰므로 spec·`T-` 번호만 일치한 Task도 남고, 연결용 비일치 선행은 강조 없이 유지된다. 표식이 없는 행(검색 없음 등)은 기존 문자열 일치로 돌아간다.
- 무효화: `70-screen.js`의 `readPanels`→`boardSearchChanged`가 SSE base, 현재 범위의 `tasks`·`goals`·`task_edges`·`projects` tables, 행 변경(`screenRows`)에서 dirty를 만든다. spec만 바뀌어 얇은 rows delta가 없어도 tables가 재검색을 일으킨다. 복귀(`visibilitychange`)와 수동 갱신은 `readVisiblePanels`가 현재 검색의 선택 출처를 포함해 다시 읽는다.
- 표시: `paintBoardSearch`가 `#board-search-status`에 읽기 중 아이콘, 마지막 확인 시각과 오류, 부분 결과의 출처별 오류를 기존 표현으로 보인다. 확정 결과가 없으면 스켈레톤이나 오류를 보이고 0건으로 메우지 않는다. 실패한 같은 query는 이전 결과를 남기고 수동 새로고침으로 다시 읽는다.
- 실행: 검색 결과의 상태별 헤더 일괄 실행은 기존 `/execution` 고정 목록 batch를 쓰고([[task-batch-execution]]), Goal·프로젝트 전체 실행은 검색과 무관한 `sourceViews`의 전체 미완료 범위를 쓴다. 검색은 표시 필터다.

## 공유 출처 읽기의 취소와 합류 (`source-life`)

`screenSource`(`screen_rows.go`)는 출처 하나를 여러 SSE 요청이 공유한다. 핸들러가 반환해도 출처 읽기가 끝났다는 보장이 없던 가정을 고쳤다.

- 첫 `base`는 요청 ctx를 받아 `lockRead`로 용량 1 채널 `src.read`를 기다린다. 대기·읽기 중 요청이나 출처가 취소되면 feed 등록·cursor 전진 없이 빠진다. 요청 취소는 `src.failed`를 세우지 않으므로 다른 구독자는 영향이 없다. 실제 저장소 조회 오류만 출처 실패다(`rebuild`).
- 변경 읽기(`notice`→`work`)는 요청이 아니라 `src.ctx`를 쓰며 `workWG`로 추적하고, `busy`·`closing`·`pending`을 `src.mu` 아래 둔다. 읽기 중 변경은 합쳐 후속 읽기로 채운다.
- `screenRemove`: 요청의 모든 출처를 먼저 분리·감소시키고 마지막 참조가 된 출처는 `closing`으로 바꿔 `pending`을 비우고 `cancel`한다. 잠금을 놓은 뒤에 `workWG.Wait()`로 합류하고 `s.screens`에서 자기 인스턴스일 때만 지우며 `done`을 닫는다. 이 합류는 핸들러의 `workWG.Done()` 이전이라 기존 UI 종료의 `joinWork`가 출처 정리까지 기다린다. `screenSource`는 `closing` 출처를 만나면 `done`/자기 ctx를 기다렸다가 새 출처를 얻는다.
- `snapshot`의 `Store.Close`는 load 반환과 같은 호출 안(`defer`)이라 합류에 포함된다. 별도 worker 체계나 분리된 base goroutine은 없다.

## 고정 5초 송신 제한 제거 (`stream-life`)

`console_stream.go`의 `newConsoleStream(ctx, w)`가 화면 `projectStream`(`console_events.go`)과 대화 `consoleDesignStream`(`console_design_stream.go`) 두 SSE 핸들러가 공통으로 쓰는 취소 수명이다.

- 시작에 `ResponseController.SetWriteDeadline(time.Time{})`로 deadline 지원을 확인하고 비운다. 지원하지 않으면 시작 오류(500)다.
- `context.AfterFunc(ctx, …)` 한 개가 요청 취소 때만 write deadline을 `time.Now()`로 두어 막힌 Write/Flush를 깨운다. 반환되는 `stop`은 callback이 이미 시작됐으면 `done`까지 기다려 핸들러 반환 뒤 writer를 건드리지 않는다. 핸들러는 `defer stop()`을 쓴다.
- `consoleStreamWrite`와 `designStreamWrite`에는 더 이상 미래 deadline이 없다. 30초 keepalive, framing·cursor, `ReadHeaderTimeout`, HTTP Shutdown의 5초 뒤 Close는 그대로다. 느려도 살아 있는 요청은 시간만으로 끊기지 않는 것이 의도된 결과다.
- 화면에서는 `projectStream`의 `defer`가 `stop()`과 `screenRemove(refs, feed)`를 함께 부른다. 마지막 구독자의 송신이 막혀 있다 취소되면 출처 읽기까지 합류한 뒤 핸들러가 끝난다.

## 확인 범위

계약 검사는 `docs/core/TESTS.md`의 `ConsoleData`(검색·목록 투영), `ConsoleScreen`(`cmd/theora/screen_rows_contract_test.go`, `screen_source_test.go`, `console_rows_test.mjs`의 `rowsBrowser`), `ConsoleDesign`, `UILifecycle`(`ui_lifecycle_contract_test.go`)에 있다. 목록 투영은 `console_list_rows_test.go`, 송신은 `console_stream_test.go`, 검색은 `console_search_contract_test.go`다. 이 위키는 그 테스트를 실행하지 않았다. 설계가 착륙 뒤 운영 관찰로 남긴 것(Chromium/Edge의 세 해상도 라이트/다크 화면, 전송 본문 비노출 관찰, `.theora/evidence/screen-demand-read/`)과 실제 iPhone 재발 여부는 확인하지 못했다.

관련: 이 Goal의 경로 소유는 [[feature-owned-files]], JSON 읽기 오류 출처 표시는 [[console-ui]]의 해당 절, 보드 화면은 [[console-board-and-detail]], 대화 SSE는 [[design-chat]], 결과 표는 [[recent-goals]].
