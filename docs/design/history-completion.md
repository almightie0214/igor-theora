# 작업 이력의 완료 표시와 번호 열을 맞춘다 (history-completion)

작업 이력의 Goal 헤더는 미완료일 때 완료 수/전체 수를, 전체 완료 뒤에는 Goal 완료 시각을 보이고, Goal·Task 번호와 제목은 같은 열에 놓는다.

## 0. 결과와 확인

### 요청과 결정
- 최초 요청: 완료된 Task 중 최근 시각을 Goal의 완료 시각처럼 보이지 않게 하고, Goal 자체의 완료와 각 Task의 완료를 구분한다.
- 최종 결정: 미완료 Goal의 `완료` 칸은 `3/5` 같은 완료 수/전체 수다. 완료되면 그 칸을 Goal 완료 시각으로 바꾼다. 앞서 논의한 `—`나 제목 옆 개수는 사용하지 않는다.
- Goal별 보기에서는 Goal·Task 모두 번호는 `ID`, 제목은 `제목` 열에 맞추고 별도 `Goal` 열을 없앤다. Task별 보기는 소속을 구분하는 기존 `Goal` 열을 유지한다.
- 진행 수와 Goal 완료 여부·시각은 검색·Goal 필터·페이지에 영향을 받지 않는 Goal 전체 기준이다. 존재하는 `goal-review`도 분모와 완료 판정에 포함한다. 펼친 목록에는 기존처럼 완료된 Task만 나온다.
- 현행 DESIGN은 최근 완료 Task 시각의 표시를 명시하므로 표시 사양 변경으로 다룬다. 기존 done Task의 약속 위반으로 단정하지 않으며 `defect_of`를 지정하지 않는다。

### 관찰 가능한 결과
- 일반 Task가 끝나도 Goal 최종 검토가 남으면 헤더는 예컨대 `3/4`이며 시간이 아니다. 모든 Task가 끝난 뒤에만 Goal 전체 완료 시각을 보인다.
- Task 하나인 Goal은 그 Task 완료와 함께 Goal 완료 시각을 보인다. 닫힌 Goal의 일부 done Task도 이력에 남되 헤더는 실제 완료 수/전체 수와 기존 닫힘 표시를 유지한다.
- Goal 헤더와 Task 행의 번호·제목은 같은 두 열에 놓인다. 제목 옆 개수는 없고 시도·Commit·각 Task 완료 시각은 유지한다.

