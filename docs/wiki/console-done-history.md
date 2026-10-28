---
description: 작업 이력 화면의 Goal 완료 표시(미완료 완료 수/전체 수, 완료 뒤 Goal 완료 시각), 같은 snapshot의 상태·시각 읽기, ID·제목 열 정렬, 순서·페이지 경계를 설명한다
---

# 작업 이력의 완료 표시와 번호 열

정본은 `docs/core/design/18-console.md` §18.8(작업 이력)·§18.11(`/api/project-done`), 저장소 계약은 `docs/core/design/05-storage.md` §5.2다. 목표와 이유는 `docs/design/history-completion.md`다. 화면 전반은 [[console-ui]], 같은 읽기 연결을 쓰는 보드·상세는 [[console-board-and-detail]]을 본다.

## 무엇이 보이는가

- 작업 이력의 Goal별 보기에서 Goal 머리의 `완료` 칸은 Goal이 미완료이거나 닫혔으면 `완료 수/전체 수`(예: `3/4`)다. 모든 Task가 done이 되면 그 칸이 **Goal 완료 시각**으로 바뀐다. 이전에는 완료 Task 중 최근 시각이 Goal 완료처럼 보였기 때문에, 일부 Task만 끝난 Goal을 완료로 오해할 수 있었다.
- 분모와 완료 판정에는 존재하는 `goal-review` Task도 들어간다. 일반 Task가 모두 끝나도 Goal 최종 검토가 남으면 헤더는 시각이 아닌 비율이다. Task 하나인 Goal은 그 Task의 완료 시각이 곧 Goal 완료 시각이다.
- 각 Task 행의 시도·Commit·완료 시각(자기 `updated_at`)은 그대로다. 펼친 목록에는 **완료된 Task만** 나오며 미완료 Task나 완료 Task가 없는 Goal은 이력에 추가하지 않는다. 제목 옆 개수는 없다.
- 완료 Goal이어도 어떤 Task든 시각이 누락·무효·영 시각이면 `completed_at`을 비우고 기존 시간 없음 표시 `—`를 쓴다. 다른 Task 시각이나 현재 시각으로 메우지 않고 상태를 미완료로 바꾸지도 않는다.

## 열 구성

`cmd/theora/console/table.js`의 `tables`가 두 구성을 따로 가진다.

| 보기 | 정의 키 | 열 |
| --- | --- | --- |
| Goal별 | `done-goals` | `ID / 제목 / 시도 / Commit / 완료` |
| Task별 | `done` | `Goal / ID / 제목 / 시도 / Commit / 완료` |

- Goal별에서는 Goal 머리와 자식 Task가 같은 두 열에 놓인다. 첫 칸은 Goal 또는 Task 번호, 둘째 칸은 제목이다. 내부 열 키는 계속 `goal`·`task`이고 `done-goals`의 `columns.goal`만 라벨을 `ID`로 바꾼다. 그래서 ID 머리의 정렬(Goal 번호순)과 출처/Goal 다중 필터가 기존 `goal` 논리 키로 그대로 이어진다.
- 폭 저장 키가 구성마다 다르다(`theora.table.done` / `theora.table.done-goals`). 의미가 다른 열 폭이 서로 덮이지 않게 하려는 분리이며, Task별의 기존 키는 유지했다.
- 그리기는 `cmd/theora/console/views.js.d/24-projects.js`의 `doneTable`이 한다. 그룹 행의 완료 칸은 `goal_status === 'done'`이면 `timeTag(g.completed_at)`과 절대 시각 title을, 아니면 `goal_done/goal_total`을 `aria-label`이 붙은 `span`으로 그린다(시간 요소·시각 툴팁 없음). 그룹 행은 `data-done-goal`·`aria-expanded`로 접기/펴기를 하고, 새 완료로 비율이 시각으로 바뀌어도 접힘 상태는 초기화되지 않는다. 공용 `goalCell`·보드 화면은 바꾸지 않았다.

## 전체 Goal 기준 요약은 검색 전에 만든다

`cmd/theora/console_project_data.go`:

