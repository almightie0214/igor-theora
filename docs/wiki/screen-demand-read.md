---
description: 화면 연결이 가벼운 Task 목록만 받고 본문 검색·상세는 필요할 때 읽는 구조, 출처 읽기의 증분 범위와 events·usage 변경 때의 보드 재사용, 취소·합류, 숨은 탭 연결 끊기, 표별 패널 재조회, 같은 내용 쓰기 생략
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

## 출처 읽기의 증분 범위 (`screen-server-reads`)

`screenSource.snapshot`(`screen_rows.go`)이 출처 하나의 변경 읽기를 얼마나 좁게 하는지가 정해져 있다. 같은 출처를 여러 브라우저가 공유하므로 이 비용이 연결 수에 곱해지지 않는다.

- **저장소 주소는 출처당 한 번.** `src.repo`가 첫 읽기에서 `consoleRepoURL`로 정해지면 같은 `screenSource` 안에서 다시 git을 부르지 않는다. 출처가 바뀌면 새 `screenSource`다. 이후 다른 연결의 base도 첫 읽기가 정한 주소로 Goal issue 링크를 만든다 (`TestScreenSourceRepoReuse`: 첫 읽기 뒤 `.git`을 지워도 `issue_url`이 유지된다).
- **이벤트는 커서 뒤만.** 첫 읽기는 `Store.ScreenLastSeq`로 커서만 잡고, 이후에는 `Store.ScreenEvents(after)`가 새 이벤트만 읽는다. SQL이 `model_request` 본문을 개수 요약(`Keep`은 `Keep`+`Items`+`Append` 길이)으로, `model_response`의 항목은 앞 161자까지만 줄여서 돌려준다. 커서를 보드 읽기보다 먼저 관찰하므로 동시 쓰기는 중복될 수는 있어도 건너뛰어지지 않는다.
- **run 헤더는 필요한 것만.** `Store.ScreenRuns(ctx, ids, after)`는 `ids`에 든 run과 `id>after`인 새 run의 헤더만 기본키 조회로 읽는다(`screenRunsSQL`: `json_each(?)`로 받은 id 목록 `UNION ALL` `id>?`). `nil, 0`이면 전부 읽는다. 끝난 run의 헤더는 바뀌지 않고 id가 지워지지 않고 늘기만 하므로(`task_log.go` 주석) 다시 읽어야 할 것은 이전에 `running`이던 run, 새 이벤트가 붙은 run, 이전 최대 id 뒤의 run뿐이다. 모델 열은 `running`인 run만 `runModelSQL` 서브쿼리로 계산하고 끝난 run은 저장된 값을 쓴다(`taskLogModelSQL`). `screenReadRuns`(`screen_rows.go`)가 이를 고른다: 첫 읽기나 `tables`가 비었을 때는 `ScreenRuns(nil, 0)`으로 전부, 알림에 `runs`도 없고 새 이벤트도 없으면 DB를 읽지 않고 `last.runs`를 그대로 쓰며, 그 밖에는 새 이벤트의 `run_id`(그리고 `runs` 알림이면 이전에 `running`이던 run)와 `after`=이전 최대 id로 읽어 `screenMergeRuns`로 이전 헤더에 합친다. 테스트는 쓰기 경로를 우회해 바꾼 값이 다시 읽힌 run에서만 보이는지로 이 범위를 고정한다(`caseScreenRunHeaders`, `core/store/contract_screen_queries_test.go`의 `checkScreenRunsHeaders`가 `EXPLAIN` 계획에 `SCAN r`이 없음도 확인). 로그 메시지(`screenLogs`)는 헤더나 이벤트가 바뀐 Task의 바뀐 행만 만든다. 이벤트 쪽은 위 "이벤트는 커서 뒤만"과 [[storage-sqlite]]의 "run 이벤트와 run 헤더 읽기는 필요한 행만"이 같은 원칙이다.
- **보드는 일괄 조회.** `consoleTasks`(`console_snapshot.go`)는 Goal·최신 run(`LatestTaskRuns`)·Task(`ConsoleTasks`)·관계(`ConsoleEdges`)·issue 닫기 note·사람 질문(`HumanQuestionsByTask`)을 각각 한 번씩 읽어 Task 행에 붙인다. Task마다 질의하지 않는다. `LatestTaskRuns`(`core/store/console.go`)는 `status='running'`인 run만, 설계·retro·check·wiki·grade 같은 보조 stage와 예약 Goal을 빼고 Task당 최신 하나를 고르므로, 끝난 run은 보드 행의 `stage`를 정하지 못한다([[exec-control-selection]]의 콘솔 row 실행 상태). `boardSnapshot`은 실행 generation이 읽는 도중 바뀌면(`ErrExecutionGeneration`) 최대 세 번 다시 읽는다.
- **`events`·`usage`만 바뀌면 보드를 다시 만들지 않는다.** `screenSource.snapshot`은 이벤트 커서와 run 헤더를 읽은 뒤 `screenReuseBoard`로 이전 `last.data`를 그대로 쓸지 정한다. 재사용 조건은 모두 맞아야 한다: 이전 보드가 있고, 이번 알림의 표 이름이 있으며(`base`는 `tables==nil`이라 항상 새로 읽음) 전부 `events` 또는 `usage`이고, 이전 보드를 만든 UTC 날짜(`boardDay`)가 지금과 같고, 새로 읽은 이벤트 중 `note`가 없으며(보드의 issue 닫기·실패 선택·비서 알림 읽기가 note만 고름), `usage`가 있으면 `JudgeTotals`의 전체 요청 수가 이전 보드의 `judge.all.requests`와 같다. 그 밖(`tasks`·`goals`·`runs`·`login`·`run.state`·`inbox.hidden`·`projects`)은 모두 다시 만든다. 날짜 경계를 건너면 한 번 더 만들 뿐 낡은 보드를 재사용하지 않는 쪽으로 어긋난다(코드 주석). 재사용해도 새 이벤트의 로그(`screenLogs`)와 `tables` 알림은 평소대로 나가고 `screenRows` 비교는 같은 보드끼리라 `rows`가 비어 나간다. `caseScreenBoardReuse`는 `model_request`·`model_response`·`tool_call`·`tool_result` 이벤트와 `usage`만 바뀐 경우를 재사용으로, `note`·다른 판정 호출·날짜 경계·위 표들을 재생성으로 고정한다. 모델 호출 중 쏟아지는 이 이벤트들이 Task·Goal·Inbox 전체 읽기를 일으키지 않게 하는 구조로 읽히지만, 호출 빈도와 시간 이득은 이 위키가 측정하지 않았다.
- **새 연결은 항상 새로 읽는다.** `base`는 연결이 끊겼다 돌아온 경우를 포함해 새 연결마다 `rebuild`를 한 번 한다. 마지막 구독자가 빠지면 출처는 닫히고 다음 연결이 새 `screenSource`를 만든다.