### 확인 방법
- **검토 전 필수 / 구현자 / 임시 Store·고정 시각·기존 Node DOM fixture:** 기존 `TestConsoleData`의 이력 사례를 확장해 부분 완료, 최종 검토 대기→전체 완료, 단일 Task, 닫힘, 검색에서 마지막 완료 Task 제외, 같은 Goal ID의 두 출처, 페이지·필터와 시각 누락을 검사한다. 별도 연결의 완료 커밋과 공용 콘솔 조회를 채널로 겹쳐 상태와 시각의 판본이 섞이지 않는 경합 사례도 같은 계약에 넣는다(§2). 기존 `TestConsoleNavigation`의 이력 시나리오로 표시 값, 두 보기의 열 의미, 접기·펴기·키보드·필터·정렬·상세 닫기·갱신 문맥을 검사한다. 같은 약속을 같은 층에서 중복 검사하지 않는다. 전체 검사는 gate가 한다. 필수 argv는 Task checks에 두고 후보 gate가 후보 revision에 묶은 원문을 검토자에게 전달한다.
- **착륙 뒤 운영 관찰 / 운영 세션 / 새 판본 UI와 headless Chromium 또는 Edge:** [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844의 라이트·다크를 확인한다. 미완료 비율, Goal·Task의 서로 다른 시각과 절대 시각 읽기, 번호·제목 열, 긴 제목, ID 머리의 필터·접힘·상세 복귀를 영향 범위에서 확인한다. `.theora/evidence/history-completion/`에 판본·환경·캡처·결과·미확인을 남기고 사용자에게 캡처를 보낸다. 실제 터치·보조기기 등 미실행을 통과라고 쓰지 않는다. 이 관찰은 Task 검토 전 의무가 아니며 자동 검사로 대체하지 않는다.
- 이번 수정의 기준 실행: checkout 브랜치는 `main`이었다. `["go","test","./cmd/theora","-run","^(TestConsoleData|TestConsoleNavigation)$","-count=1"]`의 원문은 `ok  github.com/almightie0214/igor-theora/cmd/theora  70.501s`, exit 0이었다. 이는 현재 계약의 기준 실행일 뿐 새 동작이나 새 경합 검사의 통과 근거가 아니다. `git status --short`에는 기존 비추적 `benchmarks/frontier/`가 있었으며 읽거나 변경하지 않았다. 전체 gate와 실제 화면 관찰은 이 대화에서 실행하지 않았다.

## 1. 현재 부족한 것

1-1. `cmd/theora/console_project_data.go:160-177`은 검색에 맞는 Task만 `Done`·`GoalTasks`에 넣는다. `:259-273`은 그 부분 집합의 개수와 최대 `updated_at`을 그룹 요약으로 만든다. 전체 Goal의 상태·분모 없이 부분 완료 집합을 전체 완료처럼 보여 주는 것이 공통 원인이다.

1-2. 전체 상태·개수 계산은 재사용할 수 있다. `cmd/theora/console_snapshot.go:353-383`은 전체 Task로 Goal의 `status`·`done`·`total`을 계산한다. `core/graph/model.go:96-108`의 Goal 완료는 모든 Task가 done인 상태다. `core/store/tasks.go:272-280`은 Task 상태와 `updated_at`을 한 UPDATE로 저장하므로 새 DB 열이나 Goal 완료 writer는 필요하지 않다. 단, 현재 시각 읽기는 다음 1-6의 이유로 상태와 일치한다고 가정할 수 없다.

1-3. `cmd/theora/console/views.js.d/24-projects.js:34-37`은 Task에는 자기 `updated_at`, 그룹에는 `completed_at`을 쓴다. 그룹 번호·제목은 Goal 칸에 함께, ID 칸은 빈 값, 제목 칸은 완료 개수여서 행 종류에 따라 열 의미가 다르다. `cmd/theora/console/views.js.d/14-base.js:90-105`의 접두 번호·프로젝트 툴팁·제목 말줄임·Task 번호 표현을 재사용할 수 있다.

1-4. `cmd/theora/console/table.js:12`는 두 보기 모두 여섯 열인 한 정의를 사용한다. `:49-57,123-127`은 이미 구성별 정의·폭 저장 키를 지원한다. `cmd/theora/console/console.js.d/28-board.js:3-12,51-64`의 기존 Goal 필터·정렬 논리 키 `goal`은 별도 Goal 열을 없애도 접근점을 남겨야 한다.

1-5. `docs/core/design/18-console.md:249-251`은 현행 여섯 열과 그룹의 최근 완료 시각을 명시한다. `docs/core/uiux-principles.md:96`의 일반 진행 표기와 `docs/core/ui-design-standard.md:268-269`의 그룹 개수 모양에는 이번 이력 완료 칸의 예외를 구분해야 한다. `cmd/theora/console_dom_fixture.mjs:174-193`도 검색된 done 행만으로 그룹을 만들어 전체 분모·상태가 없다.

1-6. 상태와 시각의 독립 SELECT가 경합 원인이다. `cmd/theora/console_snapshot.go:323-335,377`은 먼저 `TaskTimes`, 나중에 `ConsoleTasks`를 호출해 서로 다른 시점의 행을 결합한다. `core/store/console.go:12-27,42-77`은 두 읽기를 별도 질의로 수행하고 `ConsoleTask`에는 시각이 없다. `core/store/read.go:32-59`의 단일 읽기 연결만으로는 두 statement를 하나의 snapshot으로 묶지 않는다. `cmd/theora/console_execution_view.go:129-137`은 실행 제어 값만 비교하며, `core/store/goal_priority.go:80-93`은 priority가 0인 Goal의 완료에서 generation을 올리지 않는다. 따라서 새 done 상태에 이전 running 시각이 붙어도 기존 세대 검사·유효 시각 검사는 통과한다. 이 원인은 Goal의 completed_at·activity_at뿐 아니라 같은 공용 조회를 사용하는 자식 Task·Task별 이력·상세 시각에도 적용된다. `docs/core/design/05-storage.md:252-258`의 읽기 계약과 콘솔 출처 읽기 계약(`docs/core/design/18-console.md:36-40`)에 상태·시각의 일관된 읽기 소유권을 명시해야 한다.

1-1~1-6은 모두 `history-goals` Task가 해결한다.

## 2. 전체 Goal 요약과 시각

### 상태·시각의 읽기 소유권
- `core/store/console.go`의 기존 `ConsoleTasks`가 모든 Task의 lifecycle 상태와 저장 `updated_at`을 **같은 SELECT statement의 같은 행**에서 읽도록 한다. 기존 `ConsoleTask`에 `UpdatedAt` 문자열을 더하고 SELECT 열과 `consoleTaskScan`을 함께 맞춘다. 실행 열이 있는 경우와 없는 경우의 두 열 선택 모두 같은 시각 열을 읽는다. `graph.Task`나 schema에 시각을 추가하지 않는다.
- `cmd/theora/console_snapshot.go`의 `consoleTasks`는 별도의 `TaskTimes` 호출을 없애고 `ConsoleTasks` 결과의 상태와 `UpdatedAt`만으로 행과 Goal 전체 상태·개수를 만든다. 시각은 표시용 run 상태 덧씌우기 전에 lifecycle Task와 연결한다. 현재 소스의 유일한 생산 소비자인 이 경로를 전환한 뒤 사용되지 않는 `TaskTimes` 질의를 제거한다. 다른 패키지에 같은 분리 읽기를 만들지 않는다.
- 한 SELECT가 읽은 전체 Task 집합은 SQLite statement snapshot을 따른다. 별도 연결의 완료 전이가 겹쳐도 커밋 전 상태/시각 또는 커밋 후 상태/시각으로 일치해야 한다. Goal 상태·완료 수·분모·completed_at·activity_at·자식 Task 시각은 모두 이 집합에서 유도한다. 나중에 다시 읽은 상태나 시각을 골라 결합하지 않는다.
- 이 보장을 `consoleExecutionUnchanged`나 priority 변경에 기대지 않는다. generation을 추가로 올리거나 새 재시도·writer·잠금·전역 hook을 넣지 않는다. run·event·프로젝트 registry까지 한 전역 snapshot으로 묶는 범위 확대는 하지 않는다. 기존 실행 제어의 세대 검사는 그대로 유지한다.
- 같은 공용 `consoleTasks`를 사용하는 프로젝트 이력과 시작 프로젝트 이력, Task별 보기·상세·보드의 Task 시각에도 같은 상태/시각 쌍이 전해진다. 화면 모양은 이력 외에 바꾸지 않는다. SQL 오류·취소·시각 scan 오류는 기존 오류 경계로 반환하고 다른 질의로 보충하지 않는다.

### 검색 전 요약
- 일관된 읽기로 만든 프로젝트별 `consoleProjectRows`의 전체 `goals`·`tasks`를 사용한다. 검색 전에 `consoleProjectBoard` 경계에서 출처/Goal별 이력 요약을 계산해 `consoleProjectData`의 응답 외부로 나가지 않는 필드에 보관한다.
- 전체 상태·완료 수·전체 수는 위 Task 집합으로 만든 Goal 행의 `status`·`done`·`total`을 재사용한다. 전체 Task에서 done인 행의 같은 snapshot 시각으로 마지막 완료 시각을 계산한다. 필터 뒤 `Done`·`GoalTasks`나 페이지 `rows`로 전체 요약을 다시 세지 않는다.
- 출처/Goal 키로 결합해 다른 프로젝트의 같은 Goal ID를 섞지 않는다. 검색·Goal 필터는 표시할 완료 Task와 그룹의 존재만 고른다. 완료 Task가 하나도 없는 Goal은 이력에 새로 노출하지 않는다.

### 그룹 응답
기존 그룹의 출처·Goal·제목·번호·`closed`·`rows`·`count`·`attempts`를 유지한다.
- `count`와 `attempts`는 기존처럼 검색·필터에 맞는 완료 행의 개수와 시도 합이다. `count`를 전체 진행 수로 사용하지 않는다.
- `goal_status`, `goal_done`, `goal_total`은 검색 전 전체 Goal의 상태·완료 수·전체 수다。
- `completed_at`은 `goal_total > 0`이고 `goal_status == done`인 경우에만 전체 Task 중 마지막 완료 전이 시각이다. 모든 Task가 done이 되는 마지막 전이가 Goal 완료 순간이므로 같은 Task snapshot의 저장 시각 최대값을 사용한다. 존재하는 Goal 최종 검토도 포함한다. 미완료이면 빈 문자열이다.
- `activity_at`은 전체 Goal의 완료된 Task 중 가장 최근 유효한 완료 시각이다. 최근 완료 작업을 찾는 목록 순서용이며 Goal 완료 시각으로 표시하지 않는다.
- 완료 Goal에서 Task 시각이 누락·잘못됨·영 시각이면 정확한 Goal 완료 시각을 확정하지 않는다. 다른 Task 시각이나 현재 시각으로 메우지 않고 `completed_at`을 비워 기존 시간 없음 표시 `—`를 쓴다. 상태를 미완료로 바꾸거나 `N/N`을 진행 중처럼 표시하지 않는다. 이 규칙은 실제 누락을 위한 것이며 혼합 snapshot을 탐지하는 대체 수단이 아니다.
- 출처 조회 실패는 기존 `partial`·출처 오류 경계를 유지한다. 실패 출처의 요약을 다른 출처로 보충하거나 0으로 꾸미지 않는다. 읽기에서 DB·설정·실행 선택을 변경하지 않는다.

### 순서와 페이지
- 표시 시각과 최근 완료 작업 순서를 분리한다. 요청하지 않은 전체 정렬 개편은 하지 않는다. Goal별 `sort=completed`는 전체 Goal의 `activity_at`을 비교하여 최근 완료 작업이 있는 그룹을 찾는 기존 성격을 유지한다. 정상 완료 Goal에서는 이 값이 `completed_at`과 같다. 미완료 비율을 시각으로 파싱하거나 비율순 정렬하지 않는다. 유효 활동 시각 없음은 기존 영 시각 비교와 출처/Goal 동률 규칙을 따른다.
- Task별 정렬·표시는 자기 `updated_at`이다. 그룹 안 Task는 최근 완료순이다. Goal·제목·시도 정렬, 기본 내림차순과 머리의 세 상태, 50개 단위 페이지는 유지한다. 전체 완료 시각·활동 시각의 분리는 DESIGN §18.8에 직접 적는다.

### 완료 커밋과 겹치는 회귀 검사
- 기존 `TestConsoleData`에 두 연결의 실제 임시 WAL DB 사례를 추가한다. 조회는 기존 읽기 전용 출처 경로, 완료 전이는 별도 writer 연결과 고정 시각을 사용한다. priority는 0으로 두고 실행 제어 generation이 바뀌지 않는 조건에서 검사한다.
- 마지막 Task의 running 시각 A, 다른 done Task의 시각 B, 마지막 완료 전이 시각 C를 서로 다르게 정한다(A < B < C). 단일 Task Goal과 `goal-review`가 마지막인 Goal을 표로 다룬다. 경합 전 조회로 이전 상태/시각을 확인한다.
- API 조회 중 `LatestTaskRuns`를 읽는 단계에 채널 장벽을 두고 별도 연결의 완료 커밋이 끝난 뒤 조회를 진행시킨다. 이는 r1의 TaskTimes 읽기와 상태 읽기 사이에 완료가 들어오는 순서를 재현한다. 장벽은 테스트 파일과 임시 DB에만 둔다. 예를 들어 테스트 전용 SQLite 함수가 달린 임시 runs 조회 VIEW로 해당 읽기에 진입한 신호와 해제 신호를 주고받을 수 있다. 생산 코드에 테스트 hook·새 공개 API·전역 callback을 넣거나 sleep·폴링·확률적 반복으로 순서를 맞추지 않는다. fixture와 writer는 테스트 종료 전에 취소·합류·정리한다.
- 겹친 응답은 이전 Task snapshot에 맞는 미완료 수/행 또는 이후 Task snapshot에 맞는 전체 완료와 C여야 한다. done 상태에 A 또는 B가 붙는 조합을 거절한다. 이후 안정된 재조회는 반드시 전체 완료, completed_at=C, activity_at=C, 마지막 자식 Task의 updated_at=C를 보인다. Task별 보기·시작 프로젝트 이력에서도 같은 완료 Task의 C를 확인해 공용 소비 경로를 보호한다. 검색으로 마지막 완료 Task를 숨겨도 Goal 완료 시각은 C다.
- 경합 fixture는 `cmd/theora/console_history_read_test.go`에 만들고 기존 `TestConsoleData`의 작업 이력 사례에서 호출한다. 새 최상위 계약이나 production 전용 테스트 진입점을 만들지 않는다. 읽기 결과뿐 아니라 writer 전이의 커밋 완료와 저장 상태/시각을 확인한다. 이 검사는 계획이며 아직 작성하거나 실행하지 않았다.

## 3. 같은 열에 번호·제목을 놓는 화면

### Goal별 보기
- 보이는 열은 `ID / 제목 / 시도 / Commit / 완료`다. 그룹의 첫 칸은 접힘 chevron과 프로젝트 접두 Goal 번호, 둘째 칸은 Goal 제목과 필요한 기존 닫힘 표시다. 제목 옆 개수와 별도 완료 개수 문구는 두지 않는다.
- Task 행도 첫 칸은 Task 번호, 둘째 칸은 Task 제목이다. 시도·Commit·완료는 각 Task 값이다. 제목 전문 읽기와 기존 그룹 접기/펴기 우선 처리를 유지한다.
- 기존 `goal` 정렬·필터 논리 키를 유지한다. Goal별 구성은 첫 열의 보이는 라벨을 `ID`로 정의하고 Goal 또는 Task 번호를 그린다. 내부 열 키가 `goal`이어도 제목을 합치지 않는다. ID 머리의 정렬은 Goal 번호순, 필터는 기존 출처/Goal 다중 선택이다. 옵션 라벨·개수 규칙은 바꾸지 않는다. 새 필터 체계나 API sort 열거값을 만들지 않는다.
- 그룹의 완료 칸은 done이면 `timeTag(completed_at)`과 기존 절대 시각 읽기를, 그 외에는 `goal_done/goal_total`을 표시한다. 비율에는 시간 요소나 거짓 시각 툴팁이 없다. 접근 가능한 정보에서도 분자가 완료 수, 분모가 전체 수임을 기존 표현으로 알린다.

### Task별 보기와 연속성
- Task별은 기존 `Goal / ID / 제목 / 시도 / Commit / 완료`와 소속 Goal 번호·제목을 유지한다. 공용 `goalCell`을 바꾸어 다른 보드·프로젝트 화면까지 바꾸지 않는다.
- `table.js`의 기존 구성별 정의를 이용한다. 보기별 열 폭 저장을 구분하여 Goal별 ID 폭이 Task별 Goal 제목 폭을 덮어쓰지 않게 한다. Task별 기존 폭 키는 유지하고 Goal별은 별도 구성 키로 시작한다. 폭 저장은 기존 표 틀을 따른다.
- 기존 논리 키와 `data-done-goal`·Task 키로 클릭·Enter·Space, `aria-expanded`, 검색·필터·페이지·접힘·상세 복귀·갱신 중 포커스/스크롤을 잇는다. 새 완료로 비율이 시각으로 바뀌어도 접힘·상세를 초기화하지 않는다. 번호의 프로젝트 툴팁과 접두도 유지한다.
- 새 문구·번역 키 없이 기존 라벨·시간 표현을 재사용한다. 언어 표 키 삭제나 정리는 하지 않는다.

### 기준 문서
- 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.3·§3.7·§5.1·§5.2, 행동은 [UI/UX 원칙](../../docs/core/uiux-principles.md) §0·§3~§6·§11·§14를 따른다. UI/UX 원칙 §6에 이력의 완료 수/전체 수 표기 예외를, UI 디자인 표준 §5.2에 제목 옆 개수 대신 완료 칸에 진행/시각을 놓는 구조를 현재 규칙으로 반영한다.
- DESIGN 수정 절은 §5.2(콘솔 Task 상태와 시각을 같은 SELECT로 읽는 저장소 계약), §18.2 출처별 읽기(공용 조회의 일관성 범위), §18.4(구성별 열·폭·머리), §18.8 작업 이력(전체 요약·시각·진행·순서), §18.11(그룹 응답의 의미)다. 같은 Task에서 두 DESIGN 장을 직접 고쳐 현행 규칙과 이유만 적고 이 설계 파일을 참조시키지 않는다.

## 4. 제외

- Task·Goal 상태 전이, Goal 최종 검토 절차, DB schema·새 표·완료 시각 writer, 운영 기록 보정은 바꾸지 않는다. Task 상태/시각의 일관된 SELECT와 공용 조회 전환은 제외가 아니라 필수 범위다.
- 미완료 Task를 이력의 자식 행에 추가하거나 완료 Task가 없는 Goal을 이력에 넣지 않는다.
- 보드·프로젝트의 열·진행 표시, 새로운 완료순/진행률순 정렬, 필터·설정·역할을 만들지 않는다. 공용 Task 시각의 정확성은 함께 고친다.
- 전체 언어 키 정리, 비용·한도·조율자 관련 다른 Goal의 동작, 기존 비추적 파일은 다루지 않는다. 모든 run·event·Goal 메타데이터를 묶는 전역 snapshot API도 만들지 않는다.
- 필요한 원인 수정이 추가 파일에 있으면 Goal 안의 경로와 이유를 `record_decision`에 기록하고 계속하되 사용자 소유 선택과 상태·읽기 경계는 유지한다.

## 5. Task

1. **`history-goals` — 이력의 Goal 완료 표시와 번호 열을 맞춘다** (production 약 260줄 예상, 실측 아님) — 읽을 절: 이 Goal 설계 §0~§4, DESIGN §3·§5.2·§18.2·§18.3·§18.4·§18.8·§18.11·§14.1~§14.4, UI 디자인 표준 §3.3·§3.7·§5.1·§5.2, UI/UX 원칙 §0·§3~§6·§11·§14. 부족한 점: 1-1~1-6. 먼저 core/store/console.go의 ConsoleTasks SELECT와 ConsoleTask.UpdatedAt·scanner를 맞춰 전체 Task의 lifecycle 상태와 updated_at을 같은 statement snapshot에서 읽는다. cmd/theora/console_snapshot.go는 그 반환값만 사용하고 독립 TaskTimes 결합을 제거하며 생산 소비자가 없어진 TaskTimes 질의도 제거한다. 실행 열 지원/미지원 모두 적용하고 generation·priority로 시각 일관성을 대신하지 않는다. 이 공용 읽기를 사용하는 Goal completed_at·activity_at과 Task별·자식·상세 시각을 함께 보호한다. 그 전체 집합을 검색 전에 요약해 그룹에 goal_status·goal_done·goal_total·completed_at·activity_at을 결합한다. 모든 Task가 done일 때만 전체 마지막 완료 전이를 Goal 완료 시각으로 표시하고 미완료·닫힘 헤더는 완료 수/전체 수를 표시한다. 최종 검토·단일 Task·검색에서 제외된 마지막 완료·출처 격리·실제 시각 누락을 처리한다. Goal별은 ID/제목/시도/Commit/완료로 맞추고 Task별 여섯 열은 유지한다. 제목 옆 개수를 없애고 기존 goal 논리 키로 첫 ID 머리의 정렬·필터와 접힘·상세·포커스·폭 저장을 유지한다. 완료 조건 테스트: 기존 TestConsoleData에서 §2의 실제 임시 WAL DB·별도 writer 연결·priority 0·고정 A/B/C 시각·채널 장벽으로 조회와 마지막 완료 커밋을 겹친다. 이전 상태/시각 또는 이후 상태/시각만 허용하고 새 done에 이전 running 시각이 붙으면 실패하며, 이후 재조회는 completed_at·activity_at·자식 및 Task별·시작 프로젝트 이력 시각 C를 확인한다. 단일 Task와 최종 검토 Task를 표로 검사하며 커밋 완료와 저장 상태/시각도 대조한다. fixture는 새 cmd/theora/console_history_read_test.go에 두고 기존 작업 이력 사례에서 호출한다. 생산 테스트 hook·새 공개 진입점·sleep·폴링은 금지한다. 같은 TestConsoleData에서 전체/부분 검색 요약 불변·최종 검토 완료 전후·단일 Task·닫힘·출처별 같은 ID·시각 누락·활동 시각 정렬도 검사한다. 기존 TestConsoleNavigation의 console_route_done_test.mjs·console_route_done_time_test.mjs에서 비율→Goal 완료 시각 갱신, 자식의 개별 시각, 두 보기의 번호·제목 의미, ID 머리의 기존 필터·정렬과 키보드·접힘·상세 복귀·갱신 문맥을 검증한다. DOM fixture는 전체 Goal 상태·분모를 명시해 서버 요약 오류를 가리는 추측을 하지 않는다. TESTS.md의 두 기존 계약 설명을 갱신하며 중복 최상위 계약이나 스타일·픽셀 단언은 추가하지 않는다. DESIGN §5.2·§18.2·§18.4·§18.8·§18.11과 두 UI 기준 문서를 같은 Task에서 현재 동작으로 고친다. 전체 검사는 gate가 한다. 검토 전 필수 checks: [["go","test","./cmd/theora","-run","^(TestConsoleData|TestConsoleNavigation)$","-count=1"]]. 허용 경로: core/store/console.go, cmd/theora/console_snapshot.go, cmd/theora/console_project_data.go, cmd/theora/console_project_data_contract_test.go, cmd/theora/console_history_read_test.go, cmd/theora/console/views.js.d/24-projects.js, cmd/theora/console/table.js, cmd/theora/console_route_done_test.mjs, cmd/theora/console_route_done_time_test.mjs, cmd/theora/console_dom_fixture.mjs, docs/core/design/05-storage.md, docs/core/design/18-console.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md, docs/core/TESTS.md. touches: core/store/console.go, cmd/theora/console_snapshot.go, cmd/theora/console_project_data.go, cmd/theora/console/views.js.d/24-projects.js, cmd/theora/console/table.js, docs/core/design/05-storage.md, docs/core/design/18-console.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md, docs/core/TESTS.md. deps: 없음.

   brief — 왜: 일부 Task 완료를 Goal 전체 완료로 오해하고 동시 완료에서 상태·시각이 섞이며 번호·제목을 다른 열에서 찾는 문제를 없앤다. 무엇을: 같은 snapshot의 상태·시각으로 Goal 진행/완료 시각과 각 Task 완료 시각을 표시하고 번호·제목 열을 맞춘다. 어떻게: 기존 ConsoleTasks 한 SELECT에 시각을 포함해 공용 조회에 전달하고 전체 집합을 검색 전에 요약하며 기존 표의 보기별 구성을 재사용한다.