- `consoleProjectBoard`가 검색을 적용하기 **전에** `consoleProjectHistory`를 호출한다. 이 함수는 출처 ID + `/` + Goal ID 키(`d.History`, JSON에 나가지 않는 필드)로 전체 Goal 행의 `status`·`done`·`total`을 `goal_status`·`goal_done`·`goal_total`로 담고, 전체 Task 중 done 행의 `updated_at`에서 `activity_at`(가장 최근 유효 완료 시각)을 구한다. `completed_at`은 `goal_total > 0`이고 `goal_status == "done"`이며 done 행의 시각이 모두 유효할 때만 `activity_at`과 같은 값으로 채운다. 출처가 키에 들어 있어 다른 프로젝트의 같은 Goal ID와 섞이지 않는다.
- `consoleProjectDoneGroups`는 검색·Goal 필터를 통과한 완료 행으로 그룹을 만들고 `count`·`attempts`는 그 행 기준으로 센 뒤, `History`의 전체 요약 필드를 그룹에 결합한다. 그래서 검색으로 마지막 완료 Task를 숨겨도 Goal 완료 시각은 바뀌지 않는다. `count`는 전체 진행 수가 아니다.
- 순서: Goal별 `sort=completed`는 그룹의 `activity_at`을, Task별은 각 행 `updated_at`을 비교한다(`consoleDoneCompare`). `activity_at`은 최근 완료 작업을 찾는 정렬용이며 화면의 Goal 완료 시각으로 쓰지 않는다. 비율 문자열을 시각으로 파싱하거나 비율로 정렬하지 않는다. 그룹 안 Task는 완료 내림차순이고, 페이지는 Goal별은 그룹, Task별은 Task 50개 단위다(`consoleProjectDonePage`).
- 새 열이나 완료 시각 writer, API sort 값은 없다. 출처 조회가 실패하면 기존 `partial`·출처 오류 경계를 유지하고 다른 출처로 보충하지 않는다.

## 상태와 시각은 같은 SELECT에서 읽는다

과거에는 `TaskTimes`와 `ConsoleTasks`를 서로 다른 질의로 읽어 결합했다. 완료 커밋이 두 읽기 사이에 끼면 새 done 상태에 이전 running 시각이 붙을 수 있었고, 실행 제어 generation 검사(`consoleExecutionUnchanged`)는 priority 0인 Goal의 완료에서 generation이 오르지 않아 이를 잡지 못했다.

- `core/store/console.go`의 `ConsoleTasks`가 `tasks`의 lifecycle 열과 `updated_at`을 한 SELECT의 같은 행에서 읽어 `ConsoleTask.UpdatedAt`에 담는다(`consoleTaskScan`이 실행 열 유무와 관계없이 같은 시각 열을 읽는다). `graph.Task`와 schema는 시각을 갖지 않으며, 독립 `TaskTimes` 질의는 코드에서 제거됐다.
- `cmd/theora/console_snapshot.go`의 `consoleTasks`(snapshot 행 조립)는 이 반환값의 상태와 `UpdatedAt`만으로 Task 행의 `updated_at`, Goal의 `status`·`done`·`total`을 만든다. run 상태로 표시를 덧씌우는 `consoleRunStage` 전에 lifecycle Task와 시각이 이미 묶여 있다.
- 같은 공용 조회를 쓰는 Task별 이력·상세·보드의 시각도 같은 쌍을 받는다. generation·priority·재시도·잠금·전역 hook으로 일관성을 대신하지 않았고, run·event까지 하나로 묶는 전역 snapshot도 만들지 않았다. SQL·취소·scan 오류는 기존 오류 경계로 반환한다.

## 검사 위치

- Go: `cmd/theora/console_project_data_contract_test.go`의 `TestConsoleData` 안 `HistoryCompletionRead` 사례가 `cmd/theora/console_history_read_test.go`의 `checkHistoryCompletionRead`를 부른다. 임시 WAL DB, 별도 writer 연결, 고정 시각 A<B<C, `LatestTaskRuns` 읽기 단계에 둔 테스트 전용 채널 장벽으로 완료 커밋과 조회를 겹치고(단일 Task Goal과 `goal-review`가 마지막인 Goal 두 경우), 이전 snapshot이나 이후 snapshot 중 하나와만 일치하는지 본다. 생산 코드에는 테스트 hook이 없다.
- Node: `console_route_done_test.mjs`·`console_route_done_time_test.mjs`(`TestConsoleNavigation` 하위)와 `console_dom_fixture.mjs`가 표시 값, 두 보기의 열 의미, 접기·키보드·필터·정렬·상세 복귀를 본다. DOM fixture는 전체 Goal 상태·분모를 명시해서 서버 요약 오류를 가리지 않는다.
- 이 위키는 위 검사를 실행해 통과를 확인하지 않았다. 설계상 1440×900·1024×768·390×844 라이트·다크 화면 관찰은 착륙 뒤 운영 세션 몫이며 결과를 확인하지 못했다.

UI 기준 문서 `docs/core/ui-design-standard.md`(§5.2)와 `docs/core/uiux-principles.md`(§6)에는 이력의 완료 수/전체 수 표기와 제목 옆 개수 대신 완료 칸에 진행·시각을 놓는 구조가 현재 규칙으로 들어 있다.