## 숨은 탭은 연결을 들고 있지 않는다 (`hidden-tab-disconnect`)

정본은 `docs/core/DESIGN.md` §16 "숨은 탭"이다. 탭이 숨으면 SSE 연결과 보이지 않는 동안 의미 없는 타이머를 끊고, 다시 보이면 새로 연결한다.

- **화면 SSE**: `70-screen.js`의 `connectScreen`이 `visibilitychange`마다 불린다. `document.hidden`이면 `/events` 연결과 다른 프로젝트용 `projectStreams`를 닫고 비운다. 보이면 `new EventSource('/events')`를 다시 만들고 `syncPolling`이 다른 출처 연결을 복원한다. 숨은 동안 `syncPolling`·`readPanelsOnce`·`screenLog`는 아무것도 읽지 않고, `paintPush`는 이미 첫 base를 그렸으면 그리지 않는다.
- **복귀 동기화**: 새 연결의 첫 `base`(서버의 새 읽기, 위 절)가 도착하면 `screenBase`가 이전 출처 뷰와 JSON이 다를 때만 다시 그리고, 이미 그린 화면이면 `readPanels({project}, true)`로 보이는 패널을 다시 읽는다. 열린 Task 로그는 `state.after` 이후만 읽는다. 보드 검색은 숨은 동안 `dirty`만 남기고 복귀 때 읽는다 (`27-board-search.js`).
- **설계 대화**: `design.js.d/22-stream.js`가 진행 응답 stream의 `EventSource`를 숨을 때 닫고 보일 때 같은 턴이 아직 끝나지 않았으면 다시 연결한다. 서버는 재연결한 stream을 snapshot 이벤트로 채운다. 경과 시간 표시 1초 타이머(`20-progress.js`의 `progressClocks`)도 보이고 대기 중인 진행이 있을 때만 돈다.
- 서버 쪽에는 숨음을 아는 코드가 없다. 연결이 닫히면 요청 context가 취소되고 위 절의 참조 해제가 출처 읽기를 정리한다.

## 브라우저의 갱신 합류 (`screen-refresh-js`)

`70-screen.js`의 읽기는 신호마다 새 요청을 쌓지 않고 합친다.

- `readPanels`는 `(주소 소유자, 출처)` 키마다 진행 중인 읽기 하나만 둔다. 읽는 동안 온 SSE `tables` 이름은 같은 읽기의 `tables` 집합에 합치고 `again`을 세워 끝난 뒤 한 번 더 돈다 (`panelRounds`). 주소가 바뀌면(`owner!==addressKey`) 다음 바퀴를 돌지 않는다.
- 어떤 패널을 다시 읽을지는 표 이름으로 정한다. `panelTables`(`70-screen.js`)는 `task: tasks·runs·events`, `goal: goals·tasks`, `decision: events·runs·task_inputs·design_chats·design_turns`, `design: design_chats·design_turns·design_attachments·design_drafts·runs·tasks·task_inputs`, `done: tasks·goals·runs`, `usage: usage·quotas·quota_observations·login·projects`, `quotas: quotas·login`, `compare: goals·tasks·runs·task_edges·events`, `inbox: inbox.hidden`다. 그래서 `events`·`runs` 커밋은 사용량 분석 화면을 다시 계산하지 않고, 열린 화면과 무관한 표(`design_turns`, `usage`)는 `/tasks`에서 요청을 만들지 않는다. 다른 출처의 알림은 그 출처가 보이는 화면(`visibleSource`)이나 대화 목록(`listOnly`)에만 읽기를 만든다. `base`가 참이면 모든 패널이 대상이다. 이 대응은 `console_rows_test.mjs`가 요청 경로 목록으로 고정한다(`tables(['events','runs'])` 뒤 요청 없음, `design_turns`는 `/api/design` 하나, 사용량 중첩 읽기는 첫 바퀴에 합류하고 이후 한 바퀴). 받은편지함은 행으로 도착하므로 `inbox.hidden` 이름만 `paintInbox`를 부르고 보드를 다시 읽지 않는다.
- 수동 새로고침(`48-refresh.js`의 `refresh`)은 진행 중이면 `refreshAgain`만 세워 같은 요청에 합류한다. `readVisiblePanels`는 시작 출처와 열린 상세·결정 목록·검색 중인 출처만 읽는다 ([[review-lessons]]의 L18088.0).
- 서버가 보낸 `rows`는 `screenRows`가 키별로 병합하고(`mergeRows`) 바뀐 키가 Task 목록이면 보드 검색을 `dirty`로 표시해 다시 읽는다.

## 같은 내용은 다시 쓰지 않는다 (설계 대화 화면)

설계 대화 controller(`design.js.d/`)는 자주 다시 그리는 영역에서 직전과 같은 값을 DOM에 다시 쓰지 않는다. 입력 포커스·IME·스크롤 위치를 DOM 교체가 깨뜨리는 일을 줄이는 쪽이 같은 규칙의 다른 효과다.

- `12-panels.js`의 `put(node, html)`은 `node.designHTML`과 새 HTML이 같으면 아무것도 하지 않는다. 대화 본문(`16-contents.js`, `26-files.js`의 `renderQueue`), 초안 패널, 대화 목록, 로컬 말풍선(`30-send.js`의 `paintLocal`), 보내기/중지 아이콘(`paintSend`), 모델 목록·선택 상자, 상태 아이콘이 이 함수를 지난다. 결정 카드가 열려 입력 중이면 같은 HTML 비교에 더해 카드와 그 조상 사슬은 두고 형제만 바꾸는 `putChoiceMessages`로 간다(카드를 DOM 밖으로 뺐다 넣으면 IME가 끊김).
- `14-draw.js`의 `foldFace`는 접힘 버튼의 얼굴(이름+펼침 상태)이 같으면 `innerHTML`을 쓰지 않고, `paintProject`는 프로젝트 메뉴 내용이 같으면(`menu.projectContent`) 메뉴를 다시 만들지 않는다. 메뉴 내용이 바뀔 때만 포커스 중인 옵션을 값으로 찾아 돌려준다.
- 진행 중 턴의 경과 시간은 보일 때·대기 턴이 있을 때만 1초 타이머가 돌며 `paintProgress`만 다시 쓴다(`20-progress.js`의 `progressClocks`).

이 절의 사실은 현재 코드에서 읽은 것이다. 위 변경이 어느 Goal 단계에서 들어갔는지, 쓰기 횟수가 얼마나 줄었는지는 이 위키가 측정하지 않았다.

## 확인 범위

계약 검사는 `docs/core/TESTS.md`의 `ConsoleData`(검색·목록 투영, 실행 상태 `ExecutionActivity`·`MergeActivity`), `ConsoleScreen`(`cmd/theora/screen_rows_contract_test.go`의 `ScreenBoardReuse` 사례, `screen_source_test.go`, `console_rows_test.mjs`의 `rowsBrowser`), `ConsoleDesign`, `UILifecycle`(`ui_lifecycle_contract_test.go`)에 있다. 목록 투영은 `console_list_rows_test.go`, 송신은 `console_stream_test.go`, 검색은 `console_search_contract_test.go`다. 이 위키는 그 테스트를 실행하지 않았다. 설계가 착륙 뒤 운영 관찰로 남긴 것(Chromium/Edge의 세 해상도 라이트/다크 화면, 전송 본문 비노출 관찰, `.theora/evidence/screen-demand-read/`)과 실제 iPhone 재발 여부는 확인하지 못했다.

관련: 이 Goal의 경로 소유는 [[feature-owned-files]], JSON 읽기 오류 출처 표시는 [[console-ui]]의 해당 절, 보드 화면은 [[console-board-and-detail]], 대화 SSE는 [[design-chat]], 결과 표는 [[recent-goals]].
